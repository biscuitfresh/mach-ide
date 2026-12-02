package session

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"mach.dev/engine/dap"
	"mach.dev/engine/doc"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/lsp"
)

const flutterInstallHint = "Install Flutter SDK (https://docs.flutter.dev/get-started/install) or set FLUTTER_BIN"

func (s *Session) initDartLSPLocked(rootDir string) {
	if s.dartLSP != nil {
		prev := s.dartLSP
		s.dartLSP = nil
		go func() { _ = prev.Stop(context.Background()) }()
	}
	dartBin := s.flutterSDK.DartBinary
	if dartBin == "" {
		if sdks := langflutter.DiscoverSDKs(); len(sdks) > 0 {
			s.flutterSDK = sdks[0]
			dartBin = sdks[0].DartBinary
		}
	}
	if dartBin == "" {
		dartBin = "dart"
	}
	sup := lsp.NewSupervisor(lsp.SupervisorSpec{
		Name:        "dart-lsp",
		Language:    doc.LangDart,
		Binary:      dartBin,
		Args:        []string{"language-server", "--protocol=lsp"},
		RootDir:     rootDir,
		InstallHint: flutterInstallHint,
	})
	sup.SetDiagnosticsHandler(func(path string, published []lsp.PublishedDiagnostic) {
		s.applyPublishedDiagnostics(path, published)
	})
	s.dartLSP = sup
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		_ = sup.Start(ctx)
	}()
}

// ConfigureDartLSP starts a supervised Dart LSP process using a custom SupervisorSpec.
func (s *Session) ConfigureDartLSP(ctx context.Context, spec lsp.SupervisorSpec) error {
	s.mu.Lock()
	if s.dartLSP != nil {
		prev := s.dartLSP
		s.dartLSP = nil
		s.mu.Unlock()
		_ = prev.Stop(context.Background())
		s.mu.Lock()
	}
	sup := lsp.NewSupervisor(spec)
	sup.SetDiagnosticsHandler(func(path string, published []lsp.PublishedDiagnostic) {
		s.applyPublishedDiagnostics(path, published)
	})
	s.dartLSP = sup
	s.mu.Unlock()
	return sup.Start(ctx)
}

// ConfigureFlutterDaemonLauncher overrides the `flutter daemon` binary/args/env
// (used by integration tests or custom Flutter toolchains).
func (s *Session) ConfigureFlutterDaemonLauncher(binary string, args []string, env []string) {
	s.mu.Lock()
	s.flutterDaemonBin = binary
	s.flutterDaemonArgs = append([]string(nil), args...)
	s.flutterDaemonEnv = append([]string(nil), env...)
	s.mu.Unlock()
}

// ConfigureDartDAPLauncher overrides the `dart debug_adapter` binary/args/env.
func (s *Session) ConfigureDartDAPLauncher(binary string, args []string, env []string) {
	s.mu.Lock()
	s.dartDAPBin = binary
	s.dartDAPArgs = append([]string(nil), args...)
	s.dartDAPEnv = append([]string(nil), env...)
	s.mu.Unlock()
}

func (s *Session) unsavedDartOverlaysLocked() map[string]string {
	out := make(map[string]string, len(s.docs))
	for _, snap := range s.docs {
		if snap.Language == doc.LangDart {
			out[filepath.Clean(snap.Path)] = snap.Rope.String()
		}
	}
	return out
}

func registerM6FlutterCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "flutter.sdks",
		Summary:     "Discover installed Flutter/Dart SDKs and report the active SDK version and binaries",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			discovered := langflutter.DiscoverSDKs()
			s.mu.Lock()
			if s.flutterSDK.FlutterBinary == "" && len(discovered) > 0 {
				s.flutterSDK = discovered[0]
			}
			active := s.flutterSDK
			s.mu.Unlock()
			return map[string]any{
				"active":      active,
				"discovered":  discovered,
				"found":       active.FlutterBinary != "",
				"installHint": flutterInstallHint,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.setSDK",
		Summary:     "Switch the active Flutter/Dart SDK binary used for dart language-server, flutter daemon, and Dart DAP",
		ParamSchema: `{"flutterBinary": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				FlutterBinary string `json:"flutterBinary"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			info, err := langflutter.InspectSDK(p.FlutterBinary)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.mu.Lock()
			s.flutterSDK = info
			s.mu.Unlock()
			return info, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.lspStatus",
		Summary:     "Return live attachment status and synced VFS revision of the supervised dart language-server",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			sup := s.dartLSP
			s.mu.RUnlock()
			if sup == nil {
				return lsp.Status{
					Name:        "dart-lsp",
					Language:    doc.LangDart,
					State:       lsp.StateStopped,
					Attached:    false,
					InstallHint: flutterInstallHint,
				}, nil
			}
			return sup.Status(), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.devices",
		Summary:     "List target devices reported by the supervised flutter daemon",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			st := s.flutterDaemon.Status()
			return map[string]any{
				"daemonAttached": st.Attached,
				"activeDeviceId": st.ActiveDeviceID,
				"activeAppId":    st.ActiveAppID,
				"devices":        st.Devices,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.startDaemon",
		Summary:     "Start the supervised flutter daemon (and optionally launch an app on deviceId)",
		ParamSchema: `{"workingDir": "optional string", "deviceId": "optional string", "target": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir string `json:"workingDir"`
				DeviceID   string `json:"deviceId"`
				Target     string `json:"target"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			bin := s.flutterDaemonBin
			args := append([]string(nil), s.flutterDaemonArgs...)
			env := append([]string(nil), s.flutterDaemonEnv...)
			if bin == "" {
				bin = s.flutterSDK.FlutterBinary
			}
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			s.mu.RUnlock()

			if bin == "" {
				if sdks := langflutter.DiscoverSDKs(); len(sdks) > 0 {
					bin = sdks[0].FlutterBinary
				} else {
					bin = "flutter"
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st, err := s.flutterDaemon.Start(ctx, langflutter.DaemonSpec{
				Binary:     bin,
				Args:       args,
				Env:        env,
				WorkingDir: workDir,
			})
			if err != nil {
				return st, err
			}
			if strings.TrimSpace(p.DeviceID) != "" {
				launchSt, launchErr := s.flutterDaemon.LaunchApp(ctx, p.DeviceID, workDir, p.Target)
				if launchErr != nil {
					return launchSt, launchErr
				}
				st = launchSt
				if st.VMServiceURI != "" {
					_, _ = s.vmInspector.Attach(ctx, st.VMServiceURI)
				}
			}
			return st, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.stopDaemon",
		Summary:     "Stop the supervised flutter daemon and detach the Dart VM Service inspector",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.vmInspector.Detach()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = s.flutterDaemon.Stop(ctx)
			return s.flutterDaemon.Status(), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.widgetTree",
		Summary:     "Fetch the live Flutter WidgetInspectorNode tree from Dart VM Service",
		ParamSchema: `{"serviceUri": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ServiceURI string `json:"serviceUri"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()

			uri := strings.TrimSpace(p.ServiceURI)
			if uri == "" {
				uri = s.flutterDaemon.Status().VMServiceURI
			}
			if uri != "" && !s.vmInspector.Status().Attached {
				if _, err := s.vmInspector.Attach(ctx, uri); err != nil {
					return map[string]any{
						"attached": false,
						"status":   s.vmInspector.Status(),
						"error":    err.Error(),
					}, nil
				}
			}
			if !s.vmInspector.Status().Attached {
				return map[string]any{
					"attached": false,
					"status":   s.vmInspector.Status(),
				}, nil
			}
			tree, err := s.vmInspector.FetchWidgetTree(ctx)
			if err != nil {
				return map[string]any{
					"attached": false,
					"status":   s.vmInspector.Status(),
					"error":    err.Error(),
				}, nil
			}
			return map[string]any{
				"attached": true,
				"status":   s.vmInspector.Status(),
				"root":     tree,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.selectWidget",
		Summary:     "Bidirectional Widget Tree <-> Source selection via Dart VM Service",
		ParamSchema: `{"widgetId": "optional string", "path": "optional string", "line": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WidgetID string `json:"widgetId"`
				Path     string `json:"path"`
				Line     int    `json:"line"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.WidgetID) == "" && strings.TrimSpace(p.Path) == "" {
				return nil, fmt.Errorf("%w: widgetId or path is required", ErrInvalidParams)
			}
			if p.Line < 0 {
				return nil, fmt.Errorf("%w: line must be non-negative", ErrInvalidParams)
			}
			if !s.vmInspector.Status().Attached {
				return map[string]any{
					"attached": false,
					"status":   s.vmInspector.Status(),
				}, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()

			if strings.TrimSpace(p.WidgetID) != "" {
				node, err := s.vmInspector.SelectWidget(ctx, p.WidgetID)
				if err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
				return map[string]any{
					"attached":  true,
					"direction": "widget_to_source",
					"node":      node,
				}, nil
			}

			tree, err := s.vmInspector.FetchWidgetTree(ctx)
			if err != nil {
				return nil, err
			}
			found := langflutter.LocateWidgetForSource(tree, p.Path, p.Line)
			return map[string]any{
				"attached":  true,
				"direction": "source_to_widget",
				"node":      found,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.startDart",
		Summary:     "Launch a supervised Dart/Flutter DAP (`dart debug_adapter`) session synced with edit-rebasing breakpoints",
		ParamSchema: `{"workingDir": "optional string", "program": "optional string", "mode": "optional debug|test"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir string `json:"workingDir"`
				Program    string `json:"program"`
				Mode       string `json:"mode"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			mode := p.Mode
			if mode == "" {
				mode = "debug"
			}
			if mode != "debug" && mode != "test" {
				return nil, fmt.Errorf("%w: mode must be \"debug\" or \"test\"", ErrInvalidParams)
			}

			s.mu.RLock()
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			bin := s.dartDAPBin
			args := append([]string(nil), s.dartDAPArgs...)
			env := append([]string(nil), s.dartDAPEnv...)
			if bin == "" {
				bin = s.flutterSDK.DartBinary
			}
			allBPs := s.allBreakpointsLocked()
			client := s.dapClient
			s.mu.RUnlock()

			if workDir == "" {
				return nil, fmt.Errorf("%w: workingDir is required when no workspace is open", ErrInvalidParams)
			}
			if bin == "" {
				if sdks := langflutter.DiscoverSDKs(); len(sdks) > 0 {
					bin = sdks[0].DartBinary
				} else {
					bin = "dart"
				}
			}
			if len(args) == 0 {
				args = []string{"debug_adapter"}
			}
			program := strings.TrimSpace(p.Program)
			if program == "" {
				program = filepath.Join(workDir, "lib", "main.dart")
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st, err := client.Start(ctx, dap.LaunchSpec{
				Adapter:     dap.AdapterDart,
				Binary:      bin,
				Args:        args,
				Env:         env,
				WorkingDir:  filepath.Clean(workDir),
				Mode:        mode,
				Program:     program,
				InstallHint: flutterInstallHint,
			}, allBPs)
			if err != nil {
				return st, err
			}
			return st, nil
		},
	})
}

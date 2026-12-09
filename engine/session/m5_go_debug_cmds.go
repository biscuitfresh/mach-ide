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
	"mach.dev/engine/langgo"
	"mach.dev/engine/langjava"
	"mach.dev/engine/lsp"
	"mach.dev/engine/text"
)

const (
	goplsInstallHint = "go install golang.org/x/tools/gopls@latest"
	delveInstallHint = "go install github.com/go-delve/delve/cmd/dlv@latest"
)

func (s *Session) initGoLSPLocked(rootDir string) {
	if s.goLSP != nil {
		prev := s.goLSP
		s.goLSP = nil
		go func() { _ = prev.Stop(context.Background()) }()
	}
	goplsBin := s.goToolchain.GoplsPath
	if goplsBin == "" {
		goplsBin = "gopls"
	}
	sup := lsp.NewSupervisor(lsp.SupervisorSpec{
		Name:        "gopls",
		Language:    doc.LangGo,
		Binary:      goplsBin,
		RootDir:     rootDir,
		InstallHint: goplsInstallHint,
	})
	sup.SetDiagnosticsHandler(func(path string, published []lsp.PublishedDiagnostic) {
		s.applyPublishedDiagnostics(path, published)
	})
	s.goLSP = sup
	// Start asynchronously so workspace.open never stalls when gopls warms up or is absent.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = sup.Start(ctx)
	}()
}

// ConfigureGoLSP starts a supervised LSP process using a custom SupervisorSpec
// (used by integration tests and custom gopls setups).
func (s *Session) ConfigureGoLSP(ctx context.Context, spec lsp.SupervisorSpec) error {
	s.mu.Lock()
	if s.goLSP != nil {
		prev := s.goLSP
		s.goLSP = nil
		s.mu.Unlock()
		_ = prev.Stop(context.Background())
		s.mu.Lock()
	}
	sup := lsp.NewSupervisor(spec)
	sup.SetDiagnosticsHandler(func(path string, published []lsp.PublishedDiagnostic) {
		s.applyPublishedDiagnostics(path, published)
	})
	s.goLSP = sup
	s.mu.Unlock()
	return sup.Start(ctx)
}

// ConfigureDelveLauncher overrides the Delve binary/args/env used by `debug.startDelve`
// (used by integration tests or custom Delve builds).
func (s *Session) ConfigureDelveLauncher(binary string, args []string, env []string) {
	s.mu.Lock()
	s.delveOverrideBin = binary
	s.delveOverrideArgs = append([]string(nil), args...)
	s.delveOverrideEnv = append([]string(nil), env...)
	s.mu.Unlock()
}

func (s *Session) applyPublishedDiagnostics(path string, published []lsp.PublishedDiagnostic) {
	clean := filepath.Clean(path)
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, snap := range s.docs {
		if filepath.Clean(snap.Path) == clean {
			snap.Diagnostics = lsp.ConvertDiagnostics(snap.Rope, published)
			s.docs[id] = snap
		}
	}
}

// pendingLSPEdit remembers the single contiguous edit that produced a
// snapshot so syncDocToLSP can send an incremental didChange (issue #2).
type pendingLSPEdit struct {
	after text.Rope
	edit  lsp.TextEdit
}

// noteLSPEditLocked records that after was produced from before by replacing
// deleted bytes at start with inserted bytes. Caller holds s.mu.
func (s *Session) noteLSPEditLocked(before, after doc.BufferSnapshot, start, deleted, inserted int) {
	s.lspEdits[after.ID] = pendingLSPEdit{
		after: after.Rope,
		edit:  lsp.TextEdit{Before: before.Rope, Start: start, Deleted: deleted, Inserted: inserted},
	}
}

func (s *Session) syncDocToLSP(snap doc.BufferSnapshot) {
	s.syncDocToLSPMode(snap, false)
}

func (s *Session) syncDocToLSPImmediate(snap doc.BufferSnapshot) {
	s.syncDocToLSPMode(snap, true)
}

func (s *Session) syncDocToLSPMode(snap doc.BufferSnapshot, immediateFallback bool) {
	s.mu.RLock()
	var sup *lsp.Supervisor
	switch snap.Language {
	case doc.LangGo:
		sup = s.goLSP
	case doc.LangDart:
		sup = s.dartLSP
	case doc.LangJava:
		sup = s.javaLSP
	}
	pe, hasEdit := s.lspEdits[snap.ID]
	s.mu.RUnlock()
	if sup != nil && sup.Status().Attached {
		if hasEdit && pe.after.SameAs(snap.Rope) {
			// The supervisor falls back to full text if the server lacks
			// incremental sync or does not hold exactly pe.edit.Before.
			_ = sup.SyncDocumentEdit(snap, pe.edit)
		} else {
			_ = sup.SyncDocument(snap)
		}
		return
	}
	if immediateFallback {
		s.fallbackDiags.clear(snap.ID)
		s.applyFallbackDiagnostics(snap)
		return
	}
	s.fallbackDiags.schedule(snap)
}

func (s *Session) rebaseBreakpointsLocked(snap doc.BufferSnapshot, editStart, deletedBytes, insertedBytes int) {
	clean := filepath.Clean(snap.Path)
	bps := s.breakpoints[clean]
	if len(bps) == 0 {
		return
	}
	for i := range bps {
		bps[i].Anchor = bps[i].Anchor.Rebase(editStart, deletedBytes, insertedBytes)
		if lc, err := snap.Rope.ByteToLineCol(min(bps[i].Anchor.Offset, snap.Rope.ByteLen())); err == nil {
			bps[i].Line = lc.Line + 1
		}
	}
	s.breakpoints[clean] = bps
}

func (s *Session) breakpointLinesForDocLocked(path string) map[int]string {
	clean := filepath.Clean(path)
	bps := s.breakpoints[clean]
	if len(bps) == 0 {
		return nil
	}
	out := make(map[int]string, len(bps))
	for _, bp := range bps {
		if bp.Enabled && bp.Line > 0 {
			out[bp.Line] = bp.Condition
		}
	}
	return out
}

func (s *Session) allBreakpointsLocked() []dap.Breakpoint {
	var out []dap.Breakpoint
	for _, list := range s.breakpoints {
		out = append(out, list...)
	}
	return out
}

func (s *Session) unsavedGoOverlaysLocked() map[string]string {
	out := make(map[string]string, len(s.docs))
	for _, snap := range s.docs {
		if snap.Language == doc.LangGo {
			out[filepath.Clean(snap.Path)] = snap.Rope.String()
		}
	}
	return out
}

func registerM5GoAndDebugCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "go.toolchains",
		Summary:     "Discover installed Go toolchains, active SDK, and gopls/dlv binary paths",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			discovered := langgo.DiscoverToolchains()
			s.mu.Lock()
			if s.goToolchain.GoBinary == "" && len(discovered) > 0 {
				s.goToolchain = discovered[0]
			}
			active := s.goToolchain
			s.mu.Unlock()
			return map[string]any{
				"active":      active,
				"discovered":  discovered,
				"goplsFound":  active.GoplsPath != "",
				"delveFound":  active.DlvPath != "",
				"installHint": map[string]string{"gopls": goplsInstallHint, "dlv": delveInstallHint},
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "go.setToolchain",
		Summary:     "Switch the active Go SDK toolchain binary used for go test, gopls, and Delve",
		ParamSchema: `{"goBinary": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				GoBinary string `json:"goBinary"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			info, err := langgo.InspectToolchain(p.GoBinary)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.mu.Lock()
			s.goToolchain = info
			s.mu.Unlock()
			return info, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "go.lspStatus",
		Summary:     "Return live attachment status and synced VFS revision of the supervised gopls daemon",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			sup := s.goLSP
			s.mu.RUnlock()
			if sup == nil {
				return lsp.Status{
					Name:        "gopls",
					Language:    doc.LangGo,
					State:       lsp.StateStopped,
					Attached:    false,
					InstallHint: goplsInstallHint,
				}, nil
			}
			return sup.Status(), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "go.runTarget",
		Summary:     "Execute a Go main(), TestX, t.Run subtest, or BenchmarkX target via `go test -json`",
		ParamSchema: `{"workingDir": "optional string", "package": "optional string", "target": "optional string", "kind": "optional go.test|go.subtest|go.benchmark|go.main", "race": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir string `json:"workingDir"`
				Package    string `json:"package"`
				Target     string `json:"target"`
				Kind       string `json:"kind"`
				Race       bool   `json:"race"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			goBin := s.goToolchain.GoBinary
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			s.mu.RUnlock()

			if workDir == "" {
				return nil, fmt.Errorf("%w: workingDir is required when no workspace is open", ErrInvalidParams)
			}
			kind := langgo.RunTargetKind(p.Kind)
			switch kind {
			case "", langgo.TargetTest, langgo.TargetSubtest, langgo.TargetBenchmark, langgo.TargetMain:
			default:
				return nil, fmt.Errorf("%w: unsupported kind %q", ErrInvalidParams, p.Kind)
			}
			// Auto-add/update a matching IntelliJ-style Run Configuration so the
			// top Run dropdown always remembers targets launched from the gutter/sidebar.
			s.upsertRunConfigForGoTarget(workDir, p.Package, p.Target, kind, p.Race)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return langgo.ExecuteTarget(ctx, langgo.RunRequest{
				GoBinary:   goBin,
				WorkingDir: filepath.Clean(workDir),
				Package:    p.Package,
				Target:     p.Target,
				Kind:       kind,
				Race:       p.Race,
			})
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.goToDeclaration",
		Summary:     "Jump to symbol declaration using supervised gopls (or honest go/ast fallback when gopls is unattached)",
		ParamSchema: `{"docId": "string", "line": "int", "col": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Line  int    `json:"line"`
				Col   int    `json:"col"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Line < 0 || p.Col < 0 {
				return nil, fmt.Errorf("%w: line and col must be non-negative", ErrInvalidParams)
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			goSup := s.goLSP
			dartSup := s.dartLSP
			javaSup := s.javaLSP
			rootDir := s.workspace.RootDir
			goOverlays := s.unsavedGoOverlaysLocked()
			dartOverlays := s.unsavedDartOverlaysLocked()
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}

			if snap.Language == doc.LangJava {
				if javaSup != nil && javaSup.Status().Attached {
					_ = javaSup.SyncDocument(snap)
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					locs, err := javaSup.Definition(ctx, snap.Path, p.Line, p.Col)
					cancel()
					if err == nil && len(locs) > 0 {
						return map[string]any{
							"source":        "jdtls",
							"jdtlsAttached": true,
							"locations":     locs,
						}, nil
					}
				}
				lineText, _ := snap.Rope.LineText(p.Line)
				sym := extractWordAt(lineText, p.Col)
				javaLocs := langjava.FindDeclarations(s.fsys, rootDir, sym)
				return map[string]any{
					"source":        "java/scan",
					"jdtlsAttached": javaSup != nil && javaSup.Status().Attached,
					"locations":     javaLocs,
				}, nil
			}

			if snap.Language == doc.LangDart {
				if dartSup != nil && dartSup.Status().Attached {
					_ = dartSup.SyncDocument(snap)
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					locs, err := dartSup.Definition(ctx, snap.Path, p.Line, p.Col)
					cancel()
					if err == nil && len(locs) > 0 {
						return map[string]any{
							"source":          "dart-lsp",
							"dartLspAttached": true,
							"locations":       locs,
						}, nil
					}
				}
				dartLocs := langflutter.FindDeclarations(s.fsys, rootDir, dartOverlays, snap.Path, p.Line, p.Col)
				return map[string]any{
					"source":          "dart/scan",
					"dartLspAttached": dartSup != nil && dartSup.Status().Attached,
					"locations":       dartLocs,
				}, nil
			}

			if goSup != nil && goSup.Status().Attached && snap.Language == doc.LangGo {
				_ = goSup.SyncDocument(snap)
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				locs, err := goSup.Definition(ctx, snap.Path, p.Line, p.Col)
				cancel()
				if err == nil && len(locs) > 0 {
					return map[string]any{
						"source":        "gopls",
						"goplsAttached": true,
						"locations":     locs,
					}, nil
				}
			}

			astLocs := langgo.FindDeclarations(s.fsys, rootDir, goOverlays, snap.Path, p.Line, p.Col)
			return map[string]any{
				"source":        "go/ast",
				"goplsAttached": goSup != nil && goSup.Status().Attached,
				"locations":     astLocs,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.goToImplementation",
		Summary:     "Find Go interface implementations (gopls/go/ast) or cross-language Go <-> Flutter RPC/JSON-RPC/OpenAPI/FFI handlers",
		ParamSchema: `{"docId": "string", "line": "int", "col": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Line  int    `json:"line"`
				Col   int    `json:"col"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Line < 0 || p.Col < 0 {
				return nil, fmt.Errorf("%w: line and col must be non-negative", ErrInvalidParams)
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			sup := s.goLSP
			rootDir := s.workspace.RootDir
			overlays := s.unsavedGoOverlaysLocked()
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}

			lineText := ""
			if p.Line < snap.Rope.LineCount() {
				lineText, _ = snap.Rope.LineText(p.Line)
			}

			// M8 Polyglot Bridge: Go-to-Implementation from a Dart gRPC / JSON-RPC /
			// OpenAPI / dart:ffi call site jumps directly to the Go server handler.
			if snap.Language == doc.LangDart {
				graph := s.ensurePolyglotGraph()
				edges := graph.ResolveAt(snap.Path, p.Line, lineText)
				if len(edges) > 0 {
					return map[string]any{
						"source":        "polyglot:" + string(edges[0].Kind),
						"goplsAttached": sup != nil && sup.Status().Attached,
						"edges":         edges,
						"locations":     polyglotTargetsForEdges(doc.LangDart, edges),
					}, nil
				}
			}

			if sup != nil && sup.Status().Attached && snap.Language == doc.LangGo {
				_ = sup.SyncDocument(snap)
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				locs, err := sup.Implementation(ctx, snap.Path, p.Line, p.Col)
				cancel()
				if err == nil && len(locs) > 0 {
					return map[string]any{
						"source":        "gopls",
						"goplsAttached": true,
						"locations":     locs,
					}, nil
				}
			}

			astLocs := langgo.FindImplementations(s.fsys, rootDir, overlays, snap.Path, p.Line, p.Col)
			if len(astLocs) == 0 && snap.Language == doc.LangGo {
				graph := s.ensurePolyglotGraph()
				edges := graph.ResolveAt(snap.Path, p.Line, lineText)
				if len(edges) > 0 {
					return map[string]any{
						"source":        "polyglot:" + string(edges[0].Kind),
						"goplsAttached": sup != nil && sup.Status().Attached,
						"edges":         edges,
						"locations":     polyglotTargetsForEdges(doc.LangGo, edges),
					}, nil
				}
			}
			return map[string]any{
				"source":        "go/ast",
				"goplsAttached": sup != nil && sup.Status().Attached,
				"locations":     astLocs,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.setBreakpoint",
		Summary:     "Add, update, or remove an edit-rebasing line or conditional breakpoint and sync to Delve DAP",
		ParamSchema: `{"docId": "string", "line": "int (1-based)", "condition": "optional string", "logExpr": "optional string", "enabled": "optional bool", "remove": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID     string `json:"docId"`
				Line      int    `json:"line"`
				Condition string `json:"condition"`
				LogExpr   string `json:"logExpr"`
				Enabled   *bool  `json:"enabled"`
				Remove    bool   `json:"remove"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Line <= 0 {
				return nil, fmt.Errorf("%w: line must be >= 1", ErrInvalidParams)
			}
			s.mu.Lock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			if p.Line > snap.Rope.LineCount() {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: line out of bounds", ErrInvalidParams)
			}
			cleanPath := filepath.Clean(snap.Path)
			list := s.breakpoints[cleanPath]
			foundIdx := -1
			for i, bp := range list {
				if bp.Line == p.Line {
					foundIdx = i
					break
				}
			}
			if p.Remove {
				if foundIdx >= 0 {
					list = append(list[:foundIdx], list[foundIdx+1:]...)
					s.breakpoints[cleanPath] = list
				}
			} else {
				off, _ := snap.Rope.LineColToByte(text.LineCol{Line: p.Line - 1, Col: 0})
				enabled := true
				if p.Enabled != nil {
					enabled = *p.Enabled
				}
				bp := dap.Breakpoint{
					ID:        fmt.Sprintf("%s:%d", filepath.Base(cleanPath), p.Line),
					Path:      cleanPath,
					Line:      p.Line,
					Anchor:    text.Anchor{Offset: off, Bias: text.BiasLeft},
					Condition: p.Condition,
					LogExpr:   p.LogExpr,
					Enabled:   enabled,
				}
				if foundIdx >= 0 {
					list[foundIdx] = bp
				} else {
					list = append(list, bp)
				}
				s.breakpoints[cleanPath] = list
			}
			allBPs := s.allBreakpointsLocked()
			client := s.dapClient
			s.mu.Unlock()

			if client != nil && client.Status().Attached {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = client.SyncBreakpoints(ctx, allBPs)
				cancel()
			}
			return map[string]any{
				"path":        cleanPath,
				"breakpoints": list,
				"totalCount":  len(allBPs),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.listBreakpoints",
		Summary:     "List all registered breakpoints with their current edit-rebased line numbers",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			all := s.allBreakpointsLocked()
			s.mu.RUnlock()
			return map[string]any{
				"breakpoints": all,
				"count":       len(all),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.startDelve",
		Summary:     "Launch a supervised Delve (`dlv dap`) session for a Go test, subtest, or main package",
		ParamSchema: `{"workingDir": "optional string", "program": "optional string", "target": "optional string", "mode": "optional test|debug"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir string `json:"workingDir"`
				Program    string `json:"program"`
				Target     string `json:"target"`
				Mode       string `json:"mode"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			mode := p.Mode
			if mode == "" {
				mode = "test"
			}
			if mode != "test" && mode != "debug" {
				return nil, fmt.Errorf("%w: mode must be \"test\" or \"debug\"", ErrInvalidParams)
			}

			s.mu.RLock()
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			dlvBin := s.delveOverrideBin
			dlvArgs := append([]string(nil), s.delveOverrideArgs...)
			dlvEnv := append([]string(nil), s.delveOverrideEnv...)
			if dlvBin == "" {
				dlvBin = s.goToolchain.DlvPath
			}
			if dlvBin == "" {
				dlvBin = "dlv"
			}
			allBPs := s.allBreakpointsLocked()
			client := s.dapClient
			s.mu.RUnlock()

			if workDir == "" {
				return nil, fmt.Errorf("%w: workingDir is required when no workspace is open", ErrInvalidParams)
			}
			program := strings.TrimSpace(p.Program)
			if program == "" {
				program = workDir
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st, err := client.Start(ctx, dap.LaunchSpec{
				Adapter:     dap.AdapterDelve,
				Binary:      dlvBin,
				Args:        dlvArgs,
				Env:         dlvEnv,
				WorkingDir:  filepath.Clean(workDir),
				Mode:        mode,
				Program:     program,
				TestFilter:  dap.SubtestRunFilter(p.Target),
				InstallHint: delveInstallHint,
			}, allBPs)
			if err != nil {
				return st, err
			}
			return st, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.inspect",
		Summary:     "Inspect live Delve goroutines, stack frames, local variables, and optional watch expression",
		ParamSchema: `{"threadId": "optional int", "frameId": "optional int", "watchExpr": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID  int64  `json:"threadId"`
				FrameID   int64  `json:"frameId"`
				WatchExpr string `json:"watchExpr"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			client := s.dapClient
			s.mu.RUnlock()
			st := client.Status()
			if !st.Attached {
				s.mu.Lock()
				s.clearDebugExecutionLocked()
				s.mu.Unlock()
				return map[string]any{
					"status":         st,
					"attached":       false,
					"goroutines":     []dap.GoroutineSummary{},
					"frames":         []dap.StackFrame{},
					"locals":         []dap.Variable{},
					"watches":        s.evaluateWatches(context.Background(), client, 0),
					"activePath":     "",
					"activeLine":     0,
					"activeThreadId": int64(0),
					"activeFrameId":  int64(0),
				}, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()

			goroutines, _ := client.Goroutines(ctx)
			tid := p.ThreadID
			if tid <= 0 {
				tid = st.StoppedThreadID
			}
			if tid <= 0 && len(goroutines) > 0 {
				tid = goroutines[0].ID
			}
			var frames []dap.StackFrame
			if tid > 0 {
				frames, _ = client.StackTrace(ctx, tid)
			}
			fid := p.FrameID
			var activeFrame dap.StackFrame
			if fid > 0 {
				for _, fr := range frames {
					if fr.ID == fid {
						activeFrame = fr
						break
					}
				}
			}
			if activeFrame.ID == 0 && len(frames) > 0 {
				fid = frames[0].ID
				activeFrame = frames[0]
			}
			var locals []dap.Variable
			if fid > 0 {
				locals, _ = client.Locals(ctx, fid)
			}
			var watch *dap.Variable
			if strings.TrimSpace(p.WatchExpr) != "" && fid > 0 {
				if v, err := client.Evaluate(ctx, fid, p.WatchExpr); err == nil {
					watch = &v
				}
			}
			s.mu.Lock()
			if activeFrame.Path != "" && activeFrame.Line > 0 {
				s.setDebugExecutionLocked(activeFrame.Path, activeFrame.Line, fid, locals)
			} else {
				s.clearDebugExecutionLocked()
			}
			s.mu.Unlock()

			watches := s.evaluateWatches(ctx, client, fid)
			return map[string]any{
				"status":         st,
				"attached":       true,
				"goroutines":     goroutines,
				"frames":         frames,
				"locals":         locals,
				"watch":          watch,
				"watches":        watches,
				"activePath":     activeFrame.Path,
				"activeLine":     activeFrame.Line,
				"activeThreadId": tid,
				"activeFrameId":  fid,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.step",
		Summary:     "Control execution of the active DAP session (continue|next|stepIn|stepOut|pause|restart|stop)",
		ParamSchema: `{"action": "continue|next|stepIn|stepOut|pause|restart|stop", "threadId": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Action   string `json:"action"`
				ThreadID int64  `json:"threadId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			client := s.dapClient
			allBPs := s.allBreakpointsLocked()
			s.mu.RUnlock()
			if p.Action == "stop" {
				_ = client.Stop(context.Background())
				s.mu.Lock()
				s.clearDebugExecutionLocked()
				s.mu.Unlock()
				return client.Status(), nil
			}
			if p.Action == "restart" {
				spec := client.LastSpec()
				if spec.Binary == "" {
					return client.Status(), nil
				}
				s.mu.Lock()
				s.clearDebugExecutionLocked()
				s.mu.Unlock()
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				st, err := client.Start(ctx, spec, allBPs)
				if err != nil {
					return st, err
				}
				return st, nil
			}
			switch p.Action {
			case "continue", "next", "stepIn", "stepOut", "pause":
			default:
				return nil, fmt.Errorf("%w: action must be continue|next|stepIn|stepOut|pause|restart|stop", ErrInvalidParams)
			}
			if !client.Status().Attached {
				return client.Status(), nil
			}
			if p.Action == "continue" {
				s.mu.Lock()
				s.clearDebugExecutionLocked()
				s.mu.Unlock()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := client.Step(ctx, p.Action, p.ThreadID); err != nil {
				return nil, err
			}
			return client.Status(), nil
		},
	})
}

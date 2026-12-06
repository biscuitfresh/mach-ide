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
	"mach.dev/engine/langjava"
	"mach.dev/engine/lsp"
	"mach.dev/engine/runengine"
	"mach.dev/engine/text"
)

const jdtlsInstallHint = "Install Eclipse JDT Language Server (`jdtls`) and ensure `jdtls` is on PATH"

func (s *Session) initJavaLSPLocked(rootDir string) {
	if s.javaLSP != nil {
		prev := s.javaLSP
		s.javaLSP = nil
		go func() { _ = prev.Stop(context.Background()) }()
	}
	jdtlsBin := s.javaToolchain.JdtlsPath
	if jdtlsBin == "" {
		jdtlsBin = "jdtls"
	}
	sup := lsp.NewSupervisor(lsp.SupervisorSpec{
		Name:        "jdtls",
		Language:    doc.LangJava,
		Binary:      jdtlsBin,
		RootDir:     rootDir,
		InstallHint: jdtlsInstallHint,
	})
	sup.SetDiagnosticsHandler(func(path string, published []lsp.PublishedDiagnostic) {
		s.applyPublishedDiagnostics(path, published)
	})
	s.javaLSP = sup
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = sup.Start(ctx)
	}()
}

// ConfigureJavaLSPForTest injects a custom LSP command for Java integration tests.
func (s *Session) ConfigureJavaLSPForTest(spec lsp.SupervisorSpec) error {
	s.mu.Lock()
	if s.javaLSP != nil {
		prev := s.javaLSP
		s.javaLSP = nil
		go func() { _ = prev.Stop(context.Background()) }()
	}
	spec.Name = "jdtls"
	spec.Language = doc.LangJava
	sup := lsp.NewSupervisor(spec)
	sup.SetDiagnosticsHandler(func(path string, published []lsp.PublishedDiagnostic) {
		s.applyPublishedDiagnostics(path, published)
	})
	s.javaLSP = sup
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return sup.Start(ctx)
}

func (s *Session) ensureJavaToolchainLocked() langjava.ToolchainInfo {
	if s.javaToolchain.JavaBinary == "" || s.javaToolchain.GradlePath == "" || s.javaToolchain.MavenPath == "" {
		chains := langjava.DiscoverToolchains()
		if len(chains) > 0 {
			if s.javaToolchain.JavaBinary == "" {
				s.javaToolchain.JavaBinary = chains[0].JavaBinary
				s.javaToolchain.JavacBinary = chains[0].JavacBinary
				s.javaToolchain.JavaHome = chains[0].JavaHome
				s.javaToolchain.Version = chains[0].Version
			}
			if s.javaToolchain.GradlePath == "" {
				s.javaToolchain.GradlePath = chains[0].GradlePath
			}
			if s.javaToolchain.MavenPath == "" {
				s.javaToolchain.MavenPath = chains[0].MavenPath
			}
			if s.javaToolchain.JdtlsPath == "" {
				s.javaToolchain.JdtlsPath = chains[0].JdtlsPath
			}
			if s.javaToolchain.FormatPath == "" {
				s.javaToolchain.FormatPath = chains[0].FormatPath
			}
		}
		if s.javaToolchain.GradlePath == "" {
			if _, managed := langjava.FindManagedTool("gradle"); managed != "" {
				s.javaToolchain.GradlePath = managed
			}
		}
		if s.javaToolchain.MavenPath == "" {
			if _, managed := langjava.FindManagedTool("maven"); managed != "" {
				s.javaToolchain.MavenPath = managed
			}
		}
	}
	return s.javaToolchain
}

func registerJavaCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "java.toolchains",
		Summary:     "Discover installed JDKs, active Java toolchain, Maven/Gradle, and jdtls paths",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			chains := langjava.DiscoverToolchains()
			s.mu.Lock()
			if s.javaToolchain.JavaBinary == "" && len(chains) > 0 {
				s.javaToolchain = chains[0]
			}
			active := s.javaToolchain
			s.mu.Unlock()
			for i := range chains {
				chains[i].Active = chains[i].JavaBinary == active.JavaBinary
			}
			return map[string]any{
				"active":      active,
				"toolchains":  chains,
				"jdkFound":    active.JavaBinary != "",
				"javacFound":  active.JavacBinary != "",
				"mavenFound":  active.MavenPath != "",
				"gradleFound": active.GradlePath != "",
				"jdtlsFound":  active.JdtlsPath != "",
				"installHint": map[string]string{
					"jdk":   "Install OpenJDK 17+ / 21+ (Temurin or system openjdk package)",
					"jdtls": jdtlsInstallHint,
				},
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "java.setToolchain",
		Summary:     "Switch the active JDK binary used for Java compilation, tests, and jdtls",
		ParamSchema: `{"javaBinary": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				JavaBinary string `json:"javaBinary"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			bin := strings.TrimSpace(p.JavaBinary)
			if bin == "" || strings.ContainsRune(bin, '\x00') {
				return nil, fmt.Errorf("%w: javaBinary is required", ErrInvalidParams)
			}
			s.mu.Lock()
			tc := s.javaToolchain
			tc.JavaBinary = bin
			tc.JavaHome = filepath.Dir(filepath.Dir(bin))
			tc.Active = true
			s.javaToolchain = tc
			s.mu.Unlock()
			return map[string]any{
				"active": tc,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "java.lspStatus",
		Summary:     "Return live attachment status and synced VFS revision of the supervised jdtls daemon",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			sup := s.javaLSP
			root := s.workspace.RootDir
			s.mu.RUnlock()
			if sup == nil {
				return map[string]any{
					"status": lsp.Status{
						Name:        "jdtls",
						Language:    doc.LangJava,
						State:       lsp.StateStopped,
						Attached:    false,
						InstallHint: jdtlsInstallHint,
					},
					"rootDir": root,
				}, nil
			}
			return map[string]any{
				"status":  sup.Status(),
				"rootDir": root,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "java.discoverTargets",
		Summary:     "Discover runnable Java main classes and JUnit @Test targets in a file or open buffer",
		ParamSchema: `{"docId": "optional string", "path": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Path  string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			var src []byte
			var targetPath string
			if strings.TrimSpace(p.DocID) != "" {
				s.mu.RLock()
				snap, ok := s.docs[doc.DocID(p.DocID)]
				s.mu.RUnlock()
				if !ok {
					return nil, ErrUnknownDoc
				}
				src = []byte(snap.Rope.String())
				targetPath = snap.Path
			} else if strings.TrimSpace(p.Path) != "" {
				data, err := s.fsys.ReadFile(p.Path, 4<<20)
				if err != nil {
					return nil, err
				}
				src = data
				targetPath = p.Path
			} else {
				return nil, fmt.Errorf("%w: docId or path is required", ErrInvalidParams)
			}
			targets := langjava.InspectFile(src)
			if targets == nil {
				targets = []langjava.RunTarget{}
			}
			return map[string]any{
				"path":    targetPath,
				"targets": targets,
				"count":   len(targets),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "java.runTarget",
		Summary:     "Run a Java main class or JUnit test via Maven, Gradle, or JDK and return parsed javac diagnostics",
		ParamSchema: `{"dir": "optional string", "path": "optional string", "target": "optional string", "kind": "optional string (main|test)"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Dir    string `json:"dir"`
				Path   string `json:"path"`
				Target string `json:"target"`
				Kind   string `json:"kind"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			workDir := strings.TrimSpace(p.Dir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			if workDir == "" && strings.TrimSpace(p.Path) != "" {
				workDir = filepath.Dir(p.Path)
			}
			tc := s.ensureJavaToolchainLocked()
			s.mu.Unlock()
			if workDir == "" {
				return nil, fmt.Errorf("%w: dir or open workspace is required", ErrInvalidParams)
			}

			kind := langjava.TargetMain
			if strings.EqualFold(strings.TrimSpace(p.Kind), string(langjava.TargetTest)) || strings.Contains(p.Target, "#") {
				kind = langjava.TargetTest
			}

			cfg := s.upsertRunConfigForJavaTarget(workDir, p.Target, p.Path, kind)

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			res := langjava.RunTargetCommand(ctx, workDir, kind, p.Target, p.Path, tc)

			return map[string]any{
				"result":        res,
				"configuration": cfg,
				"buildTool":     langjava.DetectBuildTool(workDir),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "java.organizeImports",
		Summary:     "Remove unused imports, add unambiguous missing JDK/JUnit imports, and sort Java import groups (Ctrl+Alt+O)",
		ParamSchema: `{"docId": "string", "addMissing": "optional bool (default true)"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID      string `json:"docId"`
				AddMissing *bool  `json:"addMissing"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			addMissing := true
			if p.AddMissing != nil {
				addMissing = *p.AddMissing
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			if before.Language != doc.LangJava {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: document %q is not a Java file", ErrInvalidParams, p.DocID)
			}
			orig := before.Rope.String()
			org := langjava.OrganizeImports(orig, addMissing)
			if !org.Changed {
				s.mu.Unlock()
				return map[string]any{
					"docId":    string(before.ID),
					"changed":  false,
					"revision": before.Revision,
					"removed":  org.Removed,
					"added":    org.Added,
					"kept":     org.Kept,
				}, nil
			}
			nextRope, rErr := text.NewRope(org.Source)
			if rErr != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, rErr)
			}
			after := before.RebaseAfterEdit(nextRope, 0, len(orig), len(org.Source))
			s.commitEditLocked(before, after, "java.organizeImports", 0, len(orig), len(org.Source))
			s.mu.Unlock()
			s.syncDocToLSPImmediate(after)
			return map[string]any{
				"docId":    string(after.ID),
				"changed":  true,
				"revision": after.Revision,
				"removed":  org.Removed,
				"added":    org.Added,
				"kept":     org.Kept,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "java.gradleTasks",
		Summary:     "Inspect Gradle settings, plugins, subprojects, dependencies, wrapper, and runnable tasks",
		ParamSchema: `{"dir": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Dir string `json:"dir"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			workDir := strings.TrimSpace(p.Dir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			s.mu.RUnlock()
			if workDir == "" {
				return nil, fmt.Errorf("%w: dir or open workspace is required", ErrInvalidParams)
			}
			proj := langjava.InspectGradleProject(workDir, func(path string) ([]byte, error) {
				return s.fsys.ReadFile(path, 2<<20)
			})
			return map[string]any{
				"project": proj,
				"count":   len(proj.Tasks),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "java.runGradleTask",
		Summary:     "Run a Gradle task (preferring ./gradlew wrapper) and persist/select its Gradle run configuration",
		ParamSchema: `{"dir": "optional string", "task": "string", "args": "optional []string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Dir  string   `json:"dir"`
				Task string   `json:"task"`
				Args []string `json:"args"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			task := strings.TrimSpace(p.Task)
			if task == "" {
				task = "build"
			}
			s.mu.Lock()
			workDir := strings.TrimSpace(p.Dir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			tc := s.ensureJavaToolchainLocked()
			s.mu.Unlock()
			if workDir == "" {
				return nil, fmt.Errorf("%w: dir or open workspace is required", ErrInvalidParams)
			}

			cfg := s.upsertRunConfigForGradleTask(workDir, task, p.Args)

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			res := langjava.RunGradleTask(ctx, workDir, task, p.Args, tc)
			return map[string]any{
				"task":          task,
				"result":        res,
				"configuration": cfg,
			}, nil
		},
	})
}

func (s *Session) upsertRunConfigForGradleTask(workDir, task string, args []string) runengine.Configuration {
	cleanDir := filepath.Clean(workDir)
	cleanTask := strings.TrimSpace(task)
	if cleanTask == "" {
		cleanTask = "build"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg := runengine.Configuration{
		ID:         "gradle-task:" + cleanTask,
		Name:       "Gradle " + cleanTask + " (" + filepath.Base(cleanDir) + ")",
		Kind:       runengine.ConfigGradleTask,
		WorkingDir: cleanDir,
		Target:     cleanTask,
		Args:       append([]string(nil), args...),
		Debugger:   dap.AdapterJava,
		Temporary:  true,
	}
	if s.hiddenRunConfigIDs != nil {
		delete(s.hiddenRunConfigIDs, cfg.ID)
	}
	replaced := false
	for i := range s.runConfigs {
		if s.runConfigs[i].ID == cfg.ID {
			s.runConfigs[i] = cfg
			replaced = true
			break
		}
	}
	if !replaced {
		s.runConfigs = append(s.runConfigs, cfg)
	}
	s.saveRunConfigsToDiskLocked()
	return cfg
}

func (s *Session) upsertRunConfigForJavaTarget(
	workDir, target, filePath string,
	kind langjava.RunTargetKind,
) runengine.Configuration {
	cleanDir := filepath.Clean(workDir)
	cleanTarget := strings.TrimSpace(target)
	if cleanTarget == "" && strings.TrimSpace(filePath) != "" {
		cleanTarget = filePath
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	label := cleanTarget
	if label == "" {
		label = filepath.Base(cleanDir)
	}
	var cfg runengine.Configuration
	if kind == langjava.TargetTest {
		cfg = runengine.Configuration{
			ID:         "gutter:java.test:" + label,
			Name:       "Java Test (" + label + ")",
			Kind:       runengine.ConfigJavaTest,
			WorkingDir: cleanDir,
			Target:     cleanTarget,
			Debugger:   dap.AdapterJava,
			Temporary:  true,
		}
	} else {
		cfg = runengine.Configuration{
			ID:         "gutter:java.main:" + label,
			Name:       "Java Run (" + label + ")",
			Kind:       runengine.ConfigJavaApp,
			WorkingDir: cleanDir,
			Target:     cleanTarget,
			Debugger:   dap.AdapterJava,
			Temporary:  true,
		}
	}

	if s.hiddenRunConfigIDs != nil {
		delete(s.hiddenRunConfigIDs, cfg.ID)
	}
	replaced := false
	for i := range s.runConfigs {
		if s.runConfigs[i].ID == cfg.ID {
			s.runConfigs[i] = cfg
			replaced = true
			break
		}
	}
	if !replaced {
		s.runConfigs = append(s.runConfigs, cfg)
	}
	s.saveRunConfigsToDiskLocked()
	return cfg
}

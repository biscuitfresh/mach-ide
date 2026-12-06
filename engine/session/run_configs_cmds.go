package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"mach.dev/engine/dap"
	"mach.dev/engine/langgo"
	"mach.dev/engine/runengine"
)

type persistedRunConfigs struct {
	Configs   []runengine.Configuration `json:"configs"`
	HiddenIDs []string                  `json:"hiddenIds,omitempty"`
}

func runConfigsFilePath(rootDir string) string {
	return filepath.Join(rootDir, ".mach", "run-configs.json")
}

func (s *Session) loadRunConfigsFromDisk(rootDir string, synthesized []runengine.Configuration) {
	if strings.TrimSpace(rootDir) == "" {
		return
	}
	raw, err := s.fsys.ReadFile(runConfigsFilePath(rootDir), 1<<20)
	if err != nil {
		return
	}
	var loaded persistedRunConfigs
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}

	hidden := make(map[string]bool, len(loaded.HiddenIDs))
	for _, id := range loaded.HiddenIDs {
		if id != "" {
			hidden[id] = true
		}
	}

	merged := make([]runengine.Configuration, 0, len(loaded.Configs)+len(synthesized))
	seen := make(map[string]bool, len(loaded.Configs)+len(synthesized))
	for _, cfg := range loaded.Configs {
		if err := runengine.ValidateConfiguration(cfg); err != nil {
			continue
		}
		if cfg.ID == "" {
			cfg.ID = makeRunConfigID(cfg.Kind, cfg.Name)
		}
		if seen[cfg.ID] {
			continue
		}
		seen[cfg.ID] = true
		merged = append(merged, cfg)
	}
	for _, def := range synthesized {
		if hidden[def.ID] || seen[def.ID] {
			continue
		}
		seen[def.ID] = true
		merged = append(merged, def)
	}

	s.mu.Lock()
	s.runConfigs = merged
	s.hiddenRunConfigIDs = hidden
	s.mu.Unlock()
}

func (s *Session) saveRunConfigsToDiskLocked() {
	if strings.TrimSpace(s.workspace.RootDir) == "" {
		return
	}
	hidden := make([]string, 0, len(s.hiddenRunConfigIDs))
	for id, yes := range s.hiddenRunConfigIDs {
		if yes && id != "" {
			hidden = append(hidden, id)
		}
	}
	sort.Strings(hidden)
	payload := persistedRunConfigs{
		Configs:   append([]runengine.Configuration(nil), s.runConfigs...),
		HiddenIDs: hidden,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	_, _ = s.fsys.WriteFileAtomic(runConfigsFilePath(s.workspace.RootDir), append(data, '\n'), "run.saveConfiguration")
}

func makeRunConfigID(kind runengine.ConfigKind, name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "config"
	}
	return fmt.Sprintf("custom:%s:%s", kind, slug)
}

func buildGoTestRunRegex(target string) string {
	parts := strings.Split(target, "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	return strings.Join(parts, "/")
}

// upsertRunConfigForGoTarget ensures a sidebar/gutter Go run target appears in
// the workspace's top Run Configurations dropdown and persists across restarts.
func (s *Session) upsertRunConfigForGoTarget(
	workDir, pkg, target string,
	kind langgo.RunTargetKind,
	race bool,
) runengine.Configuration {
	cleanDir := filepath.Clean(workDir)
	pkgTarget := strings.TrimSpace(pkg)
	if pkgTarget == "" {
		pkgTarget = "."
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	relLabel := filepath.Base(cleanDir)
	if s.workspace.RootDir != "" {
		if rel, err := filepath.Rel(s.workspace.RootDir, cleanDir); err == nil && rel != "" && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				relLabel = filepath.Base(s.workspace.RootDir)
			} else {
				relLabel = filepath.ToSlash(rel)
			}
		}
	}
	if relLabel == "" || relLabel == "." {
		relLabel = "app"
	}

	var cfg runengine.Configuration
	cleanTarget := strings.TrimSpace(target)
	switch kind {
	case langgo.TargetMain:
		cfg = runengine.Configuration{
			ID:         "gutter:go.main:" + relLabel,
			Name:       "Go Run (" + relLabel + ")",
			Kind:       runengine.ConfigGoBinary,
			WorkingDir: cleanDir,
			Target:     pkgTarget,
			Debugger:   dap.AdapterDelve,
			Temporary:  true,
		}
	case langgo.TargetBenchmark:
		label := cleanTarget
		if label == "" {
			label = relLabel
		}
		benchRegex := "."
		if cleanTarget != "" {
			benchRegex = "^" + regexp.QuoteMeta(cleanTarget) + "$"
		}
		cfg = runengine.Configuration{
			ID:         "gutter:go.bench:" + relLabel + ":" + label,
			Name:       "Go Bench (" + label + ")",
			Kind:       runengine.ConfigGoTest,
			WorkingDir: cleanDir,
			Target:     pkgTarget,
			Args:       []string{"-run", "^$", "-bench", benchRegex, "-benchmem"},
			Debugger:   dap.AdapterDelve,
			Temporary:  true,
		}
	default:
		label := cleanTarget
		if label == "" {
			label = relLabel
		}
		args := []string{"-v"}
		if race {
			args = append(args, "-race")
		}
		if cleanTarget != "" {
			args = append(args, "-run", buildGoTestRunRegex(cleanTarget))
		}
		cfg = runengine.Configuration{
			ID:         "gutter:go.test:" + relLabel + ":" + label,
			Name:       "Go Test (" + label + ")",
			Kind:       runengine.ConfigGoTest,
			WorkingDir: cleanDir,
			Target:     pkgTarget,
			Args:       args,
			Debugger:   dap.AdapterDelve,
			Temporary:  true,
		}
	}

	if s.hiddenRunConfigIDs != nil {
		delete(s.hiddenRunConfigIDs, cfg.ID)
	}
	for i := range s.runConfigs {
		if s.runConfigs[i].ID == cfg.ID {
			// Preserve user-customized env/name if already saved permanently.
			if !s.runConfigs[i].Temporary {
				return s.runConfigs[i]
			}
			cfg.Env = append([]string(nil), s.runConfigs[i].Env...)
			s.runConfigs[i] = cfg
			s.saveRunConfigsToDiskLocked()
			return cfg
		}
	}
	s.runConfigs = append(s.runConfigs, cfg)
	s.saveRunConfigsToDiskLocked()
	return cfg
}

func registerRunConfigCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "run.saveConfiguration",
		Summary:     "Create or update a persistent Run/Debug Configuration in the workspace dropdown (.mach/run-configs.json)",
		ParamSchema: `{"id": "optional string", "name": "string", "kind": "go.binary|go.test|flutter.app|flutter.test|compound.fullstack|shell.command", "workingDir": "optional string", "target": "optional string", "args": ["string"], "env": ["KEY=VAL"], "compoundIds": ["string"], "temporary": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var cfg runengine.Configuration
			if err := decodeStrict(raw, &cfg); err != nil {
				return nil, err
			}
			cfg.Name = strings.TrimSpace(cfg.Name)
			cfg.ID = strings.TrimSpace(cfg.ID)
			cfg.WorkingDir = strings.TrimSpace(cfg.WorkingDir)
			cfg.Target = strings.TrimSpace(cfg.Target)
			if err := runengine.ValidateConfiguration(cfg); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}

			s.mu.Lock()
			if cfg.WorkingDir == "" {
				cfg.WorkingDir = s.workspace.RootDir
			}
			if cfg.ID == "" {
				base := makeRunConfigID(cfg.Kind, cfg.Name)
				candidate := base
				suffix := 2
				exists := func(id string) bool {
					for _, c := range s.runConfigs {
						if c.ID == id {
							return true
						}
					}
					return false
				}
				for exists(candidate) {
					candidate = fmt.Sprintf("%s-%d", base, suffix)
					suffix++
				}
				cfg.ID = candidate
			}
			if cfg.Debugger == "" {
				switch cfg.Kind {
				case runengine.ConfigGoBinary, runengine.ConfigGoTest:
					cfg.Debugger = dap.AdapterDelve
				case runengine.ConfigFlutterApp, runengine.ConfigFlutterTest:
					cfg.Debugger = dap.AdapterDart
				case runengine.ConfigJavaApp, runengine.ConfigJavaTest, runengine.ConfigGradleTask:
					cfg.Debugger = dap.AdapterJava
				}
			}
			if s.hiddenRunConfigIDs != nil {
				delete(s.hiddenRunConfigIDs, cfg.ID)
			}

			updated := false
			for i := range s.runConfigs {
				if s.runConfigs[i].ID == cfg.ID {
					s.runConfigs[i] = cfg
					updated = true
					break
				}
			}
			if !updated {
				s.runConfigs = append(s.runConfigs, cfg)
			}
			s.saveRunConfigsToDiskLocked()
			snapshot := append([]runengine.Configuration(nil), s.runConfigs...)
			s.mu.Unlock()

			return map[string]any{
				"configuration":  cfg,
				"configurations": snapshot,
				"updated":        updated,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.deleteConfiguration",
		Summary:     "Remove a Run/Debug Configuration by id or name and persist the customized list",
		ParamSchema: `{"id": "optional string", "name": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			id := strings.TrimSpace(p.ID)
			name := strings.TrimSpace(p.Name)
			if id == "" && name == "" {
				return nil, fmt.Errorf("%w: id or name is required", ErrInvalidParams)
			}

			s.mu.Lock()
			idx := -1
			for i, c := range s.runConfigs {
				if (id != "" && c.ID == id) || (id == "" && name != "" && c.Name == name) {
					idx = i
					break
				}
			}
			if idx < 0 {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: unknown run configuration %q", ErrInvalidParams, id+name)
			}
			removed := s.runConfigs[idx]
			s.runConfigs = append(s.runConfigs[:idx], s.runConfigs[idx+1:]...)
			if s.hiddenRunConfigIDs == nil {
				s.hiddenRunConfigIDs = make(map[string]bool)
			}
			if removed.ID != "" {
				s.hiddenRunConfigIDs[removed.ID] = true
			}
			s.saveRunConfigsToDiskLocked()
			snapshot := append([]runengine.Configuration(nil), s.runConfigs...)
			s.mu.Unlock()

			return map[string]any{
				"deletedId":      removed.ID,
				"deletedName":    removed.Name,
				"configurations": snapshot,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.reorderConfigurations",
		Summary:     "Reorder Run/Debug Configurations shown in the top toolbar dropdown",
		ParamSchema: `{"ids": ["string"]}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				IDs []string `json:"ids"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if len(p.IDs) == 0 {
				return nil, fmt.Errorf("%w: ids is required", ErrInvalidParams)
			}

			s.mu.Lock()
			byID := make(map[string]runengine.Configuration, len(s.runConfigs))
			for _, c := range s.runConfigs {
				byID[c.ID] = c
			}
			reordered := make([]runengine.Configuration, 0, len(s.runConfigs))
			used := make(map[string]bool, len(s.runConfigs))
			for _, id := range p.IDs {
				if c, ok := byID[id]; ok && !used[id] {
					reordered = append(reordered, c)
					used[id] = true
				}
			}
			for _, c := range s.runConfigs {
				if !used[c.ID] {
					reordered = append(reordered, c)
				}
			}
			s.runConfigs = reordered
			s.saveRunConfigsToDiskLocked()
			snapshot := append([]runengine.Configuration(nil), s.runConfigs...)
			s.mu.Unlock()

			return map[string]any{
				"configurations": snapshot,
			}, nil
		},
	})
}

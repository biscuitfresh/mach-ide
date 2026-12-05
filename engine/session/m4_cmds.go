package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"mach.dev/engine/protocol"
	"mach.dev/engine/vfs"
)

func registerM4KeymapAndJobCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "keymap.get",
		Summary:     "Return active keymap preset, custom shortcut overrides, effective bindings, and conflicts",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			profile := buildKeymapProfile(s.keymap)
			s.mu.RUnlock()
			return profile, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "keymap.setPreset",
		Summary:     "Switch Mach's active keymap preset (intellij|vscode|macos|eclipse) and persist to .mach/keymap.json",
		ParamSchema: `{"preset": "intellij|vscode|macos|eclipse"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Preset string `json:"preset"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if err := validateKeymapPreset(p.Preset); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.mu.Lock()
			s.keymap.Preset = p.Preset
			kmCopy := persistedKeymap{
				Preset:    s.keymap.Preset,
				Overrides: make(map[string]string, len(s.keymap.Overrides)),
			}
			for k, v := range s.keymap.Overrides {
				kmCopy.Overrides[k] = v
			}
			rootDir := s.workspace.RootDir
			profile := buildKeymapProfile(s.keymap)
			s.mu.Unlock()

			if rootDir != "" {
				if err := s.saveKeymapToDisk(rootDir, kmCopy); err != nil {
					return nil, err
				}
			}
			return profile, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "keymap.setBinding",
		Summary:     "Set or reset a custom keyboard shortcut for an actionId and persist to .mach/keymap.json",
		ParamSchema: `{"actionId": "string", "shortcut": "string (empty resets to preset default)"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ActionID string `json:"actionId"`
				Shortcut string `json:"shortcut"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			actionID := strings.TrimSpace(p.ActionID)
			if actionID == "" || !knownKeymapAction(s.registry, actionID) {
				return nil, fmt.Errorf("%w: unknown actionId %q", ErrInvalidParams, p.ActionID)
			}
			shortcut := strings.TrimSpace(p.Shortcut)
			if err := validateShortcut(shortcut); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}

			s.mu.Lock()
			if s.keymap.Overrides == nil {
				s.keymap.Overrides = make(map[string]string)
			}
			if shortcut == "" {
				delete(s.keymap.Overrides, actionID)
			} else {
				s.keymap.Overrides[actionID] = shortcut
			}
			kmCopy := persistedKeymap{
				Preset:    s.keymap.Preset,
				Overrides: make(map[string]string, len(s.keymap.Overrides)),
			}
			for k, v := range s.keymap.Overrides {
				kmCopy.Overrides[k] = v
			}
			rootDir := s.workspace.RootDir
			profile := buildKeymapProfile(s.keymap)
			s.mu.Unlock()

			if rootDir != "" {
				if err := s.saveKeymapToDisk(rootDir, kmCopy); err != nil {
					return nil, err
				}
			}
			return profile, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "jobs.list",
		Summary:     "List active and recent background Engine JobPool jobs with progress and cancellation telemetry",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			jobs := s.jobPool.List()
			return map[string]any{
				"jobs":  jobs,
				"count": len(jobs),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "jobs.startIndex",
		Summary:     "Submit a cancellable background StubIndex + trigram workspace indexing job to the Engine JobPool",
		ParamSchema: `{"rootDir": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				RootDir string `json:"rootDir"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			rootDir := strings.TrimSpace(p.RootDir)
			if rootDir == "" {
				rootDir = s.workspace.RootDir
			}
			s.mu.RUnlock()
			if rootDir == "" {
				return nil, fmt.Errorf("%w: rootDir is required when no workspace is open", ErrInvalidParams)
			}
			cleanRoot := filepath.Clean(rootDir)
			job := s.jobPool.Submit("index", "Index "+filepath.Base(cleanRoot), func(tok *protocol.CancelToken, report func(float64)) error {
				report(0.1)
				_, err := s.stubIndex.IndexWorkspaceCancelable(s.fsys, cleanRoot, nil, tok)
				if err != nil {
					return err
				}
				if tok.IsCancelled() {
					return nil
				}
				report(0.9)
				if _, isOSFS := s.fsys.(*vfs.OSFS); isOSFS && s.stubIndex.NeedsSave() {
					_ = s.stubIndex.SaveFile(filepath.Join(cleanRoot, ".mach", "index", "mach.idx"))
				}
				return nil
			})
			return job, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "jobs.cancel",
		Summary:     "Cooperatively cancel a running background Engine job via CancelToken",
		ParamSchema: `{"jobId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				JobID string `json:"jobId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.JobID) == "" {
				return nil, fmt.Errorf("%w: jobId is required", ErrInvalidParams)
			}
			info, ok := s.jobPool.Cancel(p.JobID)
			if !ok {
				return nil, fmt.Errorf("%w: unknown jobId %q", ErrInvalidParams, p.JobID)
			}
			return info, nil
		},
	})
}

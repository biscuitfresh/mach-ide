package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// OpenTabState persists one open editor tab and its last known cursor coordinates.
type OpenTabState struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// WorkspaceState persists open editor tabs and active file per workspace in
// `.mach/workspace-state.json` so restarting Mach restores the exact editing session.
type WorkspaceState struct {
	OpenFiles  []OpenTabState `json:"openFiles"`
	ActivePath string         `json:"activePath"`
}

func workspaceStateFilePath(rootDir string) string {
	return filepath.Join(rootDir, ".mach", "workspace-state.json")
}

func (s *Session) loadWorkspaceState(rootDir string) WorkspaceState {
	empty := WorkspaceState{OpenFiles: []OpenTabState{}}
	if strings.TrimSpace(rootDir) == "" {
		return empty
	}
	raw, err := s.fsys.ReadFile(workspaceStateFilePath(rootDir), 512<<10)
	if err != nil {
		return empty
	}
	var st WorkspaceState
	if err := json.Unmarshal(raw, &st); err != nil {
		return empty
	}
	if st.OpenFiles == nil {
		st.OpenFiles = []OpenTabState{}
	}
	return st
}

func registerWorkspaceStateCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "workspace.getState",
		Summary:     "Load persisted open editor tabs and cursor positions for the active workspace (.mach/workspace-state.json)",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			rootDir := s.workspace.RootDir
			s.mu.RUnlock()
			return s.loadWorkspaceState(rootDir), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.saveState",
		Summary:     "Persist open editor tabs and active file cursor positions for the active workspace (.mach/workspace-state.json)",
		ParamSchema: `{"openFiles": [{"path": "string", "line": "int", "col": "int"}], "activePath": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var st WorkspaceState
			if err := decodeStrict(raw, &st); err != nil {
				return nil, err
			}
			if len(st.OpenFiles) > 64 {
				return nil, fmt.Errorf("%w: openFiles exceeds maximum of 64 tabs", ErrInvalidParams)
			}
			if strings.ContainsRune(st.ActivePath, '\x00') {
				return nil, fmt.Errorf("%w: invalid activePath", ErrInvalidParams)
			}
			cleaned := make([]OpenTabState, 0, len(st.OpenFiles))
			seen := make(map[string]bool, len(st.OpenFiles))
			for _, f := range st.OpenFiles {
				p := strings.TrimSpace(f.Path)
				if p == "" {
					continue
				}
				if strings.ContainsRune(p, '\x00') {
					return nil, fmt.Errorf("%w: invalid tab path", ErrInvalidParams)
				}
				cleanPath := filepath.Clean(p)
				if seen[cleanPath] {
					continue
				}
				seen[cleanPath] = true
				ln := f.Line
				if ln < 0 {
					ln = 0
				}
				col := f.Col
				if col < 0 {
					col = 0
				}
				cleaned = append(cleaned, OpenTabState{
					Path: cleanPath,
					Line: ln,
					Col:  col,
				})
			}
			active := strings.TrimSpace(st.ActivePath)
			if active != "" {
				active = filepath.Clean(active)
			}
			out := WorkspaceState{
				OpenFiles:  cleaned,
				ActivePath: active,
			}

			s.mu.RLock()
			rootDir := s.workspace.RootDir
			s.mu.RUnlock()
			if strings.TrimSpace(rootDir) != "" {
				if data, err := json.MarshalIndent(out, "", "  "); err == nil {
					_, _ = s.fsys.WriteFileAtomic(
						workspaceStateFilePath(rootDir),
						append(data, '\n'),
						"workspace.saveState",
					)
				}
			}
			return out, nil
		},
	})
}

package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mach.dev/engine/vcs"
)

func (s *Session) workspaceRoot() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.workspace.RootDir
}

func registerTier2VCSCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "vcs.stashList",
		Summary:     "List all Git stashes in the active workspace repository",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			rootDir := s.workspaceRoot()
			if rootDir == "" {
				return map[string]any{"stashes": []vcs.StashEntry{}, "count": 0}, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stashes, err := vcs.StashList(ctx, rootDir)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"stashes": stashes,
				"count":   len(stashes),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.stashSave",
		Summary:     "Save current working-tree changes to the Git stash stack",
		ParamSchema: `{"message": "optional string", "includeUntracked": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Message          string `json:"message"`
				IncludeUntracked bool   `json:"includeUntracked"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			rootDir := s.workspaceRoot()
			if rootDir == "" {
				return nil, fmt.Errorf("%w: open a workspace first", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			out, err := vcs.StashSave(ctx, rootDir, p.Message, p.IncludeUntracked)
			if err != nil {
				return nil, err
			}
			stashes, _ := vcs.StashList(ctx, rootDir)
			if stashes == nil {
				stashes = []vcs.StashEntry{}
			}
			return map[string]any{
				"saved":   true,
				"output":  out,
				"stashes": stashes,
				"count":   len(stashes),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.stashPop",
		Summary:     "Apply and pop a Git stash entry back onto the working tree",
		ParamSchema: `{"ref": "optional string (default stash@{0})"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Ref string `json:"ref"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			rootDir := s.workspaceRoot()
			if rootDir == "" {
				return nil, fmt.Errorf("%w: open a workspace first", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			out, err := vcs.StashPop(ctx, rootDir, p.Ref)
			if err != nil {
				return nil, err
			}
			stashes, _ := vcs.StashList(ctx, rootDir)
			if stashes == nil {
				stashes = []vcs.StashEntry{}
			}
			return map[string]any{
				"popped":  true,
				"output":  out,
				"stashes": stashes,
				"count":   len(stashes),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.stashDrop",
		Summary:     "Drop a Git stash entry permanently",
		ParamSchema: `{"ref": "optional string (default stash@{0})"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Ref string `json:"ref"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			rootDir := s.workspaceRoot()
			if rootDir == "" {
				return nil, fmt.Errorf("%w: open a workspace first", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			out, err := vcs.StashDrop(ctx, rootDir, p.Ref)
			if err != nil {
				return nil, err
			}
			stashes, _ := vcs.StashList(ctx, rootDir)
			if stashes == nil {
				stashes = []vcs.StashEntry{}
			}
			return map[string]any{
				"dropped": true,
				"output":  out,
				"stashes": stashes,
				"count":   len(stashes),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.blame",
		Summary:     "Return per-line Git blame authorship annotations for a file or specific line",
		ParamSchema: `{"path": "string", "line": "optional int (1-based)"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path string `json:"path"`
				Line int    `json:"line"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" {
				return nil, fmt.Errorf("%w: path is required", ErrInvalidParams)
			}
			if p.Line < 0 {
				return nil, fmt.Errorf("%w: line must be >= 0", ErrInvalidParams)
			}
			rootDir := s.workspaceRoot()
			if rootDir == "" {
				return map[string]any{"path": p.Path, "lines": []vcs.BlameLine{}, "count": 0}, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			lines, err := vcs.BlameFile(ctx, rootDir, p.Path)
			if err != nil {
				return map[string]any{
					"path":  p.Path,
					"lines": []vcs.BlameLine{},
					"count": 0,
					"error": err.Error(),
				}, nil
			}
			if p.Line > 0 {
				var matched *vcs.BlameLine
				for i := range lines {
					if lines[i].Line == p.Line {
						matched = &lines[i]
						break
					}
				}
				return map[string]any{
					"path":  p.Path,
					"line":  matched,
					"lines": lines,
					"count": len(lines),
				}, nil
			}
			return map[string]any{
				"path":  p.Path,
				"lines": lines,
				"count": len(lines),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.sideBySideDiff",
		Summary:     "Return aligned side-by-side left/right diff rows and structured hunks for a modified file",
		ParamSchema: `{"path": "string", "staged": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path   string `json:"path"`
				Staged bool   `json:"staged"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" {
				return nil, fmt.Errorf("%w: path is required", ErrInvalidParams)
			}
			rootDir := s.workspaceRoot()
			if rootDir == "" {
				return nil, fmt.Errorf("%w: open a workspace first", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			return vcs.SideBySideDiff(ctx, rootDir, p.Path, p.Staged)
		},
	})
}

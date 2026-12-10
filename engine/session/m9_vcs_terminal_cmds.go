package session

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/ops"
	"mach.dev/engine/terminal"
	"mach.dev/engine/text"
	"mach.dev/engine/vcs"
)

func (s *Session) requireWorkspaceRoot() (string, error) {
	s.mu.RLock()
	root := s.workspace.RootDir
	s.mu.RUnlock()
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: no workspace is open", ErrInvalidParams)
	}
	return root, nil
}

func (s *Session) reloadCleanOpenBuffersFromDisk() {
	s.mu.RLock()
	type docEntry struct {
		id   doc.DocID
		path string
	}
	candidates := make([]docEntry, 0, len(s.docs))
	for id, snap := range s.docs {
		if !snap.Dirty && snap.Path != "" {
			candidates = append(candidates, docEntry{id: id, path: snap.Path})
		}
	}
	s.mu.RUnlock()

	for _, c := range candidates {
		updatedBytes, err := s.fsys.ReadFile(c.path, 32<<20)
		if err != nil {
			continue
		}
		nextRope, err := text.NewRopeFromBytes(updatedBytes)
		if err != nil {
			continue
		}
		s.mu.Lock()
		if before, ok := s.docs[c.id]; ok && !before.Dirty && before.Rope.String() != nextRope.String() {
			after := before.RebaseAfterEdit(nextRope, 0, before.Rope.ByteLen(), nextRope.ByteLen())
			after.Dirty = false
			s.docs[before.ID] = after
			s.rebuildSyntaxTreeLocked(after)
		}
		s.mu.Unlock()
	}
}

func registerM9VCSAndTerminalCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "vcs.status",
		Summary:     "Inspect Git branch, staged/unstaged/untracked files, and merge conflicts",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			root := s.workspace.RootDir
			s.mu.RUnlock()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return vcs.Status(ctx, root), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.diff",
		Summary:     "Compute Myers inline diff hunks and gutter markers for a workspace file",
		ParamSchema: `{"path": "string", "staged": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path   string `json:"path"`
				Staged bool   `json:"staged"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" {
				return nil, fmt.Errorf("%w: path is required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res, err := vcs.FileDiff(ctx, root, p.Path, p.Staged)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return res, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.stage",
		Summary:     "Stage or unstage whole files or a single diff hunk into the Git index",
		ParamSchema: `{"paths": "optional []string", "path": "optional string", "hunkIndex": "optional int", "unstage": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Paths     []string `json:"paths"`
				Path      string   `json:"path"`
				HunkIndex *int     `json:"hunkIndex"`
				Unstage   bool     `json:"unstage"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			if p.HunkIndex != nil {
				if strings.TrimSpace(p.Path) == "" {
					return nil, fmt.Errorf("%w: path is required when staging a hunk", ErrInvalidParams)
				}
				if p.Unstage {
					return nil, fmt.Errorf("%w: unstaging individual hunks is not supported; pass unstage with path", ErrInvalidParams)
				}
				if err := vcs.StageHunk(ctx, root, p.Path, *p.HunkIndex); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
				absStage := p.Path
				if !filepath.IsAbs(absStage) {
					absStage = filepath.Join(root, filepath.FromSlash(p.Path))
				}
				_, _, _ = s.computeAndCacheGitGutter(root, absStage, false, "")
				return vcs.Status(ctx, root), nil
			}

			targets := append([]string(nil), p.Paths...)
			if strings.TrimSpace(p.Path) != "" {
				targets = append(targets, p.Path)
			}
			if len(targets) == 0 {
				return nil, fmt.Errorf("%w: path or paths is required", ErrInvalidParams)
			}
			if p.Unstage {
				if err := vcs.Unstage(ctx, root, targets); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
			} else {
				if err := vcs.Stage(ctx, root, targets); err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
			}
			return vcs.Status(ctx, root), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.rollbackHunk",
		Summary:     "Roll back a single working-tree Git diff hunk and reload any matching open buffer",
		ParamSchema: `{"path": "string", "hunkIndex": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path      string `json:"path"`
				HunkIndex int    `json:"hunkIndex"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" || p.HunkIndex < 0 {
				return nil, fmt.Errorf("%w: path and non-negative hunkIndex are required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := vcs.RollbackHunk(ctx, root, p.Path, p.HunkIndex); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}

			// Rebase matching open buffer if present.
			absPath := p.Path
			if !filepath.IsAbs(absPath) {
				absPath = filepath.Join(root, filepath.FromSlash(p.Path))
			}
			absPath = filepath.Clean(absPath)
			if updatedBytes, rErr := s.fsys.ReadFile(absPath, 32<<20); rErr == nil {
				if nextRope, rpErr := text.NewRopeFromBytes(updatedBytes); rpErr == nil {
					s.mu.Lock()
					if before, ok := s.docs[doc.DocID(absPath)]; ok {
						after := before.RebaseAfterEdit(nextRope, 0, before.Rope.ByteLen(), nextRope.ByteLen())
						after.Dirty = false
						s.docs[before.ID] = after
						s.rebuildSyntaxTreeLocked(after)
						s.history.Push(ops.Transaction{
							Label: "Rollback Git Hunk",
							Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
						})
					}
					s.mu.Unlock()
				}
			}

			diffRes, _, _ := s.computeAndCacheGitGutter(root, absPath, false, "")
			return map[string]any{
				"rolledBack": true,
				"path":       p.Path,
				"diff":       diffRes,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.commit",
		Summary:     "Commit staged Git changes with a commit message",
		ParamSchema: `{"message": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Message string `json:"message"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Message) == "" {
				return nil, fmt.Errorf("%w: message is required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			entry, err := vcs.Commit(ctx, root, p.Message)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return entry, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.log",
		Summary:     "Return Git commit log graph entries with parent hashes and lane indices",
		ParamSchema: `{"limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Limit int `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Limit < 0 || p.Limit > 200 {
				return nil, fmt.Errorf("%w: limit must be in 0..200", ErrInvalidParams)
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			entries, err := vcs.Log(ctx, root, p.Limit)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return map[string]any{
				"commits": entries,
				"count":   len(entries),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.threeWayMerge",
		Summary:     "Inspect or resolve IntelliJ-style 3-way Git merge conflicts across workspace files",
		ParamSchema: `{"path": "optional string", "docId": "optional string", "resolutions": "optional map[string]MergeResolution", "apply": "optional bool", "stageAfter": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path        string                         `json:"path"`
				DocID       string                         `json:"docId"`
				Resolutions map[string]vcs.MergeResolution `json:"resolutions"`
				Apply       bool                           `json:"apply"`
				StageAfter  bool                           `json:"stageAfter"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}

			target := strings.TrimSpace(p.DocID)
			if target == "" {
				target = strings.TrimSpace(p.Path)
			}

			// Inspection mode across the whole repository when no specific file is targeted.
			if target == "" {
				s.mu.RLock()
				root := s.workspace.RootDir
				s.mu.RUnlock()
				if root == "" {
					return map[string]any{
						"conflicts": []vcs.MergeDocument{},
						"count":     0,
					}, nil
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				docs, err := vcs.InspectConflicts(ctx, root)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"conflicts": docs,
					"count":     len(docs),
				}, nil
			}

			// Resolve target path against open buffers or workspace root.
			s.mu.RLock()
			root := s.workspace.RootDir
			openSnap, isOpen := s.docs[doc.DocID(target)]
			if !isOpen && !filepath.IsAbs(target) && root != "" {
				absCandidate := filepath.Clean(filepath.Join(root, filepath.FromSlash(target)))
				if sn, ok := s.docs[doc.DocID(absCandidate)]; ok {
					openSnap = sn
					isOpen = true
				}
			}
			s.mu.RUnlock()

			absPath := target
			if isOpen {
				absPath = openSnap.Path
			} else if !filepath.IsAbs(absPath) && root != "" {
				absPath = filepath.Join(root, filepath.FromSlash(absPath))
			}
			absPath = filepath.Clean(absPath)

			var content string
			if isOpen {
				content = openSnap.Rope.String()
			} else {
				b, err := s.fsys.ReadFile(absPath, 32<<20)
				if err != nil {
					return nil, err
				}
				content = string(b)
			}

			mergeDoc := vcs.ParseConflictMarkers(absPath, content)
			if len(p.Resolutions) == 0 {
				return map[string]any{
					"document": mergeDoc,
					"applied":  false,
				}, nil
			}

			parsedRes := make(map[int]vcs.MergeResolution, len(p.Resolutions))
			for k, v := range p.Resolutions {
				idx, convErr := strconv.Atoi(k)
				if convErr != nil || idx < 0 {
					return nil, fmt.Errorf("%w: invalid conflict index %q", ErrInvalidParams, k)
				}
				parsedRes[idx] = v
			}

			resolved, err := vcs.ResolveConflict(mergeDoc, parsedRes)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}

			staged := false
			if p.Apply {
				nextRope, err := text.NewRope(resolved.MergedText)
				if err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
				mergedBytes := []byte(resolved.MergedText)
				s.setDocDiskBaselineByPath(absPath, mergedBytes)
				if _, err := s.fsys.WriteFileAtomic(absPath, mergedBytes, "vcs.threeWayMerge"); err != nil {
					return nil, err
				}
				s.mu.Lock()
				if before, ok := s.docs[doc.DocID(absPath)]; ok {
					after := before.RebaseAfterEdit(nextRope, 0, before.Rope.ByteLen(), nextRope.ByteLen())
					after.Dirty = false
					s.docs[before.ID] = after
					s.rebuildSyntaxTreeLocked(after)
					s.history.Push(ops.Transaction{
						Label: "Resolve 3-Way Merge Conflicts",
						Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
					})
				}
				s.mu.Unlock()

				if p.StageAfter && resolved.AllResolved && root != "" {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					if stErr := vcs.Stage(ctx, root, []string{absPath}); stErr == nil {
						staged = true
					}
					cancel()
				}
			}

			return map[string]any{
				"document":        mergeDoc,
				"mergedText":      resolved.MergedText,
				"resolvedCount":   resolved.ResolvedCount,
				"unresolvedCount": resolved.UnresolvedCount,
				"allResolved":     resolved.AllResolved,
				"applied":         p.Apply,
				"staged":          staged,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.branches",
		Summary:     "List local and remote Git branches along with current branch and merge state",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res, err := vcs.ListBranches(ctx, root)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return res, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.init",
		Summary:     "Initialize a new Git repository in the active workspace with an optional initial branch name",
		ParamSchema: `{"branch": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Branch string `json:"branch"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st, err := vcs.InitRepository(ctx, root, p.Branch)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return map[string]any{
				"initialized": st.IsRepo,
				"branch":      st.Branch,
				"status":      st,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.checkout",
		Summary:     "Switch to an existing Git branch or create and switch to a new branch",
		ParamSchema: `{"branch": "string", "create": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Branch string `json:"branch"`
				Create bool   `json:"create"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Branch) == "" {
				return nil, fmt.Errorf("%w: branch is required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st, err := vcs.CheckoutBranch(ctx, root, p.Branch, p.Create)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.reloadCleanOpenBuffersFromDisk()
			return map[string]any{
				"branch":  st.Branch,
				"created": p.Create,
				"status":  st,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.merge",
		Summary:     "Merge a Git branch into the current branch with diff3 conflict markers or abort an active merge",
		ParamSchema: `{"branch": "optional string", "abort": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Branch string `json:"branch"`
				Abort  bool   `json:"abort"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			if !p.Abort && strings.TrimSpace(p.Branch) == "" {
				return nil, fmt.Errorf("%w: branch or abort=true is required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			res, err := vcs.MergeBranch(ctx, root, p.Branch, p.Abort)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.reloadCleanOpenBuffersFromDisk()
			st := vcs.Status(ctx, root)
			var conflicts []vcs.MergeDocument
			if res.HasConflicts {
				conflicts, _ = vcs.InspectConflicts(ctx, root)
			}
			if conflicts == nil {
				conflicts = []vcs.MergeDocument{}
			}
			return map[string]any{
				"result":    res,
				"status":    st,
				"conflicts": conflicts,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.remotes",
		Summary:     "List, add, update (set-url), or remove Git remotes for the active workspace",
		ParamSchema: `{"action": "optional list|add|set-url|remove", "name": "optional string", "url": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Action string `json:"action"`
				Name   string `json:"name"`
				URL    string `json:"url"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			res, err := vcs.ManageRemote(ctx, root, p.Action, p.Name, p.URL)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return res, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.push",
		Summary:     "Push the current or specified Git branch to a configured remote",
		ParamSchema: `{"remote": "optional string", "branch": "optional string", "setUpstream": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Remote      string `json:"remote"`
				Branch      string `json:"branch"`
				SetUpstream bool   `json:"setUpstream"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			res, err := vcs.Push(ctx, root, p.Remote, p.Branch, p.SetUpstream)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			st := vcs.Status(ctx, root)
			return map[string]any{
				"result": res,
				"status": st,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.pull",
		Summary:     "Pull changes from a configured Git remote into the current branch",
		ParamSchema: `{"remote": "optional string", "branch": "optional string", "rebase": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Remote string `json:"remote"`
				Branch string `json:"branch"`
				Rebase bool   `json:"rebase"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			res, err := vcs.Pull(ctx, root, p.Remote, p.Branch, p.Rebase)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.reloadCleanOpenBuffersFromDisk()
			st := vcs.Status(ctx, root)
			return map[string]any{
				"result": res,
				"status": st,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.fetch",
		Summary:     "Fetch refs and objects from one or all configured Git remotes",
		ParamSchema: `{"remote": "optional string", "prune": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Remote string `json:"remote"`
				Prune  bool   `json:"prune"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			root, err := s.requireWorkspaceRoot()
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			res, err := vcs.Fetch(ctx, root, p.Remote, p.Prune)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			st := vcs.Status(ctx, root)
			return map[string]any{
				"result": res,
				"status": st,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.clone",
		Summary:     "Clone a Git repository URL into a local target directory",
		ParamSchema: `{"url": "string", "targetDir": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				URL       string `json:"url"`
				TargetDir string `json:"targetDir"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.URL) == "" || strings.TrimSpace(p.TargetDir) == "" {
				return nil, fmt.Errorf("%w: url and targetDir are required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			res, err := vcs.CloneRepository(ctx, p.URL, p.TargetDir)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return res, nil
		},
	})

	// Integrated Terminal commands
	reg.Register(CommandSpec{
		ID:          "terminal.open",
		Summary:     "Start an integrated terminal shell session in the workspace",
		ParamSchema: `{"workingDir": "optional string", "shell": "optional string", "cols": "optional int", "rows": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir string `json:"workingDir"`
				Shell      string `json:"shell"`
				Cols       int    `json:"cols"`
				Rows       int    `json:"rows"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			s.mu.RUnlock()
			if workDir == "" {
				return nil, fmt.Errorf("%w: workingDir is required when no workspace is open", ErrInvalidParams)
			}
			info, err := s.terminals.Open(terminal.SessionSpec{
				WorkingDir: filepath.Clean(workDir),
				Shell:      p.Shell,
				Cols:       p.Cols,
				Rows:       p.Rows,
			})
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return info, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "terminal.write",
		Summary:     "Write command or input text to a running integrated terminal session",
		ParamSchema: `{"sessionId": "string", "input": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				SessionID string `json:"sessionId"`
				Input     string `json:"input"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.SessionID) == "" {
				return nil, fmt.Errorf("%w: sessionId is required", ErrInvalidParams)
			}
			if err := s.terminals.Write(p.SessionID, p.Input); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return map[string]any{"sessionId": p.SessionID, "writtenBytes": len(p.Input)}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "terminal.read",
		Summary:     "Read raw PTY output stream (base64) and VT-cleaned scrollback lines with clickable Go/Dart/Java stack links",
		ParamSchema: `{"sessionId": "string", "since": "optional int", "rawSince": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				SessionID string `json:"sessionId"`
				Since     int    `json:"since"`
				RawSince  int    `json:"rawSince"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.SessionID) == "" || p.Since < 0 || p.RawSince < 0 {
				return nil, fmt.Errorf("%w: sessionId and non-negative since/rawSince are required", ErrInvalidParams)
			}
			res, err := s.terminals.ReadWithRaw(p.SessionID, p.Since, p.RawSince)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return res, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "terminal.resize",
		Summary:     "Resize an integrated terminal VT grid (cols x rows)",
		ParamSchema: `{"sessionId": "string", "cols": "int", "rows": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				SessionID string `json:"sessionId"`
				Cols      int    `json:"cols"`
				Rows      int    `json:"rows"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.SessionID) == "" {
				return nil, fmt.Errorf("%w: sessionId is required", ErrInvalidParams)
			}
			info, err := s.terminals.Resize(p.SessionID, p.Cols, p.Rows)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return info, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "terminal.close",
		Summary:     "Close and terminate a running integrated terminal session",
		ParamSchema: `{"sessionId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				SessionID string `json:"sessionId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.SessionID) == "" {
				return nil, fmt.Errorf("%w: sessionId is required", ErrInvalidParams)
			}
			if err := s.terminals.Close(p.SessionID); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return map[string]any{"sessionId": p.SessionID, "closed": true}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "terminal.resolveLink",
		Summary:     "Resolve a clicked Go panic path or Dart package: URI stack link and optionally open it at line/col",
		ParamSchema: `{"path": "string", "line": "int", "col": "optional int", "open": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path string `json:"path"`
				Line int    `json:"line"`
				Col  int    `json:"col"`
				Open *bool  `json:"open"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" || p.Line < 1 {
				return nil, fmt.Errorf("%w: path and line >= 1 are required", ErrInvalidParams)
			}
			s.mu.RLock()
			root := s.workspace.RootDir
			s.mu.RUnlock()

			resolvedPath, ln, col, exists := terminal.ResolveStackLink(root, p.Path, p.Line, p.Col)
			shouldOpen := p.Open == nil || *p.Open
			opened := false
			if exists && shouldOpen {
				if openRaw, mErr := json.Marshal(map[string]any{"path": resolvedPath}); mErr == nil {
					if _, oErr := s.Dispatch("doc.open", openRaw); oErr == nil {
						opened = true
						s.mu.Lock()
						if snap, ok := s.docs[doc.DocID(resolvedPath)]; ok {
							targetLine0 := min(max(0, ln-1), snap.Rope.LineCount()-1)
							lineTxt, _ := snap.Rope.LineText(targetLine0)
							targetCol0 := min(max(0, col-1), len(lineTxt))
							if off, lcErr := snap.Rope.LineColToByte(text.LineCol{Line: targetLine0, Col: targetCol0}); lcErr == nil {
								snap.Selections = []doc.Selection{{AnchorOffset: off, HeadOffset: off}}
								s.docs[snap.ID] = snap
							}
						}
						s.mu.Unlock()
					}
				}
			}
			return map[string]any{
				"resolvedPath": resolvedPath,
				"line":         ln,
				"col":          col,
				"exists":       exists,
				"opened":       opened,
			}, nil
		},
	})
}

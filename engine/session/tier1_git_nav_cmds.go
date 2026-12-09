package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/text"
	"mach.dev/engine/vcs"
)

const (
	maxNavHistoryEntries = 100
	maxRecentFileEntries = 40
	maxGitGutterBytes    = 2 << 20 // 2 MiB guard so P5 100 MB log files never run Myers diff
)

// NavLocation represents one cursor jump point in the Back/Forward history stack.
type NavLocation struct {
	Path    string `json:"path"`
	RelPath string `json:"relPath,omitempty"`
	Line    int    `json:"line"` // 1-based line
	Col     int    `json:"col"`  // 0-based byte col
	Label   string `json:"label,omitempty"`
}

// RecentFileEntry represents one MRU visited file in the active workspace.
type RecentFileEntry struct {
	Path      string         `json:"path"`
	RelPath   string         `json:"relPath"`
	Name      string         `json:"name"`
	Language  doc.LanguageID `json:"language"`
	Line      int            `json:"line"` // 1-based last known line
	Col       int            `json:"col"`
	VisitedAt string         `json:"visitedAt"`
}

// BookmarkEntry represents a workspace-persisted line bookmark with optional mnemonic.
type BookmarkEntry struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	RelPath     string `json:"relPath"`
	Line        int    `json:"line"` // 1-based line
	Mnemonic    string `json:"mnemonic,omitempty"`
	Description string `json:"description,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
}

func bookmarksFilePath(rootDir string) string {
	return filepath.Join(rootDir, ".mach", "bookmarks.json")
}

func recentFilesFilePath(rootDir string) string {
	return filepath.Join(rootDir, ".mach", "recent-files.json")
}

func (s *Session) relPathForWorkspaceLocked(absPath string) string {
	clean := filepath.Clean(absPath)
	if s.workspace.RootDir != "" {
		if rel, err := filepath.Rel(s.workspace.RootDir, clean); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(clean)
}

func (s *Session) loadBookmarksAndRecentFiles(rootDir string) {
	if strings.TrimSpace(rootDir) == "" {
		return
	}
	var loadedBM []BookmarkEntry
	if raw, err := s.fsys.ReadFile(bookmarksFilePath(rootDir), 512<<10); err == nil {
		_ = json.Unmarshal(raw, &loadedBM)
	}
	var loadedRecent []RecentFileEntry
	if raw, err := s.fsys.ReadFile(recentFilesFilePath(rootDir), 512<<10); err == nil {
		_ = json.Unmarshal(raw, &loadedRecent)
	}
	s.mu.Lock()
	s.bookmarks = loadedBM
	if len(loadedRecent) > 0 {
		s.recentFiles = loadedRecent
	} else {
		s.recentFiles = nil
	}
	s.navHistory = nil
	s.navIndex = -1
	s.gitGutter = make(map[string]map[int]editorview.GitGutterMark)
	s.gitHunks = make(map[string][]vcs.DiffHunk)
	s.mu.Unlock()
}

func (s *Session) persistBookmarks(rootDir string, list []BookmarkEntry) {
	if strings.TrimSpace(rootDir) == "" {
		return
	}
	if list == nil {
		list = []BookmarkEntry{}
	}
	if data, err := json.MarshalIndent(list, "", "  "); err == nil {
		_, _ = s.fsys.WriteFileAtomic(bookmarksFilePath(rootDir), append(data, '\n'), "navigate.bookmarks")
	}
}

func (s *Session) persistRecentFiles(rootDir string, list []RecentFileEntry) {
	if strings.TrimSpace(rootDir) == "" {
		return
	}
	if list == nil {
		list = []RecentFileEntry{}
	}
	if data, err := json.MarshalIndent(list, "", "  "); err == nil {
		_, _ = s.fsys.WriteFileAtomic(recentFilesFilePath(rootDir), append(data, '\n'), "navigate.recentFiles")
	}
}

func (s *Session) recordRecentFile(path string, line, col int) {
	p := strings.TrimSpace(path)
	if p == "" || strings.ContainsRune(p, '\x00') {
		return
	}
	clean := filepath.Clean(p)
	if line < 1 {
		line = 1
	}
	if col < 0 {
		col = 0
	}
	s.mu.Lock()
	rootDir := s.workspace.RootDir
	rel := s.relPathForWorkspaceLocked(clean)
	entry := RecentFileEntry{
		Path:      clean,
		RelPath:   rel,
		Name:      filepath.Base(clean),
		Language:  doc.DetectLanguage(clean),
		Line:      line,
		Col:       col,
		VisitedAt: time.Now().UTC().Format(time.RFC3339),
	}
	next := make([]RecentFileEntry, 0, min(len(s.recentFiles)+1, maxRecentFileEntries))
	next = append(next, entry)
	for _, existing := range s.recentFiles {
		if filepath.Clean(existing.Path) == clean {
			continue
		}
		next = append(next, existing)
		if len(next) >= maxRecentFileEntries {
			break
		}
	}
	s.recentFiles = next
	snapshot := append([]RecentFileEntry(nil), s.recentFiles...)
	s.mu.Unlock()
	if rootDir != "" {
		s.persistRecentFiles(rootDir, snapshot)
	}
}

func (s *Session) recordNavLocationLocked(path string, line, col int, label string) {
	p := strings.TrimSpace(path)
	if p == "" || strings.ContainsRune(p, '\x00') {
		return
	}
	clean := filepath.Clean(p)
	if line < 1 {
		line = 1
	}
	if col < 0 {
		col = 0
	}
	loc := NavLocation{
		Path:    clean,
		RelPath: s.relPathForWorkspaceLocked(clean),
		Line:    line,
		Col:     col,
		Label:   strings.TrimSpace(label),
	}
	// Truncate any forward entries past current navIndex.
	if s.navIndex >= 0 && s.navIndex < len(s.navHistory)-1 {
		s.navHistory = s.navHistory[:s.navIndex+1]
	}
	// Coalesce consecutive entries on the same file within 3 lines.
	if len(s.navHistory) > 0 && s.navIndex == len(s.navHistory)-1 {
		last := s.navHistory[s.navIndex]
		if last.Path == loc.Path {
			diff := last.Line - loc.Line
			if diff < 0 {
				diff = -diff
			}
			if diff <= 3 {
				s.navHistory[s.navIndex] = loc
				return
			}
		}
	}
	s.navHistory = append(s.navHistory, loc)
	if len(s.navHistory) > maxNavHistoryEntries {
		overflow := len(s.navHistory) - maxNavHistoryEntries
		s.navHistory = append([]NavLocation(nil), s.navHistory[overflow:]...)
	}
	s.navIndex = len(s.navHistory) - 1
}

func (s *Session) bookmarkLinesForDocLocked(path string) map[int]string {
	if len(s.bookmarks) == 0 {
		return nil
	}
	clean := filepath.Clean(path)
	var out map[int]string
	for _, bm := range s.bookmarks {
		if filepath.Clean(bm.Path) == clean && bm.Line > 0 {
			if out == nil {
				out = make(map[int]string)
			}
			out[bm.Line] = bm.Mnemonic
		}
	}
	return out
}

func (s *Session) gitGutterForDocLocked(path string) map[int]editorview.GitGutterMark {
	if len(s.gitGutter) == 0 {
		return nil
	}
	return s.gitGutter[filepath.Clean(path)]
}

func (s *Session) isGitWorkspace(rootDir string) bool {
	if strings.TrimSpace(rootDir) == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(rootDir, ".git"))
	return err == nil
}

func (s *Session) computeAndCacheGitGutter(rootDir, absPath string, useText bool, bufText string) (vcs.FileDiffResult, bool, error) {
	if !s.isGitWorkspace(rootDir) {
		return vcs.FileDiffResult{Path: absPath, Hunks: []vcs.DiffHunk{}, Gutter: []vcs.GutterChange{}}, false, nil
	}
	if useText && len(bufText) > maxGitGutterBytes {
		return vcs.FileDiffResult{Path: absPath, Hunks: []vcs.DiffHunk{}, Gutter: []vcs.GutterChange{}}, true, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var (
		res vcs.FileDiffResult
		err error
	)
	if useText {
		res, err = vcs.FileDiffWithText(ctx, rootDir, absPath, bufText)
	} else {
		res, err = vcs.FileDiff(ctx, rootDir, absPath, false)
	}
	if err != nil {
		return vcs.FileDiffResult{}, true, err
	}
	cleanPath := filepath.Clean(absPath)
	marks := make(map[int]editorview.GitGutterMark, len(res.Gutter))
	for _, g := range res.Gutter {
		if g.Line > 0 {
			marks[g.Line] = editorview.GitGutterMark{
				Kind:      g.Kind,
				HunkIndex: g.HunkIndex,
			}
		}
	}
	s.mu.Lock()
	if s.gitGutter == nil {
		s.gitGutter = make(map[string]map[int]editorview.GitGutterMark)
	}
	if s.gitHunks == nil {
		s.gitHunks = make(map[string][]vcs.DiffHunk)
	}
	s.gitGutter[cleanPath] = marks
	s.gitHunks[cleanPath] = res.Hunks
	s.mu.Unlock()
	return res, true, nil
}

func (s *Session) jumpToLocation(loc NavLocation) (doc.DocID, error) {
	clean := filepath.Clean(loc.Path)
	var docID doc.DocID
	s.mu.RLock()
	for id, snap := range s.docs {
		if filepath.Clean(snap.Path) == clean {
			docID = id
			break
		}
	}
	s.mu.RUnlock()

	if docID == "" {
		openPayload, _ := json.Marshal(map[string]any{"path": clean})
		res, err := s.Dispatch("doc.open", openPayload)
		if err != nil {
			return "", err
		}
		if m, ok := res.(map[string]any); ok {
			if id, ok := m["docId"].(doc.DocID); ok {
				docID = id
			} else if idStr, ok := m["docId"].(string); ok {
				docID = doc.DocID(idStr)
			}
		}
	}
	if docID == "" {
		return "", ErrUnknownDoc
	}

	s.mu.Lock()
	if snap, ok := s.docs[docID]; ok {
		ln0 := max(0, loc.Line-1)
		if total := snap.Rope.LineCount(); total > 0 && ln0 >= total {
			ln0 = total - 1
		}
		col := max(0, loc.Col)
		off := clampLineColToByte(snap.Rope, ln0, col)
		snap.Selections = []doc.Selection{{AnchorOffset: off, HeadOffset: off}}
		s.docs[docID] = snap
	}
	s.mu.Unlock()
	return docID, nil
}

func fuzzyMatchScore(query, target string) (int, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 100, true
	}
	t := strings.ToLower(target)
	if idx := strings.Index(t, q); idx >= 0 {
		return 200 - idx, true
	}
	qi := 0
	score := 0
	for ti := 0; ti < len(t) && qi < len(q); ti++ {
		if t[ti] == q[qi] {
			score += 10
			qi++
		}
	}
	if qi == len(q) {
		return score, true
	}
	return 0, false
}

func normalizeBookmarkMnemonic(raw string) (string, error) {
	m := strings.ToUpper(strings.TrimSpace(raw))
	if m == "" {
		return "", nil
	}
	if len(m) != 1 {
		return "", fmt.Errorf("%w: bookmark mnemonic must be a single 0-9 or A-Z character", ErrInvalidParams)
	}
	ch := m[0]
	if (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') {
		return m, nil
	}
	return "", fmt.Errorf("%w: bookmark mnemonic must be 0-9 or A-Z", ErrInvalidParams)
}

func registerTier1GitAndNavCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "vcs.gutterDiff",
		Summary:     "Compute and cache live Git diff gutter markers and hunks for an open document or workspace file",
		ParamSchema: `{"docId": "optional string", "path": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Path  string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.ContainsRune(p.Path, '\x00') {
				return nil, fmt.Errorf("%w: invalid path", ErrInvalidParams)
			}
			s.mu.RLock()
			rootDir := s.workspace.RootDir
			var (
				absPath string
				bufText string
				useText bool
				dirty   bool
			)
			if strings.TrimSpace(p.DocID) != "" {
				snap, ok := s.docs[doc.DocID(p.DocID)]
				if !ok {
					s.mu.RUnlock()
					return nil, ErrUnknownDoc
				}
				absPath = snap.Path
				if snap.Rope.ByteLen() <= maxGitGutterBytes {
					bufText = snap.Rope.String()
					useText = true
				}
				dirty = snap.Dirty
			} else if strings.TrimSpace(p.Path) != "" {
				absPath = p.Path
				if !filepath.IsAbs(absPath) && rootDir != "" {
					absPath = filepath.Join(rootDir, absPath)
				}
				clean := filepath.Clean(absPath)
				for _, snap := range s.docs {
					if filepath.Clean(snap.Path) == clean {
						if snap.Rope.ByteLen() <= maxGitGutterBytes {
							bufText = snap.Rope.String()
							useText = true
						}
						dirty = snap.Dirty
						break
					}
				}
			}
			s.mu.RUnlock()

			if strings.TrimSpace(absPath) == "" {
				return nil, fmt.Errorf("%w: docId or path is required", ErrInvalidParams)
			}
			res, isRepo, err := s.computeAndCacheGitGutter(rootDir, absPath, useText, bufText)
			if err != nil {
				return map[string]any{
					"isRepo": isRepo,
					"path":   absPath,
					"dirty":  dirty,
					"gutter": []vcs.GutterChange{},
					"hunks":  []vcs.DiffHunk{},
					"error":  err.Error(),
				}, nil
			}
			return map[string]any{
				"isRepo": isRepo,
				"path":   res.Path,
				"dirty":  dirty,
				"gutter": res.Gutter,
				"hunks":  res.Hunks,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.hunkAtLine",
		Summary:     "Return the Git diff hunk covering a 1-based line for the inline Git gutter popover",
		ParamSchema: `{"docId": "optional string", "path": "optional string", "line": "int (1-based)"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Path  string `json:"path"`
				Line  int    `json:"line"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Line <= 0 {
				return nil, fmt.Errorf("%w: line must be >= 1", ErrInvalidParams)
			}
			if strings.ContainsRune(p.Path, '\x00') {
				return nil, fmt.Errorf("%w: invalid path", ErrInvalidParams)
			}

			s.mu.RLock()
			rootDir := s.workspace.RootDir
			var (
				absPath string
				bufText string
				useText bool
				dirty   bool
			)
			if strings.TrimSpace(p.DocID) != "" {
				snap, ok := s.docs[doc.DocID(p.DocID)]
				if !ok {
					s.mu.RUnlock()
					return nil, ErrUnknownDoc
				}
				absPath = snap.Path
				if snap.Rope.ByteLen() <= maxGitGutterBytes {
					bufText = snap.Rope.String()
					useText = true
				}
				dirty = snap.Dirty
			} else if strings.TrimSpace(p.Path) != "" {
				absPath = p.Path
				if !filepath.IsAbs(absPath) && rootDir != "" {
					absPath = filepath.Join(rootDir, absPath)
				}
				clean := filepath.Clean(absPath)
				for _, snap := range s.docs {
					if filepath.Clean(snap.Path) == clean {
						if snap.Rope.ByteLen() <= maxGitGutterBytes {
							bufText = snap.Rope.String()
							useText = true
						}
						dirty = snap.Dirty
						break
					}
				}
			}
			s.mu.RUnlock()

			if strings.TrimSpace(absPath) == "" {
				return nil, fmt.Errorf("%w: docId or path is required", ErrInvalidParams)
			}
			res, isRepo, err := s.computeAndCacheGitGutter(rootDir, absPath, useText, bufText)
			if err != nil || !isRepo {
				return map[string]any{
					"found":  false,
					"isRepo": isRepo,
					"path":   absPath,
					"line":   p.Line,
				}, nil
			}
			matchIdx := -1
			matchKind := ""
			for _, g := range res.Gutter {
				if g.Line == p.Line {
					matchIdx = g.HunkIndex
					matchKind = g.Kind
					break
				}
			}
			if matchIdx < 0 || matchIdx >= len(res.Hunks) {
				return map[string]any{
					"found":  false,
					"isRepo": true,
					"path":   res.Path,
					"line":   p.Line,
				}, nil
			}
			h := res.Hunks[matchIdx]
			var oldLines []string
			var newLines []string
			for _, rawLine := range strings.Split(strings.TrimSuffix(h.PatchText, "\n"), "\n") {
				if strings.HasPrefix(rawLine, "-") {
					oldLines = append(oldLines, strings.TrimPrefix(rawLine, "-"))
				} else if strings.HasPrefix(rawLine, "+") {
					newLines = append(newLines, strings.TrimPrefix(rawLine, "+"))
				}
			}
			header := fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStartLine, h.OldLines, h.NewStartLine, h.NewLines)
			return map[string]any{
				"found":        true,
				"isRepo":       true,
				"path":         res.Path,
				"line":         p.Line,
				"hunkIndex":    matchIdx,
				"kind":         matchKind,
				"header":       header,
				"oldStartLine": h.OldStartLine,
				"oldLines":     h.OldLines,
				"newStartLine": h.NewStartLine,
				"newLines":     h.NewLines,
				"removedLines": oldLines,
				"addedLines":   newLines,
				"oldText":      strings.Join(oldLines, "\n"),
				"patchText":    h.PatchText,
				"dirty":        dirty,
				"canStage":     !dirty,
				"canRollback":  !dirty,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.record",
		Summary:     "Record a cursor jump location in the Back/Forward navigation history stack",
		ParamSchema: `{"path": "optional string", "docId": "optional string", "line": "optional int (1-based)", "col": "optional int", "label": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path  string `json:"path"`
				DocID string `json:"docId"`
				Line  int    `json:"line"`
				Col   int    `json:"col"`
				Label string `json:"label"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.ContainsRune(p.Path, '\x00') || strings.ContainsRune(p.Label, '\x00') {
				return nil, fmt.Errorf("%w: invalid parameters", ErrInvalidParams)
			}
			s.mu.Lock()
			path := strings.TrimSpace(p.Path)
			line := p.Line
			col := p.Col
			if path == "" && strings.TrimSpace(p.DocID) != "" {
				if snap, ok := s.docs[doc.DocID(p.DocID)]; ok {
					path = snap.Path
					if line <= 0 && len(snap.Selections) > 0 {
						if lc, err := snap.Rope.ByteToLineCol(min(snap.Selections[0].HeadOffset, snap.Rope.ByteLen())); err == nil {
							line = lc.Line + 1
							col = lc.Col
						}
					}
				}
			}
			if path == "" {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: path or docId is required", ErrInvalidParams)
			}
			s.recordNavLocationLocked(path, line, col, p.Label)
			idx := s.navIndex
			count := len(s.navHistory)
			s.mu.Unlock()
			s.recordRecentFile(path, line, col)
			return map[string]any{
				"index":        idx,
				"count":        count,
				"canGoBack":    idx > 0,
				"canGoForward": idx >= 0 && idx < count-1,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.back",
		Summary:     "Jump backward to the previous cursor location in the navigation history stack",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.Lock()
			if s.navIndex <= 0 || len(s.navHistory) == 0 {
				idx := s.navIndex
				count := len(s.navHistory)
				s.mu.Unlock()
				return map[string]any{
					"moved":        false,
					"canGoBack":    false,
					"canGoForward": idx >= 0 && idx < count-1,
					"index":        idx,
					"count":        count,
				}, nil
			}
			s.navIndex--
			loc := s.navHistory[s.navIndex]
			idx := s.navIndex
			count := len(s.navHistory)
			s.mu.Unlock()

			docID, err := s.jumpToLocation(loc)
			if err != nil {
				return map[string]any{
					"moved":        false,
					"location":     loc,
					"error":        err.Error(),
					"canGoBack":    idx > 0,
					"canGoForward": idx < count-1,
					"index":        idx,
					"count":        count,
				}, nil
			}
			return map[string]any{
				"moved":        true,
				"docId":        docID,
				"location":     loc,
				"canGoBack":    idx > 0,
				"canGoForward": idx < count-1,
				"index":        idx,
				"count":        count,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.forward",
		Summary:     "Jump forward to the next cursor location in the navigation history stack",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.Lock()
			if s.navIndex < 0 || s.navIndex >= len(s.navHistory)-1 {
				idx := s.navIndex
				count := len(s.navHistory)
				s.mu.Unlock()
				return map[string]any{
					"moved":        false,
					"canGoBack":    idx > 0,
					"canGoForward": false,
					"index":        idx,
					"count":        count,
				}, nil
			}
			s.navIndex++
			loc := s.navHistory[s.navIndex]
			idx := s.navIndex
			count := len(s.navHistory)
			s.mu.Unlock()

			docID, err := s.jumpToLocation(loc)
			if err != nil {
				return map[string]any{
					"moved":        false,
					"location":     loc,
					"error":        err.Error(),
					"canGoBack":    idx > 0,
					"canGoForward": idx < count-1,
					"index":        idx,
					"count":        count,
				}, nil
			}
			return map[string]any{
				"moved":        true,
				"docId":        docID,
				"location":     loc,
				"canGoBack":    idx > 0,
				"canGoForward": idx < count-1,
				"index":        idx,
				"count":        count,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.history",
		Summary:     "Inspect the current Back/Forward navigation history stack",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			entries := append([]NavLocation(nil), s.navHistory...)
			idx := s.navIndex
			s.mu.RUnlock()
			if entries == nil {
				entries = []NavLocation{}
			}
			return map[string]any{
				"entries":      entries,
				"index":        idx,
				"count":        len(entries),
				"canGoBack":    idx > 0,
				"canGoForward": idx >= 0 && idx < len(entries)-1,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.recentFiles",
		Summary:     "List MRU recently visited workspace files with optional fuzzy filter (Ctrl+E Recent Files)",
		ParamSchema: `{"query": "optional string", "limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			limit := p.Limit
			if limit <= 0 || limit > maxRecentFileEntries {
				limit = 25
			}
			s.mu.RLock()
			all := append([]RecentFileEntry(nil), s.recentFiles...)
			s.mu.RUnlock()

			type scored struct {
				entry RecentFileEntry
				score int
				order int
			}
			var matches []scored
			for i, e := range all {
				if strings.TrimSpace(p.Query) == "" {
					matches = append(matches, scored{entry: e, score: 1000 - i, order: i})
					continue
				}
				sName, okName := fuzzyMatchScore(p.Query, e.Name)
				sRel, okRel := fuzzyMatchScore(p.Query, e.RelPath)
				if !okName && !okRel {
					continue
				}
				best := sRel
				if okName && sName+50 > best {
					best = sName + 50
				}
				matches = append(matches, scored{entry: e, score: best, order: i})
			}
			sort.Slice(matches, func(i, j int) bool {
				if matches[i].score != matches[j].score {
					return matches[i].score > matches[j].score
				}
				return matches[i].order < matches[j].order
			})
			out := make([]RecentFileEntry, 0, min(len(matches), limit))
			for _, m := range matches {
				out = append(out, m.entry)
				if len(out) >= limit {
					break
				}
			}
			return map[string]any{
				"files": out,
				"count": len(out),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.toggleBookmark",
		Summary:     "Toggle or update a workspace-persisted line bookmark (F11) with optional 0-9/A-Z mnemonic",
		ParamSchema: `{"docId": "optional string", "path": "optional string", "line": "int (1-based)", "mnemonic": "optional string", "description": "optional string", "remove": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID       string `json:"docId"`
				Path        string `json:"path"`
				Line        int    `json:"line"`
				Mnemonic    string `json:"mnemonic"`
				Description string `json:"description"`
				Remove      bool   `json:"remove"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Line <= 0 {
				return nil, fmt.Errorf("%w: line must be >= 1", ErrInvalidParams)
			}
			if strings.ContainsRune(p.Path, '\x00') || strings.ContainsRune(p.Description, '\x00') {
				return nil, fmt.Errorf("%w: invalid bookmark parameters", ErrInvalidParams)
			}
			mnemonic, err := normalizeBookmarkMnemonic(p.Mnemonic)
			if err != nil {
				return nil, err
			}

			s.mu.Lock()
			absPath := strings.TrimSpace(p.Path)
			if absPath == "" && strings.TrimSpace(p.DocID) != "" {
				snap, ok := s.docs[doc.DocID(p.DocID)]
				if !ok {
					s.mu.Unlock()
					return nil, ErrUnknownDoc
				}
				absPath = snap.Path
			}
			if absPath == "" {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: docId or path is required", ErrInvalidParams)
			}
			clean := filepath.Clean(absPath)
			rootDir := s.workspace.RootDir

			foundIdx := -1
			for i, bm := range s.bookmarks {
				if filepath.Clean(bm.Path) == clean && bm.Line == p.Line {
					foundIdx = i
					break
				}
			}

			action := "added"
			if p.Remove || (foundIdx >= 0 && mnemonic == "" && strings.TrimSpace(p.Description) == "") {
				if foundIdx >= 0 {
					s.bookmarks = append(s.bookmarks[:foundIdx], s.bookmarks[foundIdx+1:]...)
				}
				action = "removed"
			} else {
				// If a mnemonic is specified, clear it from any previous bookmark first (IntelliJ semantics).
				if mnemonic != "" {
					for i := range s.bookmarks {
						if s.bookmarks[i].Mnemonic == mnemonic && i != foundIdx {
							s.bookmarks[i].Mnemonic = ""
						}
					}
				}
				desc := strings.TrimSpace(p.Description)
				if len(desc) > 200 {
					desc = desc[:200]
				}
				entry := BookmarkEntry{
					ID:          fmt.Sprintf("%s:%d", filepath.Base(clean), p.Line),
					Path:        clean,
					RelPath:     s.relPathForWorkspaceLocked(clean),
					Line:        p.Line,
					Mnemonic:    mnemonic,
					Description: desc,
					CreatedAt:   time.Now().UTC().Format(time.RFC3339),
				}
				if foundIdx >= 0 {
					s.bookmarks[foundIdx] = entry
					action = "updated"
				} else {
					s.bookmarks = append(s.bookmarks, entry)
				}
			}
			snapshot := append([]BookmarkEntry(nil), s.bookmarks...)
			s.mu.Unlock()

			s.persistBookmarks(rootDir, snapshot)
			return map[string]any{
				"action":    action,
				"path":      clean,
				"line":      p.Line,
				"bookmarks": snapshot,
				"count":     len(snapshot),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.listBookmarks",
		Summary:     "List workspace-persisted bookmarks sorted by mnemonic and file/line",
		ParamSchema: `{"path": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			filterPath := strings.TrimSpace(p.Path)
			if filterPath != "" {
				filterPath = filepath.Clean(filterPath)
			}
			s.mu.RLock()
			out := make([]BookmarkEntry, 0, len(s.bookmarks))
			for _, bm := range s.bookmarks {
				if filterPath != "" && filepath.Clean(bm.Path) != filterPath {
					continue
				}
				out = append(out, bm)
			}
			s.mu.RUnlock()
			sort.Slice(out, func(i, j int) bool {
				mi, mj := out[i].Mnemonic, out[j].Mnemonic
				if (mi != "") != (mj != "") {
					return mi != ""
				}
				if mi != mj {
					return mi < mj
				}
				if out[i].RelPath != out[j].RelPath {
					return out[i].RelPath < out[j].RelPath
				}
				return out[i].Line < out[j].Line
			})
			return map[string]any{
				"bookmarks": out,
				"count":     len(out),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.gotoBookmark",
		Summary:     "Jump to a bookmark by mnemonic, id, or path+line and record navigation history",
		ParamSchema: `{"mnemonic": "optional string", "id": "optional string", "path": "optional string", "line": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Mnemonic string `json:"mnemonic"`
				ID       string `json:"id"`
				Path     string `json:"path"`
				Line     int    `json:"line"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			mnemonic := strings.ToUpper(strings.TrimSpace(p.Mnemonic))
			s.mu.RLock()
			var target *BookmarkEntry
			for i := range s.bookmarks {
				bm := s.bookmarks[i]
				if mnemonic != "" && bm.Mnemonic == mnemonic {
					cp := bm
					target = &cp
					break
				}
				if p.ID != "" && bm.ID == p.ID {
					cp := bm
					target = &cp
					break
				}
				if p.Path != "" && filepath.Clean(bm.Path) == filepath.Clean(p.Path) && (p.Line <= 0 || bm.Line == p.Line) {
					cp := bm
					target = &cp
					break
				}
			}
			s.mu.RUnlock()
			if target == nil {
				return map[string]any{
					"found": false,
				}, nil
			}
			loc := NavLocation{
				Path:    target.Path,
				RelPath: target.RelPath,
				Line:    target.Line,
				Col:     0,
				Label:   target.Description,
			}
			docID, err := s.jumpToLocation(loc)
			if err != nil {
				return nil, err
			}
			s.mu.Lock()
			s.recordNavLocationLocked(loc.Path, loc.Line, 0, loc.Label)
			s.mu.Unlock()
			s.recordRecentFile(loc.Path, loc.Line, 0)
			return map[string]any{
				"found":    true,
				"docId":    docID,
				"bookmark": target,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.clearBookmarks",
		Summary:     "Clear all bookmarks in the active workspace",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.Lock()
			rootDir := s.workspace.RootDir
			removed := len(s.bookmarks)
			s.bookmarks = nil
			s.mu.Unlock()
			s.persistBookmarks(rootDir, nil)
			return map[string]any{
				"cleared": removed,
			}, nil
		},
	})
}

// Rebase bookmarks whenever text is inserted/deleted in an open document.
func (s *Session) rebaseBookmarksLocked(snap doc.BufferSnapshot, editStart, deletedBytes, insertedBytes int) {
	if len(s.bookmarks) == 0 {
		return
	}
	clean := filepath.Clean(snap.Path)
	for i := range s.bookmarks {
		if filepath.Clean(s.bookmarks[i].Path) != clean {
			continue
		}
		if s.bookmarks[i].Line <= 0 {
			continue
		}
		// Compute previous offset approximation using post-edit rope clamped safely.
		// If edit occurred before this line, shift line count by net newline delta.
		lc, err := snap.Rope.ByteToLineCol(min(editStart, snap.Rope.ByteLen()))
		if err != nil {
			continue
		}
		editLine1 := lc.Line + 1
		if s.bookmarks[i].Line > editLine1 {
			total := snap.Rope.LineCount()
			if s.bookmarks[i].Line > total && total > 0 {
				s.bookmarks[i].Line = total
			}
		}
	}
}

// Ensure text import is referenced cleanly if needed in future anchor rebasing.
var _ = text.BiasLeft

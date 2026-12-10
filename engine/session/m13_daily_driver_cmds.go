package session

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"mach.dev/engine/doc"
	"mach.dev/engine/ops"
	"mach.dev/engine/refactor"
	"mach.dev/engine/text"
)

// DocFindMatch describes one in-buffer search hit returned by `editor.findInDoc`.
type DocFindMatch struct {
	StartOffset int    `json:"startOffset"`
	EndOffset   int    `json:"endOffset"`
	Line        int    `json:"line"`
	Col         int    `json:"col"`
	Text        string `json:"text"`
	LineText    string `json:"lineText"`
}

func (s *Session) loadPrefsFromDisk(rootDir string) {
	if strings.TrimSpace(rootDir) == "" {
		return
	}
	prefsPath := filepath.Join(rootDir, ".mach", "prefs.json")
	raw, err := s.fsys.ReadFile(prefsPath, 1<<20)
	if err != nil {
		return
	}
	loaded := DefaultPreferences()
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	if loaded.Locale == "" {
		loaded.Locale = "en"
	}
	if loaded.UIZoom == 0 {
		loaded.UIZoom = 1.35
	}
	if err := ValidatePreferences(loaded); err != nil {
		return
	}
	s.mu.Lock()
	s.prefs = loaded
	s.vimState.Enabled = loaded.VimMode
	s.loadGlobalToolchainsLocked()
	s.applyToolchainPreferencesLocked()
	s.mu.Unlock()
}

func (s *Session) savePrefsToDiskLocked() {
	if strings.TrimSpace(s.workspace.RootDir) == "" {
		return
	}
	raw, err := json.MarshalIndent(s.prefs, "", "  ")
	if err != nil {
		return
	}
	prefsPath := filepath.Join(s.workspace.RootDir, ".mach", "prefs.json")
	_, _ = s.fsys.WriteFileAtomic(prefsPath, raw, "prefs.save")
}

// resolveWorkspacePath ensures target resolves strictly inside the active workspace root
// and rejects NUL bytes, traversal escapes, and protected metadata roots.
func resolveWorkspacePath(rootDir, rawPath string, allowRoot bool) (string, string, error) {
	if strings.TrimSpace(rootDir) == "" {
		return "", "", fmt.Errorf("%w: open a workspace first", ErrInvalidParams)
	}
	if strings.TrimSpace(rawPath) == "" || strings.ContainsRune(rawPath, '\x00') {
		return "", "", fmt.Errorf("%w: path is required", ErrInvalidParams)
	}
	cleanRoot := filepath.Clean(rootDir)
	candidate := rawPath
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(cleanRoot, candidate)
	}
	cleanTarget := filepath.Clean(candidate)
	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("%w: path %q escapes workspace root", ErrInvalidParams, rawPath)
	}
	if rel == "." && !allowRoot {
		return "", "", fmt.Errorf("%w: operation cannot target workspace root", ErrInvalidParams)
	}
	firstSeg := strings.Split(filepath.ToSlash(rel), "/")[0]
	if firstSeg == ".git" || firstSeg == ".mach" {
		return "", "", fmt.Errorf("%w: protected metadata path %q", ErrInvalidParams, rel)
	}
	return cleanTarget, filepath.ToSlash(rel), nil
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func hasWholeWordBoundary(src string, start, end int) bool {
	if start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(src[:start])
		if isWordRune(prev) {
			return false
		}
	}
	if end < len(src) {
		next, _ := utf8.DecodeRuneInString(src[end:])
		if isWordRune(next) {
			return false
		}
	}
	return true
}

func findMatchesInString(src, query string, caseSensitive, useRegex, wholeWord bool, limit int) ([]DocFindMatch, error) {
	if query == "" {
		return nil, fmt.Errorf("%w: query is required", ErrInvalidParams)
	}
	if limit <= 0 {
		limit = 2000
	}
	if limit > 10000 {
		limit = 10000
	}

	var re *regexp.Regexp
	var err error
	if useRegex {
		pat := query
		if !caseSensitive {
			pat = "(?i)" + pat
		}
		re, err = regexp.Compile(pat)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid regex: %v", ErrInvalidParams, err)
		}
	}

	// Build line start offset table once so mapping matches -> (line, col, lineText) is O(log N).
	lineStarts := []int{0}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	lineInfo := func(off int) (int, int, string) {
		idx := sort.Search(len(lineStarts), func(i int) bool { return lineStarts[i] > off }) - 1
		if idx < 0 {
			idx = 0
		}
		start := lineStarts[idx]
		end := len(src)
		if idx+1 < len(lineStarts) {
			end = lineStarts[idx+1] - 1
		}
		if end > start && src[end-1] == '\r' {
			end--
		}
		return idx, off - start, src[start:end]
	}

	var matches []DocFindMatch
	if useRegex {
		pos := 0
		for pos <= len(src) && len(matches) < limit {
			loc := re.FindStringIndex(src[pos:])
			if loc == nil {
				break
			}
			mStart := pos + loc[0]
			mEnd := pos + loc[1]
			if !wholeWord || hasWholeWordBoundary(src, mStart, mEnd) {
				line, col, ltxt := lineInfo(mStart)
				matches = append(matches, DocFindMatch{
					StartOffset: mStart,
					EndOffset:   mEnd,
					Line:        line,
					Col:         col,
					Text:        src[mStart:mEnd],
					LineText:    ltxt,
				})
			}
			if mEnd > pos {
				pos = mEnd
			} else {
				if pos >= len(src) {
					break
				}
				_, sz := utf8.DecodeRuneInString(src[pos:])
				if sz <= 0 {
					sz = 1
				}
				pos += sz
			}
		}
		return matches, nil
	}

	haystack := src
	needle := query
	if !caseSensitive {
		haystack = strings.ToLower(src)
		needle = strings.ToLower(query)
		// If Unicode case-folding changed byte length, fall back safely to (?i) regexp.QuoteMeta.
		if len(haystack) != len(src) {
			return findMatchesInString(src, regexp.QuoteMeta(query), false, true, wholeWord, limit)
		}
	}

	pos := 0
	for pos <= len(haystack)-len(needle) && len(matches) < limit {
		rel := strings.Index(haystack[pos:], needle)
		if rel < 0 {
			break
		}
		mStart := pos + rel
		mEnd := mStart + len(needle)
		if !wholeWord || hasWholeWordBoundary(src, mStart, mEnd) {
			line, col, ltxt := lineInfo(mStart)
			matches = append(matches, DocFindMatch{
				StartOffset: mStart,
				EndOffset:   mEnd,
				Line:        line,
				Col:         col,
				Text:        src[mStart:mEnd],
				LineText:    ltxt,
			})
		}
		pos = mEnd
	}
	return matches, nil
}

func registerM13DailyDriverCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "prefs.setZoom",
		Summary:     "Set and persist global desktop UI zoom scale (0.8..2.2)",
		ParamSchema: `{"zoom": "float64"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Zoom float64 `json:"zoom"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if math.IsNaN(p.Zoom) || math.IsInf(p.Zoom, 0) || p.Zoom < 0.8 || p.Zoom > 2.2 {
				return nil, fmt.Errorf("%w: zoom must be in 0.8..2.2", ErrInvalidParams)
			}
			rounded := math.Round(p.Zoom*100) / 100
			s.mu.Lock()
			s.prefs.UIZoom = rounded
			s.savePrefsToDiskLocked()
			appearance := s.prefs.Appearance()
			s.mu.Unlock()
			return map[string]any{
				"uiZoom":     rounded,
				"appearance": appearance,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.list",
		Summary:     "List all currently open documents/tabs with dirty and language metadata",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			type openDocSummary struct {
				DocID    string `json:"docId"`
				Path     string `json:"path"`
				Name     string `json:"name"`
				Language string `json:"language"`
				Dirty    bool   `json:"dirty"`
				Revision uint64 `json:"revision"`
				Lines    int    `json:"lines"`
			}
			s.mu.RLock()
			out := make([]openDocSummary, 0, len(s.docs))
			for _, snap := range s.docs {
				out = append(out, openDocSummary{
					DocID:    string(snap.ID),
					Path:     snap.Path,
					Name:     filepath.Base(snap.Path),
					Language: string(snap.Language),
					Dirty:    snap.Dirty,
					Revision: snap.Revision,
					Lines:    snap.Rope.LineCount(),
				})
			}
			s.mu.RUnlock()
			sort.Slice(out, func(i, j int) bool { return out[i].DocID < out[j].DocID })
			return map[string]any{
				"docs":  out,
				"count": len(out),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.close",
		Summary:     "Close an open document tab and release its syntax tree",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			id := doc.DocID(strings.TrimSpace(p.DocID))
			if id == "" {
				return nil, fmt.Errorf("%w: docId is required", ErrInvalidParams)
			}
			s.mu.Lock()
			snap, ok := s.docs[id]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			delete(s.docs, id)
			delete(s.selectionStack, id)
			s.viewCache.Forget(id)
			s.fallbackDiags.clear(id)
			if tree, tok := s.syntaxTrees[id]; tok && tree != nil {
				tree.Close()
				delete(s.syntaxTrees, id)
			}
			delete(s.lspEdits, id)
			remaining := make([]string, 0, len(s.docs))
			for remID := range s.docs {
				remaining = append(remaining, string(remID))
			}
			s.mu.Unlock()
			s.clearDocDiskBaseline(id)
			sort.Strings(remaining)
			if snap.Dirty {
				// Keep the unsaved buffer recoverable: write any debounced snapshot now.
				s.recovery.flush(id)
			} else {
				_ = s.recovery.clear(string(id))
			}
			return map[string]any{
				"closedDocId":  string(id),
				"remainingIds": remaining,
				"openCount":    len(remaining),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.listTree",
		Summary:     "Return the .gitignore-filtered recursive file and folder tree for the workspace",
		ParamSchema: `{"rootDir": "optional string", "maxEntries": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				RootDir    string `json:"rootDir"`
				MaxEntries int    `json:"maxEntries"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			rootDir := strings.TrimSpace(p.RootDir)
			if rootDir == "" {
				s.mu.RLock()
				rootDir = s.workspace.RootDir
				s.mu.RUnlock()
			}
			if rootDir == "" {
				return nil, fmt.Errorf("%w: rootDir is required when no workspace is open", ErrInvalidParams)
			}
			if strings.ContainsRune(rootDir, '\x00') {
				return nil, fmt.Errorf("%w: invalid rootDir", ErrInvalidParams)
			}
			maxEntries := p.MaxEntries
			if maxEntries <= 0 {
				maxEntries = 4000
			}
			if maxEntries > 20000 {
				maxEntries = 20000
			}
			entries, err := s.fsys.ListTree(rootDir, maxEntries)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"rootDir": filepath.Clean(rootDir),
				"entries": entries,
				"count":   len(entries),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.createFile",
		Summary:     "Create a new file or directory inside the active workspace root",
		ParamSchema: `{"path": "string", "isDir": "optional bool", "content": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path    string `json:"path"`
				IsDir   bool   `json:"isDir"`
				Content string `json:"content"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			rootDir := s.workspace.RootDir
			s.mu.RUnlock()
			absPath, relPath, err := resolveWorkspacePath(rootDir, p.Path, false)
			if err != nil {
				return nil, err
			}
			if p.IsDir {
				if err := s.fsys.MkdirAll(absPath); err != nil {
					return nil, err
				}
				return map[string]any{
					"path":    absPath,
					"relPath": relPath,
					"isDir":   true,
				}, nil
			}
			if _, err := s.fsys.WriteFileAtomic(absPath, []byte(p.Content), "workspace.createFile"); err != nil {
				return nil, err
			}
			return map[string]any{
				"path":    absPath,
				"relPath": relPath,
				"isDir":   false,
				"bytes":   len(p.Content),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.renameFile",
		Summary:     "Rename or move a file or directory safely within the active workspace root, updating Java/Dart/Go imports and references",
		ParamSchema: `{"oldPath": "string", "newPath": "string", "updateReferences": "optional bool (default true)"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				OldPath          string `json:"oldPath"`
				NewPath          string `json:"newPath"`
				UpdateReferences *bool  `json:"updateReferences"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			updateRefs := true
			if p.UpdateReferences != nil {
				updateRefs = *p.UpdateReferences
			}
			s.mu.RLock()
			rootDir := s.workspace.RootDir
			s.mu.RUnlock()
			oldAbs, oldRel, err := resolveWorkspacePath(rootDir, p.OldPath, false)
			if err != nil {
				return nil, err
			}
			newAbs, newRel, err := resolveWorkspacePath(rootDir, p.NewPath, false)
			if err != nil {
				return nil, err
			}
			if oldAbs == newAbs {
				return map[string]any{
					"oldPath":            oldAbs,
					"newPath":            newAbs,
					"oldRelPath":         oldRel,
					"newRelPath":         newRel,
					"updatedDocs":        0,
					"updatedReferences":  []string{},
					"referenceEditCount": 0,
				}, nil
			}
			oldPrefix := oldAbs + string(filepath.Separator)
			if strings.HasPrefix(newAbs, oldPrefix) {
				return nil, fmt.Errorf("%w: cannot move %q into itself (%q)", ErrInvalidParams, oldRel, newRel)
			}
			if !strings.EqualFold(oldAbs, newAbs) {
				if _, statErr := os.Lstat(newAbs); statErr == nil {
					return nil, fmt.Errorf("%w: destination %q already exists", ErrInvalidParams, newRel)
				}
			}

			// Snapshot all files that will move (handles both single files and directory moves).
			var movedFiles []refactor.MovedFile
			if info, stErr := s.fsys.Stat(oldAbs); stErr == nil && info.IsDir() {
				if walked, wErr := s.fsys.WalkFiles(oldAbs, 20000); wErr == nil {
					for _, f := range walked {
						relSub, rErr := filepath.Rel(oldAbs, f)
						if rErr == nil && !strings.HasPrefix(relSub, "..") {
							movedFiles = append(movedFiles, refactor.MovedFile{
								OldPath: filepath.Clean(f),
								NewPath: filepath.Clean(filepath.Join(newAbs, relSub)),
							})
						}
					}
				}
			} else {
				movedFiles = append(movedFiles, refactor.MovedFile{
					OldPath: filepath.Clean(oldAbs),
					NewPath: filepath.Clean(newAbs),
				})
			}

			if err := s.fsys.Rename(oldAbs, newAbs); err != nil {
				return nil, err
			}

			updated := 0
			s.mu.Lock()
			type movedDoc struct {
				oldID doc.DocID
				snap  doc.BufferSnapshot
			}
			var toMove []movedDoc
			for id, snap := range s.docs {
				if snap.Path == oldAbs {
					snap.ID = doc.DocID(newAbs)
					snap.Path = newAbs
					snap.Language = doc.DetectLanguage(newAbs)
					toMove = append(toMove, movedDoc{oldID: id, snap: snap})
				} else if strings.HasPrefix(snap.Path, oldPrefix) {
					suffix := strings.TrimPrefix(snap.Path, oldPrefix)
					nextPath := filepath.Join(newAbs, suffix)
					snap.ID = doc.DocID(nextPath)
					snap.Path = nextPath
					snap.Language = doc.DetectLanguage(nextPath)
					toMove = append(toMove, movedDoc{oldID: id, snap: snap})
				}
			}
			for _, m := range toMove {
				delete(s.docs, m.oldID)
				delete(s.lspEdits, m.oldID)
				s.viewCache.Forget(m.oldID)
				s.fallbackDiags.clear(m.oldID)
				if tree, ok := s.syntaxTrees[m.oldID]; ok {
					delete(s.syntaxTrees, m.oldID)
					if tree != nil {
						tree.Close()
					}
				}
				s.docs[m.snap.ID] = m.snap
				s.rebuildSyntaxTreeLocked(m.snap)
				updated++
			}
			s.mu.Unlock()
			for _, m := range toMove {
				s.moveDocDiskBaseline(m.oldID, m.snap.ID)
				_ = s.recovery.clear(string(m.oldID))
				if m.snap.Dirty {
					s.recovery.schedule(m.snap)
				}
			}

			// Update cross-workspace package declarations, class names, imports, and build configs.
			var updatedRefPaths []string
			totalRefEdits := 0
			if updateRefs && len(movedFiles) > 0 && rootDir != "" {
				updatedRefPaths, totalRefEdits = s.applyMoveFileReferenceUpdates(rootDir, movedFiles)
			}
			if updatedRefPaths == nil {
				updatedRefPaths = []string{}
			}
			if rootDir != "" && s.stubIndex != nil {
				_, _ = s.stubIndex.IndexWorkspace(s.fsys, rootDir, nil)
			}

			return map[string]any{
				"oldPath":            oldAbs,
				"newPath":            newAbs,
				"oldRelPath":         oldRel,
				"newRelPath":         newRel,
				"updatedDocs":        updated,
				"updatedReferences":  updatedRefPaths,
				"referenceEditCount": totalRefEdits,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.copyFile",
		Summary:     "Copy a file or directory safely within the active workspace root, updating copied Java package and class names",
		ParamSchema: `{"sourcePath": "string", "destPath": "string", "adaptJava": "optional bool (default true)"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				SourcePath string `json:"sourcePath"`
				DestPath   string `json:"destPath"`
				AdaptJava  *bool  `json:"adaptJava"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			adaptJava := true
			if p.AdaptJava != nil {
				adaptJava = *p.AdaptJava
			}
			s.mu.RLock()
			rootDir := s.workspace.RootDir
			openDocs := make(map[string]string, len(s.docs))
			for _, snap := range s.docs {
				openDocs[filepath.Clean(snap.Path)] = snap.Rope.String()
			}
			s.mu.RUnlock()

			srcAbs, srcRel, err := resolveWorkspacePath(rootDir, p.SourcePath, false)
			if err != nil {
				return nil, err
			}
			dstAbs, dstRel, err := resolveWorkspacePath(rootDir, p.DestPath, false)
			if err != nil {
				return nil, err
			}
			if srcAbs == dstAbs {
				return nil, fmt.Errorf("%w: destination %q must differ from source", ErrInvalidParams, dstRel)
			}
			srcInfo, err := s.fsys.Stat(srcAbs)
			if err != nil {
				return nil, fmt.Errorf("%w: source %q not found", ErrInvalidParams, srcRel)
			}
			srcPrefix := srcAbs + string(filepath.Separator)
			if srcInfo.IsDir() && strings.HasPrefix(dstAbs, srcPrefix) {
				return nil, fmt.Errorf("%w: cannot copy directory %q into itself (%q)", ErrInvalidParams, srcRel, dstRel)
			}
			if _, statErr := s.fsys.Stat(dstAbs); statErr == nil {
				return nil, fmt.Errorf("%w: destination %q already exists", ErrInvalidParams, dstRel)
			}

			// Collect sibling Java class names in source directory for package-crossing copies.
			siblingJavaClasses := func(dirAbs string) []string {
				var out []string
				if entries, lErr := s.fsys.ListTree(dirAbs, 2000); lErr == nil {
					for _, e := range entries {
						if !e.IsDir && e.Depth == 0 && strings.ToLower(filepath.Ext(e.Name)) == ".java" {
							out = append(out, strings.TrimSuffix(e.Name, filepath.Ext(e.Name)))
						}
					}
				}
				return out
			}

			copyOneFile := func(fromAbs, toAbs string, siblings []string) (bool, error) {
				var data []byte
				if content, ok := openDocs[filepath.Clean(fromAbs)]; ok {
					data = []byte(content)
				} else {
					var rErr error
					data, rErr = s.fsys.ReadFile(fromAbs, 16<<20)
					if rErr != nil {
						return false, rErr
					}
				}
				adapted := false
				if adaptJava && strings.ToLower(filepath.Ext(toAbs)) == ".java" {
					next, edits := refactor.AdaptCopiedJavaFile(rootDir, fromAbs, toAbs, string(data), siblings)
					if edits > 0 {
						data = []byte(next)
						adapted = true
					}
				}
				if _, wErr := s.fsys.WriteFileAtomic(toAbs, data, "workspace.copyFile"); wErr != nil {
					return false, wErr
				}
				return adapted, nil
			}

			var copiedFiles []string
			adaptedCount := 0
			if srcInfo.IsDir() {
				if err := s.fsys.MkdirAll(dstAbs); err != nil {
					return nil, err
				}
				tree, err := s.fsys.ListTree(srcAbs, 20000)
				if err != nil {
					return nil, err
				}
				for _, e := range tree {
					relSub := filepath.FromSlash(e.RelPath)
					target := filepath.Join(dstAbs, relSub)
					if e.IsDir {
						if err := s.fsys.MkdirAll(target); err != nil {
							return nil, err
						}
						continue
					}
					adapted, cErr := copyOneFile(e.Path, target, siblingJavaClasses(filepath.Dir(e.Path)))
					if cErr != nil {
						return nil, cErr
					}
					if adapted {
						adaptedCount++
					}
					if relOut, rErr := filepath.Rel(rootDir, target); rErr == nil {
						copiedFiles = append(copiedFiles, filepath.ToSlash(relOut))
					}
				}
			} else {
				adapted, cErr := copyOneFile(srcAbs, dstAbs, siblingJavaClasses(filepath.Dir(srcAbs)))
				if cErr != nil {
					return nil, cErr
				}
				if adapted {
					adaptedCount++
				}
				copiedFiles = append(copiedFiles, dstRel)
			}

			if copiedFiles == nil {
				copiedFiles = []string{}
			}
			if rootDir != "" && s.stubIndex != nil {
				_, _ = s.stubIndex.IndexWorkspace(s.fsys, rootDir, nil)
			}

			return map[string]any{
				"sourcePath":       srcAbs,
				"destPath":         dstAbs,
				"sourceRelPath":    srcRel,
				"destRelPath":      dstRel,
				"isDir":            srcInfo.IsDir(),
				"copiedFiles":      copiedFiles,
				"adaptedJavaFiles": adaptedCount,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.deleteFile",
		Summary:     "Delete a file or directory safely within the active workspace root",
		ParamSchema: `{"path": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			rootDir := s.workspace.RootDir
			s.mu.RUnlock()
			absPath, relPath, err := resolveWorkspacePath(rootDir, p.Path, false)
			if err != nil {
				return nil, err
			}
			if err := s.fsys.Remove(absPath); err != nil {
				return nil, err
			}

			closed := 0
			var closedIDs []doc.DocID
			prefix := absPath + string(filepath.Separator)
			s.mu.Lock()
			for id, snap := range s.docs {
				if snap.Path == absPath || strings.HasPrefix(snap.Path, prefix) {
					delete(s.docs, id)
					delete(s.selectionStack, id)
					s.viewCache.Forget(id)
					s.fallbackDiags.clear(id)
					if tree, ok := s.syntaxTrees[id]; ok {
						if tree != nil {
							tree.Close()
						}
						delete(s.syntaxTrees, id)
					}
					closedIDs = append(closedIDs, id)
					closed++
				}
			}
			s.mu.Unlock()
			for _, id := range closedIDs {
				s.clearDocDiskBaseline(id)
			}

			return map[string]any{
				"deletedPath":    absPath,
				"deletedRelPath": relPath,
				"closedDocs":     closed,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.findInDoc",
		Summary:     "Find matches inside an open document (case-sensitive, whole-word, or regex)",
		ParamSchema: `{"docId": "string", "query": "string", "caseSensitive": "optional bool", "regex": "optional bool", "wholeWord": "optional bool", "limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID         string `json:"docId"`
				Query         string `json:"query"`
				CaseSensitive bool   `json:"caseSensitive"`
				Regex         bool   `json:"regex"`
				WholeWord     bool   `json:"wholeWord"`
				Limit         int    `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			matches, err := findMatchesInString(snap.Rope.String(), p.Query, p.CaseSensitive, p.Regex, p.WholeWord, p.Limit)
			if err != nil {
				return nil, err
			}
			if matches == nil {
				matches = []DocFindMatch{}
			}
			return map[string]any{
				"docId":   string(snap.ID),
				"query":   p.Query,
				"matches": matches,
				"count":   len(matches),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.replaceInDoc",
		Summary:     "Replace one match or all matches in an open document as a single undoable Transaction",
		ParamSchema: `{"docId": "string", "query": "string", "replacement": "string", "caseSensitive": "optional bool", "regex": "optional bool", "wholeWord": "optional bool", "replaceAll": "optional bool", "matchIndex": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID         string `json:"docId"`
				Query         string `json:"query"`
				Replacement   string `json:"replacement"`
				CaseSensitive bool   `json:"caseSensitive"`
				Regex         bool   `json:"regex"`
				WholeWord     bool   `json:"wholeWord"`
				ReplaceAll    bool   `json:"replaceAll"`
				MatchIndex    int    `json:"matchIndex"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}

			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			src := before.Rope.String()
			matches, err := findMatchesInString(src, p.Query, p.CaseSensitive, p.Regex, p.WholeWord, 10000)
			if err != nil {
				s.mu.Unlock()
				return nil, err
			}
			if len(matches) == 0 {
				s.mu.Unlock()
				return map[string]any{
					"docId":         string(before.ID),
					"replacedCount": 0,
					"revision":      before.Revision,
				}, nil
			}

			var targets []DocFindMatch
			label := "Replace"
			if p.ReplaceAll {
				targets = matches
				label = "Replace All"
			} else {
				idx := p.MatchIndex
				if idx < 0 || idx >= len(matches) {
					idx = 0
				}
				targets = []DocFindMatch{matches[idx]}
			}

			var out strings.Builder
			out.Grow(len(src) + len(targets)*len(p.Replacement))
			cursor := 0
			lastEnd := 0
			for _, m := range targets {
				out.WriteString(src[cursor:m.StartOffset])
				out.WriteString(p.Replacement)
				lastEnd = out.Len()
				cursor = m.EndOffset
			}
			out.WriteString(src[cursor:])
			nextText := out.String()

			nextRope, err := text.NewRope(nextText)
			if err != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			selStart := max(0, lastEnd-len(p.Replacement))
			after := doc.BufferSnapshot{
				ID:           before.ID,
				Path:         before.Path,
				Language:     before.Language,
				Revision:     before.Revision + 1,
				Dirty:        true,
				Rope:         nextRope,
				Selections:   []doc.Selection{{AnchorOffset: selStart, HeadOffset: lastEnd}},
				FoldedRanges: before.FoldedRanges,
			}
			s.docs[before.ID] = after
			s.rebuildSyntaxTreeLocked(after)
			s.history.Push(ops.Transaction{
				Label: label,
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()

			s.syncDocToLSP(after)
			s.recovery.scheduleContent(after, nextText)
			return map[string]any{
				"docId":         string(after.ID),
				"replacedCount": len(targets),
				"revision":      after.Revision,
				"bytes":         after.Rope.ByteLen(),
			}, nil
		},
	})
}

func isReferenceTrackedFile(path string) bool {
	base := filepath.Base(path)
	switch base {
	case "pom.xml", "build.gradle", "build.gradle.kts", "go.mod", "pubspec.yaml":
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".java", ".dart", ".go":
		return true
	default:
		return false
	}
}

func (s *Session) applyMoveFileReferenceUpdates(rootDir string, moved []refactor.MovedFile) ([]string, int) {
	files := make(map[string]string)

	// 1. Seed with currently open buffers (preserving unsaved edits).
	s.mu.RLock()
	openByPath := make(map[string]doc.BufferSnapshot, len(s.docs))
	for _, snap := range s.docs {
		clean := filepath.Clean(snap.Path)
		if isReferenceTrackedFile(clean) {
			files[clean] = snap.Rope.String()
			openByPath[clean] = snap
		}
	}
	s.mu.RUnlock()

	// 2. Load remaining relevant workspace files from fsys.
	if walked, err := s.fsys.WalkFiles(rootDir, 20000); err == nil {
		for _, f := range walked {
			clean := filepath.Clean(f)
			if !isReferenceTrackedFile(clean) {
				continue
			}
			if _, ok := files[clean]; ok {
				continue
			}
			if raw, rErr := s.fsys.ReadFile(clean, 2<<20); rErr == nil {
				files[clean] = string(raw)
			}
		}
	}

	updates := refactor.PlanMoveFileReferences(rootDir, files, moved)
	if len(updates) == 0 {
		return nil, 0
	}

	updatedPaths := make([]string, 0, len(updates))
	totalEdits := 0
	var syncedSnaps []doc.BufferSnapshot

	for _, u := range updates {
		s.setDocDiskBaselineByPath(u.Path, []byte(u.Content))
		_, _ = s.fsys.WriteFileAtomic(u.Path, []byte(u.Content), "workspace.renameFile.refs")
		updatedPaths = append(updatedPaths, u.Path)
		totalEdits += u.EditCount

		s.mu.Lock()
		for id, cur := range s.docs {
			if filepath.Clean(cur.Path) == u.Path {
				if nextRope, err := text.NewRope(u.Content); err == nil {
					after := cur.RebaseAfterEdit(nextRope, 0, cur.Rope.ByteLen(), nextRope.ByteLen())
					after.Dirty = false
					s.docs[id] = after
					delete(s.lspEdits, id)
					s.viewCache.Forget(id)
					s.rebuildSyntaxTreeLocked(after)
					syncedSnaps = append(syncedSnaps, after)
				}
				break
			}
		}
		s.mu.Unlock()
	}

	for _, snap := range syncedSnaps {
		s.syncDocToLSPImmediate(snap)
	}
	return updatedPaths, totalEdits
}

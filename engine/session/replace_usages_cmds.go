package session

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"mach.dev/engine/doc"
	"mach.dev/engine/lsp"
	"mach.dev/engine/ops"
	"mach.dev/engine/text"
)

// ReplacePreviewMatch models one workspace-wide find/replace match with before & after line text.
type ReplacePreviewMatch struct {
	Line       int    `json:"line"`   // 1-based
	Column     int    `json:"column"` // 1-based
	MatchText  string `json:"matchText"`
	BeforeLine string `json:"beforeLine"`
	AfterLine  string `json:"afterLine"`
}

// ReplaceFilePreview groups preview/applied replacements for a single workspace file.
type ReplaceFilePreview struct {
	Path       string                `json:"path"`
	RelPath    string                `json:"relPath"`
	MatchCount int                   `json:"matchCount"`
	Matches    []ReplacePreviewMatch `json:"matches"`
}

// UsageItem models one reference or definition returned by `navigate.findUsages`.
type UsageItem struct {
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	Line    int    `json:"line"`   // 1-based
	Column  int    `json:"column"` // 1-based
	Preview string `json:"preview"`
	Kind    string `json:"kind"` // "definition" | "usage"
	Source  string `json:"source"`
}

// UsageFileGroup aggregates usages for one file in the Find Usages panel.
type UsageFileGroup struct {
	Path    string      `json:"path"`
	RelPath string      `json:"relPath"`
	Count   int         `json:"count"`
	Usages  []UsageItem `json:"usages"`
}

func compileSearchRegexp(query string, caseSensitive, wholeWord, useRegex bool) (*regexp.Regexp, error) {
	pat := query
	if !useRegex {
		pat = regexp.QuoteMeta(query)
	}
	if wholeWord {
		pat = `\b(?:` + pat + `)\b`
	}
	if !caseSensitive {
		pat = `(?i)` + pat
	}
	return regexp.Compile(pat)
}

func matchesOptionalGlob(relPath, glob string) bool {
	g := strings.TrimSpace(glob)
	if g == "" {
		return true
	}
	slash := filepath.ToSlash(relPath)
	base := filepath.Base(slash)
	for _, part := range strings.Split(g, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if ok, _ := filepath.Match(p, base); ok {
			return true
		}
		if ok, _ := filepath.Match(p, slash); ok {
			return true
		}
		if strings.Contains(slash, strings.Trim(p, "*")) && !strings.ContainsAny(strings.Trim(p, "*"), "*?[") {
			return true
		}
	}
	return false
}

func isBinaryBytes(b []byte) bool {
	n := len(b)
	if n > 8000 {
		n = 8000
	}
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}

func isIdentRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func extractIdentAtLineCol(src string, line0, col0 int) string {
	lines := strings.Split(src, "\n")
	if line0 < 0 || line0 >= len(lines) {
		return ""
	}
	line := strings.TrimSuffix(lines[line0], "\r")
	runes := []rune(line)
	if len(runes) == 0 {
		return ""
	}
	pos := col0
	if pos < 0 {
		pos = 0
	}
	if pos >= len(runes) {
		pos = len(runes) - 1
	}
	if !isIdentRune(runes[pos]) && pos > 0 && isIdentRune(runes[pos-1]) {
		pos--
	}
	if !isIdentRune(runes[pos]) {
		return ""
	}
	start := pos
	for start > 0 && isIdentRune(runes[start-1]) {
		start--
	}
	end := pos + 1
	for end < len(runes) && isIdentRune(runes[end]) {
		end++
	}
	return string(runes[start:end])
}

func (s *Session) relWorkspacePath(fullPath, rootDir string) string {
	if rootDir == "" {
		return filepath.ToSlash(fullPath)
	}
	if rel, err := filepath.Rel(rootDir, fullPath); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(fullPath)
}

func (s *Session) collectWorkspaceTextFiles() ([]string, map[string]doc.BufferSnapshot, string) {
	s.mu.RLock()
	rootDir := s.workspace.RootDir
	openByPath := make(map[string]doc.BufferSnapshot, len(s.docs))
	for _, d := range s.docs {
		if strings.TrimSpace(d.Path) != "" {
			openByPath[filepath.Clean(d.Path)] = d
		}
	}
	s.mu.RUnlock()

	seen := make(map[string]bool)
	var files []string
	if rootDir != "" && s.fsys != nil {
		if walked, err := s.fsys.WalkFiles(rootDir, 3000); err == nil {
			for _, f := range walked {
				clean := filepath.Clean(f)
				slash := filepath.ToSlash(clean)
				if strings.Contains(slash, "/.git/") ||
					strings.Contains(slash, "/.mach/") ||
					strings.Contains(slash, "/node_modules/") ||
					strings.Contains(slash, "/build/") ||
					strings.Contains(slash, "/.dart_tool/") {
					continue
				}
				if !seen[clean] {
					seen[clean] = true
					files = append(files, clean)
				}
			}
		}
	}
	for clean := range openByPath {
		if !seen[clean] {
			seen[clean] = true
			files = append(files, clean)
		}
	}
	sort.Strings(files)
	return files, openByPath, rootDir
}

func registerTier2SearchAndUsagesCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "navigate.replaceInFiles",
		Summary:     "Workspace-wide Search & Replace (Ctrl+Shift+R) with regex capture groups, inline diff preview, per-file filtering, and transactional undo",
		ParamSchema: `{"query": "string", "replacement": "string", "caseSensitive": "optional bool", "wholeWord": "optional bool", "regex": "optional bool", "fileGlob": "optional string", "paths": "optional []string", "previewOnly": "optional bool", "limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Query         string   `json:"query"`
				Replacement   string   `json:"replacement"`
				CaseSensitive bool     `json:"caseSensitive"`
				WholeWord     bool     `json:"wholeWord"`
				Regex         bool     `json:"regex"`
				FileGlob      string   `json:"fileGlob"`
				Paths         []string `json:"paths"`
				PreviewOnly   bool     `json:"previewOnly"`
				Limit         int      `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Query == "" {
				return nil, fmt.Errorf("%w: query is required", ErrInvalidParams)
			}
			if p.Limit < 0 || p.Limit > 2000 {
				return nil, fmt.Errorf("%w: limit must be in 0..2000", ErrInvalidParams)
			}
			limit := p.Limit
			if limit == 0 {
				limit = 500
			}

			re, err := compileSearchRegexp(p.Query, p.CaseSensitive, p.WholeWord, p.Regex)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid search pattern: %v", ErrInvalidParams, err)
			}

			allowPaths := make(map[string]bool, len(p.Paths))
			for _, fp := range p.Paths {
				if strings.TrimSpace(fp) != "" {
					allowPaths[filepath.Clean(fp)] = true
				}
			}

			files, openByPath, rootDir := s.collectWorkspaceTextFiles()
			var previews []ReplaceFilePreview
			totalReplacements := 0
			totalMatchesShown := 0

			type pendingFileWrite struct {
				path    string
				content string
				openDoc *doc.BufferSnapshot
			}
			var pending []pendingFileWrite

			for _, fullPath := range files {
				relPath := s.relWorkspacePath(fullPath, rootDir)
				if len(allowPaths) > 0 && !allowPaths[fullPath] && !allowPaths[relPath] {
					continue
				}
				if !matchesOptionalGlob(relPath, p.FileGlob) {
					continue
				}

				var src string
				var openSnap *doc.BufferSnapshot
				if d, isOpen := openByPath[fullPath]; isOpen {
					copySnap := d
					openSnap = &copySnap
					src = d.Rope.String()
				} else if s.fsys != nil {
					b, rErr := s.fsys.ReadFile(fullPath, 2<<20)
					if rErr != nil || isBinaryBytes(b) {
						continue
					}
					src = string(b)
				} else {
					continue
				}

				lines := strings.Split(src, "\n")
				var fileMatches []ReplacePreviewMatch
				var outLines []string
				if !p.PreviewOnly {
					outLines = make([]string, len(lines))
				}
				fileChanged := false

				for idx, rawLine := range lines {
					lineHasCR := strings.HasSuffix(rawLine, "\r")
					line := strings.TrimSuffix(rawLine, "\r")
					locs := re.FindAllStringIndex(line, -1)
					if len(locs) == 0 {
						if !p.PreviewOnly {
							outLines[idx] = rawLine
						}
						continue
					}

					var replacedLine string
					if p.Regex {
						replacedLine = re.ReplaceAllString(line, p.Replacement)
					} else {
						replacedLine = re.ReplaceAllLiteralString(line, p.Replacement)
					}
					if replacedLine != line {
						fileChanged = true
					}
					if !p.PreviewOnly {
						if lineHasCR {
							outLines[idx] = replacedLine + "\r"
						} else {
							outLines[idx] = replacedLine
						}
					}
					totalReplacements += len(locs)
					if totalMatchesShown < limit {
						firstLoc := locs[0]
						fileMatches = append(fileMatches, ReplacePreviewMatch{
							Line:       idx + 1,
							Column:     firstLoc[0] + 1,
							MatchText:  line[firstLoc[0]:firstLoc[1]],
							BeforeLine: line,
							AfterLine:  replacedLine,
						})
						totalMatchesShown++
					}
				}

				if len(fileMatches) > 0 || fileChanged {
					previews = append(previews, ReplaceFilePreview{
						Path:       fullPath,
						RelPath:    relPath,
						MatchCount: len(fileMatches),
						Matches:    fileMatches,
					})
					if !p.PreviewOnly && fileChanged {
						pending = append(pending, pendingFileWrite{
							path:    fullPath,
							content: strings.Join(outLines, "\n"),
							openDoc: openSnap,
						})
					}
				}
			}

			if !p.PreviewOnly && len(pending) > 0 {
				var txSteps []ops.BufferStep
				var updatedOpen []doc.BufferSnapshot

				s.mu.Lock()
				for _, pw := range pending {
					if pw.openDoc != nil {
						if cur, ok := s.docs[pw.openDoc.ID]; ok {
							nextRope, rErr := text.NewRope(pw.content)
							if rErr == nil {
								before := cur
								after := cur.RebaseAfterEdit(nextRope, 0, cur.Rope.ByteLen(), len(pw.content))
								after.Dirty = false
								s.docs[cur.ID] = after
								s.viewCache.Forget(cur.ID)
								s.rebuildSyntaxTreeLocked(after)
								txSteps = append(txSteps, ops.BufferStep{
									DocID:  cur.ID,
									Before: before,
									After:  after,
								})
								updatedOpen = append(updatedOpen, after)
							}
						}
					}
				}
				if len(txSteps) > 0 {
					s.history.Push(ops.Transaction{
						Label: fmt.Sprintf("Replace in Files (%q -> %q)", p.Query, p.Replacement),
						Steps: txSteps,
					})
				}
				s.mu.Unlock()

				for _, pw := range pending {
					if s.fsys != nil {
						s.setDocDiskBaselineByPath(pw.path, []byte(pw.content))
						_, _ = s.fsys.WriteFileAtomic(pw.path, []byte(pw.content), "replaceInFiles")
					}
				}
				for _, snap := range updatedOpen {
					s.syncDocToLSPImmediate(snap)
				}
				if rootDir != "" && s.stubIndex != nil && s.fsys != nil {
					_, _ = s.stubIndex.IndexWorkspace(s.fsys, rootDir, nil)
				}
			}

			if previews == nil {
				previews = []ReplaceFilePreview{}
			}
			return map[string]any{
				"query":            p.Query,
				"replacement":      p.Replacement,
				"previewOnly":      p.PreviewOnly,
				"applied":          !p.PreviewOnly && len(pending) > 0,
				"fileCount":        len(previews),
				"replacementCount": totalReplacements,
				"files":            previews,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.findUsages",
		Summary:     "Find all references & definitions of a symbol across the workspace (IntelliJ Alt+F7) via LSP + StubIndex",
		ParamSchema: `{"docId": "optional string", "path": "optional string", "line": "optional int", "col": "optional int", "symbol": "optional string", "limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID  string `json:"docId"`
				Path   string `json:"path"`
				Line   *int   `json:"line"`
				Col    *int   `json:"col"`
				Symbol string `json:"symbol"`
				Limit  int    `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Limit < 0 || p.Limit > 1000 {
				return nil, fmt.Errorf("%w: limit must be in 0..1000", ErrInvalidParams)
			}
			limit := p.Limit
			if limit == 0 {
				limit = 200
			}

			symbol := strings.TrimSpace(p.Symbol)
			var targetSnap doc.BufferSnapshot
			hasSnap := false
			line0, col0 := 0, 0

			if strings.TrimSpace(p.DocID) != "" {
				s.mu.RLock()
				snap, ok := s.docs[doc.DocID(p.DocID)]
				s.mu.RUnlock()
				if !ok {
					return nil, ErrUnknownDoc
				}
				targetSnap = snap
				hasSnap = true
				if len(snap.Selections) > 0 {
					if lc, err := snap.Rope.ByteToLineCol(clampInt(snap.Selections[0].HeadOffset, 0, snap.Rope.ByteLen())); err == nil {
						line0, col0 = lc.Line, lc.Col
					}
				}
			}
			if p.Line != nil && *p.Line >= 0 {
				line0 = *p.Line
			}
			if p.Col != nil && *p.Col >= 0 {
				col0 = *p.Col
			}
			if symbol == "" && hasSnap {
				symbol = extractIdentAtLineCol(targetSnap.Rope.String(), line0, col0)
			}
			if symbol == "" && strings.TrimSpace(p.Path) != "" && s.fsys != nil {
				if b, err := s.fsys.ReadFile(filepath.Clean(p.Path), 2<<20); err == nil {
					symbol = extractIdentAtLineCol(string(b), line0, col0)
				}
			}
			if symbol == "" {
				return nil, fmt.Errorf("%w: symbol or caret on an identifier is required", ErrInvalidParams)
			}

			files, openByPath, rootDir := s.collectWorkspaceTextFiles()

			// Build definition lookup from StubIndex so definition rows are clearly tagged.
			defLocs := make(map[string]bool)
			if s.stubIndex != nil {
				for _, sym := range s.stubIndex.Search(symbol, 40) {
					if sym.Name == symbol {
						defLocs[fmt.Sprintf("%s:%d", filepath.Clean(sym.Path), sym.Line)] = true
					}
				}
			}

			// Helper to read one line preview safely.
			readLinePreview := func(fullPath string, line1 int) string {
				var src string
				if d, ok := openByPath[filepath.Clean(fullPath)]; ok {
					src = d.Rope.String()
				} else if s.fsys != nil {
					if b, err := s.fsys.ReadFile(fullPath, 2<<20); err == nil {
						src = string(b)
					}
				}
				if src == "" || line1 <= 0 {
					return ""
				}
				lines := strings.Split(src, "\n")
				if line1-1 >= len(lines) {
					return ""
				}
				return strings.TrimSpace(strings.TrimSuffix(lines[line1-1], "\r"))
			}

			var usages []UsageItem
			source := "stub-index"

			// 1. Try attached LSP `textDocument/references` first when available.
			if hasSnap {
				s.mu.RLock()
				var sup *lsp.Supervisor
				switch targetSnap.Language {
				case doc.LangGo:
					sup = s.goLSP
				case doc.LangDart:
					sup = s.dartLSP
				case doc.LangJava:
					sup = s.javaLSP
				}
				s.mu.RUnlock()
				if sup != nil && sup.Status().Attached {
					ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
					locs, err := sup.References(ctx, targetSnap.Path, line0, col0, true)
					cancel()
					if err == nil && len(locs) > 0 {
						source = "lsp"
						for _, loc := range locs {
							if len(usages) >= limit {
								break
							}
							clean := filepath.Clean(loc.Path)
							line1 := loc.Line + 1
							kind := "usage"
							if defLocs[fmt.Sprintf("%s:%d", clean, line1)] {
								kind = "definition"
							}
							usages = append(usages, UsageItem{
								Path:    clean,
								RelPath: s.relWorkspacePath(clean, rootDir),
								Line:    line1,
								Column:  loc.Col + 1,
								Preview: readLinePreview(clean, line1),
								Kind:    kind,
								Source:  loc.Source,
							})
						}
					}
				}
			}

			// 2. Fallback / offline whole-word identifier scan across workspace files.
			if len(usages) == 0 {
				re, err := compileSearchRegexp(symbol, true, true, false)
				if err != nil {
					return nil, fmt.Errorf("%w: invalid symbol: %v", ErrInvalidParams, err)
				}
				for _, fullPath := range files {
					if len(usages) >= limit {
						break
					}
					var src string
					if d, ok := openByPath[fullPath]; ok {
						src = d.Rope.String()
					} else if s.fsys != nil {
						b, rErr := s.fsys.ReadFile(fullPath, 2<<20)
						if rErr != nil || isBinaryBytes(b) {
							continue
						}
						src = string(b)
					}
					if !strings.Contains(src, symbol) {
						continue
					}
					relPath := s.relWorkspacePath(fullPath, rootDir)
					for idx, rawLine := range strings.Split(src, "\n") {
						if len(usages) >= limit {
							break
						}
						line := strings.TrimSuffix(rawLine, "\r")
						loc := re.FindStringIndex(line)
						if loc == nil {
							continue
						}
						line1 := idx + 1
						kind := "usage"
						if defLocs[fmt.Sprintf("%s:%d", fullPath, line1)] {
							kind = "definition"
						}
						usages = append(usages, UsageItem{
							Path:    fullPath,
							RelPath: relPath,
							Line:    line1,
							Column:  loc[0] + 1,
							Preview: strings.TrimSpace(line),
							Kind:    kind,
							Source:  "stub-index",
						})
					}
				}
			}

			// Group usages by file while preserving deterministic ordering.
			groupOrder := make([]string, 0)
			groupMap := make(map[string]*UsageFileGroup)
			for _, u := range usages {
				g, exists := groupMap[u.Path]
				if !exists {
					g = &UsageFileGroup{
						Path:    u.Path,
						RelPath: u.RelPath,
					}
					groupMap[u.Path] = g
					groupOrder = append(groupOrder, u.Path)
				}
				g.Usages = append(g.Usages, u)
				g.Count = len(g.Usages)
			}
			groups := make([]UsageFileGroup, 0, len(groupOrder))
			for _, pth := range groupOrder {
				groups = append(groups, *groupMap[pth])
			}
			if usages == nil {
				usages = []UsageItem{}
			}
			return map[string]any{
				"symbol":     symbol,
				"source":     source,
				"count":      len(usages),
				"fileCount":  len(groups),
				"usages":     usages,
				"fileGroups": groups,
			}, nil
		},
	})
}

package editorview

import (
	"strings"
	"unicode/utf8"

	"mach.dev/engine/doc"
	"mach.dev/engine/text"
)

// StickyScope describes one enclosing class/type/func/method header pinned at
// the top of the editor viewport during Sticky Scroll.
type StickyScope struct {
	LineNumber int    `json:"lineNumber"` // 1-based line number of declaration
	Text       string `json:"text"`       // trimmed single-line header preview
	Kind       string `json:"kind"`       // "class" | "interface" | "struct" | "func" | "method" | "scope"
}

// OverviewMarker marks one line on the right-edge Error & Change Stripe scrollbar.
type OverviewMarker struct {
	Line int    `json:"line"` // 1-based logical line
	Kind string `json:"kind"` // "error" | "warning" | "breakpoint" | "bookmark" | "git_added" | "git_modified" | "git_deleted" | "debug"
}

const (
	maxStickyScopes    = 3
	maxStickyScanLines = 400
	maxOverviewMarkers = 300
)

func classifyScopeHeader(trimmed string, lang doc.LanguageID) (string, bool) {
	if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
		return "", false
	}
	// Ignore control-flow statements so Sticky Scroll stays focused on declarations.
	for _, kw := range []string{"if ", "if(", "for ", "for(", "while ", "while(", "switch ", "switch(", "else", "try", "catch", "finally", "select ", "case ", "default:"} {
		if strings.HasPrefix(trimmed, kw) || trimmed == strings.TrimSpace(kw) {
			return "", false
		}
	}
	switch {
	case strings.HasPrefix(trimmed, "func "):
		return "func", true
	case strings.HasPrefix(trimmed, "type ") && (strings.Contains(trimmed, " struct") || strings.Contains(trimmed, " interface")):
		if strings.Contains(trimmed, " interface") {
			return "interface", true
		}
		return "struct", true
	case strings.Contains(trimmed, "class ") || strings.HasPrefix(trimmed, "class "):
		return "class", true
	case strings.Contains(trimmed, "interface ") || strings.HasPrefix(trimmed, "interface "):
		return "interface", true
	case strings.Contains(trimmed, "enum ") || strings.HasPrefix(trimmed, "enum "):
		return "class", true
	case strings.HasPrefix(trimmed, "extension ") || strings.HasPrefix(trimmed, "mixin "):
		return "class", true
	case strings.HasPrefix(trimmed, "fn ") || strings.HasPrefix(trimmed, "pub fn ") || strings.HasPrefix(trimmed, "impl "):
		return "func", true
	}
	// Java / Dart / C-style method header ending with `{` and containing `(` and `)`.
	if (lang == doc.LangJava || lang == doc.LangDart || lang == doc.LangGo) &&
		strings.Contains(trimmed, "(") && strings.Contains(trimmed, ")") && strings.HasSuffix(trimmed, "{") {
		return "method", true
	}
	return "", false
}

func countBracesOutsideStrings(line string) (opens int, closes int) {
	inSingle := false
	inDouble := false
	inBacktick := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if !inSingle && !inDouble && !inBacktick && ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			break
		}
		if (inSingle || inDouble) && ch == '\\' {
			escaped = true
			continue
		}
		switch ch {
		case '"':
			if !inSingle && !inBacktick {
				inDouble = !inDouble
			}
		case '\'':
			if !inDouble && !inBacktick {
				inSingle = !inSingle
			}
		case '`':
			if !inSingle && !inDouble {
				inBacktick = !inBacktick
			}
		case '{':
			if !inSingle && !inDouble && !inBacktick {
				opens++
			}
		case '}':
			if !inSingle && !inDouble && !inBacktick {
				closes++
			}
		}
	}
	return opens, closes
}

// computeStickyScopes finds up to 3 nested enclosing declaration headers above
// startLine (0-based). Returns nil immediately when startLine == 0 so P1/P2
// top-of-file snapshots pay zero cost.
func computeStickyScopes(rp text.Rope, lang doc.LanguageID, startLine int) []StickyScope {
	if startLine <= 0 {
		return nil
	}
	total := rp.LineCount()
	if total == 0 {
		return nil
	}
	if startLine >= total {
		startLine = total - 1
	}

	limit := startLine - maxStickyScanLines
	if limit < 0 {
		limit = 0
	}

	// Scan backward from startLine-1 tracking net brace depth. Whenever a line
	// opens more braces than we've seen closed below it (depth drops below 0),
	// that line opens an enclosing block around startLine!
	depth := 0
	var reversed []StickyScope
	window := readLineWindow(rp, limit, startLine)
	for ln := startLine - 1; ln >= limit && len(reversed) < maxStickyScopes; ln-- {
		raw, _ := window.at(rp, ln)
		opens, closes := countBracesOutsideStrings(raw)
		if opens == 0 && closes == 0 {
			continue
		}
		// Walking backward: a closing brace '}' means we're entering a sibling block below us.
		depth += closes
		if opens > 0 {
			if opens > depth {
				// This line opens a scope that strictly encloses startLine.
				depth = 0
				trimmed := strings.TrimSpace(raw)
				headerLine := ln
				headerText := trimmed
				// Handle multi-line signatures where `{` is on its own line.
				if trimmed == "{" && ln > limit {
					prev, _ := window.at(rp, ln-1)
					headerLine = ln - 1
					headerText = strings.TrimSpace(prev)
				}
				if kind, ok := classifyScopeHeader(headerText, lang); ok {
					if len(headerText) > 96 {
						end := 93
						for !utf8.RuneStart(headerText[end]) {
							end--
						}
						headerText = headerText[:end] + "..."
					} else {
						// A sticky header should not retain the entire scan window.
						headerText = strings.Clone(headerText)
					}
					reversed = append(reversed, StickyScope{
						LineNumber: headerLine + 1,
						Text:       headerText,
						Kind:       kind,
					})
				}
			} else {
				depth -= opens
			}
		}
	}

	if len(reversed) == 0 {
		return nil
	}
	// Reverse to outermost -> innermost order.
	out := make([]StickyScope, len(reversed))
	for i := range reversed {
		out[i] = reversed[len(reversed)-1-i]
	}
	return out
}

// collectOverviewMarkers builds the bounded marker list for the right-edge
// Error & Change Stripe scrollbar in O(markers) without scanning the Rope.
func collectOverviewMarkers(snap doc.BufferSnapshot, opts Options) []OverviewMarker {
	est := len(snap.Diagnostics) + len(opts.BreakpointLines) + len(opts.BookmarkLines) + len(opts.GitGutterLines)
	if opts.DebugActiveLine > 0 {
		est++
	}
	if est == 0 {
		return nil
	}
	out := make([]OverviewMarker, 0, min(est, maxOverviewMarkers))
	type markerKey struct {
		line int
		kind string
	}
	seen := make(map[markerKey]bool, min(est, maxOverviewMarkers))
	add := func(line int, kind string) {
		if line <= 0 || kind == "" || len(out) >= maxOverviewMarkers {
			return
		}
		k := markerKey{line: line, kind: kind}
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, OverviewMarker{Line: line, Kind: kind})
	}

	if opts.DebugActiveLine > 0 {
		add(opts.DebugActiveLine, "debug")
	}
	docBytes := snap.Rope.ByteLen()
	for _, dg := range snap.Diagnostics {
		if len(out) >= maxOverviewMarkers {
			break
		}
		off := clampOffset(dg.Start.Offset, docBytes)
		lc, err := snap.Rope.ByteToLineCol(off)
		if err != nil {
			continue
		}
		kind := "warning"
		if dg.Severity == doc.SeverityError {
			kind = "error"
		}
		add(lc.Line+1, kind)
	}
	for ln := range opts.BreakpointLines {
		add(ln, "breakpoint")
	}
	for ln := range opts.BookmarkLines {
		add(ln, "bookmark")
	}
	for ln, mark := range opts.GitGutterLines {
		switch mark.Kind {
		case "added":
			add(ln, "git_added")
		case "modified":
			add(ln, "git_modified")
		case "deleted":
			add(ln, "git_deleted")
		}
	}
	return out
}

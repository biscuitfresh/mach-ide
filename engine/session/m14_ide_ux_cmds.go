package session

import (
	"context"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mach.dev/engine/doc"
	"mach.dev/engine/lsp"
	"mach.dev/engine/text"
)

// CompletionCandidate is a single ranked completion entry returned by `code.complete`.
type CompletionCandidate struct {
	Label         string `json:"label"`
	Kind          string `json:"kind"`
	Detail        string `json:"detail,omitempty"`
	InsertText    string `json:"insertText"`
	Documentation string `json:"documentation,omitempty"`
}

const maxFallbackDiagBytes = 512 << 10 // 512 KiB fast syntax-check guard

// applyFallbackDiagnostics populates fast in-process Go syntax diagnostics when
// `gopls` is not attached so live squiggles & PROBLEMS work out of the box.
func (s *Session) applyFallbackDiagnostics(snap doc.BufferSnapshot) {
	if snap.Language != doc.LangGo || snap.Rope.ByteLen() == 0 || snap.Rope.ByteLen() > maxFallbackDiagBytes {
		return
	}
	src := snap.Rope.String()
	fset := token.NewFileSet()
	_, err := parser.ParseFile(fset, snap.Path, src, parser.AllErrors)

	var nextDiags []doc.Diagnostic
	if err != nil {
		if list, ok := err.(scanner.ErrorList); ok {
			for i, se := range list {
				if i >= 32 {
					break
				}
				off := clampInt(se.Pos.Offset, 0, snap.Rope.ByteLen())
				endOff := min(snap.Rope.ByteLen(), off+1)
				// Extend underline across the offending token when available.
				for endOff < len(src) && (isIdentByte(src[endOff]) || (!isSpaceByte(src[endOff]) && endOff-off < 12)) {
					if src[endOff] == '\n' {
						break
					}
					endOff++
				}
				nextDiags = append(nextDiags, doc.Diagnostic{
					Start:    text.Anchor{Offset: off, Bias: text.BiasLeft},
					End:      text.Anchor{Offset: endOff, Bias: text.BiasRight},
					Severity: doc.SeverityError,
					Source:   "go/parser",
					Message:  se.Msg,
				})
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.docs[snap.ID]
	if !ok || cur.Revision != snap.Revision {
		return
	}
	// Never overwrite live LSP diagnostics if any were published concurrently.
	for _, existing := range cur.Diagnostics {
		if existing.Source != "" && existing.Source != "go/parser" {
			return
		}
	}
	cur.Diagnostics = nextDiags
	s.docs[snap.ID] = cur
}

func isIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func resolveLineCol(snap doc.BufferSnapshot, linePtr, colPtr *int) (int, int, int, error) {
	line, col := 0, 0
	if len(snap.Selections) > 0 {
		off := clampInt(snap.Selections[0].HeadOffset, 0, snap.Rope.ByteLen())
		if lc, err := snap.Rope.ByteToLineCol(off); err == nil {
			line, col = lc.Line, lc.Col
		}
	}
	if linePtr != nil {
		if *linePtr < 0 {
			return 0, 0, 0, fmt.Errorf("%w: line must be non-negative", ErrInvalidParams)
		}
		line = *linePtr
	}
	if colPtr != nil {
		if *colPtr < 0 {
			return 0, 0, 0, fmt.Errorf("%w: col must be non-negative", ErrInvalidParams)
		}
		col = *colPtr
	}
	if snap.Rope.LineCount() == 0 {
		return 0, 0, 0, nil
	}
	if line >= snap.Rope.LineCount() {
		line = snap.Rope.LineCount() - 1
	}
	lineText, _ := snap.Rope.LineText(line)
	if col > len(lineText) {
		col = len(lineText)
	}
	off, err := snap.Rope.LineColToByte(text.LineCol{Line: line, Col: col})
	if err != nil {
		off = clampInt(off, 0, snap.Rope.ByteLen())
	}
	return line, col, off, nil
}

func byteColToUTF16(lineText string, byteCol int) int {
	if byteCol > len(lineText) {
		byteCol = len(lineText)
	}
	u16 := 0
	for i, r := range lineText {
		if i >= byteCol {
			break
		}
		if r >= 0x10000 {
			u16 += 2
		} else {
			u16++
		}
	}
	return u16
}

func extractWordPrefix(lineText string, col int) (prefix string, startCol int) {
	if col > len(lineText) {
		col = len(lineText)
	}
	start := col
	for start > 0 {
		r, sz := utf8.DecodeLastRuneInString(lineText[:start])
		if r == utf8.RuneError && sz <= 1 {
			break
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		start -= sz
	}
	return lineText[start:col], start
}

func extractWordAt(lineText string, col int) string {
	if col > len(lineText) {
		col = len(lineText)
	}
	start := col
	for start > 0 {
		r, sz := utf8.DecodeLastRuneInString(lineText[:start])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		start -= sz
	}
	end := col
	for end < len(lineText) {
		r, sz := utf8.DecodeRuneInString(lineText[end:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		end += sz
	}
	return lineText[start:end]
}

func lspCompletionKindName(kind int) string {
	switch kind {
	case 2:
		return "method"
	case 3:
		return "function"
	case 4:
		return "constructor"
	case 5:
		return "field"
	case 6:
		return "variable"
	case 7:
		return "class"
	case 8:
		return "interface"
	case 9:
		return "module"
	case 10:
		return "property"
	case 14:
		return "keyword"
	case 15:
		return "snippet"
	case 22:
		return "struct"
	default:
		return "symbol"
	}
}

func languageFallbackKeywords(lang doc.LanguageID) []CompletionCandidate {
	switch lang {
	case doc.LangDart:
		return []CompletionCandidate{
			{Label: "StatelessWidget", Kind: "class", Detail: "package:flutter/widgets.dart", InsertText: "StatelessWidget"},
			{Label: "StatefulWidget", Kind: "class", Detail: "package:flutter/widgets.dart", InsertText: "StatefulWidget"},
			{Label: "BuildContext", Kind: "class", Detail: "package:flutter/widgets.dart", InsertText: "BuildContext"},
			{Label: "Widget", Kind: "class", Detail: "package:flutter/widgets.dart", InsertText: "Widget"},
			{Label: "Container", Kind: "class", Detail: "Flutter layout widget", InsertText: "Container"},
			{Label: "Column", Kind: "class", Detail: "Flutter flex column", InsertText: "Column"},
			{Label: "Row", Kind: "class", Detail: "Flutter flex row", InsertText: "Row"},
			{Label: "Expanded", Kind: "class", Detail: "Flutter flex child", InsertText: "Expanded"},
			{Label: "Future", Kind: "class", Detail: "dart:async", InsertText: "Future"},
			{Label: "async", Kind: "keyword", Detail: "Dart keyword", InsertText: "async"},
			{Label: "await", Kind: "keyword", Detail: "Dart keyword", InsertText: "await"},
			{Label: "final", Kind: "keyword", Detail: "Dart keyword", InsertText: "final"},
			{Label: "const", Kind: "keyword", Detail: "Dart keyword", InsertText: "const"},
			{Label: "return", Kind: "keyword", Detail: "Dart keyword", InsertText: "return"},
		}
	default:
		return []CompletionCandidate{
			{Label: "func", Kind: "keyword", Detail: "Go declaration", InsertText: "func"},
			{Label: "struct", Kind: "keyword", Detail: "Go composite type", InsertText: "struct"},
			{Label: "interface", Kind: "keyword", Detail: "Go interface type", InsertText: "interface"},
			{Label: "context.Context", Kind: "interface", Detail: "stdlib context", InsertText: "context.Context"},
			{Label: "error", Kind: "interface", Detail: "Go builtin error", InsertText: "error"},
			{Label: "fmt.Errorf", Kind: "function", Detail: "func(format string, a ...any) error", InsertText: "fmt.Errorf"},
			{Label: "return", Kind: "keyword", Detail: "Go keyword", InsertText: "return"},
			{Label: "defer", Kind: "keyword", Detail: "Go keyword", InsertText: "defer"},
			{Label: "select", Kind: "keyword", Detail: "Go keyword", InsertText: "select"},
			{Label: "switch", Kind: "keyword", Detail: "Go keyword", InsertText: "switch"},
			{Label: "package", Kind: "keyword", Detail: "Go keyword", InsertText: "package"},
			{Label: "import", Kind: "keyword", Detail: "Go keyword", InsertText: "import"},
		}
	}
}

func collectBufferIdentifiers(src string, maxCount int) []string {
	seen := make(map[string]bool)
	var out []string
	i := 0
	for i < len(src) && len(out) < maxCount {
		if (src[i] >= 'a' && src[i] <= 'z') || (src[i] >= 'A' && src[i] <= 'Z') || src[i] == '_' {
			start := i
			i++
			for i < len(src) && isIdentByte(src[i]) {
				i++
			}
			word := src[start:i]
			if len(word) >= 2 && !seen[word] {
				seen[word] = true
				out = append(out, word)
			}
		} else {
			i++
		}
	}
	return out
}

func scoreCompletion(label, prefix string) (int, bool) {
	if prefix == "" {
		return 10, true
	}
	if strings.HasPrefix(label, prefix) {
		return 100 - min(40, len(label)-len(prefix)), true
	}
	lowerL := strings.ToLower(label)
	lowerP := strings.ToLower(prefix)
	if strings.HasPrefix(lowerL, lowerP) {
		return 75 - min(30, len(label)-len(prefix)), true
	}
	if strings.Contains(lowerL, lowerP) {
		return 40, true
	}
	// Subsequence / CamelHump match.
	pi := 0
	for li := 0; li < len(lowerL) && pi < len(lowerP); li++ {
		if lowerL[li] == lowerP[pi] {
			pi++
		}
	}
	if pi == len(lowerP) {
		return 25, true
	}
	return 0, false
}

func findInFileSymbolHover(src, symbol string) (signature, docs string, line1 int) {
	if symbol == "" {
		return "", "", 0
	}
	lines := strings.Split(src, "\n")
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		isDecl := strings.HasPrefix(trimmed, "func ") ||
			strings.HasPrefix(trimmed, "type ") ||
			strings.HasPrefix(trimmed, "var ") ||
			strings.HasPrefix(trimmed, "const ") ||
			strings.HasPrefix(trimmed, "class ") ||
			strings.HasPrefix(trimmed, "enum ") ||
			strings.HasPrefix(trimmed, "mixin ")
		if !isDecl {
			continue
		}
		if !strings.Contains(trimmed, symbol) {
			continue
		}
		// Ensure word boundary around symbol in declaration line.
		idx := strings.Index(trimmed, symbol)
		if idx > 0 && isIdentByte(trimmed[idx-1]) {
			continue
		}
		endIdx := idx + len(symbol)
		if endIdx < len(trimmed) && isIdentByte(trimmed[endIdx]) {
			continue
		}
		var docLines []string
		for j := i - 1; j >= 0 && j >= i-8; j-- {
			prev := strings.TrimSpace(lines[j])
			if strings.HasPrefix(prev, "//") {
				docLines = append([]string{strings.TrimSpace(strings.TrimPrefix(prev, "//"))}, docLines...)
			} else if strings.HasPrefix(prev, "///") {
				docLines = append([]string{strings.TrimSpace(strings.TrimPrefix(prev, "///"))}, docLines...)
			} else {
				break
			}
		}
		sig := strings.TrimSuffix(trimmed, "{")
		return strings.TrimSpace(sig), strings.Join(docLines, "\n"), i + 1
	}
	return "", "", 0
}

func registerM14IDEUXCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "code.complete",
		Summary:     "Return ranked semantic completions from gopls/dart-lsp or StubIndex + buffer fallback (Ctrl+Space)",
		ParamSchema: `{"docId": "string", "line": "optional int", "col": "optional int", "limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Line  *int   `json:"line"`
				Col   *int   `json:"col"`
				Limit int    `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			limit := p.Limit
			if limit <= 0 {
				limit = 25
			}
			if limit > 100 {
				limit = 100
			}

			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			var sup *lsp.Supervisor
			if ok {
				switch snap.Language {
				case doc.LangGo:
					sup = s.goLSP
				case doc.LangDart:
					sup = s.dartLSP
				}
			}
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}

			line, col, caretOff, err := resolveLineCol(snap, p.Line, p.Col)
			if err != nil {
				return nil, err
			}
			lineText, _ := snap.Rope.LineText(line)
			prefix, startCol := extractWordPrefix(lineText, col)
			replaceStart := caretOff - (col - startCol)
			if replaceStart < 0 {
				replaceStart = 0
			}

			// 1. Live LSP completion when attached.
			if sup != nil && sup.Status().Attached {
				ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
				lspItems, lErr := sup.Completion(ctx, snap.Path, line, byteColToUTF16(lineText, col))
				cancel()
				if lErr == nil && len(lspItems) > 0 {
					items := make([]CompletionCandidate, 0, min(limit, len(lspItems)))
					for _, it := range lspItems {
						if len(items) >= limit {
							break
						}
						ins := it.InsertText
						if ins == "" {
							ins = it.Label
						}
						items = append(items, CompletionCandidate{
							Label:      it.Label,
							Kind:       lspCompletionKindName(it.Kind),
							Detail:     it.Detail,
							InsertText: ins,
						})
					}
					return map[string]any{
						"docId":              string(snap.ID),
						"prefix":             prefix,
						"replaceStartOffset": replaceStart,
						"replaceEndOffset":   caretOff,
						"source":             sup.Status().Name,
						"lspAttached":        true,
						"items":              items,
						"count":              len(items),
					}, nil
				}
			}

			// 2. Honest fallback: StubIndex + current buffer identifiers + language keywords.
			type scored struct {
				cand  CompletionCandidate
				score int
			}
			seen := make(map[string]bool)
			var ranked []scored
			addCandidate := func(c CompletionCandidate, boost int) {
				if c.Label == "" || seen[c.Label] || c.Label == prefix {
					return
				}
				sc, matched := scoreCompletion(c.Label, prefix)
				if !matched {
					return
				}
				seen[c.Label] = true
				ranked = append(ranked, scored{cand: c, score: sc + boost})
			}

			for _, stub := range s.stubIndex.Search(prefix, limit*2) {
				addCandidate(CompletionCandidate{
					Label:      stub.Name,
					Kind:       string(stub.Kind),
					Detail:     filepath.Base(stub.Path),
					InsertText: stub.Name,
				}, 15)
			}
			for _, word := range collectBufferIdentifiers(snap.Rope.String(), 256) {
				addCandidate(CompletionCandidate{
					Label:      word,
					Kind:       "identifier",
					Detail:     filepath.Base(snap.Path),
					InsertText: word,
				}, 8)
			}
			for _, kw := range languageFallbackKeywords(snap.Language) {
				addCandidate(kw, 5)
			}

			sort.Slice(ranked, func(i, j int) bool {
				if ranked[i].score != ranked[j].score {
					return ranked[i].score > ranked[j].score
				}
				return ranked[i].cand.Label < ranked[j].cand.Label
			})
			if len(ranked) > limit {
				ranked = ranked[:limit]
			}
			items := make([]CompletionCandidate, 0, len(ranked))
			for _, r := range ranked {
				items = append(items, r.cand)
			}
			return map[string]any{
				"docId":              string(snap.ID),
				"prefix":             prefix,
				"replaceStartOffset": replaceStart,
				"replaceEndOffset":   caretOff,
				"source":             "stub-index",
				"lspAttached":        false,
				"items":              items,
				"count":              len(items),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "code.hover",
		Summary:     "Return symbol signature, documentation, and line diagnostics at cursor from LSP or StubIndex",
		ParamSchema: `{"docId": "string", "line": "optional int", "col": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Line  *int   `json:"line"`
				Col   *int   `json:"col"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}

			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			var sup *lsp.Supervisor
			if ok {
				switch snap.Language {
				case doc.LangGo:
					sup = s.goLSP
				case doc.LangDart:
					sup = s.dartLSP
				}
			}
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}

			line, col, caretOff, err := resolveLineCol(snap, p.Line, p.Col)
			if err != nil {
				return nil, err
			}
			lineText, _ := snap.Rope.LineText(line)
			symbol := extractWordAt(lineText, col)

			// Collect diagnostics overlapping the cursor line.
			var lineDiags []map[string]any
			for _, dg := range snap.Diagnostics {
				sLC, err := snap.Rope.ByteToLineCol(clampInt(dg.Start.Offset, 0, snap.Rope.ByteLen()))
				if err != nil {
					continue
				}
				if sLC.Line == line || (caretOff >= dg.Start.Offset && caretOff <= dg.End.Offset) {
					lineDiags = append(lineDiags, map[string]any{
						"severity": string(dg.Severity),
						"source":   dg.Source,
						"message":  dg.Message,
						"line":     sLC.Line + 1,
						"col":      sLC.Col + 1,
					})
				}
			}
			if lineDiags == nil {
				lineDiags = []map[string]any{}
			}

			// 1. Live LSP Hover when attached.
			if sup != nil && sup.Status().Attached {
				ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
				hr, hErr := sup.Hover(ctx, snap.Path, line, byteColToUTF16(lineText, col))
				cancel()
				if hErr == nil && strings.TrimSpace(hr.Contents) != "" {
					return map[string]any{
						"docId":         string(snap.ID),
						"symbol":        symbol,
						"signature":     hr.Contents,
						"documentation": "",
						"path":          snap.Path,
						"line":          line + 1,
						"source":        hr.Source,
						"lspAttached":   true,
						"diagnostics":   lineDiags,
					}, nil
				}
			}

			// 2. Honest fallback: in-file declaration + StubIndex lookup.
			sig, docText, declLine := findInFileSymbolHover(snap.Rope.String(), symbol)
			declPath := snap.Path
			source := "in-file"
			if sig == "" && symbol != "" {
				stubs := s.stubIndex.Search(symbol, 10)
				for _, st := range stubs {
					if st.Name == symbol {
						sig = fmt.Sprintf("%s %s", st.Kind, st.Name)
						docText = fmt.Sprintf("Defined at %s:%d", filepath.Base(st.Path), st.Line)
						declPath = st.Path
						declLine = st.Line
						source = "stub-index"
						break
					}
				}
			}
			if sig == "" && symbol != "" {
				sig = fmt.Sprintf("symbol %s", symbol)
				source = "stub-index"
			}

			return map[string]any{
				"docId":         string(snap.ID),
				"symbol":        symbol,
				"signature":     sig,
				"documentation": docText,
				"path":          declPath,
				"line":          declLine,
				"source":        source,
				"lspAttached":   false,
				"diagnostics":   lineDiags,
			}, nil
		},
	})
}

package session

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"mach.dev/engine/doc"
	"mach.dev/engine/lsp"
	"mach.dev/engine/text"
)

// extractCallContext walks backward from byte offset `col` in `lineText` (and up
// to 8 preceding lines if the call spans multiple lines) to find the enclosing
// call's callee identifier and 0-based active parameter index.
func extractCallContext(rp text.Rope, line0, col int) (callee string, activeParam int, found bool) {
	if line0 < 0 || line0 >= rp.LineCount() {
		return "", 0, false
	}
	startLn := max(0, line0-8)
	var b strings.Builder
	for ln := startLn; ln <= line0; ln++ {
		lt, err := rp.LineText(ln)
		if err != nil {
			continue
		}
		if ln == line0 {
			if col < 0 {
				col = 0
			}
			if col > len(lt) {
				col = len(lt)
			}
			b.WriteString(lt[:col])
		} else {
			b.WriteString(lt)
			b.WriteByte('\n')
		}
	}
	src := b.String()
	type parenFrame struct {
		openIdx      int
		commas       int
		bracketDepth int
		braceDepth   int
	}
	var stack []parenFrame
	depthBracket := 0
	depthBrace := 0
	inSingle := false
	inDouble := false
	inBacktick := false
	escaped := false

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if escaped {
			escaped = false
			continue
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
		default:
			if inSingle || inDouble || inBacktick {
				continue
			}
			switch ch {
			case '[':
				depthBracket++
			case ']':
				if depthBracket > 0 {
					depthBracket--
				}
			case '{':
				depthBrace++
			case '}':
				if depthBrace > 0 {
					depthBrace--
				}
			case '(':
				stack = append(stack, parenFrame{
					openIdx:      i,
					bracketDepth: depthBracket,
					braceDepth:   depthBrace,
				})
			case ')':
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case ',':
				if len(stack) > 0 {
					top := &stack[len(stack)-1]
					if depthBracket == top.bracketDepth && depthBrace == top.braceDepth {
						top.commas++
					}
				}
			}
		}
	}
	if len(stack) == 0 {
		return "", 0, false
	}
	top := stack[len(stack)-1]
	openParenIdx := top.openIdx
	commas := top.commas
	if openParenIdx <= 0 {
		return "", 0, false
	}
	end := openParenIdx
	for end > 0 && (src[end-1] == ' ' || src[end-1] == '\t') {
		end--
	}
	// Skip optional generic type argument list like `foo<T>(` or `foo[T](`.
	if end > 0 && (src[end-1] == ']' || src[end-1] == '>') {
		closeCh := src[end-1]
		openCh := byte('[')
		if closeCh == '>' {
			openCh = '<'
		}
		d := 0
		for end > 0 {
			end--
			if src[end] == closeCh {
				d++
			} else if src[end] == openCh {
				d--
				if d == 0 {
					break
				}
			}
		}
	}
	start := end
	for start > 0 && (isIdentByte(src[start-1]) || src[start-1] == '.') {
		start--
	}
	name := strings.Trim(src[start:end], ".")
	if name == "" {
		return "", 0, false
	}
	// Reject control-flow keywords like `if(`, `for(`, `switch(`, `return(`.
	switch name {
	case "if", "for", "while", "switch", "return", "catch", "func", "synchronized":
		return "", 0, false
	}
	return name, commas, true
}

func parseParamList(paramSrc string) []lsp.ParameterInfo {
	paramSrc = strings.TrimSpace(paramSrc)
	if paramSrc == "" {
		return nil
	}
	var out []lsp.ParameterInfo
	depth := 0
	start := 0
	for i := 0; i < len(paramSrc); i++ {
		switch paramSrc[i] {
		case '(', '[', '<', '{':
			depth++
		case ')', ']', '>', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				part := strings.TrimSpace(paramSrc[start:i])
				if part != "" {
					out = append(out, lsp.ParameterInfo{Label: part})
				}
				start = i + 1
			}
		}
	}
	if tail := strings.TrimSpace(paramSrc[start:]); tail != "" {
		out = append(out, lsp.ParameterInfo{Label: tail})
	}
	return out
}

func extractParamsFromSignatureLabel(label string) []lsp.ParameterInfo {
	open := strings.IndexByte(label, '(')
	if open < 0 {
		return nil
	}
	// For Go method receivers `func (s *Session) Foo(a int, b string)`, advance to the 2nd `(`.
	if strings.HasPrefix(strings.TrimSpace(label), "func (") {
		if closeRecv := strings.IndexByte(label[open:], ')'); closeRecv >= 0 {
			if nextOpen := strings.IndexByte(label[open+closeRecv+1:], '('); nextOpen >= 0 {
				open = open + closeRecv + 1 + nextOpen
			}
		}
	}
	depth := 0
	for i := open; i < len(label); i++ {
		if label[i] == '(' {
			depth++
		} else if label[i] == ')' {
			depth--
			if depth == 0 {
				return parseParamList(label[open+1 : i])
			}
		}
	}
	return nil
}

var builtinSignatures = map[string]lsp.SignatureInfo{
	"fmt.Printf":        {Label: "func Printf(format string, a ...any) (n int, err error)", Documentation: "Formats according to a format specifier and writes to standard output."},
	"fmt.Sprintf":       {Label: "func Sprintf(format string, a ...any) string", Documentation: "Formats according to a format specifier and returns the resulting string."},
	"fmt.Errorf":        {Label: "func Errorf(format string, a ...any) error", Documentation: "Formats according to a format specifier and returns the string as an error."},
	"append":            {Label: "func append(slice []Type, elems ...Type) []Type", Documentation: "Appends elements to the end of a slice."},
	"make":              {Label: "func make(t Type, size ...IntegerType) Type", Documentation: "Allocates and initializes a slice, map, or channel."},
	"copy":              {Label: "func copy(dst []Type, src []Type) int", Documentation: "Copies elements from a source slice into a destination slice."},
	"System.out.printf": {Label: "PrintStream printf(String format, Object... args)", Documentation: "Writes a formatted string to this output stream."},
	"String.format":     {Label: "String format(String format, Object... args)", Documentation: "Returns a formatted string using the specified format string and arguments."},
	"print":             {Label: "void print(Object? object)", Documentation: "Prints a string representation of the object to the console."},
}

func findBufferSignatureForCallee(content string, shortName string, lang doc.LanguageID) (lsp.SignatureInfo, bool) {
	if shortName == "" || len(content) > 2<<20 {
		return lsp.SignatureInfo{}, false
	}
	quoted := regexp.QuoteMeta(shortName)
	var re *regexp.Regexp
	switch lang {
	case doc.LangGo:
		re = regexp.MustCompile(`(?m)^\s*(func\s+(?:\([^)]*\)\s*)?` + quoted + `\s*\([^)]*\)[^{\n]*)`)
	case doc.LangJava:
		re = regexp.MustCompile(`(?m)^\s*((?:public|private|protected|static|final|synchronized|abstract|\s)+[\w<>\[\], ?]+\s+` + quoted + `\s*\([^)]*\))`)
	case doc.LangDart:
		re = regexp.MustCompile(`(?m)^\s*((?:static\s+|Future<[^>]+>\s+|void\s+|[\w<>?]+\s+)?` + quoted + `\s*\([^)]*\))`)
	default:
		re = regexp.MustCompile(`(?m)^\s*((?:func|fn|def|function)?\s*` + quoted + `\s*\([^)]*\)[^{\n]*)`)
	}
	m := re.FindStringSubmatch(content)
	if len(m) < 2 {
		return lsp.SignatureInfo{}, false
	}
	label := strings.TrimSpace(m[1])
	return lsp.SignatureInfo{
		Label:      label,
		Parameters: extractParamsFromSignatureLabel(label),
	}, true
}

func (s *Session) fallbackSignatureHelp(snap doc.BufferSnapshot, callee string, activeParam int) lsp.SignatureHelpResult {
	shortName := callee
	if dot := strings.LastIndexByte(callee, '.'); dot >= 0 && dot+1 < len(callee) {
		shortName = callee[dot+1:]
	}
	var sigs []lsp.SignatureInfo

	// 1. Check current buffer first.
	if sig, ok := findBufferSignatureForCallee(snap.Rope.String(), shortName, snap.Language); ok {
		sigs = append(sigs, sig)
	}

	// 2. Check other open buffers + StubIndex.
	if len(sigs) == 0 {
		s.mu.RLock()
		for id, other := range s.docs {
			if id == snap.ID {
				continue
			}
			if sig, ok := findBufferSignatureForCallee(other.Rope.String(), shortName, other.Language); ok {
				sigs = append(sigs, sig)
				break
			}
		}
		var stubCandidates []struct {
			path string
			lang doc.LanguageID
		}
		if len(sigs) == 0 && s.stubIndex != nil {
			for _, st := range s.stubIndex.Search(shortName, 12) {
				if st.Name == shortName && st.Path != "" {
					stubCandidates = append(stubCandidates, struct {
						path string
						lang doc.LanguageID
					}{path: st.Path, lang: st.Language})
					if len(stubCandidates) >= 3 {
						break
					}
				}
			}
		}
		s.mu.RUnlock()
		for _, cand := range stubCandidates {
			if rawBytes, err := s.fsys.ReadFile(cand.path, 1<<20); err == nil {
				if sig, ok := findBufferSignatureForCallee(string(rawBytes), shortName, cand.lang); ok {
					sigs = append(sigs, sig)
					if len(sigs) >= 3 {
						break
					}
				}
			}
		}
	}

	// 3. Built-in stdlib signatures.
	if len(sigs) == 0 {
		if b, ok := builtinSignatures[callee]; ok {
			b.Parameters = extractParamsFromSignatureLabel(b.Label)
			sigs = append(sigs, b)
		} else if b, ok := builtinSignatures[shortName]; ok {
			b.Parameters = extractParamsFromSignatureLabel(b.Label)
			sigs = append(sigs, b)
		}
	}

	return lsp.SignatureHelpResult{
		Signatures:      sigs,
		ActiveSignature: 0,
		ActiveParameter: max(0, activeParam),
		Source:          "stub-index",
	}
}

func wordBoundsAtByte(content string, off int) (int, int) {
	if len(content) == 0 {
		return 0, 0
	}
	if off < 0 {
		off = 0
	}
	if off > len(content) {
		off = len(content)
	}
	isWord := func(idx int) bool {
		if idx < 0 || idx >= len(content) {
			return false
		}
		r := rune(content[idx])
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
	}
	pivot := off
	if pivot == len(content) || !isWord(pivot) {
		if pivot > 0 && isWord(pivot-1) {
			pivot--
		} else {
			return off, off
		}
	}
	lo := pivot
	for lo > 0 && isWord(lo-1) {
		lo--
	}
	hi := pivot + 1
	for hi < len(content) && isWord(hi) {
		hi++
	}
	return lo, hi
}

func registerTier2CanvasIntelCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "code.signatureHelp",
		Summary:     "Query parameter / signature help (Ctrl+P or on '(') from supervised LSP with in-process fallback",
		ParamSchema: `{"docId": "string", "line": "optional int (0-based)", "col": "optional int"}`,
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
			if !ok {
				s.mu.RUnlock()
				return nil, ErrUnknownDoc
			}
			var sup *lsp.Supervisor
			switch snap.Language {
			case doc.LangGo:
				sup = s.goLSP
			case doc.LangDart:
				sup = s.dartLSP
			case doc.LangJava:
				sup = s.javaLSP
			}
			s.mu.RUnlock()

			line := 0
			col := 0
			if p.Line != nil {
				line = max(0, *p.Line)
				if p.Col != nil {
					col = max(0, *p.Col)
				}
			} else if len(snap.Selections) > 0 {
				head := min(max(0, snap.Selections[0].HeadOffset), snap.Rope.ByteLen())
				if lc, err := snap.Rope.ByteToLineCol(head); err == nil {
					line = lc.Line
					col = lc.Col
				}
			}
			if total := snap.Rope.LineCount(); total > 0 && line >= total {
				line = total - 1
			}

			lspAttached := sup != nil && sup.Status().Attached
			if lspAttached {
				ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
				res, err := sup.SignatureHelp(ctx, snap.Path, line, col)
				cancel()
				if err == nil && len(res.Signatures) > 0 {
					return map[string]any{
						"signatures":      res.Signatures,
						"activeSignature": res.ActiveSignature,
						"activeParameter": res.ActiveParameter,
						"source":          res.Source,
						"lspAttached":     true,
					}, nil
				}
			}

			callee, activeParam, found := extractCallContext(snap.Rope, line, col)
			if !found {
				return map[string]any{
					"signatures":      []lsp.SignatureInfo{},
					"activeSignature": 0,
					"activeParameter": 0,
					"callee":          "",
					"source":          "stub-index",
					"lspAttached":     lspAttached,
				}, nil
			}
			res := s.fallbackSignatureHelp(snap, callee, activeParam)
			return map[string]any{
				"signatures":      res.Signatures,
				"activeSignature": res.ActiveSignature,
				"activeParameter": res.ActiveParameter,
				"callee":          callee,
				"source":          res.Source,
				"lspAttached":     lspAttached,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.selectNextOccurrence",
		Summary:     "Add the next occurrence of the word/selection as an additional multi-cursor selection (Alt+J)",
		ParamSchema: `{"docId": "string", "collapse": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID    string `json:"docId"`
				Collapse bool   `json:"collapse"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			if len(snap.Selections) == 0 {
				snap.Selections = []doc.Selection{{AnchorOffset: 0, HeadOffset: 0}}
			}
			if p.Collapse {
				snap.Selections = snap.Selections[:1]
				s.docs[snap.ID] = snap
				return map[string]any{
					"docId":      snap.ID,
					"selections": snap.Selections,
					"count":      len(snap.Selections),
					"added":      false,
				}, nil
			}
			if snap.Rope.ByteLen() > 8<<20 {
				return nil, fmt.Errorf("%w: buffer exceeds 8 MiB limit for selectNextOccurrence", ErrInvalidParams)
			}

			content := snap.Rope.String()
			last := snap.Selections[len(snap.Selections)-1]
			lo := min(last.AnchorOffset, last.HeadOffset)
			hi := max(last.AnchorOffset, last.HeadOffset)
			if lo < 0 {
				lo = 0
			}
			if hi > len(content) {
				hi = len(content)
			}

			// First press with collapsed caret selects the word under the caret.
			if lo == hi {
				wLo, wHi := wordBoundsAtByte(content, lo)
				if wHi <= wLo {
					return map[string]any{
						"docId":      snap.ID,
						"selections": snap.Selections,
						"count":      len(snap.Selections),
						"needle":     "",
						"added":      false,
					}, nil
				}
				next := append([]doc.Selection(nil), snap.Selections...)
				next[len(next)-1] = doc.Selection{AnchorOffset: wLo, HeadOffset: wHi}
				snap.Selections = next
				delete(s.selectionStack, snap.ID)
				s.docs[snap.ID] = snap
				return map[string]any{
					"docId":      snap.ID,
					"selections": snap.Selections,
					"count":      len(snap.Selections),
					"needle":     content[wLo:wHi],
					"added":      true,
				}, nil
			}

			needle := content[lo:hi]
			if len(needle) == 0 || len(snap.Selections) >= 200 {
				return map[string]any{
					"docId":      snap.ID,
					"selections": snap.Selections,
					"count":      len(snap.Selections),
					"needle":     needle,
					"added":      false,
				}, nil
			}

			overlapsExisting := func(sStart, sEnd int) bool {
				for _, existing := range snap.Selections {
					eLo := min(existing.AnchorOffset, existing.HeadOffset)
					eHi := max(existing.AnchorOffset, existing.HeadOffset)
					if sStart < eHi && eLo < sEnd {
						return true
					}
				}
				return false
			}

			// Search forward from `hi`, wrapping once around to `0..lo`.
			searchFrom := hi
			foundStart := -1
			for pass := 0; pass < 2; pass++ {
				limit := len(content)
				if pass == 1 {
					searchFrom = 0
					limit = lo
				}
				for searchFrom < limit {
					idx := strings.Index(content[searchFrom:limit], needle)
					if idx < 0 {
						break
					}
					candStart := searchFrom + idx
					candEnd := candStart + len(needle)
					if !overlapsExisting(candStart, candEnd) {
						foundStart = candStart
						goto doneSearch
					}
					searchFrom = candStart + 1
				}
			}
		doneSearch:
			if foundStart < 0 {
				return map[string]any{
					"docId":      snap.ID,
					"selections": snap.Selections,
					"count":      len(snap.Selections),
					"needle":     needle,
					"added":      false,
				}, nil
			}

			next := append([]doc.Selection(nil), snap.Selections...)
			next = append(next, doc.Selection{AnchorOffset: foundStart, HeadOffset: foundStart + len(needle)})
			snap.Selections = next
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			return map[string]any{
				"docId":      snap.ID,
				"selections": snap.Selections,
				"count":      len(snap.Selections),
				"needle":     needle,
				"added":      true,
			}, nil
		},
	})
}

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
	"mach.dev/engine/editorview"
	"mach.dev/engine/langjava"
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

// applyFallbackDiagnostics populates fast in-process Go & Java syntax diagnostics when
// `gopls` / `jdtls` is not attached so live squiggles & PROBLEMS work out of the box.
func (s *Session) applyFallbackDiagnostics(snap doc.BufferSnapshot) {
	if snap.Rope.ByteLen() == 0 || snap.Rope.ByteLen() > maxFallbackDiagBytes {
		return
	}
	if snap.Language == doc.LangJava {
		src := snap.Rope.String()
		rawDiags := langjava.CheckSyntaxDiagnostics(src)
		nextDiags := make([]doc.Diagnostic, 0, len(rawDiags))
		for _, rd := range rawDiags {
			nextDiags = append(nextDiags, doc.Diagnostic{
				Start:    text.Anchor{Offset: clampInt(rd.Offset, 0, snap.Rope.ByteLen()), Bias: text.BiasLeft},
				End:      text.Anchor{Offset: clampInt(rd.EndOff, 0, snap.Rope.ByteLen()), Bias: text.BiasRight},
				Severity: doc.SeverityError,
				Source:   "java/syntax",
				Message:  rd.Message,
			})
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		cur, ok := s.docs[snap.ID]
		if !ok || cur.Revision != snap.Revision {
			return
		}
		for _, existing := range cur.Diagnostics {
			if existing.Source != "" && existing.Source != "java/syntax" {
				return
			}
		}
		cur.Diagnostics = nextDiags
		s.docs[snap.ID] = cur
		return
	}
	if snap.Language != doc.LangGo {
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

// extractCompletionContext returns any dot qualifier before the current prefix
// (e.g. `fmt.Pr` -> qualifier="fmt", prefix="Pr", startCol=4).
func extractCompletionContext(lineText string, col int) (qualifier, prefix string, startCol int) {
	prefix, startCol = extractWordPrefix(lineText, col)
	if startCol > 0 && lineText[startCol-1] == '.' {
		q, _ := extractWordPrefix(lineText, startCol-1)
		qualifier = q
	}
	return qualifier, prefix, startCol
}

func sanitizeLSPInsertText(ins, label string) string {
	s := strings.TrimSpace(ins)
	if s == "" {
		s = label
	}
	// Strip simple LSP snippet placeholders like `${1:arg}` or `$0` so plain insertion stays valid code.
	for {
		idx := strings.Index(s, "${")
		if idx < 0 {
			break
		}
		end := strings.IndexByte(s[idx:], '}')
		if end < 0 {
			break
		}
		inner := s[idx+2 : idx+end]
		if colon := strings.IndexByte(inner, ':'); colon >= 0 {
			inner = inner[colon+1:]
		} else {
			inner = ""
		}
		s = s[:idx] + inner + s[idx+end+1:]
	}
	s = strings.ReplaceAll(s, "$0", "")
	s = strings.ReplaceAll(s, "$1", "")
	return s
}

func goStdlibMemberCompletions(pkg string) []CompletionCandidate {
	switch pkg {
	case "fmt":
		return []CompletionCandidate{
			{Label: "Println", Kind: "function", Detail: "func(a ...any) (int, error)", InsertText: "Println"},
			{Label: "Printf", Kind: "function", Detail: "func(format string, a ...any) (int, error)", InsertText: "Printf"},
			{Label: "Sprintf", Kind: "function", Detail: "func(format string, a ...any) string", InsertText: "Sprintf"},
			{Label: "Errorf", Kind: "function", Detail: "func(format string, a ...any) error", InsertText: "Errorf"},
			{Label: "Print", Kind: "function", Detail: "func(a ...any) (int, error)", InsertText: "Print"},
			{Label: "Fprintf", Kind: "function", Detail: "func(w io.Writer, format string, a ...any) (int, error)", InsertText: "Fprintf"},
			{Label: "Fprintln", Kind: "function", Detail: "func(w io.Writer, a ...any) (int, error)", InsertText: "Fprintln"},
			{Label: "Sprint", Kind: "function", Detail: "func(a ...any) string", InsertText: "Sprint"},
			{Label: "Sprintln", Kind: "function", Detail: "func(a ...any) string", InsertText: "Sprintln"},
			{Label: "Stringer", Kind: "interface", Detail: "interface { String() string }", InsertText: "Stringer"},
		}
	case "strings":
		return []CompletionCandidate{
			{Label: "Contains", Kind: "function", Detail: "func(s, substr string) bool", InsertText: "Contains"},
			{Label: "HasPrefix", Kind: "function", Detail: "func(s, prefix string) bool", InsertText: "HasPrefix"},
			{Label: "HasSuffix", Kind: "function", Detail: "func(s, suffix string) bool", InsertText: "HasSuffix"},
			{Label: "TrimSpace", Kind: "function", Detail: "func(s string) string", InsertText: "TrimSpace"},
			{Label: "Split", Kind: "function", Detail: "func(s, sep string) []string", InsertText: "Split"},
			{Label: "Join", Kind: "function", Detail: "func(elems []string, sep string) string", InsertText: "Join"},
			{Label: "ReplaceAll", Kind: "function", Detail: "func(s, old, new string) string", InsertText: "ReplaceAll"},
			{Label: "ToLower", Kind: "function", Detail: "func(s string) string", InsertText: "ToLower"},
			{Label: "ToUpper", Kind: "function", Detail: "func(s string) string", InsertText: "ToUpper"},
			{Label: "Builder", Kind: "struct", Detail: "type Builder struct", InsertText: "Builder"},
			{Label: "Cut", Kind: "function", Detail: "func(s, sep string) (string, string, bool)", InsertText: "Cut"},
			{Label: "TrimPrefix", Kind: "function", Detail: "func(s, prefix string) string", InsertText: "TrimPrefix"},
			{Label: "TrimSuffix", Kind: "function", Detail: "func(s, suffix string) string", InsertText: "TrimSuffix"},
		}
	case "os":
		return []CompletionCandidate{
			{Label: "ReadFile", Kind: "function", Detail: "func(name string) ([]byte, error)", InsertText: "ReadFile"},
			{Label: "WriteFile", Kind: "function", Detail: "func(name string, data []byte, perm FileMode) error", InsertText: "WriteFile"},
			{Label: "Getenv", Kind: "function", Detail: "func(key string) string", InsertText: "Getenv"},
			{Label: "MkdirAll", Kind: "function", Detail: "func(path string, perm FileMode) error", InsertText: "MkdirAll"},
			{Label: "Open", Kind: "function", Detail: "func(name string) (*File, error)", InsertText: "Open"},
			{Label: "Create", Kind: "function", Detail: "func(name string) (*File, error)", InsertText: "Create"},
			{Label: "Stat", Kind: "function", Detail: "func(name string) (FileInfo, error)", InsertText: "Stat"},
			{Label: "Remove", Kind: "function", Detail: "func(name string) error", InsertText: "Remove"},
			{Label: "RemoveAll", Kind: "function", Detail: "func(path string) error", InsertText: "RemoveAll"},
			{Label: "Exit", Kind: "function", Detail: "func(code int)", InsertText: "Exit"},
			{Label: "Args", Kind: "variable", Detail: "[]string", InsertText: "Args"},
			{Label: "Stdout", Kind: "variable", Detail: "*File", InsertText: "Stdout"},
			{Label: "Stderr", Kind: "variable", Detail: "*File", InsertText: "Stderr"},
		}
	case "filepath":
		return []CompletionCandidate{
			{Label: "Join", Kind: "function", Detail: "func(elem ...string) string", InsertText: "Join"},
			{Label: "Base", Kind: "function", Detail: "func(path string) string", InsertText: "Base"},
			{Label: "Dir", Kind: "function", Detail: "func(path string) string", InsertText: "Dir"},
			{Label: "Ext", Kind: "function", Detail: "func(path string) string", InsertText: "Ext"},
			{Label: "Clean", Kind: "function", Detail: "func(path string) string", InsertText: "Clean"},
			{Label: "Abs", Kind: "function", Detail: "func(path string) (string, error)", InsertText: "Abs"},
			{Label: "Rel", Kind: "function", Detail: "func(basepath, targpath string) (string, error)", InsertText: "Rel"},
			{Label: "WalkDir", Kind: "function", Detail: "func(root string, fn fs.WalkDirFunc) error", InsertText: "WalkDir"},
		}
	case "json":
		return []CompletionCandidate{
			{Label: "Marshal", Kind: "function", Detail: "func(v any) ([]byte, error)", InsertText: "Marshal"},
			{Label: "MarshalIndent", Kind: "function", Detail: "func(v any, prefix, indent string) ([]byte, error)", InsertText: "MarshalIndent"},
			{Label: "Unmarshal", Kind: "function", Detail: "func(data []byte, v any) error", InsertText: "Unmarshal"},
			{Label: "NewDecoder", Kind: "function", Detail: "func(r io.Reader) *Decoder", InsertText: "NewDecoder"},
			{Label: "NewEncoder", Kind: "function", Detail: "func(w io.Writer) *Encoder", InsertText: "NewEncoder"},
			{Label: "RawMessage", Kind: "type", Detail: "type RawMessage []byte", InsertText: "RawMessage"},
		}
	case "http":
		return []CompletionCandidate{
			{Label: "HandleFunc", Kind: "function", Detail: "func(pattern string, handler func(ResponseWriter, *Request))", InsertText: "HandleFunc"},
			{Label: "ListenAndServe", Kind: "function", Detail: "func(addr string, handler Handler) error", InsertText: "ListenAndServe"},
			{Label: "ResponseWriter", Kind: "interface", Detail: "type ResponseWriter interface", InsertText: "ResponseWriter"},
			{Label: "Request", Kind: "struct", Detail: "type Request struct", InsertText: "Request"},
			{Label: "StatusOK", Kind: "constant", Detail: "const 200", InsertText: "StatusOK"},
			{Label: "StatusBadRequest", Kind: "constant", Detail: "const 400", InsertText: "StatusBadRequest"},
			{Label: "StatusNotFound", Kind: "constant", Detail: "const 404", InsertText: "StatusNotFound"},
			{Label: "StatusInternalServerError", Kind: "constant", Detail: "const 500", InsertText: "StatusInternalServerError"},
			{Label: "NewServeMux", Kind: "function", Detail: "func() *ServeMux", InsertText: "NewServeMux"},
			{Label: "Get", Kind: "function", Detail: "func(url string) (*Response, error)", InsertText: "Get"},
		}
	case "time":
		return []CompletionCandidate{
			{Label: "Now", Kind: "function", Detail: "func() Time", InsertText: "Now"},
			{Label: "Since", Kind: "function", Detail: "func(t Time) Duration", InsertText: "Since"},
			{Label: "Sleep", Kind: "function", Detail: "func(d Duration)", InsertText: "Sleep"},
			{Label: "Second", Kind: "constant", Detail: "Duration", InsertText: "Second"},
			{Label: "Millisecond", Kind: "constant", Detail: "Duration", InsertText: "Millisecond"},
			{Label: "Minute", Kind: "constant", Detail: "Duration", InsertText: "Minute"},
			{Label: "Duration", Kind: "type", Detail: "type Duration int64", InsertText: "Duration"},
			{Label: "Time", Kind: "struct", Detail: "type Time struct", InsertText: "Time"},
			{Label: "RFC3339", Kind: "constant", Detail: "string", InsertText: "RFC3339"},
		}
	case "context":
		return []CompletionCandidate{
			{Label: "Background", Kind: "function", Detail: "func() Context", InsertText: "Background"},
			{Label: "TODO", Kind: "function", Detail: "func() Context", InsertText: "TODO"},
			{Label: "WithTimeout", Kind: "function", Detail: "func(parent Context, timeout time.Duration) (Context, CancelFunc)", InsertText: "WithTimeout"},
			{Label: "WithCancel", Kind: "function", Detail: "func(parent Context) (Context, CancelFunc)", InsertText: "WithCancel"},
			{Label: "Context", Kind: "interface", Detail: "type Context interface", InsertText: "Context"},
		}
	case "errors":
		return []CompletionCandidate{
			{Label: "New", Kind: "function", Detail: "func(text string) error", InsertText: "New"},
			{Label: "Is", Kind: "function", Detail: "func(err, target error) bool", InsertText: "Is"},
			{Label: "As", Kind: "function", Detail: "func(err error, target any) bool", InsertText: "As"},
			{Label: "Join", Kind: "function", Detail: "func(errs ...error) error", InsertText: "Join"},
		}
	case "strconv":
		return []CompletionCandidate{
			{Label: "Itoa", Kind: "function", Detail: "func(i int) string", InsertText: "Itoa"},
			{Label: "Atoi", Kind: "function", Detail: "func(s string) (int, error)", InsertText: "Atoi"},
			{Label: "FormatInt", Kind: "function", Detail: "func(i int64, base int) string", InsertText: "FormatInt"},
			{Label: "ParseInt", Kind: "function", Detail: "func(s string, base, bitSize int) (int64, error)", InsertText: "ParseInt"},
			{Label: "Quote", Kind: "function", Detail: "func(s string) string", InsertText: "Quote"},
		}
	case "sync":
		return []CompletionCandidate{
			{Label: "Mutex", Kind: "struct", Detail: "type Mutex struct", InsertText: "Mutex"},
			{Label: "RWMutex", Kind: "struct", Detail: "type RWMutex struct", InsertText: "RWMutex"},
			{Label: "WaitGroup", Kind: "struct", Detail: "type WaitGroup struct", InsertText: "WaitGroup"},
			{Label: "Once", Kind: "struct", Detail: "type Once struct", InsertText: "Once"},
		}
	case "slices":
		return []CompletionCandidate{
			{Label: "Contains", Kind: "function", Detail: "func[S ~[]E, E comparable](s S, v E) bool", InsertText: "Contains"},
			{Label: "Sort", Kind: "function", Detail: "func[S ~[]E, E cmp.Ordered](x S)", InsertText: "Sort"},
			{Label: "SortFunc", Kind: "function", Detail: "func[S ~[]E, E any](x S, cmp func(a, b E) int)", InsertText: "SortFunc"},
			{Label: "Clone", Kind: "function", Detail: "func[S ~[]E, E any](s S) S", InsertText: "Clone"},
			{Label: "Index", Kind: "function", Detail: "func[S ~[]E, E comparable](s S, v E) int", InsertText: "Index"},
		}
	case "log":
		return []CompletionCandidate{
			{Label: "Println", Kind: "function", Detail: "func(v ...any)", InsertText: "Println"},
			{Label: "Printf", Kind: "function", Detail: "func(format string, v ...any)", InsertText: "Printf"},
			{Label: "Fatalf", Kind: "function", Detail: "func(format string, v ...any)", InsertText: "Fatalf"},
			{Label: "Fatal", Kind: "function", Detail: "func(v ...any)", InsertText: "Fatal"},
		}
	case "t", "b":
		return []CompletionCandidate{
			{Label: "Run", Kind: "method", Detail: "func(name string, f func(t *testing.T)) bool", InsertText: "Run"},
			{Label: "Fatalf", Kind: "method", Detail: "func(format string, args ...any)", InsertText: "Fatalf"},
			{Label: "Errorf", Kind: "method", Detail: "func(format string, args ...any)", InsertText: "Errorf"},
			{Label: "Fatal", Kind: "method", Detail: "func(args ...any)", InsertText: "Fatal"},
			{Label: "Error", Kind: "method", Detail: "func(args ...any)", InsertText: "Error"},
			{Label: "Helper", Kind: "method", Detail: "func()", InsertText: "Helper"},
			{Label: "TempDir", Kind: "method", Detail: "func() string", InsertText: "TempDir"},
			{Label: "Logf", Kind: "method", Detail: "func(format string, args ...any)", InsertText: "Logf"},
			{Label: "Parallel", Kind: "method", Detail: "func()", InsertText: "Parallel"},
			{Label: "Cleanup", Kind: "method", Detail: "func(f func())", InsertText: "Cleanup"},
		}
	default:
		return nil
	}
}

func goCommonPackageCompletions() []CompletionCandidate {
	pkgs := []struct{ name, path string }{
		{"fmt", "std · fmt"},
		{"strings", "std · strings"},
		{"os", "std · os"},
		{"filepath", "std · path/filepath"},
		{"json", "std · encoding/json"},
		{"http", "std · net/http"},
		{"time", "std · time"},
		{"context", "std · context"},
		{"errors", "std · errors"},
		{"strconv", "std · strconv"},
		{"sync", "std · sync"},
		{"slices", "std · slices"},
		{"maps", "std · maps"},
		{"bytes", "std · bytes"},
		{"io", "std · io"},
		{"log", "std · log"},
		{"sort", "std · sort"},
		{"math", "std · math"},
		{"regexp", "std · regexp"},
	}
	out := make([]CompletionCandidate, 0, len(pkgs))
	for _, p := range pkgs {
		out = append(out, CompletionCandidate{
			Label:      p.name,
			Kind:       "module",
			Detail:     p.path,
			InsertText: p.name,
		})
	}
	return out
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
	case doc.LangJava:
		return []CompletionCandidate{
			{Label: "public", Kind: "keyword", Detail: "Java access modifier", InsertText: "public"},
			{Label: "private", Kind: "keyword", Detail: "Java access modifier", InsertText: "private"},
			{Label: "class", Kind: "keyword", Detail: "Java class declaration", InsertText: "class"},
			{Label: "interface", Kind: "keyword", Detail: "Java interface declaration", InsertText: "interface"},
			{Label: "record", Kind: "keyword", Detail: "Java record declaration", InsertText: "record"},
			{Label: "System.out.println", Kind: "function", Detail: "java.io.PrintStream", InsertText: "System.out.println"},
			{Label: "String", Kind: "class", Detail: "java.lang.String", InsertText: "String"},
			{Label: "List", Kind: "interface", Detail: "java.util.List", InsertText: "List"},
			{Label: "Map", Kind: "interface", Detail: "java.util.Map", InsertText: "Map"},
			{Label: "Optional", Kind: "class", Detail: "java.util.Optional", InsertText: "Optional"},
			{Label: "Stream", Kind: "interface", Detail: "java.util.stream.Stream", InsertText: "Stream"},
			{Label: "CompletableFuture", Kind: "class", Detail: "java.util.concurrent.CompletableFuture", InsertText: "CompletableFuture"},
			{Label: "@Override", Kind: "keyword", Detail: "java.lang.Override", InsertText: "@Override"},
			{Label: "@Test", Kind: "keyword", Detail: "org.junit.jupiter.api.Test", InsertText: "@Test"},
			{Label: "return", Kind: "keyword", Detail: "Java keyword", InsertText: "return"},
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
		return 20, true
	}
	if label == prefix {
		return 260, true
	}
	if strings.HasPrefix(label, prefix) {
		return 220 - min(45, len(label)-len(prefix)), true
	}
	lowerL := strings.ToLower(label)
	lowerP := strings.ToLower(prefix)
	if strings.HasPrefix(lowerL, lowerP) {
		return 150 - min(40, len(label)-len(prefix)), true
	}
	// CamelHump uppercase initials match (e.g. `tph` -> `TestPanicHunt`).
	if camelHumpMatches(label, lowerP) {
		return 115 - min(25, len(label)/3), true
	}
	if idx := strings.Index(lowerL, lowerP); idx >= 0 {
		return 75 - min(25, idx), true
	}
	// Ordered subsequence match.
	pi := 0
	for li := 0; li < len(lowerL) && pi < len(lowerP); li++ {
		if lowerL[li] == lowerP[pi] {
			pi++
		}
	}
	if pi == len(lowerP) {
		return 35, true
	}
	return 0, false
}

func camelHumpMatches(label, lowerPrefix string) bool {
	if len(lowerPrefix) < 2 {
		return false
	}
	var humps []byte
	for i := 0; i < len(label); i++ {
		b := label[i]
		if i == 0 || (b >= 'A' && b <= 'Z') || (i > 0 && label[i-1] == '_') {
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			humps = append(humps, b)
		}
	}
	pi := 0
	for hi := 0; hi < len(humps) && pi < len(lowerPrefix); hi++ {
		if humps[hi] == lowerPrefix[pi] {
			pi++
		}
	}
	return pi == len(lowerPrefix)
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
				case doc.LangJava:
					sup = s.javaLSP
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
			qualifier, prefix, startCol := extractCompletionContext(lineText, col)
			replaceStart := caretOff - (col - startCol)
			if replaceStart < 0 {
				replaceStart = 0
			}

			// 1. Live LSP completion when attached (filtered & probability-ranked by prefix + SortText).
			if sup != nil && sup.Status().Attached {
				ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
				lspItems, lErr := sup.Completion(ctx, snap.Path, line, byteColToUTF16(lineText, col))
				cancel()
				if lErr == nil && len(lspItems) > 0 {
					type rankedLSP struct {
						cand     CompletionCandidate
						score    int
						sortText string
					}
					var scoredLSP []rankedLSP
					for _, it := range lspItems {
						filterKey := it.FilterText
						if filterKey == "" {
							filterKey = it.Label
						}
						sc, okMatch := scoreCompletion(filterKey, prefix)
						if !okMatch {
							continue
						}
						sortKey := it.SortText
						if sortKey == "" {
							sortKey = it.Label
						}
						scoredLSP = append(scoredLSP, rankedLSP{
							cand: CompletionCandidate{
								Label:      it.Label,
								Kind:       lspCompletionKindName(it.Kind),
								Detail:     it.Detail,
								InsertText: sanitizeLSPInsertText(it.InsertText, it.Label),
							},
							score:    sc,
							sortText: sortKey,
						})
					}
					sort.Slice(scoredLSP, func(i, j int) bool {
						if scoredLSP[i].score != scoredLSP[j].score {
							return scoredLSP[i].score > scoredLSP[j].score
						}
						if scoredLSP[i].sortText != scoredLSP[j].sortText {
							return scoredLSP[i].sortText < scoredLSP[j].sortText
						}
						return scoredLSP[i].cand.Label < scoredLSP[j].cand.Label
					})
					if len(scoredLSP) > limit {
						scoredLSP = scoredLSP[:limit]
					}
					items := make([]CompletionCandidate, len(scoredLSP))
					for i, r := range scoredLSP {
						items[i] = r.cand
					}
					return map[string]any{
						"docId":              string(snap.ID),
						"prefix":             prefix,
						"qualifier":          qualifier,
						"replaceStartOffset": replaceStart,
						"replaceEndOffset":   caretOff,
						"source":             sup.Status().Name,
						"lspAttached":        true,
						"items":              items,
						"count":              len(items),
					}, nil
				}
			}

			// 2. Honest probability-ranked fallback: dot-qualified stdlib/member completions,
			// local buffer symbols, workspace StubIndex, Go stdlib packages, and keywords.
			type scored struct {
				cand  CompletionCandidate
				score int
				order int
			}
			seen := make(map[string]bool)
			var ranked []scored
			seq := 0
			addCandidate := func(c CompletionCandidate, boost int) {
				if c.Label == "" || seen[c.Label] {
					return
				}
				if prefix != "" && c.Label == prefix && qualifier == "" {
					return
				}
				sc, matched := scoreCompletion(c.Label, prefix)
				if !matched {
					return
				}
				seen[c.Label] = true
				ranked = append(ranked, scored{cand: c, score: sc + boost, order: seq})
				seq++
			}

			if qualifier != "" && snap.Language == doc.LangGo {
				members := goStdlibMemberCompletions(qualifier)
				for idx, m := range members {
					// Earlier entries in goStdlibMemberCompletions are more frequent (e.g. Println > Printf > Print).
					addCandidate(m, 90-min(30, idx*2))
				}
			}

			if len(ranked) == 0 {
				// Current-file declarations & identifiers get strong locality boost.
				baseName := filepath.Base(snap.Path)
				for _, stub := range s.stubIndex.Search(prefix, limit*3) {
					boost := 20
					if filepath.Clean(stub.Path) == filepath.Clean(snap.Path) {
						boost = 45
					} else if filepath.Dir(stub.Path) == filepath.Dir(snap.Path) {
						boost = 32
					}
					addCandidate(CompletionCandidate{
						Label:      stub.Name,
						Kind:       string(stub.Kind),
						Detail:     filepath.Base(stub.Path),
						InsertText: stub.Name,
					}, boost)
				}
				for _, word := range collectBufferIdentifiers(snap.Rope.String(), 256) {
					addCandidate(CompletionCandidate{
						Label:      word,
						Kind:       "identifier",
						Detail:     baseName,
						InsertText: word,
					}, 30)
				}
				if qualifier == "" && snap.Language == doc.LangGo {
					for _, pkg := range goCommonPackageCompletions() {
						addCandidate(pkg, 22)
					}
				}
				if qualifier == "" {
					for _, kw := range languageFallbackKeywords(snap.Language) {
						addCandidate(kw, 12)
					}
					for _, tpl := range editorview.TemplatesForLanguage(snap.Language) {
						expanded, _ := editorview.ExpandTemplateBody(tpl, "")
						addCandidate(CompletionCandidate{
							Label:      tpl.Trigger,
							Kind:       "snippet",
							Detail:     "Live Template · " + tpl.Description,
							InsertText: expanded,
						}, 18)
					}
				}
			}

			sort.Slice(ranked, func(i, j int) bool {
				if ranked[i].score != ranked[j].score {
					return ranked[i].score > ranked[j].score
				}
				if ranked[i].order != ranked[j].order {
					return ranked[i].order < ranked[j].order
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
				"qualifier":          qualifier,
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
				case doc.LangJava:
					sup = s.javaLSP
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

package syntax_test

import (
	"bytes"
	"strings"
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/syntax"
)

func TestParseAllEightM2LanguagesIntoFlatArena(t *testing.T) {
	samples := map[doc.LanguageID]string{
		doc.LangGo:       "package main\n\nfunc main() {\n\tprintln(\"mach\")\n}\n",
		doc.LangDart:     "class MachCanvas extends StatelessWidget {\n  void build() {}\n}\n",
		doc.LangJava:     "package demo;\n\npublic class App {\n  public static void main(String[] args) {\n    System.out.println(\"mach\");\n  }\n}\n",
		doc.LangYAML:     "name: mach_desktop\nenvironment:\n  sdk: ^3.12.2\n",
		doc.LangJSON:     "{\"engine\": \"mach\", \"version\": 2, \"ready\": true}\n",
		doc.LangProtobuf: "syntax = \"proto3\";\npackage mach;\nmessage Ping { string id = 1; }\n",
		doc.LangSQL:      "SELECT id, name FROM symbols WHERE kind = 'widget' LIMIT 20;\n",
		doc.LangMarkdown: "# Mach IDE\n\n- Go engine\n- Flutter shell\n",
		doc.LangTOML:     "[[budget]]\nid = \"P6\"\nmax_p95_ms = 2.0\n",
	}

	for _, lang := range syntax.SupportedLanguages() {
		src, ok := samples[lang]
		if !ok {
			t.Fatalf("missing sample for supported language %q", lang)
		}
		tree, err := syntax.Parse(lang, []byte(src))
		if err != nil {
			t.Fatalf("Parse(%s): %v", lang, err)
		}
		if tree.Root() != 1 || tree.NodeCount() < 3 {
			t.Fatalf("Parse(%s): unexpected node count %d", lang, tree.NodeCount())
		}
		firstLine := strings.Split(src, "\n")[0]
		spans := tree.HighlightLine(0, uint32(len(firstLine)), firstLine)
		if len(spans) == 0 {
			t.Fatalf("HighlightLine(%s) returned empty spans", lang)
		}
	}
}

func TestIncrementalParseAndExpandSelectionGoAndDart(t *testing.T) {
	src := "package main\n\nfunc greet(name string) string {\n\treturn \"hi \" + name\n}\n"
	inc, err := syntax.NewIncremental(doc.LangGo, []byte(src))
	if err != nil {
		t.Fatalf("NewIncremental: %v", err)
	}
	defer inc.Close()

	// Caret inside `name` inside `return "hi " + name`.
	pos := uint32(strings.LastIndex(src, "name"))
	tree := inc.Snapshot()

	s, e, kind, ok := tree.ExpandSelection(pos, pos)
	if !ok || src[s:e] != "name" {
		t.Fatalf("1st ExpandSelection = [%d,%d] %q (%s), ok=%v", s, e, src[s:e], kind, ok)
	}

	// Step outward repeatedly until reaching source_file; every step must strictly grow!
	steps := 1
	for {
		ns, ne, nkind, expanded := tree.ExpandSelection(s, e)
		if !expanded {
			break
		}
		if ns > s || ne < e || (ns == s && ne == e) {
			t.Fatalf("ExpandSelection did not strictly grow: [%d,%d] -> [%d,%d] (%s)", s, e, ns, ne, nkind)
		}
		s, e = ns, ne
		steps++
		if steps > 20 {
			t.Fatalf("ExpandSelection loop exceeded 20 steps")
		}
	}
	if steps < 4 {
		t.Fatalf("expected >= 4 syntactic expansion levels, got %d", steps)
	}
	if s != 0 || e != uint32(len(src)) {
		t.Fatalf("final ExpandSelection = [%d,%d], want [0,%d]", s, e, len(src))
	}

	// Incremental edit: replace "hi " with "hello " on line 3 (0-based).
	editOff := uint32(strings.Index(src, `"hi "`)) + 1
	newSrc := strings.Replace(src, `"hi "`, `"hello "`, 1)
	nextTree, err := inc.ApplyEdit([]byte(newSrc), syntax.EditInput{
		StartByte:  editOff,
		OldEndByte: editOff + 2,
		NewEndByte: editOff + 5,
		StartRow:   3, StartCol: 9,
		OldEndRow:  3, OldEndCol: 11,
		NewEndRow:  3, NewEndCol: 14,
	})
	if err != nil {
		t.Fatalf("ApplyEdit: %v", err)
	}
	if nextTree.NodeCount() < 5 {
		t.Fatalf("unexpected NodeCount after incremental edit: %d", nextTree.NodeCount())
	}
}

func BenchmarkIncrementalReparseAndExpandSelection(b *testing.B) {
	// Realistic ~400-line Go file (~10 KiB)
	var buf bytes.Buffer
	buf.WriteString("package bench\n\n")
	for i := 0; i < 60; i++ {
		buf.WriteString("func computeValue(x int, y int) int {\n\tsum := x + y\n\tif sum > 10 {\n\t\treturn sum * 2\n\t}\n\treturn sum\n}\n\n")
	}
	base := buf.String()
	inc, err := syntax.NewIncremental(doc.LangGo, []byte(base))
	if err != nil {
		b.Fatal(err)
	}
	defer inc.Close()

	// Edit a constant near the middle of the file back and forth each iteration.
	targetIdx := strings.Index(base[len(base)/2:], "10") + len(base)/2
	lineNum := uint32(strings.Count(base[:targetIdx], "\n"))
	lineStart := strings.LastIndex(base[:targetIdx], "\n") + 1
	col := uint32(targetIdx - lineStart)

	srcA := []byte(base)
	srcB := append([]byte(nil), srcA...)
	srcB[targetIdx] = '2'
	srcB[targetIdx+1] = '5'

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		next := srcB
		if i%2 == 1 {
			next = srcA
		}
		tree, err := inc.ApplyEdit(next, syntax.EditInput{
			StartByte:  uint32(targetIdx),
			OldEndByte: uint32(targetIdx + 2),
			NewEndByte: uint32(targetIdx + 2),
			StartRow:   lineNum, StartCol: col,
			OldEndRow:  lineNum, OldEndCol: col + 2,
			NewEndRow:  lineNum, NewEndCol: col + 2,
		})
		if err != nil {
			b.Fatal(err)
		}
		if _, _, _, ok := tree.ExpandSelection(uint32(targetIdx), uint32(targetIdx)); !ok {
			b.Fatal("expected ExpandSelection to succeed")
		}
	}
}

func TestTokenizeMarkdownLineHighlightsHeadingsBoldCodeLinksAndTables(t *testing.T) {
	heading := syntax.TokenizeMarkdownLine("## By dimension")
	if len(heading) != 1 || heading[0].Kind != syntax.TokenType {
		t.Fatalf("expected heading as TokenType, got %+v", heading)
	}

	row := syntax.TokenizeMarkdownLine("| **Ready** | `gopls` | [docs](docs/roadmap.md) |")
	hasKind := func(k syntax.TokenKind) bool {
		for _, sp := range row {
			if sp.Kind == k {
				return true
			}
		}
		return false
	}
	for _, want := range []syntax.TokenKind{syntax.TokenKeyword, syntax.TokenString, syntax.TokenFunction, syntax.TokenComment} {
		if !hasKind(want) {
			t.Fatalf("expected Markdown row to include token kind %q, got %+v", want, row)
		}
	}
}

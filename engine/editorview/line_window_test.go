package editorview

import (
	"strings"
	"testing"
	"unicode/utf8"

	"mach.dev/engine/doc"
	"mach.dev/engine/text"
)

func TestLineWindowMatchesRope(t *testing.T) {
	for _, src := range []string{
		"", "a\r\n\r\nβ\n終", "last\n", strings.Repeat("• hello\r\n", 360),
		"first\n" + strings.Repeat("x", 70<<10) + "\ntail",
	} {
		rp := text.MustRope(src)
		for first := 0; first < rp.LineCount(); first += 17 {
			// Include lines outside the window, as happens when a fold
			// moves the viewport past the originally requested range.
			window := readLineWindow(rp, first, min(first+80, rp.LineCount()))
			for ln := first; ln < min(first+85, rp.LineCount()); ln++ {
				got, pos := window.at(rp, ln)
				want, _ := rp.LineText(ln)
				wantPos, _ := rp.LineColToByte(text.LineCol{Line: ln})
				if got != want || pos != wantPos {
					t.Fatalf("line %d: got %d bytes at %d, want %d at %d", ln, len(got), pos, len(want), wantPos)
				}
			}
		}
	}
}

func TestStickyHeaderAcrossLinesPreservesUTF8(t *testing.T) {
	rp := text.MustRope("package main\r\nfunc " + strings.Repeat("界", 40) + "()\r\n{\r\n    work()\r\n}")
	scopes := computeStickyScopes(rp, doc.LangGo, 3)
	if len(scopes) != 1 || scopes[0].LineNumber != 2 || !utf8.ValidString(scopes[0].Text) ||
		len(scopes[0].Text) > 96 || !strings.HasSuffix(scopes[0].Text, "...") {
		t.Fatalf("unexpected scopes: %+v", scopes)
	}
}

func TestFallbackHintsUseIdentifierEndAndRespectExplicitHints(t *testing.T) {
	for _, tc := range []struct {
		lang doc.LanguageID
		line string
		col  int
	}{
		{doc.LangGo, "a := 1", 1},
		{doc.LangJava, "var a = 1;", 5},
		{doc.LangDart, "final a = 1;", 7},
	} {
		lines := []string{"// comment", tc.line}
		hints := InferFallbackInlayHints(tc.lang, lines, 10)
		if len(hints) != 1 || len(hints[11]) != 1 || hints[11][0].Col != tc.col || hints[11][0].Label != ": int" {
			t.Fatalf("%s: unexpected hints: %+v", tc.lang, hints)
		}
		snap := doc.BufferSnapshot{Language: tc.lang, Rope: text.MustRope(tc.line)}
		view := BuildSnapshotWithOptions(snap, nil, 0, 1, Options{
			InlayHints: map[int][]InlayHintSpan{1: {{Col: 2, Label: "explicit"}}},
		})
		if got := view.Lines[0].InlayHints; len(got) != 1 || got[0].Label != "explicit" {
			t.Fatalf("%s: explicit hint replaced: %+v", tc.lang, got)
		}
	}
}

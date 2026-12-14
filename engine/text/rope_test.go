package text_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"mach.dev/engine/text"
)

func TestLineCoordinatesAcrossLeaves(t *testing.T) {
	// Exercise short lines and a line spanning multiple leaves and internal nodes.
	src := strings.Repeat("a\r\n🚀\n", 1200) + strings.Repeat("界", 15000) + "\n\nend\n"
	r := text.MustRope(src)
	want := text.LineCol{}
	for offset := 0; offset <= len(src); offset++ {
		got, err := r.ByteToLineCol(offset)
		if offset < len(src) && !utf8.RuneStart(src[offset]) {
			if !errors.Is(err, text.ErrUnaligned) {
				t.Fatalf("offset %d: expected ErrUnaligned, got %v", offset, err)
			}
			continue
		}
		if err != nil || got != want {
			t.Fatalf("offset %d: got %+v, %v, want %+v", offset, got, err, want)
		}
		if back, err := r.LineColToByte(want); err != nil || back != offset {
			t.Fatalf("%+v: got offset %d, %v, want %d", want, back, err, offset)
		}
		if offset == len(src) {
			break
		}
		if src[offset] == '\n' {
			want.Line++
			want.Col = 0
		} else {
			_, width := utf8.DecodeRuneInString(src[offset:])
			want.Col += width
		}
	}
}

func BenchmarkLineColToByte(b *testing.B) {
	const block = "func helper() int {\n\treturn 1\n}\n\n"
	r := text.MustRope(strings.Repeat(block, 3000))
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if _, err := r.LineColToByte(text.LineCol{Line: i % 12000}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkByteToLineCol(b *testing.B) {
	const block = "func helper() int {\n\treturn 1\n}\n\n"
	r := text.MustRope(strings.Repeat(block, 3000))
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		// Map successive closing braces, as the editor does for fold ranges.
		off := (i%3000+1)*len(block) - 2
		if _, err := r.ByteToLineCol(off); err != nil {
			b.Fatal(err)
		}
	}
}

func TestRopeInsertDeleteAndCoordinates(t *testing.T) {
	base := strings.Repeat("package main\nfunc hello() { /* 🚀 */ }\n", 300)
	r, err := text.NewRope(base)
	if err != nil {
		t.Fatalf("NewRope failed: %v", err)
	}
	if r.ByteLen() != len(base) {
		t.Fatalf("ByteLen = %d, want %d", r.ByteLen(), len(base))
	}
	if r.LineCount() != 601 {
		t.Fatalf("LineCount = %d, want 601", r.LineCount())
	}

	// Immutability check: Insert returns a new Rope while leaving r untouched.
	r2, err := r.Insert(13, "// comment\n")
	if err != nil {
		t.Fatalf("Insert failed: %v", err)
	}
	if r.LineCount() != 601 {
		t.Fatalf("original Rope mutated: LineCount = %d", r.LineCount())
	}
	if r2.LineCount() != 602 {
		t.Fatalf("r2 LineCount = %d, want 602", r2.LineCount())
	}
	line1, err := r2.LineText(1)
	if err != nil || line1 != "// comment" {
		t.Fatalf("LineText(1) = %q, err=%v", line1, err)
	}

	off, err := r2.LineColToByte(text.LineCol{Line: 2, Col: 5})
	if err != nil {
		t.Fatalf("LineColToByte failed: %v", err)
	}
	lc, err := r2.ByteToLineCol(off)
	if err != nil || lc != (text.LineCol{Line: 2, Col: 5}) {
		t.Fatalf("round-trip LineCol = %+v, err=%v", lc, err)
	}

	r3, err := r2.Delete(13, 24)
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if r3.String() != base {
		t.Fatalf("Delete did not restore original content")
	}
}

func TestRopeRejectsMidRuneAndInvalidBounds(t *testing.T) {
	r, err := text.NewRope("go 🚀 ide")
	if err != nil {
		t.Fatalf("NewRope: %v", err)
	}
	// '🚀' starts at byte 3 and is 4 bytes wide.
	if _, err := r.Slice(3, 5); err == nil {
		t.Fatalf("expected error slicing inside multi-byte UTF-8 rune")
	}
	if _, err := r.Insert(-1, "x"); err == nil {
		t.Fatalf("expected error for negative offset")
	}
	if _, err := r.Delete(5, 2); err == nil {
		t.Fatalf("expected error for inverted range")
	}
}

func TestAnchorRebaseSemantics(t *testing.T) {
	left := text.Anchor{Offset: 10, Bias: text.BiasLeft}
	right := text.Anchor{Offset: 10, Bias: text.BiasRight}

	if got := left.Rebase(10, 0, 5); got.Offset != 10 {
		t.Fatalf("BiasLeft on pure insert at offset = %d, want 10", got.Offset)
	}
	if got := right.Rebase(10, 0, 5); got.Offset != 15 {
		t.Fatalf("BiasRight on pure insert at offset = %d, want 15", got.Offset)
	}
	after := text.Anchor{Offset: 25, Bias: text.BiasLeft}
	if got := after.Rebase(10, 5, 12); got.Offset != 32 {
		t.Fatalf("Anchor after replacement = %d, want 32", got.Offset)
	}
}

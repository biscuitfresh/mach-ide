package vcs_test

import (
	"strings"
	"testing"

	"mach.dev/engine/vcs"
)

func TestDiffLinesProducesMinimalHunksAndFallback(t *testing.T) {
	if h := vcs.DiffLines("a\nb\n", "a\nb\n"); len(h) != 0 {
		t.Fatalf("identical texts produced hunks: %+v", h)
	}

	oldTxt := "package main\n\nfunc alpha() {}\nfunc beta() {}\nfunc gamma() {}\n"
	newTxt := "package main\n\nfunc alpha() { println(1) }\nfunc beta() {}\nfunc delta() {}\n"

	hunks := vcs.DiffLines(oldTxt, newTxt)
	if len(hunks) != 2 {
		t.Fatalf("expected 2 separate hunks, got %d: %+v", len(hunks), hunks)
	}
	if hunks[0].OldStartLine != 3 || hunks[0].OldLines != 1 || hunks[0].NewLines != 1 {
		t.Fatalf("unexpected hunk 0: %+v", hunks[0])
	}
	if !strings.Contains(hunks[0].PatchText, "-func alpha() {}") ||
		!strings.Contains(hunks[0].PatchText, "+func alpha() { println(1) }") {
		t.Fatalf("unexpected patch text 0: %q", hunks[0].PatchText)
	}
	if hunks[1].OldStartLine != 5 || !strings.Contains(hunks[1].PatchText, "+func delta() {}") {
		t.Fatalf("unexpected hunk 1: %+v", hunks[1])
	}

	// Large > 4000-line difference triggers single-hunk fallback cleanly in linear time.
	bigOld := strings.Repeat("old\n", 4500)
	bigNew := strings.Repeat("new\n", 4500)
	bigHunks := vcs.DiffLines(bigOld, bigNew)
	if len(bigHunks) != 1 || bigHunks[0].OldLines != 4500 || bigHunks[0].NewLines != 4500 {
		t.Fatalf("unexpected large fallback hunks: %+v", len(bigHunks))
	}
}

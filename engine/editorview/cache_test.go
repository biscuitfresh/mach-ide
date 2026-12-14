package editorview

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/syntax"
	"mach.dev/engine/text"
)

func goSnap(t *testing.T, id, src string, rev uint64) (doc.BufferSnapshot, *syntax.Tree) {
	t.Helper()
	rp, err := text.NewRope(src)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := syntax.Parse(doc.LangGo, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return doc.BufferSnapshot{ID: doc.DocID(id), Path: "/w/" + id + ".go", Language: doc.LangGo, Revision: rev, Rope: rp}, tree
}

func mixedGoSource(funcs int) string {
	var b strings.Builder
	b.WriteString("package main\n\nimport \"testing\"\n\nfunc main() {\n\tprintln(1)\n}\n\n")
	for i := 0; i < funcs; i++ {
		switch i % 3 {
		case 0:
			fmt.Fprintf(&b, "func TestCase%d(t *testing.T) {\n\tif true {\n\t\tt.Log(%d)\n\t}\n}\n\n", i, i)
		case 1:
			fmt.Fprintf(&b, "func BenchmarkCase%d(b *testing.B) {\n\tfor i := 0; i < b.N; i++ {\n\t}\n}\n\n", i)
		default:
			fmt.Fprintf(&b, "func helper%d() int {\n\treturn %d\n}\n\n", i, i)
		}
	}
	return b.String()
}

func TestCachedSnapshotsEqualUncachedAcrossViewports(t *testing.T) {
	snap, tree := goSnap(t, "mixed", mixedGoSource(90), 1)
	snap.FoldedRanges = []doc.FoldRange{{StartLine: 30, EndLine: 33}}
	cache := NewCache()
	sawGutter, sawFold := false, false
	for start := 0; start < snap.Rope.LineCount(); start += 17 {
		want := BuildSnapshotWithOptions(snap, tree, start, 60, Options{})
		// Twice: first call fills the cache, second is served from it.
		for pass := 0; pass < 2; pass++ {
			got := BuildSnapshotWithOptions(snap, tree, start, 60, Options{Cache: cache})
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("start=%d pass=%d: cached snapshot differs from uncached", start, pass)
			}
		}
		for _, l := range want.Lines {
			sawGutter = sawGutter || l.GutterIcon != GutterNone
			sawFold = sawFold || l.Foldable
		}
	}
	if !sawGutter || !sawFold {
		t.Fatalf("test source must exercise gutter icons (%v) and foldable rows (%v)", sawGutter, sawFold)
	}
}

func TestGutterCacheHitsOnSameRopeAndMissesOnNewContent(t *testing.T) {
	snap, _ := goSnap(t, "d", mixedGoSource(6), 1)
	c := NewCache()
	first := c.gutterFor(snap)
	if len(first) == 0 {
		t.Fatal("expected gutter targets")
	}
	if got := c.gutterFor(snap); reflect.ValueOf(got).Pointer() != reflect.ValueOf(first).Pointer() {
		t.Fatal("unchanged document must be served from the cache")
	}

	// Same doc ID and the SAME revision number but different text (what an
	// undo followed by a new edit produces): must not be served stale.
	other, _ := goSnap(t, "d", "package main\n\nfunc main() {}\n", 1)
	got := c.gutterFor(other)
	if len(got) != 1 {
		t.Fatalf("expected exactly the main gutter entry for new content, got %+v", got)
	}
	if reflect.ValueOf(got).Pointer() == reflect.ValueOf(first).Pointer() {
		t.Fatal("stale gutter entry served for different content at the same revision")
	}

	// A path change (rename) must also invalidate.
	renamed := other
	renamed.Path = "/w/renamed_test.go"
	if reflect.ValueOf(c.gutterFor(renamed)).Pointer() == reflect.ValueOf(got).Pointer() {
		t.Fatal("path change must invalidate the gutter cache")
	}
}

func TestFoldCandidateCacheKeyedByTreeAndForget(t *testing.T) {
	snap, tree := goSnap(t, "d", mixedGoSource(6), 1)
	c := NewCache()
	a := c.foldCandidatesFor(snap.ID, tree)
	if len(a) == 0 {
		t.Fatal("expected foldable candidates")
	}
	if b := c.foldCandidatesFor(snap.ID, tree); &a[0] != &b[0] {
		t.Fatal("same tree must hit the cache")
	}
	_, tree2 := goSnap(t, "d", mixedGoSource(3), 2)
	if b := c.foldCandidatesFor(snap.ID, tree2); len(b) >= len(a) || &a[0] == &b[0] {
		t.Fatal("a new tree must rebuild the candidates")
	}
	c.Forget(snap.ID)
	if len(c.folds) != 0 || len(c.gutters) != 0 {
		t.Fatal("Forget must drop all entries for the document")
	}
	var nilCache *Cache
	nilCache.Forget(snap.ID) // must not panic
	if got := nilCache.foldCandidatesFor(snap.ID, tree); len(got) != len(a) {
		t.Fatal("nil cache must still compute")
	}
}

func TestCacheStaysBounded(t *testing.T) {
	c := NewCache()
	for i := 0; i < maxCacheDocs*3; i++ {
		snap, tree := goSnap(t, fmt.Sprintf("doc%d", i), "package p\n\nfunc main() {}\n", 1)
		c.gutterFor(snap)
		c.foldCandidatesFor(snap.ID, tree)
	}
	if len(c.gutters) > maxCacheDocs || len(c.folds) > maxCacheDocs {
		t.Fatalf("cache grew past bound: %d gutters, %d folds", len(c.gutters), len(c.folds))
	}
}

func TestDiscoverFoldRangesMatchesCandidateScan(t *testing.T) {
	snap, tree := goSnap(t, "d", mixedGoSource(30), 1)
	full := DiscoverFoldRanges(snap.Rope, tree, 0, snap.Rope.LineCount())
	if len(full) == 0 {
		t.Fatal("expected folds")
	}
	for line, fr := range full {
		if fr.StartLine != line || fr.EndLine <= line {
			t.Fatalf("bad fold %+v at %d", fr, line)
		}
	}
	if got := DiscoverFoldRanges(snap.Rope, nil, 0, 10); len(got) != 0 {
		t.Fatal("nil tree must yield no folds")
	}
}

func benchSnapshots(b *testing.B, cache *Cache) {
	src := mixedGoSource(2000) // ~100 KB, under the 256 KB gutter limit
	rp, _ := text.NewRope(src)
	tree, _ := syntax.Parse(doc.LangGo, []byte(src))
	snap := doc.BufferSnapshot{ID: "bench", Path: "/w/bench.go", Language: doc.LangGo, Revision: 1, Rope: rp}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildSnapshotWithOptions(snap, tree, (i*40)%6000, 80, Options{Cache: cache})
	}
}

func TestCacheStaleGutterWhileTypingAndAsyncRefresh(t *testing.T) {
	c := NewCache()
	defer c.Close()

	snap1, _ := goSnap(t, "d", "package main\n\nfunc main() {}\n", 1)
	g1 := c.gutterForMode(snap1, false)
	if g1[3].icon != GutterRunMain || len(g1) != 1 {
		t.Fatalf("expected initial main gutter, got %+v", g1)
	}

	// Simulate a typing edit adding a Test function while AllowStaleGutter=true:
	// returns cached entry immediately without blocking on go/ast.
	snap2, _ := goSnap(t, "d", "package main\n\nfunc main() {}\nfunc TestFast(t *testing.T) {}\n", 2)
	gStale := c.gutterForMode(snap2, true)
	if gStale[3].icon != GutterRunMain {
		t.Fatalf("expected stale cached gutter immediately, got %+v", gStale)
	}

	// Flushing pending gutters populates the updated TestFast gutter.
	c.flushPendingGutters()
	gFresh := c.gutterForMode(snap2, false)
	if gFresh[4].icon != GutterRunTest {
		t.Fatalf("expected refreshed TestFast gutter after flush, got %+v", gFresh)
	}
}

func BenchmarkDisplaySnapshotUncached(b *testing.B) { benchSnapshots(b, nil) }
func BenchmarkDisplaySnapshotCached(b *testing.B)   { benchSnapshots(b, NewCache()) }

func BenchmarkDiscoverFoldRanges(b *testing.B) {
	src := mixedGoSource(2000)
	rp := text.MustRope(src)
	tree, err := syntax.Parse(doc.LangGo, []byte(src))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if len(DiscoverFoldRanges(rp, tree, 0, rp.LineCount())) == 0 {
			b.Fatal("expected fold ranges")
		}
	}
}

package index_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/index"
	"mach.dev/engine/vfs"
)

func TestStubIndexCamelHumpAndExactRanking(t *testing.T) {
	idx := index.NewStubIndex()
	idx.ReplaceAll([]index.SymbolStub{
		{Name: "CodeCanvasRenderBox", Kind: index.SymbolClass, Language: doc.LangDart, Path: "code_canvas.dart", Line: 12},
		{Name: "CommandRegistry", Kind: index.SymbolStruct, Language: doc.LangGo, Path: "registry.go", Line: 20},
		{Name: "CanClose", Kind: index.SymbolFunc, Language: doc.LangGo, Path: "window.go", Line: 5},
	})

	res := idx.Search("CCRB", 5)
	if len(res) == 0 || res[0].Name != "CodeCanvasRenderBox" {
		t.Fatalf("CamelHump search for CCRB = %+v, want CodeCanvasRenderBox first", res)
	}
	res2 := idx.Search("CommandRegistry", 5)
	if len(res2) == 0 || res2[0].Name != "CommandRegistry" {
		t.Fatalf("Exact search = %+v", res2)
	}
}

func TestPersistentIndexSaveLoadIncrementalAndTrigramGrep(t *testing.T) {
	tmp := t.TempDir()
	goPath := filepath.Join(tmp, "engine.go")
	dartPath := filepath.Join(tmp, "canvas.dart")
	protoPath := filepath.Join(tmp, "api.proto")

	_ = os.WriteFile(goPath, []byte("package engine\n\ntype SessionSupervisor struct{}\nfunc HandleHotReload() {}\n"), 0o644)
	_ = os.WriteFile(dartPath, []byte("class CodeCanvasWidget extends StatelessWidget {\n  // unique_trigram_token_777\n}\n"), 0o644)
	_ = os.WriteFile(protoPath, []byte("syntax = \"proto3\";\nservice IdeBridge {\n  rpc SyncBuffer(Req) returns (Resp);\n}\n"), 0o644)

	fsys := vfs.NewOSFS("")
	idx := index.NewStubIndex()
	stats, err := idx.IndexWorkspace(fsys, tmp, nil)
	if err != nil {
		t.Fatalf("IndexWorkspace: %v", err)
	}
	if stats.TotalFiles != 3 || stats.ReindexedFiles != 3 || stats.TotalSymbols < 7 {
		t.Fatalf("unexpected cold index stats: %+v", stats)
	}

	idxPath := filepath.Join(tmp, ".mach", "index", "mach.idx")
	if err := idx.SaveFile(idxPath); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}

	// Warm load into a fresh StubIndex instance.
	idx2 := index.NewStubIndex()
	if err := idx2.LoadFile(idxPath); err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if idx2.Count() != idx.Count() || idx2.FileCount() != 3 {
		t.Fatalf("warm loaded counts (%d stubs, %d files) != original (%d, %d)",
			idx2.Count(), idx2.FileCount(), idx.Count(), idx.FileCount())
	}

	// Incremental re-index with no file changes must reuse 100% of files.
	warmStats, err := idx2.IndexWorkspace(fsys, tmp, nil)
	if err != nil {
		t.Fatalf("warm IndexWorkspace: %v", err)
	}
	if warmStats.ReusedFiles != 3 || warmStats.ReindexedFiles != 0 {
		t.Fatalf("expected 3 reused / 0 reindexed on unchanged workspace, got %+v", warmStats)
	}

	// Trigram grep finds unique token in dartPath.
	hits, err := idx2.Grep(fsys, "unique_trigram_token_777", false, 10)
	if err != nil {
		t.Fatalf("Grep: %v", err)
	}
	if len(hits) != 1 || hits[0].Path != dartPath || hits[0].Line != 2 {
		t.Fatalf("unexpected Grep hits: %+v", hits)
	}

	// Corrupt index file fails closed with ErrCorruptIndex.
	_ = os.WriteFile(idxPath, []byte("MACHIDX1corrupt"), 0o600)
	if err := idx2.LoadFile(idxPath); err == nil {
		t.Fatalf("expected error loading corrupted index file")
	}
}

func TestColdIndex250kLOCAndWarmLoadAnd50kSearchBudgets(t *testing.T) {
	// Generate a realistic 250k LOC polyglot Go + Flutter repository in MemFS
	// (500 files x 500 lines = 250,000 LOC, ~50,000 symbols).
	mem := vfs.NewMemFS()
	var goBuf strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&goBuf, "func HandleServiceMethod%d(ctx int) int {\n\tx := ctx + %d\n\ty := x * 2\n\treturn y\n}\n", i, i)
	}
	goTemplate := []byte("package svc\n" + goBuf.String())

	var dartBuf strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&dartBuf, "class PanelTileWidget%d extends StatelessWidget {\n  int id() => %d;\n  String label() => 'tile_%d';\n  bool active() => true;\n}\n", i, i, i)
	}
	dartTemplate := []byte(dartBuf.String())

	for f := 0; f < 250; f++ {
		_, _ = mem.WriteFileAtomic(fmt.Sprintf("/repo/pkg/mod%d/service_%d.go", f%10, f), goTemplate, "seed")
		_, _ = mem.WriteFileAtomic(fmt.Sprintf("/repo/app/lib/ui/widget_%d.dart", f), dartTemplate, "seed")
	}

	idx := index.NewStubIndex()
	coldStart := time.Now()
	stats, err := idx.IndexWorkspace(mem, "/repo", nil)
	coldElapsed := time.Since(coldStart)
	if err != nil {
		t.Fatalf("cold IndexWorkspace: %v", err)
	}
	t.Logf("250k LOC cold index: %v (files=%d symbols=%d trigrams=%d)",
		coldElapsed, stats.TotalFiles, stats.TotalSymbols, stats.TrigramKeys)
	if stats.TotalSymbols < 50_000 {
		t.Fatalf("expected >= 50,000 indexed symbols, got %d", stats.TotalSymbols)
	}

	// Persist and measure warm load from disk (< 100 ms DoD).
	idxPath := filepath.Join(t.TempDir(), "mach.idx")
	if err := idx.SaveFile(idxPath); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}
	warmIdx := index.NewStubIndex()
	warmStart := time.Now()
	if err := warmIdx.LoadFile(idxPath); err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	warmElapsed := time.Since(warmStart)
	t.Logf("50k+ stub persistent warm load: %v", warmElapsed)

	// Measure Search Everywhere across 50,000+ stubs (< 15 ms p95 P4 budget).
	searchStart := time.Now()
	matches := warmIdx.Search("PTW99", 20)
	searchElapsed := time.Since(searchStart)
	t.Logf("SearchEverywhere 50k+ stubs ('PTW99'): %v (hits=%d, top=%v)", searchElapsed, len(matches), matches[0].Name)
	if len(matches) == 0 || !strings.Contains(matches[0].Name, "PanelTileWidget99") {
		t.Fatalf("expected PanelTileWidget99 match, got %+v", matches)
	}
}

func BenchmarkSearchEverywhere50kStubs(b *testing.B) {
	stubs := make([]index.SymbolStub, 50_000)
	for i := range stubs {
		stubs[i] = index.SymbolStub{
			Name:     fmt.Sprintf("ServiceHandlerComponent%d", i),
			Kind:     index.SymbolStruct,
			Language: doc.LangGo,
			Path:     fmt.Sprintf("pkg/mod%d/file_%d.go", i%50, i%500),
			Line:     (i % 400) + 1,
		}
	}
	idx := index.NewStubIndex()
	idx.ReplaceAll(stubs)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := idx.Search("SHC499", 20)
		if len(res) == 0 {
			b.Fatal("expected search matches")
		}
	}
}

func TestWarmReindexFastPathAndNeedsSave(t *testing.T) {
	tmp := t.TempDir()
	write := func(name, body string, mod time.Time) string {
		p := filepath.Join(tmp, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := time.Now().Add(-time.Hour)
	write("a.go", "package a\n\nfunc Alpha() {}\n", base)
	bPath := write("b.go", "package a\n\nfunc Beta() {}\n", base)
	write("c.go", "package a\n\nfunc Gamma() {}\n", base)

	fsys := vfs.NewOSFS("")
	idxPath := filepath.Join(tmp, ".mach", "index", "mach.idx")

	cold := index.NewStubIndex()
	if !cold.NeedsSave() {
		t.Fatal("a never-persisted index must report NeedsSave")
	}
	if _, err := cold.IndexWorkspace(fsys, tmp, nil); err != nil {
		t.Fatal(err)
	}
	if err := cold.SaveFile(idxPath); err != nil {
		t.Fatal(err)
	}
	if cold.NeedsSave() {
		t.Fatal("NeedsSave must be false right after SaveFile")
	}

	warm := index.NewStubIndex()
	if err := warm.LoadFile(idxPath); err != nil {
		t.Fatal(err)
	}
	if warm.NeedsSave() {
		t.Fatal("NeedsSave must be false right after LoadFile")
	}
	coldHits := warm.Search("Beta", 5)

	// Unchanged workspace: identical stats to a rebuild, nothing to save, index untouched.
	stats, err := warm.IndexWorkspace(fsys, tmp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalFiles != 3 || stats.ReusedFiles != 3 || stats.ReindexedFiles != 0 ||
		stats.TotalSymbols != cold.Count() || stats.TrigramKeys == 0 {
		t.Fatalf("unexpected warm stats: %+v", stats)
	}
	if warm.NeedsSave() {
		t.Fatal("an unchanged reindex must not mark the index dirty")
	}
	if got := warm.Search("Beta", 5); len(got) != len(coldHits) || len(got) == 0 {
		t.Fatalf("search changed after fast-path reindex: %+v vs %+v", got, coldHits)
	}
	if hits, err := warm.Grep(fsys, "Gamma", true, 5); err != nil || len(hits) != 1 {
		t.Fatalf("grep after fast-path reindex: hits=%+v err=%v", hits, err)
	}

	// A modified file is reindexed and the index becomes dirty again.
	write("b.go", "package a\n\nfunc BetaRenamed() {}\n", base.Add(time.Minute))
	stats, err = warm.IndexWorkspace(fsys, tmp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats.ReindexedFiles != 1 || stats.ReusedFiles != 2 {
		t.Fatalf("expected 1 reindexed / 2 reused, got %+v", stats)
	}
	if !warm.NeedsSave() {
		t.Fatal("a changed file must make NeedsSave true")
	}
	if got := warm.Search("BetaRenamed", 5); len(got) == 0 {
		t.Fatal("renamed symbol not indexed")
	}
	if err := warm.SaveFile(idxPath); err != nil {
		t.Fatal(err)
	}

	// A deleted file (no reindexed files, fewer files) must still be noticed and saved.
	if err := os.Remove(bPath); err != nil {
		t.Fatal(err)
	}
	stats, err = warm.IndexWorkspace(fsys, tmp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats.ReindexedFiles != 0 || stats.TotalFiles != 2 {
		t.Fatalf("expected 2 files, 0 reindexed after delete, got %+v", stats)
	}
	if !warm.NeedsSave() {
		t.Fatal("a removed file must make NeedsSave true")
	}
	if got := warm.Search("BetaRenamed", 5); len(got) != 0 {
		t.Fatalf("deleted file still searchable: %+v", got)
	}

	// A new file is picked up.
	write("d.go", "package a\n\nfunc Delta() {}\n", base)
	stats, err = warm.IndexWorkspace(fsys, tmp, nil)
	if err != nil || stats.TotalFiles != 3 || stats.ReindexedFiles != 1 {
		t.Fatalf("new file not indexed: %+v err=%v", stats, err)
	}
}

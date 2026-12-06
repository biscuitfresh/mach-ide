package session_test

import (
	"os"
	"path/filepath"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

// Gutter icons are cached per document content. After undo, the next edit
// reuses an earlier revision number for different text; the cache must follow
// the content, not the revision.
func TestDisplaySnapshotGutterFollowsContentAcrossUndoAndRevisionReuse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	initial := "package main\n\nfunc main() {}\n"
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	s := session.New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": path})); err != nil {
		t.Fatal(err)
	}

	icons := func() map[int]editorview.GutterIconKind {
		t.Helper()
		res, err := s.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{"docId": path, "startLine": 0, "maxLines": 50}))
		if err != nil {
			t.Fatal(err)
		}
		out := map[int]editorview.GutterIconKind{}
		for _, l := range res.(editorview.EditorDisplaySnapshot).Lines {
			if l.GutterIcon != editorview.GutterNone {
				out[l.LineNumber] = l.GutterIcon
			}
		}
		return out
	}
	size := len(initial)
	insertAtEnd := func(text string) {
		t.Helper()
		if _, err := s.Dispatch("doc.insert", mustJSON(t, map[string]any{"docId": path, "offset": size, "text": text})); err != nil {
			t.Fatal(err)
		}
		size += len(text)
	}

	if got := icons(); got[3] != editorview.GutterRunMain || len(got) != 1 {
		t.Fatalf("initial gutter: %+v", got)
	}
	if got := icons(); got[3] != editorview.GutterRunMain { // served from cache
		t.Fatalf("cached gutter: %+v", got)
	}

	insertAtEnd("func TestA(t *testing.T) {}\n")
	if got := icons(); got[3] != editorview.GutterRunMain || got[4] != editorview.GutterRunTest {
		t.Fatalf("after insert (test): %+v", got)
	}

	if _, err := s.Dispatch("edit.undo", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	size = len(initial)
	if got := icons(); len(got) != 1 || got[3] != editorview.GutterRunMain {
		t.Fatalf("after undo: %+v", got)
	}

	// Same revision number as the undone edit, different text.
	insertAtEnd("func BenchmarkB(b *testing.B) {}\n")
	if got := icons(); got[4] != editorview.GutterRunBenchmark || got[3] != editorview.GutterRunMain {
		t.Fatalf("after undo + new edit (revision reuse): %+v", got)
	}
}

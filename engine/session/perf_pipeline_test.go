package session_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestApplyAndSnapshotSingleRPCAndEnsureCaretVisible(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	var sb strings.Builder
	sb.WriteString("package main\n\nfunc main() {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&sb, "\t_ = %d\n", i)
	}
	sb.WriteString("}\n")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	s := session.New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()

	// Reject recursive editor.applyAndSnapshot cleanly.
	if _, err := s.Dispatch("editor.applyAndSnapshot", mustJSON(t, map[string]any{
		"command": "editor.applyAndSnapshot",
	})); err == nil {
		t.Fatalf("expected recursive editor.applyAndSnapshot to be rejected")
	}

	// Open doc + get initial snapshot in a single RPC.
	openComboRaw, err := s.Dispatch("editor.applyAndSnapshot", mustJSON(t, map[string]any{
		"command":   "doc.open",
		"params":    map[string]any{"path": path},
		"docId":     path,
		"startLine": 0,
		"maxLines":  40,
	}))
	if err != nil {
		t.Fatalf("applyAndSnapshot(doc.open): %v", err)
	}
	openCombo := openComboRaw.(map[string]any)
	snap := openCombo["snapshot"].(editorview.EditorDisplaySnapshot)
	if snap.TotalLines < 80 || len(snap.Lines) != 40 {
		t.Fatalf("unexpected initial snapshot: total=%d lines=%d", snap.TotalLines, len(snap.Lines))
	}

	// Move caret to line 70 via editor.applyAndSnapshot with ensureCaretVisible -> server adjusts startLine!
	moveRaw, err := s.Dispatch("editor.applyAndSnapshot", mustJSON(t, map[string]any{
		"command":            "editor.setSelections",
		"params":             map[string]any{"docId": path, "selections": []map[string]int{{"anchorOffset": len(sb.String()) - 3, "headOffset": len(sb.String()) - 3}}},
		"docId":              path,
		"startLine":          0,
		"maxLines":           40,
		"visibleLines":       30,
		"ensureCaretVisible": true,
		"allowStaleGutter":   true,
	}))
	if err != nil {
		t.Fatalf("applyAndSnapshot(setSelections): %v", err)
	}
	movedSnap := moveRaw.(map[string]any)["snapshot"].(editorview.EditorDisplaySnapshot)
	if movedSnap.StartLine <= 0 {
		t.Fatalf("expected ensureCaretVisible to scroll startLine down, got startLine=%d activeLine=%d", movedSnap.StartLine, movedSnap.ActiveLine)
	}
}

func TestFallbackDiagnosticsDebouncedAndFlushedOnProblems(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.go")
	src := "package main\n\nfunc main() {\n\tx := 1\n\t_ = x\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	s := session.New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": path})); err != nil {
		t.Fatal(err)
	}

	// Inject a syntax error on line 4 (`x := 1 +`).
	offset := strings.Index(src, "1\n") + 1
	if _, err := s.Dispatch("doc.insert", mustJSON(t, map[string]any{
		"docId":  path,
		"offset": offset,
		"text":   " +",
	})); err != nil {
		t.Fatalf("doc.insert: %v", err)
	}

	// workspace.problems immediately flushes debounced fallback diagnostics and reports the error.
	probRaw, err := s.Dispatch("workspace.problems", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("workspace.problems: %v", err)
	}
	if probRaw.(map[string]any)["errors"].(int) == 0 {
		t.Fatalf("expected >=1 error after flushing fallback diagnostics, got %+v", probRaw)
	}
}

func BenchmarkTypingKeystrokeApplyAndSnapshot(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "large.go")
	var sb strings.Builder
	sb.WriteString("package large\n\n")
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&sb, "func Helper%d(x int) int {\n\t// comment line %d\n\tv := x + %d\n\treturn v * 2\n}\n\n", i, i, i)
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	s := session.New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()
	openRaw, _ := json.Marshal(map[string]any{"path": path})
	if _, err := s.Dispatch("doc.open", openRaw); err != nil {
		b.Fatal(err)
	}
	// Warm gutter cache once as on file open.
	warmRaw, _ := json.Marshal(map[string]any{"docId": path, "startLine": 0, "maxLines": 50})
	if _, err := s.Dispatch("editor.displaySnapshot", warmRaw); err != nil {
		b.Fatal(err)
	}

	typeReq, _ := json.Marshal(map[string]any{
		"command":            "editor.typeText",
		"params":             map[string]any{"docId": path, "text": "x"},
		"docId":              path,
		"startLine":          0,
		"maxLines":           50,
		"visibleLines":       40,
		"ensureCaretVisible": true,
		"allowStaleGutter":   true,
	})
	bsReq, _ := json.Marshal(map[string]any{
		"command":            "editor.backspace",
		"params":             map[string]any{"docId": path},
		"docId":              path,
		"startLine":          0,
		"maxLines":           50,
		"visibleLines":       40,
		"ensureCaretVisible": true,
		"allowStaleGutter":   true,
	})
	// Place caret on a comment line so file stays valid Go.
	commentOff := strings.Index(sb.String(), "// comment line 0") + len("// comment line 0")
	selRaw, _ := json.Marshal(map[string]any{
		"docId":      path,
		"selections": []map[string]int{{"anchorOffset": commentOff, "headOffset": commentOff}},
	})
	_, _ = s.Dispatch("editor.setSelections", selRaw)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			if _, err := s.Dispatch("editor.applyAndSnapshot", typeReq); err != nil {
				b.Fatal(err)
			}
		} else {
			if _, err := s.Dispatch("editor.applyAndSnapshot", bsReq); err != nil {
				b.Fatal(err)
			}
		}
	}
}

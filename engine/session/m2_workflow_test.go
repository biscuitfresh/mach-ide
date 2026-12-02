package session_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/index"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM2ExpandShrinkSelectionAndIncrementalCSTHighlight(t *testing.T) {
	ws := t.TempDir()
	goPath := filepath.Join(ws, "app.go")
	src := "package main\n\nfunc compute(alpha int) int {\n\treturn alpha + 1\n}\n"
	if err := os.WriteFile(goPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	s := session.New(vfs.NewOSFS(filepath.Join(ws, ".mach", "history")))
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": goPath})); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// Expand from `alpha` in `return alpha + 1` twice, then shrink back.
	pos := strings.LastIndex(src, "alpha")
	r1, err := s.Dispatch("edit.expandSelection", mustJSON(t, map[string]any{
		"docId": goPath, "offset": pos,
	}))
	if err != nil {
		t.Fatalf("1st expandSelection: %v", err)
	}
	m1 := r1.(map[string]any)
	if m1["selectedText"] != "alpha" || m1["expanded"] != true {
		t.Fatalf("1st expand = %+v, want selectedText=alpha", m1)
	}

	r2, err := s.Dispatch("edit.expandSelection", mustJSON(t, map[string]any{"docId": goPath}))
	if err != nil {
		t.Fatalf("2nd expandSelection: %v", err)
	}
	m2 := r2.(map[string]any)
	sel2 := m2["selectedText"].(string)
	if !strings.Contains(sel2, "alpha + 1") {
		t.Fatalf("2nd expand = %+v, expected enclosing binary_expression containing 'alpha + 1'", m2)
	}

	sh, err := s.Dispatch("edit.shrinkSelection", mustJSON(t, map[string]any{"docId": goPath}))
	if err != nil {
		t.Fatalf("shrinkSelection: %v", err)
	}
	shMap := sh.(map[string]any)
	if shMap["shrunk"] != true || shMap["anchorOffset"].(int) != m1["anchorOffset"].(int) {
		t.Fatalf("shrinkSelection = %+v, expected previous selection [%v,%v]", shMap, m1["anchorOffset"], m1["headOffset"])
	}

	// Incremental edit updates CST and editor.displaySnapshot uses CST spans.
	if _, err := s.Dispatch("doc.insert", mustJSON(t, map[string]any{
		"docId": goPath, "offset": pos + len("alpha"), "text": "Value",
	})); err != nil {
		t.Fatalf("doc.insert: %v", err)
	}

	snapRes, err := s.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{
		"docId": goPath, "startLine": 0, "maxLines": 10,
	}))
	if err != nil {
		t.Fatalf("editor.displaySnapshot: %v", err)
	}
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	if len(snap.Lines) < 4 || !strings.Contains(snap.Lines[3].Text, "alphaValue") || len(snap.Lines[3].Tokens) == 0 {
		t.Fatalf("expected CST-highlighted updated line, got %+v", snap.Lines)
	}
}

func TestM2PersistentWarmIndexAndTrigramFindInFiles(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module demo.dev\n\ngo 1.26.5\n"), 0o644)
	_ = os.WriteFile(filepath.Join(ws, "server.go"), []byte("package main\n\nfunc StartMachEngine() {\n\t// trigram_needle_xyz987\n}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(ws, "schema.sql"), []byte("CREATE TABLE workspace_files (id INT PRIMARY KEY);\n"), 0o644)

	histDir := filepath.Join(ws, ".mach", "history")

	// Cold open builds and persists .mach/index/mach.idx.
	s1 := session.New(vfs.NewOSFS(histDir))
	res1, err := s1.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": ws}))
	if err != nil {
		t.Fatalf("cold workspace.open: %v", err)
	}
	m1 := res1.(map[string]any)
	if m1["warmIndexLoaded"].(bool) {
		t.Fatalf("expected warmIndexLoaded=false on first open")
	}

	// Restart Session 2: warm loads .mach/index/mach.idx and reuses unchanged files!
	s2 := session.New(vfs.NewOSFS(histDir))
	res2, err := s2.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": ws}))
	if err != nil {
		t.Fatalf("warm workspace.open: %v", err)
	}
	m2 := res2.(map[string]any)
	if !m2["warmIndexLoaded"].(bool) {
		t.Fatalf("expected warmIndexLoaded=true on second open")
	}
	stats := m2["indexStats"].(index.IndexStats)
	if stats.ReusedFiles < 3 || stats.ReindexedFiles != 0 {
		t.Fatalf("expected all files reused on warm open, got %+v", stats)
	}

	// Trigram grep via navigate.findInFiles finds the unique marker.
	grepRes, err := s2.Dispatch("navigate.findInFiles", mustJSON(t, map[string]any{
		"query": "trigram_needle_xyz987", "limit": 10,
	}))
	if err != nil {
		t.Fatalf("navigate.findInFiles: %v", err)
	}
	gm := grepRes.(map[string]any)
	matches := gm["matches"].([]index.GrepMatch)
	if len(matches) != 1 || filepath.Base(matches[0].Path) != "server.go" || matches[0].Line != 4 {
		t.Fatalf("unexpected findInFiles matches: %+v", matches)
	}
}

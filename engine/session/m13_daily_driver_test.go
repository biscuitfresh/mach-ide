package session_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM13WorkspaceTreeFileOpsAndPathContainment(t *testing.T) {
	tmp := t.TempDir()
	fsys := vfs.NewOSFS(filepath.Join(tmp, ".mach", "history"))
	if _, err := fsys.WriteFileAtomic(filepath.Join(tmp, "go.mod"), []byte("module example.com/m13\n\ngo 1.24\n"), "seed"); err != nil {
		t.Fatalf("seed go.mod: %v", err)
	}
	if _, err := fsys.WriteFileAtomic(filepath.Join(tmp, "main.go"), []byte("package main\nfunc main() {}\n"), "seed"); err != nil {
		t.Fatalf("seed main.go: %v", err)
	}
	if _, err := fsys.WriteFileAtomic(filepath.Join(tmp, ".gitignore"), []byte("ignored.log\n"), "seed"); err != nil {
		t.Fatalf("seed .gitignore: %v", err)
	}
	if _, err := fsys.WriteFileAtomic(filepath.Join(tmp, "ignored.log"), []byte("secret"), "seed"); err != nil {
		t.Fatalf("seed ignored.log: %v", err)
	}

	s := session.New(fsys)
	defer s.Close()
	if _, err := s.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": tmp})); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	// Create folder + file via registered commands.
	if _, err := s.Dispatch("workspace.createFile", mustJSON(t, map[string]any{"path": "pkg/util", "isDir": true})); err != nil {
		t.Fatalf("workspace.createFile dir: %v", err)
	}
	if _, err := s.Dispatch("workspace.createFile", mustJSON(t, map[string]any{"path": "pkg/util/math.go", "content": "package util\nfunc Add(a, b int) int { return a + b }\n"})); err != nil {
		t.Fatalf("workspace.createFile file: %v", err)
	}

	// Reject traversal escapes and protected .git paths.
	if _, err := s.Dispatch("workspace.createFile", mustJSON(t, map[string]any{"path": "../escape.go", "content": "x"})); err == nil {
		t.Fatalf("expected error on path traversal")
	}
	if _, err := s.Dispatch("workspace.deleteFile", mustJSON(t, map[string]any{"path": ".git/config"})); err == nil {
		t.Fatalf("expected error deleting protected .git path")
	}

	// Verify workspace.listTree is folders-first and excludes ignored.log.
	rawTree, err := s.Dispatch("workspace.listTree", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("workspace.listTree: %v", err)
	}
	treeMap := rawTree.(map[string]any)
	entries := treeMap["entries"].([]vfs.TreeEntry)
	if len(entries) < 4 {
		t.Fatalf("expected >=4 tree entries, got %d", len(entries))
	}
	if !entries[0].IsDir || entries[0].Name != "pkg" {
		t.Fatalf("expected folders-first ordering with 'pkg' first, got %+v", entries[0])
	}
	for _, e := range entries {
		if e.Name == "ignored.log" {
			t.Fatalf("expected .gitignore'd file ignored.log to be excluded")
		}
	}

	// Open two files, list open tabs, rename an open file, and delete it cleanly.
	mathPath := filepath.Join(tmp, "pkg", "util", "math.go")
	mainPath := filepath.Join(tmp, "main.go")
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": mainPath})); err != nil {
		t.Fatalf("doc.open main.go: %v", err)
	}
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": mathPath})); err != nil {
		t.Fatalf("doc.open math.go: %v", err)
	}
	rawList, err := s.Dispatch("doc.list", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("doc.list: %v", err)
	}
	if rawList.(map[string]any)["count"].(int) != 2 {
		t.Fatalf("expected 2 open docs, got %+v", rawList)
	}

	// Rename open file -> updates open doc ID/path.
	rawRen, err := s.Dispatch("workspace.renameFile", mustJSON(t, map[string]any{
		"oldPath": "pkg/util/math.go",
		"newPath": "pkg/util/calc.go",
	}))
	if err != nil {
		t.Fatalf("workspace.renameFile: %v", err)
	}
	if rawRen.(map[string]any)["updatedDocs"].(int) != 1 {
		t.Fatalf("expected 1 open doc updated on rename, got %+v", rawRen)
	}

	// Guard: moving a folder into itself is rejected cleanly.
	if _, err := s.Dispatch("workspace.renameFile", mustJSON(t, map[string]any{
		"oldPath": "pkg/util",
		"newPath": "pkg/util/nested",
	})); err == nil {
		t.Fatalf("expected error moving directory into itself")
	}

	// Guard: moving onto an already-existing file is rejected without clobbering it.
	if _, err := s.Dispatch("workspace.renameFile", mustJSON(t, map[string]any{
		"oldPath": "pkg/util/calc.go",
		"newPath": "main.go",
	})); err == nil {
		t.Fatalf("expected error overwriting existing file main.go")
	}

	// Move entire directory into another folder -> updates open doc inside it.
	if _, err := s.Dispatch("workspace.createFile", mustJSON(t, map[string]any{"path": "internal", "isDir": true})); err != nil {
		t.Fatalf("workspace.createFile internal: %v", err)
	}
	rawMoveDir, err := s.Dispatch("workspace.renameFile", mustJSON(t, map[string]any{
		"oldPath": "pkg/util",
		"newPath": "internal/util",
	}))
	if err != nil {
		t.Fatalf("workspace.renameFile move dir: %v", err)
	}
	if rawMoveDir.(map[string]any)["updatedDocs"].(int) != 1 {
		t.Fatalf("expected 1 open doc updated on dir move, got %+v", rawMoveDir)
	}

	// Delete moved file -> auto-closes open doc.
	rawDel, err := s.Dispatch("workspace.deleteFile", mustJSON(t, map[string]any{
		"path": "internal/util/calc.go",
	}))
	if err != nil {
		t.Fatalf("workspace.deleteFile: %v", err)
	}
	if rawDel.(map[string]any)["closedDocs"].(int) != 1 {
		t.Fatalf("expected 1 open doc closed on delete, got %+v", rawDel)
	}

	// Close remaining main.go tab via doc.close.
	rawClose, err := s.Dispatch("doc.close", mustJSON(t, map[string]any{"docId": mainPath}))
	if err != nil {
		t.Fatalf("doc.close: %v", err)
	}
	if rawClose.(map[string]any)["openCount"].(int) != 0 {
		t.Fatalf("expected 0 open docs after closing main.go, got %+v", rawClose)
	}
}

func TestM13FindReplaceSingleStepUndoAndPersistedZoom(t *testing.T) {
	tmp := t.TempDir()
	fsys := vfs.NewOSFS(filepath.Join(tmp, ".mach", "history"))
	if _, err := fsys.WriteFileAtomic(filepath.Join(tmp, "go.mod"), []byte("module example.com/m13z\n\ngo 1.24\n"), "seed"); err != nil {
		t.Fatalf("seed go.mod: %v", err)
	}

	s := session.New(fsys)
	defer s.Close()
	if _, err := s.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": tmp})); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	src := "package main\nvar foo = 1\nvar foobar = foo + FOO\n"
	if _, err := s.Dispatch("doc.newScratch", mustJSON(t, map[string]any{
		"id":       "find.go",
		"language": "go",
		"text":     src,
	})); err != nil {
		t.Fatalf("doc.newScratch: %v", err)
	}

	// Case-insensitive find: foo, foobar, foo, FOO -> 4 matches.
	rawFind, err := s.Dispatch("editor.findInDoc", mustJSON(t, map[string]any{
		"docId": "find.go",
		"query": "foo",
	}))
	if err != nil {
		t.Fatalf("editor.findInDoc: %v", err)
	}
	if rawFind.(map[string]any)["count"].(int) != 4 {
		t.Fatalf("expected 4 case-insensitive matches, got %+v", rawFind)
	}

	// Whole-word case-sensitive find: foo, foo -> 2 matches.
	rawWhole, err := s.Dispatch("editor.findInDoc", mustJSON(t, map[string]any{
		"docId":         "find.go",
		"query":         "foo",
		"caseSensitive": true,
		"wholeWord":     true,
	}))
	if err != nil {
		t.Fatalf("editor.findInDoc wholeWord: %v", err)
	}
	if rawWhole.(map[string]any)["count"].(int) != 2 {
		t.Fatalf("expected 2 whole-word case-sensitive matches, got %+v", rawWhole)
	}

	// Invalid regex returns error cleanly (never panics).
	if _, err := s.Dispatch("editor.findInDoc", mustJSON(t, map[string]any{
		"docId": "find.go",
		"query": "(unclosed",
		"regex": true,
	})); err == nil {
		t.Fatalf("expected invalid regex error")
	}

	// Replace All whole-word `foo` -> `bar`, verify content, then undo in ONE step!
	rawRep, err := s.Dispatch("editor.replaceInDoc", mustJSON(t, map[string]any{
		"docId":         "find.go",
		"query":         "foo",
		"replacement":   "bar",
		"caseSensitive": true,
		"wholeWord":     true,
		"replaceAll":    true,
	}))
	if err != nil {
		t.Fatalf("editor.replaceInDoc: %v", err)
	}
	if rawRep.(map[string]any)["replacedCount"].(int) != 2 {
		t.Fatalf("expected 2 replacements, got %+v", rawRep)
	}

	snapAfter, err := s.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{"docId": "find.go", "startLine": 0, "maxLines": 10}))
	if err != nil {
		t.Fatalf("displaySnapshot: %v", err)
	}
	afterJSON, _ := json.Marshal(snapAfter)
	if !strings.Contains(string(afterJSON), "var bar = 1") || !strings.Contains(string(afterJSON), "var foobar = bar + FOO") {
		t.Fatalf("unexpected replaced buffer: %s", string(afterJSON))
	}

	// Single edit.undo restores exact original content!
	if _, err := s.Dispatch("edit.undo", mustJSON(t, map[string]any{})); err != nil {
		t.Fatalf("edit.undo: %v", err)
	}
	snapUndo, err := s.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{"docId": "find.go", "startLine": 0, "maxLines": 10}))
	if err != nil {
		t.Fatalf("displaySnapshot undo: %v", err)
	}
	undoJSON, _ := json.Marshal(snapUndo)
	if !strings.Contains(string(undoJSON), "var foo = 1") || !strings.Contains(string(undoJSON), "var foobar = foo + FOO") {
		t.Fatalf("expected single-step undo to restore original buffer, got: %s", string(undoJSON))
	}

	// Persist zoom via prefs.setZoom and verify fresh Session restores it from .mach/prefs.json!
	if _, err := s.Dispatch("prefs.setZoom", mustJSON(t, map[string]any{"zoom": 1.55})); err != nil {
		t.Fatalf("prefs.setZoom: %v", err)
	}
	s2 := session.New(fsys)
	defer s2.Close()
	if _, err := s2.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": tmp})); err != nil {
		t.Fatalf("s2 workspace.open: %v", err)
	}
	rawPrefs, err := s2.Dispatch("prefs.get", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("s2 prefs.get: %v", err)
	}
	prefs := rawPrefs.(session.Preferences)
	if prefs.UIZoom != 1.55 {
		t.Fatalf("expected persisted uiZoom=1.55 across restart, got %v", prefs.UIZoom)
	}
}

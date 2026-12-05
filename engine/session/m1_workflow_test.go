package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vcs"
	"mach.dev/engine/vfs"
)

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}

func TestLocalHistoryDiffAndRestoreAcrossRestarts(t *testing.T) {
	wsRoot := t.TempDir()
	histDir := filepath.Join(wsRoot, ".mach", "history")
	target := filepath.Join(wsRoot, "service.go")
	original := "package main\n\nfunc importantFeature() int {\n\treturn 42\n}\n"
	if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	// Session 1: open file, delete function body, save (persisting baseline + edited version).
	s1 := session.New(vfs.NewOSFS(histDir))
	if _, err := s1.Dispatch("doc.open", mustJSON(t, map[string]any{"path": target})); err != nil {
		t.Fatalf("doc.open: %v", err)
	}
	delStart := strings.Index(original, "func importantFeature")
	if _, err := s1.Dispatch("doc.delete", mustJSON(t, map[string]any{
		"docId": target, "start": delStart, "end": len(original),
	})); err != nil {
		t.Fatalf("doc.delete: %v", err)
	}
	if _, err := s1.Dispatch("doc.save", mustJSON(t, map[string]any{"docId": target})); err != nil {
		t.Fatalf("doc.save: %v", err)
	}

	// Session 2 (brand new process restart): inspect Local History, diff against baseline, restore it.
	s2 := session.New(vfs.NewOSFS(histDir))
	if _, err := s2.Dispatch("doc.open", mustJSON(t, map[string]any{"path": target})); err != nil {
		t.Fatalf("s2 doc.open: %v", err)
	}
	histRes, err := s2.Dispatch("vcs.localHistory", mustJSON(t, map[string]any{"path": target}))
	if err != nil {
		t.Fatalf("vcs.localHistory: %v", err)
	}
	recs, ok := histRes.([]vfs.HistoryRecord)
	if !ok || len(recs) != 2 || recs[0].Label != "baseline" {
		t.Fatalf("expected 2 persisted history records starting with baseline, got %+v", histRes)
	}

	diffRes, err := s2.Dispatch("vcs.localHistoryDiff", mustJSON(t, map[string]any{
		"path": target, "sha256": recs[0].SHA256,
	}))
	if err != nil {
		t.Fatalf("vcs.localHistoryDiff: %v", err)
	}
	diffMap := diffRes.(map[string]any)
	hunks := diffMap["hunks"].([]vcs.DiffHunk)
	if len(hunks) == 0 || !strings.Contains(hunks[0].PatchText, "-func importantFeature() int {") {
		t.Fatalf("expected diff hunk showing removed function, got %+v", hunks)
	}

	if _, err := s2.Dispatch("vcs.restoreHistory", mustJSON(t, map[string]any{
		"path": target, "sha256": recs[0].SHA256,
	})); err != nil {
		t.Fatalf("vcs.restoreHistory: %v", err)
	}

	diskBytes, err := os.ReadFile(target)
	if err != nil || string(diskBytes) != original {
		t.Fatalf("restored disk content = %q, want %q", string(diskBytes), original)
	}

	// Verify open buffer was rebased AND restore itself is undoable in one step!
	snapRes, err := s2.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{
		"docId": target, "startLine": 0, "maxLines": 20,
	}))
	if err != nil {
		t.Fatalf("editor.displaySnapshot: %v", err)
	}
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	if snap.Dirty {
		t.Fatalf("expected restored buffer Dirty=false")
	}
	if len(snap.Lines) < 3 || snap.Lines[2].Text != "func importantFeature() int {" {
		t.Fatalf("expected restored buffer lines, got %+v", snap.Lines)
	}

	if _, err := s2.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("edit.undo after restore: %v", err)
	}
	undoneSnapRes, _ := s2.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{
		"docId": target, "startLine": 0, "maxLines": 20,
	}))
	undoneSnap := undoneSnapRes.(editorview.EditorDisplaySnapshot)
	if undoneSnap.TotalLines != 2 { // "package main\n" (gofmt normalized on save) -> 2 lines
		t.Fatalf("expected undo of restore to revert buffer back to 2 lines, got %d", undoneSnap.TotalLines)
	}
}

func TestCrashRecoveryAcrossRestarts(t *testing.T) {
	wsRoot := t.TempDir()
	histDir := filepath.Join(wsRoot, ".mach", "history")
	target := filepath.Join(wsRoot, "widget.dart")
	initial := "class MachBox {}\n"
	if err := os.WriteFile(target, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	// Session 1 edits buffer WITHOUT saving (simulating a crash before doc.save).
	s1 := session.New(vfs.NewOSFS(histDir))
	if _, err := s1.Dispatch("doc.open", mustJSON(t, map[string]any{"path": target})); err != nil {
		t.Fatalf("doc.open: %v", err)
	}
	if _, err := s1.Dispatch("doc.insert", mustJSON(t, map[string]any{
		"docId": target, "offset": len(initial), "text": "// unsaved recovery work\n",
	})); err != nil {
		t.Fatalf("doc.insert: %v", err)
	}

	// Recovery writes are debounced off the edit path; a crash after the
	// debounce window must still leave a journal entry behind.
	waitForRecoveryEntry(t, histDir, target)

	// Session 2 starts after crash and opens workspace.
	s2 := session.New(vfs.NewOSFS(histDir))
	openRes, err := s2.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": wsRoot}))
	if err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	openJSON, _ := json.Marshal(openRes)
	quotedTarget, _ := json.Marshal(target)
	if !strings.Contains(string(openJSON), string(quotedTarget)) {
		t.Fatalf("expected workspace.open recoverableDocs to list %s, got %s", target, string(openJSON))
	}

	recRes, err := s2.Dispatch("workspace.recoverUnsaved", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("workspace.recoverUnsaved: %v", err)
	}
	recMap := recRes.(map[string]any)
	if recMap["count"].(int) != 1 {
		t.Fatalf("expected 1 recovered doc, got %+v", recMap)
	}

	snapRes, err := s2.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{
		"docId": target, "startLine": 0, "maxLines": 10,
	}))
	if err != nil {
		t.Fatalf("editor.displaySnapshot: %v", err)
	}
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	if !snap.Dirty {
		t.Fatalf("recovered unsaved buffer must have Dirty=true")
	}
	if len(snap.Lines) < 2 || snap.Lines[1].Text != "// unsaved recovery work" {
		t.Fatalf("expected unsaved text in recovered snapshot, got %+v", snap.Lines)
	}

	// Saving the recovered buffer clears the recovery journal entry.
	if _, err := s2.Dispatch("doc.save", mustJSON(t, map[string]any{"docId": target})); err != nil {
		t.Fatalf("doc.save after recovery: %v", err)
	}
	s3 := session.New(vfs.NewOSFS(histDir))
	inspectRes, _ := s3.Dispatch("workspace.inspect", mustJSON(t, map[string]any{"rootDir": wsRoot}))
	inspectMap := inspectRes.(map[string]any)
	if inspectMap["recoverableDocs"] != nil && strings.Contains(string(mustJSON(t, inspectMap["recoverableDocs"])), target) {
		t.Fatalf("expected recovery entry cleared after save, got %+v", inspectMap["recoverableDocs"])
	}
}

func waitForRecoveryEntry(t *testing.T, histDir, docID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		entries, err := vfs.NewOSFS(histDir).ListRecovery()
		if err == nil {
			for _, e := range entries {
				if e.DocID == docID {
					return
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("recovery entry for %s was not written within 5s (entries=%+v, err=%v)", docID, entries, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

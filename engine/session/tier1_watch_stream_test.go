package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/vfs"
)

func docIDFromStr(id string) doc.DocID { return doc.DocID(id) }

func mustDispatch(t *testing.T, s *Session, cmd string, params map[string]any) any {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal %s params: %v", cmd, err)
	}
	res, err := s.Dispatch(cmd, raw)
	if err != nil {
		t.Fatalf("Dispatch(%s): %v", cmd, err)
	}
	return res
}

func toStreamMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestTier1ExternalWatchAutoReloadAndDirtyConflict(t *testing.T) {
	dir := t.TempDir()
	goMod := "module example.com/watchdemo\n\ngo 1.22\n"
	mainPath := filepath.Join(dir, "main.go")
	dirtyPath := filepath.Join(dir, "dirty.go")

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc main() { println(\"v1\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirtyPath, []byte("package main\n\nfunc helper() string { return \"disk-v1\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fsys := vfs.NewOSFS(filepath.Join(dir, ".mach", "history"))
	s := New(fsys)
	defer s.Close()

	mustDispatch(t, s, "workspace.open", map[string]any{"rootDir": dir})

	// Open both docs.
	cleanRes := mustDispatch(t, s, "doc.open", map[string]any{"path": mainPath})
	cleanDocID := string(cleanRes.(map[string]any)["docId"].(doc.DocID))

	dirtyRes := mustDispatch(t, s, "doc.open", map[string]any{"path": dirtyPath})
	dirtyDocID := string(dirtyRes.(map[string]any)["docId"].(doc.DocID))

	// Baseline poll version.
	baseRaw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": 0})
	since := baseRaw.(map[string]any)["version"].(uint64)

	// Make dirtyDoc dirty in memory.
	mustDispatch(t, s, "doc.insert", map[string]any{
		"docId":  dirtyDocID,
		"offset": 0,
		"text":   "// local unsaved edit\n",
	})

	// Simulate an external tool (like Claude Code or git checkout) editing both files and creating a new file.
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc main() { println(\"v2-external\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirtyPath, []byte("package main\n\nfunc helper() string { return \"disk-v2\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	newFile := filepath.Join(dir, "created_externally.go")
	if err := os.WriteFile(newFile, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Poll until fsnotify + reconciliation surface both auto-reload and dirty conflict.
	var sawReload, sawConflict, sawTree bool
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		raw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": since})
		m := raw.(map[string]any)
		if nextV, ok := m["version"].(uint64); ok && nextV > since {
			since = nextV
		}
		if tc, _ := m["treeChanged"].(bool); tc {
			sawTree = true
		}
		for _, id := range m["reloadedDocs"].([]string) {
			if id == cleanDocID {
				sawReload = true
			}
		}
		for _, id := range m["conflictDocs"].([]string) {
			if id == dirtyDocID {
				sawConflict = true
			}
		}
		if sawReload && sawConflict && sawTree {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	if !sawReload {
		t.Fatalf("expected clean doc %s to auto-reload on external write", cleanDocID)
	}
	if !sawConflict {
		t.Fatalf("expected dirty doc %s to report disk conflict on external write", dirtyDocID)
	}
	if !sawTree {
		t.Fatalf("expected treeChanged=true when created_externally.go was added")
	}

	// Clean doc buffer should already hold v2-external.
	s.mu.RLock()
	cleanText := s.docs[docIDFromStr(cleanDocID)].Rope.String()
	dirtyTextBefore := s.docs[docIDFromStr(dirtyDocID)].Rope.String()
	s.mu.RUnlock()
	if !strings.Contains(cleanText, "v2-external") {
		t.Fatalf("expected clean doc to contain v2-external, got %q", cleanText)
	}
	if !strings.Contains(dirtyTextBefore, "// local unsaved edit") {
		t.Fatalf("expected dirty doc to preserve unsaved edit before doc.reload, got %q", dirtyTextBefore)
	}

	// Polling again with the latest version should NOT spam duplicate conflict events.
	quietRaw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": since})
	if len(quietRaw.(map[string]any)["conflictDocs"].([]string)) != 0 {
		t.Fatalf("expected deduplicated conflictDocs on repeated poll, got %+v", quietRaw)
	}

	// Explicit doc.reload resolves the conflict and clears Dirty.
	mustDispatch(t, s, "doc.reload", map[string]any{"docId": dirtyDocID})
	s.mu.RLock()
	dirtyAfter := s.docs[docIDFromStr(dirtyDocID)]
	s.mu.RUnlock()
	if dirtyAfter.Dirty {
		t.Fatalf("expected doc.reload to clear Dirty flag")
	}
	if !strings.Contains(dirtyAfter.Rope.String(), "disk-v2") {
		t.Fatalf("expected doc.reload to load disk-v2, got %q", dirtyAfter.Rope.String())
	}
}

func TestTypingAndSavingLocallyNeverTriggersDiskConflictBanner(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/typing\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(dir, "editor.go")
	if err := os.WriteFile(filePath, []byte("package typing\n\nfunc Hello() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fsys := vfs.NewOSFS(filepath.Join(dir, ".mach", "history"))
	s := New(fsys)
	defer s.Close()

	mustDispatch(t, s, "workspace.open", map[string]any{"rootDir": dir})
	openRes := mustDispatch(t, s, "doc.open", map[string]any{"path": filePath})
	docID := string(openRes.(map[string]any)["docId"].(doc.DocID))

	baseRaw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": 0})
	since := baseRaw.(map[string]any)["version"].(uint64)

	// 1. User types locally in the editor without saving: disk did NOT change, so
	// repeated polls MUST NOT emit any conflictDocs.
	mustDispatch(t, s, "doc.insert", map[string]any{
		"docId":  docID,
		"offset": 0,
		"text":   "// typing locally\n",
	})
	for i := 0; i < 3; i++ {
		raw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": since})
		m := raw.(map[string]any)
		if nextV, ok := m["version"].(uint64); ok && nextV > since {
			since = nextV
		}
		if conflicts := m["conflictDocs"].([]string); len(conflicts) != 0 {
			t.Fatalf("local typing must not trigger disk conflict, got %+v", conflicts)
		}
		time.Sleep(30 * time.Millisecond)
	}

	// 2. User saves locally and immediately keeps typing: our own atomic save
	// MUST update the disk baseline so fsnotify + subsequent polls never raise a conflict.
	mustDispatch(t, s, "doc.save", map[string]any{"docId": docID, "skipFormat": true})
	mustDispatch(t, s, "doc.insert", map[string]any{
		"docId":  docID,
		"offset": 0,
		"text":   "// more typing right after save\n",
	})
	for i := 0; i < 5; i++ {
		raw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": since})
		m := raw.(map[string]any)
		if nextV, ok := m["version"].(uint64); ok && nextV > since {
			since = nextV
		}
		if conflicts := m["conflictDocs"].([]string); len(conflicts) != 0 {
			t.Fatalf("typing immediately after own doc.save must not trigger disk conflict, got %+v", conflicts)
		}
		time.Sleep(40 * time.Millisecond)
	}

	// 3. Now an external tool modifies the file on disk while the buffer is dirty:
	// THIS genuine external change MUST trigger a conflict.
	if err := os.WriteFile(filePath, []byte("package typing\n\nfunc Hello() { println(\"external\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sawConflict := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		raw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": since})
		m := raw.(map[string]any)
		if nextV, ok := m["version"].(uint64); ok && nextV > since {
			since = nextV
		}
		for _, id := range m["conflictDocs"].([]string) {
			if id == docID {
				sawConflict = true
			}
		}
		if sawConflict {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !sawConflict {
		t.Fatalf("expected genuine external disk edit while dirty to report conflict for %s", docID)
	}

	// 4. Auto-save (reason="autosave") must NOT silently overwrite an unresolved conflict.
	autoRaw := mustDispatch(t, s, "doc.saveAll", map[string]any{"skipFormat": true, "reason": "autosave"})
	if savedCount := autoRaw.(map[string]any)["savedCount"].(int); savedCount != 0 {
		t.Fatalf("expected autosave to skip doc with unresolved conflict, got savedCount=%d", savedCount)
	}

	// 5. Explicit user save resolves the conflict, and further typing remains conflict-free.
	mustDispatch(t, s, "doc.save", map[string]any{"docId": docID, "skipFormat": true})
	mustDispatch(t, s, "doc.insert", map[string]any{
		"docId":  docID,
		"offset": 0,
		"text":   "// typing after explicit save\n",
	})
	raw := mustDispatch(t, s, "workspace.pollChanges", map[string]any{"since": since})
	if conflicts := raw.(map[string]any)["conflictDocs"].([]string); len(conflicts) != 0 {
		t.Fatalf("typing after explicit save must not trigger disk conflict, got %+v", conflicts)
	}
}

func TestTier1StreamingRunStartPollStopCommands(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/streamcmd\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testSrc := `package streamcmd

import "testing"

func TestHello(t *testing.T) {
	t.Run("ok", func(t *testing.T) {})
}
`
	if err := os.WriteFile(filepath.Join(dir, "hello_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	s := New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()
	mustDispatch(t, s, "workspace.open", map[string]any{"rootDir": dir})

	startRaw := mustDispatch(t, s, "run.start", map[string]any{
		"kind":    "go.test",
		"dir":     dir,
		"package": "./...",
		"target":  "TestHello",
	})

	// Marshal/unmarshal check matches JSON-RPC boundary.
	snap := toStreamMap(t, startRaw)
	runID := snap["runId"].(string)
	if runID == "" {
		t.Fatalf("expected runId in run.start result")
	}

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pollRaw := mustDispatch(t, s, "run.poll", map[string]any{"runId": runID, "since": 0})
		m := toStreamMap(t, pollRaw)
		if !m["running"].(bool) {
			if !m["passed"].(bool) {
				t.Fatalf("expected passed=true, got %+v", m)
			}
			summary := m["summary"].(map[string]any)
			if int(summary["passed"].(float64)) < 2 {
				t.Fatalf("expected >= 2 passed tests (TestHello + TestHello/ok), got %+v", summary)
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for run.poll completion")
}

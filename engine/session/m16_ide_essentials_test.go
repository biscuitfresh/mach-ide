package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestDocSaveAllAndAutoSaveRecordsLocalHistory(t *testing.T) {
	wsRoot := t.TempDir()
	histDir := filepath.Join(wsRoot, ".mach", "history")
	f1 := filepath.Join(wsRoot, "a.go")
	f2 := filepath.Join(wsRoot, "b.go")
	if err := os.WriteFile(f1, []byte("package main\nfunc a() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("package main\nfunc b() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := session.New(vfs.NewOSFS(histDir))
	defer s.Close()

	for _, p := range []string{f1, f2} {
		if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": p})); err != nil {
			t.Fatalf("doc.open %s: %v", p, err)
		}
	}
	// Make f1 dirty with unformatted spacing and edit f2 too.
	if _, err := s.Dispatch("doc.insert", mustJSON(t, map[string]any{"docId": f1, "offset": 24, "text": "\n//   autosave edit\n"})); err != nil {
		t.Fatalf("doc.insert f1: %v", err)
	}
	if _, err := s.Dispatch("doc.insert", mustJSON(t, map[string]any{"docId": f2, "offset": 24, "text": "\n// b edit\n"})); err != nil {
		t.Fatalf("doc.insert f2: %v", err)
	}

	// Auto-save via doc.saveAll(skipFormat: true, reason: "autosave") saves both files and keeps history.
	res, err := s.Dispatch("doc.saveAll", json.RawMessage(`{"skipFormat":true,"reason":"autosave"}`))
	if err != nil {
		t.Fatalf("doc.saveAll: %v", err)
	}
	m := res.(map[string]any)
	if m["savedCount"].(int) != 2 {
		t.Fatalf("expected savedCount=2, got %+v", m)
	}

	histRaw, err := s.Dispatch("vcs.localHistory", mustJSON(t, map[string]any{"path": f1}))
	if err != nil {
		t.Fatalf("vcs.localHistory: %v", err)
	}
	recs := histRaw.([]vfs.HistoryRecord)
	if len(recs) < 2 || recs[len(recs)-1].Label != "autosave" {
		t.Fatalf("expected autosave Local History record for %s, got %+v", f1, recs)
	}

	// Disable AutoSave in Preferences -> reason:"autosave" must no-op cleanly!
	prefs := session.DefaultPreferences()
	prefs.AutoSave = false
	if _, err := s.Dispatch("prefs.set", mustJSON(t, prefs)); err != nil {
		t.Fatalf("prefs.set autoSave=false: %v", err)
	}
	if _, err := s.Dispatch("doc.insert", mustJSON(t, map[string]any{"docId": f1, "offset": 0, "text": "// extra\n"})); err != nil {
		t.Fatalf("doc.insert f1 again: %v", err)
	}
	resDisabled, err := s.Dispatch("doc.saveAll", json.RawMessage(`{"skipFormat":true,"reason":"autosave"}`))
	if err != nil {
		t.Fatalf("doc.saveAll disabled: %v", err)
	}
	if resDisabled.(map[string]any)["savedCount"].(int) != 0 {
		t.Fatalf("expected savedCount=0 when AutoSave=false, got %+v", resDisabled)
	}
}

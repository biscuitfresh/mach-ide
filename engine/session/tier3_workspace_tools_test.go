package session_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestTier3DocGetTextReturnsLiveUnsavedMarkdownBuffer(t *testing.T) {
	dir := t.TempDir()
	mdFile := filepath.Join(dir, "README.md")
	_ = os.WriteFile(mdFile, []byte("# Mach IDE\n\nInitial paragraph.\n"), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()
	openDoc, _ := json.Marshal(map[string]any{"path": mdFile})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatal(err)
	}

	// Edit buffer in memory without saving to disk.
	insReq, _ := json.Marshal(map[string]any{"docId": mdFile, "offset": 0, "text": "## Live Draft\n"})
	if _, err := s.Dispatch("doc.insert", insReq); err != nil {
		t.Fatal(err)
	}

	getReq, _ := json.Marshal(map[string]any{"docId": mdFile})
	raw, err := s.Dispatch("doc.getText", getReq)
	if err != nil {
		t.Fatalf("doc.getText: %v", err)
	}
	m := raw.(map[string]any)
	txt := m["text"].(string)
	if !strings.HasPrefix(txt, "## Live Draft\n# Mach IDE") || m["dirty"] != true || m["truncated"] != false {
		t.Fatalf("unexpected doc.getText result: %+v", m)
	}

	// Bounded maxBytes truncation check.
	truncReq, _ := json.Marshal(map[string]any{"docId": mdFile, "maxBytes": 10})
	truncRaw, err := s.Dispatch("doc.getText", truncReq)
	if err != nil {
		t.Fatal(err)
	}
	tm := truncRaw.(map[string]any)
	if tm["truncated"] != true || len(tm["text"].(string)) != 10 {
		t.Fatalf("expected 10-byte truncated slice, got %+v", tm)
	}
}

func TestTier3CheckUpdateHonorsPreferenceAndComparesSemver(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.4.0","name":"Mach IDE v1.4.0","html_url":"https://github.com/biscuitfresh/mach-ide/releases/tag/v1.4.0"}`))
	}))
	defer srv.Close()

	s := session.New(vfs.NewMemFS())
	defer s.Close()

	// 1. Newer release available (1.2.1 -> 1.4.0).
	req1, _ := json.Marshal(map[string]any{
		"currentVersion": "1.2.1",
		"endpointUrl":    srv.URL,
	})
	raw1, err := s.Dispatch("session.checkUpdate", req1)
	if err != nil {
		t.Fatalf("session.checkUpdate: %v", err)
	}
	m1 := raw1.(map[string]any)
	if m1["enabled"] != true || m1["checked"] != true || m1["updateAvailable"] != true || m1["latestVersion"] != "1.4.0" {
		t.Fatalf("expected updateAvailable=true for 1.2.1->1.4.0, got %+v", m1)
	}

	// 2. Already up to date (1.4.0 vs 1.4.0).
	req2, _ := json.Marshal(map[string]any{
		"currentVersion": "1.4.0",
		"endpointUrl":    srv.URL,
	})
	raw2, err := s.Dispatch("session.checkUpdate", req2)
	if err != nil {
		t.Fatal(err)
	}
	if raw2.(map[string]any)["updateAvailable"] != false {
		t.Fatalf("expected updateAvailable=false when already on 1.4.0, got %+v", raw2)
	}

	// 3. Disabling checkForUpdates preference skips network entirely.
	hitsBefore := hits.Load()
	prefs := session.DefaultPreferences()
	prefs.CheckForUpdates = false
	prefsOff, _ := json.Marshal(prefs)
	if _, err := s.Dispatch("prefs.set", prefsOff); err != nil {
		t.Fatalf("prefs.set checkForUpdates=false: %v", err)
	}
	raw3, err := s.Dispatch("session.checkUpdate", req1)
	if err != nil {
		t.Fatal(err)
	}
	m3 := raw3.(map[string]any)
	if m3["enabled"] != false || m3["checked"] != false || hits.Load() != hitsBefore {
		t.Fatalf("expected checkUpdate skipped when disabled, got %+v (hits %d->%d)", m3, hitsBefore, hits.Load())
	}

	// 4. Reject untrusted non-GitHub endpoint URLs.
	prefs.CheckForUpdates = true
	prefsOn, _ := json.Marshal(prefs)
	if _, err := s.Dispatch("prefs.set", prefsOn); err != nil {
		t.Fatal(err)
	}
	badReq, _ := json.Marshal(map[string]any{"endpointUrl": "https://evil.example.com/latest"})
	if _, err := s.Dispatch("session.checkUpdate", badReq); err == nil {
		t.Fatalf("expected untrusted endpointUrl to be rejected")
	}
}

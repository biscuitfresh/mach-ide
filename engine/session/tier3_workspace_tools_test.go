package session_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
		_, _ = w.Write([]byte(`{"tag_name":"v1.11.0","name":"Mach IDE v1.11.0","html_url":"https://github.com/biscuitfresh/mach-ide/releases/tag/v1.11.0"}`))
	}))
	defer srv.Close()

	s := session.New(vfs.NewMemFS())
	defer s.Close()

	// 1. Newer release available (1.10.0 -> 1.11.0).
	req1, _ := json.Marshal(map[string]any{
		"currentVersion": "1.10.0",
		"endpointUrl":    srv.URL,
	})
	raw1, err := s.Dispatch("session.checkUpdate", req1)
	if err != nil {
		t.Fatalf("session.checkUpdate: %v", err)
	}
	m1 := raw1.(map[string]any)
	if m1["enabled"] != true || m1["checked"] != true || m1["updateAvailable"] != true || m1["latestVersion"] != "1.11.0" {
		t.Fatalf("expected updateAvailable=true for 1.10.0->1.11.0, got %+v", m1)
	}

	// 2. Already up to date (1.11.0 vs 1.11.0).
	req2, _ := json.Marshal(map[string]any{
		"currentVersion": "1.11.0",
		"endpointUrl":    srv.URL,
	})
	raw2, err := s.Dispatch("session.checkUpdate", req2)
	if err != nil {
		t.Fatal(err)
	}
	if raw2.(map[string]any)["updateAvailable"] != false {
		t.Fatalf("expected updateAvailable=false when already on 1.11.0, got %+v", raw2)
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

func TestUpdateAssetDiscoveryAndVerifiedDownload(t *testing.T) {
	t.Setenv("MACH_CONFIG_DIR", t.TempDir())

	payload := []byte("fake-mach-deb-installer-binary-payload-v1.7.0")
	sumBytes := sha256.Sum256(payload)
	goodHash := hex.EncodeToString(sumBytes[:])
	badHash := strings.Repeat("0", 64)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"tag_name": "v1.7.0",
				"name":     "Mach IDE v1.7.0",
				"body":     "- Click-to-update support\n- Faster scrolling",
				"html_url": "https://github.com/biscuitfresh/mach-ide/releases/tag/v1.7.0",
				"assets": []map[string]any{
					{"name": "mach-ide_1.7.0_amd64.deb", "browser_download_url": srvURL + "/mach-ide_1.7.0_amd64.deb", "size": len(payload)},
					{"name": "mach-ide-1.7.0-macos.zip", "browser_download_url": srvURL + "/mach-ide-1.7.0-macos.zip", "size": 2048},
					{"name": "mach-ide-1.7.0-windows-x64-setup.exe", "browser_download_url": srvURL + "/mach-ide-1.7.0-windows-x64-setup.exe", "size": 4096},
					{"name": "SHA256SUMS.txt", "browser_download_url": srvURL + "/SHA256SUMS.txt", "size": 128},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/mach-ide_1.7.0_amd64.deb":
			_, _ = w.Write(payload)
		case "/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  mach-ide_1.7.0_amd64.deb\n", goodHash)
		case "/BADSUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  mach-ide_1.7.0_amd64.deb\n", badHash)
		case "/evil-redirect":
			http.Redirect(w, r, "https://evil.example.com/malware.deb", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	s := session.New(vfs.NewMemFS())
	defer s.Close()

	// 1. OS-specific asset matching across Linux, macOS, and Windows.
	cases := []struct {
		goos      string
		goarch    string
		wantAsset string
		wantStrat string
	}{
		{"linux", "amd64", "mach-ide_1.7.0_amd64.deb", "deb-pkexec"},
		{"darwin", "arm64", "mach-ide-1.7.0-macos.zip", "macos-app-zip"},
		{"windows", "amd64", "mach-ide-1.7.0-windows-x64-setup.exe", "windows-inno-setup"},
	}
	for _, tc := range cases {
		req, _ := json.Marshal(map[string]any{
			"currentVersion": "1.6.1",
			"endpointUrl":    srv.URL + "/latest",
			"targetOs":       tc.goos,
			"targetArch":     tc.goarch,
		})
		raw, err := s.Dispatch("session.checkUpdate", req)
		if err != nil {
			t.Fatalf("checkUpdate(%s/%s): %v", tc.goos, tc.goarch, err)
		}
		m := raw.(map[string]any)
		if m["assetName"] != tc.wantAsset || m["installStrategy"] != tc.wantStrat || m["canAutoInstall"] != true {
			t.Fatalf("unexpected asset match for %s/%s: %+v", tc.goos, tc.goarch, m)
		}
		if m["checksumsUrl"] != srv.URL+"/SHA256SUMS.txt" {
			t.Fatalf("expected SHA256SUMS.txt URL, got %v", m["checksumsUrl"])
		}
	}

	// 2. Reject install without explicit user approval.
	unapproved, _ := json.Marshal(map[string]any{
		"approved":  false,
		"version":   "1.7.0",
		"assetName": "mach-ide_1.7.0_amd64.deb",
		"assetUrl":  srv.URL + "/mach-ide_1.7.0_amd64.deb",
	})
	if _, err := s.Dispatch("session.installUpdate", unapproved); err == nil {
		t.Fatalf("expected unapproved installUpdate to be rejected")
	}

	// 3. Verified download succeeds and writes asset to staging dir.
	okReq, _ := json.Marshal(map[string]any{
		"approved":     true,
		"version":      "1.7.0",
		"assetName":    "mach-ide_1.7.0_amd64.deb",
		"assetUrl":     srv.URL + "/mach-ide_1.7.0_amd64.deb",
		"checksumsUrl": srv.URL + "/SHA256SUMS.txt",
		"strategy":     "deb-pkexec",
		"downloadOnly": true,
		"wait":         true,
	})
	rawOK, err := s.Dispatch("session.installUpdate", okReq)
	if err != nil {
		t.Fatalf("verified installUpdate failed: %v", err)
	}
	stOK := rawOK.(session.UpdateInstallStatus)
	if stOK.Stage != "completed" || !stOK.ChecksumVerified || stOK.SHA256 != goodHash {
		t.Fatalf("unexpected verified status: %+v", stOK)
	}
	if _, err := os.Stat(stOK.DownloadedPath); err != nil {
		t.Fatalf("expected verified asset on disk at %s: %v", stOK.DownloadedPath, err)
	}

	// 4. Mismatched SHA-256 aborts and removes temp file.
	badSumReq, _ := json.Marshal(map[string]any{
		"approved":     true,
		"version":      "1.7.0-bad",
		"assetName":    "mach-ide_1.7.0_amd64.deb",
		"assetUrl":     srv.URL + "/mach-ide_1.7.0_amd64.deb",
		"checksumsUrl": srv.URL + "/BADSUMS.txt",
		"strategy":     "deb-pkexec",
		"downloadOnly": true,
		"wait":         true,
	})
	rawBad, err := s.Dispatch("session.installUpdate", badSumReq)
	if err != nil {
		t.Fatalf("bad checksum installUpdate dispatch failed: %v", err)
	}
	stBad := rawBad.(session.UpdateInstallStatus)
	if stBad.Stage != "error" || stBad.ChecksumVerified || !strings.Contains(stBad.Error, "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %+v", stBad)
	}

	// 5. Redirect to untrusted host is blocked.
	redirReq, _ := json.Marshal(map[string]any{
		"approved":     true,
		"version":      "1.7.0-redir",
		"assetName":    "mach-ide_1.7.0_amd64.deb",
		"assetUrl":     srv.URL + "/evil-redirect",
		"downloadOnly": true,
		"wait":         true,
	})
	rawRedir, err := s.Dispatch("session.installUpdate", redirReq)
	if err != nil {
		t.Fatalf("redirect installUpdate dispatch failed: %v", err)
	}
	stRedir := rawRedir.(session.UpdateInstallStatus)
	if stRedir.Stage != "error" || !strings.Contains(stRedir.Error, "untrusted host") {
		t.Fatalf("expected untrusted redirect to be blocked, got %+v", stRedir)
	}

	// 6. session.updateStatus returns latest snapshot.
	stRaw, err := s.Dispatch("session.updateStatus", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("session.updateStatus failed: %v", err)
	}
	if stRaw.(session.UpdateInstallStatus).UpdateID == "" {
		t.Fatalf("expected non-empty updateId in updateStatus")
	}
}

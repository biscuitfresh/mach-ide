package session

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"mach.dev/engine/vfs"
)

func TestToolchainsInspectAndPrefsApplyAndGlobalPersist(t *testing.T) {
	cfgDir := t.TempDir()
	toolsDir := t.TempDir()
	t.Setenv("MACH_CONFIG_DIR", cfgDir)
	t.Setenv("MACH_TOOLS_DIR", toolsDir)

	// Create a fake Gradle installation on disk.
	customGradleHome := filepath.Join(t.TempDir(), "gradle-8.11.0")
	binDir := filepath.Join(customGradleHome, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gradleBinName := "gradle"
	if runtime.GOOS == "windows" {
		gradleBinName = "gradle.bat"
	}
	gradleBin := filepath.Join(binDir, gradleBinName)
	if err := os.WriteFile(gradleBin, []byte("#!/bin/sh\necho gradle 8.11.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	s := New(vfs.NewOSFS(t.TempDir()))
	defer s.Close()

	// Save custom GradlePath via prefs.set.
	prefs := DefaultPreferences()
	prefs.GradlePath = customGradleHome
	rawPrefs, err := json.Marshal(prefs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch("prefs.set", rawPrefs); err != nil {
		t.Fatalf("prefs.set failed: %v", err)
	}

	// Inspect toolchains and confirm Gradle resolves as "configured" with version 8.11.0.
	res, err := s.Dispatch("toolchains.inspect", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("toolchains.inspect failed: %v", err)
	}
	m, ok := res.(map[string]any)
	if !ok {
		t.Fatalf("expected map result, got %T", res)
	}
	entries, ok := m["toolchains"].([]ToolchainEntry)
	if !ok || len(entries) != 8 {
		t.Fatalf("expected 8 ToolchainEntry items, got %#v", m["toolchains"])
	}
	var gradleEntry *ToolchainEntry
	for i := range entries {
		if entries[i].ID == "gradle" {
			gradleEntry = &entries[i]
		}
	}
	if gradleEntry == nil || !gradleEntry.Found || gradleEntry.Source != "configured" {
		t.Fatalf("expected configured gradle entry, got %+v", gradleEntry)
	}
	if gradleEntry.ResolvedPath != gradleBin {
		t.Fatalf("resolved gradle path = %q, want %q", gradleEntry.ResolvedPath, gradleBin)
	}

	// A fresh OSFS session should inherit the global toolchains.json automatically.
	s2 := New(vfs.NewOSFS(t.TempDir()))
	defer s2.Close()
	rawGet, err := s2.Dispatch("prefs.get", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("prefs.get failed: %v", err)
	}
	gotPrefs, ok := rawGet.(Preferences)
	if !ok {
		t.Fatalf("expected Preferences, got %T", rawGet)
	}
	if gotPrefs.GradlePath != customGradleHome {
		t.Fatalf("expected global GradlePath %q on fresh session, got %q", customGradleHome, gotPrefs.GradlePath)
	}
}

func TestToolchainsInstallGradleFromArchiveAndValidation(t *testing.T) {
	cfgDir := t.TempDir()
	toolsDir := t.TempDir()
	t.Setenv("MACH_CONFIG_DIR", cfgDir)
	t.Setenv("MACH_TOOLS_DIR", toolsDir)

	// Build a minimal hermetic gradle zip archive.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		body string
	}{
		{"gradle-8.12.1/bin/gradle", "#!/bin/sh\necho Gradle 8.12.1\n"},
		{"gradle-8.12.1/bin/gradle.bat", "@echo Gradle 8.12.1\r\n"},
	} {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes := buf.Bytes()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	s := New(vfs.NewOSFS(t.TempDir()))
	defer s.Close()

	// Invalid tool must fail fast without network access.
	if _, err := s.Dispatch("toolchains.install", json.RawMessage(`{"tool":"bogus"}`)); err == nil {
		t.Fatal("expected error for invalid tool")
	}

	params, _ := json.Marshal(map[string]string{
		"tool":        "gradle",
		"version":     "8.12.1",
		"downloadUrl": srv.URL + "/gradle-8.12.1-bin.zip",
	})
	res, err := s.Dispatch("toolchains.install", params)
	if err != nil {
		t.Fatalf("toolchains.install failed: %v", err)
	}
	m := res.(map[string]any)
	updatedPrefs, ok := m["preferences"].(Preferences)
	if !ok {
		t.Fatalf("expected updated Preferences, got %T", m["preferences"])
	}
	expectedHome := filepath.Join(toolsDir, "gradle-8.12.1")
	if updatedPrefs.GradlePath != expectedHome {
		t.Fatalf("prefs.GradlePath = %q, want %q", updatedPrefs.GradlePath, expectedHome)
	}
}

package langjava

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallGradleAndDiscoveryFromManagedDir(t *testing.T) {
	// Serve a tiny mock Gradle distribution zip over local httptest.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("gradle-8.12.1/bin/gradle")
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	_, _ = f.Write([]byte("#!/bin/sh\necho Gradle 8.12.1\n"))
	_ = zw.Close()
	zipBytes := buf.Bytes()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	toolsDir := t.TempDir()
	res, err := InstallGradle(context.Background(), "8.12.1", toolsDir, srv.URL+"/gradle-8.12.1-bin.zip")
	if err != nil {
		t.Fatalf("InstallGradle failed: %v", err)
	}
	if res.Tool != "gradle" || res.Version != "8.12.1" || res.BinaryPath == "" {
		t.Fatalf("unexpected InstallResult: %+v", res)
	}
	if _, err := os.Stat(res.BinaryPath); err != nil {
		t.Fatalf("expected extracted gradle binary at %s: %v", res.BinaryPath, err)
	}

	// Second install call should short-circuit as alreadyInstalled.
	res2, err := InstallGradle(context.Background(), "8.12.1", toolsDir, srv.URL+"/should-not-redownload.zip")
	if err != nil || !res2.AlreadyHad {
		t.Fatalf("expected AlreadyHad=true on second call, got %+v err=%v", res2, err)
	}

	// FindManagedToolIn should discover the managed gradle automatically.
	home, bin := FindManagedToolIn(toolsDir, "gradle")
	if home == "" || bin != res.BinaryPath {
		t.Fatalf("expected FindManagedToolIn to return %s, got home=%q bin=%q", res.BinaryPath, home, bin)
	}

	// ResolveGradleBinary should pick up managed gradle via MACH_TOOLS_DIR.
	t.Setenv("MACH_TOOLS_DIR", toolsDir)
	workDir := t.TempDir()
	gotBin, isWrapper := ResolveGradleBinary(workDir, ToolchainInfo{GradlePath: home})
	if isWrapper || filepath.Clean(gotBin) != filepath.Clean(res.BinaryPath) {
		t.Fatalf("expected ResolveGradleBinary=%s, got %s (wrapper=%v)", res.BinaryPath, gotBin, isWrapper)
	}
}

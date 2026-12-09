package session

import (
	"archive/tar"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/vfs"
)

func TestTier2ReplaceInFilesWithRegexCaptureAndUndo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/rep\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f1 := filepath.Join(dir, "a.go")
	f2 := filepath.Join(dir, "b.go")
	if err := os.WriteFile(f1, []byte("package rep\n\nfunc old_alpha() int { return old_beta() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("package rep\n\nfunc old_beta() int { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()
	mustDispatch(t, s, "workspace.open", map[string]any{"rootDir": dir})
	openRes := mustDispatch(t, s, "doc.open", map[string]any{"path": f1})
	docID := string(openRes.(map[string]any)["docId"].(doc.DocID))

	// 1. Preview only does not modify files.
	prev := toStreamMap(t, mustDispatch(t, s, "navigate.replaceInFiles", map[string]any{
		"query":       `old_(\w+)`,
		"replacement": `new_$1`,
		"regex":       true,
		"previewOnly": true,
	}))
	if prev["applied"].(bool) {
		t.Fatalf("expected previewOnly to have applied=false")
	}
	if int(prev["fileCount"].(float64)) != 2 || int(prev["replacementCount"].(float64)) != 3 {
		t.Fatalf("unexpected preview counts: %+v", prev)
	}

	// 2. Apply replace across workspace (both open buffer a.go and closed file b.go).
	applied := toStreamMap(t, mustDispatch(t, s, "navigate.replaceInFiles", map[string]any{
		"query":       `old_(\w+)`,
		"replacement": `new_$1`,
		"regex":       true,
	}))
	if !applied["applied"].(bool) || int(applied["fileCount"].(float64)) != 2 {
		t.Fatalf("expected applied=true across 2 files, got %+v", applied)
	}

	b2, _ := os.ReadFile(f2)
	if !strings.Contains(string(b2), "func new_beta()") {
		t.Fatalf("expected b.go updated on disk, got %q", string(b2))
	}

	// Open buffer a.go reflects replacement and supports single-step transactional Undo.
	s.mu.RLock()
	afterA := s.docs[docIDFromStr(docID)].Rope.String()
	s.mu.RUnlock()
	if !strings.Contains(afterA, "func new_alpha() int { return new_beta() }") {
		t.Fatalf("expected regex capture replacement in a.go, got %q", afterA)
	}

	mustDispatch(t, s, "edit.undo", map[string]any{})
	s.mu.RLock()
	undoneA := s.docs[docIDFromStr(docID)].Rope.String()
	s.mu.RUnlock()
	if !strings.Contains(undoneA, "func old_alpha()") {
		t.Fatalf("expected edit.undo to restore old_alpha, got %q", undoneA)
	}
}

func TestTier2FindUsagesGroupsAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/use\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	defFile := filepath.Join(dir, "service.go")
	callerFile := filepath.Join(dir, "handler.go")
	if err := os.WriteFile(defFile, []byte("package use\n\nfunc ComputeInvoice(total int) int { return total }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(callerFile, []byte("package use\n\nfunc Run() int {\n\treturn ComputeInvoice(100)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()
	mustDispatch(t, s, "workspace.open", map[string]any{"rootDir": dir})
	openRes := mustDispatch(t, s, "doc.open", map[string]any{"path": callerFile})
	docID := string(openRes.(map[string]any)["docId"].(doc.DocID))

	// Resolve identifier from caret on `ComputeInvoice` (line 3, col 10, 0-based).
	res := toStreamMap(t, mustDispatch(t, s, "navigate.findUsages", map[string]any{
		"docId": docID,
		"line":  3,
		"col":   10,
	}))
	if res["symbol"] != "ComputeInvoice" {
		t.Fatalf("expected resolved symbol ComputeInvoice, got %+v", res["symbol"])
	}
	if int(res["fileCount"].(float64)) != 2 || int(res["count"].(float64)) != 2 {
		t.Fatalf("expected 2 usages across 2 files, got %+v", res)
	}
}

func TestTier2ToolchainsInspectAndJdtlsOneClickInstall(t *testing.T) {
	// Serve a tiny mock jdtls .tar.gz archive locally so test runs offline & deterministically.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gz := gzip.NewWriter(w)
		tw := tar.NewWriter(gz)
		body := []byte("#!/bin/sh\necho jdtls-mock\n")
		hdr := &tar.Header{
			Name: "bin/jdtls",
			Mode: 0o755,
			Size: int64(len(body)),
		}
		_ = tw.WriteHeader(hdr)
		_, _ = tw.Write(body)
		_ = tw.Close()
		_ = gz.Close()
	}))
	defer srv.Close()

	toolsDir := t.TempDir()
	cfgDir := t.TempDir()
	t.Setenv("MACH_TOOLS_DIR", toolsDir)
	t.Setenv("MACH_CONFIG_DIR", cfgDir)

	dir := t.TempDir()
	s := New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()

	insp := toStreamMap(t, mustDispatch(t, s, "toolchains.inspect", map[string]any{}))
	chains := insp["toolchains"].([]any)
	foundIDs := map[string]bool{}
	for _, c := range chains {
		m := c.(map[string]any)
		foundIDs[m["id"].(string)] = true
	}
	for _, want := range []string{"java", "gradle", "maven", "go", "flutter", "jdtls", "gopls", "dlv"} {
		if !foundIDs[want] {
			t.Fatalf("toolchains.inspect missing expected entry %q (got %v)", want, foundIDs)
		}
	}

	// Install jdtls via local mock URL.
	inst := toStreamMap(t, mustDispatch(t, s, "toolchains.install", map[string]any{
		"tool":        "jdtls",
		"version":     "1.43.0-test",
		"downloadUrl": srv.URL + "/jdtls.tar.gz",
	}))
	installed := inst["installed"].(map[string]any)
	binPath := installed["binaryPath"].(string)
	if !strings.HasSuffix(binPath, filepath.Join("bin", "jdtls")) {
		t.Fatalf("unexpected jdtls binaryPath: %q", binPath)
	}
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("expected installed jdtls binary to exist at %s: %v", binPath, err)
	}
}

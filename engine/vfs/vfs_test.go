package vfs_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"mach.dev/engine/vfs"
)

func TestOSFSAtomicWritePreservesPermissionsAndRecordsHistory(t *testing.T) {
	tmp := t.TempDir()
	histDir := filepath.Join(tmp, ".mach", "history")
	fsys := vfs.NewOSFS(histDir)

	target := filepath.Join(tmp, "script.sh")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho v1\n"), 0o750); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	rec, err := fsys.WriteFileAtomic(target, []byte("#!/bin/sh\necho v2\n"), "edit.save")
	if err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o750 {
		t.Fatalf("permissions = %o, want 0750", info.Mode().Perm())
	}

	// First atomic write onto an existing file captures "baseline" + "edit.save".
	history := fsys.LocalHistory(target)
	if len(history) != 2 {
		t.Fatalf("expected 2 history records (baseline + edit.save), got %+v", history)
	}
	if history[0].Label != "baseline" || history[1].SHA256 != rec.SHA256 {
		t.Fatalf("unexpected history sequence: %+v", history)
	}

	// Restart persistence: a fresh NewOSFS(histDir) reloads manifest.jsonl and reads blobs.
	fsys2 := vfs.NewOSFS(histDir)
	reloaded := fsys2.LocalHistory(target)
	if len(reloaded) != 2 || reloaded[0].SHA256 != history[0].SHA256 || reloaded[1].SHA256 != rec.SHA256 {
		t.Fatalf("reloaded LocalHistory mismatch: %+v", reloaded)
	}
	baseBytes, err := fsys2.ReadHistoryBlob(reloaded[0].SHA256)
	if err != nil || string(baseBytes) != "#!/bin/sh\necho v1\n" {
		t.Fatalf("ReadHistoryBlob(baseline) = %q, err=%v", string(baseBytes), err)
	}
	if _, err := fsys2.ReadHistoryBlob("../../etc/passwd"); err == nil {
		t.Fatalf("expected error on non-hex digest path traversal")
	}
}

func TestGitIgnoreMatchingAndWalkFiles(t *testing.T) {
	tmp := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(".gitignore", "# comments ignored\n*.log\n!important.log\n/rootonly.txt\ngen/\n**/temp/*.tmp\n")
	mustWrite("main.go", "package main\n")
	mustWrite("debug.log", "noise")
	mustWrite("important.log", "keep me")
	mustWrite("rootonly.txt", "ignore at root")
	mustWrite("sub/rootonly.txt", "keep in sub")
	mustWrite("sub/.gitignore", "*.bak\n")
	mustWrite("sub/old.bak", "ignore nested")
	mustWrite("sub/keep.go", "package sub\n")
	mustWrite("gen/generated.go", "ignore dir")
	mustWrite("a/b/temp/cache.tmp", "ignore globstar")

	fsys := vfs.NewOSFS("")
	files, err := fsys.WalkFiles(tmp, 1000)
	if err != nil {
		t.Fatalf("WalkFiles: %v", err)
	}

	var rels []string
	for _, f := range files {
		rel, _ := filepath.Rel(tmp, f)
		rels = append(rels, filepath.ToSlash(rel))
	}

	expectedPresent := []string{".gitignore", "important.log", "main.go", "sub/.gitignore", "sub/keep.go", "sub/rootonly.txt"}
	for _, want := range expectedPresent {
		if !slices.Contains(rels, want) {
			t.Fatalf("expected %q in walked files, got %v", want, rels)
		}
	}
	expectedAbsent := []string{"debug.log", "rootonly.txt", "sub/old.bak", "gen/generated.go", "a/b/temp/cache.tmp"}
	for _, unwant := range expectedAbsent {
		if slices.Contains(rels, unwant) {
			t.Fatalf("did not expect ignored file %q in walked files, got %v", unwant, rels)
		}
	}
}

func TestOSFSWatchWorkspaceFiltersIgnoredAndReceivesChanges(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, ".gitignore"), []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, ".mach", "history"), 0o755); err != nil {
		t.Fatal(err)
	}

	fsys := vfs.NewOSFS(filepath.Join(tmp, ".mach", "history"))
	watcher, err := fsys.WatchWorkspace(tmp)
	if err != nil {
		t.Fatalf("WatchWorkspace: %v", err)
	}
	defer watcher.Close()

	// Write ignored files first; none should arrive.
	if err := os.WriteFile(filepath.Join(tmp, "ignored.log"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".mach", "history", "internal.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create a watched subdirectory and write a Go source file atomically.
	subDir := filepath.Join(tmp, "pkg")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(subDir, "handler.go")
	if _, err := fsys.WriteFileAtomic(targetFile, []byte("package pkg\n"), "test"); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(3 * time.Second)
	sawHandler := false
	for !sawHandler {
		select {
		case ev, ok := <-watcher.Events():
			if !ok {
				t.Fatalf("watcher channel closed unexpectedly")
			}
			if filepath.Base(ev.Path) == "ignored.log" || filepath.Base(ev.Path) == "internal.json" {
				t.Fatalf("received ignored file event: %+v", ev)
			}
			if ev.Path == targetFile {
				sawHandler = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for WatchWorkspace event for %s", targetFile)
		}
	}
}

func TestCrashRecoveryJournalRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	histDir := filepath.Join(tmp, ".mach", "history")
	fsys := vfs.NewOSFS(histDir)

	entry := vfs.RecoveryEntry{
		DocID:    filepath.Join(tmp, "main.go"),
		Path:     filepath.Join(tmp, "main.go"),
		Revision: 7,
		SavedAt:  time.Now().UTC(),
		Content:  "package main\nfunc main() { /* unsaved */ }\n",
	}
	if err := fsys.SaveRecovery(entry); err != nil {
		t.Fatalf("SaveRecovery: %v", err)
	}

	fsysRestarted := vfs.NewOSFS(histDir)
	list, err := fsysRestarted.ListRecovery()
	if err != nil {
		t.Fatalf("ListRecovery: %v", err)
	}
	if len(list) != 1 || list[0].DocID != entry.DocID || list[0].Content != entry.Content {
		t.Fatalf("unexpected recovery list: %+v", list)
	}

	if err := fsysRestarted.ClearRecovery(entry.DocID); err != nil {
		t.Fatalf("ClearRecovery: %v", err)
	}
	afterClear, err := fsysRestarted.ListRecovery()
	if err != nil || len(afterClear) != 0 {
		t.Fatalf("expected empty recovery list after clear, got %+v, err=%v", afterClear, err)
	}
}

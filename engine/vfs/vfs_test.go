package vfs_test

import (
	"os"
	"path/filepath"
	"testing"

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
	if info.Mode().Perm() != 0o750 {
		t.Fatalf("permissions = %o, want 0750", info.Mode().Perm())
	}
	history := fsys.LocalHistory(target)
	if len(history) != 1 || history[0].SHA256 != rec.SHA256 {
		t.Fatalf("unexpected LocalHistory: %+v", history)
	}
	blobPath := filepath.Join(histDir, "blobs", rec.SHA256)
	if _, err := os.Stat(blobPath); err != nil {
		t.Fatalf("expected content-addressed history blob at %s: %v", blobPath, err)
	}
}

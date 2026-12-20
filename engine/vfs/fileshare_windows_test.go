//go:build windows

package vfs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An external process (antivirus, indexer) holding the target open without
// FILE_SHARE_DELETE makes the rename fail with a sharing violation until it
// lets go; WriteFileAtomic must ride that out via the bounded retry.
func TestWriteFileAtomicRetriesWhileTargetHeldByExternalReader(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "main.dart")
	if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(target) // Go's os.Open has no FILE_SHARE_DELETE
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(150*time.Millisecond, func() { _ = held.Close() })

	if _, err := NewOSFS(dir).WriteFileAtomic(target, []byte("new\n"), "test"); err != nil {
		t.Fatalf("expected save to succeed once the external reader released the file: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "new\n" {
		t.Fatalf("unexpected content %q", got)
	}
}

// Our own readers must not block a rename at all.
func TestWriteFileAtomicSucceedsWhileEngineReaderHoldsHandle(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "main.dart")
	if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := openShared(target)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	start := time.Now()
	if _, err := NewOSFS(dir).WriteFileAtomic(target, []byte("new\n"), "test"); err != nil {
		t.Fatalf("save must not be blocked by a FILE_SHARE_DELETE reader: %v", err)
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("save should not have needed to retry, took %v", d)
	}
}

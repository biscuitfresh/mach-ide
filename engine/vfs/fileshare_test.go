package vfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var errFakeBusy = errors.New("fake sharing violation")

func fakeClassify(err error) (bool, bool) { return errors.Is(err, errFakeBusy), false }

func TestRenameWithRetryRecoversFromTransientError(t *testing.T) {
	var calls int
	err := renameWithRetry(func(_, _ string) error {
		calls++
		if calls < 4 {
			return errFakeBusy
		}
		return nil
	}, fakeClassify, "a", "b", time.Second, time.Second)
	if err != nil || calls != 4 {
		t.Fatalf("expected success on 4th attempt, got err=%v calls=%d", err, calls)
	}
}

func TestRenameWithRetryDoesNotRetryOtherErrors(t *testing.T) {
	var calls int
	want := errors.New("boom")
	err := renameWithRetry(func(_, _ string) error { calls++; return want }, fakeClassify, "a", "b", time.Second, time.Second)
	if !errors.Is(err, want) || calls != 1 {
		t.Fatalf("expected single attempt returning boom, got err=%v calls=%d", err, calls)
	}
}

func TestRenameWithRetryGivesUpAfterBudget(t *testing.T) {
	start := time.Now()
	var calls int
	err := renameWithRetry(func(_, _ string) error { calls++; return errFakeBusy }, fakeClassify, "a", "b", 40*time.Millisecond, 40*time.Millisecond)
	if !errors.Is(err, errFakeBusy) {
		t.Fatalf("expected final transient error, got %v", err)
	}
	if calls < 2 || time.Since(start) > 2*time.Second {
		t.Fatalf("expected bounded retries, got calls=%d elapsed=%v", calls, time.Since(start))
	}
}

func TestRenameWithRetryAccessDeniedUsesShorterBudget(t *testing.T) {
	start := time.Now()
	err := renameWithRetry(func(_, _ string) error { return errFakeBusy },
		func(error) (bool, bool) { return true, true }, "a", "b", 10*time.Second, 30*time.Millisecond)
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("access-denied retries should use the short budget; err=%v elapsed=%v", err, time.Since(start))
	}
}

func TestReadFileSharedMatchesOSReadFile(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []int{0, 1, 511, 512, 513, 100000} {
		p := filepath.Join(dir, fmt.Sprintf("f%d.txt", n))
		want := []byte(strings.Repeat("x", n))
		if err := os.WriteFile(p, want, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := readFileShared(p)
		if err != nil || string(got) != string(want) {
			t.Fatalf("size %d: err=%v len(got)=%d", n, err, len(got))
		}
	}
	if _, err := readFileShared(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected ErrNotExist, got %v", err)
	}
}

// Reproduces the CI failure: while saves are rename-replacing a file, another
// goroutine keeps reading it through the engine VFS (as the watcher reconcile
// and workspace indexer do). Before the fix this failed intermittently on
// Windows with ERROR_SHARING_VIOLATION.
func TestWriteFileAtomicWhileConcurrentlyReading(t *testing.T) {
	dir := t.TempDir()
	fsys := NewOSFS(dir)
	target := filepath.Join(dir, "main.dart")
	if err := os.WriteFile(target, []byte("v0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stop atomic.Bool
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				_, _ = fsys.ReadFile(target, 1<<20)
			}
		}()
	}
	defer func() { stop.Store(true); wg.Wait() }()

	for i := 1; i <= 200; i++ {
		if _, err := fsys.WriteFileAtomic(target, []byte(fmt.Sprintf("v%d\n", i)), "test"); err != nil {
			t.Fatalf("save %d failed while file was being read: %v", i, err)
		}
	}
}

func TestWalkFilesAndListTreeSkipAtomicTempFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"keep.go", ".mach-atomic-12345"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fsys := NewOSFS(dir)
	files, err := fsys.WalkFiles(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), ".mach-atomic-") {
			t.Fatalf("WalkFiles returned atomic temp file %s", f)
		}
	}
	if len(files) != 1 {
		t.Fatalf("expected only keep.go, got %v", files)
	}
	tree, err := fsys.ListTree(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tree {
		if strings.HasPrefix(filepath.Base(e.Path), ".mach-atomic-") {
			t.Fatalf("ListTree returned atomic temp file %s", e.Path)
		}
	}
}

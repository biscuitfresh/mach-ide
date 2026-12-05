package session

import (
	"sync"
	"testing"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/text"
	"mach.dev/engine/vfs"
)

// countingFS wraps MemFS and counts SaveRecovery calls.
type countingFS struct {
	*vfs.MemFS
	mu    sync.Mutex
	saves int
}

func (c *countingFS) SaveRecovery(e vfs.RecoveryEntry) error {
	c.mu.Lock()
	c.saves++
	c.mu.Unlock()
	return c.MemFS.SaveRecovery(e)
}

func (c *countingFS) saveCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.saves
}

func recoverySnap(t *testing.T, id string, rev uint64, content string) doc.BufferSnapshot {
	t.Helper()
	rp, err := text.NewRope(content)
	if err != nil {
		t.Fatal(err)
	}
	return doc.BufferSnapshot{ID: doc.DocID(id), Path: id, Revision: rev, Rope: rp}
}

func recoveryEntries(t *testing.T, fsys vfs.FS) map[string]vfs.RecoveryEntry {
	t.Helper()
	list, err := fsys.ListRecovery()
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]vfs.RecoveryEntry, len(list))
	for _, e := range list {
		out[e.DocID] = e
	}
	return out
}

func TestRecoveryWriterCoalescesBurstIntoOneWrite(t *testing.T) {
	fsys := &countingFS{MemFS: vfs.NewMemFS()}
	w := newRecoveryWriter(fsys, time.Hour) // never fires on its own in this test
	for i := 1; i <= 50; i++ {
		w.schedule(recoverySnap(t, "/a.go", uint64(i), string(make([]byte, i))))
	}
	if got := fsys.saveCount(); got != 0 {
		t.Fatalf("edits must not write synchronously, got %d writes", got)
	}
	w.flushAll()
	if got := fsys.saveCount(); got != 1 {
		t.Fatalf("expected one coalesced write, got %d", got)
	}
	if e := recoveryEntries(t, fsys)["/a.go"]; e.Revision != 50 || len(e.Content) != 50 {
		t.Fatalf("expected newest revision 50, got rev=%d len=%d", e.Revision, len(e.Content))
	}
}

func TestRecoveryWriterTimerFlushes(t *testing.T) {
	fsys := vfs.NewMemFS()
	w := newRecoveryWriter(fsys, 10*time.Millisecond)
	w.schedule(recoverySnap(t, "/a.go", 1, "x"))
	deadline := time.Now().Add(2 * time.Second)
	for len(recoveryEntries(t, fsys)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("debounce timer never wrote the recovery entry")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRecoveryWriterClearDropsPendingWrite(t *testing.T) {
	fsys := vfs.NewMemFS()
	w := newRecoveryWriter(fsys, time.Hour)
	w.schedule(recoverySnap(t, "/a.go", 1, "x"))
	w.schedule(recoverySnap(t, "/b.go", 1, "y"))
	if err := w.clear("/a.go"); err != nil {
		t.Fatal(err)
	}
	w.flushAll()
	got := recoveryEntries(t, fsys)
	if _, ok := got["/a.go"]; ok {
		t.Fatal("a pending write must not resurrect an entry cleared by save")
	}
	if _, ok := got["/b.go"]; !ok {
		t.Fatal("other documents' pending writes must survive a clear")
	}
}

func TestRecoveryWriterListAndCloseFlush(t *testing.T) {
	fsys := vfs.NewMemFS()
	w := newRecoveryWriter(fsys, time.Hour)
	w.schedule(recoverySnap(t, "/a.go", 1, "x"))
	list, err := w.list()
	if err != nil || len(list) != 1 {
		t.Fatalf("list must flush pending writes first, got %+v err=%v", list, err)
	}
	w.schedule(recoverySnap(t, "/a.go", 2, "xy"))
	w.close()
	if e := recoveryEntries(t, fsys)["/a.go"]; e.Revision != 2 {
		t.Fatalf("close must flush pending writes, got rev %d", e.Revision)
	}
	// After close, writes are synchronous so nothing is lost at shutdown.
	w.schedule(recoverySnap(t, "/a.go", 3, "xyz"))
	if e := recoveryEntries(t, fsys)["/a.go"]; e.Revision != 3 {
		t.Fatalf("schedule after close must write synchronously, got rev %d", e.Revision)
	}
}

func TestDocInsertDebouncesRecoveryAndSaveClearsIt(t *testing.T) {
	fsys := &countingFS{MemFS: vfs.NewMemFS()}
	if _, err := fsys.MemFS.WriteFileAtomic("/w/a.txt", []byte("hello\n"), "seed"); err != nil {
		t.Fatal(err)
	}
	s := New(fsys)
	s.recovery.delay = time.Hour
	if _, err := s.Dispatch("doc.open", []byte(`{"path":"/w/a.txt"}`)); err != nil {
		t.Fatalf("doc.open: %v", err)
	}
	for i := 0; i < 20; i++ {
		if _, err := s.Dispatch("doc.insert", []byte(`{"docId":"/w/a.txt","offset":0,"text":"x"}`)); err != nil {
			t.Fatalf("doc.insert: %v", err)
		}
	}
	if got := fsys.saveCount(); got != 0 {
		t.Fatalf("doc.insert must not write recovery synchronously, got %d writes", got)
	}
	if _, err := s.Dispatch("doc.save", []byte(`{"docId":"/w/a.txt","skipFormat":true}`)); err != nil {
		t.Fatalf("doc.save: %v", err)
	}
	s.Close()
	if got := recoveryEntries(t, fsys); len(got) != 0 {
		t.Fatalf("save must drop pending recovery writes, got %+v", got)
	}
}

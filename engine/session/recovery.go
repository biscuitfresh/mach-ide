package session

import (
	"sync"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/vfs"
)

// recoveryDebounce is how long the crash-recovery journal waits after the
// last edit to a document before writing it. A crash can lose at most this
// much typing; in exchange, keystrokes no longer pay for materializing the
// whole buffer and a synchronous temp-file write + rename (issue #1).
const recoveryDebounce = 500 * time.Millisecond

// recoveryWriter coalesces crash-recovery journal writes per document.
//
// Edits call schedule with the newest immutable snapshot; only the latest
// snapshot per document is kept, and a single timer writes all pending
// documents once the debounce window elapses. flush/flushAll write pending
// snapshots immediately (used before listing, on dirty close, and on
// Session.Close) and clear drops a pending write before removing the journal
// entry (used on save), so a stale debounced write can never resurrect an
// entry that a save just cleared.
type recoveryWriter struct {
	fsys  vfs.FS
	delay time.Duration

	// writeMu serializes every journal mutation (save/clear) so a debounced
	// write and a clear can never interleave.
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[doc.DocID]pendingRecovery
	timer   *time.Timer
	closed  bool
}

type pendingRecovery struct {
	snap    doc.BufferSnapshot
	content *string // optional pre-rendered content, avoids a second Rope.String()
	at      time.Time
}

func newRecoveryWriter(fsys vfs.FS, delay time.Duration) *recoveryWriter {
	return &recoveryWriter{fsys: fsys, delay: delay, pending: make(map[doc.DocID]pendingRecovery)}
}

// schedule records snap as the newest unsaved state of its document and arms
// the debounce timer. A non-positive delay or a closed writer writes
// synchronously.
func (w *recoveryWriter) schedule(snap doc.BufferSnapshot) {
	w.scheduleEntry(pendingRecovery{snap: snap, at: time.Now().UTC()})
}

// scheduleContent is schedule for callers that already rendered the full text.
func (w *recoveryWriter) scheduleContent(snap doc.BufferSnapshot, content string) {
	w.scheduleEntry(pendingRecovery{snap: snap, content: &content, at: time.Now().UTC()})
}

func (w *recoveryWriter) scheduleEntry(p pendingRecovery) {
	w.mu.Lock()
	if w.closed || w.delay <= 0 {
		w.mu.Unlock()
		w.writeMu.Lock()
		w.write(p)
		w.writeMu.Unlock()
		return
	}
	w.pending[p.snap.ID] = p
	if w.timer == nil {
		w.timer = time.AfterFunc(w.delay, w.flushAll)
	}
	w.mu.Unlock()
}

// flushAll writes every pending snapshot now.
func (w *recoveryWriter) flushAll() {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	batch := w.pending
	w.pending = make(map[doc.DocID]pendingRecovery)
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	for _, p := range batch {
		w.write(p)
	}
}

// flush writes the pending snapshot for id, if any, now.
func (w *recoveryWriter) flush(id doc.DocID) {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	p, ok := w.pending[id]
	delete(w.pending, id)
	w.mu.Unlock()
	if ok {
		w.write(p)
	}
}

// clear drops any pending write for id and removes its journal entry.
func (w *recoveryWriter) clear(id string) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	delete(w.pending, doc.DocID(id))
	w.mu.Unlock()
	return w.fsys.ClearRecovery(id)
}

// list flushes pending writes so callers see the newest journal, then lists it.
func (w *recoveryWriter) list() ([]vfs.RecoveryEntry, error) {
	w.flushAll()
	return w.fsys.ListRecovery()
}

// close flushes pending writes and makes later schedules synchronous.
func (w *recoveryWriter) close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	w.flushAll()
}

// write must be called with writeMu held.
func (w *recoveryWriter) write(p pendingRecovery) {
	var content string
	if p.content != nil {
		content = *p.content
	} else {
		content = p.snap.Rope.String()
	}
	_ = w.fsys.SaveRecovery(vfs.RecoveryEntry{
		DocID:    string(p.snap.ID),
		Path:     p.snap.Path,
		Revision: p.snap.Revision,
		SavedAt:  p.at,
		Content:  content,
	})
}

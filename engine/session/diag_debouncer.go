package session

import (
	"sync"
	"time"

	"mach.dev/engine/doc"
)

// fallbackDiagDebounce coalesces in-process `go/parser` syntax checks off the
// keystroke critical path when `gopls` is not attached. Because the editor UI
// suppresses diagnostics on the actively edited line for 650 ms while typing,
// running `go/parser.ParseFile` synchronously on every character wasted CPU
// and full-buffer Rope.String() allocations without showing anything.
const fallbackDiagDebounce = 200 * time.Millisecond

type diagDebouncer struct {
	runFn func(doc.BufferSnapshot)
	delay time.Duration

	mu      sync.Mutex
	pending map[doc.DocID]doc.BufferSnapshot
	timer   *time.Timer
	closed  bool
}

func newDiagDebouncer(delay time.Duration, runFn func(doc.BufferSnapshot)) *diagDebouncer {
	return &diagDebouncer{
		runFn:   runFn,
		delay:   delay,
		pending: make(map[doc.DocID]doc.BufferSnapshot),
	}
}

func (d *diagDebouncer) schedule(snap doc.BufferSnapshot) {
	if d == nil || d.runFn == nil {
		return
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	if d.delay <= 0 {
		d.mu.Unlock()
		d.runFn(snap)
		return
	}
	d.pending[snap.ID] = snap
	if d.timer == nil {
		d.timer = time.AfterFunc(d.delay, d.flushAll)
	} else {
		d.timer.Reset(d.delay)
	}
	d.mu.Unlock()
}

func (d *diagDebouncer) flushAll() {
	if d == nil || d.runFn == nil {
		return
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	batch := d.pending
	d.pending = make(map[doc.DocID]doc.BufferSnapshot)
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.mu.Unlock()

	for _, snap := range batch {
		d.runFn(snap)
	}
}

func (d *diagDebouncer) clear(id doc.DocID) {
	if d == nil {
		return
	}
	d.mu.Lock()
	delete(d.pending, id)
	d.mu.Unlock()
}

func (d *diagDebouncer) clearAll() {
	if d == nil {
		return
	}
	d.mu.Lock()
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	clear(d.pending)
	d.mu.Unlock()
}

func (d *diagDebouncer) close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.closed = true
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	clear(d.pending)
	d.mu.Unlock()
}

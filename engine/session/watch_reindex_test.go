package session

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A burst of watcher events must never run workspace reindexes concurrently, and
// must collapse into far fewer runs than events.
func TestCoalescerRunsOneAtATimeAndCollapsesBursts(t *testing.T) {
	var c coalescer
	var active, maxActive, runs atomic.Int32
	fn := func() {
		n := active.Add(1)
		for {
			m := maxActive.Load()
			if n <= m || maxActive.CompareAndSwap(m, n) {
				break
			}
		}
		runs.Add(1)
		time.Sleep(2 * time.Millisecond)
		active.Add(-1)
	}

	const events = 500
	var wg sync.WaitGroup
	for i := 0; i < events; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.trigger(fn) }()
	}
	wg.Wait()
	waitCoalescerIdle(t, &c)

	if maxActive.Load() != 1 {
		t.Fatalf("expected at most one concurrent run, saw %d", maxActive.Load())
	}
	if r := runs.Load(); r < 1 || r >= events/2 {
		t.Fatalf("expected a burst of %d triggers to collapse into a few runs, got %d", events, r)
	}
}

// A trigger that arrives while a run is in progress must cause one more run, so the
// index always reflects changes made after the previous run started.
func TestCoalescerRerunsForTriggerDuringRun(t *testing.T) {
	var c coalescer
	started := make(chan struct{})
	release := make(chan struct{})
	var runs atomic.Int32
	fn := func() {
		if runs.Add(1) == 1 {
			close(started)
			<-release
		}
	}

	c.trigger(fn)
	<-started
	c.trigger(fn)
	c.trigger(fn)
	close(release)
	waitCoalescerIdle(t, &c)

	if r := runs.Load(); r != 2 {
		t.Fatalf("expected exactly one follow-up run, got %d runs", r)
	}
}

func waitCoalescerIdle(t *testing.T, c *coalescer) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		idle := !c.running && !c.pending
		c.mu.Unlock()
		if idle {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("coalescer did not go idle")
}

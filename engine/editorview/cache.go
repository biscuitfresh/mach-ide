package editorview

import (
	"sync"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
	"mach.dev/engine/langjava"
	"mach.dev/engine/syntax"
	"mach.dev/engine/text"
)

// maxCacheDocs bounds how many documents a Cache remembers.
const maxCacheDocs = 64

// gutterRefreshDelay coalesces background gutter re-inspections while typing.
const gutterRefreshDelay = 200 * time.Millisecond

// Cache memoizes per-document viewport inputs that are expensive to derive
// from a whole buffer but do not change while the buffer does not:
//
//   - run/test/widget gutter targets, which need a full-buffer parse
//     (langgo.InspectSource / langflutter.InspectDartSource), and
//   - the list of foldable CST nodes, which needs a walk over every node.
//
// Entries are keyed by content identity, never by Revision alone: undo can
// rewind a document to an older revision and the next edit then reuses a
// revision number for different text. Gutter entries are keyed by the
// immutable Rope itself (text.Rope.SameAs) plus path and language; fold
// entries by the immutable *syntax.Tree. A nil *Cache disables caching.
// A Cache is safe for concurrent use.
type Cache struct {
	mu            sync.Mutex
	gutters       map[doc.DocID]gutterCacheEntry
	folds         map[doc.DocID]foldCacheEntry
	pendingGutter map[doc.DocID]doc.BufferSnapshot
	gutterTimer   *time.Timer
	closed        bool
}

// NewCache returns an empty Cache.
func NewCache() *Cache {
	return &Cache{
		gutters:       make(map[doc.DocID]gutterCacheEntry),
		folds:         make(map[doc.DocID]foldCacheEntry),
		pendingGutter: make(map[doc.DocID]doc.BufferSnapshot),
	}
}

// Close stops any pending background gutter refresh timers cleanly.
func (c *Cache) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	if c.gutterTimer != nil {
		c.gutterTimer.Stop()
		c.gutterTimer = nil
	}
	clear(c.pendingGutter)
	c.mu.Unlock()
}

// Forget drops everything cached for id (call when a document closes).
func (c *Cache) Forget(id doc.DocID) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.gutters, id)
	delete(c.folds, id)
	delete(c.pendingGutter, id)
	c.mu.Unlock()
}

type gutterCacheEntry struct {
	rope    text.Rope
	path    string
	lang    doc.LanguageID
	targets map[int]gutterEntry // keyed by 1-based line, whole document
}

type foldCacheEntry struct {
	tree  *syntax.Tree
	nodes []foldCandidate
}

// foldCandidate is a named, foldable CST node's byte span.
type foldCandidate struct{ start, end uint32 }

func (c *Cache) gutterFor(snap doc.BufferSnapshot) map[int]gutterEntry {
	return c.gutterForMode(snap, false)
}

func (c *Cache) gutterForMode(snap doc.BufferSnapshot, allowStale bool) map[int]gutterEntry {
	if c == nil {
		return buildGutterTargets(snap)
	}
	c.mu.Lock()
	e, ok := c.gutters[snap.ID]
	if ok && e.rope.SameAs(snap.Rope) && e.path == snap.Path && e.lang == snap.Language {
		c.mu.Unlock()
		return e.targets
	}
	if allowStale && ok && e.path == snap.Path && e.lang == snap.Language && !c.closed {
		c.pendingGutter[snap.ID] = snap
		if c.gutterTimer == nil {
			c.gutterTimer = time.AfterFunc(gutterRefreshDelay, c.flushPendingGutters)
		} else {
			c.gutterTimer.Reset(gutterRefreshDelay)
		}
		targets := e.targets
		c.mu.Unlock()
		return targets
	}
	c.mu.Unlock()

	targets := buildGutterTargets(snap)
	c.storeGutter(snap, targets)
	return targets
}

func (c *Cache) storeGutter(snap doc.BufferSnapshot, targets map[int]gutterEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if _, exists := c.gutters[snap.ID]; !exists && len(c.gutters) >= maxCacheDocs {
		for k := range c.gutters { // evict an arbitrary entry to stay bounded
			delete(c.gutters, k)
			break
		}
	}
	c.gutters[snap.ID] = gutterCacheEntry{rope: snap.Rope, path: snap.Path, lang: snap.Language, targets: targets}
}

func (c *Cache) flushPendingGutters() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	batch := c.pendingGutter
	c.pendingGutter = make(map[doc.DocID]doc.BufferSnapshot)
	c.gutterTimer = nil
	c.mu.Unlock()

	for _, snap := range batch {
		targets := buildGutterTargets(snap)
		c.mu.Lock()
		// Only publish if no newer edit queued a newer snapshot for this doc.
		if !c.closed {
			if _, superseded := c.pendingGutter[snap.ID]; !superseded {
				if _, exists := c.gutters[snap.ID]; !exists && len(c.gutters) >= maxCacheDocs {
					for k := range c.gutters {
						delete(c.gutters, k)
						break
					}
				}
				c.gutters[snap.ID] = gutterCacheEntry{rope: snap.Rope, path: snap.Path, lang: snap.Language, targets: targets}
			}
		}
		c.mu.Unlock()
	}
}

func (c *Cache) foldCandidatesFor(id doc.DocID, tree *syntax.Tree) []foldCandidate {
	if c == nil {
		return collectFoldCandidates(tree)
	}
	c.mu.Lock()
	e, ok := c.folds[id]
	c.mu.Unlock()
	if ok && e.tree == tree {
		return e.nodes
	}
	nodes := collectFoldCandidates(tree)
	c.mu.Lock()
	if _, exists := c.folds[id]; !exists && len(c.folds) >= maxCacheDocs {
		for k := range c.folds {
			delete(c.folds, k)
			break
		}
	}
	c.folds[id] = foldCacheEntry{tree: tree, nodes: nodes}
	c.mu.Unlock()
	return nodes
}

// collectFoldCandidates lists every named foldable node of tree in arena
// order, using a per-kind table instead of a string switch per node.
func collectFoldCandidates(tree *syntax.Tree) []foldCandidate {
	if tree == nil || tree.Root() == 0 {
		return nil
	}
	foldable := make([]bool, len(tree.KindNames))
	any := false
	for i, name := range tree.KindNames {
		foldable[i] = isFoldableKind(name)
		any = any || foldable[i]
	}
	if !any {
		return nil
	}
	var out []foldCandidate
	for id := syntax.NodeID(1); int(id) < len(tree.Nodes); id++ {
		n := &tree.Nodes[id]
		if !n.Named || int(n.KindID) >= len(foldable) || !foldable[n.KindID] {
			continue
		}
		out = append(out, foldCandidate{start: n.StartByte, end: n.EndByte})
	}
	return out
}

// buildGutterTargets inspects the whole buffer once and returns every gutter
// entry keyed by 1-based line. Callers index by line, so the viewport filter
// is applied by lookup rather than by rebuilding.
func buildGutterTargets(snap doc.BufferSnapshot) map[int]gutterEntry {
	out := make(map[int]gutterEntry)
	if snap.Rope.ByteLen() > 256<<10 {
		return out
	}
	switch snap.Language {
	case doc.LangGo:
		targets, _, _ := langgo.InspectSource(snap.Path, snap.Rope.String())
		for _, t := range targets {
			kind := GutterRunTest
			switch t.Kind {
			case langgo.TargetMain:
				kind = GutterRunMain
			case langgo.TargetBenchmark:
				kind = GutterRunBenchmark
			}
			out[t.Line] = gutterEntry{icon: kind, name: t.Name}
		}
	case doc.LangDart:
		targets, _ := langflutter.InspectDartSource(snap.Path, snap.Rope.String())
		for _, t := range targets {
			kind := GutterRunTest
			switch t.Kind {
			case langflutter.TargetDartMain:
				kind = GutterRunMain
			case langflutter.TargetWidget:
				kind = GutterFlutterWidget
			}
			out[t.Line] = gutterEntry{icon: kind, name: t.Name}
		}
	case doc.LangJava:
		targets := langjava.InspectFile([]byte(snap.Rope.String()))
		for _, t := range targets {
			kind := GutterRunTest
			if t.Kind == langjava.TargetMain {
				kind = GutterRunMain
			}
			out[t.Line] = gutterEntry{icon: kind, name: t.FQN}
		}
	}
	return out
}

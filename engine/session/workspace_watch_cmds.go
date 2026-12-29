package session

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/text"
	"mach.dev/engine/vfs"
)

type workspaceWatchDelta struct {
	Version      uint64
	TreeChanged  bool
	GitChanged   bool
	ChangedFiles []string
	DeletedFiles []string
	ReloadedDocs []string
	ConflictDocs []string
}

const maxWatchDeltas = 128

func (s *Session) stopWorkspaceWatcher() {
	s.watchMu.Lock()
	w := s.watcher
	stopCh := s.watcherStop
	s.watcher = nil
	s.watcherStop = nil
	s.watchMu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if w != nil {
		_ = w.Close()
	}
}

func (s *Session) startWorkspaceWatcher(rootDir string) {
	s.stopWorkspaceWatcher()
	cleanRoot := strings.TrimSpace(rootDir)
	if cleanRoot == "" || s.fsys == nil {
		return
	}
	w, err := s.fsys.WatchWorkspace(cleanRoot)
	if err != nil || w == nil {
		return
	}
	stopCh := make(chan struct{})
	s.watchMu.Lock()
	s.watcher = w
	s.watcherStop = stopCh
	s.watchMu.Unlock()

	go func() {
		for {
			select {
			case <-stopCh:
				return
			case ev, ok := <-w.Events():
				if !ok {
					return
				}
				s.handleExternalFileEvent(ev)
			}
		}
	}()
}

func (s *Session) recordWatchDelta(delta workspaceWatchDelta) {
	if !delta.TreeChanged && !delta.GitChanged &&
		len(delta.ChangedFiles) == 0 && len(delta.DeletedFiles) == 0 &&
		len(delta.ReloadedDocs) == 0 && len(delta.ConflictDocs) == 0 {
		return
	}
	s.watchMu.Lock()
	s.watchVersion++
	delta.Version = s.watchVersion
	s.watchEvents = append(s.watchEvents, delta)
	if len(s.watchEvents) > maxWatchDeltas {
		s.watchEvents = append([]workspaceWatchDelta(nil), s.watchEvents[len(s.watchEvents)-maxWatchDeltas:]...)
	}
	s.watchMu.Unlock()
}

func isIgnoredWatchPath(p string) bool {
	slash := filepath.ToSlash(filepath.Clean(p))
	return strings.Contains(slash, "/.mach/") ||
		strings.HasSuffix(slash, "/.mach") ||
		strings.Contains(slash, "/.git/objects/") ||
		strings.Contains(slash, "/.git/logs/")
}

func (s *Session) handleExternalFileEvent(ev vfs.FileEvent) {
	if strings.TrimSpace(ev.Path) == "" || isIgnoredWatchPath(ev.Path) {
		return
	}
	cleanPath := filepath.Clean(ev.Path)
	delta := workspaceWatchDelta{
		TreeChanged: ev.Kind == vfs.EventCreate || ev.Kind == vfs.EventRemove || ev.Kind == vfs.EventRename,
		GitChanged:  true,
	}
	if ev.Kind == vfs.EventRemove {
		delta.DeletedFiles = []string{cleanPath}
	} else {
		delta.ChangedFiles = []string{cleanPath}
	}

	vfs.Diagf("DIAG watch event %v %s", ev.Kind, filepath.Base(cleanPath))
	reloaded, conflict := s.reconcileOpenDocFromDisk(cleanPath)
	if reloaded != "" {
		delta.ReloadedDocs = []string{reloaded}
	}
	if conflict != "" {
		delta.ConflictDocs = []string{conflict}
	}

	// Keep StubIndex fresh when external tools (e.g. Claude Code, git) create or edit source files.
	// Every save emits one or more events; coalesce them so at most one workspace reindex
	// runs at a time instead of one per event.
	s.watchReindex.trigger(s.reindexWorkspaceForWatch)

	s.recordWatchDelta(delta)
}

// reindexWorkspaceForWatch refreshes the StubIndex of the current workspace. It reads
// the workspace and index at run time, so a coalesced run always sees the latest ones.
func (s *Session) reindexWorkspaceForWatch() {
	s.mu.RLock()
	rootDir := s.workspace.RootDir
	idx := s.stubIndex
	s.mu.RUnlock()
	if rootDir != "" && idx != nil {
		t0 := time.Now()
		_, _ = idx.IndexWorkspace(s.fsys, rootDir, nil)
		vfs.Diagf("DIAG reindex=%v", time.Since(t0))
	}
}

// coalescer runs a function on a background goroutine, at most one run at a time.
// Triggers that arrive while a run is in progress collapse into exactly one follow-up
// run, so work requested after a run started is never lost.
type coalescer struct {
	mu      sync.Mutex
	running bool
	pending bool
}

func (c *coalescer) trigger(fn func()) {
	c.mu.Lock()
	c.pending = true
	if c.running {
		c.mu.Unlock()
		return
	}
	c.running = true
	c.mu.Unlock()
	go c.loop(fn)
}

func (c *coalescer) loop(fn func()) {
	for {
		c.mu.Lock()
		if !c.pending {
			c.running = false
			c.mu.Unlock()
			return
		}
		c.pending = false
		c.mu.Unlock()
		fn()
	}
}

func clampSelectionsForRope(sels []doc.Selection, rp text.Rope) []doc.Selection {
	maxOff := rp.ByteLen()
	if len(sels) == 0 {
		return []doc.Selection{{AnchorOffset: 0, HeadOffset: 0}}
	}
	out := make([]doc.Selection, len(sels))
	for i, sel := range sels {
		a := sel.AnchorOffset
		h := sel.HeadOffset
		if a < 0 {
			a = 0
		}
		if a > maxOff {
			a = maxOff
		}
		if h < 0 {
			h = 0
		}
		if h > maxOff {
			h = maxOff
		}
		out[i] = doc.Selection{AnchorOffset: a, HeadOffset: h}
	}
	return out
}

func (s *Session) setDocDiskBaseline(id doc.DocID, data []byte) {
	sum := sha256.Sum256(data)
	s.watchMu.Lock()
	if s.watchDiskHashes == nil {
		s.watchDiskHashes = make(map[doc.DocID][32]byte)
	}
	s.watchDiskHashes[id] = sum
	delete(s.watchConflicts, id)
	s.watchMu.Unlock()
}

func (s *Session) getDocDiskBaseline(id doc.DocID) ([32]byte, bool) {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	h, ok := s.watchDiskHashes[id]
	return h, ok
}

func (s *Session) restoreDocDiskBaseline(id doc.DocID, h [32]byte, had bool) {
	s.watchMu.Lock()
	if had {
		if s.watchDiskHashes == nil {
			s.watchDiskHashes = make(map[doc.DocID][32]byte)
		}
		s.watchDiskHashes[id] = h
	} else {
		delete(s.watchDiskHashes, id)
	}
	s.watchMu.Unlock()
}

func (s *Session) clearDocDiskBaseline(id doc.DocID) {
	s.watchMu.Lock()
	delete(s.watchDiskHashes, id)
	delete(s.watchConflicts, id)
	s.watchMu.Unlock()
}

func (s *Session) moveDocDiskBaseline(oldID, newID doc.DocID) {
	s.watchMu.Lock()
	if h, ok := s.watchDiskHashes[oldID]; ok {
		delete(s.watchDiskHashes, oldID)
		if s.watchDiskHashes == nil {
			s.watchDiskHashes = make(map[doc.DocID][32]byte)
		}
		s.watchDiskHashes[newID] = h
	}
	if c, ok := s.watchConflicts[oldID]; ok {
		delete(s.watchConflicts, oldID)
		if s.watchConflicts == nil {
			s.watchConflicts = make(map[doc.DocID]string)
		}
		s.watchConflicts[newID] = c
	}
	s.watchMu.Unlock()
}

func (s *Session) setDocDiskBaselineByPath(path string, data []byte) {
	cleanPath := filepath.Clean(path)
	s.mu.RLock()
	var ids []doc.DocID
	for id, d := range s.docs {
		if filepath.Clean(d.Path) == cleanPath {
			ids = append(ids, id)
		}
	}
	s.mu.RUnlock()
	for _, id := range ids {
		s.setDocDiskBaseline(id, data)
	}
}

func (s *Session) hasWatchConflict(id doc.DocID) bool {
	s.watchMu.Lock()
	_, ok := s.watchConflicts[id]
	s.watchMu.Unlock()
	return ok
}

// reconcileOpenDocFromDisk checks whether an open document matching cleanPath
// changed externally on disk compared to the last opened/saved/reloaded
// baseline. Local typing edits never trigger a conflict unless the on-disk
// file itself changed. Clean docs reload automatically; dirty docs report a conflict.
func (s *Session) reconcileOpenDocFromDisk(cleanPath string) (reloadedID string, conflictID string) {
	s.mu.RLock()
	var matchID doc.DocID
	var snap doc.BufferSnapshot
	found := false
	for id, d := range s.docs {
		if filepath.Clean(d.Path) == cleanPath {
			matchID = id
			snap = d
			found = true
			break
		}
	}
	s.mu.RUnlock()
	if !found {
		return "", ""
	}
	diskBytes, err := s.fsys.ReadFile(cleanPath, 32<<20)
	if err != nil {
		return "", ""
	}
	diskHash := sha256.Sum256(diskBytes)

	s.watchMu.Lock()
	baselineHash, hasBaseline := s.watchDiskHashes[matchID]
	if !hasBaseline {
		if !snap.Dirty {
			baselineHash = sha256.Sum256([]byte(snap.Rope.String()))
		} else {
			baselineHash = diskHash
		}
		if s.watchDiskHashes == nil {
			s.watchDiskHashes = make(map[doc.DocID][32]byte)
		}
		s.watchDiskHashes[matchID] = baselineHash
	}
	s.watchMu.Unlock()

	if diskHash == baselineHash {
		s.watchMu.Lock()
		delete(s.watchConflicts, matchID)
		s.watchMu.Unlock()
		return "", ""
	}

	diskStr := string(diskBytes)
	if diskStr == snap.Rope.String() {
		s.setDocDiskBaseline(matchID, diskBytes)
		return "", ""
	}
	if snap.Dirty {
		s.watchMu.Lock()
		// Re-check baseline under watchMu: if a concurrent doc.save / doc.reload
		// already advanced the baseline while we were reading disk, this read is stale.
		if curBase, ok := s.watchDiskHashes[matchID]; !ok || curBase != baselineHash {
			s.watchMu.Unlock()
			return "", ""
		}
		if s.watchConflicts == nil {
			s.watchConflicts = make(map[doc.DocID]string)
		}
		if s.watchConflicts[matchID] == diskStr {
			s.watchMu.Unlock()
			return "", ""
		}
		s.watchConflicts[matchID] = diskStr
		s.watchMu.Unlock()
		return "", string(matchID)
	}
	s.watchMu.Lock()
	delete(s.watchConflicts, matchID)
	s.watchMu.Unlock()

	nextRope, err := text.NewRopeFromBytes(diskBytes)
	if err != nil {
		return "", ""
	}
	var updated doc.BufferSnapshot
	reloaded := false
	s.mu.Lock()
	if cur, ok := s.docs[matchID]; ok && !cur.Dirty && cur.Rope.String() != diskStr {
		cur.Rope = nextRope
		cur.Revision++
		cur.Dirty = false
		cur.Selections = clampSelectionsForRope(cur.Selections, nextRope)
		s.docs[matchID] = cur
		s.viewCache.Forget(matchID)
		s.rebuildSyntaxTreeLocked(cur)
		updated = cur
		reloaded = true
	}
	s.mu.Unlock()

	if reloaded {
		s.setDocDiskBaseline(matchID, diskBytes)
		s.syncDocToLSPImmediate(updated)
		return string(matchID), ""
	}
	return "", ""
}

// reconcileAllOpenDocsFromDisk catches any external modification to open docs
// that fsnotify may have coalesced or missed (e.g. atomic temp-file renames).
func (s *Session) reconcileAllOpenDocsFromDisk() {
	s.mu.RLock()
	paths := make([]string, 0, len(s.docs))
	for _, d := range s.docs {
		if strings.TrimSpace(d.Path) != "" {
			paths = append(paths, filepath.Clean(d.Path))
		}
	}
	s.mu.RUnlock()

	var reloaded, conflicts, changed []string
	for _, p := range paths {
		r, c := s.reconcileOpenDocFromDisk(p)
		if r != "" {
			reloaded = append(reloaded, r)
			changed = append(changed, p)
		}
		if c != "" {
			conflicts = append(conflicts, c)
		}
	}
	if len(reloaded) > 0 || len(conflicts) > 0 {
		s.recordWatchDelta(workspaceWatchDelta{
			GitChanged:   len(reloaded) > 0,
			ChangedFiles: changed,
			ReloadedDocs: reloaded,
			ConflictDocs: conflicts,
		})
	}
}

func registerWorkspaceWatchCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "workspace.pollChanges",
		Summary:     "Poll external filesystem changes (fsnotify), auto-reloaded clean buffers, and dirty-buffer disk conflicts since a sequence version",
		ParamSchema: `{"since": "optional uint64"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Since uint64 `json:"since"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}

			s.reconcileAllOpenDocsFromDisk()

			s.watchMu.Lock()
			version := s.watchVersion
			events := append([]workspaceWatchDelta(nil), s.watchEvents...)
			activeConflicts := make(map[string]bool, len(s.watchConflicts))
			for cid := range s.watchConflicts {
				activeConflicts[string(cid)] = true
			}
			s.watchMu.Unlock()

			treeChanged := false
			gitChanged := false
			changedSet := make(map[string]bool)
			deletedSet := make(map[string]bool)
			reloadedSet := make(map[string]bool)
			conflictSet := make(map[string]bool)

			for _, ev := range events {
				if ev.Version <= p.Since {
					continue
				}
				if ev.TreeChanged {
					treeChanged = true
				}
				if ev.GitChanged {
					gitChanged = true
				}
				for _, f := range ev.ChangedFiles {
					changedSet[f] = true
				}
				for _, f := range ev.DeletedFiles {
					deletedSet[f] = true
				}
				for _, d := range ev.ReloadedDocs {
					reloadedSet[d] = true
				}
				for _, d := range ev.ConflictDocs {
					if activeConflicts[d] {
						conflictSet[d] = true
					}
				}
			}

			toSorted := func(m map[string]bool) []string {
				if len(m) == 0 {
					return []string{}
				}
				out := make([]string, 0, len(m))
				for k := range m {
					out = append(out, k)
				}
				sort.Strings(out)
				return out
			}

			changedFiles := toSorted(changedSet)
			deletedFiles := toSorted(deletedSet)
			reloadedDocs := toSorted(reloadedSet)
			conflictDocs := toSorted(conflictSet)
			hasChanges := version > p.Since &&
				(treeChanged || gitChanged || len(changedFiles) > 0 || len(deletedFiles) > 0 || len(reloadedDocs) > 0 || len(conflictDocs) > 0)

			return map[string]any{
				"version":      version,
				"hasChanges":   hasChanges,
				"treeChanged":  treeChanged,
				"gitChanged":   gitChanged,
				"changedFiles": changedFiles,
				"deletedFiles": deletedFiles,
				"reloadedDocs": reloadedDocs,
				"conflictDocs": conflictDocs,
				"checkedAt":    time.Now().UTC().Format(time.RFC3339),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.reload",
		Summary:     "Reload an open document buffer from disk, discarding unsaved edits and rebasing selections cleanly",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			id := doc.DocID(strings.TrimSpace(p.DocID))
			if id == "" {
				return nil, fmt.Errorf("%w: docId is required", ErrInvalidParams)
			}

			s.mu.RLock()
			snap, ok := s.docs[id]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			diskBytes, err := s.fsys.ReadFile(snap.Path, 32<<20)
			if err != nil {
				return nil, err
			}
			nextRope, err := text.NewRopeFromBytes(diskBytes)
			if err != nil {
				return nil, err
			}

			s.mu.Lock()
			cur, stillOpen := s.docs[id]
			if !stillOpen {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			cur.Rope = nextRope
			cur.Revision++
			cur.Dirty = false
			cur.Selections = clampSelectionsForRope(cur.Selections, nextRope)
			s.docs[id] = cur
			s.viewCache.Forget(id)
			s.fallbackDiags.clear(id)
			s.rebuildSyntaxTreeLocked(cur)
			updated := cur
			s.mu.Unlock()

			_ = s.recovery.clear(string(id))
			s.setDocDiskBaseline(id, diskBytes)
			s.syncDocToLSPImmediate(updated)

			return map[string]any{
				"docId":    string(updated.ID),
				"path":     updated.Path,
				"revision": updated.Revision,
				"bytes":    updated.Rope.ByteLen(),
				"lines":    updated.Rope.LineCount(),
				"reloaded": true,
			}, nil
		},
	})
}

package vfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// EventKind classifies filesystem mutations emitted by a workspace Watcher.
type EventKind string

const (
	EventCreate EventKind = "create"
	EventWrite  EventKind = "write"
	EventRemove EventKind = "remove"
	EventRename EventKind = "rename"
)

// FileEvent represents a filtered workspace file change.
type FileEvent struct {
	Path string    `json:"path"`
	Kind EventKind `json:"kind"`
	At   time.Time `json:"at"`
}

// Watcher streams non-ignored filesystem changes under a workspace root.
type Watcher interface {
	Events() <-chan FileEvent
	Close() error
}

type osWatcher struct {
	root    string
	fw      *fsnotify.Watcher
	mu      sync.Mutex
	matcher *GitIgnoreMatcher
	events  chan FileEvent
	done    chan struct{}
	once    sync.Once
	wg      sync.WaitGroup
}

// WatchWorkspace watches root recursively via fsnotify, filtering out internal
// Mach/Git artifacts, atomic temp files, and .gitignore-matched paths.
func (o *OSFS) WatchWorkspace(root string) (Watcher, error) {
	cleanRoot := filepath.Clean(root)
	info, err := os.Stat(cleanRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("vfs: watch root must be a directory")
	}

	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	w := &osWatcher{
		root:    cleanRoot,
		fw:      fw,
		matcher: NewGitIgnoreMatcher(cleanRoot),
		events:  make(chan FileEvent, 256),
		done:    make(chan struct{}),
	}

	if err := w.addDirRecursive(cleanRoot, false); err != nil {
		_ = fw.Close()
		return nil, err
	}

	w.wg.Add(1)
	go w.loop()
	return w, nil
}

func (w *osWatcher) Events() <-chan FileEvent { return w.events }

func (w *osWatcher) Close() error {
	var closeErr error
	w.once.Do(func() {
		close(w.done)
		closeErr = w.fw.Close()
		w.wg.Wait()
		close(w.events)
	})
	return closeErr
}

func (w *osWatcher) addDirRecursive(dir string, emitNewFiles bool) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if !d.IsDir() {
			if emitNewFiles {
				base := filepath.Base(p)
				if !strings.HasPrefix(base, ".mach-atomic-") {
					w.mu.Lock()
					ignored := w.matcher.IsIgnored(p, false)
					w.mu.Unlock()
					if !ignored {
						select {
						case w.events <- FileEvent{Path: p, Kind: EventCreate, At: time.Now().UTC()}:
						case <-w.done:
						}
					}
				}
			}
			return nil
		}
		w.mu.Lock()
		ignored := p != w.root && w.matcher.IsIgnored(p, true)
		if !ignored {
			if raw, err := readFileShared(filepath.Join(p, ".gitignore")); err == nil {
				w.matcher.AddGitIgnore(p, string(raw))
			}
		}
		w.mu.Unlock()
		if ignored {
			return filepath.SkipDir
		}
		return w.fw.Add(p)
	})
}

func (w *osWatcher) loop() {
	defer w.wg.Done()
	for {
		select {
		case <-w.done:
			return
		case ev, ok := <-w.fw.Events:
			if !ok {
				return
			}
			w.handleEvent(ev)
		case _, ok := <-w.fw.Errors:
			if !ok {
				return
			}
		}
	}
}

func (w *osWatcher) handleEvent(ev fsnotify.Event) {
	clean := filepath.Clean(ev.Name)
	base := filepath.Base(clean)
	if strings.HasPrefix(base, ".mach-atomic-") {
		return
	}

	isDir := false
	if info, err := os.Stat(clean); err == nil && info.IsDir() {
		isDir = true
	}

	if base == ".gitignore" && (ev.Has(fsnotify.Create) || ev.Has(fsnotify.Write)) {
		if raw, err := readFileShared(clean); err == nil {
			w.mu.Lock()
			w.matcher.AddGitIgnore(filepath.Dir(clean), string(raw))
			w.mu.Unlock()
		}
	}

	w.mu.Lock()
	ignored := w.matcher.IsIgnored(clean, isDir)
	w.mu.Unlock()
	if ignored {
		return
	}

	if isDir && ev.Has(fsnotify.Create) {
		_ = w.addDirRecursive(clean, true)
	}

	var kind EventKind
	switch {
	case ev.Has(fsnotify.Create):
		kind = EventCreate
	case ev.Has(fsnotify.Write):
		kind = EventWrite
	case ev.Has(fsnotify.Remove):
		kind = EventRemove
	case ev.Has(fsnotify.Rename):
		kind = EventRename
	default:
		return
	}

	fe := FileEvent{Path: clean, Kind: kind, At: time.Now().UTC()}
	select {
	case w.events <- fe:
	case <-w.done:
	}
}

type memWatcher struct {
	parent  *MemFS
	root    string
	events  chan FileEvent
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	closed  bool
}

func (w *memWatcher) Events() <-chan FileEvent { return w.events }

func (w *memWatcher) Close() error {
	w.once.Do(func() {
		w.mu.Lock()
		w.closed = true
		close(w.done)
		w.mu.Unlock()
		w.parent.removeWatcher(w)
		close(w.events)
	})
	return nil
}

func (w *memWatcher) trySend(ev FileEvent) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	select {
	case w.events <- ev:
	default:
	}
}

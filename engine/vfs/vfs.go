// Package vfs provides Mach's L0 Virtual File System abstraction, atomic file
// replacement preserving permissions, workspace walking, and content-addressed
// Local History snapshots (.mach/history).
//
// Layer: L0 (zero workspace dependencies, CGO_ENABLED=0).
package vfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("vfs: file not found")
	ErrTooLarge = errors.New("vfs: file exceeds size limit")
)

// HistoryRecord describes a content-addressed Local History snapshot of a file.
type HistoryRecord struct {
	Path      string    `json:"path"`
	SHA256    string    `json:"sha256"`
	SizeBytes int       `json:"sizeBytes"`
	Label     string    `json:"label"`
	SavedAt   time.Time `json:"savedAt"`
}

// FS is the engine's filesystem seam, enabling headless deterministic testing
// via MemFS and durable atomic writes on OSFS.
type FS interface {
	ReadFile(path string, maxBytes int64) ([]byte, error)
	WriteFileAtomic(path string, data []byte, label string) (HistoryRecord, error)
	Stat(path string) (fs.FileInfo, error)
	WalkFiles(root string, maxFiles int) ([]string, error)
	LocalHistory(path string) []HistoryRecord
}

var ignoredDirNames = map[string]bool{
	".git":         true,
	".mach":        true,
	".dart_tool":   true,
	".idea":        true,
	".vscode":      true,
	"node_modules": true,
	"build":        true,
	"ephemeral":    true,
}

// OSFS implements FS over the host operating system with atomic temp-and-rename
// writes and an in-memory + optional .mach/history blob log.
type OSFS struct {
	mu          sync.RWMutex
	historyRoot string
	history     map[string][]HistoryRecord
}

// NewOSFS constructs a durable OS-backed VFS. If historyRoot is non-empty,
// content-addressed blobs are persisted under <historyRoot>/blobs/.
func NewOSFS(historyRoot string) *OSFS {
	return &OSFS{
		historyRoot: historyRoot,
		history:     make(map[string][]HistoryRecord),
	}
}

func (o *OSFS) ReadFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, fmt.Errorf("%w: %d > %d", ErrTooLarge, info.Size(), maxBytes)
	}
	return os.ReadFile(path)
}

func (o *OSFS) Stat(path string) (fs.FileInfo, error) {
	return os.Stat(path)
}

// WriteFileAtomic writes data to a sibling temporary file, syncs it, preserves
// the replaced file's permissions if present, renames atomically, and records
// a content-addressed Local History entry.
func (o *OSFS) WriteFileAtomic(path string, data []byte, label string) (HistoryRecord, error) {
	cleanPath := filepath.Clean(path)
	dir := filepath.Dir(cleanPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return HistoryRecord{}, err
	}

	perm := fs.FileMode(0o644)
	if existing, err := os.Stat(cleanPath); err == nil {
		perm = existing.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, ".mach-atomic-*")
	if err != nil {
		return HistoryRecord{}, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return HistoryRecord{}, err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return HistoryRecord{}, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return HistoryRecord{}, err
	}
	if err := tmp.Close(); err != nil {
		return HistoryRecord{}, err
	}
	if err := os.Rename(tmpName, cleanPath); err != nil {
		return HistoryRecord{}, err
	}
	cleanup = false

	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	rec := HistoryRecord{
		Path:      cleanPath,
		SHA256:    digest,
		SizeBytes: len(data),
		Label:     label,
		SavedAt:   time.Now().UTC(),
	}

	if o.historyRoot != "" {
		blobDir := filepath.Join(o.historyRoot, "blobs")
		if mkErr := os.MkdirAll(blobDir, 0o700); mkErr == nil {
			blobPath := filepath.Join(blobDir, digest)
			if _, statErr := os.Stat(blobPath); errors.Is(statErr, os.ErrNotExist) {
				_ = os.WriteFile(blobPath, data, 0o600)
			}
		}
	}

	o.mu.Lock()
	o.history[cleanPath] = append(o.history[cleanPath], rec)
	o.mu.Unlock()
	return rec, nil
}

func (o *OSFS) WalkFiles(root string, maxFiles int) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && ignoredDirNames[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if maxFiles > 0 && len(files) >= maxFiles {
			return fs.SkipAll
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func (o *OSFS) LocalHistory(path string) []HistoryRecord {
	o.mu.RLock()
	defer o.mu.RUnlock()
	src := o.history[filepath.Clean(path)]
	out := make([]HistoryRecord, len(src))
	copy(out, src)
	return out
}

type memFile struct {
	data    []byte
	modTime time.Time
}

type memFileInfo struct {
	name    string
	size    int64
	modTime time.Time
	isDir   bool
}

func (m memFileInfo) Name() string       { return m.name }
func (m memFileInfo) Size() int64        { return m.size }
func (m memFileInfo) Mode() fs.FileMode  { return 0o644 }
func (m memFileInfo) ModTime() time.Time { return m.modTime }
func (m memFileInfo) IsDir() bool        { return m.isDir }
func (m memFileInfo) Sys() any           { return nil }

// MemFS is an in-memory, thread-safe FS implementation for deterministic unit tests.
type MemFS struct {
	mu      sync.RWMutex
	files   map[string]memFile
	history map[string][]HistoryRecord
}

func NewMemFS() *MemFS {
	return &MemFS{
		files:   make(map[string]memFile),
		history: make(map[string][]HistoryRecord),
	}
}

func (m *MemFS) ReadFile(path string, maxBytes int64) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.files[filepath.Clean(path)]
	if !ok {
		return nil, ErrNotFound
	}
	if maxBytes > 0 && int64(len(f.data)) > maxBytes {
		return nil, ErrTooLarge
	}
	cp := make([]byte, len(f.data))
	copy(cp, f.data)
	return cp, nil
}

func (m *MemFS) WriteFileAtomic(path string, data []byte, label string) (HistoryRecord, error) {
	clean := filepath.Clean(path)
	cp := make([]byte, len(data))
	copy(cp, data)
	now := time.Now().UTC()
	sum := sha256.Sum256(cp)
	rec := HistoryRecord{
		Path:      clean,
		SHA256:    hex.EncodeToString(sum[:]),
		SizeBytes: len(cp),
		Label:     label,
		SavedAt:   now,
	}
	m.mu.Lock()
	m.files[clean] = memFile{data: cp, modTime: now}
	m.history[clean] = append(m.history[clean], rec)
	m.mu.Unlock()
	return rec, nil
}

func (m *MemFS) Stat(path string) (fs.FileInfo, error) {
	clean := filepath.Clean(path)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if f, ok := m.files[clean]; ok {
		return memFileInfo{name: filepath.Base(clean), size: int64(len(f.data)), modTime: f.modTime}, nil
	}
	prefix := clean + string(filepath.Separator)
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			return memFileInfo{name: filepath.Base(clean), isDir: true, modTime: time.Now().UTC()}, nil
		}
	}
	return nil, ErrNotFound
}

func (m *MemFS) WalkFiles(root string, maxFiles int) ([]string, error) {
	cleanRoot := filepath.Clean(root)
	prefix := cleanRoot + string(filepath.Separator)
	m.mu.RLock()
	var out []string
	for k := range m.files {
		if k == cleanRoot || strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	m.mu.RUnlock()
	sort.Strings(out)
	if maxFiles > 0 && len(out) > maxFiles {
		out = out[:maxFiles]
	}
	return out, nil
}

func (m *MemFS) LocalHistory(path string) []HistoryRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.history[filepath.Clean(path)]
	out := make([]HistoryRecord, len(src))
	copy(out, src)
	return out
}

// Package vfs provides Mach's L0 Virtual File System abstraction, atomic file
// replacement preserving permissions, .gitignore-filtered workspace walking and
// watching, content-addressed Local History snapshots (.mach/history), and a
// crash-recovery journal.
//
// Layer: L0 (zero workspace dependencies, CGO_ENABLED=0).
package vfs

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrNotFound      = errors.New("vfs: file not found")
	ErrTooLarge      = errors.New("vfs: file exceeds size limit")
	ErrInvalidDigest = errors.New("vfs: invalid sha256 digest")
)

var historySeq atomic.Uint64

// HistoryRecord describes a content-addressed Local History snapshot of a file.
type HistoryRecord struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	SHA256    string    `json:"sha256"`
	SizeBytes int       `json:"sizeBytes"`
	Label     string    `json:"label"`
	SavedAt   time.Time `json:"savedAt"`
}

// RecoveryEntry stores unsaved buffer content in Mach's crash-recovery journal.
type RecoveryEntry struct {
	DocID    string    `json:"docId"`
	Path     string    `json:"path"`
	Revision uint64    `json:"revision"`
	SavedAt  time.Time `json:"savedAt"`
	Content  string    `json:"content"`
}

// TreeEntry describes one file or directory in a `.gitignore`-filtered workspace tree.
type TreeEntry struct {
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	Name    string `json:"name"`
	IsDir   bool   `json:"isDir"`
	Depth   int    `json:"depth"`
}

// FS is the engine's filesystem seam, enabling headless deterministic testing
// via MemFS and durable atomic writes on OSFS.
type FS interface {
	ReadFile(path string, maxBytes int64) ([]byte, error)
	WriteFileAtomic(path string, data []byte, label string) (HistoryRecord, error)
	MkdirAll(path string) error
	Rename(oldPath, newPath string) error
	Remove(path string) error
	Stat(path string) (fs.FileInfo, error)
	WalkFiles(root string, maxFiles int) ([]string, error)
	ListTree(root string, maxEntries int) ([]TreeEntry, error)
	WatchWorkspace(root string) (Watcher, error)
	LocalHistory(path string) []HistoryRecord
	ReadHistoryBlob(sha256Hex string) ([]byte, error)
	SaveRecovery(entry RecoveryEntry) error
	ClearRecovery(docID string) error
	ListRecovery() ([]RecoveryEntry, error)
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
// writes, persistent .mach/history manifest + blobs, and crash recovery.
type OSFS struct {
	mu          sync.RWMutex
	historyRoot string
	history     map[string][]HistoryRecord
	memBlobs    map[string][]byte // fallback when historyRoot == ""
}

// NewOSFS constructs a durable OS-backed VFS. If historyRoot is non-empty,
// content-addressed blobs and manifest.jsonl are persisted under historyRoot,
// and existing history records are reloaded across restarts.
func NewOSFS(historyRoot string) *OSFS {
	o := &OSFS{
		historyRoot: historyRoot,
		history:     make(map[string][]HistoryRecord),
		memBlobs:    make(map[string][]byte),
	}
	if historyRoot != "" {
		o.loadManifest()
	}
	return o
}

func (o *OSFS) loadManifest() {
	manifestPath := filepath.Join(o.historyRoot, "manifest.jsonl")
	f, err := os.Open(manifestPath)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec HistoryRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		rec.Path = filepath.Clean(rec.Path)
		o.history[rec.Path] = append(o.history[rec.Path], rec)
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
	return readFileShared(path)
}

func (o *OSFS) Stat(path string) (fs.FileInfo, error) {
	return os.Stat(path)
}

// atomicTempPrefix names the sibling temp files WriteFileAtomic creates; they
// are transient and must never be indexed, listed, or read by other engine code.
const atomicTempPrefix = ".mach-atomic-"

// WriteFileAtomic writes data to a sibling temporary file, syncs it, preserves
// the replaced file's permissions if present, renames atomically, captures a
// "baseline" record on first touch of an existing file, and persists Local History.
func (o *OSFS) WriteFileAtomic(path string, data []byte, label string) (HistoryRecord, error) {
	cleanPath := filepath.Clean(path)
	dir := filepath.Dir(cleanPath)
	diagStart := time.Now()
	var diagCreate, diagSync, diagClose, diagRename time.Duration
	defer func() {
		if total := time.Since(diagStart); total > 20*time.Millisecond {
			fmt.Fprintf(os.Stderr, "DIAG WriteFileAtomic total=%v create=%v sync=%v close=%v rename=%v\n", total, diagCreate, diagSync, diagClose, diagRename)
		}
	}()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return HistoryRecord{}, err
	}

	perm := fs.FileMode(0o644)
	var preExistingData []byte
	var preExistingTime time.Time
	hasPreExisting := false

	if existing, err := os.Stat(cleanPath); err == nil {
		perm = existing.Mode().Perm()
		if existing.Mode().IsRegular() && existing.Size() <= (64<<20) {
			o.mu.RLock()
			alreadyTracked := len(o.history[cleanPath]) > 0
			o.mu.RUnlock()
			if !alreadyTracked {
				if raw, readErr := readFileShared(cleanPath); readErr == nil {
					preExistingData = raw
					preExistingTime = existing.ModTime().UTC()
					hasPreExisting = true
				}
			}
		}
	}

	tmp, err := os.CreateTemp(dir, atomicTempPrefix+"*")
	if err != nil {
		return HistoryRecord{}, err
	}
	tmpName := tmp.Name()
	diagCreate = time.Since(diagStart)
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
	diagT := time.Now()
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return HistoryRecord{}, err
	}
	diagSync = time.Since(diagT)
	diagT = time.Now()
	if err := tmp.Close(); err != nil {
		return HistoryRecord{}, err
	}
	diagClose = time.Since(diagT)
	diagT = time.Now()
	if err := renameReplace(tmpName, cleanPath); err != nil {
		return HistoryRecord{}, err
	}
	diagRename = time.Since(diagT)
	cleanup = false

	o.mu.Lock()
	defer o.mu.Unlock()

	if hasPreExisting && len(o.history[cleanPath]) == 0 {
		baseRec := makeHistoryRecord(cleanPath, preExistingData, "baseline", preExistingTime)
		o.persistBlobLocked(baseRec.SHA256, preExistingData)
		o.appendHistoryLocked(baseRec)
	}

	rec := makeHistoryRecord(cleanPath, data, label, time.Now().UTC())
	o.persistBlobLocked(rec.SHA256, data)
	o.appendHistoryLocked(rec)
	return rec, nil
}

func makeHistoryRecord(cleanPath string, data []byte, label string, at time.Time) HistoryRecord {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	seq := historySeq.Add(1)
	return HistoryRecord{
		ID:        fmt.Sprintf("%d-%d-%s", at.UnixNano(), seq, digest[:12]),
		Path:      cleanPath,
		SHA256:    digest,
		SizeBytes: len(data),
		Label:     label,
		SavedAt:   at,
	}
}

func (o *OSFS) persistBlobLocked(digest string, data []byte) {
	if o.historyRoot == "" {
		cp := make([]byte, len(data))
		copy(cp, data)
		o.memBlobs[digest] = cp
		return
	}
	blobDir := filepath.Join(o.historyRoot, "blobs")
	if mkErr := os.MkdirAll(blobDir, 0o700); mkErr == nil {
		blobPath := filepath.Join(blobDir, digest)
		if _, statErr := os.Stat(blobPath); errors.Is(statErr, os.ErrNotExist) {
			_ = os.WriteFile(blobPath, data, 0o600)
		}
	}
}

func (o *OSFS) appendHistoryLocked(rec HistoryRecord) {
	o.history[rec.Path] = append(o.history[rec.Path], rec)
	if o.historyRoot == "" {
		return
	}
	if err := os.MkdirAll(o.historyRoot, 0o700); err != nil {
		return
	}
	manifestPath := filepath.Join(o.historyRoot, "manifest.jsonl")
	f, err := os.OpenFile(manifestPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	if raw, mErr := json.Marshal(rec); mErr == nil {
		_, _ = f.Write(append(raw, '\n'))
	}
}

func (o *OSFS) ReadHistoryBlob(sha256Hex string) ([]byte, error) {
	norm, err := normalizeSHA256(sha256Hex)
	if err != nil {
		return nil, err
	}
	if o.historyRoot == "" {
		o.mu.RLock()
		raw, ok := o.memBlobs[norm]
		o.mu.RUnlock()
		if !ok {
			return nil, ErrNotFound
		}
		cp := make([]byte, len(raw))
		copy(cp, raw)
		return cp, nil
	}
	blobPath := filepath.Join(o.historyRoot, "blobs", norm)
	data, err := os.ReadFile(blobPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != norm {
		return nil, ErrInvalidDigest
	}
	return data, nil
}

func normalizeSHA256(s string) (string, error) {
	lower := strings.ToLower(strings.TrimSpace(s))
	if len(lower) != 64 {
		return "", ErrInvalidDigest
	}
	for i := 0; i < len(lower); i++ {
		c := lower[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", ErrInvalidDigest
		}
	}
	return lower, nil
}

func (o *OSFS) recoveryDir() string {
	if o.historyRoot == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(o.historyRoot), "recovery")
}

func recoveryFileName(docID string) string {
	sum := sha256.Sum256([]byte(docID))
	return hex.EncodeToString(sum[:]) + ".json"
}

func (o *OSFS) SaveRecovery(entry RecoveryEntry) error {
	dir := o.recoveryDir()
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	target := filepath.Join(dir, recoveryFileName(entry.DocID))
	tmp, err := os.CreateTemp(dir, ".recovery-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	// os.CreateTemp already creates the file with mode 0600, so no extra
	// chmod syscall is needed on the recovery write path.
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (o *OSFS) ClearRecovery(docID string) error {
	dir := o.recoveryDir()
	if dir == "" {
		return nil
	}
	err := os.Remove(filepath.Join(dir, recoveryFileName(docID)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (o *OSFS) ListRecovery() ([]RecoveryEntry, error) {
	dir := o.recoveryDir()
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []RecoveryEntry
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") {
			continue
		}
		raw, err := readFileShared(filepath.Join(dir, de.Name()))
		if err != nil {
			continue
		}
		var item RecoveryEntry
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DocID < out[j].DocID })
	return out, nil
}

func (o *OSFS) WalkFiles(root string, maxFiles int) ([]string, error) {
	cleanRoot := filepath.Clean(root)
	matcher := NewGitIgnoreMatcher(cleanRoot)
	var files []string
	err := filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if p != cleanRoot && (ignoredDirNames[d.Name()] || matcher.IsIgnored(p, true)) {
				return filepath.SkipDir
			}
			if raw, err := readFileShared(filepath.Join(p, ".gitignore")); err == nil {
				matcher.AddGitIgnore(p, string(raw))
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), atomicTempPrefix) || matcher.IsIgnored(p, false) {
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

func (o *OSFS) MkdirAll(path string) error {
	return os.MkdirAll(filepath.Clean(path), 0o755)
}

func (o *OSFS) Rename(oldPath, newPath string) error {
	oldClean := filepath.Clean(oldPath)
	newClean := filepath.Clean(newPath)
	if err := os.MkdirAll(filepath.Dir(newClean), 0o755); err != nil {
		return err
	}
	return os.Rename(oldClean, newClean)
}

func (o *OSFS) Remove(path string) error {
	return os.RemoveAll(filepath.Clean(path))
}

func (o *OSFS) ListTree(root string, maxEntries int) ([]TreeEntry, error) {
	cleanRoot := filepath.Clean(root)
	if maxEntries <= 0 {
		maxEntries = 4000
	}
	matcher := NewGitIgnoreMatcher(cleanRoot)
	var out []TreeEntry
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if len(out) >= maxEntries {
			return
		}
		if raw, err := readFileShared(filepath.Join(dir, ".gitignore")); err == nil {
			matcher.AddGitIgnore(dir, string(raw))
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			di, dj := entries[i].IsDir(), entries[j].IsDir()
			if di != dj {
				return di
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for _, de := range entries {
			if len(out) >= maxEntries {
				return
			}
			name := de.Name()
			full := filepath.Join(dir, name)
			isDir := de.IsDir()
			if isDir && (ignoredDirNames[name] || matcher.IsIgnored(full, true)) {
				continue
			}
			if !isDir && (strings.HasPrefix(name, atomicTempPrefix) || matcher.IsIgnored(full, false)) {
				continue
			}
			rel, relErr := filepath.Rel(cleanRoot, full)
			if relErr != nil {
				rel = name
			}
			out = append(out, TreeEntry{
				Path:    full,
				RelPath: filepath.ToSlash(rel),
				Name:    name,
				IsDir:   isDir,
				Depth:   depth,
			})
			if isDir {
				walk(full, depth+1)
			}
		}
	}
	if _, err := os.Stat(cleanRoot); err != nil {
		return nil, err
	}
	walk(cleanRoot, 0)
	return out, nil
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
	mu       sync.RWMutex
	files    map[string]memFile
	dirs     map[string]bool
	history  map[string][]HistoryRecord
	blobs    map[string][]byte
	recovery map[string]RecoveryEntry
	watchers []*memWatcher
}

func NewMemFS() *MemFS {
	return &MemFS{
		files:    make(map[string]memFile),
		dirs:     make(map[string]bool),
		history:  make(map[string][]HistoryRecord),
		blobs:    make(map[string][]byte),
		recovery: make(map[string]RecoveryEntry),
	}
}

func (m *MemFS) MkdirAll(path string) error {
	clean := filepath.Clean(path)
	m.mu.Lock()
	m.dirs[clean] = true
	m.mu.Unlock()
	return nil
}

func (m *MemFS) Rename(oldPath, newPath string) error {
	oldClean := filepath.Clean(oldPath)
	newClean := filepath.Clean(newPath)
	m.mu.Lock()
	defer m.mu.Unlock()
	moved := false
	if f, ok := m.files[oldClean]; ok {
		delete(m.files, oldClean)
		m.files[newClean] = f
		if hist, hok := m.history[oldClean]; hok {
			delete(m.history, oldClean)
			m.history[newClean] = hist
		}
		moved = true
	}
	prefix := oldClean + string(filepath.Separator)
	var moveFiles []string
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			moveFiles = append(moveFiles, k)
		}
	}
	for _, k := range moveFiles {
		rel := strings.TrimPrefix(k, prefix)
		dst := filepath.Join(newClean, rel)
		m.files[dst] = m.files[k]
		delete(m.files, k)
		moved = true
	}
	if m.dirs[oldClean] {
		delete(m.dirs, oldClean)
		m.dirs[newClean] = true
		moved = true
	}
	var moveDirs []string
	for d := range m.dirs {
		if strings.HasPrefix(d, prefix) {
			moveDirs = append(moveDirs, d)
		}
	}
	for _, d := range moveDirs {
		rel := strings.TrimPrefix(d, prefix)
		m.dirs[filepath.Join(newClean, rel)] = true
		delete(m.dirs, d)
		moved = true
	}
	if !moved {
		return ErrNotFound
	}
	return nil
}

func (m *MemFS) Remove(path string) error {
	clean := filepath.Clean(path)
	prefix := clean + string(filepath.Separator)
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := false
	if _, ok := m.files[clean]; ok {
		delete(m.files, clean)
		removed = true
	}
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			delete(m.files, k)
			removed = true
		}
	}
	if m.dirs[clean] {
		delete(m.dirs, clean)
		removed = true
	}
	for d := range m.dirs {
		if strings.HasPrefix(d, prefix) {
			delete(m.dirs, d)
			removed = true
		}
	}
	if !removed {
		return ErrNotFound
	}
	return nil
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

	m.mu.Lock()
	prev, existed := m.files[clean]
	if existed && len(m.history[clean]) == 0 {
		prevCp := make([]byte, len(prev.data))
		copy(prevCp, prev.data)
		baseRec := makeHistoryRecord(clean, prevCp, "baseline", prev.modTime)
		m.blobs[baseRec.SHA256] = prevCp
		m.history[clean] = append(m.history[clean], baseRec)
	}

	rec := makeHistoryRecord(clean, cp, label, now)
	m.files[clean] = memFile{data: cp, modTime: now}
	m.blobs[rec.SHA256] = cp
	m.history[clean] = append(m.history[clean], rec)

	watchers := make([]*memWatcher, len(m.watchers))
	copy(watchers, m.watchers)
	snapshotFiles := make(map[string][]byte)
	for k, f := range m.files {
		if filepath.Base(k) == ".gitignore" {
			snapshotFiles[k] = f.data
		}
	}
	m.mu.Unlock()

	evKind := EventWrite
	if !existed {
		evKind = EventCreate
	}
	for _, w := range watchers {
		prefix := w.root + string(filepath.Separator)
		if clean == w.root || strings.HasPrefix(clean, prefix) {
			matcher := NewGitIgnoreMatcher(w.root)
			for k, raw := range snapshotFiles {
				dir := filepath.Dir(k)
				if dir == w.root || strings.HasPrefix(dir, prefix) {
					matcher.AddGitIgnore(dir, string(raw))
				}
			}
			if !matcher.IsIgnored(clean, false) {
				w.trySend(FileEvent{Path: clean, Kind: evKind, At: now})
			}
		}
	}
	return rec, nil
}

func (m *MemFS) Stat(path string) (fs.FileInfo, error) {
	clean := filepath.Clean(path)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if f, ok := m.files[clean]; ok {
		return memFileInfo{name: filepath.Base(clean), size: int64(len(f.data)), modTime: f.modTime}, nil
	}
	if m.dirs[clean] {
		return memFileInfo{name: filepath.Base(clean), isDir: true, modTime: time.Now().UTC()}, nil
	}
	prefix := clean + string(filepath.Separator)
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			return memFileInfo{name: filepath.Base(clean), isDir: true, modTime: time.Now().UTC()}, nil
		}
	}
	for d := range m.dirs {
		if strings.HasPrefix(d, prefix) {
			return memFileInfo{name: filepath.Base(clean), isDir: true, modTime: time.Now().UTC()}, nil
		}
	}
	return nil, ErrNotFound
}

func (m *MemFS) ListTree(root string, maxEntries int) ([]TreeEntry, error) {
	cleanRoot := filepath.Clean(root)
	if maxEntries <= 0 {
		maxEntries = 4000
	}
	prefix := cleanRoot + string(filepath.Separator)

	m.mu.RLock()
	matcher := NewGitIgnoreMatcher(cleanRoot)
	var gitignores []string
	for k := range m.files {
		if filepath.Base(k) == ".gitignore" && (filepath.Dir(k) == cleanRoot || strings.HasPrefix(k, prefix)) {
			gitignores = append(gitignores, k)
		}
	}
	sort.Strings(gitignores)
	for _, gi := range gitignores {
		matcher.AddGitIgnore(filepath.Dir(gi), string(m.files[gi].data))
	}

	dirChildren := make(map[string]map[string]bool)
	addNode := func(full string, isDir bool) {
		rel, err := filepath.Rel(cleanRoot, full)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		cur := cleanRoot
		for i, part := range parts {
			next := filepath.Join(cur, part)
			nodeIsDir := isDir || i < len(parts)-1
			if nodeIsDir && (ignoredDirNames[part] || matcher.IsIgnored(next, true)) {
				return
			}
			if !nodeIsDir && matcher.IsIgnored(next, false) {
				return
			}
			if dirChildren[cur] == nil {
				dirChildren[cur] = make(map[string]bool)
			}
			if prev, exists := dirChildren[cur][part]; !exists || nodeIsDir {
				dirChildren[cur][part] = prev || nodeIsDir
			}
			cur = next
		}
	}

	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			addNode(k, false)
		}
	}
	for d := range m.dirs {
		if strings.HasPrefix(d, prefix) {
			addNode(d, true)
		}
	}
	m.mu.RUnlock()

	var out []TreeEntry
	var emit func(dir string, depth int)
	emit = func(dir string, depth int) {
		if len(out) >= maxEntries {
			return
		}
		kids := dirChildren[dir]
		if len(kids) == 0 {
			return
		}
		type item struct {
			name  string
			isDir bool
		}
		sorted := make([]item, 0, len(kids))
		for name, isDir := range kids {
			sorted = append(sorted, item{name: name, isDir: isDir})
		}
		sort.Slice(sorted, func(i, j int) bool {
			if sorted[i].isDir != sorted[j].isDir {
				return sorted[i].isDir
			}
			return strings.ToLower(sorted[i].name) < strings.ToLower(sorted[j].name)
		})
		for _, it := range sorted {
			if len(out) >= maxEntries {
				return
			}
			full := filepath.Join(dir, it.name)
			rel, _ := filepath.Rel(cleanRoot, full)
			out = append(out, TreeEntry{
				Path:    full,
				RelPath: filepath.ToSlash(rel),
				Name:    it.name,
				IsDir:   it.isDir,
				Depth:   depth,
			})
			if it.isDir {
				emit(full, depth+1)
			}
		}
	}
	emit(cleanRoot, 0)
	return out, nil
}

func (m *MemFS) WalkFiles(root string, maxFiles int) ([]string, error) {
	cleanRoot := filepath.Clean(root)
	prefix := cleanRoot + string(filepath.Separator)

	m.mu.RLock()
	matcher := NewGitIgnoreMatcher(cleanRoot)
	var gitignores []string
	for k := range m.files {
		if filepath.Base(k) == ".gitignore" && (filepath.Dir(k) == cleanRoot || strings.HasPrefix(k, prefix)) {
			gitignores = append(gitignores, k)
		}
	}
	sort.Strings(gitignores)
	for _, gi := range gitignores {
		matcher.AddGitIgnore(filepath.Dir(gi), string(m.files[gi].data))
	}

	var out []string
	for k := range m.files {
		if k == cleanRoot || strings.HasPrefix(k, prefix) {
			if !matcher.IsIgnored(k, false) {
				out = append(out, k)
			}
		}
	}
	m.mu.RUnlock()

	sort.Strings(out)
	if maxFiles > 0 && len(out) > maxFiles {
		out = out[:maxFiles]
	}
	return out, nil
}

func (m *MemFS) WatchWorkspace(root string) (Watcher, error) {
	w := &memWatcher{
		parent: m,
		root:   filepath.Clean(root),
		events: make(chan FileEvent, 64),
		done:   make(chan struct{}),
	}
	m.mu.Lock()
	m.watchers = append(m.watchers, w)
	m.mu.Unlock()
	return w, nil
}

func (m *MemFS) removeWatcher(target *memWatcher) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.watchers[:0]
	for _, w := range m.watchers {
		if w != target {
			out = append(out, w)
		}
	}
	m.watchers = out
}

func (m *MemFS) LocalHistory(path string) []HistoryRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.history[filepath.Clean(path)]
	out := make([]HistoryRecord, len(src))
	copy(out, src)
	return out
}

func (m *MemFS) ReadHistoryBlob(sha256Hex string) ([]byte, error) {
	norm, err := normalizeSHA256(sha256Hex)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	raw, ok := m.blobs[norm]
	m.mu.RUnlock()
	if !ok {
		return nil, ErrNotFound
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != norm {
		return nil, ErrInvalidDigest
	}
	cp := make([]byte, len(raw))
	copy(cp, raw)
	return cp, nil
}

func (m *MemFS) SaveRecovery(entry RecoveryEntry) error {
	m.mu.Lock()
	m.recovery[entry.DocID] = entry
	m.mu.Unlock()
	return nil
}

func (m *MemFS) ClearRecovery(docID string) error {
	m.mu.Lock()
	delete(m.recovery, docID)
	m.mu.Unlock()
	return nil
}

func (m *MemFS) ListRecovery() ([]RecoveryEntry, error) {
	m.mu.RLock()
	out := make([]RecoveryEntry, 0, len(m.recovery))
	for _, e := range m.recovery {
		out = append(out, e)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].DocID < out[j].DocID })
	return out, nil
}

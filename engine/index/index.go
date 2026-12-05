// Package index implements Mach's L2 IntelliJ-style persistent Stub Index,
// trigram-accelerated full-text grep, and CamelHump / fuzzy symbol search
// ranker used by Double-Shift Search Everywhere.
//
// Layer: L2 (depends only on L0-L1).
package index

import (
	"sort"
	"strings"
	"sync"
	"unicode"

	"mach.dev/engine/doc"
)

// SymbolKind classifies indexed top-level declarations across Go, Dart/Flutter,
// Protobuf, and SQL.
type SymbolKind string

const (
	SymbolFunc      SymbolKind = "func"
	SymbolMethod    SymbolKind = "method"
	SymbolStruct    SymbolKind = "struct"
	SymbolInterface SymbolKind = "interface"
	SymbolClass     SymbolKind = "class"
	SymbolWidget    SymbolKind = "widget"
	SymbolTest      SymbolKind = "test"
	SymbolFile      SymbolKind = "file"
	SymbolService   SymbolKind = "service"
	SymbolMessage   SymbolKind = "message"
	SymbolTable     SymbolKind = "table"
)

// SymbolStub is a compact, body-free symbol header stored in the Stub Index.
type SymbolStub struct {
	Name     string         `json:"name"`
	Kind     SymbolKind     `json:"kind"`
	Language doc.LanguageID `json:"language"`
	Path     string         `json:"path"`
	Line     int            `json:"line"`
	Score    int            `json:"score,omitempty"`
}

// indexedStub caches lowercase and CamelHump forms so searching 50,000+ stubs
// performs zero per-stub string allocations.
type indexedStub struct {
	stub       SymbolStub
	nameLower  string
	humpsLower string
	fileID     uint32
}

type fileRecord struct {
	Path            string
	ModTimeUnixNano int64
	SizeBytes       int64
	Language        doc.LanguageID
}

// StubIndex holds indexed file metadata, symbol stubs, and a trigram inverted
// index for sub-millisecond Search Everywhere and full-text grep.
type StubIndex struct {
	mu       sync.RWMutex
	files    []fileRecord
	stubs    []indexedStub
	trigrams map[uint32][]uint32 // lowercase 3-byte trigram -> sorted fileIDs

	// gen counts committed content changes; savedGen is the gen last
	// persisted to (or loaded from) disk. They let callers skip a no-op save.
	gen       uint64
	savedGen  uint64
	persisted bool // true once Load/Save has synced savedGen with disk
}

// NeedsSave reports whether the in-memory index differs from the last copy
// loaded from or saved to disk. A never-loaded, never-saved index reports
// true so a first save still happens.
func (idx *StubIndex) NeedsSave() bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return !idx.persisted || idx.gen != idx.savedGen
}

func NewStubIndex() *StubIndex {
	return &StubIndex{
		trigrams: make(map[uint32][]uint32),
	}
}

func makeIndexedStub(s SymbolStub, fileID uint32) indexedStub {
	return indexedStub{
		stub:       s,
		nameLower:  strings.ToLower(s.Name),
		humpsLower: strings.ToLower(camelHumps(s.Name)),
		fileID:     fileID,
	}
}

func (idx *StubIndex) ReplaceAll(stubs []SymbolStub) {
	items := make([]indexedStub, len(stubs))
	pathToID := make(map[string]uint32)
	var files []fileRecord
	for i, s := range stubs {
		fid, ok := pathToID[s.Path]
		if !ok {
			fid = uint32(len(files))
			pathToID[s.Path] = fid
			files = append(files, fileRecord{Path: s.Path, Language: s.Language})
		}
		items[i] = makeIndexedStub(s, fid)
	}
	idx.mu.Lock()
	idx.files = files
	idx.stubs = items
	idx.trigrams = make(map[uint32][]uint32)
	idx.gen++
	idx.mu.Unlock()
}

func (idx *StubIndex) Count() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.stubs)
}

func (idx *StubIndex) FileCount() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.files)
}

// Search scores and ranks matching SymbolStubs using IntelliJ-style exact,
// prefix, CamelHump, and subsequence matching with zero allocations in the hot loop.
func (idx *StubIndex) Search(query string, limit int) []SymbolStub {
	if limit <= 0 {
		limit = 20
	}
	q := strings.TrimSpace(query)
	qLow := strings.ToLower(q)

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	if q == "" {
		n := min(limit, len(idx.stubs))
		out := make([]SymbolStub, n)
		for i := 0; i < n; i++ {
			out[i] = idx.stubs[i].stub
		}
		return out
	}

	var matches []SymbolStub
	for i := range idx.stubs {
		it := &idx.stubs[i]
		if sc := scorePrecomputed(q, qLow, it.stub.Name, it.nameLower, it.humpsLower); sc > 0 {
			s := it.stub
			s.Score = sc
			matches = append(matches, s)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		return matches[i].Name < matches[j].Name
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches
}

// ScoreMatch computes a positive match score for pattern against candidate, or 0.
func ScoreMatch(pattern, candidate string) int {
	if pattern == "" || candidate == "" {
		return 0
	}
	return scorePrecomputed(
		pattern,
		strings.ToLower(pattern),
		candidate,
		strings.ToLower(candidate),
		strings.ToLower(camelHumps(candidate)),
	)
}

func scorePrecomputed(pattern, pLow, candidate, cLow, humpsLow string) int {
	if pattern == "" || candidate == "" {
		return 0
	}
	if pattern == candidate {
		return 1000
	}
	if pLow == cLow {
		return 950
	}
	if strings.HasPrefix(candidate, pattern) {
		return 850 - len(candidate)
	}
	if strings.HasPrefix(cLow, pLow) {
		return 800 - len(candidate)
	}
	// CamelHump initials check (e.g. "CCRB" -> "CodeCanvasRenderBox")
	if strings.HasPrefix(humpsLow, pLow) {
		return 750 - len(candidate)
	}
	if idx := strings.Index(cLow, pLow); idx >= 0 {
		return 600 - idx*2 - len(candidate)
	}
	// Fast length guard before subsequence scan
	if len(pLow) > len(cLow) {
		return 0
	}
	pi := 0
	gaps := 0
	for ci := 0; ci < len(cLow) && pi < len(pLow); ci++ {
		if cLow[ci] == pLow[pi] {
			pi++
		} else if pi > 0 {
			gaps++
		}
	}
	if pi == len(pLow) {
		score := 300 - gaps*3
		if score < 1 {
			score = 1
		}
		return score
	}
	return 0
}

func camelHumps(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i == 0 || unicode.IsUpper(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Package index implements Mach's L2 IntelliJ-style Stub Index and CamelHump /
// fuzzy symbol search ranker used by Double-Shift Search Everywhere.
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

// SymbolKind classifies indexed top-level declarations across Go and Dart/Flutter.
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

// StubIndex holds indexed file and symbol stubs with sub-millisecond CamelHump
// and fuzzy matching.
type StubIndex struct {
	mu    sync.RWMutex
	stubs []SymbolStub
}

func NewStubIndex() *StubIndex {
	return &StubIndex{}
}

func (idx *StubIndex) ReplaceAll(stubs []SymbolStub) {
	cp := make([]SymbolStub, len(stubs))
	copy(cp, stubs)
	idx.mu.Lock()
	idx.stubs = cp
	idx.mu.Unlock()
}

func (idx *StubIndex) Count() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.stubs)
}

// Search scores and ranks matching SymbolStubs using IntelliJ-style exact,
// prefix, CamelHump, and subsequence matching.
func (idx *StubIndex) Search(query string, limit int) []SymbolStub {
	if limit <= 0 {
		limit = 20
	}
	q := strings.TrimSpace(query)
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	var matches []SymbolStub
	for _, s := range idx.stubs {
		if q == "" {
			matches = append(matches, s)
			if len(matches) >= limit {
				return matches
			}
			continue
		}
		if sc := ScoreMatch(q, s.Name); sc > 0 {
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
	if pattern == candidate {
		return 1000
	}
	pLow := strings.ToLower(pattern)
	cLow := strings.ToLower(candidate)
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
	if humps := camelHumps(candidate); strings.HasPrefix(strings.ToLower(humps), pLow) {
		return 750 - len(candidate)
	}
	if idx := strings.Index(cLow, pLow); idx >= 0 {
		return 600 - idx*2 - len(candidate)
	}
	// Ordered subsequence match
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

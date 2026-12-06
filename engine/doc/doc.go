// Package doc holds Mach's L1 pure-data immutable buffer snapshots, cursors,
// selections, and rebasing diagnostic ranges.
//
// Layer: L1 (depends only on L0).
package doc

import (
	"path/filepath"
	"strings"

	"mach.dev/engine/text"
)

// DocID uniquely identifies an open document within an Engine Session.
type DocID string

// LanguageID identifies the primary grammar/language of a buffer.
type LanguageID string

const (
	LangGo       LanguageID = "go"
	LangDart     LanguageID = "dart"
	LangJava     LanguageID = "java"
	LangYAML     LanguageID = "yaml"
	LangTOML     LanguageID = "toml"
	LangJSON     LanguageID = "json"
	LangProtobuf LanguageID = "protobuf"
	LangSQL      LanguageID = "sql"
	LangMarkdown LanguageID = "markdown"
	LangPlain    LanguageID = "plaintext"
)

// DetectLanguage infers a LanguageID from a file path.
func DetectLanguage(path string) LanguageID {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return LangGo
	case ".dart":
		return LangDart
	case ".java":
		return LangJava
	case ".yaml", ".yml":
		return LangYAML
	case ".toml":
		return LangTOML
	case ".json":
		return LangJSON
	case ".proto":
		return LangProtobuf
	case ".sql":
		return LangSQL
	case ".md":
		return LangMarkdown
	default:
		base := filepath.Base(path)
		if base == "go.mod" || base == "go.work" {
			return LangGo
		}
		return LangPlain
	}
}

// Severity mirrors IntelliJ inspection/diagnostic severities.
type Severity string

const (
	SeverityError       Severity = "error"
	SeverityWarning     Severity = "warning"
	SeverityWeakWarning Severity = "weak_warning"
	SeverityHint        Severity = "hint"
)

// Diagnostic attaches a tool or inspection message to edit-rebasing Anchors.
type Diagnostic struct {
	Start    text.Anchor `json:"start"`
	End      text.Anchor `json:"end"`
	Severity Severity    `json:"severity"`
	Source   string      `json:"source"`
	Code     string      `json:"code,omitempty"`
	Message  string      `json:"message"`
}

// Selection represents a primary or secondary caret + anchor selection.
type Selection struct {
	AnchorOffset int `json:"anchorOffset"`
	HeadOffset   int `json:"headOffset"`
}

// FoldRange represents a collapsed line range [StartLine+1, EndLine] (0-based).
type FoldRange struct {
	StartLine int `json:"startLine"`
	EndLine   int `json:"endLine"`
}

// BufferSnapshot is an immutable, lock-free snapshot of an open document.
// Readers (UI viewport, background indexers, refactorings) hold a value copy
// whose underlying Rope chunks are shared without copying text.
type BufferSnapshot struct {
	ID           DocID        `json:"id"`
	Path         string       `json:"path"`
	Language     LanguageID   `json:"language"`
	Revision     uint64       `json:"revision"`
	Dirty        bool         `json:"dirty"`
	Rope         text.Rope    `json:"-"`
	Selections   []Selection  `json:"selections"`
	FoldedRanges []FoldRange  `json:"foldedRanges,omitempty"`
	Diagnostics  []Diagnostic `json:"diagnostics,omitempty"`
}

// RebaseAfterEdit returns a derived BufferSnapshot with a new Rope, incremented
// Revision, Dirty=true, and rebased Diagnostics, Selections, and FoldedRanges.
func (b BufferSnapshot) RebaseAfterEdit(nextRope text.Rope, editStart, deletedBytes, insertedBytes int) BufferSnapshot {
	diags := make([]Diagnostic, len(b.Diagnostics))
	for i, d := range b.Diagnostics {
		d.Start = d.Start.Rebase(editStart, deletedBytes, insertedBytes)
		d.End = d.End.Rebase(editStart, deletedBytes, insertedBytes)
		diags[i] = d
	}
	sels := make([]Selection, len(b.Selections))
	for i, s := range b.Selections {
		a := (text.Anchor{Offset: s.AnchorOffset, Bias: text.BiasRight}).Rebase(editStart, deletedBytes, insertedBytes)
		h := (text.Anchor{Offset: s.HeadOffset, Bias: text.BiasRight}).Rebase(editStart, deletedBytes, insertedBytes)
		sels[i] = Selection{AnchorOffset: a.Offset, HeadOffset: h.Offset}
	}
	if len(sels) == 0 {
		caret := editStart + insertedBytes
		sels = []Selection{{AnchorOffset: caret, HeadOffset: caret}}
	}
	maxLine := nextRope.LineCount() - 1
	var folds []FoldRange
	for _, f := range b.FoldedRanges {
		if f.StartLine >= 0 && f.EndLine > f.StartLine && f.EndLine <= maxLine {
			folds = append(folds, f)
		}
	}
	b.Rope = nextRope
	b.Revision++
	b.Dirty = true
	b.Diagnostics = diags
	b.Selections = sels
	b.FoldedRanges = folds
	return b
}

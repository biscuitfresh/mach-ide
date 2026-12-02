// Package editorview is Mach's L4 Presentation Planner (analogous to PhotoCraft's
// `compose` crate): it transforms an immutable `doc.BufferSnapshot` into a
// virtualized `EditorDisplaySnapshot` covering only the requested viewport lines,
// ready for a 120 Hz Flutter `LeafRenderObjectWidget` / `RenderBox` to paint.
//
// Layer: L4 (depends only on L0-L3).
package editorview

import (
	"mach.dev/engine/doc"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
	"mach.dev/engine/syntax"
	"mach.dev/engine/text"
)

// GutterIconKind identifies actionable icons rendered in the editor gutter.
type GutterIconKind string

const (
	GutterNone          GutterIconKind = ""
	GutterRunMain       GutterIconKind = "run.main"
	GutterRunTest       GutterIconKind = "run.test"
	GutterRunBenchmark  GutterIconKind = "run.benchmark"
	GutterFlutterWidget GutterIconKind = "flutter.widget"
)

// DisplayLine contains everything a frontend needs to paint a single visible
// code row without holding a syntax tree or full text buffer in UI memory.
type DisplayLine struct {
	LineNumber   int                `json:"lineNumber"` // 1-based display line
	Text         string             `json:"text"`
	Tokens       []syntax.TokenSpan `json:"tokens,omitempty"`
	GutterIcon   GutterIconKind     `json:"gutterIcon,omitempty"`
	GutterTarget string             `json:"gutterTarget,omitempty"`
	HasError     bool               `json:"hasError,omitempty"`
}

// EditorDisplaySnapshot is the toolkit-agnostic viewport slice sent over RPC.
type EditorDisplaySnapshot struct {
	DocID      doc.DocID      `json:"docId"`
	Path       string         `json:"path"`
	Language   doc.LanguageID `json:"language"`
	Revision   uint64         `json:"revision"`
	Dirty      bool           `json:"dirty"`
	TotalLines int            `json:"totalLines"`
	StartLine  int            `json:"startLine"` // 0-based start line
	ActiveLine int            `json:"activeLine"`
	Lines      []DisplayLine  `json:"lines"`
}

// BuildSnapshot materializes at most maxLines starting at startLine (0-based)
// from snap. Slicing is proportional to maxLines, keeping 50,000-line buffers sub-millisecond.
func BuildSnapshot(snap doc.BufferSnapshot, startLine, maxLines int) EditorDisplaySnapshot {
	return BuildSnapshotWithTree(snap, nil, startLine, maxLines)
}

// BuildSnapshotWithTree materializes at most maxLines starting at startLine,
// preferring CST-driven syntax highlighting when tree is non-nil and falling
// back to fast lexical TokenizeLine otherwise.
func BuildSnapshotWithTree(snap doc.BufferSnapshot, tree *syntax.Tree, startLine, maxLines int) EditorDisplaySnapshot {
	total := snap.Rope.LineCount()
	if startLine < 0 {
		startLine = 0
	}
	if startLine >= total {
		startLine = max(0, total-1)
	}
	if maxLines <= 0 {
		maxLines = 80
	}
	if maxLines > 500 {
		maxLines = 500
	}
	endLine := min(total, startLine+maxLines)

	activeLine := 0
	if len(snap.Selections) > 0 {
		if lc, err := snap.Rope.ByteToLineCol(snap.Selections[0].HeadOffset); err == nil {
			activeLine = lc.Line
		}
	}

	gutterByLine := computeViewportGutter(snap, startLine, endLine)
	errLines := make(map[int]bool, len(snap.Diagnostics))
	for _, dg := range snap.Diagnostics {
		if dg.Severity == doc.SeverityError {
			if lc, err := snap.Rope.ByteToLineCol(dg.Start.Offset); err == nil {
				errLines[lc.Line] = true
			}
		}
	}

	useCST := tree != nil && tree.Root() != 0
	lines := make([]DisplayLine, 0, endLine-startLine)
	for ln := startLine; ln < endLine; ln++ {
		txt, _ := snap.Rope.LineText(ln)
		g := gutterByLine[ln+1]
		var tokens []syntax.TokenSpan
		if useCST {
			if lineStart, err := snap.Rope.LineColToByte(text.LineCol{Line: ln, Col: 0}); err == nil {
				tokens = tree.HighlightLine(uint32(lineStart), uint32(lineStart+len(txt)), txt)
			}
		}
		if len(tokens) == 0 && len(txt) > 0 {
			tokens = syntax.TokenizeLine(snap.Language, txt)
		}
		lines = append(lines, DisplayLine{
			LineNumber:   ln + 1,
			Text:         txt,
			Tokens:       tokens,
			GutterIcon:   g.icon,
			GutterTarget: g.name,
			HasError:     errLines[ln],
		})
	}

	return EditorDisplaySnapshot{
		DocID:      snap.ID,
		Path:       snap.Path,
		Language:   snap.Language,
		Revision:   snap.Revision,
		Dirty:      snap.Dirty,
		TotalLines: total,
		StartLine:  startLine,
		ActiveLine: activeLine,
		Lines:      lines,
	}
}

type gutterEntry struct {
	icon GutterIconKind
	name string
}

func computeViewportGutter(snap doc.BufferSnapshot, startLine, endLine int) map[int]gutterEntry {
	out := make(map[int]gutterEntry)
	// Avoid full-file AST scans on multi-megabyte buffers (> 256 KiB); M2 CST handles arbitrary sizes incrementally.
	if snap.Rope.ByteLen() > 256<<10 {
		return out
	}
	switch snap.Language {
	case doc.LangGo:
		targets, _, _ := langgo.InspectSource(snap.Path, snap.Rope.String())
		for _, t := range targets {
			if t.Line-1 < startLine || t.Line-1 >= endLine {
				continue
			}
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
			if t.Line-1 < startLine || t.Line-1 >= endLine {
				continue
			}
			kind := GutterRunTest
			switch t.Kind {
			case langflutter.TargetDartMain:
				kind = GutterRunMain
			case langflutter.TargetWidget:
				kind = GutterFlutterWidget
			}
			out[t.Line] = gutterEntry{icon: kind, name: t.Name}
		}
	}
	return out
}

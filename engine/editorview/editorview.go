// Package editorview is Mach's L4 Presentation Planner (analogous to PhotoCraft's
// `compose` crate): it transforms an immutable `doc.BufferSnapshot` + CST into a
// virtualized `EditorDisplaySnapshot` covering only the requested viewport lines,
// including multi-cursor selections, code folding, and soft-wrap rows for a
// 120 Hz Flutter `LeafRenderObjectWidget` / `RenderBox` to paint.
//
// Layer: L4 (depends only on L0-L3).
package editorview

import (
	"unicode/utf8"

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

// SelectionView projects a buffer Selection into line/col coordinates so the
// frontend paints multi-cursor carets and rectangular selections without owning
// text-buffer geometry.
type SelectionView struct {
	AnchorLine   int `json:"anchorLine"` // 0-based logical line
	AnchorCol    int `json:"anchorCol"`  // byte col within logical line
	HeadLine     int `json:"headLine"`   // 0-based logical line
	HeadCol      int `json:"headCol"`    // byte col within logical line
	AnchorOffset int `json:"anchorOffset"`
	HeadOffset   int `json:"headOffset"`
}

// DiagnosticSpan projects an edit-rebasing doc.Diagnostic onto column bounds
// within a single visual DisplayLine for squiggle rendering and hover tooltips.
type DiagnosticSpan struct {
	StartCol int    `json:"startCol"`
	EndCol   int    `json:"endCol"`
	Severity string `json:"severity"` // "error" | "warning" | "info"
	Source   string `json:"source,omitempty"`
	Message  string `json:"message"`
}

// DisplayLine contains everything a frontend needs to paint a single visible
// visual row without holding a syntax tree or full text buffer in UI memory.
type DisplayLine struct {
	LineNumber          int                `json:"lineNumber"` // 1-based logical line
	WrapSegment         int                `json:"wrapSegment,omitempty"`
	ByteOffsetStart     int                `json:"byteOffsetStart"` // document byte offset at col 0 of this row
	ColOffsetStart      int                `json:"colOffsetStart,omitempty"`
	Text                string             `json:"text"`
	Tokens              []syntax.TokenSpan `json:"tokens,omitempty"`
	Diagnostics         []DiagnosticSpan   `json:"diagnostics,omitempty"`
	GutterIcon          GutterIconKind     `json:"gutterIcon,omitempty"`
	GutterTarget        string             `json:"gutterTarget,omitempty"`
	HasError            bool               `json:"hasError,omitempty"`
	HasBreakpoint       bool               `json:"hasBreakpoint,omitempty"`
	BreakpointCondition string             `json:"breakpointCondition,omitempty"`
	Coverage            string             `json:"coverage,omitempty"`   // "covered" | "uncovered"
	InlineHint          string             `json:"inlineHint,omitempty"` // e.g. pprof CPU/alloc hint
	Foldable            bool               `json:"foldable,omitempty"`
	Folded              bool               `json:"folded,omitempty"`
	FoldHiddenLines     int                `json:"foldHiddenLines,omitempty"`
}

// EditorDisplaySnapshot is the toolkit-agnostic viewport slice sent over RPC.
type EditorDisplaySnapshot struct {
	DocID          doc.DocID       `json:"docId"`
	Path           string          `json:"path"`
	Language       doc.LanguageID  `json:"language"`
	Revision       uint64          `json:"revision"`
	Dirty          bool            `json:"dirty"`
	TotalLines     int             `json:"totalLines"`
	StartLine      int             `json:"startLine"` // 0-based start logical line
	ActiveLine     int             `json:"activeLine"`
	SoftWrapColumn int             `json:"softWrapColumn,omitempty"`
	Selections     []SelectionView `json:"selections,omitempty"`
	Lines          []DisplayLine   `json:"lines"`
}

// Options configures optional display planning features (soft-wrap width, breakpoints, coverage & pprof hints).
type Options struct {
	SoftWrapColumn  int
	BreakpointLines map[int]string // 1-based line -> condition ("" if unconditional)
	CoverageLines   map[int]string // 1-based line -> "covered" | "uncovered"
	ProfileHints    map[int]string // 1-based line -> inline CPU/alloc annotation label
}

// BuildSnapshot materializes at most maxLines starting at startLine (0-based)
// from snap without CST or soft wrap.
func BuildSnapshot(snap doc.BufferSnapshot, startLine, maxLines int) EditorDisplaySnapshot {
	return BuildSnapshotWithOptions(snap, nil, startLine, maxLines, Options{})
}

// BuildSnapshotWithTree materializes at most maxLines using CST highlighting.
func BuildSnapshotWithTree(snap doc.BufferSnapshot, tree *syntax.Tree, startLine, maxLines int) EditorDisplaySnapshot {
	return BuildSnapshotWithOptions(snap, tree, startLine, maxLines, Options{})
}

// BuildSnapshotWithOptions materializes a bounded visual viewport supporting
// CST syntax highlighting, code folding, soft wrapping, and multi-cursor projections.
func BuildSnapshotWithOptions(
	snap doc.BufferSnapshot,
	tree *syntax.Tree,
	startLine, maxLines int,
	opts Options,
) EditorDisplaySnapshot {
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

	selViews := make([]SelectionView, 0, len(snap.Selections))
	activeLine := 0
	for i, sel := range snap.Selections {
		aLC, _ := snap.Rope.ByteToLineCol(clampOffset(sel.AnchorOffset, snap.Rope.ByteLen()))
		hLC, _ := snap.Rope.ByteToLineCol(clampOffset(sel.HeadOffset, snap.Rope.ByteLen()))
		if i == 0 {
			activeLine = hLC.Line
		}
		selViews = append(selViews, SelectionView{
			AnchorLine:   aLC.Line,
			AnchorCol:    aLC.Col,
			HeadLine:     hLC.Line,
			HeadCol:      hLC.Col,
			AnchorOffset: sel.AnchorOffset,
			HeadOffset:   sel.HeadOffset,
		})
	}

	foldByStart := make(map[int]doc.FoldRange, len(snap.FoldedRanges))
	for _, fr := range snap.FoldedRanges {
		foldByStart[fr.StartLine] = fr
	}

	// Estimate logical end line conservatively to compute gutter & foldable blocks.
	scanEnd := min(total, startLine+maxLines*2)
	gutterByLine := computeViewportGutter(snap, startLine, scanEnd)
	foldableStarts := DiscoverFoldRanges(snap.Rope, tree, startLine, scanEnd)

	var errLines map[int]bool
	var diagByLine map[int][]DiagnosticSpan
	if len(snap.Diagnostics) > 0 {
		errLines = make(map[int]bool, len(snap.Diagnostics))
		diagByLine = make(map[int][]DiagnosticSpan, len(snap.Diagnostics))
		docBytes := snap.Rope.ByteLen()
		for _, dg := range snap.Diagnostics {
			sOff := clampOffset(dg.Start.Offset, docBytes)
			eOff := clampOffset(dg.End.Offset, docBytes)
			if eOff < sOff {
				eOff = sOff
			}
			sLC, err := snap.Rope.ByteToLineCol(sOff)
			if err != nil {
				continue
			}
			eLC, err2 := snap.Rope.ByteToLineCol(eOff)
			if err2 != nil {
				eLC = sLC
			}
			if dg.Severity == doc.SeverityError {
				errLines[sLC.Line] = true
			}
			sev := "info"
			switch dg.Severity {
			case doc.SeverityError:
				sev = "error"
			case doc.SeverityWarning, doc.SeverityWeakWarning:
				sev = "warning"
			}
			endCol := eLC.Col
			if eLC.Line > sLC.Line {
				if lt, ltErr := snap.Rope.LineText(sLC.Line); ltErr == nil {
					endCol = len(lt)
				}
			}
			if endCol <= sLC.Col {
				endCol = sLC.Col + 1
			}
			diagByLine[sLC.Line] = append(diagByLine[sLC.Line], DiagnosticSpan{
				StartCol: sLC.Col,
				EndCol:   endCol,
				Severity: sev,
				Source:   dg.Source,
				Message:  dg.Message,
			})
		}
	}

	useCST := tree != nil && tree.Root() != 0
	lines := make([]DisplayLine, 0, maxLines)

	for ln := startLine; ln < total && len(lines) < maxLines; ln++ {
		if isHiddenByFold(ln, snap.FoldedRanges) {
			continue
		}
		txt, _ := snap.Rope.LineText(ln)
		lineByteStart, _ := snap.Rope.LineColToByte(text.LineCol{Line: ln, Col: 0})
		g := gutterByLine[ln+1]

		var tokens []syntax.TokenSpan
		if useCST {
			tokens = tree.HighlightLine(uint32(lineByteStart), uint32(lineByteStart+len(txt)), txt)
		}
		if len(tokens) == 0 && len(txt) > 0 {
			tokens = syntax.TokenizeLine(snap.Language, txt)
		}

		_, canFold := foldableStarts[ln]
		fr, isFolded := foldByStart[ln]
		hiddenCount := 0
		if isFolded {
			canFold = true
			hiddenCount = fr.EndLine - fr.StartLine
		}

		bpCond, hasBP := opts.BreakpointLines[ln+1]
		covState := opts.CoverageLines[ln+1]
		profHint := opts.ProfileHints[ln+1]

		var lineDiags []DiagnosticSpan
		if diagByLine != nil {
			lineDiags = diagByLine[ln]
		}
		if opts.SoftWrapColumn <= 0 || len(txt) <= opts.SoftWrapColumn {
			lines = append(lines, DisplayLine{
				LineNumber:          ln + 1,
				ByteOffsetStart:     lineByteStart,
				Text:                txt,
				Tokens:              tokens,
				Diagnostics:         lineDiags,
				GutterIcon:          g.icon,
				GutterTarget:        g.name,
				HasError:            errLines[ln],
				HasBreakpoint:       hasBP,
				BreakpointCondition: bpCond,
				Coverage:            covState,
				InlineHint:          profHint,
				Foldable:            canFold,
				Folded:              isFolded,
				FoldHiddenLines:     hiddenCount,
			})
		} else {
			segments := wrapLineSegments(txt, tokens, opts.SoftWrapColumn)
			for segIdx, seg := range segments {
				if len(lines) >= maxLines {
					break
				}
				var segDiags []DiagnosticSpan
				if len(lineDiags) > 0 {
					segEnd := seg.colStart + len(seg.text)
					for _, ds := range lineDiags {
						if ds.EndCol <= seg.colStart || ds.StartCol >= segEnd {
							continue
						}
						segDiags = append(segDiags, DiagnosticSpan{
							StartCol: max(ds.StartCol, seg.colStart) - seg.colStart,
							EndCol:   min(ds.EndCol, segEnd) - seg.colStart,
							Severity: ds.Severity,
							Source:   ds.Source,
							Message:  ds.Message,
						})
					}
				}
				row := DisplayLine{
					LineNumber:      ln + 1,
					WrapSegment:     segIdx,
					ByteOffsetStart: lineByteStart + seg.colStart,
					ColOffsetStart:  seg.colStart,
					Text:            seg.text,
					Tokens:          seg.tokens,
					Diagnostics:     segDiags,
					HasError:        errLines[ln],
				}
				if segIdx == 0 {
					row.GutterIcon = g.icon
					row.GutterTarget = g.name
					row.HasBreakpoint = hasBP
					row.BreakpointCondition = bpCond
					row.Coverage = covState
					row.InlineHint = profHint
					row.Foldable = canFold
					row.Folded = isFolded
					row.FoldHiddenLines = hiddenCount
				}
				lines = append(lines, row)
			}
		}

		if isFolded && fr.EndLine > ln {
			ln = fr.EndLine
		}
	}

	return EditorDisplaySnapshot{
		DocID:          snap.ID,
		Path:           snap.Path,
		Language:       snap.Language,
		Revision:       snap.Revision,
		Dirty:          snap.Dirty,
		TotalLines:     total,
		StartLine:      startLine,
		ActiveLine:     activeLine,
		SoftWrapColumn: opts.SoftWrapColumn,
		Selections:     selViews,
		Lines:          lines,
	}
}

// DiscoverFoldRanges returns a map from 0-based startLine -> FoldRange for
// collapsible multi-line CST blocks overlapping [startLine, endLine).
func DiscoverFoldRanges(rp text.Rope, tree *syntax.Tree, startLine, endLine int) map[int]doc.FoldRange {
	out := make(map[int]doc.FoldRange)
	if tree == nil || tree.Root() == 0 {
		return out
	}
	vpStart, err := rp.LineColToByte(text.LineCol{Line: max(0, startLine), Col: 0})
	if err != nil {
		vpStart = 0
	}
	lastLine := min(rp.LineCount()-1, max(startLine, endLine))
	vpEnd := rp.ByteLen()
	if off, err := rp.LineColToByte(text.LineCol{Line: lastLine, Col: 0}); err == nil {
		if lt, ltErr := rp.LineText(lastLine); ltErr == nil {
			vpEnd = min(rp.ByteLen(), off+len(lt))
		}
	}

	for id := syntax.NodeID(1); int(id) < len(tree.Nodes); id++ {
		n := tree.Nodes[id]
		if !n.Named || int(n.EndByte) <= vpStart || int(n.StartByte) > vpEnd {
			continue
		}
		if !isFoldableKind(tree.KindOf(id)) {
			continue
		}
		sLC, err1 := rp.ByteToLineCol(int(n.StartByte))
		eLC, err2 := rp.ByteToLineCol(int(n.EndByte))
		if err1 != nil || err2 != nil || eLC.Line <= sLC.Line {
			continue
		}
		if existing, ok := out[sLC.Line]; !ok || eLC.Line > existing.EndLine {
			out[sLC.Line] = doc.FoldRange{StartLine: sLC.Line, EndLine: eLC.Line}
		}
	}
	return out
}

func isFoldableKind(kind string) bool {
	switch kind {
	case "block",
		"function_declaration",
		"method_declaration",
		"func_literal",
		"struct_type",
		"interface_type",
		"import_spec_list",
		"class_definition",
		"class_body",
		"function_body",
		"enum_declaration",
		"message_body",
		"service",
		"object",
		"array",
		"block_mapping":
		return true
	default:
		return false
	}
}

func isHiddenByFold(line int, folds []doc.FoldRange) bool {
	for _, fr := range folds {
		if line > fr.StartLine && line <= fr.EndLine {
			return true
		}
	}
	return false
}

type wrappedSegment struct {
	colStart int
	text     string
	tokens   []syntax.TokenSpan
}

func wrapLineSegments(line string, tokens []syntax.TokenSpan, maxCols int) []wrappedSegment {
	var segs []wrappedSegment
	col := 0
	for col < len(line) {
		end := min(len(line), col+maxCols)
		for end > col && end < len(line) && !utf8.RuneStart(line[end]) {
			end--
		}
		if end == col {
			_, w := utf8.DecodeRuneInString(line[col:])
			end = min(len(line), col+max(1, w))
		}
		var segTokens []syntax.TokenSpan
		for _, tok := range tokens {
			if tok.EndCol <= col || tok.StartCol >= end {
				continue
			}
			s := max(tok.StartCol, col) - col
			e := min(tok.EndCol, end) - col
			if e > s {
				segTokens = append(segTokens, syntax.TokenSpan{StartCol: s, EndCol: e, Kind: tok.Kind})
			}
		}
		segs = append(segs, wrappedSegment{
			colStart: col,
			text:     line[col:end],
			tokens:   segTokens,
		})
		col = end
	}
	return segs
}

func clampOffset(off, limit int) int {
	if off < 0 {
		return 0
	}
	if off > limit {
		return limit
	}
	return off
}

type gutterEntry struct {
	icon GutterIconKind
	name string
}

func computeViewportGutter(snap doc.BufferSnapshot, startLine, endLine int) map[int]gutterEntry {
	out := make(map[int]gutterEntry)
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

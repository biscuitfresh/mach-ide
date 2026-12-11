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

// GitGutterMark identifies a Git working-tree diff marker on one 1-based line.
type GitGutterMark struct {
	Kind      string `json:"kind"`      // "added" | "modified" | "deleted"
	HunkIndex int    `json:"hunkIndex"` // 0-based hunk index in vcs.FileDiffResult.Hunks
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
	IsDebugActiveLine   bool               `json:"isDebugActiveLine,omitempty"`
	DebugInlineValues   string             `json:"debugInlineValues,omitempty"`
	GitChangeKind       string             `json:"gitChangeKind,omitempty"`
	GitHunkIndex        int                `json:"gitHunkIndex,omitempty"`
	HasBookmark         bool               `json:"hasBookmark,omitempty"`
	BookmarkMnemonic    string             `json:"bookmarkMnemonic,omitempty"`
	Coverage            string             `json:"coverage,omitempty"`   // "covered" | "uncovered"
	InlineHint          string             `json:"inlineHint,omitempty"` // e.g. pprof CPU/alloc hint
	InlayHints          []InlayHintSpan    `json:"inlayHints,omitempty"` // LSP or inferred parameter/type hints
	Foldable            bool               `json:"foldable,omitempty"`
	Folded              bool               `json:"folded,omitempty"`
	FoldHiddenLines     int                `json:"foldHiddenLines,omitempty"`
}

// EditorDisplaySnapshot is the toolkit-agnostic viewport slice sent over RPC.
type EditorDisplaySnapshot struct {
	DocID           doc.DocID        `json:"docId"`
	Path            string           `json:"path"`
	Language        doc.LanguageID   `json:"language"`
	Revision        uint64           `json:"revision"`
	Dirty           bool             `json:"dirty"`
	TotalLines      int              `json:"totalLines"`
	StartLine       int              `json:"startLine"` // 0-based start logical line
	ActiveLine      int              `json:"activeLine"`
	SoftWrapColumn  int              `json:"softWrapColumn,omitempty"`
	Selections      []SelectionView  `json:"selections,omitempty"`
	StickyScopes    []StickyScope    `json:"stickyScopes,omitempty"`
	OverviewMarkers []OverviewMarker `json:"overviewMarkers,omitempty"`
	Lines           []DisplayLine    `json:"lines"`
}

// Options configures optional display planning features (soft-wrap width, breakpoints, debug frame, git gutter, bookmarks, coverage & pprof hints).
type Options struct {
	SoftWrapColumn    int
	BreakpointLines   map[int]string        // 1-based line -> condition ("" if unconditional)
	DebugActiveLine   int                   // 1-based line currently paused in debugger (0 if none)
	DebugInlineValues map[int]string        // 1-based line -> inline debug variable annotations
	GitGutterLines    map[int]GitGutterMark // 1-based line -> Git diff marker + hunk index
	BookmarkLines     map[int]string        // 1-based line -> mnemonic ("0".."9" or "" for unmarked)
	CoverageLines     map[int]string        // 1-based line -> "covered" | "uncovered"
	ProfileHints      map[int]string        // 1-based line -> inline CPU/alloc annotation label
	InlayHints        map[int][]InlayHintSpan // 1-based line -> LSP / inferred inline hints

	// Cache, when non-nil, memoizes whole-buffer gutter inspection and the
	// foldable-node list across snapshots of an unchanged document.
	Cache *Cache

	// AllowStaleGutter, when true and Cache already holds gutter targets for
	// snap.ID, returns the cached targets immediately and refreshes them in
	// the background (debounced) so typing keystrokes never block on full-file
	// go/ast or Dart parsing.
	AllowStaleGutter bool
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
	gutterByLine := opts.Cache.gutterForMode(snap, opts.AllowStaleGutter)
	foldableStarts := discoverFolds(opts.Cache.foldCandidatesFor(snap.ID, tree), snap.Rope, startLine, scanEnd)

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
		if snap.Language == doc.LangMarkdown && len(txt) > 0 {
			// Preserve fenced code block bodies highlighted as TokenString by the CST;
			// enhance headings, bold, inline code, links, and tables with inline Markdown tokens.
			isCodeFenceBody := len(tokens) == 1 && tokens[0].Kind == syntax.TokenString
			if !isCodeFenceBody {
				tokens = syntax.TokenizeMarkdownLine(txt)
			}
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
		isDebugActive := opts.DebugActiveLine > 0 && opts.DebugActiveLine == ln+1
		debugInline := opts.DebugInlineValues[ln+1]
		gitMark := opts.GitGutterLines[ln+1]
		bmMnemonic, hasBookmark := opts.BookmarkLines[ln+1]
		covState := opts.CoverageLines[ln+1]
		profHint := opts.ProfileHints[ln+1]

		var lineDiags []DiagnosticSpan
		if diagByLine != nil {
			lineDiags = diagByLine[ln]
		}
		var lineInlays []InlayHintSpan
		if opts.InlayHints != nil {
			lineInlays = opts.InlayHints[ln+1]
		}
		if len(lineInlays) == 0 && (snap.Language == doc.LangGo || snap.Language == doc.LangJava || snap.Language == doc.LangDart) {
			if fallback := InferFallbackInlayHints(snap.Language, []string{txt}, ln+1); len(fallback[ln+1]) > 0 {
				lineInlays = fallback[ln+1]
			}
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
				IsDebugActiveLine:   isDebugActive,
				DebugInlineValues:   debugInline,
				GitChangeKind:       gitMark.Kind,
				GitHunkIndex:        gitMark.HunkIndex,
				HasBookmark:         hasBookmark,
				BookmarkMnemonic:    bmMnemonic,
				Coverage:            covState,
				InlineHint:          profHint,
				InlayHints:          lineInlays,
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
					LineNumber:        ln + 1,
					WrapSegment:       segIdx,
					ByteOffsetStart:   lineByteStart + seg.colStart,
					ColOffsetStart:    seg.colStart,
					Text:              seg.text,
					Tokens:            seg.tokens,
					Diagnostics:       segDiags,
					HasError:          errLines[ln],
					IsDebugActiveLine: isDebugActive,
				}
				if segIdx == 0 {
					row.GutterIcon = g.icon
					row.GutterTarget = g.name
					row.HasBreakpoint = hasBP
					row.BreakpointCondition = bpCond
					row.DebugInlineValues = debugInline
					row.GitChangeKind = gitMark.Kind
					row.GitHunkIndex = gitMark.HunkIndex
					row.HasBookmark = hasBookmark
					row.BookmarkMnemonic = bmMnemonic
					row.Coverage = covState
					row.InlineHint = profHint
					row.InlayHints = lineInlays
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
		DocID:           snap.ID,
		Path:            snap.Path,
		Language:        snap.Language,
		Revision:        snap.Revision,
		Dirty:           snap.Dirty,
		TotalLines:      total,
		StartLine:       startLine,
		ActiveLine:      activeLine,
		SoftWrapColumn:  opts.SoftWrapColumn,
		Selections:      selViews,
		StickyScopes:    computeStickyScopes(snap.Rope, snap.Language, startLine),
		OverviewMarkers: collectOverviewMarkers(snap, opts),
		Lines:           lines,
	}
}

// DiscoverFoldRanges returns a map from 0-based startLine -> FoldRange for
// collapsible multi-line CST blocks overlapping [startLine, endLine).
func DiscoverFoldRanges(rp text.Rope, tree *syntax.Tree, startLine, endLine int) map[int]doc.FoldRange {
	return discoverFolds(collectFoldCandidates(tree), rp, startLine, endLine)
}

// discoverFolds resolves the foldable candidates overlapping the viewport to
// line ranges. Only candidates that overlap pay for line/column lookups.
func discoverFolds(cands []foldCandidate, rp text.Rope, startLine, endLine int) map[int]doc.FoldRange {
	out := make(map[int]doc.FoldRange)
	if len(cands) == 0 {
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

	for _, c := range cands {
		if int(c.end) <= vpStart || int(c.start) > vpEnd {
			continue
		}
		sLC, err1 := rp.ByteToLineCol(int(c.start))
		eLC, err2 := rp.ByteToLineCol(int(c.end))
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
		"constructor_declaration",
		"constructor_body",
		"func_literal",
		"struct_type",
		"interface_type",
		"import_spec_list",
		"class_definition",
		"class_declaration",
		"class_body",
		"interface_declaration",
		"interface_body",
		"enum_declaration",
		"enum_body",
		"record_declaration",
		"switch_block",
		"function_body",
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

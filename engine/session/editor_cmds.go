package session

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/ops"
	"mach.dev/engine/text"
	"mach.dev/engine/vfs"
)

func registerEditorAndDockCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "editor.setSelections",
		Summary:     "Replace active multi-cursor selections on an open document (validated to UTF-8 rune boundaries)",
		ParamSchema: `{"docId": "string", "selections": [{"anchorOffset": "int", "headOffset": "int"}]}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID      string          `json:"docId"`
				Selections []doc.Selection `json:"selections"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if len(p.Selections) == 0 || len(p.Selections) > 2000 {
				return nil, fmt.Errorf("%w: selections must contain 1..2000 entries", ErrInvalidParams)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			normalized, err := normalizeSelections(snap.Rope, p.Selections)
			if err != nil {
				return nil, err
			}
			snap.Selections = normalized
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			return map[string]any{
				"docId":      snap.ID,
				"selections": snap.Selections,
				"count":      len(snap.Selections),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.addCursor",
		Summary:     "Add a secondary caret at (line, col) or byte offset without losing existing cursors",
		ParamSchema: `{"docId": "string", "line": "optional int", "col": "optional int", "offset": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID  string `json:"docId"`
				Line   *int   `json:"line"`
				Col    *int   `json:"col"`
				Offset *int   `json:"offset"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Offset == nil && p.Line == nil {
				return nil, fmt.Errorf("%w: offset or line is required", ErrInvalidParams)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			var off int
			if p.Offset != nil {
				if *p.Offset < 0 || *p.Offset > snap.Rope.ByteLen() {
					return nil, fmt.Errorf("%w: offset out of bounds", ErrInvalidParams)
				}
				off = alignRuneBoundary(snap.Rope, *p.Offset)
			} else {
				line := *p.Line
				if line < 0 || line >= snap.Rope.LineCount() {
					return nil, fmt.Errorf("%w: line out of bounds", ErrInvalidParams)
				}
				col := 0
				if p.Col != nil {
					if *p.Col < 0 {
						return nil, fmt.Errorf("%w: col must be non-negative", ErrInvalidParams)
					}
					col = *p.Col
				}
				off = clampLineColToByte(snap.Rope, line, col)
			}

			next := append([]doc.Selection(nil), snap.Selections...)
			next = append(next, doc.Selection{AnchorOffset: off, HeadOffset: off})
			if len(next) > 2000 {
				return nil, fmt.Errorf("%w: too many cursors", ErrInvalidParams)
			}
			normalized, err := normalizeSelections(snap.Rope, next)
			if err != nil {
				return nil, err
			}
			snap.Selections = normalized
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			return map[string]any{
				"docId":      snap.ID,
				"selections": snap.Selections,
				"count":      len(snap.Selections),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.rectangularSelect",
		Summary:     "Create a rectangular / column selection across [startLine..endLine] between startCol and endCol",
		ParamSchema: `{"docId": "string", "startLine": "int", "startCol": "int", "endLine": "int", "endCol": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID     string `json:"docId"`
				StartLine int    `json:"startLine"`
				StartCol  int    `json:"startCol"`
				EndLine   int    `json:"endLine"`
				EndCol    int    `json:"endCol"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.StartLine < 0 || p.EndLine < 0 || p.StartCol < 0 || p.EndCol < 0 {
				return nil, fmt.Errorf("%w: line and col coordinates must be non-negative", ErrInvalidParams)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			totalLines := snap.Rope.LineCount()
			loLine := min(p.StartLine, p.EndLine)
			hiLine := max(p.StartLine, p.EndLine)
			if loLine >= totalLines {
				return nil, fmt.Errorf("%w: startLine out of bounds", ErrInvalidParams)
			}
			if hiLine >= totalLines {
				hiLine = totalLines - 1
			}
			if hiLine-loLine+1 > 2000 {
				return nil, fmt.Errorf("%w: rectangular selection exceeds 2000 lines", ErrInvalidParams)
			}

			sels := make([]doc.Selection, 0, hiLine-loLine+1)
			for ln := loLine; ln <= hiLine; ln++ {
				aOff := clampLineColToByte(snap.Rope, ln, p.StartCol)
				hOff := clampLineColToByte(snap.Rope, ln, p.EndCol)
				sels = append(sels, doc.Selection{AnchorOffset: aOff, HeadOffset: hOff})
			}
			snap.Selections = sels
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			return map[string]any{
				"docId":      snap.ID,
				"selections": snap.Selections,
				"count":      len(snap.Selections),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.typeText",
		Summary:     "Insert or replace text across all active cursors/selections as a single atomic undoable Transaction",
		ParamSchema: `{"docId": "string", "text": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Text  string `json:"text"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if !utf8.ValidString(p.Text) {
				return nil, fmt.Errorf("%w: text must be valid UTF-8", ErrInvalidParams)
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(before)
			after, singleEdit, err := applyMultiCursorReplace(before, sels, p.Text)
			if err != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.docs[before.ID] = after
			if singleEdit.valid {
				s.rebaseBreakpointsLocked(after, singleEdit.start, singleEdit.deleted, singleEdit.inserted)
				s.applySyntaxEditLocked(before, after, singleEdit.start, singleEdit.deleted, singleEdit.inserted)
			} else {
				s.rebuildSyntaxTreeLocked(after)
			}
			s.history.Push(ops.Transaction{
				Label: "Type Text",
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()
			s.syncDocToLSP(after)

			_ = s.fsys.SaveRecovery(vfs.RecoveryEntry{
				DocID:    string(after.ID),
				Path:     after.Path,
				Revision: after.Revision,
				SavedAt:  time.Now().UTC(),
				Content:  after.Rope.String(),
			})
			return map[string]any{
				"docId":      after.ID,
				"revision":   after.Revision,
				"bytes":      after.Rope.ByteLen(),
				"selections": after.Selections,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.backspace",
		Summary:     "Delete active selections or one UTF-8 rune before each caret as one atomic undoable Transaction",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(before)
			ranges := make([]doc.Selection, 0, len(sels))
			for _, sel := range sels {
				lo := min(sel.AnchorOffset, sel.HeadOffset)
				hi := max(sel.AnchorOffset, sel.HeadOffset)
				if lo == hi {
					if lo > 0 {
						lo = prevRuneOffset(before.Rope, lo)
					}
				}
				ranges = append(ranges, doc.Selection{AnchorOffset: lo, HeadOffset: hi})
			}
			after, singleEdit, err := applyMultiCursorReplace(before, ranges, "")
			if err != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			changed := after.Rope.ByteLen() != before.Rope.ByteLen()
			if changed {
				s.docs[before.ID] = after
				if singleEdit.valid {
					s.rebaseBreakpointsLocked(after, singleEdit.start, singleEdit.deleted, singleEdit.inserted)
					s.applySyntaxEditLocked(before, after, singleEdit.start, singleEdit.deleted, singleEdit.inserted)
				} else {
					s.rebuildSyntaxTreeLocked(after)
				}
				s.history.Push(ops.Transaction{
					Label: "Backspace",
					Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
				})
			}
			s.mu.Unlock()
			if changed {
				s.syncDocToLSP(after)
			}

			if changed {
				_ = s.fsys.SaveRecovery(vfs.RecoveryEntry{
					DocID:    string(after.ID),
					Path:     after.Path,
					Revision: after.Revision,
					SavedAt:  time.Now().UTC(),
					Content:  after.Rope.String(),
				})
			}
			return map[string]any{
				"docId":      after.ID,
				"revision":   after.Revision,
				"bytes":      after.Rope.ByteLen(),
				"selections": after.Selections,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.moveCursor",
		Summary:     "Move all active cursors by direction (left|right|up|down|home|end|wordLeft|wordRight|docStart|docEnd|pageUp|pageDown) with optional selection extension",
		ParamSchema: `{"docId": "string", "direction": "left|right|up|down|home|end|wordLeft|wordRight|docStart|docEnd|pageUp|pageDown", "extend": "optional bool", "pageLines": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID     string `json:"docId"`
				Direction string `json:"direction"`
				Extend    bool   `json:"extend"`
				PageLines int    `json:"pageLines"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			switch p.Direction {
			case "left", "right", "up", "down", "home", "end",
				"wordLeft", "wordRight", "docStart", "docEnd", "pageUp", "pageDown":
			default:
				return nil, fmt.Errorf("%w: unsupported direction %q", ErrInvalidParams, p.Direction)
			}
			pageStep := p.PageLines
			if pageStep <= 0 {
				pageStep = 30
			}
			if pageStep > 500 {
				pageStep = 500
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(snap)
			moved := make([]doc.Selection, 0, len(sels))
			for _, sel := range sels {
				head := clampInt(sel.HeadOffset, 0, snap.Rope.ByteLen())
				nextHead := head
				switch p.Direction {
				case "left":
					if !p.Extend && sel.AnchorOffset != sel.HeadOffset {
						nextHead = min(sel.AnchorOffset, sel.HeadOffset)
					} else {
						nextHead = prevRuneOffset(snap.Rope, head)
					}
				case "right":
					if !p.Extend && sel.AnchorOffset != sel.HeadOffset {
						nextHead = max(sel.AnchorOffset, sel.HeadOffset)
					} else {
						nextHead = nextRuneOffset(snap.Rope, head)
					}
				case "wordLeft":
					nextHead = prevWordOffset(snap.Rope, head)
				case "wordRight":
					nextHead = nextWordOffset(snap.Rope, head)
				case "up":
					lc, _ := snap.Rope.ByteToLineCol(head)
					if lc.Line > 0 {
						nextHead = clampLineColToByte(snap.Rope, lc.Line-1, lc.Col)
					} else {
						nextHead = 0
					}
				case "down":
					lc, _ := snap.Rope.ByteToLineCol(head)
					if lc.Line+1 < snap.Rope.LineCount() {
						nextHead = clampLineColToByte(snap.Rope, lc.Line+1, lc.Col)
					} else {
						nextHead = snap.Rope.ByteLen()
					}
				case "pageUp":
					lc, _ := snap.Rope.ByteToLineCol(head)
					target := max(0, lc.Line-pageStep)
					nextHead = clampLineColToByte(snap.Rope, target, lc.Col)
				case "pageDown":
					lc, _ := snap.Rope.ByteToLineCol(head)
					target := min(max(0, snap.Rope.LineCount()-1), lc.Line+pageStep)
					nextHead = clampLineColToByte(snap.Rope, target, lc.Col)
				case "home":
					lc, _ := snap.Rope.ByteToLineCol(head)
					nextHead = smartHomeOffset(snap.Rope, lc.Line, lc.Col)
				case "end":
					lc, _ := snap.Rope.ByteToLineCol(head)
					lt, _ := snap.Rope.LineText(lc.Line)
					nextHead = clampLineColToByte(snap.Rope, lc.Line, len(lt))
				case "docStart":
					nextHead = 0
				case "docEnd":
					nextHead = snap.Rope.ByteLen()
				}
				anchor := nextHead
				if p.Extend {
					anchor = sel.AnchorOffset
				}
				moved = append(moved, doc.Selection{AnchorOffset: anchor, HeadOffset: nextHead})
			}
			normalized, err := normalizeSelections(snap.Rope, moved)
			if err != nil {
				return nil, err
			}
			snap.Selections = normalized
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			return map[string]any{
				"docId":      snap.ID,
				"selections": snap.Selections,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.toggleFold",
		Summary:     "Fold or unfold the CST block starting at a 0-based logical line",
		ParamSchema: `{"docId": "string", "line": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Line  int    `json:"line"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Line < 0 {
				return nil, fmt.Errorf("%w: line must be non-negative", ErrInvalidParams)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			if p.Line >= snap.Rope.LineCount() {
				return nil, fmt.Errorf("%w: line out of bounds", ErrInvalidParams)
			}

			// If already folded, unfold it.
			for i, fr := range snap.FoldedRanges {
				if fr.StartLine == p.Line {
					next := make([]doc.FoldRange, 0, len(snap.FoldedRanges)-1)
					next = append(next, snap.FoldedRanges[:i]...)
					next = append(next, snap.FoldedRanges[i+1:]...)
					snap.FoldedRanges = next
					s.docs[snap.ID] = snap
					return map[string]any{
						"docId":        snap.ID,
						"line":         p.Line,
						"folded":       false,
						"foldedRanges": snap.FoldedRanges,
					}, nil
				}
			}

			inc := s.syntaxTrees[snap.ID]
			if inc == nil {
				s.rebuildSyntaxTreeLocked(snap)
				inc = s.syntaxTrees[snap.ID]
			}
			ranges := editorview.DiscoverFoldRanges(snap.Rope, inc.Snapshot(), p.Line, p.Line+2)
			fr, foldable := ranges[p.Line]
			if !foldable {
				return map[string]any{
					"docId":        snap.ID,
					"line":         p.Line,
					"folded":       false,
					"foldable":     false,
					"foldedRanges": snap.FoldedRanges,
				}, nil
			}
			next := append([]doc.FoldRange(nil), snap.FoldedRanges...)
			next = append(next, fr)
			sort.Slice(next, func(i, j int) bool { return next[i].StartLine < next[j].StartLine })
			snap.FoldedRanges = next
			s.docs[snap.ID] = snap
			return map[string]any{
				"docId":        snap.ID,
				"line":         p.Line,
				"folded":       true,
				"foldable":     true,
				"range":        fr,
				"foldedRanges": snap.FoldedRanges,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.getDockLayout",
		Summary:     "Return current persistent tool-window dock geometry, split mode, and detached panels",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			layout := s.dockLayout
			s.mu.RUnlock()
			return layout, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.setDockLayout",
		Summary:     "Validate and persist tool-window dock geometry, split mode, and detached panels to .mach/layout.json",
		ParamSchema: `{"showProject": "bool", "showBottom": "bool", "showFlutterInspector": "bool", "leftWidth": "number", "rightWidth": "number", "bottomHeight": "number", "editorSplitMode": "single|vertical", "detachedPanels": ["string"]}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var layout DockLayout
			if err := decodeStrict(raw, &layout); err != nil {
				return nil, err
			}
			if layout.DetachedPanels == nil {
				layout.DetachedPanels = []string{}
			}
			if err := ValidateDockLayout(layout); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.mu.Lock()
			s.dockLayout = layout
			rootDir := s.workspace.RootDir
			s.mu.Unlock()

			if rootDir != "" {
				if err := s.saveDockLayoutToDisk(rootDir, layout); err != nil {
					return nil, err
				}
			}
			return layout, nil
		},
	})
}

type singleEditMeta struct {
	valid    bool
	start    int
	deleted  int
	inserted int
}

func activeOrDefaultSelections(snap doc.BufferSnapshot) []doc.Selection {
	if len(snap.Selections) == 0 {
		return []doc.Selection{{AnchorOffset: 0, HeadOffset: 0}}
	}
	return snap.Selections
}

// applyMultiCursorReplace replaces each selection span with replacement text in
// ascending offset order, returning one new immutable BufferSnapshot with all
// cursors placed at the ends of their inserted spans.
func applyMultiCursorReplace(before doc.BufferSnapshot, sels []doc.Selection, replacement string) (doc.BufferSnapshot, singleEditMeta, error) {
	type span struct {
		lo, hi int
	}
	spans := make([]span, 0, len(sels))
	limit := before.Rope.ByteLen()
	for _, sel := range sels {
		lo := alignRuneBoundary(before.Rope, clampInt(min(sel.AnchorOffset, sel.HeadOffset), 0, limit))
		hi := alignRuneBoundary(before.Rope, clampInt(max(sel.AnchorOffset, sel.HeadOffset), 0, limit))
		spans = append(spans, span{lo: lo, hi: hi})
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].lo != spans[j].lo {
			return spans[i].lo < spans[j].lo
		}
		return spans[i].hi < spans[j].hi
	})
	// Merge overlapping spans so edits never corrupt offsets.
	merged := make([]span, 0, len(spans))
	for _, sp := range spans {
		if len(merged) == 0 {
			merged = append(merged, sp)
			continue
		}
		last := &merged[len(merged)-1]
		if sp.lo < last.hi || (sp.lo == last.lo && sp.hi == last.hi) {
			if sp.hi > last.hi {
				last.hi = sp.hi
			}
		} else {
			merged = append(merged, sp)
		}
	}

	// Apply in descending order on the Rope so earlier byte offsets remain exact.
	curRope := before.Rope
	for i := len(merged) - 1; i >= 0; i-- {
		sp := merged[i]
		var err error
		if sp.hi > sp.lo {
			curRope, err = curRope.Delete(sp.lo, sp.hi)
			if err != nil {
				return before, singleEditMeta{}, err
			}
		}
		if replacement != "" {
			curRope, err = curRope.Insert(sp.lo, replacement)
			if err != nil {
				return before, singleEditMeta{}, err
			}
		}
	}

	// Compute resulting caret offsets in ascending order with cumulative delta.
	delta := 0
	newSels := make([]doc.Selection, 0, len(merged))
	for _, sp := range merged {
		caret := sp.lo + delta + len(replacement)
		newSels = append(newSels, doc.Selection{AnchorOffset: caret, HeadOffset: caret})
		delta += len(replacement) - (sp.hi - sp.lo)
	}

	var meta singleEditMeta
	var after doc.BufferSnapshot
	if len(merged) == 1 {
		sp := merged[0]
		meta = singleEditMeta{
			valid:    true,
			start:    sp.lo,
			deleted:  sp.hi - sp.lo,
			inserted: len(replacement),
		}
		after = before.RebaseAfterEdit(curRope, sp.lo, sp.hi-sp.lo, len(replacement))
	} else {
		after = before.RebaseAfterEdit(curRope, 0, before.Rope.ByteLen(), curRope.ByteLen())
	}
	after.Selections = newSels
	return after, meta, nil
}

func normalizeSelections(rp text.Rope, sels []doc.Selection) ([]doc.Selection, error) {
	limit := rp.ByteLen()
	out := make([]doc.Selection, 0, len(sels))
	for _, sel := range sels {
		if sel.AnchorOffset < 0 || sel.AnchorOffset > limit || sel.HeadOffset < 0 || sel.HeadOffset > limit {
			return nil, fmt.Errorf("%w: selection offset out of bounds", ErrInvalidParams)
		}
		a := alignRuneBoundary(rp, sel.AnchorOffset)
		h := alignRuneBoundary(rp, sel.HeadOffset)
		out = append(out, doc.Selection{AnchorOffset: a, HeadOffset: h})
	}
	sort.Slice(out, func(i, j int) bool {
		li, lj := min(out[i].AnchorOffset, out[i].HeadOffset), min(out[j].AnchorOffset, out[j].HeadOffset)
		if li != lj {
			return li < lj
		}
		return max(out[i].AnchorOffset, out[i].HeadOffset) < max(out[j].AnchorOffset, out[j].HeadOffset)
	})
	dedup := make([]doc.Selection, 0, len(out))
	for _, sel := range out {
		if len(dedup) > 0 && dedup[len(dedup)-1] == sel {
			continue
		}
		dedup = append(dedup, sel)
	}
	return dedup, nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func alignRuneBoundary(rp text.Rope, offset int) int {
	offset = clampInt(offset, 0, rp.ByteLen())
	if offset == 0 || offset == rp.ByteLen() {
		return offset
	}
	// Inspect up to 4 bytes around offset via line text so we never panic on mid-rune offsets.
	lc, err := rp.ByteToLineCol(offset)
	if err != nil {
		return 0
	}
	lt, err := rp.LineText(lc.Line)
	if err != nil {
		return offset
	}
	col := clampInt(lc.Col, 0, len(lt))
	for col > 0 && col < len(lt) && !utf8.RuneStart(lt[col]) {
		col--
	}
	base, err := rp.LineColToByte(text.LineCol{Line: lc.Line, Col: 0})
	if err != nil {
		return offset
	}
	return clampInt(base+col, 0, rp.ByteLen())
}

func clampLineColToByte(rp text.Rope, line, col int) int {
	line = clampInt(line, 0, max(0, rp.LineCount()-1))
	lt, err := rp.LineText(line)
	if err != nil {
		return 0
	}
	c := clampInt(col, 0, len(lt))
	for c > 0 && c < len(lt) && !utf8.RuneStart(lt[c]) {
		c--
	}
	off, err := rp.LineColToByte(text.LineCol{Line: line, Col: c})
	if err != nil {
		return 0
	}
	return clampInt(off, 0, rp.ByteLen())
}

func prevRuneOffset(rp text.Rope, offset int) int {
	if offset <= 0 {
		return 0
	}
	windowStart := max(0, offset-4)
	// Ensure windowStart is valid UTF-8 start by walking back up to 3 bytes if needed.
	for windowStart > 0 {
		if s, err := rp.Slice(windowStart, offset); err == nil {
			_, w := utf8.DecodeLastRuneInString(s)
			if w > 0 {
				return max(0, offset-w)
			}
			break
		}
		windowStart--
	}
	s, err := rp.Slice(windowStart, offset)
	if err != nil || len(s) == 0 {
		return max(0, offset-1)
	}
	_, w := utf8.DecodeLastRuneInString(s)
	if w <= 0 {
		w = 1
	}
	return max(0, offset-w)
}

func nextRuneOffset(rp text.Rope, offset int) int {
	limit := rp.ByteLen()
	if offset >= limit {
		return limit
	}
	windowEnd := min(limit, offset+4)
	for windowEnd < limit {
		if s, err := rp.Slice(offset, windowEnd); err == nil {
			_, w := utf8.DecodeRuneInString(s)
			if w > 0 {
				return min(limit, offset+w)
			}
			break
		}
		windowEnd++
	}
	s, err := rp.Slice(offset, windowEnd)
	if err != nil || len(s) == 0 {
		return min(limit, offset+1)
	}
	_, w := utf8.DecodeRuneInString(s)
	if w <= 0 {
		w = 1
	}
	return min(limit, offset+w)
}

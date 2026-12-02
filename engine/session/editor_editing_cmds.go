package session

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mach.dev/engine/doc"
	"mach.dev/engine/ops"
	"mach.dev/engine/text"
	"mach.dev/engine/vfs"
)

func registerEditorPowerEditingCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "editor.deleteForward",
		Summary:     "Delete active selections or one UTF-8 rune after each caret (Delete key)",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			return runMultiCursorDelete(s, raw, "Delete Forward", func(rp text.Rope, sel doc.Selection) (int, int) {
				lo, hi := min(sel.AnchorOffset, sel.HeadOffset), max(sel.AnchorOffset, sel.HeadOffset)
				if lo == hi && hi < rp.ByteLen() {
					hi = nextRuneOffset(rp, hi)
				}
				return lo, hi
			})
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.deleteWordBackward",
		Summary:     "Delete active selections or the previous word before each caret (Ctrl+Backspace)",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			return runMultiCursorDelete(s, raw, "Delete Word Backward", func(rp text.Rope, sel doc.Selection) (int, int) {
				lo, hi := min(sel.AnchorOffset, sel.HeadOffset), max(sel.AnchorOffset, sel.HeadOffset)
				if lo == hi && lo > 0 {
					lo = prevWordOffset(rp, lo)
				}
				return lo, hi
			})
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.deleteWordForward",
		Summary:     "Delete active selections or the next word after each caret (Ctrl+Delete)",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			return runMultiCursorDelete(s, raw, "Delete Word Forward", func(rp text.Rope, sel doc.Selection) (int, int) {
				lo, hi := min(sel.AnchorOffset, sel.HeadOffset), max(sel.AnchorOffset, sel.HeadOffset)
				if lo == hi && hi < rp.ByteLen() {
					hi = nextWordOffset(rp, hi)
				}
				return lo, hi
			})
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.selectAll",
		Summary:     "Select the entire document (Ctrl+A)",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			snap.Selections = []doc.Selection{{AnchorOffset: 0, HeadOffset: snap.Rope.ByteLen()}}
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			return map[string]any{"docId": snap.ID, "selections": snap.Selections}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.selectWord",
		Summary:     "Select the word/token at a byte offset (double-click)",
		ParamSchema: `{"docId": "string", "offset": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID  string `json:"docId"`
				Offset int    `json:"offset"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			if p.Offset < 0 || p.Offset > snap.Rope.ByteLen() {
				return nil, fmt.Errorf("%w: offset out of bounds", ErrInvalidParams)
			}
			lo, hi := wordBoundsAt(snap.Rope, alignRuneBoundary(snap.Rope, p.Offset))
			snap.Selections = []doc.Selection{{AnchorOffset: lo, HeadOffset: hi}}
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			selected, _ := snap.Rope.Slice(lo, hi)
			return map[string]any{"docId": snap.ID, "selections": snap.Selections, "text": selected}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.selectLine",
		Summary:     "Select an entire logical line including its newline (triple-click)",
		ParamSchema: `{"docId": "string", "line": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Line  int    `json:"line"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			if p.Line < 0 || p.Line >= snap.Rope.LineCount() {
				return nil, fmt.Errorf("%w: line out of bounds", ErrInvalidParams)
			}
			lo, hi := lineByteBounds(snap.Rope, p.Line, true)
			snap.Selections = []doc.Selection{{AnchorOffset: lo, HeadOffset: hi}}
			delete(s.selectionStack, snap.ID)
			s.docs[snap.ID] = snap
			return map[string]any{"docId": snap.ID, "selections": snap.Selections}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.getSelectedText",
		Summary:     "Return active selected text (or current line if collapsed, IntelliJ Ctrl+C/Ctrl+X style)",
		ParamSchema: `{"docId": "string", "fallbackLine": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID        string `json:"docId"`
				FallbackLine *bool  `json:"fallbackLine"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			fallbackLine := true
			if p.FallbackLine != nil {
				fallbackLine = *p.FallbackLine
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(snap)
			var parts []string
			usedLineFallback := false
			for _, sel := range sels {
				lo, hi := min(sel.AnchorOffset, sel.HeadOffset), max(sel.AnchorOffset, sel.HeadOffset)
				if lo == hi {
					if !fallbackLine {
						continue
					}
					lc, _ := snap.Rope.ByteToLineCol(lo)
					lStart, lEnd := lineByteBounds(snap.Rope, lc.Line, true)
					if seg, err := snap.Rope.Slice(lStart, lEnd); err == nil {
						parts = append(parts, seg)
						usedLineFallback = true
					}
				} else if seg, err := snap.Rope.Slice(lo, hi); err == nil {
					parts = append(parts, seg)
				}
			}
			return map[string]any{
				"docId":            snap.ID,
				"text":             strings.Join(parts, "\n"),
				"usedLineFallback": usedLineFallback,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.duplicateLine",
		Summary:     "Duplicate active selection or current line(s) (IntelliJ Ctrl+D)",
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
			sel := sels[0]
			lo, hi := min(sel.AnchorOffset, sel.HeadOffset), max(sel.AnchorOffset, sel.HeadOffset)

			var insertPos int
			var insertText string
			var nextSel doc.Selection
			if lo != hi {
				seg, _ := before.Rope.Slice(lo, hi)
				insertPos = hi
				insertText = seg
				nextSel = doc.Selection{AnchorOffset: hi, HeadOffset: hi + len(seg)}
			} else {
				lc, _ := before.Rope.ByteToLineCol(lo)
				lt, _ := before.Rope.LineText(lc.Line)
				lStart, _ := before.Rope.LineColToByte(text.LineCol{Line: lc.Line, Col: 0})
				insertPos = lStart + len(lt)
				insertText = "\n" + lt
				caret := insertPos + 1 + min(lc.Col, len(lt))
				nextSel = doc.Selection{AnchorOffset: caret, HeadOffset: caret}
			}
			nextRope, err := before.Rope.Insert(insertPos, insertText)
			if err != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			after := before.RebaseAfterEdit(nextRope, insertPos, 0, len(insertText))
			after.Selections = []doc.Selection{nextSel}
			s.commitEditLocked(before, after, "Duplicate Line", insertPos, 0, len(insertText))
			s.mu.Unlock()
			s.postEditSync(after)
			return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.deleteLine",
		Summary:     "Delete the line(s) containing active carets (IntelliJ Ctrl+Y)",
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
			lines := selectedLineSet(before)
			if len(lines) == 0 {
				s.mu.Unlock()
				return map[string]any{"docId": before.ID, "revision": before.Revision}, nil
			}
			// Delete from highest line to lowest so earlier byte offsets remain exact.
			sort.Sort(sort.Reverse(sort.IntSlice(lines)))
			curRope := before.Rope
			firstLine := lines[len(lines)-1]
			for _, ln := range lines {
				if ln >= curRope.LineCount() {
					continue
				}
				lo, hi := lineByteBounds(curRope, ln, true)
				// If deleting the final line without a trailing newline and there's a preceding newline, delete the preceding '\n' too.
				if hi == curRope.ByteLen() && lo > 0 && (hi == lo || !endsWithNewline(curRope, lo, hi)) {
					lo--
				}
				if hi > lo {
					var err error
					curRope, err = curRope.Delete(lo, hi)
					if err != nil {
						s.mu.Unlock()
						return nil, err
					}
				}
			}
			after := before.RebaseAfterEdit(curRope, 0, before.Rope.ByteLen(), curRope.ByteLen())
			targetLine := min(firstLine, max(0, curRope.LineCount()-1))
			caret := clampLineColToByte(curRope, targetLine, 0)
			after.Selections = []doc.Selection{{AnchorOffset: caret, HeadOffset: caret}}
			s.docs[before.ID] = after
			s.rebuildSyntaxTreeLocked(after)
			s.history.Push(ops.Transaction{
				Label: "Delete Line",
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()
			s.postEditSync(after)
			return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.toggleComment",
		Summary:     "Toggle line comments across all selected lines (Ctrl+/)",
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
			prefix := commentPrefixForLanguage(before.Language)
			lines := selectedLineSet(before)
			if len(lines) == 0 {
				s.mu.Unlock()
				return map[string]any{"docId": before.ID, "revision": before.Revision}, nil
			}

			// Determine if all non-empty selected lines are already commented.
			allCommented := true
			for _, ln := range lines {
				lt, _ := before.Rope.LineText(ln)
				trimmed := strings.TrimSpace(lt)
				if trimmed == "" {
					continue
				}
				if !strings.HasPrefix(trimmed, strings.TrimSpace(prefix)) {
					allCommented = false
					break
				}
			}

			sort.Sort(sort.Reverse(sort.IntSlice(lines)))
			curRope := before.Rope
			for _, ln := range lines {
				lt, _ := curRope.LineText(ln)
				lStart, _ := curRope.LineColToByte(text.LineCol{Line: ln, Col: 0})
				indent := leadingWhitespaceLen(lt)
				if allCommented {
					rest := lt[indent:]
					if strings.HasPrefix(rest, prefix) {
						curRope, _ = curRope.Delete(lStart+indent, lStart+indent+len(prefix))
					} else if trimmedPrefix := strings.TrimSpace(prefix); strings.HasPrefix(rest, trimmedPrefix) {
						curRope, _ = curRope.Delete(lStart+indent, lStart+indent+len(trimmedPrefix))
					}
				} else if strings.TrimSpace(lt) != "" {
					curRope, _ = curRope.Insert(lStart+indent, prefix)
				}
			}

			after := before.RebaseAfterEdit(curRope, 0, before.Rope.ByteLen(), curRope.ByteLen())
			targetLine := lines[len(lines)-1]
			caret := clampLineColToByte(curRope, targetLine, 0)
			after.Selections = []doc.Selection{{AnchorOffset: caret, HeadOffset: caret}}
			s.docs[before.ID] = after
			s.rebuildSyntaxTreeLocked(after)
			s.history.Push(ops.Transaction{
				Label: "Toggle Comment",
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()
			s.postEditSync(after)
			return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.moveLine",
		Summary:     "Move the active line(s) up or down by one row (Alt+Shift+Up / Alt+Shift+Down)",
		ParamSchema: `{"docId": "string", "direction": "up|down"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID     string `json:"docId"`
				Direction string `json:"direction"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Direction != "up" && p.Direction != "down" {
				return nil, fmt.Errorf("%w: direction must be \"up\" or \"down\"", ErrInvalidParams)
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(before)
			lc, _ := before.Rope.ByteToLineCol(sels[0].HeadOffset)
			allLines := strings.Split(before.Rope.String(), "\n")
			idx := lc.Line
			target := idx - 1
			if p.Direction == "down" {
				target = idx + 1
			}
			if target < 0 || target >= len(allLines) {
				s.mu.Unlock()
				return map[string]any{"docId": before.ID, "revision": before.Revision, "moved": false}, nil
			}
			allLines[idx], allLines[target] = allLines[target], allLines[idx]
			nextRope, err := text.NewRope(strings.Join(allLines, "\n"))
			if err != nil {
				s.mu.Unlock()
				return nil, err
			}
			after := before.RebaseAfterEdit(nextRope, 0, before.Rope.ByteLen(), nextRope.ByteLen())
			caret := clampLineColToByte(nextRope, target, lc.Col)
			after.Selections = []doc.Selection{{AnchorOffset: caret, HeadOffset: caret}}
			s.docs[before.ID] = after
			s.rebuildSyntaxTreeLocked(after)
			s.history.Push(ops.Transaction{
				Label: "Move Line",
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()
			s.postEditSync(after)
			return map[string]any{"docId": after.ID, "revision": after.Revision, "moved": true, "selections": after.Selections}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.newlineIndent",
		Summary:     "Insert newline with automatic indentation preserving leading whitespace and block indent (Enter)",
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
			tabSize := s.prefs.TabSize
			// Compute indent from primary caret's line.
			primaryLo := min(sels[0].AnchorOffset, sels[0].HeadOffset)
			lc, _ := before.Rope.ByteToLineCol(primaryLo)
			lt, _ := before.Rope.LineText(lc.Line)
			indentLen := leadingWhitespaceLen(lt)
			if indentLen > lc.Col {
				indentLen = lc.Col
			}
			indent := lt[:indentLen]
			beforeCaret := strings.TrimSpace(lt[:min(lc.Col, len(lt))])
			if strings.HasSuffix(beforeCaret, "{") || strings.HasSuffix(beforeCaret, "(") || strings.HasSuffix(beforeCaret, ":") {
				if before.Language == doc.LangGo && (indent == "" || strings.HasPrefix(indent, "\t")) {
					indent += "\t"
				} else {
					indent += strings.Repeat(" ", tabSize)
				}
			}

			insertText := "\n" + indent
			after, singleEdit, err := applyMultiCursorReplace(before, sels, insertText)
			if err != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			if singleEdit.valid {
				s.commitEditLocked(before, after, "Newline", singleEdit.start, singleEdit.deleted, singleEdit.inserted)
			} else {
				s.docs[before.ID] = after
				s.rebuildSyntaxTreeLocked(after)
				s.history.Push(ops.Transaction{
					Label: "Newline",
					Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
				})
			}
			s.mu.Unlock()
			s.postEditSync(after)
			return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
		},
	})
}

func runMultiCursorDelete(
	s *Session,
	raw json.RawMessage,
	label string,
	computeSpan func(rp text.Rope, sel doc.Selection) (int, int),
) (any, error) {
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
		lo, hi := computeSpan(before.Rope, sel)
		ranges = append(ranges, doc.Selection{AnchorOffset: lo, HeadOffset: hi})
	}
	after, singleEdit, err := applyMultiCursorReplace(before, ranges, "")
	if err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
	}
	changed := after.Rope.ByteLen() != before.Rope.ByteLen()
	if changed {
		if singleEdit.valid {
			s.commitEditLocked(before, after, label, singleEdit.start, singleEdit.deleted, singleEdit.inserted)
		} else {
			s.docs[before.ID] = after
			s.rebuildSyntaxTreeLocked(after)
			s.history.Push(ops.Transaction{
				Label: label,
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
		}
	}
	s.mu.Unlock()
	if changed {
		s.postEditSync(after)
	}
	return map[string]any{
		"docId":      after.ID,
		"revision":   after.Revision,
		"bytes":      after.Rope.ByteLen(),
		"selections": after.Selections,
	}, nil
}

func (s *Session) commitEditLocked(before, after doc.BufferSnapshot, label string, editStart, deleted, inserted int) {
	s.docs[before.ID] = after
	s.rebaseBreakpointsLocked(after, editStart, deleted, inserted)
	s.applySyntaxEditLocked(before, after, editStart, deleted, inserted)
	s.history.Push(ops.Transaction{
		Label: label,
		Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
	})
}

func (s *Session) postEditSync(after doc.BufferSnapshot) {
	s.syncDocToLSP(after)
	_ = s.fsys.SaveRecovery(vfs.RecoveryEntry{
		DocID:    string(after.ID),
		Path:     after.Path,
		Revision: after.Revision,
		SavedAt:  time.Now().UTC(),
		Content:  after.Rope.String(),
	})
}

type charClass int

const (
	classNewline charClass = iota
	classSpace
	classWord
	classPunct
)

func classifyRune(r rune) charClass {
	if r == '\n' || r == '\r' {
		return classNewline
	}
	if unicode.IsSpace(r) {
		return classSpace
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
		return classWord
	}
	return classPunct
}

func runeBefore(rp text.Rope, offset int) (rune, int) {
	if offset <= 0 {
		return 0, 0
	}
	prev := prevRuneOffset(rp, offset)
	seg, err := rp.Slice(prev, offset)
	if err != nil || len(seg) == 0 {
		return 0, 0
	}
	r, w := utf8.DecodeLastRuneInString(seg)
	return r, w
}

func runeAt(rp text.Rope, offset int) (rune, int) {
	if offset >= rp.ByteLen() {
		return 0, 0
	}
	next := nextRuneOffset(rp, offset)
	seg, err := rp.Slice(offset, next)
	if err != nil || len(seg) == 0 {
		return 0, 0
	}
	r, w := utf8.DecodeRuneInString(seg)
	return r, w
}

// prevWordOffset finds the IntelliJ/IDE word boundary before offset (Ctrl+Left / Ctrl+Backspace).
func prevWordOffset(rp text.Rope, offset int) int {
	pos := clampInt(offset, 0, rp.ByteLen())
	if pos == 0 {
		return 0
	}
	r, w := runeBefore(rp, pos)
	if w == 0 {
		return 0
	}
	// If immediately after a newline, cross that single newline.
	if classifyRune(r) == classNewline {
		return pos - w
	}
	// Skip horizontal whitespace first.
	for pos > 0 {
		r, w = runeBefore(rp, pos)
		if w == 0 || classifyRune(r) != classSpace {
			break
		}
		pos -= w
	}
	if pos == 0 {
		return 0
	}
	r, w = runeBefore(rp, pos)
	cls := classifyRune(r)
	if cls == classNewline {
		return pos
	}
	for pos > 0 {
		r, w = runeBefore(rp, pos)
		if w == 0 || classifyRune(r) != cls {
			break
		}
		pos -= w
	}
	return pos
}

// nextWordOffset finds the IntelliJ/IDE word boundary after offset (Ctrl+Right / Ctrl+Delete).
func nextWordOffset(rp text.Rope, offset int) int {
	limit := rp.ByteLen()
	pos := clampInt(offset, 0, limit)
	if pos >= limit {
		return limit
	}
	r, w := runeAt(rp, pos)
	if w == 0 {
		return limit
	}
	cls := classifyRune(r)
	if cls == classNewline {
		return pos + w
	}
	// Consume contiguous run of the starting class (word, punct, or spaces).
	for pos < limit {
		r, w = runeAt(rp, pos)
		if w == 0 || classifyRune(r) != cls {
			break
		}
		pos += w
	}
	// If we started on whitespace, also consume the following word/punct token? No,
	// IntelliJ/VS Code stops at the start of the next word, so if we started on word/punct,
	// skip trailing horizontal whitespace cleanly only when moving? Actually stopping at word end
	// makes Ctrl+Delete delete just the word (not the next word too!).
	return pos
}

func wordBoundsAt(rp text.Rope, offset int) (int, int) {
	limit := rp.ByteLen()
	pos := clampInt(offset, 0, limit)
	if limit == 0 {
		return 0, 0
	}
	if pos == limit && pos > 0 {
		pos = prevRuneOffset(rp, pos)
	}
	r, _ := runeAt(rp, pos)
	cls := classifyRune(r)
	lo, hi := pos, pos
	for lo > 0 {
		pr, pw := runeBefore(rp, lo)
		if pw == 0 || classifyRune(pr) != cls {
			break
		}
		lo -= pw
	}
	for hi < limit {
		nr, nw := runeAt(rp, hi)
		if nw == 0 || classifyRune(nr) != cls {
			break
		}
		hi += nw
	}
	return lo, hi
}

func smartHomeOffset(rp text.Rope, line, curCol int) int {
	lt, err := rp.LineText(line)
	if err != nil {
		return clampLineColToByte(rp, line, 0)
	}
	indent := leadingWhitespaceLen(lt)
	if curCol == indent || indent == len(lt) {
		return clampLineColToByte(rp, line, 0)
	}
	return clampLineColToByte(rp, line, indent)
}

func leadingWhitespaceLen(line string) int {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}

func lineByteBounds(rp text.Rope, line int, includeNewline bool) (int, int) {
	start, _ := rp.LineColToByte(text.LineCol{Line: line, Col: 0})
	lt, _ := rp.LineText(line)
	end := start + len(lt)
	if includeNewline && end < rp.ByteLen() {
		if seg, err := rp.Slice(end, end+1); err == nil && seg == "\n" {
			end++
		}
	}
	return start, end
}

func endsWithNewline(rp text.Rope, lo, hi int) bool {
	if hi <= lo {
		return false
	}
	seg, err := rp.Slice(hi-1, hi)
	return err == nil && seg == "\n"
}

func selectedLineSet(snap doc.BufferSnapshot) []int {
	sels := activeOrDefaultSelections(snap)
	seen := make(map[int]bool)
	var lines []int
	for _, sel := range sels {
		lo, hi := min(sel.AnchorOffset, sel.HeadOffset), max(sel.AnchorOffset, sel.HeadOffset)
		sLC, _ := snap.Rope.ByteToLineCol(clampInt(lo, 0, snap.Rope.ByteLen()))
		eLC, _ := snap.Rope.ByteToLineCol(clampInt(hi, 0, snap.Rope.ByteLen()))
		for ln := sLC.Line; ln <= eLC.Line; ln++ {
			if !seen[ln] {
				seen[ln] = true
				lines = append(lines, ln)
			}
		}
	}
	sort.Ints(lines)
	return lines
}

func commentPrefixForLanguage(lang doc.LanguageID) string {
	switch lang {
	case doc.LangYAML, doc.LangTOML:
		return "# "
	case doc.LangSQL:
		return "-- "
	default:
		return "// "
	}
}

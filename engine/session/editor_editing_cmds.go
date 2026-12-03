package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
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
		Summary:     "Insert newline with automatic indentation, smart brace splitting, or open-line below/above (Enter / Shift+Enter)",
		ParamSchema: `{"docId": "string", "mode": "optional inline|below|above"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Mode  string `json:"mode"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Mode != "" && p.Mode != "inline" && p.Mode != "below" && p.Mode != "above" {
				return nil, fmt.Errorf("%w: unsupported newline mode %q", ErrInvalidParams, p.Mode)
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(before)
			tabSize := s.prefs.TabSize
			if tabSize < 1 || tabSize > 8 {
				tabSize = 4
			}
			indentUnitFor := func(baseIndent string) string {
				if before.Language == doc.LangGo && (baseIndent == "" || strings.HasPrefix(baseIndent, "\t")) {
					return "\t"
				}
				return strings.Repeat(" ", tabSize)
			}

			// Open a new line below (Shift+Enter) or above (Ctrl+Alt+Enter) without splitting the current line.
			if p.Mode == "below" || p.Mode == "above" {
				lc, _ := before.Rope.ByteToLineCol(clampInt(sels[0].HeadOffset, 0, before.Rope.ByteLen()))
				lt, _ := before.Rope.LineText(lc.Line)
				baseIndent := lt[:leadingWhitespaceLen(lt)]
				lStart, lEnd := lineByteBounds(before.Rope, lc.Line, false)
				var nextRope text.Rope
				var insertAt, insertedLen, nextCaret int
				var err error
				if p.Mode == "below" {
					indent := baseIndent
					trimmed := strings.TrimSpace(lt)
					if strings.HasSuffix(trimmed, "{") || strings.HasSuffix(trimmed, "(") || strings.HasSuffix(trimmed, "[") || strings.HasSuffix(trimmed, ":") {
						indent += indentUnitFor(baseIndent)
					}
					ins := "\n" + indent
					insertAt = lEnd
					insertedLen = len(ins)
					nextCaret = lEnd + len(ins)
					nextRope, err = before.Rope.Insert(insertAt, ins)
				} else {
					ins := baseIndent + "\n"
					insertAt = lStart
					insertedLen = len(ins)
					nextCaret = lStart + len(baseIndent)
					nextRope, err = before.Rope.Insert(insertAt, ins)
				}
				if err != nil {
					s.mu.Unlock()
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
				after := before.RebaseAfterEdit(nextRope, insertAt, 0, insertedLen)
				after.Selections = []doc.Selection{{AnchorOffset: nextCaret, HeadOffset: nextCaret}}
				s.commitEditLocked(before, after, "Newline", insertAt, 0, insertedLen)
				s.mu.Unlock()
				s.postEditSync(after)
				return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
			}

			// Compute indent from primary caret's line.
			primaryLo := min(sels[0].AnchorOffset, sels[0].HeadOffset)
			lc, _ := before.Rope.ByteToLineCol(primaryLo)
			lt, _ := before.Rope.LineText(lc.Line)
			indentLen := leadingWhitespaceLen(lt)
			if indentLen > lc.Col {
				indentLen = lc.Col
			}
			baseIndent := lt[:indentLen]
			extraIndent := indentUnitFor(baseIndent)

			// Smart split between adjacent matching pairs: {|}, (|), [|]
			if len(sels) == 1 && sels[0].AnchorOffset == sels[0].HeadOffset {
				col := min(lc.Col, len(lt))
				if col > 0 && col < len(lt) {
					prevCh := lt[col-1]
					nextCh := lt[col]
					if (prevCh == '{' && nextCh == '}') ||
						(prevCh == '(' && nextCh == ')') ||
						(prevCh == '[' && nextCh == ']') {
						ins := "\n" + baseIndent + extraIndent + "\n" + baseIndent
						nextRope, err := before.Rope.Insert(primaryLo, ins)
						if err != nil {
							s.mu.Unlock()
							return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
						}
						after := before.RebaseAfterEdit(nextRope, primaryLo, 0, len(ins))
						caret := primaryLo + 1 + len(baseIndent) + len(extraIndent)
						after.Selections = []doc.Selection{{AnchorOffset: caret, HeadOffset: caret}}
						s.commitEditLocked(before, after, "Newline", primaryLo, 0, len(ins))
						s.mu.Unlock()
						s.postEditSync(after)
						return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
					}
				}
			}

			indent := baseIndent
			beforeCaret := strings.TrimSpace(lt[:min(lc.Col, len(lt))])
			if strings.HasSuffix(beforeCaret, "{") || strings.HasSuffix(beforeCaret, "(") || strings.HasSuffix(beforeCaret, "[") || strings.HasSuffix(beforeCaret, ":") {
				indent += extraIndent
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

	reg.Register(CommandSpec{
		ID:          "editor.indent",
		Summary:     "Indent or unindent the active caret(s) or selected line(s) (Tab / Shift+Tab)",
		ParamSchema: `{"docId": "string", "direction": "optional indent|unindent"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID     string `json:"docId"`
				Direction string `json:"direction"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			dir := p.Direction
			if dir == "" {
				dir = "indent"
			}
			if dir != "indent" && dir != "unindent" {
				return nil, fmt.Errorf("%w: direction must be \"indent\" or \"unindent\"", ErrInvalidParams)
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(before)
			tabSize := s.prefs.TabSize
			if tabSize < 1 || tabSize > 8 {
				tabSize = 4
			}
			indentUnit := strings.Repeat(" ", tabSize)
			if before.Language == doc.LangGo {
				indentUnit = "\t"
			}

			// Collapsed caret(s) + Tab: insert indentUnit directly at each caret.
			allCollapsed := true
			for _, sel := range sels {
				if sel.AnchorOffset != sel.HeadOffset {
					allCollapsed = false
					break
				}
			}
			if dir == "indent" && allCollapsed {
				after, singleEdit, err := applyMultiCursorReplace(before, sels, indentUnit)
				if err != nil {
					s.mu.Unlock()
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
				if singleEdit.valid {
					s.commitEditLocked(before, after, "Indent", singleEdit.start, singleEdit.deleted, singleEdit.inserted)
				} else {
					s.docs[before.ID] = after
					s.rebuildSyntaxTreeLocked(after)
					s.history.Push(ops.Transaction{
						Label: "Indent",
						Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
					})
				}
				s.mu.Unlock()
				s.postEditSync(after)
				return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
			}

			// Line-wise indent (non-empty selection) or unindent (Shift+Tab on current/selected lines).
			lines := selectedLineSet(before)
			if len(lines) == 0 {
				s.mu.Unlock()
				return map[string]any{"docId": before.ID, "revision": before.Revision, "selections": sels}, nil
			}
			// Record original line/col for every selection endpoint before line edits.
			type selLC struct {
				aLine, aCol int
				hLine, hCol int
			}
			origSels := make([]selLC, len(sels))
			for i, sel := range sels {
				aLC, _ := before.Rope.ByteToLineCol(clampInt(sel.AnchorOffset, 0, before.Rope.ByteLen()))
				hLC, _ := before.Rope.ByteToLineCol(clampInt(sel.HeadOffset, 0, before.Rope.ByteLen()))
				origSels[i] = selLC{aLine: aLC.Line, aCol: aLC.Col, hLine: hLC.Line, hCol: hLC.Col}
			}

			deltas := make(map[int]int, len(lines))
			curRope := before.Rope
			changed := false
			for i := len(lines) - 1; i >= 0; i-- {
				ln := lines[i]
				lt, err := curRope.LineText(ln)
				if err != nil {
					continue
				}
				lStart, _ := curRope.LineColToByte(text.LineCol{Line: ln, Col: 0})
				if dir == "indent" {
					if len(lines) > 1 && strings.TrimSpace(lt) == "" {
						continue
					}
					next, iErr := curRope.Insert(lStart, indentUnit)
					if iErr == nil {
						curRope = next
						deltas[ln] = len(indentUnit)
						changed = true
					}
				} else {
					removeN := 0
					if strings.HasPrefix(lt, "\t") {
						removeN = 1
					} else {
						for removeN < len(lt) && removeN < tabSize && lt[removeN] == ' ' {
							removeN++
						}
					}
					if removeN > 0 {
						next, dErr := curRope.Delete(lStart, lStart+removeN)
						if dErr == nil {
							curRope = next
							deltas[ln] = -removeN
							changed = true
						}
					}
				}
			}

			if !changed {
				s.mu.Unlock()
				return map[string]any{"docId": before.ID, "revision": before.Revision, "selections": sels}, nil
			}

			after := before.RebaseAfterEdit(curRope, 0, before.Rope.ByteLen(), curRope.ByteLen())
			nextSels := make([]doc.Selection, len(origSels))
			for i, o := range origSels {
				aCol := max(0, o.aCol+deltas[o.aLine])
				hCol := max(0, o.hCol+deltas[o.hLine])
				nextSels[i] = doc.Selection{
					AnchorOffset: clampLineColToByte(curRope, o.aLine, aCol),
					HeadOffset:   clampLineColToByte(curRope, o.hLine, hCol),
				}
			}
			after.Selections = nextSels
			label := "Indent"
			if dir == "unindent" {
				label = "Unindent"
			}
			s.docs[before.ID] = after
			s.rebuildSyntaxTreeLocked(after)
			s.history.Push(ops.Transaction{
				Label: label,
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()
			s.postEditSync(after)
			return map[string]any{"docId": after.ID, "revision": after.Revision, "selections": after.Selections}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.format",
		Summary:     "Format an open buffer in-process (gofmt for Go, pretty-print for JSON) as one undoable transaction",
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
			origSrc := before.Rope.String()
			lang := before.Language
			s.mu.Unlock()

			formattedSrc, changed, err := formatSourceForLanguage(lang, origSrc)
			if err != nil {
				return nil, fmt.Errorf("%w: format failed: %v", ErrInvalidParams, err)
			}
			if !changed {
				return map[string]any{
					"docId":      before.ID,
					"revision":   before.Revision,
					"changed":    false,
					"selections": activeOrDefaultSelections(before),
				}, nil
			}
			nextRope, err := text.NewRope(formattedSrc)
			if err != nil {
				return nil, err
			}

			s.mu.Lock()
			cur, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			sels := activeOrDefaultSelections(cur)
			origLC, _ := cur.Rope.ByteToLineCol(sels[0].HeadOffset)
			after := cur.RebaseAfterEdit(nextRope, 0, cur.Rope.ByteLen(), nextRope.ByteLen())
			caret := clampLineColToByte(nextRope, origLC.Line, origLC.Col)
			after.Selections = []doc.Selection{{AnchorOffset: caret, HeadOffset: caret}}
			s.docs[cur.ID] = after
			s.rebuildSyntaxTreeLocked(after)
			s.history.Push(ops.Transaction{
				Label: "Format Document",
				Steps: []ops.BufferStep{{DocID: cur.ID, Before: cur, After: after}},
			})
			s.mu.Unlock()
			s.postEditSync(after)
			return map[string]any{
				"docId":      after.ID,
				"revision":   after.Revision,
				"changed":    true,
				"selections": after.Selections,
			}, nil
		},
	})
}

func formatSourceForLanguage(lang doc.LanguageID, src string) (string, bool, error) {
	switch lang {
	case doc.LangGo:
		out, err := format.Source([]byte(src))
		if err != nil {
			return src, false, err
		}
		res := string(out)
		return res, res != src, nil
	case doc.LangJSON:
		var buf bytes.Buffer
		if err := json.Indent(&buf, []byte(src), "", "  "); err != nil {
			return src, false, err
		}
		res := buf.String() + "\n"
		return res, res != src, nil
	default:
		return src, false, nil
	}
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

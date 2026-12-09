package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/lsp"
	"mach.dev/engine/text"
)

func registerTier3EditorIntelCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "editor.expandTemplate",
		Summary:     "Expand a language-aware Live Template / snippet (iferr, psvm, sout, fori, stless, stful, etc.) at the caret on Tab",
		ParamSchema: `{"docId": "string", "trigger": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID   string `json:"docId"`
				Trigger string `json:"trigger"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.DocID) == "" {
				return nil, fmt.Errorf("%w: docId is required", ErrInvalidParams)
			}

			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			if len(before.Selections) == 0 {
				s.mu.Unlock()
				return map[string]any{"expanded": false}, nil
			}

			sel := before.Selections[0]
			if sel.AnchorOffset != sel.HeadOffset {
				s.mu.Unlock()
				return map[string]any{"expanded": false}, nil
			}
			caret := clampInt(sel.HeadOffset, 0, before.Rope.ByteLen())
			lc, err := before.Rope.ByteToLineCol(caret)
			if err != nil {
				s.mu.Unlock()
				return map[string]any{"expanded": false}, nil
			}
			lineText, err := before.Rope.LineText(lc.Line)
			if err != nil {
				s.mu.Unlock()
				return map[string]any{"expanded": false}, nil
			}
			lineStartByte, err := before.Rope.LineColToByte(text.LineCol{Line: lc.Line, Col: 0})
			if err != nil {
				s.mu.Unlock()
				return map[string]any{"expanded": false}, nil
			}

			colBytes := clampInt(caret-lineStartByte, 0, len(lineText))
			prefix := lineText[:colBytes]

			// Extract leading indentation of current line.
			indentEnd := 0
			for indentEnd < len(lineText) && (lineText[indentEnd] == ' ' || lineText[indentEnd] == '\t') {
				indentEnd++
			}
			baseIndent := lineText[:indentEnd]

			// Determine trigger token directly preceding the caret.
			trigger := strings.TrimSpace(p.Trigger)
			trigStartCol := colBytes
			if trigger == "" {
				start := colBytes
				for start > 0 {
					c := prefix[start-1]
					if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
						start--
					} else {
						break
					}
				}
				trigger = prefix[start:colBytes]
				trigStartCol = start
			} else if strings.HasSuffix(prefix, trigger) {
				trigStartCol = colBytes - len(trigger)
			} else {
				trigStartCol = colBytes
			}

			tpl, found := editorview.LookupTemplate(before.Language, trigger)
			if !found {
				s.mu.Unlock()
				return map[string]any{
					"expanded":  false,
					"templates": editorview.TemplatesForLanguage(before.Language),
				}, nil
			}

			expanded, caretRel := editorview.ExpandTemplateBody(tpl, baseIndent)
			replaceStart := lineStartByte + trigStartCol
			replaceEnd := caret
			nextRope, editErr := before.Rope.Delete(replaceStart, replaceEnd)
			if editErr != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, editErr)
			}
			nextRope, editErr = nextRope.Insert(replaceStart, expanded)
			if editErr != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, editErr)
			}

			finalCaret := replaceStart + caretRel
			after := before.RebaseAfterEdit(nextRope, replaceStart, replaceEnd-replaceStart, len(expanded))
			after.Selections = []doc.Selection{{AnchorOffset: finalCaret, HeadOffset: finalCaret}}
			s.commitEditLocked(before, after, "Live Template: "+tpl.Trigger, replaceStart, replaceEnd-replaceStart, len(expanded))
			s.mu.Unlock()

			s.postEditSync(after)
			return map[string]any{
				"expanded":    true,
				"docId":       string(after.ID),
				"trigger":     tpl.Trigger,
				"description": tpl.Description,
				"revision":    after.Revision,
				"caretOffset": finalCaret,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "code.inlayHints",
		Summary:     "Query inline parameter and inferred-type inlay hints for a visible range via LSP textDocument/inlayHint with offline fallback",
		ParamSchema: `{"docId": "string", "startLine": "optional int", "endLine": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID     string `json:"docId"`
				StartLine int    `json:"startLine"`
				EndLine   int    `json:"endLine"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.DocID) == "" {
				return nil, fmt.Errorf("%w: docId is required", ErrInvalidParams)
			}
			if p.StartLine < 0 || p.EndLine < 0 {
				return nil, fmt.Errorf("%w: startLine and endLine must be >= 0", ErrInvalidParams)
			}

			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			var sup *lsp.Supervisor
			if ok {
				switch snap.Language {
				case doc.LangGo:
					sup = s.goLSP
				case doc.LangDart:
					sup = s.dartLSP
				case doc.LangJava:
					sup = s.javaLSP
				}
			}
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}

			total := snap.Rope.LineCount()
			startLine := clampInt(p.StartLine, 0, max(0, total-1))
			endLine := p.EndLine
			if endLine == 0 || endLine < startLine {
				endLine = min(total-1, startLine+120)
			} else if endLine >= total {
				endLine = max(0, total-1)
			}

			type hintPayload struct {
				Line  int    `json:"line"` // 1-based
				Col   int    `json:"col"`
				Label string `json:"label"`
				Kind  string `json:"kind"`
			}
			var hints []hintPayload
			source := "inferred"

			if sup != nil && sup.Status().Attached {
				ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
				lspHints, err := sup.InlayHint(ctx, snap.Path, startLine, endLine)
				cancel()
				if err == nil && len(lspHints) > 0 {
					source = "lsp"
					for _, h := range lspHints {
						hints = append(hints, hintPayload{
							Line:  h.Line + 1,
							Col:   h.Col,
							Label: h.Label,
							Kind:  h.Kind,
						})
					}
				}
			}

			if len(hints) == 0 && total > 0 {
				visibleLines := make([]string, 0, endLine-startLine+1)
				for ln := startLine; ln <= endLine; ln++ {
					txt, _ := snap.Rope.LineText(ln)
					visibleLines = append(visibleLines, txt)
				}
				byLine := editorview.InferFallbackInlayHints(snap.Language, visibleLines, startLine+1)
				for ln := startLine + 1; ln <= endLine+1; ln++ {
					for _, h := range byLine[ln] {
						hints = append(hints, hintPayload{
							Line:  ln,
							Col:   h.Col,
							Label: h.Label,
							Kind:  h.Kind,
						})
					}
				}
			}

			if hints == nil {
				hints = []hintPayload{}
			}
			return map[string]any{
				"docId":  string(snap.ID),
				"source": source,
				"hints":  hints,
				"count":  len(hints),
			}, nil
		},
	})
}

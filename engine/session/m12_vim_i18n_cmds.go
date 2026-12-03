package session

import (
	"encoding/json"
	"fmt"
	"strings"

	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/text"
)

func registerM12VimAndI18nCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "editor.vimToggle",
		Summary:     "Enable or disable Mach's optional L4 Vim modal editing layer",
		ParamSchema: `{"enabled": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Enabled *bool `json:"enabled"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			next := !s.prefs.VimMode
			if p.Enabled != nil {
				next = *p.Enabled
			}
			s.prefs.VimMode = next
			s.vimState.Enabled = next
			if next && s.vimState.Mode == "" {
				s.vimState.Mode = editorview.VimNormal
			}
			if next {
				s.vimState.LastStatus = "-- NORMAL --"
			} else {
				s.vimState.LastStatus = ""
			}
			st := s.vimState
			s.mu.Unlock()
			return st, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.vimKey",
		Summary:     "Process one keystroke through the L4 Vim modal state machine and execute the resulting Engine command",
		ParamSchema: `{"docId": "string", "key": "string", "ctrl": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Key   string `json:"key"`
				Ctrl  bool   `json:"ctrl"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.DocID) == "" || p.Key == "" {
				return nil, fmt.Errorf("%w: docId and key are required", ErrInvalidParams)
			}

			s.mu.Lock()
			if _, ok := s.docs[doc.DocID(p.DocID)]; !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			s.vimState.Enabled = s.prefs.VimMode
			action := editorview.HandleVimKey(s.vimState, p.DocID, p.Key, p.Ctrl)
			s.vimState = action.State
			s.mu.Unlock()

			var cmdResult any
			if action.CommandID != "" && action.CommandID != "window.exit" {
				// Handle Ex `:<line>` jump cleanly if targetLine was supplied.
				if tl, ok := action.Params["targetLine"].(int); ok && tl >= 1 {
					s.mu.Lock()
					if snap, exists := s.docs[doc.DocID(p.DocID)]; exists {
						line0 := min(max(0, tl-1), snap.Rope.LineCount()-1)
						if off, err := snap.Rope.LineColToByte(text.LineCol{Line: line0, Col: 0}); err == nil {
							snap.Selections = []doc.Selection{{AnchorOffset: off, HeadOffset: off}}
							s.docs[snap.ID] = snap
						}
					}
					s.mu.Unlock()
				} else {
					paramsRaw, _ := json.Marshal(action.Params)
					res, err := s.Dispatch(action.CommandID, paramsRaw)
					if err != nil {
						return map[string]any{
							"consumed":  action.Consumed,
							"commandId": action.CommandID,
							"state":     action.State,
							"error":     err.Error(),
						}, nil
					}
					cmdResult = res
					// Store yanked line text into Vim register when `yy` ran.
					if action.CommandID == "editor.getSelectedText" {
						if m, ok := res.(map[string]any); ok {
							if txt, ok := m["text"].(string); ok {
								s.mu.Lock()
								s.vimState.Register = txt
								action.State = s.vimState
								s.mu.Unlock()
							}
						}
					}
				}
			}

			return map[string]any{
				"consumed":  action.Consumed,
				"commandId": action.CommandID,
				"state":     action.State,
				"message":   action.Message,
				"result":    cmdResult,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "i18n.getCatalog",
		Summary:     "Return the localized i18n UI string bundle and list of supported locales (en, es, de, ja, zh-Hans)",
		ParamSchema: `{"locale": "optional string", "setActive": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Locale    string `json:"locale"`
				SetActive bool   `json:"setActive"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			loc := strings.TrimSpace(p.Locale)
			if loc != "" && !editorview.IsSupportedLocale(loc) {
				return nil, fmt.Errorf("%w: unsupported locale %q", ErrInvalidParams, loc)
			}
			s.mu.Lock()
			if loc == "" {
				loc = s.prefs.Locale
				if loc == "" {
					loc = "en"
				}
			} else if p.SetActive {
				s.prefs.Locale = loc
			}
			activeLocale := s.prefs.Locale
			s.mu.Unlock()

			return map[string]any{
				"activeLocale":     activeLocale,
				"supportedLocales": editorview.SupportedLocales(),
				"bundle":           editorview.BundleForLocale(loc),
			}, nil
		},
	})
}

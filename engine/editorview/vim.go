package editorview

import (
	"strconv"
	"strings"
)

// VimMode represents the active modal editing state when Vim mode is enabled.
type VimMode string

const (
	VimNormal  VimMode = "normal"
	VimInsert  VimMode = "insert"
	VimVisual  VimMode = "visual"
	VimCommand VimMode = "command"
)

// VimState holds the pure L4 modal editing state machine per session/editor.
type VimState struct {
	Enabled    bool    `json:"enabled"`
	Mode       VimMode `json:"mode"`
	Pending    string  `json:"pending,omitempty"`    // e.g. "g", "d", "y"
	CommandBuf string  `json:"commandBuf,omitempty"` // Ex command buffer after ':'
	Register   string  `json:"register,omitempty"`   // yank/delete register
	LastStatus string  `json:"lastStatus,omitempty"`
}

// DefaultVimState returns a clean VimState (Normal mode when enabled).
func DefaultVimState(enabled bool) VimState {
	return VimState{
		Enabled: enabled,
		Mode:    VimNormal,
	}
}

// VimAction describes the canonical Engine command(s) produced by one Vim keystroke.
type VimAction struct {
	Consumed  bool           `json:"consumed"`
	CommandID string         `json:"commandId,omitempty"`
	Params    map[string]any `json:"params,omitempty"`
	State     VimState       `json:"state"`
	Message   string         `json:"message,omitempty"`
}

// HandleVimKey processes a keystroke against state and translates it into a
// canonical Mach Engine command ID + params (keeping "Everything Is a Command").
func HandleVimKey(state VimState, docID, key string, ctrl bool) VimAction {
	if !state.Enabled {
		return VimAction{Consumed: false, State: state}
	}
	if state.Mode == "" {
		state.Mode = VimNormal
	}

	if key == "Escape" || (ctrl && (key == "[" || key == "c")) {
		state.Mode = VimNormal
		state.Pending = ""
		state.CommandBuf = ""
		state.LastStatus = "-- NORMAL --"
		return VimAction{Consumed: true, State: state, Message: state.LastStatus}
	}

	switch state.Mode {
	case VimInsert:
		// In Insert mode, normal typing/editing passes straight through to the editor.
		return VimAction{Consumed: false, State: state}

	case VimCommand:
		if key == "Backspace" {
			if len(state.CommandBuf) > 0 {
				state.CommandBuf = state.CommandBuf[:len(state.CommandBuf)-1]
			} else {
				state.Mode = VimNormal
			}
			state.LastStatus = ":" + state.CommandBuf
			return VimAction{Consumed: true, State: state, Message: state.LastStatus}
		}
		if key == "Enter" {
			cmd := strings.TrimSpace(state.CommandBuf)
			state.CommandBuf = ""
			state.Mode = VimNormal
			return executeExCommand(state, docID, cmd)
		}
		if len(key) == 1 && !ctrl {
			state.CommandBuf += key
			state.LastStatus = ":" + state.CommandBuf
			return VimAction{Consumed: true, State: state, Message: state.LastStatus}
		}
		return VimAction{Consumed: true, State: state}

	case VimNormal, VimVisual:
		extend := state.Mode == VimVisual
		if state.Pending != "" {
			seq := state.Pending + key
			state.Pending = ""
			switch seq {
			case "gg":
				state.LastStatus = "gg -> top of file"
				return VimAction{
					Consumed:  true,
					CommandID: "editor.moveCursor",
					Params:    map[string]any{"docId": docID, "direction": "docStart", "extend": extend},
					State:     state,
					Message:   state.LastStatus,
				}
			case "dd":
				state.Mode = VimNormal
				state.LastStatus = "dd -> deleted line"
				return VimAction{
					Consumed:  true,
					CommandID: "editor.deleteLine",
					Params:    map[string]any{"docId": docID},
					State:     state,
					Message:   state.LastStatus,
				}
			case "yy":
				state.Mode = VimNormal
				state.LastStatus = "yy -> yanked line"
				return VimAction{
					Consumed:  true,
					CommandID: "editor.getSelectedText",
					Params:    map[string]any{"docId": docID},
					State:     state,
					Message:   state.LastStatus,
				}
			default:
				state.LastStatus = "unrecognized sequence " + seq
				return VimAction{Consumed: true, State: state, Message: state.LastStatus}
			}
		}

		if ctrl {
			switch strings.ToLower(key) {
			case "r":
				state.LastStatus = "redo"
				return VimAction{Consumed: true, CommandID: "edit.redo", Params: map[string]any{}, State: state, Message: state.LastStatus}
			case "d":
				return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "pageDown", "extend": extend}, State: state}
			case "u":
				return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "pageUp", "extend": extend}, State: state}
			}
			return VimAction{Consumed: false, State: state}
		}

		switch key {
		case "h":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "left", "extend": extend}, State: state}
		case "j":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "down", "extend": extend}, State: state}
		case "k":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "up", "extend": extend}, State: state}
		case "l":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "right", "extend": extend}, State: state}
		case "w":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "wordRight", "extend": extend}, State: state}
		case "b":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "wordLeft", "extend": extend}, State: state}
		case "0":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "home", "extend": extend}, State: state}
		case "$":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "end", "extend": extend}, State: state}
		case "G":
			return VimAction{Consumed: true, CommandID: "editor.moveCursor", Params: map[string]any{"docId": docID, "direction": "docEnd", "extend": extend}, State: state}
		case "g", "d", "y":
			state.Pending = key
			state.LastStatus = key
			return VimAction{Consumed: true, State: state, Message: state.LastStatus}
		case "i":
			state.Mode = VimInsert
			state.LastStatus = "-- INSERT --"
			return VimAction{Consumed: true, State: state, Message: state.LastStatus}
		case "a":
			state.Mode = VimInsert
			state.LastStatus = "-- INSERT --"
			return VimAction{
				Consumed:  true,
				CommandID: "editor.moveCursor",
				Params:    map[string]any{"docId": docID, "direction": "right", "extend": false},
				State:     state,
				Message:   state.LastStatus,
			}
		case "o":
			state.Mode = VimInsert
			state.LastStatus = "-- INSERT --"
			return VimAction{
				Consumed:  true,
				CommandID: "editor.newlineIndent",
				Params:    map[string]any{"docId": docID},
				State:     state,
				Message:   state.LastStatus,
			}
		case "v", "V":
			if state.Mode == VimVisual {
				state.Mode = VimNormal
				state.LastStatus = "-- NORMAL --"
			} else {
				state.Mode = VimVisual
				state.LastStatus = "-- VISUAL --"
			}
			return VimAction{Consumed: true, State: state, Message: state.LastStatus}
		case "x":
			state.Mode = VimNormal
			return VimAction{Consumed: true, CommandID: "editor.deleteForward", Params: map[string]any{"docId": docID}, State: state}
		case "u":
			state.Mode = VimNormal
			return VimAction{Consumed: true, CommandID: "edit.undo", Params: map[string]any{}, State: state}
		case "p":
			state.Mode = VimNormal
			if state.Register != "" {
				return VimAction{Consumed: true, CommandID: "editor.typeText", Params: map[string]any{"docId": docID, "text": state.Register}, State: state}
			}
			return VimAction{Consumed: true, State: state, Message: "register empty"}
		case ":":
			state.Mode = VimCommand
			state.CommandBuf = ""
			state.LastStatus = ":"
			return VimAction{Consumed: true, State: state, Message: ":"}
		}
		return VimAction{Consumed: true, State: state}
	}
	return VimAction{Consumed: false, State: state}
}

func executeExCommand(state VimState, docID, cmd string) VimAction {
	switch cmd {
	case "w", "write":
		state.LastStatus = ":w -> saved"
		return VimAction{Consumed: true, CommandID: "doc.save", Params: map[string]any{"docId": docID}, State: state, Message: state.LastStatus}
	case "wq", "x":
		state.LastStatus = ":wq -> saved"
		return VimAction{Consumed: true, CommandID: "doc.save", Params: map[string]any{"docId": docID}, State: state, Message: state.LastStatus}
	case "q", "quit":
		state.LastStatus = ":q"
		return VimAction{Consumed: true, CommandID: "window.exit", Params: map[string]any{}, State: state, Message: state.LastStatus}
	}
	if lineNum, err := strconv.Atoi(cmd); err == nil && lineNum >= 1 {
		state.LastStatus = ":" + cmd
		return VimAction{
			Consumed:  true,
			CommandID: "editor.moveCursor",
			Params:    map[string]any{"docId": docID, "direction": "docStart", "extend": false, "targetLine": lineNum},
			State:     state,
			Message:   state.LastStatus,
		}
	}
	state.LastStatus = "unknown Ex command :" + cmd
	return VimAction{Consumed: true, State: state, Message: state.LastStatus}
}

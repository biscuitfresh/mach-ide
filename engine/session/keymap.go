package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// KeyBinding describes one effective keyboard shortcut in Mach's keymap.
type KeyBinding struct {
	ActionID string `json:"actionId"`
	Label    string `json:"label"`
	Shortcut string `json:"shortcut"`
	Custom   bool   `json:"custom,omitempty"`
}

// KeymapConflict reports two or more actions bound to the same shortcut.
type KeymapConflict struct {
	Shortcut  string   `json:"shortcut"`
	ActionIDs []string `json:"actionIds"`
}

// KeymapProfile is the persisted + computed keymap configuration.
type KeymapProfile struct {
	Preset    string            `json:"preset"` // "intellij" | "vscode" | "macos" | "eclipse"
	Overrides map[string]string `json:"overrides"`
	Bindings  []KeyBinding      `json:"bindings"`
	Conflicts []KeymapConflict  `json:"conflicts,omitempty"`
}

type persistedKeymap struct {
	Preset    string            `json:"preset"`
	Overrides map[string]string `json:"overrides"`
}

type keymapActionMeta struct {
	ActionID string
	Label    string
	IntelliJ string
	VSCode   string
	MacOS    string
	Eclipse  string
}

var canonicalKeymapActions = []keymapActionMeta{
	{ActionID: "navigate.searchEverywhere", Label: "Search Everywhere", IntelliJ: "Ctrl+Shift+A", VSCode: "Ctrl+Shift+P", MacOS: "Meta+Shift+A", Eclipse: "Ctrl+3"},
	{ActionID: "navigate.findInFiles", Label: "Find in Files", IntelliJ: "Ctrl+Shift+F", VSCode: "Ctrl+Shift+F", MacOS: "Meta+Shift+F", Eclipse: "Ctrl+H"},
	{ActionID: "navigate.replaceInFiles", Label: "Replace in Files", IntelliJ: "Ctrl+Shift+R", VSCode: "Ctrl+Shift+H", MacOS: "Meta+Shift+R", Eclipse: "Ctrl+Shift+H"},
	{ActionID: "navigate.findUsages", Label: "Find Usages", IntelliJ: "Alt+F7", VSCode: "Shift+F12", MacOS: "Alt+F7", Eclipse: "Ctrl+Shift+G"},
	{ActionID: "navigate.goToDeclaration", Label: "Go to Declaration", IntelliJ: "Ctrl+B", VSCode: "F12", MacOS: "Meta+B", Eclipse: "F3"},
	{ActionID: "code.contextActions", Label: "Quick Fix / Context Actions", IntelliJ: "Alt+Enter", VSCode: "Ctrl+.", MacOS: "Alt+Enter", Eclipse: "Ctrl+1"},
	{ActionID: "refactor.rename", Label: "Rename Symbol", IntelliJ: "Shift+F6", VSCode: "F2", MacOS: "Shift+F6", Eclipse: "Alt+Shift+R"},
	{ActionID: "doc.save", Label: "Save File", IntelliJ: "Ctrl+S", VSCode: "Ctrl+S", MacOS: "Meta+S", Eclipse: "Ctrl+S"},
	{ActionID: "doc.close", Label: "Close Editor Tab", IntelliJ: "Ctrl+F4", VSCode: "Ctrl+W", MacOS: "Meta+W", Eclipse: "Ctrl+W"},
	{ActionID: "edit.undo", Label: "Undo", IntelliJ: "Ctrl+Z", VSCode: "Ctrl+Z", MacOS: "Meta+Z", Eclipse: "Ctrl+Z"},
	{ActionID: "edit.redo", Label: "Redo", IntelliJ: "Ctrl+Shift+Z", VSCode: "Ctrl+Y", MacOS: "Meta+Shift+Z", Eclipse: "Ctrl+Y"},
	{ActionID: "editor.deleteLine", Label: "Delete Line", IntelliJ: "Ctrl+Y", VSCode: "Ctrl+Shift+K", MacOS: "Meta+Backspace", Eclipse: "Ctrl+D"},
	{ActionID: "editor.duplicateLine", Label: "Duplicate Line", IntelliJ: "Ctrl+D", VSCode: "Alt+Shift+Down", MacOS: "Meta+D", Eclipse: "Ctrl+Alt+Down"},
	{ActionID: "editor.moveLine", Label: "Move Line Up / Down", IntelliJ: "Alt+Shift+Up", VSCode: "Alt+Up", MacOS: "Alt+Shift+Up", Eclipse: "Alt+Up"},
	{ActionID: "editor.toggleComment", Label: "Toggle Line Comment", IntelliJ: "Ctrl+/", VSCode: "Ctrl+/", MacOS: "Meta+/", Eclipse: "Ctrl+/"},
	{ActionID: "editor.format", Label: "Reformat Code", IntelliJ: "Ctrl+Alt+L", VSCode: "Alt+Shift+F", MacOS: "Meta+Alt+L", Eclipse: "Ctrl+Shift+F"},
	{ActionID: "edit.expandSelection", Label: "Extend Selection", IntelliJ: "Ctrl+W", VSCode: "Alt+Shift+Right", MacOS: "Alt+Up", Eclipse: "Alt+Shift+Up"},
	{ActionID: "edit.shrinkSelection", Label: "Shrink Selection", IntelliJ: "Ctrl+Shift+W", VSCode: "Alt+Shift+Left", MacOS: "Alt+Down", Eclipse: "Alt+Shift+Down"},
	{ActionID: "editor.toggleFold", Label: "Toggle Code Fold", IntelliJ: "Ctrl+.", VSCode: "Ctrl+Shift+[", MacOS: "Meta+.", Eclipse: "Ctrl+Shift+/"},
	{ActionID: "editor.addCursor", Label: "Add Caret Below", IntelliJ: "Ctrl+Alt+Down", VSCode: "Ctrl+Alt+Down", MacOS: "Meta+Alt+Down", Eclipse: "Ctrl+Alt+Shift+Down"},
	{ActionID: "flutter.hotReload", Label: "Flutter Stateful Hot Reload", IntelliJ: "Ctrl+\\", VSCode: "Ctrl+F5", MacOS: "Meta+\\", Eclipse: "Ctrl+\\"},
	{ActionID: "window.splitEditorVertical", Label: "Split Editor Vertically", IntelliJ: "Ctrl+Shift+\\", VSCode: "Ctrl+Alt+\\", MacOS: "Meta+Shift+\\", Eclipse: "Ctrl+Shift+["},
	{ActionID: "window.toggleProjectDock", Label: "Toggle Project Tool Window", IntelliJ: "Alt+1", VSCode: "Ctrl+B", MacOS: "Meta+1", Eclipse: "Alt+1"},
	{ActionID: "window.toggleRunDock", Label: "Toggle Run Tool Window", IntelliJ: "Alt+4", VSCode: "Ctrl+J", MacOS: "Meta+4", Eclipse: "Alt+4"},
	{ActionID: "window.toggleFlutterInspector", Label: "Toggle Flutter Inspector", IntelliJ: "Alt+7", VSCode: "Ctrl+Shift+I", MacOS: "Meta+7", Eclipse: "Alt+7"},
	{ActionID: "window.cycleTheme", Label: "Switch Appearance Theme", IntelliJ: "Ctrl+`", VSCode: "Ctrl+K", MacOS: "Ctrl+`", Eclipse: "Ctrl+`"},
	{ActionID: "window.openKeymap", Label: "Open Keymap Editor", IntelliJ: "Ctrl+Alt+K", VSCode: "Ctrl+Alt+K", MacOS: "Meta+Alt+K", Eclipse: "Ctrl+Shift+L"},
}

var allowedKeymapPresets = map[string]bool{
	"intellij": true,
	"vscode":   true,
	"macos":    true,
	"eclipse":  true,
}

func defaultPersistedKeymap() persistedKeymap {
	return persistedKeymap{
		Preset:    "intellij",
		Overrides: make(map[string]string),
	}
}

func validateKeymapPreset(preset string) error {
	if !allowedKeymapPresets[preset] {
		return fmt.Errorf("keymap: unsupported preset %q (expected intellij|vscode|macos|eclipse)", preset)
	}
	return nil
}

// validateShortcut checks that a non-empty shortcut string is safe and well-formed
// (e.g. "Ctrl+Shift+A", "Alt+1", "F5"). Empty string is allowed to clear overrides.
func validateShortcut(shortcut string) error {
	if shortcut == "" {
		return nil
	}
	if len(shortcut) > 48 {
		return fmt.Errorf("keymap: shortcut too long")
	}
	for _, r := range shortcut {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("keymap: shortcut contains control characters")
		}
	}
	parts := strings.Split(shortcut, "+")
	if len(parts) == 0 {
		return fmt.Errorf("keymap: empty shortcut")
	}
	validMods := map[string]bool{"Ctrl": true, "Alt": true, "Shift": true, "Meta": true, "Cmd": true}
	for i := 0; i < len(parts)-1; i++ {
		if !validMods[parts[i]] {
			return fmt.Errorf("keymap: invalid modifier %q in %q", parts[i], shortcut)
		}
	}
	last := parts[len(parts)-1]
	if strings.TrimSpace(last) == "" {
		return fmt.Errorf("keymap: missing key in %q", shortcut)
	}
	return nil
}

func knownKeymapAction(reg *CommandRegistry, actionID string) bool {
	if _, ok := reg.Find(actionID); ok {
		return true
	}
	for _, meta := range canonicalKeymapActions {
		if meta.ActionID == actionID {
			return true
		}
	}
	return false
}

func buildKeymapProfile(km persistedKeymap) KeymapProfile {
	overridesCopy := make(map[string]string, len(km.Overrides))
	for k, v := range km.Overrides {
		overridesCopy[k] = v
	}

	bindings := make([]KeyBinding, 0, len(canonicalKeymapActions)+len(km.Overrides))
	seen := make(map[string]bool, len(canonicalKeymapActions))
	for _, meta := range canonicalKeymapActions {
		seen[meta.ActionID] = true
		sc := meta.IntelliJ
		switch km.Preset {
		case "vscode":
			sc = meta.VSCode
		case "macos":
			sc = meta.MacOS
		case "eclipse":
			sc = meta.Eclipse
		}
		custom := false
		if ov, ok := km.Overrides[meta.ActionID]; ok && ov != "" {
			sc = ov
			custom = true
		}
		bindings = append(bindings, KeyBinding{
			ActionID: meta.ActionID,
			Label:    meta.Label,
			Shortcut: sc,
			Custom:   custom,
		})
	}

	// Include overrides for any non-canonical registered command IDs.
	extraIDs := make([]string, 0)
	for id := range km.Overrides {
		if !seen[id] {
			extraIDs = append(extraIDs, id)
		}
	}
	sort.Strings(extraIDs)
	for _, id := range extraIDs {
		bindings = append(bindings, KeyBinding{
			ActionID: id,
			Label:    id,
			Shortcut: km.Overrides[id],
			Custom:   true,
		})
	}

	byShortcut := make(map[string][]string, len(bindings))
	for _, b := range bindings {
		if b.Shortcut == "" {
			continue
		}
		norm := strings.ToLower(b.Shortcut)
		byShortcut[norm] = append(byShortcut[norm], b.ActionID)
	}
	var conflicts []KeymapConflict
	for _, b := range bindings {
		if b.Shortcut == "" {
			continue
		}
		norm := strings.ToLower(b.Shortcut)
		if ids := byShortcut[norm]; len(ids) > 1 {
			conflicts = append(conflicts, KeymapConflict{
				Shortcut:  b.Shortcut,
				ActionIDs: ids,
			})
			delete(byShortcut, norm)
		}
	}

	return KeymapProfile{
		Preset:    km.Preset,
		Overrides: overridesCopy,
		Bindings:  bindings,
		Conflicts: conflicts,
	}
}

func keymapFilePath(rootDir string) string {
	return filepath.Join(rootDir, ".mach", "keymap.json")
}

func (s *Session) loadKeymapFromDisk(rootDir string) {
	if rootDir == "" {
		return
	}
	raw, err := s.fsys.ReadFile(keymapFilePath(rootDir), 64<<10)
	if err != nil {
		return
	}
	var loaded persistedKeymap
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	if err := validateKeymapPreset(loaded.Preset); err != nil {
		return
	}
	if loaded.Overrides == nil {
		loaded.Overrides = make(map[string]string)
	}
	for _, sc := range loaded.Overrides {
		if err := validateShortcut(sc); err != nil {
			return
		}
	}
	s.mu.Lock()
	s.keymap = loaded
	s.mu.Unlock()
}

func (s *Session) saveKeymapToDisk(rootDir string, km persistedKeymap) error {
	if rootDir == "" {
		return nil
	}
	data, err := json.MarshalIndent(km, "", "  ")
	if err != nil {
		return err
	}
	_, err = s.fsys.WriteFileAtomic(keymapFilePath(rootDir), append(data, '\n'), "keymap.save")
	return err
}

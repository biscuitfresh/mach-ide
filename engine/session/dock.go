package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
)

// DockLayout holds the persistent geometry, split state, and detached panel set
// of Mach's IntelliJ-style tool-window shell.
type DockLayout struct {
	ShowProject          bool     `json:"showProject"`
	ShowBottom           bool     `json:"showBottom"`
	ShowFlutterInspector bool     `json:"showFlutterInspector"`
	LeftWidth            float64  `json:"leftWidth"`
	RightWidth           float64  `json:"rightWidth"`
	BottomHeight         float64  `json:"bottomHeight"`
	EditorSplitMode      string   `json:"editorSplitMode"` // "single" | "vertical"
	DetachedPanels       []string `json:"detachedPanels"`
}

// DefaultDockLayout returns Mach's out-of-the-box balanced docking geometry.
// Like IntelliJ Islands, the right inspector rail starts collapsed so the editor
// and full-width bottom dock get maximum breathing room out of the box.
func DefaultDockLayout() DockLayout {
	return DockLayout{
		ShowProject:          true,
		ShowBottom:           true,
		ShowFlutterInspector: false,
		LeftWidth:            265,
		RightWidth:           260,
		BottomHeight:         230,
		EditorSplitMode:      "single",
		DetachedPanels:       []string{},
	}
}

// MaxDockBottomHeight bounds the persisted bottom dock height. The desktop
// shell further limits the rendered height so the editor keeps a usable
// minimum; this ceiling only rejects nonsensical values.
const MaxDockBottomHeight = 4000

// ValidateDockLayout rejects out-of-range dimensions or unknown panel IDs.
func ValidateDockLayout(d DockLayout) error {
	if d.LeftWidth < 140 || d.LeftWidth > 640 {
		return fmt.Errorf("leftWidth must be in 140..640 (got %v)", d.LeftWidth)
	}
	if d.RightWidth < 140 || d.RightWidth > 640 {
		return fmt.Errorf("rightWidth must be in 140..640 (got %v)", d.RightWidth)
	}
	if d.BottomHeight < 80 || d.BottomHeight > MaxDockBottomHeight {
		return fmt.Errorf("bottomHeight must be in 80..%d (got %v)", MaxDockBottomHeight, d.BottomHeight)
	}
	if d.EditorSplitMode != "single" && d.EditorSplitMode != "vertical" {
		return fmt.Errorf("editorSplitMode must be \"single\" or \"vertical\" (got %q)", d.EditorSplitMode)
	}
	allowedPanels := []string{"project", "run", "flutterInspector"}
	seen := make(map[string]bool, len(d.DetachedPanels))
	for _, p := range d.DetachedPanels {
		if !slices.Contains(allowedPanels, p) {
			return fmt.Errorf("unknown detached panel %q", p)
		}
		if seen[p] {
			return fmt.Errorf("duplicate detached panel %q", p)
		}
		seen[p] = true
	}
	return nil
}

func dockLayoutPath(rootDir string) string {
	return filepath.Join(rootDir, ".mach", "layout.json")
}

func (s *Session) loadDockLayoutFromDisk(rootDir string) {
	if rootDir == "" {
		return
	}
	raw, err := s.fsys.ReadFile(dockLayoutPath(rootDir), 64<<10)
	if err != nil {
		return
	}
	var loaded DockLayout
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	if loaded.DetachedPanels == nil {
		loaded.DetachedPanels = []string{}
	}
	if err := ValidateDockLayout(loaded); err != nil {
		return
	}
	s.mu.Lock()
	s.dockLayout = loaded
	s.mu.Unlock()
}

func (s *Session) saveDockLayoutToDisk(rootDir string, layout DockLayout) error {
	if rootDir == "" {
		return nil
	}
	data, err := json.MarshalIndent(layout, "", "  ")
	if err != nil {
		return err
	}
	_, err = s.fsys.WriteFileAtomic(dockLayoutPath(rootDir), append(data, '\n'), "workspace.setDockLayout")
	return err
}

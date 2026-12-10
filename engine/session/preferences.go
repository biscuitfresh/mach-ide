package session

import (
	"errors"
	"fmt"
	"strings"

	"mach.dev/engine/editorview"
)

// Preferences holds Mach's typed user settings. `go run ./cmd/xtask scorecard`
// audits every exported field on Preferences to guarantee "settings that do nothing: 0".
type Preferences struct {
	Theme            string  `json:"theme"`                 // "islands-dark" | "darcula" | "islands-light" | "high-contrast"
	UIFontSize       int     `json:"uiFontSize"`            // 10..24 pt
	UIZoom           float64 `json:"uiZoom"`                // 0.8..2.2 global UI scale factor (default 1.35)
	EditorFontSize   int     `json:"editorFontSize"`        // 10..32 pt
	FontLigatures    bool    `json:"fontLigatures"`         // enable JetBrains Mono programming ligatures (!=, ->, <=); off by default
	TabSize          int     `json:"tabSize"`               // 1..8 spaces
	SoftWrapColumn   int     `json:"softWrapColumn"`        // 0 (off) or 40..240 chars
	FormatOnSave     bool    `json:"formatOnSave"`          // formats Go/Java buffers on doc.save
	AutoSave         bool    `json:"autoSave"`              // automatically saves dirty buffers on idle, tab switch/close, and app exit
	HotReloadOnSave  bool    `json:"hotReloadOnSave"`       // triggers Flutter Hot Reload when saving .dart buffers
	CheckForUpdates  bool    `json:"checkForUpdates"`       // checks GitHub Releases on startup for newer Mach IDE versions
	HistoryMaxDepth  int     `json:"historyMaxDepth"`       // undo transaction depth (10..5000)
	ViewportMaxLines int     `json:"viewportMaxLines"`      // default virtualized viewport height (20..500)
	VimMode          bool    `json:"vimMode"`               // optional L4 Vim modal editing layer
	Locale           string  `json:"locale"`                // i18n locale ("en" | "es" | "de" | "ja" | "zh-Hans")
	GoPath           string  `json:"goPath,omitempty"`      // custom Go SDK directory or `go` binary path
	FlutterPath      string  `json:"flutterPath,omitempty"` // custom Flutter SDK directory or `flutter` binary path
	JavaHome         string  `json:"javaHome,omitempty"`    // custom JDK home (`JAVA_HOME`) or `java` binary path
	GradlePath       string  `json:"gradlePath,omitempty"`  // custom Gradle home directory or `gradle` binary path
	MavenPath        string  `json:"mavenPath,omitempty"`   // custom Maven home directory or `mvn` binary path
}

var allowedThemes = map[string]bool{
	"islands-dark":  true,
	"darcula":       true,
	"islands-light": true,
	"high-contrast": true,
}

func DefaultPreferences() Preferences {
	return Preferences{
		Theme:            "islands-dark",
		UIFontSize:       13,
		UIZoom:           1.35,
		EditorFontSize:   14,
		FontLigatures:    false,
		TabSize:          4,
		SoftWrapColumn:   0,
		FormatOnSave:     true,
		AutoSave:         true,
		HotReloadOnSave:  true,
		CheckForUpdates:  true,
		HistoryMaxDepth:  500,
		ViewportMaxLines: 80,
		VimMode:          false,
		Locale:           "en",
	}
}

func ValidatePreferences(p Preferences) error {
	if !allowedThemes[p.Theme] {
		return fmt.Errorf("prefs: unsupported theme %q", p.Theme)
	}
	if p.UIFontSize < 10 || p.UIFontSize > 24 {
		return errors.New("prefs: uiFontSize must be in 10..24")
	}
	if p.UIZoom < 0.8 || p.UIZoom > 2.2 {
		return errors.New("prefs: uiZoom must be in 0.8..2.2")
	}
	if p.EditorFontSize < 10 || p.EditorFontSize > 32 {
		return errors.New("prefs: editorFontSize must be in 10..32")
	}
	if p.TabSize < 1 || p.TabSize > 8 {
		return errors.New("prefs: tabSize must be in 1..8")
	}
	if p.SoftWrapColumn != 0 && (p.SoftWrapColumn < 40 || p.SoftWrapColumn > 240) {
		return errors.New("prefs: softWrapColumn must be 0 or in 40..240")
	}
	if p.HistoryMaxDepth < 10 || p.HistoryMaxDepth > 5000 {
		return errors.New("prefs: historyMaxDepth must be in 10..5000")
	}
	if p.ViewportMaxLines < 20 || p.ViewportMaxLines > 500 {
		return errors.New("prefs: viewportMaxLines must be in 20..500")
	}
	if p.Locale != "" && !editorview.IsSupportedLocale(p.Locale) {
		return fmt.Errorf("prefs: unsupported locale %q", p.Locale)
	}
	for name, val := range map[string]string{
		"goPath":      p.GoPath,
		"flutterPath": p.FlutterPath,
		"javaHome":    p.JavaHome,
		"gradlePath":  p.GradlePath,
		"mavenPath":   p.MavenPath,
	} {
		if strings.ContainsRune(val, '\x00') {
			return fmt.Errorf("prefs: %s contains NUL byte", name)
		}
	}
	return nil
}

// AppearanceViewModel exposes theme, typography, zoom, modal & locale tokens derived
// from Preferences to any UI shell (`L6`). Every UI/editor field of Preferences is consumed here.
type AppearanceViewModel struct {
	Theme          string  `json:"theme"`
	UIFontSize     int     `json:"uiFontSize"`
	UIZoom         float64 `json:"uiZoom"`
	EditorFontSize  int     `json:"editorFontSize"`
	FontLigatures   bool    `json:"fontLigatures"`
	TabSize         int     `json:"tabSize"`
	SoftWrapColumn int     `json:"softWrapColumn"`
	FormatOnSave   bool    `json:"formatOnSave"`
	AutoSave        bool    `json:"autoSave"`
	CheckForUpdates bool    `json:"checkForUpdates"`
	VimMode         bool    `json:"vimMode"`
	Locale         string  `json:"locale"`
}

func (p Preferences) Appearance() AppearanceViewModel {
	loc := p.Locale
	if loc == "" {
		loc = "en"
	}
	zoom := p.UIZoom
	if zoom < 0.8 || zoom > 2.2 {
		zoom = 1.35
	}
	return AppearanceViewModel{
		Theme:          p.Theme,
		UIFontSize:     p.UIFontSize,
		UIZoom:         zoom,
		EditorFontSize:  p.EditorFontSize,
		FontLigatures:   p.FontLigatures,
		TabSize:         p.TabSize,
		SoftWrapColumn: p.SoftWrapColumn,
		FormatOnSave:   p.FormatOnSave,
		AutoSave:        p.AutoSave,
		CheckForUpdates: p.CheckForUpdates,
		VimMode:         p.VimMode,
		Locale:         loc,
	}
}

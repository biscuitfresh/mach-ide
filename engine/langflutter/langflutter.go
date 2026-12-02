// Package langflutter provides Mach's L3 Dart & Flutter intelligence: fast
// widget/entrypoint/test stub discovery, `flutter daemon` Stateful Hot Reload
// contracts, and bidirectional Dart VM Service Widget Inspector tree models.
//
// Layer: L3 (depends only on L0-L2).
package langflutter

import (
	"regexp"
	"strings"

	"mach.dev/engine/doc"
	"mach.dev/engine/index"
)

type TargetKind string

const (
	TargetDartMain   TargetKind = "dart.main"
	TargetWidget     TargetKind = "flutter.widget"
	TargetWidgetTest TargetKind = "flutter.test"
)

// GutterTarget represents an actionable gutter icon in a Dart/Flutter source buffer.
type GutterTarget struct {
	Kind TargetKind `json:"kind"`
	Name string     `json:"name"`
	Path string     `json:"path"`
	Line int        `json:"line"` // 1-based line
}

// WidgetInspectorNode models a live widget instance from the Dart VM Service
// mapped directly back to its constructor source coordinates.
type WidgetInspectorNode struct {
	ID         string                `json:"id"`
	WidgetType string                `json:"widgetType"`
	SourcePath string                `json:"sourcePath,omitempty"`
	Line       int                   `json:"line,omitempty"`
	RenderBox  string                `json:"renderBox,omitempty"`
	Children   []WidgetInspectorNode `json:"children,omitempty"`
}

// HotReloadReport summarizes a Stateful Hot Reload or Hot Restart cycle.
type HotReloadReport struct {
	Mode           string `json:"mode"` // "hot_reload" | "hot_restart"
	Status         string `json:"status"`
	ReloadedLibs   int    `json:"reloadedLibs"`
	Reassembled    int    `json:"reassembledWidgets"`
	ElapsedMillis  int64  `json:"elapsedMillis"`
	DaemonAttached bool   `json:"daemonAttached"`
}

var (
	dartClassRe = regexp.MustCompile(`^\s*(?:abstract\s+|sealed\s+|final\s+)?class\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s+extends\s+([A-Za-z_][A-Za-z0-9_]*))?`)
	dartMainRe  = regexp.MustCompile(`^\s*(?:Future<void>|void)\s+main\s*\(`)
	dartTestRe  = regexp.MustCompile(`^\s*(?:test|testWidgets)\s*\(\s*['"]([^'"]+)['"]`)
)

// InspectDartSource scans Dart source lines for Widget classes, `main()`, and
// `test`/`testWidgets` blocks without requiring an external Analysis Server warm-up.
func InspectDartSource(path string, src string) ([]GutterTarget, []index.SymbolStub) {
	lines := strings.Split(src, "\n")
	var targets []GutterTarget
	var stubs []index.SymbolStub

	for i, line := range lines {
		lineNum := i + 1
		if m := dartClassRe.FindStringSubmatch(line); m != nil {
			className := m[1]
			superName := m[2]
			isWidget := strings.HasSuffix(superName, "Widget") || strings.HasSuffix(superName, "RenderObjectWidget")
			symKind := index.SymbolClass
			if isWidget {
				symKind = index.SymbolWidget
				targets = append(targets, GutterTarget{
					Kind: TargetWidget, Name: className, Path: path, Line: lineNum,
				})
			}
			stubs = append(stubs, index.SymbolStub{
				Name: className, Kind: symKind, Language: doc.LangDart, Path: path, Line: lineNum,
			})
			continue
		}
		if dartMainRe.MatchString(line) {
			targets = append(targets, GutterTarget{
				Kind: TargetDartMain, Name: "main", Path: path, Line: lineNum,
			})
			stubs = append(stubs, index.SymbolStub{
				Name: "main", Kind: index.SymbolFunc, Language: doc.LangDart, Path: path, Line: lineNum,
			})
			continue
		}
		if m := dartTestRe.FindStringSubmatch(line); m != nil {
			targets = append(targets, GutterTarget{
				Kind: TargetWidgetTest, Name: m[1], Path: path, Line: lineNum,
			})
			stubs = append(stubs, index.SymbolStub{
				Name: m[1], Kind: index.SymbolTest, Language: doc.LangDart, Path: path, Line: lineNum,
			})
		}
	}
	return targets, stubs
}

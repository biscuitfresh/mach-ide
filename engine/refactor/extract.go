package refactor

import (
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"unicode"

	"mach.dev/engine/doc"
)

// PlanExtractFunction extracts the selected range [startOffset, endOffset) into
// a new Go or Dart function/method placed cleanly after the enclosing declaration.
func PlanExtractFunction(
	snap doc.BufferSnapshot,
	startOffset, endOffset int,
	funcName string,
) (Plan, error) {
	if err := ValidateIdentifier(funcName); err != nil {
		return Plan{}, err
	}
	src := snap.Rope.String()
	if startOffset < 0 || endOffset <= startOffset || endOffset > len(src) {
		return Plan{}, fmt.Errorf("refactor: invalid selection range [%d,%d)", startOffset, endOffset)
	}
	selected := strings.TrimSpace(src[startOffset:endOffset])
	if selected == "" {
		return Plan{}, fmt.Errorf("refactor: selection must contain code to extract")
	}

	cleanPath := filepath.Clean(snap.Path)
	snaps := map[string]doc.BufferSnapshot{cleanPath: snap}

	var edits []TextEdit
	switch snap.Language {
	case doc.LangGo:
		insertAt := findEnclosingGoDeclEnd(cleanPath, src, startOffset)
		bodyLines := indentBlock(selected, "\t")
		newFunc := fmt.Sprintf("\n\nfunc %s() {\n%s\n}\n", funcName, bodyLines)
		callExpr := funcName + "()"
		edits = []TextEdit{
			{StartOffset: startOffset, EndOffset: endOffset, NewText: callExpr},
			{StartOffset: insertAt, EndOffset: insertAt, NewText: newFunc},
		}
	case doc.LangJava:
		insertAt := findEnclosingJavaClassClose(src, startOffset)
		staticMod := ""
		if isInsideJavaStaticMethod(src, startOffset) {
			staticMod = "static "
		}
		bodyLines := indentBlock(selected, "        ")
		newMethod := fmt.Sprintf("\n    private %svoid %s() {\n%s\n    }\n", staticMod, funcName, bodyLines)
		callExpr := funcName + "();"
		if !strings.HasSuffix(selected, ";") {
			callExpr = funcName + "()"
		}
		edits = []TextEdit{
			{StartOffset: startOffset, EndOffset: endOffset, NewText: callExpr},
			{StartOffset: insertAt, EndOffset: insertAt, NewText: newMethod},
		}
	default:
		insertAt := len(src)
		bodyLines := indentBlock(selected, "  ")
		newFunc := fmt.Sprintf("\n\nvoid %s() {\n%s\n}\n", funcName, bodyLines)
		callExpr := funcName + "();"
		if !strings.HasSuffix(selected, ";") {
			callExpr = funcName + "()"
		}
		edits = []TextEdit{
			{StartOffset: startOffset, EndOffset: endOffset, NewText: callExpr},
			{StartOffset: insertAt, EndOffset: insertAt, NewText: newFunc},
		}
	}

	return BuildPlan(
		RefactorExtractFunction,
		fmt.Sprintf("Extract function %s", funcName),
		snaps,
		map[string][]TextEdit{cleanPath: edits},
	)
}

// PlanExtractFlutterWidget extracts a selected Dart widget expression into a
// new StatelessWidget class and replaces the selection with `const <Widget>()`.
func PlanExtractFlutterWidget(
	snap doc.BufferSnapshot,
	startOffset, endOffset int,
	widgetName string,
) (Plan, error) {
	if err := ValidateIdentifier(widgetName); err != nil {
		return Plan{}, err
	}
	firstRune := rune(widgetName[0])
	if !unicode.IsUpper(firstRune) {
		return Plan{}, fmt.Errorf("refactor: Flutter widget name %q must start with an uppercase letter", widgetName)
	}
	src := snap.Rope.String()
	if startOffset < 0 || endOffset <= startOffset || endOffset > len(src) {
		return Plan{}, fmt.Errorf("refactor: invalid selection range [%d,%d)", startOffset, endOffset)
	}
	expr := strings.TrimSpace(src[startOffset:endOffset])
	expr = strings.TrimSuffix(expr, ",")
	expr = strings.TrimSuffix(expr, ";")
	if expr == "" {
		return Plan{}, fmt.Errorf("refactor: selection must contain a Flutter widget expression")
	}

	trailingComma := strings.HasSuffix(strings.TrimSpace(src[startOffset:endOffset]), ",")
	callSite := fmt.Sprintf("const %s()", widgetName)
	if trailingComma {
		callSite += ","
	}

	widgetClass := fmt.Sprintf(
		"\n\nclass %s extends StatelessWidget {\n"+
			"  const %s({super.key});\n\n"+
			"  @override\n"+
			"  Widget build(BuildContext context) {\n"+
			"    return %s;\n"+
			"  }\n"+
			"}\n",
		widgetName,
		widgetName,
		expr,
	)

	cleanPath := filepath.Clean(snap.Path)
	snaps := map[string]doc.BufferSnapshot{cleanPath: snap}
	edits := []TextEdit{
		{StartOffset: startOffset, EndOffset: endOffset, NewText: callSite},
		{StartOffset: len(src), EndOffset: len(src), NewText: widgetClass},
	}
	return BuildPlan(
		RefactorExtractWidget,
		fmt.Sprintf("Extract Flutter Widget %s", widgetName),
		snaps,
		map[string][]TextEdit{cleanPath: edits},
	)
}

// PlanWrapFlutterWidget wraps a selected Dart widget expression in Padding,
// Column, Row, Center, Container, or Builder (IntelliJ Flutter Alt+Enter).
func PlanWrapFlutterWidget(
	snap doc.BufferSnapshot,
	startOffset, endOffset int,
	wrapper string,
) (Plan, error) {
	src := snap.Rope.String()
	if startOffset < 0 || endOffset <= startOffset || endOffset > len(src) {
		return Plan{}, fmt.Errorf("refactor: invalid selection range [%d,%d)", startOffset, endOffset)
	}
	rawSel := strings.TrimSpace(src[startOffset:endOffset])
	trailingComma := strings.HasSuffix(rawSel, ",")
	expr := strings.TrimSuffix(rawSel, ",")
	if expr == "" {
		return Plan{}, fmt.Errorf("refactor: selection must contain a widget expression")
	}

	var wrapped string
	switch wrapper {
	case "Padding":
		wrapped = fmt.Sprintf("Padding(\n  padding: const EdgeInsets.all(8.0),\n  child: %s,\n)", expr)
	case "Column":
		wrapped = fmt.Sprintf("Column(\n  children: <Widget>[\n    %s,\n  ],\n)", expr)
	case "Row":
		wrapped = fmt.Sprintf("Row(\n  children: <Widget>[\n    %s,\n  ],\n)", expr)
	case "Center":
		wrapped = fmt.Sprintf("Center(\n  child: %s,\n)", expr)
	case "Builder":
		wrapped = fmt.Sprintf("Builder(\n  builder: (BuildContext context) {\n    return %s;\n  },\n)", expr)
	case "Container":
		wrapped = fmt.Sprintf("Container(\n  child: %s,\n)", expr)
	default:
		return Plan{}, fmt.Errorf("refactor: unsupported Flutter widget wrapper %q", wrapper)
	}
	if trailingComma {
		wrapped += ","
	}

	cleanPath := filepath.Clean(snap.Path)
	snaps := map[string]doc.BufferSnapshot{cleanPath: snap}
	return BuildPlan(
		RefactorWrapWidget,
		fmt.Sprintf("Wrap with %s", wrapper),
		snaps,
		map[string][]TextEdit{
			cleanPath: {{StartOffset: startOffset, EndOffset: endOffset, NewText: wrapped}},
		},
	)
}

func findEnclosingGoDeclEnd(path, src string, offset int) int {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return len(src)
	}
	tfile := fset.File(file.Pos())
	if tfile == nil {
		return len(src)
	}
	for _, decl := range file.Decls {
		s := tfile.Offset(decl.Pos())
		e := tfile.Offset(decl.End())
		if offset >= s && offset <= e && e <= len(src) {
			return e
		}
	}
	return len(src)
}

func indentBlock(code, prefix string) string {
	lines := strings.Split(code, "\n")
	for i, ln := range lines {
		if strings.TrimSpace(ln) != "" {
			lines[i] = prefix + strings.TrimLeft(ln, " \t")
		}
	}
	return strings.Join(lines, "\n")
}

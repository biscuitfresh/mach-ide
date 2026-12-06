package refactor

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"mach.dev/engine/doc"
)

type javaField struct {
	Type    string
	Name    string
	IsFinal bool
}

type javaClassBlock struct {
	Name       string
	StartOff   int
	BodyStart  int // byte offset right after `{`
	CloseBrace int // byte offset of matching `}`
	Fields     []javaField
	Methods    map[string]bool
}

var (
	javaClassHeaderRe = regexp.MustCompile(`\b(?:class|record|enum)\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`)
	javaFieldDeclRe   = regexp.MustCompile(`^(?:(?:private|protected|public|final|volatile|transient)\s+)+([A-Za-z_$][A-Za-z0-9_$.<>?,\[\]\s]*?)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:=[^;]+)?;$`)
	javaMethodSigRe   = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)
)

func javaIdentifierAt(src string, line, col int) string {
	lines := strings.Split(src, "\n")
	if line < 0 || line >= len(lines) {
		return ""
	}
	l := lines[line]
	if col < 0 {
		col = 0
	}
	if col > len(l) {
		col = len(l)
	}
	if col == len(l) && col > 0 {
		col--
	}
	if col < len(l) && !isJavaIdentPart(l[col]) && col > 0 && isJavaIdentPart(l[col-1]) {
		col--
	}
	if col >= len(l) || !isJavaIdentPart(l[col]) {
		return ""
	}
	start := col
	for start > 0 && isJavaIdentPart(l[start-1]) {
		start--
	}
	end := col + 1
	for end < len(l) && isJavaIdentPart(l[end]) {
		end++
	}
	return l[start:end]
}

func isJavaIdentPart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

// findEnclosingJavaClassClose returns the byte offset of the enclosing class's
// closing `}` (so newly extracted/generated methods land cleanly inside the class).
func findEnclosingJavaClassClose(src string, pos int) int {
	if cls, ok := findEnclosingJavaClass(src, pos); ok {
		return cls.CloseBrace
	}
	if idx := strings.LastIndexByte(src, '}'); idx >= 0 {
		return idx
	}
	return len(src)
}

func isInsideJavaStaticMethod(src string, pos int) bool {
	if pos > len(src) {
		pos = len(src)
	}
	prefix := src[:pos]
	// Walk backwards over lines to find the nearest enclosing method signature.
	lines := strings.Split(prefix, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if strings.Contains(t, "(") && strings.Contains(t, "{") &&
			!strings.HasPrefix(t, "if") && !strings.HasPrefix(t, "for") &&
			!strings.HasPrefix(t, "while") && !strings.HasPrefix(t, "switch") &&
			!strings.HasPrefix(t, "catch") && !strings.HasPrefix(t, "try") {
			return strings.Contains(t, "static ")
		}
	}
	return false
}

func findEnclosingJavaClass(src string, targetOff int) (javaClassBlock, bool) {
	matches := javaClassHeaderRe.FindAllStringSubmatchIndex(src, -1)
	if len(matches) == 0 {
		return javaClassBlock{}, false
	}
	var best javaClassBlock
	found := false
	for _, m := range matches {
		name := src[m[2]:m[3]]
		// Find opening `{` after header
		openIdx := strings.IndexByte(src[m[1]:], '{')
		if openIdx < 0 {
			continue
		}
		openOff := m[1] + openIdx
		closeOff := findMatchingBrace(src, openOff)
		if closeOff < 0 {
			continue
		}
		if targetOff >= m[0] && targetOff <= closeOff {
			// Pick innermost enclosing class if nested.
			if !found || (closeOff-m[0]) < (best.CloseBrace-best.StartOff) {
				best = buildJavaClassBlock(src, name, m[0], openOff+1, closeOff)
				found = true
			}
		}
	}
	if !found && len(matches) > 0 {
		m := matches[0]
		if openIdx := strings.IndexByte(src[m[1]:], '{'); openIdx >= 0 {
			openOff := m[1] + openIdx
			if closeOff := findMatchingBrace(src, openOff); closeOff >= 0 {
				return buildJavaClassBlock(src, src[m[2]:m[3]], m[0], openOff+1, closeOff), true
			}
		}
	}
	return best, found
}

func buildJavaClassBlock(src, name string, startOff, bodyStart, closeOff int) javaClassBlock {
	body := src[bodyStart:closeOff]
	cls := javaClassBlock{
		Name:       name,
		StartOff:   startOff,
		BodyStart:  bodyStart,
		CloseBrace: closeOff,
		Methods:    make(map[string]bool),
	}

	depth := 0
	for _, raw := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "/*") {
			continue
		}
		if depth == 0 {
			// Record top-level class fields (skip static constants).
			if !strings.Contains(trimmed, " static ") && !strings.HasPrefix(trimmed, "static ") && !strings.Contains(trimmed, "(") {
				if fm := javaFieldDeclRe.FindStringSubmatch(trimmed); len(fm) == 3 {
					cls.Fields = append(cls.Fields, javaField{
						Type:    strings.TrimSpace(fm[1]),
						Name:    strings.TrimSpace(fm[2]),
						IsFinal: strings.Contains(trimmed, "final "),
					})
				}
			}
			// Record existing method names (including constructors).
			if strings.Contains(trimmed, "(") && !strings.HasPrefix(trimmed, "@") {
				if mm := javaMethodSigRe.FindStringSubmatch(trimmed); len(mm) == 2 {
					cls.Methods[mm[1]] = true
				}
			}
		}
		for i := 0; i < len(trimmed); i++ {
			if trimmed[i] == '{' {
				depth++
			} else if trimmed[i] == '}' && depth > 0 {
				depth--
			}
		}
	}
	return cls
}

func findMatchingBrace(src string, openOff int) int {
	depth := 0
	n := len(src)
	for i := openOff; i < n; i++ {
		c := src[i]
		if c == '/' && i+1 < n && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			q := c
			i++
			for i < n && src[i] != q {
				if src[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			continue
		}
		if c == '{' {
			depth++
		} else if c == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// PlanJavaExtractVariable extracts a selected Java expression into `var <varName> = <expr>;`
// immediately preceding the current line and replaces the selection with `<varName>`.
func PlanJavaExtractVariable(snap doc.BufferSnapshot, startOffset, endOffset int, varName string) (Plan, error) {
	if err := ValidateIdentifier(varName); err != nil {
		return Plan{}, err
	}
	src := snap.Rope.String()
	if startOffset < 0 || endOffset <= startOffset || endOffset > len(src) {
		return Plan{}, fmt.Errorf("refactor: invalid selection range [%d,%d)", startOffset, endOffset)
	}
	expr := strings.TrimSpace(src[startOffset:endOffset])
	expr = strings.TrimSuffix(expr, ";")
	if expr == "" {
		return Plan{}, fmt.Errorf("refactor: selection must contain a Java expression")
	}

	lineStart := strings.LastIndexByte(src[:startOffset], '\n') + 1
	indent := ""
	for i := lineStart; i < len(src) && (src[i] == ' ' || src[i] == '\t'); i++ {
		indent += string(src[i])
	}
	decl := fmt.Sprintf("%svar %s = %s;\n", indent, varName, expr)

	cleanPath := filepath.Clean(snap.Path)
	snaps := map[string]doc.BufferSnapshot{cleanPath: snap}
	edits := []TextEdit{
		{StartOffset: lineStart, EndOffset: lineStart, NewText: decl},
		{StartOffset: startOffset, EndOffset: endOffset, NewText: varName},
	}
	return BuildPlan(
		RefactorExtractVariable,
		fmt.Sprintf("Extract Java local variable %s", varName),
		snaps,
		map[string][]TextEdit{cleanPath: edits},
	)
}

// PlanJavaGenerateGettersSetters generates missing idiomatic Java getters (`getX` / `isX`)
// and setters (`setX` for non-final fields) inside the enclosing class.
func PlanJavaGenerateGettersSetters(snap doc.BufferSnapshot, line int) (Plan, error) {
	src := snap.Rope.String()
	off := lineToOffset(src, line)
	cls, ok := findEnclosingJavaClass(src, off)
	if !ok {
		return Plan{}, fmt.Errorf("refactor: no enclosing Java class found at line %d", line+1)
	}
	if len(cls.Fields) == 0 {
		return Plan{}, fmt.Errorf("refactor: class %s has no instance fields", cls.Name)
	}

	var b strings.Builder
	added := 0
	for _, f := range cls.Fields {
		capName := capitalizeIdent(f.Name)
		getterName := "get" + capName
		if f.Type == "boolean" {
			getterName = "is" + capName
		}
		if !cls.Methods[getterName] {
			added++
			fmt.Fprintf(&b, "\n    public %s %s() {\n        return this.%s;\n    }\n", f.Type, getterName, f.Name)
		}
		setterName := "set" + capName
		if !f.IsFinal && !cls.Methods[setterName] {
			added++
			fmt.Fprintf(&b, "\n    public void %s(%s %s) {\n        this.%s = %s;\n    }\n", setterName, f.Type, f.Name, f.Name, f.Name)
		}
	}
	if added == 0 {
		return Plan{}, fmt.Errorf("refactor: getters/setters already exist for all fields in %s", cls.Name)
	}

	cleanPath := filepath.Clean(snap.Path)
	return BuildPlan(
		RefactorJavaGettersSetters,
		fmt.Sprintf("Generate getters & setters for %s", cls.Name),
		map[string]doc.BufferSnapshot{cleanPath: snap},
		map[string][]TextEdit{cleanPath: {{StartOffset: cls.CloseBrace, EndOffset: cls.CloseBrace, NewText: b.String()}}},
	)
}

// PlanJavaGenerateConstructor generates a field-initializing constructor for the enclosing Java class.
func PlanJavaGenerateConstructor(snap doc.BufferSnapshot, line int) (Plan, error) {
	src := snap.Rope.String()
	off := lineToOffset(src, line)
	cls, ok := findEnclosingJavaClass(src, off)
	if !ok {
		return Plan{}, fmt.Errorf("refactor: no enclosing Java class found at line %d", line+1)
	}
	if len(cls.Fields) == 0 {
		return Plan{}, fmt.Errorf("refactor: class %s has no instance fields", cls.Name)
	}
	if cls.Methods[cls.Name] {
		return Plan{}, fmt.Errorf("refactor: class %s already declares a constructor", cls.Name)
	}

	params := make([]string, 0, len(cls.Fields))
	var assigns strings.Builder
	for _, f := range cls.Fields {
		params = append(params, f.Type+" "+f.Name)
		fmt.Fprintf(&assigns, "        this.%s = %s;\n", f.Name, f.Name)
	}
	ctor := fmt.Sprintf("\n    public %s(%s) {\n%s    }\n", cls.Name, strings.Join(params, ", "), assigns.String())

	cleanPath := filepath.Clean(snap.Path)
	return BuildPlan(
		RefactorJavaConstructor,
		fmt.Sprintf("Generate constructor for %s", cls.Name),
		map[string]doc.BufferSnapshot{cleanPath: snap},
		map[string][]TextEdit{cleanPath: {{StartOffset: cls.CloseBrace, EndOffset: cls.CloseBrace, NewText: ctor}}},
	)
}

// PlanJavaGenerateToString generates an @Override toString() method for the enclosing Java class.
func PlanJavaGenerateToString(snap doc.BufferSnapshot, line int) (Plan, error) {
	src := snap.Rope.String()
	off := lineToOffset(src, line)
	cls, ok := findEnclosingJavaClass(src, off)
	if !ok {
		return Plan{}, fmt.Errorf("refactor: no enclosing Java class found at line %d", line+1)
	}
	if cls.Methods["toString"] {
		return Plan{}, fmt.Errorf("refactor: class %s already defines toString()", cls.Name)
	}

	var expr strings.Builder
	fmt.Fprintf(&expr, "\"%s{\"", cls.Name)
	for i, f := range cls.Fields {
		sep := ""
		if i > 0 {
			sep = ", "
		}
		fmt.Fprintf(&expr, " + \"%s%s=\" + %s", sep, f.Name, f.Name)
	}
	expr.WriteString(" + '}'")

	method := fmt.Sprintf("\n    @Override\n    public String toString() {\n        return %s;\n    }\n", expr.String())
	cleanPath := filepath.Clean(snap.Path)
	return BuildPlan(
		RefactorJavaToString,
		fmt.Sprintf("Generate toString() for %s", cls.Name),
		map[string]doc.BufferSnapshot{cleanPath: snap},
		map[string][]TextEdit{cleanPath: {{StartOffset: cls.CloseBrace, EndOffset: cls.CloseBrace, NewText: method}}},
	)
}

func discoverJavaContextActions(snap doc.BufferSnapshot, line, col, selLo, selHi int, hasSelection bool) []ContextAction {
	src := snap.Rope.String()
	var actions []ContextAction
	if ident := javaIdentifierAt(src, line, col); ident != "" && !reservedKeywords[ident] {
		actions = append(actions, ContextAction{
			ID:        "rename:" + ident,
			Title:     fmt.Sprintf("Rename '%s'… (Shift+F6)", ident),
			Kind:      RefactorRename,
			CommandID: "refactor.rename",
			Params:    map[string]any{"docId": string(snap.ID), "line": line, "col": col},
		})
	}
	if hasSelection {
		actions = append(actions,
			ContextAction{
				ID:        "extractFunction",
				Title:     "Extract Java Method… (Ctrl+Alt+M)",
				Kind:      RefactorExtractFunction,
				CommandID: "refactor.extractFunction",
				Params:    map[string]any{"docId": string(snap.ID), "startOffset": selLo, "endOffset": selHi},
			},
			ContextAction{
				ID:        "java.extractVariable",
				Title:     "Extract Local Variable… (Ctrl+Alt+V)",
				Kind:      RefactorExtractVariable,
				CommandID: "refactor.javaExtractVariable",
				Params:    map[string]any{"docId": string(snap.ID), "startOffset": selLo, "endOffset": selHi},
			},
		)
	}
	off := lineToOffset(src, line)
	if cls, ok := findEnclosingJavaClass(src, off); ok && len(cls.Fields) > 0 {
		if _, err := PlanJavaGenerateGettersSetters(snap, line); err == nil {
			actions = append(actions, ContextAction{
				ID:        "java.generateGettersSetters",
				Title:     fmt.Sprintf("Generate Getters & Setters for %s", cls.Name),
				Kind:      RefactorJavaGettersSetters,
				CommandID: "code.contextActions",
				Params:    map[string]any{"docId": string(snap.ID), "line": line, "applyActionId": "java.generateGettersSetters"},
			})
		}
		if !cls.Methods[cls.Name] {
			actions = append(actions, ContextAction{
				ID:        "java.generateConstructor",
				Title:     fmt.Sprintf("Generate Constructor for %s", cls.Name),
				Kind:      RefactorJavaConstructor,
				CommandID: "code.contextActions",
				Params:    map[string]any{"docId": string(snap.ID), "line": line, "applyActionId": "java.generateConstructor"},
			})
		}
		if !cls.Methods["toString"] {
			actions = append(actions, ContextAction{
				ID:        "java.generateToString",
				Title:     fmt.Sprintf("Generate toString() for %s", cls.Name),
				Kind:      RefactorJavaToString,
				CommandID: "code.contextActions",
				Params:    map[string]any{"docId": string(snap.ID), "line": line, "applyActionId": "java.generateToString"},
			})
		}
	}
	return actions
}

func lineToOffset(src string, line int) int {
	if line <= 0 {
		return 0
	}
	off := 0
	cur := 0
	for off < len(src) && cur < line {
		if src[off] == '\n' {
			cur++
		}
		off++
	}
	return off
}

func capitalizeIdent(name string) string {
	if name == "" {
		return ""
	}
	runes := []rune(name)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

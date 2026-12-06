package refactor

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"mach.dev/engine/doc"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
)

type interfaceMethodSig struct {
	Name      string
	Signature string // "(args...) (rets...)"
}

// PlanGoImplementInterface generates missing interface stub methods for structName
// inside docPath using `go/parser` + `go/ast` across all workspace `.go` files.
func PlanGoImplementInterface(
	snaps map[string]doc.BufferSnapshot,
	docPath string,
	structName, interfaceName string,
) (Plan, error) {
	if err := ValidateIdentifier(structName); err != nil {
		return Plan{}, fmt.Errorf("refactor: invalid structName: %w", err)
	}
	if err := ValidateIdentifier(interfaceName); err != nil {
		return Plan{}, fmt.Errorf("refactor: invalid interfaceName: %w", err)
	}
	cleanTarget := filepath.Clean(docPath)
	targetSnap, ok := snaps[cleanTarget]
	if !ok {
		targetSnap, ok = snaps[docPath]
	}
	if !ok {
		for k, v := range snaps {
			if filepath.Clean(k) == cleanTarget {
				targetSnap = v
				ok = true
				break
			}
		}
	}
	if !ok {
		return Plan{}, fmt.Errorf("refactor: document %q not found", docPath)
	}
	targetSrc := targetSnap.Rope.String()

	// 1. Collect target interface methods from any Go file in snaps.
	var ifaceMethods []interfaceMethodSig
	for p, snap := range snaps {
		if snap.Language != doc.LangGo {
			continue
		}
		if ms := extractGoInterfaceMethods(p, snap.Rope.String(), interfaceName); len(ms) > 0 {
			ifaceMethods = ms
			break
		}
	}
	if len(ifaceMethods) == 0 {
		return Plan{}, fmt.Errorf("refactor: interface %q not found or has no methods", interfaceName)
	}

	// 2. Find struct declaration end offset in docPath + already-implemented methods.
	structEnd, existingMethods, foundStruct := inspectGoStructAndMethods(cleanTarget, targetSrc, structName)
	if !foundStruct {
		return Plan{}, fmt.Errorf("refactor: struct %q not found in %s", structName, cleanTarget)
	}

	// 3. Build receiver stub methods for every missing interface method.
	recvName := strings.ToLower(structName[:1])
	var b strings.Builder
	added := 0
	for _, m := range ifaceMethods {
		if existingMethods[m.Name] {
			continue
		}
		added++
		fmt.Fprintf(&b, "\n\nfunc (%s *%s) %s%s {\n\tpanic(\"implement me\")\n}", recvName, structName, m.Name, m.Signature)
	}
	if added == 0 {
		return Plan{}, fmt.Errorf("refactor: %s already implements all methods of %s", structName, interfaceName)
	}

	return BuildPlan(
		RefactorImplementInterface,
		fmt.Sprintf("Implement %s for *%s (%d methods)", interfaceName, structName, added),
		map[string]doc.BufferSnapshot{cleanTarget: targetSnap},
		map[string][]TextEdit{
			cleanTarget: {{StartOffset: structEnd, EndOffset: structEnd, NewText: b.String()}},
		},
	)
}

// PlanGoAddJSONTags adds idiomatic `` `json:"snake_case"` `` tags to untagged
// exported fields of the Go struct enclosing 0-based `line`.
func PlanGoAddJSONTags(snap doc.BufferSnapshot, line int) (Plan, error) {
	if snap.Language != doc.LangGo {
		return Plan{}, fmt.Errorf("refactor: JSON struct tags apply only to Go files")
	}
	cleanPath := filepath.Clean(snap.Path)
	src := snap.Rope.String()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, cleanPath, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return Plan{}, err
	}
	tfile := fset.File(file.Pos())
	if tfile == nil {
		return Plan{}, fmt.Errorf("refactor: unable to map Go AST offsets")
	}

	targetLine1 := line + 1
	var targetStruct *ast.StructType
	ast.Inspect(file, func(n ast.Node) bool {
		gd, ok := n.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			return true
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			sLine := fset.Position(ts.Pos()).Line
			eLine := fset.Position(st.End()).Line
			if targetLine1 >= sLine && targetLine1 <= eLine {
				targetStruct = st
				return false
			}
		}
		return true
	})
	if targetStruct == nil || targetStruct.Fields == nil {
		return Plan{}, fmt.Errorf("refactor: no Go struct at line %d", targetLine1)
	}

	var edits []TextEdit
	for _, field := range targetStruct.Fields.List {
		if field.Tag != nil || len(field.Names) != 1 {
			continue
		}
		name := field.Names[0].Name
		if name == "" || !unicode.IsUpper(rune(name[0])) {
			continue
		}
		endOff := tfile.Offset(field.Type.End())
		if endOff > 0 && endOff <= len(src) {
			tag := fmt.Sprintf(" `json:\"%s\"`", toSnakeCase(name))
			edits = append(edits, TextEdit{
				StartOffset: endOff,
				EndOffset:   endOff,
				NewText:     tag,
			})
		}
	}
	if len(edits) == 0 {
		return Plan{}, fmt.Errorf("refactor: all exported fields already have struct tags")
	}

	return BuildPlan(
		RefactorGoAddJSONTags,
		fmt.Sprintf("Add JSON struct tags (%d fields)", len(edits)),
		map[string]doc.BufferSnapshot{cleanPath: snap},
		map[string][]TextEdit{cleanPath: edits},
	)
}

// DiscoverContextActions returns IntelliJ-style Alt+Enter intentions available
// at the current cursor or selection in snap.
func DiscoverContextActions(
	snaps map[string]doc.BufferSnapshot,
	snap doc.BufferSnapshot,
	line, col int,
) []ContextAction {
	var actions []ContextAction
	src := snap.Rope.String()

	var selLo, selHi int
	if len(snap.Selections) > 0 {
		selLo = min(snap.Selections[0].AnchorOffset, snap.Selections[0].HeadOffset)
		selHi = max(snap.Selections[0].AnchorOffset, snap.Selections[0].HeadOffset)
	}
	hasSelection := selHi > selLo

	if snap.Language == doc.LangGo {
		if ident := langgo.IdentifierAt(src, line, col); ident != "" && !reservedKeywords[ident] {
			actions = append(actions, ContextAction{
				ID:        "rename:" + ident,
				Title:     fmt.Sprintf("Rename '%s'… (Shift+F6)", ident),
				Kind:      RefactorRename,
				CommandID: "refactor.rename",
				Params:    map[string]any{"docId": string(snap.ID), "line": line, "col": col},
			})
		}
		if hasSelection {
			actions = append(actions, ContextAction{
				ID:        "extractFunction",
				Title:     "Extract Go function… (Ctrl+Alt+M)",
				Kind:      RefactorExtractFunction,
				CommandID: "refactor.extractFunction",
				Params:    map[string]any{"docId": string(snap.ID), "startOffset": selLo, "endOffset": selHi},
			})
		}
		if _, err := PlanGoAddJSONTags(snap, line); err == nil {
			actions = append(actions, ContextAction{
				ID:        "go.addJsonTags",
				Title:     "Add JSON struct tags to exported fields",
				Kind:      RefactorGoAddJSONTags,
				CommandID: "code.contextActions",
				Params:    map[string]any{"docId": string(snap.ID), "line": line, "applyActionId": "go.addJsonTags"},
			})
		}
		if structName := enclosingGoStructName(snap.Path, src, line); structName != "" {
			for _, ifaceName := range listWorkspaceGoInterfaces(snaps) {
				if _, err := PlanGoImplementInterface(snaps, snap.Path, structName, ifaceName); err == nil {
					actions = append(actions, ContextAction{
						ID:        "implement:" + structName + ":" + ifaceName,
						Title:     fmt.Sprintf("Implement interface '%s' on *%s", ifaceName, structName),
						Kind:      RefactorImplementInterface,
						CommandID: "refactor.goImplementInterface",
						Params: map[string]any{
							"docId":         string(snap.ID),
							"structName":    structName,
							"interfaceName": ifaceName,
						},
					})
				}
			}
		}
	}

	if snap.Language == doc.LangDart {
		if ident := langflutter.IdentifierAt(src, line, col); ident != "" && !reservedKeywords[ident] {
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
					ID:        "extractFlutterWidget",
					Title:     "Extract Flutter Widget… (Ctrl+Alt+W)",
					Kind:      RefactorExtractWidget,
					CommandID: "refactor.extractFlutterWidget",
					Params:    map[string]any{"docId": string(snap.ID), "startOffset": selLo, "endOffset": selHi},
				},
				ContextAction{
					ID:        "flutter.wrapPadding",
					Title:     "Wrap with Padding",
					Kind:      RefactorWrapWidget,
					CommandID: "code.contextActions",
					Params:    map[string]any{"docId": string(snap.ID), "applyActionId": "flutter.wrapPadding"},
				},
				ContextAction{
					ID:        "flutter.wrapColumn",
					Title:     "Wrap with Column",
					Kind:      RefactorWrapWidget,
					CommandID: "code.contextActions",
					Params:    map[string]any{"docId": string(snap.ID), "applyActionId": "flutter.wrapColumn"},
				},
				ContextAction{
					ID:        "flutter.wrapBuilder",
					Title:     "Wrap with Builder",
					Kind:      RefactorWrapWidget,
					CommandID: "code.contextActions",
					Params:    map[string]any{"docId": string(snap.ID), "applyActionId": "flutter.wrapBuilder"},
				},
				ContextAction{
					ID:        "flutter.wrapCenter",
					Title:     "Wrap with Center",
					Kind:      RefactorWrapWidget,
					CommandID: "code.contextActions",
					Params:    map[string]any{"docId": string(snap.ID), "applyActionId": "flutter.wrapCenter"},
				},
			)
		}
	}

	if snap.Language == doc.LangJava {
		actions = append(actions, discoverJavaContextActions(snap, line, col, selLo, selHi, hasSelection)...)
	}

	return actions
}

func extractGoInterfaceMethods(path, src, ifaceName string) []interfaceMethodSig {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return nil
	}
	tfile := fset.File(file.Pos())
	if tfile == nil {
		return nil
	}
	var out []interfaceMethodSig
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name == nil || ts.Name.Name != ifaceName {
				continue
			}
			it, ok := ts.Type.(*ast.InterfaceType)
			if !ok || it.Methods == nil {
				continue
			}
			for _, field := range it.Methods.List {
				ft, ok := field.Type.(*ast.FuncType)
				if !ok || len(field.Names) == 0 {
					continue
				}
				sigStart := tfile.Offset(ft.Params.Pos())
				sigEnd := tfile.Offset(ft.End())
				sig := "()"
				if sigStart >= 0 && sigEnd >= sigStart && sigEnd <= len(src) {
					sig = src[sigStart:sigEnd]
				}
				for _, mName := range field.Names {
					out = append(out, interfaceMethodSig{Name: mName.Name, Signature: sig})
				}
			}
		}
	}
	return out
}

func inspectGoStructAndMethods(path, src, structName string) (int, map[string]bool, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return 0, nil, false
	}
	tfile := fset.File(file.Pos())
	if tfile == nil {
		return 0, nil, false
	}
	structEnd := -1
	existing := make(map[string]bool)
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil || ts.Name.Name != structName {
					continue
				}
				structEnd = tfile.Offset(d.End())
			}
		case *ast.FuncDecl:
			if d.Recv == nil || d.Name == nil || len(d.Recv.List) == 0 {
				continue
			}
			if recvIdent(d.Recv.List[0].Type) == structName {
				existing[d.Name.Name] = true
			}
		}
	}
	return structEnd, existing, structEnd >= 0
}

func enclosingGoStructName(path, src string, line int) string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return ""
	}
	target := line + 1
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name == nil {
				continue
			}
			if _, isStruct := ts.Type.(*ast.StructType); !isStruct {
				continue
			}
			if target >= fset.Position(ts.Pos()).Line && target <= fset.Position(ts.End()).Line {
				return ts.Name.Name
			}
		}
	}
	return ""
}

func listWorkspaceGoInterfaces(snaps map[string]doc.BufferSnapshot) []string {
	seen := make(map[string]bool)
	var names []string
	for p, snap := range snaps {
		if snap.Language != doc.LangGo {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, p, snap.Rope.String(), parser.SkipObjectResolution)
		if err != nil && file == nil {
			continue
		}
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil {
					continue
				}
				if it, ok := ts.Type.(*ast.InterfaceType); ok && it.Methods != nil && len(it.Methods.List) > 0 {
					if !seen[ts.Name.Name] {
						seen[ts.Name.Name] = true
						names = append(names, ts.Name.Name)
					}
				}
			}
		}
	}
	sort.Strings(names)
	return names
}

func recvIdent(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return recvIdent(t.X)
	case *ast.Ident:
		return t.Name
	default:
		return ""
	}
}

func toSnakeCase(s string) string {
	runes := []rune(s)
	var out []rune
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
				out = append(out, '_')
			}
			out = append(out, unicode.ToLower(r))
		} else {
			out = append(out, r)
		}
	}
	return string(out)
}

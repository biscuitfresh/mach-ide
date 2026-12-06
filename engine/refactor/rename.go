package refactor

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"

	"mach.dev/engine/doc"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
)

// PlanRename computes an AST/token-aware multi-file rename refactoring plan for
// the identifier at (line, col) in docPath, skipping comments & string literals.
func PlanRename(
	snaps map[string]doc.BufferSnapshot,
	docPath string,
	line, col int,
	newName string,
) (Plan, error) {
	if err := ValidateIdentifier(newName); err != nil {
		return Plan{}, err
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
		return Plan{}, fmt.Errorf("refactor: document %q is not loaded", docPath)
	}
	src := targetSnap.Rope.String()

	var oldName string
	switch targetSnap.Language {
	case doc.LangDart:
		oldName = langflutter.IdentifierAt(src, line, col)
	case doc.LangJava:
		oldName = javaIdentifierAt(src, line, col)
	default:
		oldName = langgo.IdentifierAt(src, line, col)
	}
	if oldName == "" {
		return Plan{}, fmt.Errorf("refactor: no identifier at %s:%d:%d", cleanTarget, line, col)
	}
	if oldName == newName {
		return Plan{}, fmt.Errorf("refactor: newName %q matches existing identifier", newName)
	}

	editsByPath := make(map[string][]TextEdit)
	for path, snap := range snaps {
		if snap.Language != targetSnap.Language {
			continue
		}
		text := snap.Rope.String()
		if !strings.Contains(text, oldName) {
			continue
		}
		var edits []TextEdit
		if snap.Language == doc.LangGo {
			edits = findGoIdentOccurrences(path, text, oldName, newName)
		} else {
			edits = findCodeIdentOccurrences(text, oldName, newName)
		}
		if len(edits) > 0 {
			editsByPath[path] = edits
		}
	}

	desc := fmt.Sprintf("Rename %s -> %s", oldName, newName)
	return BuildPlan(RefactorRename, desc, snaps, editsByPath)
}

func findGoIdentOccurrences(path, src, oldName, newName string) []TextEdit {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return findCodeIdentOccurrences(src, oldName, newName)
	}
	tfile := fset.File(file.Pos())
	if tfile == nil {
		return nil
	}
	var edits []TextEdit
	ast.Inspect(file, func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		if !ok || ident.Name != oldName {
			return true
		}
		off := tfile.Offset(ident.Pos())
		if off >= 0 && off+len(oldName) <= len(src) && src[off:off+len(oldName)] == oldName {
			edits = append(edits, TextEdit{
				StartOffset: off,
				EndOffset:   off + len(oldName),
				NewText:     newName,
			})
		}
		return true
	})
	return edits
}

// findCodeIdentOccurrences scans code identifiers while skipping line comments,
// block comments, and single/double/backtick string literals.
func findCodeIdentOccurrences(src, oldName, newName string) []TextEdit {
	var edits []TextEdit
	n := len(src)
	for i := 0; i < n; {
		c := src[i]
		// Line comment
		if c == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i += 2
			continue
		}
		// Java text block """..."""
		if c == '"' && i+2 < n && src[i+1] == '"' && src[i+2] == '"' {
			i += 3
			for i+2 < n && !(src[i] == '"' && src[i+1] == '"' && src[i+2] == '"') {
				i++
			}
			if i+2 < n {
				i += 3
			}
			continue
		}
		// String literal
		if c == '"' || c == '\'' || c == '`' {
			quote := c
			i++
			for i < n && src[i] != quote {
				if src[i] == '\\' && quote != '`' {
					i += 2
					continue
				}
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentPart(src[i]) {
				i++
			}
			if src[start:i] == oldName {
				edits = append(edits, TextEdit{
					StartOffset: start,
					EndOffset:   i,
					NewText:     newName,
				})
			}
			continue
		}
		i++
	}
	return edits
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

// Package langgo provides Mach's L3 Go-specific intelligence: in-process Go AST
// analysis (`go/parser`, `go/ast`, zero external processes needed!), gutter
// discovery for `main()`, `TestX`, `BenchmarkX`, and table-driven `t.Run("...")`
// subtests, plus symbol stub extraction.
//
// Layer: L3 (depends only on L0-L2).
package langgo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"

	"mach.dev/engine/doc"
	"mach.dev/engine/index"
)

// RunTargetKind classifies an executable gutter target in a Go file.
type RunTargetKind string

const (
	TargetMain      RunTargetKind = "go.main"
	TargetTest      RunTargetKind = "go.test"
	TargetSubtest   RunTargetKind = "go.subtest"
	TargetBenchmark RunTargetKind = "go.benchmark"
)

// RunTarget describes a runnable or debuggable Go entrypoint discovered via `go/ast`.
type RunTarget struct {
	Kind    RunTargetKind `json:"kind"`
	Name    string        `json:"name"`
	Package string        `json:"package"`
	Path    string        `json:"path"`
	Line    int           `json:"line"` // 1-based line number
}

// InspectSource parses Go source using Go's native `go/parser` and extracts both
// runnable gutter targets (including `t.Run` subtests!) and StubIndex symbols.
func InspectSource(path string, src string) ([]RunTarget, []index.SymbolStub, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil && file == nil {
		return nil, nil, err
	}
	pkgName := ""
	if file.Name != nil {
		pkgName = file.Name.Name
	}

	var targets []RunTarget
	var stubs []index.SymbolStub

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Name == nil {
				continue
			}
			fnName := d.Name.Name
			line := fset.Position(d.Pos()).Line
			kind := index.SymbolFunc
			if d.Recv != nil {
				kind = index.SymbolMethod
			}
			if d.Recv == nil {
				switch {
				case pkgName == "main" && fnName == "main":
					targets = append(targets, RunTarget{
						Kind: TargetMain, Name: "main", Package: pkgName, Path: path, Line: line,
					})
				case strings.HasPrefix(fnName, "Test") && len(fnName) > 4:
					kind = index.SymbolTest
					targets = append(targets, RunTarget{
						Kind: TargetTest, Name: fnName, Package: pkgName, Path: path, Line: line,
					})
					targets = append(targets, discoverSubtests(fset, path, pkgName, fnName, d.Body)...)
				case strings.HasPrefix(fnName, "Benchmark") && len(fnName) > 9:
					kind = index.SymbolTest
					targets = append(targets, RunTarget{
						Kind: TargetBenchmark, Name: fnName, Package: pkgName, Path: path, Line: line,
					})
				}
			}
			stubs = append(stubs, index.SymbolStub{
				Name: fnName, Kind: kind, Language: doc.LangGo, Path: path, Line: line,
			})
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil {
					continue
				}
				symKind := index.SymbolStruct
				if _, isIface := ts.Type.(*ast.InterfaceType); isIface {
					symKind = index.SymbolInterface
				}
				stubs = append(stubs, index.SymbolStub{
					Name:     ts.Name.Name,
					Kind:     symKind,
					Language: doc.LangGo,
					Path:     path,
					Line:     fset.Position(ts.Pos()).Line,
				})
			}
		}
	}
	return targets, stubs, nil
}

func discoverSubtests(fset *token.FileSet, path, pkg, parentTest string, body *ast.BlockStmt) []RunTarget {
	if body == nil {
		return nil
	}
	var out []RunTarget
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "Run" {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		subName, err := strconv.Unquote(lit.Value)
		if err != nil || subName == "" {
			return true
		}
		out = append(out, RunTarget{
			Kind:    TargetSubtest,
			Name:    parentTest + "/" + subName,
			Package: pkg,
			Path:    path,
			Line:    fset.Position(call.Pos()).Line,
		})
		return true
	})
	return out
}

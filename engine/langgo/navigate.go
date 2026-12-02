package langgo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"

	"mach.dev/engine/vfs"
)

// SymbolLocation identifies a Go declaration or interface implementation target.
type SymbolLocation struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`   // 0-based line
	Col    int    `json:"col"`    // 0-based byte col
	EndCol int    `json:"endCol"` // 0-based byte col
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

// IdentifierAt extracts the Go identifier overlapping (line, col) (0-based) in src.
func IdentifierAt(src string, line, col int) string {
	lines := strings.Split(src, "\n")
	if line < 0 || line >= len(lines) {
		return ""
	}
	ln := lines[line]
	if col < 0 {
		col = 0
	}
	if col > len(ln) {
		col = len(ln)
	}
	if col == len(ln) && col > 0 {
		col--
	}
	if col >= len(ln) || !isIdentByte(ln[col]) {
		if col > 0 && isIdentByte(ln[col-1]) {
			col--
		} else {
			return ""
		}
	}
	lo, hi := col, col
	for lo > 0 && isIdentByte(ln[lo-1]) {
		lo--
	}
	for hi < len(ln) && isIdentByte(ln[hi]) {
		hi++
	}
	return ln[lo:hi]
}

func isIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// FindDeclarations locates declarations matching the identifier at (line, col)
// across open unsaved overlays and workspace `.go` files via `go/parser` + `go/ast`.
func FindDeclarations(fsys vfs.FS, rootDir string, unsaved map[string]string, docPath string, line, col int) []SymbolLocation {
	src, ok := loadSource(fsys, unsaved, docPath)
	if !ok {
		return nil
	}
	ident := IdentifierAt(src, line, col)
	if ident == "" {
		return nil
	}

	files := collectGoFiles(fsys, rootDir, unsaved, docPath)
	var out []SymbolLocation
	for _, p := range files {
		content, ok := loadSource(fsys, unsaved, p)
		if !ok || !strings.Contains(content, ident) {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, p, content, parser.SkipObjectResolution)
		if err != nil && file == nil {
			continue
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Name != nil && d.Name.Name == ident {
					pos := fset.Position(d.Name.Pos())
					kind := "func"
					if d.Recv != nil {
						kind = "method"
					}
					out = append(out, SymbolLocation{
						Path:   p,
						Line:   pos.Line - 1,
						Col:    pos.Column - 1,
						EndCol: pos.Column - 1 + len(ident),
						Name:   ident,
						Kind:   kind,
						Source: "go/ast",
					})
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if s.Name != nil && s.Name.Name == ident {
							pos := fset.Position(s.Name.Pos())
							kind := "type"
							if _, isIface := s.Type.(*ast.InterfaceType); isIface {
								kind = "interface"
							} else if _, isStruct := s.Type.(*ast.StructType); isStruct {
								kind = "struct"
							}
							out = append(out, SymbolLocation{
								Path:   p,
								Line:   pos.Line - 1,
								Col:    pos.Column - 1,
								EndCol: pos.Column - 1 + len(ident),
								Name:   ident,
								Kind:   kind,
								Source: "go/ast",
							})
						}
					case *ast.ValueSpec:
						for _, name := range s.Names {
							if name != nil && name.Name == ident {
								pos := fset.Position(name.Pos())
								out = append(out, SymbolLocation{
									Path:   p,
									Line:   pos.Line - 1,
									Col:    pos.Column - 1,
									EndCol: pos.Column - 1 + len(ident),
									Name:   ident,
									Kind:   strings.ToLower(d.Tok.String()),
									Source: "go/ast",
								})
							}
						}
					}
				}
			}
		}
	}
	return out
}

// FindImplementations resolves concrete Go types that implement the interface
// named at (line, col) by matching required interface methods against receiver
// method sets across open unsaved buffers and workspace `.go` files.
func FindImplementations(fsys vfs.FS, rootDir string, unsaved map[string]string, docPath string, line, col int) []SymbolLocation {
	src, ok := loadSource(fsys, unsaved, docPath)
	if !ok {
		return nil
	}
	ident := IdentifierAt(src, line, col)
	if ident == "" {
		return nil
	}

	files := collectGoFiles(fsys, rootDir, unsaved, docPath)
	requiredMethods := make(map[string]bool)
	type typeDeclLoc struct {
		loc SymbolLocation
	}
	typeDecls := make(map[string]typeDeclLoc)
	methodsByType := make(map[string]map[string]bool)

	for _, p := range files {
		content, ok := loadSource(fsys, unsaved, p)
		if !ok {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, p, content, parser.SkipObjectResolution)
		if err != nil && file == nil {
			continue
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.Name == nil {
						continue
					}
					if iface, isIface := ts.Type.(*ast.InterfaceType); isIface {
						if ts.Name.Name == ident && iface.Methods != nil {
							for _, field := range iface.Methods.List {
								for _, mName := range field.Names {
									requiredMethods[mName.Name] = true
								}
							}
						}
					} else {
						pos := fset.Position(ts.Name.Pos())
						typeDecls[ts.Name.Name] = typeDeclLoc{
							loc: SymbolLocation{
								Path:   p,
								Line:   pos.Line - 1,
								Col:    pos.Column - 1,
								EndCol: pos.Column - 1 + len(ts.Name.Name),
								Name:   ts.Name.Name,
								Kind:   "implementation",
								Source: "go/ast",
							},
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil || d.Name == nil || len(d.Recv.List) == 0 {
					continue
				}
				recvName := receiverTypeName(d.Recv.List[0].Type)
				if recvName == "" {
					continue
				}
				if methodsByType[recvName] == nil {
					methodsByType[recvName] = make(map[string]bool)
				}
				methodsByType[recvName][d.Name.Name] = true
			}
		}
	}

	if len(requiredMethods) == 0 {
		return nil
	}

	var out []SymbolLocation
	for typeName, decl := range typeDecls {
		mset := methodsByType[typeName]
		implements := true
		for req := range requiredMethods {
			if !mset[req] {
				implements = false
				break
			}
		}
		if implements {
			out = append(out, decl.loc)
		}
	}
	return out
}

func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return receiverTypeName(t.X)
	case *ast.IndexListExpr:
		return receiverTypeName(t.X)
	default:
		return ""
	}
}

func loadSource(fsys vfs.FS, unsaved map[string]string, path string) (string, bool) {
	clean := filepath.Clean(path)
	if txt, ok := unsaved[clean]; ok {
		return txt, true
	}
	if txt, ok := unsaved[path]; ok {
		return txt, true
	}
	if fsys == nil {
		return "", false
	}
	b, err := fsys.ReadFile(clean, 4<<20)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func collectGoFiles(fsys vfs.FS, rootDir string, unsaved map[string]string, docPath string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(p string) {
		clean := filepath.Clean(p)
		if !strings.HasSuffix(clean, ".go") || seen[clean] {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}
	add(docPath)
	for p := range unsaved {
		add(p)
	}
	if fsys != nil && rootDir != "" {
		if files, err := fsys.WalkFiles(rootDir, 2000); err == nil {
			for _, f := range files {
				add(f)
			}
		}
	}
	return out
}

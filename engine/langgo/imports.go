package langgo

import (
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"
)

// wellKnownStdlib maps unambiguous Go standard-library package identifiers to
// their canonical import paths so OrganizeImports can auto-add missing stdlib
// imports cleanly in pure Go (`CGO_ENABLED=0`) without external tools.
var wellKnownStdlib = map[string]string{
	"atomic":   "sync/atomic",
	"base64":   "encoding/base64",
	"big":      "math/big",
	"binary":   "encoding/binary",
	"bits":     "math/bits",
	"bufio":    "bufio",
	"bytes":    "bytes",
	"cmp":      "cmp",
	"context":  "context",
	"csv":      "encoding/csv",
	"embed":    "embed",
	"errors":   "errors",
	"exec":     "os/exec",
	"filepath": "path/filepath",
	"flag":     "flag",
	"fmt":      "fmt",
	"format":   "go/format",
	"fs":       "io/fs",
	"gzip":     "compress/gzip",
	"hex":      "encoding/hex",
	"hmac":     "crypto/hmac",
	"http":     "net/http",
	"httptest": "net/http/httptest",
	"io":       "io",
	"iter":     "iter",
	"json":     "encoding/json",
	"log":      "log",
	"maps":     "maps",
	"math":     "math",
	"net":      "net",
	"netip":    "net/netip",
	"os":       "os",
	"parser":   "go/parser",
	"pprof":    "runtime/pprof",
	"reflect":  "reflect",
	"regexp":   "regexp",
	"runtime":  "runtime",
	"sha256":   "crypto/sha256",
	"sha512":   "crypto/sha512",
	"signal":   "os/signal",
	"slices":   "slices",
	"slog":     "log/slog",
	"sort":     "sort",
	"sql":      "database/sql",
	"strconv":  "strconv",
	"strings":  "strings",
	"sync":     "sync",
	"syscall":  "syscall",
	"tar":      "archive/tar",
	"testing":  "testing",
	"time":     "time",
	"tls":      "crypto/tls",
	"token":    "go/token",
	"unicode":  "unicode",
	"unsafe":   "unsafe",
	"url":      "net/url",
	"utf8":     "unicode/utf8",
	"xml":      "encoding/xml",
	"zip":      "archive/zip",
}

type importEntry struct {
	alias string
	path  string
}

func importLocalName(alias, importPath string) string {
	if alias != "" {
		return alias
	}
	base := path.Base(importPath)
	// Handle Go module major version suffix (e.g. "example.com/foo/v2" -> "foo").
	if len(base) >= 2 && base[0] == 'v' {
		if _, err := strconv.Atoi(base[1:]); err == nil {
			parent := path.Base(path.Dir(importPath))
			if parent != "." && parent != "/" && parent != "" {
				return parent
			}
		}
	}
	return base
}

func isStdlibImport(importPath string) bool {
	first := importPath
	if idx := strings.IndexByte(importPath, '/'); idx >= 0 {
		first = importPath[:idx]
	}
	return !strings.Contains(first, ".")
}

// OrganizeImports removes unused Go imports, adds missing unambiguous Go stdlib
// imports, groups stdlib before third-party/module imports, and formats with gofmt.
func OrganizeImports(src string) (string, bool, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return src, false, err
	}

	// 1. Collect all identifiers declared anywhere in this file so we never
	// confuse a local variable/param/type (e.g. `url := ...`) with a missing import.
	declared := make(map[string]bool)
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Name != nil {
				declared[x.Name.Name] = true
			}
			recordFieldListNames(x.Recv, declared)
			if x.Type != nil {
				recordFieldListNames(x.Type.Params, declared)
				recordFieldListNames(x.Type.Results, declared)
			}
		case *ast.FuncLit:
			if x.Type != nil {
				recordFieldListNames(x.Type.Params, declared)
				recordFieldListNames(x.Type.Results, declared)
			}
		case *ast.ValueSpec:
			for _, id := range x.Names {
				declared[id.Name] = true
			}
		case *ast.TypeSpec:
			if x.Name != nil {
				declared[x.Name.Name] = true
			}
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				for _, lhs := range x.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						declared[id.Name] = true
					}
				}
			}
		case *ast.RangeStmt:
			if x.Tok == token.DEFINE {
				if id, ok := x.Key.(*ast.Ident); ok {
					declared[id.Name] = true
				}
				if id, ok := x.Value.(*ast.Ident); ok {
					declared[id.Name] = true
				}
			}
		case *ast.TypeSwitchStmt:
			if as, ok := x.Assign.(*ast.AssignStmt); ok {
				for _, lhs := range as.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						declared[id.Name] = true
					}
				}
			}
		}
		return true
	})

	// 2. Collect referenced package selector prefixes (`pkg.Symbol`).
	usedSelectors := make(map[string]bool)
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil {
			usedSelectors[id.Name] = true
		}
		return true
	})

	// 3. Filter existing imports (dropping unused, keeping `_` and `.` imports).
	var kept []importEntry
	importedByLocal := make(map[string]bool)
	importedPaths := make(map[string]bool)
	hasCImport := false

	for _, spec := range file.Imports {
		unquoted, uErr := strconv.Unquote(spec.Path.Value)
		if uErr != nil {
			continue
		}
		if unquoted == "C" {
			hasCImport = true
			continue
		}
		alias := ""
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		if alias == "_" || alias == "." {
			if !importedPaths[alias+":"+unquoted] {
				importedPaths[alias+":"+unquoted] = true
				kept = append(kept, importEntry{alias: alias, path: unquoted})
			}
			continue
		}
		local := importLocalName(alias, unquoted)
		if !usedSelectors[local] {
			continue // unused import -> remove
		}
		if importedPaths[alias+":"+unquoted] {
			continue
		}
		importedPaths[alias+":"+unquoted] = true
		importedByLocal[local] = true
		kept = append(kept, importEntry{alias: alias, path: unquoted})
	}

	// Never rewrite files containing cgo `import "C"` preamble comments.
	if hasCImport {
		out, fErr := format.Source([]byte(src))
		if fErr != nil {
			return src, false, fErr
		}
		res := string(out)
		return res, res != src, nil
	}

	// 4. Auto-add missing well-known stdlib imports when clearly referenced and unshadowed.
	for name := range usedSelectors {
		if importedByLocal[name] || declared[name] {
			continue
		}
		if stdPath, ok := wellKnownStdlib[name]; ok {
			if !importedPaths[":"+stdPath] {
				importedPaths[":"+stdPath] = true
				importedByLocal[name] = true
				kept = append(kept, importEntry{path: stdPath})
			}
		}
	}

	// 5. Partition and sort stdlib vs third-party/module imports.
	var stdImports, extImports []importEntry
	for _, imp := range kept {
		if isStdlibImport(imp.path) {
			stdImports = append(stdImports, imp)
		} else {
			extImports = append(extImports, imp)
		}
	}
	sortEntries := func(list []importEntry) {
		sort.Slice(list, func(i, j int) bool {
			if list[i].path != list[j].path {
				return list[i].path < list[j].path
			}
			return list[i].alias < list[j].alias
		})
	}
	sortEntries(stdImports)
	sortEntries(extImports)

	newImportBlock := renderImportBlock(stdImports, extImports)

	// 6. Splice import block back into source without disturbing comments elsewhere.
	var importDecls []*ast.GenDecl
	for _, decl := range file.Decls {
		if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.IMPORT {
			importDecls = append(importDecls, gd)
		}
	}

	var rebuilt string
	if len(importDecls) == 0 {
		if newImportBlock == "" {
			rebuilt = src
		} else {
			// Insert immediately after `package <name>` line.
			pkgEnd := fset.Position(file.Name.End()).Offset
			if idx := strings.IndexByte(src[pkgEnd:], '\n'); idx >= 0 {
				insertAt := pkgEnd + idx + 1
				rebuilt = src[:insertAt] + "\n" + newImportBlock + "\n" + src[insertAt:]
			} else {
				rebuilt = src + "\n\n" + newImportBlock + "\n"
			}
		}
	} else {
		// Replace from start of first import decl through end of last import decl,
		// preserving any non-import decls interleaved (rare, handled safely).
		firstStart := fset.Position(importDecls[0].Pos()).Offset
		lastEnd := fset.Position(importDecls[len(importDecls)-1].End()).Offset
		// Only do a single span splice if all import decls are contiguous (standard Go).
		contiguous := true
		for _, decl := range file.Decls {
			if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.IMPORT {
				continue
			}
			pos := fset.Position(decl.Pos()).Offset
			if pos > firstStart && pos < lastEnd {
				contiguous = false
				break
			}
		}
		if !contiguous {
			out, fErr := format.Source([]byte(src))
			if fErr != nil {
				return src, false, fErr
			}
			res := string(out)
			return res, res != src, nil
		}
		// Trim trailing newline after removed import block if empty.
		if newImportBlock == "" && lastEnd < len(src) && src[lastEnd] == '\n' {
			lastEnd++
		}
		rebuilt = src[:firstStart] + newImportBlock + src[lastEnd:]
	}

	formatted, fErr := format.Source([]byte(rebuilt))
	if fErr != nil {
		// Fallback to formatting the original source if anything unexpected happened.
		fallback, fbErr := format.Source([]byte(src))
		if fbErr != nil {
			return src, false, fbErr
		}
		res := string(fallback)
		return res, res != src, nil
	}
	res := string(formatted)
	return res, res != src, nil
}

func recordFieldListNames(fl *ast.FieldList, declared map[string]bool) {
	if fl == nil {
		return
	}
	for _, field := range fl.List {
		for _, id := range field.Names {
			declared[id.Name] = true
		}
	}
}

func renderImportBlock(stdImports, extImports []importEntry) string {
	total := len(stdImports) + len(extImports)
	if total == 0 {
		return ""
	}
	formatSpec := func(e importEntry) string {
		if e.alias != "" {
			return e.alias + " " + strconv.Quote(e.path)
		}
		return strconv.Quote(e.path)
	}
	if total == 1 {
		if len(stdImports) == 1 {
			return "import " + formatSpec(stdImports[0])
		}
		return "import " + formatSpec(extImports[0])
	}
	var b strings.Builder
	b.WriteString("import (\n")
	for _, e := range stdImports {
		b.WriteByte('\t')
		b.WriteString(formatSpec(e))
		b.WriteByte('\n')
	}
	if len(stdImports) > 0 && len(extImports) > 0 {
		b.WriteByte('\n')
	}
	for _, e := range extImports {
		b.WriteByte('\t')
		b.WriteString(formatSpec(e))
		b.WriteByte('\n')
	}
	b.WriteByte(')')
	return b.String()
}

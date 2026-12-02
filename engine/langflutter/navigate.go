package langflutter

import (
	"path/filepath"
	"regexp"
	"strings"

	"mach.dev/engine/vfs"
)

// DartSymbolLocation identifies a Dart class, widget, or function declaration.
type DartSymbolLocation struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`   // 0-based
	Col    int    `json:"col"`    // 0-based byte col
	EndCol int    `json:"endCol"` // 0-based byte col
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

var dartDeclLineRe = regexp.MustCompile(`^\s*(?:abstract\s+|sealed\s+|final\s+|base\s+|mixin\s+)?(class|mixin|enum|extension|typedef)\s+([A-Za-z_][A-Za-z0-9_]*)`)

// IdentifierAt extracts the Dart identifier overlapping (line, col) (0-based).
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
	if col >= len(ln) || !isDartIdent(ln[col]) {
		if col > 0 && isDartIdent(ln[col-1]) {
			col--
		} else {
			return ""
		}
	}
	lo, hi := col, col
	for lo > 0 && isDartIdent(ln[lo-1]) {
		lo--
	}
	for hi < len(ln) && isDartIdent(ln[hi]) {
		hi++
	}
	return ln[lo:hi]
}

func isDartIdent(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// FindDeclarations locates Dart class/widget/mixin/enum declarations matching
// the identifier at (line, col) across unsaved overlays and workspace `.dart` files.
func FindDeclarations(fsys vfs.FS, rootDir string, unsaved map[string]string, docPath string, line, col int) []DartSymbolLocation {
	src, ok := loadDartSource(fsys, unsaved, docPath)
	if !ok {
		return nil
	}
	ident := IdentifierAt(src, line, col)
	if ident == "" {
		return nil
	}

	files := collectDartFiles(fsys, rootDir, unsaved, docPath)
	var out []DartSymbolLocation
	for _, p := range files {
		content, ok := loadDartSource(fsys, unsaved, p)
		if !ok || !strings.Contains(content, ident) {
			continue
		}
		lines := strings.Split(content, "\n")
		for idx, ln := range lines {
			m := dartDeclLineRe.FindStringSubmatch(ln)
			if m == nil || m[2] != ident {
				continue
			}
			colIdx := strings.Index(ln, ident)
			if colIdx < 0 {
				colIdx = 0
			}
			out = append(out, DartSymbolLocation{
				Path:   p,
				Line:   idx,
				Col:    colIdx,
				EndCol: colIdx + len(ident),
				Name:   ident,
				Kind:   m[1],
				Source: "dart/scan",
			})
		}
	}
	return out
}

func loadDartSource(fsys vfs.FS, unsaved map[string]string, path string) (string, bool) {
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

func collectDartFiles(fsys vfs.FS, rootDir string, unsaved map[string]string, docPath string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(p string) {
		clean := filepath.Clean(p)
		if !strings.HasSuffix(clean, ".dart") || seen[clean] {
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

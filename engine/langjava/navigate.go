package langjava

import (
	"path/filepath"
	"strings"

	"mach.dev/engine/vfs"
)

// DeclarationLocation points to a Java type or method declaration in the workspace.
type DeclarationLocation struct {
	Path   string `json:"path"`
	Line   int    `json:"line"` // 0-based
	Col    int    `json:"col"`  // 0-based
	Symbol string `json:"symbol"`
	Kind   string `json:"kind"`
}

// FindDeclarations searches Java files in rootDir for class, interface, enum,
// record, or method declarations matching symbol (honest fallback when jdtls is unattached).
func FindDeclarations(fsys vfs.FS, rootDir, symbol string) []DeclarationLocation {
	symbol = strings.TrimSpace(symbol)
	if fsys == nil || rootDir == "" || symbol == "" {
		return nil
	}
	files, err := fsys.WalkFiles(rootDir, 20000)
	if err != nil {
		return nil
	}

	var out []DeclarationLocation
	for _, p := range files {
		if strings.ToLower(filepath.Ext(p)) != ".java" {
			continue
		}
		raw, rErr := fsys.ReadFile(p, 2<<20)
		if rErr != nil {
			continue
		}
		for lineIdx, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") {
				continue
			}
			for _, pair := range []struct {
				kw   string
				kind string
			}{
				{"class " + symbol, "class"},
				{"interface " + symbol, "interface"},
				{"enum " + symbol, "enum"},
				{"record " + symbol, "record"},
			} {
				if idx := strings.Index(line, pair.kw); idx >= 0 {
					afterIdx := idx + len(pair.kw)
					if afterIdx == len(line) || !isIdentChar(line[afterIdx]) {
						out = append(out, DeclarationLocation{
							Path:   p,
							Line:   lineIdx,
							Col:    idx + len(pair.kw) - len(symbol),
							Symbol: symbol,
							Kind:   pair.kind,
						})
					}
				}
			}
			if extractMethodName(trimmed) == symbol {
				if col := strings.Index(line, symbol+"("); col >= 0 {
					out = append(out, DeclarationLocation{
						Path:   p,
						Line:   lineIdx,
						Col:    col,
						Symbol: symbol,
						Kind:   "method",
					})
				}
			}
		}
	}
	return out
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

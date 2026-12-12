package editorview

import (
	"regexp"
	"strings"

	"mach.dev/engine/doc"
)

// InlayHintSpan represents one inline type or parameter hint projected onto a DisplayLine.
type InlayHintSpan struct {
	Col   int    `json:"col"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // "type" | "parameter"
}

var (
	goShortDeclRe  = regexp.MustCompile(`^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*:=\s*(.+)$`)
	javaVarDeclRe  = regexp.MustCompile(`^\s*(?:final\s+)?var\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.+);`)
	dartVarDeclRe  = regexp.MustCompile(`^\s*(?:final|var|const)\s+([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*(.+);`)
	javaNewTypeRe  = regexp.MustCompile(`^new\s+([A-Z][a-zA-Z0-9_<>, ]*)\s*\(`)
	goStructLitRe  = regexp.MustCompile(`^&?([A-Za-z_][A-Za-z0-9_.]*)\{`)
	dartCtorCallRe = regexp.MustCompile(`^(?:const\s+)?([A-Z][a-zA-Z0-9_<>, ]*)\s*\(`)
)

func inferExprType(lang doc.LanguageID, expr string) string {
	e := strings.TrimSpace(expr)
	if e == "" {
		return ""
	}
	if strings.HasPrefix(e, `"`) || strings.HasPrefix(e, "`") || (lang == doc.LangDart && strings.HasPrefix(e, "'")) {
		if lang == doc.LangGo {
			return "string"
		}
		return "String"
	}
	if e == "true" || e == "false" {
		if lang == doc.LangJava {
			return "boolean"
		}
		return "bool"
	}
	if len(e) > 0 && e[0] >= '0' && e[0] <= '9' {
		if strings.ContainsRune(e, '.') {
			if lang == doc.LangGo {
				return "float64"
			}
			return "double"
		}
		return "int"
	}
	switch lang {
	case doc.LangGo:
		if strings.HasPrefix(e, "[]") || strings.HasPrefix(e, "map[") {
			if idx := strings.IndexByte(e, '{'); idx > 0 {
				return e[:idx]
			}
		}
		if m := goStructLitRe.FindStringSubmatch(e); len(m) == 2 {
			if strings.HasPrefix(e, "&") {
				return "*" + m[1]
			}
			return m[1]
		}
		if strings.HasPrefix(e, "make(") {
			rest := strings.TrimPrefix(e, "make(")
			if idx := strings.IndexAny(rest, ",)"); idx > 0 {
				return strings.TrimSpace(rest[:idx])
			}
		}
	case doc.LangJava:
		if m := javaNewTypeRe.FindStringSubmatch(e); len(m) == 2 {
			return strings.TrimSpace(m[1])
		}
		if strings.HasPrefix(e, "List.of(") {
			return "List<?>"
		}
		if strings.HasPrefix(e, "Map.of(") {
			return "Map<?, ?>"
		}
	case doc.LangDart:
		if m := dartCtorCallRe.FindStringSubmatch(e); len(m) == 2 {
			return strings.TrimSpace(m[1])
		}
		if strings.HasPrefix(e, "[") || strings.HasPrefix(e, "const [") {
			return "List"
		}
	}
	return ""
}

// InferFallbackInlayHints extracts fast, deterministic inferred-type hints for
// visible lines when an external LSP server is unattached or warming up.
func InferFallbackInlayHints(lang doc.LanguageID, lines []string, startLine1 int) map[int][]InlayHintSpan {
	out := make(map[int][]InlayHintSpan)
	for i, raw := range lines {
		if hints := fallbackLineHints(lang, raw); len(hints) > 0 {
			out[startLine1+i] = hints
		}
	}
	return out
}

func fallbackLineHints(lang doc.LanguageID, raw string) []InlayHintSpan {
	var decl *regexp.Regexp
	switch lang {
	case doc.LangGo:
		decl = goShortDeclRe
	case doc.LangJava:
		decl = javaVarDeclRe
	case doc.LangDart:
		decl = dartVarDeclRe
	default:
		return nil
	}
	// All supported declarations contain an assignment. Skip the regexp
	// and any result allocation for the rest of the viewport.
	if !strings.Contains(raw, "=") {
		return nil
	}
	m := decl.FindStringSubmatchIndex(raw)
	if len(m) != 6 {
		return nil
	}
	ident, expr := raw[m[2]:m[3]], raw[m[4]:m[5]]
	if ident == "" || ident == "_" {
		return nil
	}
	inferred := inferExprType(lang, expr)
	if inferred == "" {
		return nil
	}
	return []InlayHintSpan{{Col: m[3], Label: ": " + inferred, Kind: "type"}}
}

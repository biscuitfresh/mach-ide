package langjava

import (
	"sort"
	"strings"
)

// StandardJDKImports maps commonly used unqualified Java & JUnit 5 type names
// to their canonical fully-qualified class names for Alt+Enter quick fixes and
// missing-import suggestions.
var StandardJDKImports = map[string]string{
	"ArrayList":         "java.util.ArrayList",
	"Arrays":            "java.util.Arrays",
	"Assertions":        "org.junit.jupiter.api.Assertions",
	"BeforeEach":        "org.junit.jupiter.api.BeforeEach",
	"AfterEach":         "org.junit.jupiter.api.AfterEach",
	"BigDecimal":        "java.math.BigDecimal",
	"BigInteger":        "java.math.BigInteger",
	"BufferedReader":    "java.io.BufferedReader",
	"Collections":       "java.util.Collections",
	"Comparator":        "java.util.Comparator",
	"CompletableFuture": "java.util.concurrent.CompletableFuture",
	"ConcurrentHashMap": "java.util.concurrent.ConcurrentHashMap",
	"Duration":          "java.time.Duration",
	"ExecutorService":   "java.util.concurrent.ExecutorService",
	"Executors":         "java.util.concurrent.Executors",
	"File":              "java.io.File",
	"Files":             "java.nio.file.Files",
	"HashMap":           "java.util.HashMap",
	"HashSet":           "java.util.HashSet",
	"HttpClient":        "java.net.http.HttpClient",
	"HttpRequest":       "java.net.http.HttpRequest",
	"HttpResponse":      "java.net.http.HttpResponse",
	"IOException":       "java.io.IOException",
	"InputStream":       "java.io.InputStream",
	"Instant":           "java.time.Instant",
	"LinkedHashMap":     "java.util.LinkedHashMap",
	"LinkedList":        "java.util.LinkedList",
	"List":              "java.util.List",
	"LocalDate":         "java.time.LocalDate",
	"LocalDateTime":     "java.time.LocalDateTime",
	"Map":               "java.util.Map",
	"Matcher":           "java.util.regex.Matcher",
	"Objects":           "java.util.Objects",
	"Optional":          "java.util.Optional",
	"OutputStream":      "java.io.OutputStream",
	"Path":              "java.nio.file.Path",
	"Paths":             "java.nio.file.Paths",
	"Pattern":           "java.util.regex.Pattern",
	"Queue":             "java.util.Queue",
	"Set":               "java.util.Set",
	"StandardCharsets":  "java.nio.charset.StandardCharsets",
	"Stream":            "java.util.stream.Stream",
	"Collectors":        "java.util.stream.Collectors",
	"Test":              "org.junit.jupiter.api.Test",
	"ParameterizedTest": "org.junit.jupiter.params.ParameterizedTest",
	"URI":               "java.net.URI",
	"UUID":              "java.util.UUID",
}

// OrganizeImportsResult describes edits performed by OrganizeImports.
type OrganizeImportsResult struct {
	Source  string   `json:"source"`
	Changed bool     `json:"changed"`
	Removed []string `json:"removed,omitempty"`
	Added   []string `json:"added,omitempty"`
	Kept    int      `json:"kept"`
}

// SyntaxDiagnostic represents a fast in-process structural error found when jdtls is unattached.
type SyntaxDiagnostic struct {
	Offset  int    `json:"offset"`
	EndOff  int    `json:"endOffset"`
	Message string `json:"message"`
}

// OrganizeImports removes unused non-wildcard imports, deduplicates, optionally
// adds unambiguous missing standard-library imports (when addMissing=true), and
// sorts imports into clean IntelliJ-style groups (third-party, javax/jakarta,
// java.*, static).
func OrganizeImports(src string, addMissing bool) OrganizeImportsResult {
	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var headerLines []string // leading comments, blank lines before/around package, package decl
	var existingImports []string
	var bodyLines []string

	packageIdx := -1
	inHeader := true
	inBlockComment := false

	for idx, raw := range lines {
		trimmed := strings.TrimSpace(raw)

		if inHeader {
			if inBlockComment {
				headerLines = append(headerLines, raw)
				if strings.Contains(trimmed, "*/") {
					inBlockComment = false
				}
				continue
			}
			if trimmed == "" || strings.HasPrefix(trimmed, "//") {
				headerLines = append(headerLines, raw)
				continue
			}
			if strings.HasPrefix(trimmed, "/*") {
				headerLines = append(headerLines, raw)
				if !strings.Contains(trimmed, "*/") {
					inBlockComment = true
				}
				continue
			}
			if strings.HasPrefix(trimmed, "package ") && strings.HasSuffix(trimmed, ";") {
				packageIdx = len(headerLines)
				headerLines = append(headerLines, raw)
				continue
			}
			if strings.HasPrefix(trimmed, "import ") && strings.HasSuffix(trimmed, ";") {
				existingImports = append(existingImports, cleanImportStmt(trimmed))
				continue
			}
			// Reached first body line (class/interface/annotation/etc.)
			inHeader = false
			bodyLines = append(bodyLines, lines[idx:]...)
			break
		}
	}

	// Trim trailing blank lines from headerLines so spacing around imports is canonical.
	for len(headerLines) > 0 && strings.TrimSpace(headerLines[len(headerLines)-1]) == "" {
		headerLines = headerLines[:len(headerLines)-1]
	}
	// Trim leading blank lines from bodyLines.
	for len(bodyLines) > 0 && strings.TrimSpace(bodyLines[0]) == "" {
		bodyLines = bodyLines[1:]
	}

	bodyText := strings.Join(bodyLines, "\n")
	usedIdents := collectJavaBodyIdentifiers(bodyText)
	declaredTypes := collectDeclaredJavaTypes(bodyText)

	seen := make(map[string]bool)
	importedSimple := make(map[string]bool)
	var kept []string
	var removed []string

	for _, imp := range existingImports {
		if imp == "" {
			continue
		}
		if seen[imp] {
			removed = append(removed, imp)
			continue
		}
		seen[imp] = true

		isWildcard := strings.HasSuffix(imp, ".*")
		simple := simpleNameFromImport(imp)
		if !isWildcard && simple != "" && !usedIdents[simple] {
			removed = append(removed, imp)
			continue
		}
		kept = append(kept, imp)
		if !isWildcard && simple != "" {
			importedSimple[simple] = true
		}
	}

	var added []string
	if addMissing {
		missing := SuggestMissingImports(bodyText, kept, declaredTypes)
		for _, fqn := range missing {
			stmt := "import " + fqn + ";"
			if !seen[stmt] {
				seen[stmt] = true
				kept = append(kept, stmt)
				added = append(added, fqn)
			}
		}
	}

	sortedBlock := formatImportGroups(kept)

	var out []string
	if len(headerLines) > 0 {
		out = append(out, headerLines...)
		if len(sortedBlock) > 0 || len(bodyLines) > 0 {
			out = append(out, "")
		}
	}
	if len(sortedBlock) > 0 {
		out = append(out, sortedBlock...)
		if len(bodyLines) > 0 {
			out = append(out, "")
		}
	}
	_ = packageIdx
	out = append(out, bodyLines...)

	result := strings.Join(out, "\n")
	if strings.HasSuffix(normalized, "\n") && !strings.HasSuffix(result, "\n") {
		result += "\n"
	}
	return OrganizeImportsResult{
		Source:  result,
		Changed: result != src,
		Removed: removed,
		Added:   added,
		Kept:    len(kept),
	}
}

// AddImport inserts `import <fqn>;` into src and organizes the import block.
func AddImport(src, fqn string) (string, bool) {
	fqn = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(fqn, "import "), ";"))
	if fqn == "" {
		return src, false
	}
	stmt := "import " + fqn + ";"
	if strings.Contains(src, stmt) {
		res := OrganizeImports(src, false)
		return res.Source, res.Changed
	}
	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	insertAt := 0
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, "package ") && strings.HasSuffix(t, ";") {
			insertAt = i + 1
			break
		}
	}
	next := make([]string, 0, len(lines)+1)
	next = append(next, lines[:insertAt]...)
	next = append(next, stmt)
	next = append(next, lines[insertAt:]...)
	res := OrganizeImports(strings.Join(next, "\n"), false)
	return res.Source, res.Source != src
}

// SuggestMissingImports scans src for well-known standard JDK / JUnit types
// that are referenced in code but not yet imported or declared locally.
func SuggestMissingImports(bodyText string, existingImports []string, declaredTypes map[string]bool) []string {
	used := collectJavaBodyIdentifiers(bodyText)
	hasWildcardPkg := make(map[string]bool)
	importedSimple := make(map[string]bool)
	for _, imp := range existingImports {
		target := strings.TrimSuffix(strings.TrimPrefix(imp, "import "), ";")
		target = strings.TrimSpace(strings.TrimPrefix(target, "static "))
		if strings.HasSuffix(target, ".*") {
			hasWildcardPkg[strings.TrimSuffix(target, ".*")] = true
		} else if dot := strings.LastIndexByte(target, '.'); dot > 0 {
			importedSimple[target[dot+1:]] = true
		}
	}
	var out []string
	for ident := range used {
		fqn, ok := StandardJDKImports[ident]
		if !ok {
			continue
		}
		if importedSimple[ident] || declaredTypes[ident] {
			continue
		}
		if dot := strings.LastIndexByte(fqn, '.'); dot > 0 && hasWildcardPkg[fqn[:dot]] {
			continue
		}
		out = append(out, fqn)
	}
	sort.Strings(out)
	return out
}

// MissingImportsForSource returns sorted FQNs missing from a full Java source file.
func MissingImportsForSource(src string) []string {
	var imports []string
	var body []string
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, "import ") && strings.HasSuffix(t, ";") {
			imports = append(imports, cleanImportStmt(t))
		} else if !strings.HasPrefix(t, "package ") {
			body = append(body, raw)
		}
	}
	bodyText := strings.Join(body, "\n")
	return SuggestMissingImports(bodyText, imports, collectDeclaredJavaTypes(bodyText))
}

func cleanImportStmt(trimmed string) string {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "import "), ";"))
	fields := strings.Fields(inner)
	if len(fields) == 0 {
		return ""
	}
	if fields[0] == "static" && len(fields) >= 2 {
		return "import static " + fields[1] + ";"
	}
	return "import " + fields[0] + ";"
}

func simpleNameFromImport(stmt string) string {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(stmt, "import "), ";"))
	inner = strings.TrimSpace(strings.TrimPrefix(inner, "static "))
	if strings.HasSuffix(inner, ".*") {
		return ""
	}
	if dot := strings.LastIndexByte(inner, '.'); dot >= 0 && dot+1 < len(inner) {
		return inner[dot+1:]
	}
	return inner
}

func formatImportGroups(imports []string) []string {
	if len(imports) == 0 {
		return nil
	}
	var thirdParty, javaxGroup, javaGroup, staticGroup []string
	for _, imp := range imports {
		if strings.HasPrefix(imp, "import static ") {
			staticGroup = append(staticGroup, imp)
			continue
		}
		target := strings.TrimPrefix(imp, "import ")
		switch {
		case strings.HasPrefix(target, "java."):
			javaGroup = append(javaGroup, imp)
		case strings.HasPrefix(target, "javax.") || strings.HasPrefix(target, "jakarta."):
			javaxGroup = append(javaxGroup, imp)
		default:
			thirdParty = append(thirdParty, imp)
		}
	}
	sort.Strings(thirdParty)
	sort.Strings(javaxGroup)
	sort.Strings(javaGroup)
	sort.Strings(staticGroup)

	groups := [][]string{thirdParty, javaxGroup, javaGroup, staticGroup}
	var out []string
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, g...)
	}
	return out
}

func collectDeclaredJavaTypes(body string) map[string]bool {
	out := make(map[string]bool)
	for _, raw := range strings.Split(body, "\n") {
		t := strings.TrimSpace(raw)
		for _, kw := range []string{"class ", "interface ", "enum ", "record "} {
			if idx := strings.Index(t, kw); idx >= 0 && (idx == 0 || t[idx-1] == ' ') {
				if name := leadingIdent(strings.TrimSpace(t[idx+len(kw):])); name != "" {
					out[name] = true
				}
			}
		}
	}
	return out
}

// collectJavaBodyIdentifiers extracts identifier tokens from Java source while
// skipping string/char literals, text blocks, and comments.
func collectJavaBodyIdentifiers(src string) map[string]bool {
	out := make(map[string]bool)
	n := len(src)
	i := 0
	for i < n {
		// Line comment
		if i+1 < n && src[i] == '/' && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment
		if i+1 < n && src[i] == '/' && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		// Text block """..."""
		if i+2 < n && src[i] == '"' && src[i+1] == '"' && src[i+2] == '"' {
			i += 3
			for i+2 < n && !(src[i] == '"' && src[i+1] == '"' && src[i+2] == '"') {
				i++
			}
			if i+2 < n {
				i += 3
			}
			continue
		}
		// String or char literal
		if src[i] == '"' || src[i] == '\'' {
			q := src[i]
			i++
			for i < n && src[i] != q && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n {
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
		if (src[i] >= 'a' && src[i] <= 'z') || (src[i] >= 'A' && src[i] <= 'Z') || src[i] == '_' || src[i] == '$' {
			start := i
			i++
			for i < n && isIdentChar(src[i]) {
				i++
			}
			out[src[start:i]] = true
			continue
		}
		i++
	}
	return out
}

// CheckSyntaxDiagnostics performs a fast pure-Go structural validation on Java
// buffers when `jdtls` is not attached (unmatched braces/parens, unclosed string
// literals, and missing semicolons on package/import statements).
func CheckSyntaxDiagnostics(src string) []SyntaxDiagnostic {
	var diags []SyntaxDiagnostic
	type opener struct {
		ch  byte
		off int
	}
	var stack []opener

	n := len(src)
	i := 0
	lineStart := 0
	for i < n {
		if src[i] == '\n' {
			checkPackageImportLine(src[lineStart:i], lineStart, &diags)
			lineStart = i + 1
			i++
			continue
		}
		// Line comment
		if i+1 < n && src[i] == '/' && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment
		if i+1 < n && src[i] == '/' && src[i+1] == '*' {
			start := i
			i += 2
			closed := false
			for i+1 < n {
				if src[i] == '*' && src[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				diags = append(diags, SyntaxDiagnostic{
					Offset:  start,
					EndOff:  min(n, start+2),
					Message: "unclosed block comment",
				})
				return diags
			}
			continue
		}
		// Text block """..."""
		if i+2 < n && src[i] == '"' && src[i+1] == '"' && src[i+2] == '"' {
			start := i
			i += 3
			closed := false
			for i+2 < n {
				if src[i] == '"' && src[i+1] == '"' && src[i+2] == '"' {
					i += 3
					closed = true
					break
				}
				i++
			}
			if !closed {
				diags = append(diags, SyntaxDiagnostic{
					Offset:  start,
					EndOff:  min(n, start+3),
					Message: "unclosed Java text block",
				})
				return diags
			}
			continue
		}
		// String literal
		if src[i] == '"' {
			start := i
			i++
			closed := false
			for i < n && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == '"' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				diags = append(diags, SyntaxDiagnostic{
					Offset:  start,
					EndOff:  min(n, i),
					Message: "unclosed string literal",
				})
			}
			continue
		}
		// Char literal
		if src[i] == '\'' {
			i++
			for i < n && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == '\'' {
					i++
					break
				}
				i++
			}
			continue
		}

		switch src[i] {
		case '{', '(', '[':
			stack = append(stack, opener{ch: src[i], off: i})
		case '}', ')', ']':
			want := byte('{')
			if src[i] == ')' {
				want = '('
			} else if src[i] == ']' {
				want = '['
			}
			if len(stack) == 0 || stack[len(stack)-1].ch != want {
				diags = append(diags, SyntaxDiagnostic{
					Offset:  i,
					EndOff:  min(n, i+1),
					Message: "unexpected closing '" + string(src[i]) + "'",
				})
			} else {
				stack = stack[:len(stack)-1]
			}
		}
		i++
	}
	if lineStart < n {
		checkPackageImportLine(src[lineStart:n], lineStart, &diags)
	}
	for _, un := range stack {
		diags = append(diags, SyntaxDiagnostic{
			Offset:  un.off,
			EndOff:  min(n, un.off+1),
			Message: "unclosed '" + string(un.ch) + "'",
		})
		if len(diags) >= 16 {
			break
		}
	}
	return diags
}

func checkPackageImportLine(rawLine string, baseOff int, diags *[]SyntaxDiagnostic) {
	trimmed := strings.TrimSpace(rawLine)
	if (strings.HasPrefix(trimmed, "package ") || strings.HasPrefix(trimmed, "import ")) && !strings.HasSuffix(trimmed, ";") {
		// Strip trailing inline comment before checking for semicolon.
		code := trimmed
		if cIdx := strings.Index(code, "//"); cIdx >= 0 {
			code = strings.TrimSpace(code[:cIdx])
		}
		if !strings.HasSuffix(code, ";") {
			*diags = append(*diags, SyntaxDiagnostic{
				Offset:  baseOff,
				EndOff:  baseOff + len(rawLine),
				Message: "';' expected at end of statement",
			})
		}
	}
}

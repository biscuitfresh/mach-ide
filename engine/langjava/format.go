package langjava

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
)

// FormatSource organizes Java imports and formats src using `google-java-format`
// when available on PATH, falling back to Mach's deterministic pure-Go 4-space
// Java formatter so Ctrl+Alt+L and format-on-save always work out of the box.
func FormatSource(src string, externalBin string) (formatted string, changed bool, usedExternal bool, err error) {
	org := OrganizeImports(src, false)
	work := org.Source

	bin := strings.TrimSpace(externalBin)
	if bin == "" {
		if found, lookErr := exec.LookPath("google-java-format"); lookErr == nil {
			bin = found
		}
	}
	if bin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		cmd := exec.CommandContext(ctx, bin, "-")
		cmd.Stdin = strings.NewReader(work)
		var outBuf bytes.Buffer
		cmd.Stdout = &outBuf
		runErr := cmd.Run()
		cancel()
		if runErr == nil && outBuf.Len() > 0 {
			res := outBuf.String()
			return res, res != src, true, nil
		}
	}

	res := formatJavaPureGo(work)
	return res, res != src, false, nil
}

// formatJavaPureGo applies clean IntelliJ/Google-style 4-space indentation,
// Javadoc `*` alignment, blank-line collapsing, and trailing-whitespace cleanup
// while preserving string literals and text blocks verbatim.
func formatJavaPureGo(src string) string {
	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var out []string
	indent := 0
	inBlockComment := false
	inTextBlock := false
	prevBlank := false

	for _, raw := range lines {
		if inTextBlock {
			out = append(out, strings.TrimRight(raw, " \t"))
			if strings.Count(raw, `"""`)%2 == 1 {
				inTextBlock = false
			}
			prevBlank = false
			continue
		}

		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			if !prevBlank && len(out) > 0 {
				out = append(out, "")
				prevBlank = true
			}
			continue
		}
		prevBlank = false

		if inBlockComment {
			prefix := strings.Repeat("    ", indent)
			if strings.HasPrefix(trimmed, "*") {
				out = append(out, prefix+" "+trimmed)
			} else {
				out = append(out, prefix+trimmed)
			}
			if strings.Contains(trimmed, "*/") {
				inBlockComment = false
			}
			continue
		}

		// Outdent lines starting with closing brace(s) or switch case/default labels.
		leadingClose := countLeadingClosingBraces(trimmed)
		lineIndent := indent - leadingClose
		if isSwitchLabel(trimmed) && lineIndent > 0 {
			lineIndent--
		}
		if lineIndent < 0 {
			lineIndent = 0
		}

		out = append(out, strings.Repeat("    ", lineIndent)+trimmed)

		// Track multi-line block comments and text blocks started on this line.
		if strings.HasPrefix(trimmed, "/*") && !strings.Contains(trimmed, "*/") {
			inBlockComment = true
			continue
		}
		if strings.Count(trimmed, `"""`)%2 == 1 {
			inTextBlock = true
		}

		openDelta, closeDelta := countBraceDeltas(trimmed)
		indent += openDelta - closeDelta
		if indent < 0 {
			indent = 0
		}
	}

	// Trim trailing blank lines and guarantee a single trailing newline.
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func countLeadingClosingBraces(trimmed string) int {
	n := 0
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == '}' {
			n++
		} else {
			break
		}
	}
	return n
}

func isSwitchLabel(trimmed string) bool {
	return (strings.HasPrefix(trimmed, "case ") || strings.HasPrefix(trimmed, "default:")) &&
		(strings.HasSuffix(trimmed, ":") || strings.Contains(trimmed, "->"))
}

// countBraceDeltas counts `{` and `}` on a single Java line outside strings,
// char literals, and comments.
func countBraceDeltas(line string) (opens, closes int) {
	n := len(line)
	i := 0
	for i < n {
		if i+1 < n && line[i] == '/' && line[i+1] == '/' {
			break
		}
		if i+1 < n && line[i] == '/' && line[i+1] == '*' {
			i += 2
			for i+1 < n && !(line[i] == '*' && line[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		if line[i] == '"' || line[i] == '\'' {
			q := line[i]
			i++
			for i < n && line[i] != q {
				if line[i] == '\\' && i+1 < n {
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
		if line[i] == '{' {
			opens++
		} else if line[i] == '}' {
			closes++
		}
		i++
	}
	return opens, closes
}

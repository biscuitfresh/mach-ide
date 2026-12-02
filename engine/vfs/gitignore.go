package vfs

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

type gitignoreRule struct {
	baseRel  string // forward-slash path relative to workspace root ("" for root)
	negated  bool
	dirOnly  bool
	anchored bool
	re       *regexp.Regexp
}

// GitIgnoreMatcher evaluates hierarchical .gitignore rules rooted at a workspace directory.
type GitIgnoreMatcher struct {
	rootSlash string
	rules     []gitignoreRule
}

// NewGitIgnoreMatcher constructs an empty GitIgnoreMatcher for workspaceRoot.
func NewGitIgnoreMatcher(workspaceRoot string) *GitIgnoreMatcher {
	return &GitIgnoreMatcher{
		rootSlash: filepath.ToSlash(filepath.Clean(workspaceRoot)),
	}
}

// AddGitIgnore parses the contents of a .gitignore located in dirPath (under workspaceRoot).
func (m *GitIgnoreMatcher) AddGitIgnore(dirPath string, content string) {
	dirSlash := filepath.ToSlash(filepath.Clean(dirPath))
	baseRel := ""
	if dirSlash != m.rootSlash {
		prefix := m.rootSlash + "/"
		if strings.HasPrefix(dirSlash, prefix) {
			baseRel = strings.TrimPrefix(dirSlash, prefix)
		} else {
			return
		}
	}

	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = trimTrailingUnescapedSpaces(line)
		if line == "" {
			continue
		}

		negated := false
		if strings.HasPrefix(line, "!") {
			negated = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
			line = line[1:]
		}
		if line == "" {
			continue
		}

		dirOnly := false
		if strings.HasSuffix(line, "/") {
			dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if line == "" {
			continue
		}

		anchored := false
		if strings.HasPrefix(line, "/") {
			anchored = true
			line = strings.TrimPrefix(line, "/")
		}
		if strings.Contains(line, "/") {
			anchored = true
		}

		re, err := compileGitIgnoreGlob(line)
		if err != nil {
			continue
		}
		m.rules = append(m.rules, gitignoreRule{
			baseRel:  baseRel,
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
			re:       re,
		})
	}
}

// IsIgnored reports whether absPath should be ignored, also checking always-ignored
// internal directories (.git, .mach, etc.) and ancestor directory rules.
func (m *GitIgnoreMatcher) IsIgnored(absPath string, isDir bool) bool {
	cleanSlash := filepath.ToSlash(filepath.Clean(absPath))
	if cleanSlash == m.rootSlash {
		return false
	}

	rel := cleanSlash
	if m.rootSlash != "." && m.rootSlash != "/" {
		prefix := m.rootSlash + "/"
		if !strings.HasPrefix(cleanSlash, prefix) {
			return false
		}
		rel = strings.TrimPrefix(cleanSlash, prefix)
	} else if m.rootSlash == "/" {
		rel = strings.TrimPrefix(cleanSlash, "/")
	}

	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if ignoredDirNames[part] && (isDir || i < len(parts)-1) {
			return true
		}
	}

	// Check each ancestor directory prefix, then the target path itself.
	for i := 0; i < len(parts); i++ {
		prefixRel := strings.Join(parts[:i+1], "/")
		prefixIsDir := isDir || i < len(parts)-1
		if m.matchRel(prefixRel, prefixIsDir) {
			return true
		}
	}
	return false
}

func (m *GitIgnoreMatcher) matchRel(rel string, isDir bool) bool {
	ignored := false
	for _, r := range m.rules {
		localRel := rel
		if r.baseRel != "" {
			prefix := r.baseRel + "/"
			if !strings.HasPrefix(rel, prefix) {
				continue
			}
			localRel = strings.TrimPrefix(rel, prefix)
		}
		if r.dirOnly && !isDir {
			continue
		}
		target := localRel
		if !r.anchored {
			target = path.Base(localRel)
		}
		if r.re.MatchString(target) {
			ignored = !r.negated
		}
	}
	return ignored
}

func trimTrailingUnescapedSpaces(s string) string {
	for len(s) > 0 && s[len(s)-1] == ' ' {
		if len(s) >= 2 && s[len(s)-2] == '\\' {
			return s[:len(s)-2] + " "
		}
		s = s[:len(s)-1]
	}
	return s
}

func compileGitIgnoreGlob(pat string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pat); {
		if strings.HasPrefix(pat[i:], "**/") {
			b.WriteString(`(?:.*/)?`)
			i += 3
			continue
		}
		if strings.HasPrefix(pat[i:], "/**/") {
			b.WriteString(`/(?:.*/)?`)
			i += 4
			continue
		}
		if pat[i:] == "/**" {
			b.WriteString(`/.*`)
			i += 3
			continue
		}
		if strings.HasPrefix(pat[i:], "**") {
			b.WriteString(`.*`)
			i += 2
			continue
		}
		switch pat[i] {
		case '*':
			b.WriteString(`[^/]*`)
			i++
		case '?':
			b.WriteString(`[^/]`)
			i++
		case '\\':
			if i+1 < len(pat) {
				b.WriteString(regexp.QuoteMeta(pat[i+1 : i+2]))
				i += 2
			} else {
				b.WriteString(`\\`)
				i++
			}
		default:
			b.WriteString(regexp.QuoteMeta(pat[i : i+1]))
			i++
		}
	}
	b.WriteByte('$')
	return regexp.Compile(b.String())
}

// Package langjava provides Mach's L3 pure-Go Java language intelligence:
// JDK/Maven/Gradle/jdtls toolchain discovery, in-process `main` & JUnit `@Test`
// target inspection, javac/Maven/Gradle execution + diagnostic parsing, and
// declaration navigation fallback when `jdtls` is not attached.
//
// Layer: L3 (depends only on L0-L2).
package langjava

import (
	"bytes"
	"strings"
)

// RunTargetKind classifies an executable Java gutter target.
type RunTargetKind string

const (
	TargetMain RunTargetKind = "main"
	TargetTest RunTargetKind = "test"
)

// RunTarget represents one runnable `public static void main` or JUnit `@Test`
// method discovered inside a `.java` file.
type RunTarget struct {
	Kind      RunTargetKind `json:"kind"`
	Name      string        `json:"name"`      // method name or class FQN for main
	ClassName string        `json:"className"` // simple enclosing class name
	Package   string        `json:"package,omitempty"`
	FQN       string        `json:"fqn"`  // fully qualified class (or class#method for tests)
	Line      int           `json:"line"` // 1-based source line
}

// InspectFile parses a Java source buffer in-process without external tools to
// discover runnable `main` entry points and JUnit 4/5 `@Test` methods.
func InspectFile(src []byte) []RunTarget {
	if len(src) == 0 {
		return nil
	}

	var targets []RunTarget
	pkgName := ""
	currentClass := ""
	pendingTest := false
	inBlockComment := false

	lineNum := 1
	for pos := 0; pos < len(src); {
		nl := bytes.IndexByte(src[pos:], '\n')
		var raw []byte
		if nl < 0 {
			raw = src[pos:]
		} else {
			raw = src[pos : pos+nl]
		}
		line := strings.TrimSpace(string(raw))

		if inBlockComment {
			if end := strings.Index(line, "*/"); end >= 0 {
				inBlockComment = false
				line = strings.TrimSpace(line[end+2:])
			} else {
				line = ""
			}
		}
		if idx := strings.Index(line, "/*"); idx >= 0 {
			if end := strings.Index(line[idx+2:], "*/"); end >= 0 {
				line = strings.TrimSpace(line[:idx] + " " + line[idx+2+end+2:])
			} else {
				inBlockComment = true
				line = strings.TrimSpace(line[:idx])
			}
		}
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}

		switch {
		case line == "":
			// Keep pendingTest across blank lines between annotation and signature.
		case strings.HasPrefix(line, "package ") && strings.HasSuffix(line, ";"):
			pkgName = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "package "), ";"))
		case isJUnitTestAnnotation(line):
			pendingTest = true
		default:
			if cls := extractClassName(line); cls != "" {
				currentClass = cls
				pendingTest = false
			} else if isJavaMainSignature(line) {
				cls := currentClass
				fqn := cls
				if pkgName != "" && cls != "" {
					fqn = pkgName + "." + cls
				}
				name := fqn
				if name == "" {
					name = "main"
				}
				targets = append(targets, RunTarget{
					Kind:      TargetMain,
					Name:      name,
					ClassName: cls,
					Package:   pkgName,
					FQN:       fqn,
					Line:      lineNum,
				})
				pendingTest = false
			} else if pendingTest {
				if method := extractMethodName(line); method != "" {
					cls := currentClass
					fqn := method
					if cls != "" {
						if pkgName != "" {
							fqn = pkgName + "." + cls + "#" + method
						} else {
							fqn = cls + "#" + method
						}
					}
					targets = append(targets, RunTarget{
						Kind:      TargetTest,
						Name:      method,
						ClassName: cls,
						Package:   pkgName,
						FQN:       fqn,
						Line:      lineNum,
					})
					pendingTest = false
				} else if !strings.HasPrefix(line, "@") {
					pendingTest = false
				}
			}
		}

		if nl < 0 {
			break
		}
		pos += nl + 1
		lineNum++
	}
	return targets
}

// ExtractPackage returns the declared Java package name, or "" if in the default package.
func ExtractPackage(src []byte) string {
	for _, raw := range strings.Split(string(src), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "package ") && strings.HasSuffix(line, ";") {
			return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "package "), ";"))
		}
		if strings.HasPrefix(line, "import ") || strings.Contains(line, "class ") || strings.Contains(line, "interface ") {
			break
		}
	}
	return ""
}

func isJUnitTestAnnotation(line string) bool {
	return strings.HasPrefix(line, "@Test") ||
		strings.HasPrefix(line, "@ParameterizedTest") ||
		strings.HasPrefix(line, "@RepeatedTest") ||
		strings.HasPrefix(line, "@org.junit.jupiter.api.Test") ||
		strings.HasPrefix(line, "@org.junit.Test")
}

func isJavaMainSignature(line string) bool {
	if !strings.Contains(line, "void") || !strings.Contains(line, "main") {
		return false
	}
	idx := strings.Index(line, "main")
	if idx < 0 {
		return false
	}
	after := strings.TrimSpace(line[idx+4:])
	if !strings.HasPrefix(after, "(") {
		return false
	}
	// Accept both classic `public static void main(String[] args)` and Java 21+ `void main()`.
	return strings.Contains(line, "static") || strings.HasPrefix(line, "void main(")
}

func extractClassName(line string) string {
	for _, kw := range []string{"class ", "record ", "enum "} {
		idx := strings.Index(line, kw)
		if idx >= 0 && (idx == 0 || line[idx-1] == ' ') {
			return leadingIdent(strings.TrimSpace(line[idx+len(kw):]))
		}
	}
	return ""
}

func extractMethodName(line string) string {
	paren := strings.IndexByte(line, '(')
	if paren <= 0 {
		return ""
	}
	before := strings.TrimSpace(line[:paren])
	if strings.Contains(before, "=") || strings.Contains(before, "new ") || strings.Contains(before, "return ") {
		return ""
	}
	fields := strings.Fields(before)
	if len(fields) < 2 {
		return ""
	}
	last := fields[len(fields)-1]
	name := leadingIdent(last)
	if name == "" || len(name) != len(last) {
		return ""
	}
	switch name {
	case "if", "for", "while", "switch", "catch", "synchronized", "return", "throw", "new":
		return ""
	}
	return name
}

func leadingIdent(s string) string {
	end := 0
	for end < len(s) {
		c := s[end]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' || (end > 0 && c >= '0' && c <= '9') {
			end++
		} else {
			break
		}
	}
	return s[:end]
}

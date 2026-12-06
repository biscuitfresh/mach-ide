// Package terminal provides Mach's L2 headless VT grid model and Go/Dart stack
// trace link detection for clickable jump-to-source in the Terminal tool window.
//
// Layer: L2 (depends only on L0-L1).
package terminal

import (
	"regexp"
	"strconv"
)

// StackLink represents a clickable file:line(:col) span in terminal output
// (supporting both Go panic/test paths and Dart package/file URIs).
type StackLink struct {
	StartCol int    `json:"startCol"`
	EndCol   int    `json:"endCol"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
}

var sourceLinkPattern = regexp.MustCompile(`((?:package:)?[A-Za-z0-9_./\-]+\.(?:go|dart|java)):(\d+)(?::(\d+))?`)

// ExtractStackLinks finds Go, Dart, and Java file:line(:col) references in a terminal line.
func ExtractStackLinks(line string) []StackLink {
	matches := sourceLinkPattern.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]StackLink, 0, len(matches))
	for _, m := range matches {
		ln, _ := strconv.Atoi(line[m[4]:m[5]])
		col := 1
		if m[6] >= 0 && m[7] >= 0 {
			col, _ = strconv.Atoi(line[m[6]:m[7]])
		}
		out = append(out, StackLink{
			StartCol: m[0],
			EndCol:   m[1],
			Path:     line[m[2]:m[3]],
			Line:     ln,
			Col:      col,
		})
	}
	return out
}

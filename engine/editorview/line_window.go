package editorview

import (
	"strings"

	"mach.dev/engine/text"
)

// lineWindow reads a short run of lines with one rope slice instead of
// looking up the newline boundaries for every line in the viewport.
type lineWindow struct {
	first, base int
	raw         string
	starts      []int // byte indices in raw, followed by len(raw)
}

// Both callers bound the number of lines. Also bound the number of bytes:
// a folded or wrapped long line may consume the entire viewport by itself.
func readLineWindow(rp text.Rope, first, end int) lineWindow {
	if first < 0 || first >= end || end > rp.LineCount() {
		return lineWindow{}
	}
	start, err := rp.LineColToByte(text.LineCol{Line: first})
	if err != nil {
		return lineWindow{}
	}
	stop := rp.ByteLen()
	if end < rp.LineCount() {
		stop, err = rp.LineColToByte(text.LineCol{Line: end})
	}
	if err != nil || stop-start > 64<<10 {
		return lineWindow{}
	}
	raw, err := rp.Slice(start, stop)
	if err != nil {
		return lineWindow{}
	}
	count := end - first
	starts := make([]int, count+1)
	for i := 1; i < count; i++ {
		prev := starts[i-1]
		next := strings.IndexByte(raw[prev:], '\n')
		if next < 0 {
			return lineWindow{}
		}
		starts[i] = prev + next + 1
	}
	starts[count] = len(raw)
	return lineWindow{first: first, base: start, raw: raw, starts: starts}
}

// Large windows and lines reached by jumping across a fold fall back to
// individual reads. The caller already checks that ln is a valid line.
func (w lineWindow) at(rp text.Rope, ln int) (string, int) {
	if i := ln - w.first; i >= 0 && i < len(w.starts)-1 {
		raw := w.raw[w.starts[i]:w.starts[i+1]]
		return strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r"), w.base + w.starts[i]
	}
	line, _ := rp.LineText(ln)
	offset, _ := rp.LineColToByte(text.LineCol{Line: ln})
	return line, offset
}

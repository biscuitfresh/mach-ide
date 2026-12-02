// Package vcs models Mach's L2 Git status, hunk diffs, and 3-way conflict
// resolution structures.
//
// Layer: L2 (depends only on L0-L1).
package vcs

import (
	"fmt"
	"strings"

	"mach.dev/engine/text"
)

type StatusKind string

const (
	StatusModified  StatusKind = "modified"
	StatusAdded     StatusKind = "added"
	StatusDeleted   StatusKind = "deleted"
	StatusUntracked StatusKind = "untracked"
	StatusConflict  StatusKind = "conflict"
)

type FileStatus struct {
	Path   string     `json:"path"`
	Status StatusKind `json:"status"`
	Staged bool       `json:"staged"`
}

type DiffHunk struct {
	OldStartLine int    `json:"oldStartLine"`
	OldLines     int    `json:"oldLines"`
	NewStartLine int    `json:"newStartLine"`
	NewLines     int    `json:"newLines"`
	PatchText    string `json:"patchText"`
}

// MergeRegion models one conflict block in IntelliJ-style 3-way merge.
type MergeRegion struct {
	BaseRange  [2]text.LineCol `json:"baseRange"`
	OursText   string          `json:"oursText"`
	BaseText   string          `json:"baseText"`
	TheirsText string          `json:"theirsText"`
	Resolved   bool            `json:"resolved"`
}

const (
	maxMyersLines = 4000
	maxMyersEdits = 1024
)

type diffOpKind uint8

const (
	opEqual diffOpKind = iota
	opDelete
	opInsert
)

type diffOp struct {
	kind diffOpKind
	line string
}

// DiffLines computes minimal line-based DiffHunks between oldText and newText.
// It uses Myers O((N+M)*D) diffing on trimmed midsections up to 4,000 lines,
// falling back to a linear prefix/suffix single-hunk diff for huge inputs.
func DiffLines(oldText, newText string) []DiffHunk {
	if oldText == newText {
		return nil
	}
	oldLines := splitLinesForDiff(oldText)
	newLines := splitLinesForDiff(newText)

	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldRem := len(oldLines) - prefix
	newRem := len(newLines) - prefix
	suffix := 0
	for suffix < oldRem && suffix < newRem &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}

	oldMid := oldLines[prefix : len(oldLines)-suffix]
	newMid := newLines[prefix : len(newLines)-suffix]
	if len(oldMid) == 0 && len(newMid) == 0 {
		return nil
	}

	if len(oldMid) <= maxMyersLines && len(newMid) <= maxMyersLines {
		if ops, ok := myersDiff(oldMid, newMid); ok {
			return buildHunks(ops, prefix)
		}
	}
	return []DiffHunk{singleHunk(oldMid, newMid, prefix)}
}

func splitLinesForDiff(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func myersDiff(a, b []string) ([]diffOp, bool) {
	n := len(a)
	m := len(b)
	maxD := min(n+m, maxMyersEdits)
	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, min(maxD+1, 256))

	for d := 0; d <= maxD; d++ {
		snap := make([]int, len(v))
		copy(snap, v)
		trace = append(trace, snap)

		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[k-1+offset] < v[k+1+offset]) {
				x = v[k+1+offset]
			} else {
				x = v[k-1+offset] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[k+offset] = x
			if x >= n && y >= m {
				return backtrackMyers(a, b, trace, offset, d), true
			}
		}
	}
	return nil, false
}

func backtrackMyers(a, b []string, trace [][]int, offset, finalD int) []diffOp {
	x := len(a)
	y := len(b)
	var rev []diffOp

	for d := finalD; d >= 0; d-- {
		if d == 0 {
			for x > 0 && y > 0 {
				x--
				y--
				rev = append(rev, diffOp{kind: opEqual, line: a[x]})
			}
			break
		}
		v := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && v[k-1+offset] < v[k+1+offset]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := v[prevK+offset]
		prevY := prevX - prevK

		for x > prevX && y > prevY {
			x--
			y--
			rev = append(rev, diffOp{kind: opEqual, line: a[x]})
		}
		if x == prevX {
			y--
			rev = append(rev, diffOp{kind: opInsert, line: b[y]})
		} else {
			x--
			rev = append(rev, diffOp{kind: opDelete, line: a[x]})
		}
	}

	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

func buildHunks(ops []diffOp, prefixLines int) []DiffHunk {
	var hunks []DiffHunk
	oldLine := prefixLines + 1
	newLine := prefixLines + 1

	for i := 0; i < len(ops); {
		if ops[i].kind == opEqual {
			oldLine++
			newLine++
			i++
			continue
		}
		hOldStart := oldLine
		hNewStart := newLine
		oldCount := 0
		newCount := 0
		var body strings.Builder

		for i < len(ops) && ops[i].kind != opEqual {
			if ops[i].kind == opDelete {
				body.WriteByte('-')
				body.WriteString(ops[i].line)
				body.WriteByte('\n')
				oldCount++
				oldLine++
			} else {
				body.WriteByte('+')
				body.WriteString(ops[i].line)
				body.WriteByte('\n')
				newCount++
				newLine++
			}
			i++
		}
		if oldCount == 0 {
			hOldStart--
		}
		if newCount == 0 {
			hNewStart--
		}
		hunks = append(hunks, DiffHunk{
			OldStartLine: hOldStart,
			OldLines:     oldCount,
			NewStartLine: hNewStart,
			NewLines:     newCount,
			PatchText: fmt.Sprintf("@@ -%d,%d +%d,%d @@\n%s",
				hOldStart, oldCount, hNewStart, newCount, body.String()),
		})
	}
	return hunks
}

func singleHunk(oldMid, newMid []string, prefix int) DiffHunk {
	hOldStart := prefix + 1
	hNewStart := prefix + 1
	if len(oldMid) == 0 {
		hOldStart--
	}
	if len(newMid) == 0 {
		hNewStart--
	}
	var body strings.Builder
	for _, ln := range oldMid {
		body.WriteByte('-')
		body.WriteString(ln)
		body.WriteByte('\n')
	}
	for _, ln := range newMid {
		body.WriteByte('+')
		body.WriteString(ln)
		body.WriteByte('\n')
	}
	return DiffHunk{
		OldStartLine: hOldStart,
		OldLines:     len(oldMid),
		NewStartLine: hNewStart,
		NewLines:     len(newMid),
		PatchText: fmt.Sprintf("@@ -%d,%d +%d,%d @@\n%s",
			hOldStart, len(oldMid), hNewStart, len(newMid), body.String()),
	}
}

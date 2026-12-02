// Package vcs models Mach's L2 Git status, hunk diffs, and 3-way conflict
// resolution structures.
//
// Layer: L2 (depends only on L0-L1).
package vcs

import "mach.dev/engine/text"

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
	BaseRange   [2]text.LineCol `json:"baseRange"`
	OursText    string          `json:"oursText"`
	BaseText    string          `json:"baseText"`
	TheirsText  string          `json:"theirsText"`
	Resolved    bool            `json:"resolved"`
}

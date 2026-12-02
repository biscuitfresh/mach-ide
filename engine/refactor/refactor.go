// Package refactor models Mach's L4 IntelliJ-style previewable multi-file
// semantic refactorings and Alt+Enter intention actions.
//
// Layer: L4 (depends only on L0-L3).
package refactor

import "mach.dev/engine/ops"

type Kind string

const (
	RefactorRename             Kind = "refactor.rename"
	RefactorExtractFunction    Kind = "refactor.extractFunction"
	RefactorExtractWidget      Kind = "refactor.extractFlutterWidget"
	RefactorImplementInterface Kind = "refactor.goImplementInterface"
)

type FileEditPreview struct {
	Path         string `json:"path"`
	Replacements int    `json:"replacements"`
}

// Plan holds a validated refactoring preview ready to commit as a single ops.Transaction.
type Plan struct {
	Kind        Kind              `json:"kind"`
	Description string            `json:"description"`
	Files       []FileEditPreview `json:"files"`
	Transaction ops.Transaction   `json:"-"`
}

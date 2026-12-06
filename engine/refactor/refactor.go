// Package refactor models Mach's L4 IntelliJ-style previewable multi-file
// semantic refactorings and Alt+Enter intention actions.
//
// Layer: L4 (depends only on L0-L3).
package refactor

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"mach.dev/engine/doc"
	"mach.dev/engine/ops"
	"mach.dev/engine/vcs"
)

type Kind string

const (
	RefactorRename             Kind = "refactor.rename"
	RefactorExtractFunction    Kind = "refactor.extractFunction"
	RefactorExtractVariable    Kind = "refactor.extractVariable"
	RefactorExtractWidget      Kind = "refactor.extractFlutterWidget"
	RefactorImplementInterface Kind = "refactor.goImplementInterface"
	RefactorWrapWidget         Kind = "refactor.wrapFlutterWidget"
	RefactorGoAddJSONTags      Kind = "refactor.goAddJsonTags"
	RefactorJavaGettersSetters Kind = "refactor.javaGenerateGettersSetters"
	RefactorJavaConstructor    Kind = "refactor.javaGenerateConstructor"
	RefactorJavaToString       Kind = "refactor.javaGenerateToString"
	RefactorMoveFile           Kind = "refactor.moveFile"
)

// TextEdit describes a byte-range replacement [StartOffset, EndOffset) -> NewText.
type TextEdit struct {
	StartOffset int    `json:"startOffset"`
	EndOffset   int    `json:"endOffset"`
	NewText     string `json:"newText"`
}

// FileEditPreview summarizes changes to one file inside a refactoring Plan.
type FileEditPreview struct {
	Path         string         `json:"path"`
	Replacements int            `json:"replacements"`
	Hunks        []vcs.DiffHunk `json:"hunks,omitempty"`
}

// Plan holds a validated refactoring preview ready to commit as a single ops.Transaction.
type Plan struct {
	Kind        Kind              `json:"kind"`
	Description string            `json:"description"`
	Files       []FileEditPreview `json:"files"`
	Transaction ops.Transaction   `json:"-"`
}

// ContextAction describes one IntelliJ Alt+Enter intention or quick-fix at the caret.
type ContextAction struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Kind        Kind           `json:"kind"`
	CommandID   string         `json:"commandId"`
	Params      map[string]any `json:"params,omitempty"`
}

// BuildPlan validates edits across one or more BufferSnapshots and packages all
// resulting BufferSteps into ONE atomic, single-undo ops.Transaction.
func BuildPlan(
	kind Kind,
	description string,
	snapsByPath map[string]doc.BufferSnapshot,
	editsByPath map[string][]TextEdit,
) (Plan, error) {
	paths := make([]string, 0, len(editsByPath))
	for p, edits := range editsByPath {
		if len(edits) > 0 {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return Plan{}, errors.New("refactor: no edits produced")
	}

	previews := make([]FileEditPreview, 0, len(paths))
	steps := make([]ops.BufferStep, 0, len(paths))

	for _, p := range paths {
		before, ok := snapsByPath[p]
		if !ok {
			return Plan{}, fmt.Errorf("refactor: missing snapshot for %q", p)
		}
		edits := append([]TextEdit(nil), editsByPath[p]...)
		sort.Slice(edits, func(i, j int) bool {
			if edits[i].StartOffset != edits[j].StartOffset {
				return edits[i].StartOffset < edits[j].StartOffset
			}
			return edits[i].EndOffset < edits[j].EndOffset
		})
		limit := before.Rope.ByteLen()
		for i, ed := range edits {
			if ed.StartOffset < 0 || ed.EndOffset < ed.StartOffset || ed.EndOffset > limit {
				return Plan{}, fmt.Errorf("refactor: out-of-range edit [%d,%d) on %q", ed.StartOffset, ed.EndOffset, p)
			}
			if !utf8.ValidString(ed.NewText) {
				return Plan{}, fmt.Errorf("refactor: non-UTF-8 replacement text")
			}
			if i > 0 && ed.StartOffset < edits[i-1].EndOffset {
				return Plan{}, fmt.Errorf("refactor: overlapping edits on %q", p)
			}
		}

		curRope := before.Rope
		for i := len(edits) - 1; i >= 0; i-- {
			ed := edits[i]
			var err error
			if ed.EndOffset > ed.StartOffset {
				curRope, err = curRope.Delete(ed.StartOffset, ed.EndOffset)
				if err != nil {
					return Plan{}, err
				}
			}
			if ed.NewText != "" {
				curRope, err = curRope.Insert(ed.StartOffset, ed.NewText)
				if err != nil {
					return Plan{}, err
				}
			}
		}

		after := before.RebaseAfterEdit(curRope, 0, before.Rope.ByteLen(), curRope.ByteLen())
		steps = append(steps, ops.BufferStep{
			DocID:  before.ID,
			Before: before,
			After:  after,
		})
		previews = append(previews, FileEditPreview{
			Path:         before.Path,
			Replacements: len(edits),
			Hunks:        vcs.DiffLines(before.Rope.String(), after.Rope.String()),
		})
	}

	return Plan{
		Kind:        kind,
		Description: description,
		Files:       previews,
		Transaction: ops.Transaction{
			Label: description,
			Steps: steps,
		},
	}, nil
}

// ValidateIdentifier ensures name is a valid non-keyword Go/Dart identifier.
func ValidateIdentifier(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed != name {
		return errors.New("refactor: identifier must be non-empty without surrounding whitespace")
	}
	for i, r := range trimmed {
		if i == 0 && !unicode.IsLetter(r) && r != '_' {
			return fmt.Errorf("refactor: invalid identifier start %q", trimmed)
		}
		if i > 0 && !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return fmt.Errorf("refactor: invalid identifier character in %q", trimmed)
		}
	}
	if reservedKeywords[trimmed] {
		return fmt.Errorf("refactor: %q is a reserved keyword", trimmed)
	}
	return nil
}

var reservedKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "class": true, "const": true,
	"continue": true, "default": true, "defer": true, "else": true, "enum": true,
	"extends": true, "fallthrough": true, "false": true, "final": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "null": true, "package": true, "range": true,
	"return": true, "select": true, "struct": true, "switch": true, "true": true,
	"type": true, "var": true, "void": true, "while": true,
}

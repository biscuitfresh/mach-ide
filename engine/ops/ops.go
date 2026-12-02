// Package ops implements Mach's L2 reversible buffer operations, multi-file
// atomic Transactions, and Undo/Redo History preserving selection targets.
//
// Layer: L2 (depends only on L0-L1).
package ops

import (
	"errors"

	"mach.dev/engine/doc"
)

var (
	ErrNothingToUndo = errors.New("ops: nothing to undo")
	ErrNothingToRedo = errors.New("ops: nothing to redo")
)

// BufferStep records the before/after snapshots for a single buffer within a Transaction.
type BufferStep struct {
	DocID  doc.DocID          `json:"docId"`
	Before doc.BufferSnapshot `json:"-"`
	After  doc.BufferSnapshot `json:"-"`
}

// Transaction groups one or more reversible BufferSteps under a human-readable
// label (e.g. "Typing", "Refactor: Rename Symbol") so multi-file refactorings
// undo in a single step just like IntelliJ.
type Transaction struct {
	Label string       `json:"label"`
	Steps []BufferStep `json:"steps"`
}

// History owns bounded Undo and Redo stacks of Transactions.
type History struct {
	maxDepth int
	undo     []Transaction
	redo     []Transaction
}

func NewHistory(maxDepth int) *History {
	if maxDepth <= 0 {
		maxDepth = 500
	}
	return &History{maxDepth: maxDepth}
}

func (h *History) Push(tx Transaction) {
	if len(tx.Steps) == 0 {
		return
	}
	h.undo = append(h.undo, tx)
	if len(h.undo) > h.maxDepth {
		h.undo = h.undo[len(h.undo)-h.maxDepth:]
	}
	h.redo = nil
}

func (h *History) PopUndo() (Transaction, error) {
	if len(h.undo) == 0 {
		return Transaction{}, ErrNothingToUndo
	}
	tx := h.undo[len(h.undo)-1]
	h.undo = h.undo[:len(h.undo)-1]
	h.redo = append(h.redo, tx)
	return tx, nil
}

func (h *History) PopRedo() (Transaction, error) {
	if len(h.redo) == 0 {
		return Transaction{}, ErrNothingToRedo
	}
	tx := h.redo[len(h.redo)-1]
	h.redo = h.redo[:len(h.redo)-1]
	h.undo = append(h.undo, tx)
	return tx, nil
}

func (h *History) UndoDepth() int { return len(h.undo) }
func (h *History) RedoDepth() int { return len(h.redo) }

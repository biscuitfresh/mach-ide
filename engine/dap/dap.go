// Package dap models Mach's L3 Debug Adapter Protocol supervisor supporting
// both Go Delve (`dlv dap`) goroutine debugging and Flutter/Dart VM debugging.
//
// Layer: L3 (depends only on L0-L2).
package dap

import "mach.dev/engine/text"

type AdapterKind string

const (
	AdapterDelve AdapterKind = "dlv-dap"
	AdapterDart  AdapterKind = "dart-dap"
)

// Breakpoint attaches a line or conditional breakpoint to an edit-rebasing Anchor.
type Breakpoint struct {
	ID        string      `json:"id"`
	Path      string      `json:"path"`
	Anchor    text.Anchor `json:"anchor"`
	Condition string      `json:"condition,omitempty"`
	LogExpr   string      `json:"logExpr,omitempty"`
	Enabled   bool        `json:"enabled"`
}

// GoroutineSummary surfaces first-class Go runtime goroutine state in the Debug dock.
type GoroutineSummary struct {
	ID       int64  `json:"id"`
	Function string `json:"function"`
	State    string `json:"state"`
}

// Package lsp models Mach's L3 supervised Language Server Protocol worker pool.
// Language servers (`gopls`, `dart language-server`) are strictly subordinate
// workers owned by the Engine and synchronized to VFS BufferSnapshot revisions;
// UI frontends never communicate with LSP servers directly.
//
// Layer: L3 (depends only on L0-L2).
package lsp

import "mach.dev/engine/doc"

type ServerState string

const (
	StateStopped  ServerState = "stopped"
	StateStarting ServerState = "starting"
	StateReady    ServerState = "ready"
	StateDegraded ServerState = "degraded"
)

// SupervisorSpec configures a managed language server binary for a workspace root.
type SupervisorSpec struct {
	Name        string         `json:"name"`
	Language    doc.LanguageID `json:"language"`
	Binary      string         `json:"binary"`
	Args        []string       `json:"args"`
	RootDir     string         `json:"rootDir"`
}

// Status reports the health and synchronized revision of a managed LSP daemon.
type Status struct {
	Name           string      `json:"name"`
	Language       doc.LanguageID `json:"language"`
	State          ServerState `json:"state"`
	SyncedRevision uint64      `json:"syncedRevision"`
}

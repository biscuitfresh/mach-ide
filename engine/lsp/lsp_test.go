package lsp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/lsp"
	"mach.dev/engine/text"
)

// TestHelperLSPProcess acts as a real stdio LSP server speaking Content-Length
// JSON-RPC 2.0 when invoked with MACH_TEST_LSP_HELPER=1.
func TestHelperLSPProcess(t *testing.T) {
	if os.Getenv("MACH_TEST_LSP_HELPER") != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		body, err := lsp.ReadContentLengthFrame(reader)
		if err != nil {
			os.Exit(0)
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(body, &req) != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"capabilities": map[string]any{"definitionProvider": true}},
			})
		case "textDocument/didOpen", "textDocument/didChange":
			var p struct {
				TextDocument struct {
					URI  string `json:"uri"`
					Text string `json:"text"`
				} `json:"textDocument"`
				ContentChanges []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
			}
			_ = json.Unmarshal(req.Params, &p)
			txt := p.TextDocument.Text
			if len(p.ContentChanges) > 0 {
				txt = p.ContentChanges[0].Text
			}
			diags := []map[string]any{}
			if strings.Contains(txt, "undefinedSym") {
				diags = append(diags, map[string]any{
					"range": map[string]any{
						"start": map[string]any{"line": 2, "character": 1},
						"end":   map[string]any{"line": 2, "character": 13},
					},
					"severity": 1,
					"source":   "gopls",
					"message":  "undefined: undefinedSym",
				})
			}
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0",
				"method":  "textDocument/publishDiagnostics",
				"params": map[string]any{
					"uri":         p.TextDocument.URI,
					"diagnostics": diags,
				},
			})
		case "textDocument/definition":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(req.Params, &p)
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": []map[string]any{
					{
						"uri": p.TextDocument.URI,
						"range": map[string]any{
							"start": map[string]any{"line": 0, "character": 5},
							"end":   map[string]any{"line": 0, "character": 12},
						},
					},
				},
			})
		case "textDocument/hover":
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"contents": map[string]any{"kind": "markdown", "value": "func Helper() int"}},
			})
		case "textDocument/completion":
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"items": []map[string]any{
						{"label": "Println", "detail": "func(a ...any) (n int, err error)"},
					},
				},
			})
		case "exit":
			os.Exit(0)
		}
	}
}

func TestSupervisorVFSUnsavedSyncDiagnosticsAndQueries(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.go")

	sup := lsp.NewSupervisor(lsp.SupervisorSpec{
		Name:     "gopls",
		Language: doc.LangGo,
		Binary:   exe,
		Args:     []string{"-test.run=^TestHelperLSPProcess$"},
		RootDir:  dir,
		Env:      append(os.Environ(), "MACH_TEST_LSP_HELPER=1"),
	})

	diagCh := make(chan []lsp.PublishedDiagnostic, 4)
	sup.SetDiagnosticsHandler(func(path string, diags []lsp.PublishedDiagnostic) {
		diagCh <- diags
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sup.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = sup.Stop(context.Background()) }()

	if !sup.Status().Attached {
		t.Fatalf("expected attached status, got %+v", sup.Status())
	}

	// Sync unsaved buffer containing an error -> receives live diagnostic.
	rp, _ := text.NewRope("package main\nfunc main() {\n\tundefinedSym()\n}\n")
	snap := doc.BufferSnapshot{
		ID:       doc.DocID(mainPath),
		Path:     mainPath,
		Language: doc.LangGo,
		Revision: 1,
		Dirty:    true,
		Rope:     rp,
	}
	if err := sup.SyncDocument(snap); err != nil {
		t.Fatalf("SyncDocument rev 1: %v", err)
	}
	select {
	case diags := <-diagCh:
		if len(diags) != 1 || !strings.Contains(diags[0].Message, "undefinedSym") {
			t.Fatalf("unexpected diagnostics: %+v", diags)
		}
		converted := lsp.ConvertDiagnostics(rp, diags)
		if len(converted) != 1 || converted[0].Severity != doc.SeverityError {
			t.Fatalf("unexpected converted diagnostics: %+v", converted)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for publishDiagnostics")
	}

	// Query definition, hover, completion over real Content-Length stdio frames.
	locs, err := sup.Definition(ctx, mainPath, 2, 2)
	if err != nil || len(locs) != 1 || locs[0].Line != 0 {
		t.Fatalf("Definition failed: locs=%+v err=%v", locs, err)
	}
	hov, err := sup.Hover(ctx, mainPath, 2, 2)
	if err != nil || !strings.Contains(hov.Contents, "Helper") {
		t.Fatalf("Hover failed: hov=%+v err=%v", hov, err)
	}
	comp, err := sup.Completion(ctx, mainPath, 2, 2)
	if err != nil || len(comp) != 1 || comp[0].Label != "Println" {
		t.Fatalf("Completion failed: comp=%+v err=%v", comp, err)
	}
}

func TestSupervisorHonestDegradedWhenBinaryMissing(t *testing.T) {
	sup := lsp.NewSupervisor(lsp.SupervisorSpec{
		Name:        "gopls",
		Language:    doc.LangGo,
		Binary:      "nonexistent-gopls-binary-xyz",
		RootDir:     t.TempDir(),
		InstallHint: "go install golang.org/x/tools/gopls@latest",
	})
	if err := sup.Start(context.Background()); err == nil {
		t.Fatalf("expected error for missing binary")
	}
	st := sup.Status()
	if st.Attached || st.State != lsp.StateDegraded {
		t.Fatalf("expected honest degraded/unattached status, got %+v", st)
	}
}

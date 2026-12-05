package lsp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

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
	incremental := os.Getenv("MACH_TEST_LSP_INCREMENTAL") == "1"
	docs := map[string]string{}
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
			caps := map[string]any{"definitionProvider": true}
			if incremental {
				caps["textDocumentSync"] = map[string]any{"openClose": true, "change": 2}
			}
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"capabilities": caps},
			})
		case "textDocument/didOpen", "textDocument/didChange":
			if incremental {
				helperApplyAndEcho(req.Method, req.Params, docs)
				continue
			}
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

// helperApplyAndEcho applies didOpen/didChange (full or ranged) to the helper's
// own copy of each document and echoes the reconstructed text back as a
// diagnostic message, with Source naming the kind of change received.
func helperApplyAndEcho(method string, params json.RawMessage, docs map[string]string) {
	var p struct {
		TextDocument struct {
			URI     string `json:"uri"`
			Text    string `json:"text"`
			Version int    `json:"version"`
		} `json:"textDocument"`
		ContentChanges []struct {
			Range *lsp.Range `json:"range"`
			Text  string     `json:"text"`
		} `json:"contentChanges"`
	}
	_ = json.Unmarshal(params, &p)
	uri := p.TextDocument.URI
	kind := "open"
	if method == "textDocument/didOpen" {
		docs[uri] = p.TextDocument.Text
	} else {
		for _, c := range p.ContentChanges {
			if c.Range == nil {
				kind = "full"
				docs[uri] = c.Text
				continue
			}
			kind = "incremental"
			cur := docs[uri]
			start := helperPosToByte(cur, c.Range.Start)
			end := helperPosToByte(cur, c.Range.End)
			docs[uri] = cur[:start] + c.Text + cur[end:]
		}
	}
	_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/publishDiagnostics",
		"params": map[string]any{
			"uri": uri,
			"diagnostics": []map[string]any{{
				"range": map[string]any{
					"start": map[string]any{"line": 0, "character": 0},
					"end":   map[string]any{"line": 0, "character": 0},
				},
				"severity": 3,
				"source":   kind,
				"code":     strconv.Itoa(p.TextDocument.Version),
				"message":  docs[uri],
			}},
		},
	})
}

// helperPosToByte is an independent, naive LSP position -> byte converter.
func helperPosToByte(s string, pos lsp.Position) int {
	line, i := 0, 0
	for line < pos.Line && i < len(s) {
		if s[i] == '\n' {
			line++
		}
		i++
	}
	u16 := 0
	for _, r := range s[i:] {
		if u16 >= pos.Character || r == '\n' {
			break
		}
		u16 += utf16.RuneLen(r)
		i += utf8.RuneLen(r)
	}
	return i
}

func TestSupervisorIncrementalDidChange(t *testing.T) {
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
		Env:      append(os.Environ(), "MACH_TEST_LSP_HELPER=1", "MACH_TEST_LSP_INCREMENTAL=1"),
	})
	diagCh := make(chan lsp.PublishedDiagnostic, 16)
	sup.SetDiagnosticsHandler(func(path string, diags []lsp.PublishedDiagnostic) {
		if len(diags) == 1 {
			diagCh <- diags[0]
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sup.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = sup.Stop(context.Background()) }()

	expect := func(wantKind, wantText string) lsp.PublishedDiagnostic {
		t.Helper()
		select {
		case d := <-diagCh:
			if d.Source != wantKind || d.Message != wantText {
				t.Fatalf("server got kind=%q text=%q, want kind=%q text=%q", d.Source, d.Message, wantKind, wantText)
			}
			return d
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for echo (%s)", wantKind)
		}
		return lsp.PublishedDiagnostic{}
	}

	rp, _ := text.NewRope("package main\n\nfunc main() {\n\t// héllo 😀 wörld\n}\n")
	snap := doc.BufferSnapshot{ID: doc.DocID(mainPath), Path: mainPath, Language: doc.LangGo, Revision: 1, Rope: rp}
	if err := sup.SyncDocument(snap); err != nil {
		t.Fatal(err)
	}
	expect("open", rp.String())

	edit := func(start, end int, ins string) {
		t.Helper()
		before := snap
		next, err := before.Rope.Delete(start, end)
		if err != nil {
			t.Fatal(err)
		}
		next, err = next.Insert(start, ins)
		if err != nil {
			t.Fatal(err)
		}
		snap = before.RebaseAfterEdit(next, start, end-start, len(ins))
		if err := sup.SyncDocumentEdit(snap, lsp.TextEdit{Before: before.Rope, Start: start, Deleted: end - start, Inserted: len(ins)}); err != nil {
			t.Fatal(err)
		}
		expect("incremental", snap.Rope.String())
	}
	src := rp.String()
	emoji := strings.Index(src, "😀")
	edit(emoji+len("😀"), emoji+len("😀"), "!")                            // insert after a surrogate pair
	edit(strings.Index(src, "é"), strings.Index(src, "é")+len("é"), "e") // replace multi-byte rune
	edit(len("package main\n"), len("package main\n\n"), "")             // delete a whole line
	edit(0, 0, "// top\n")                                               // insert at start
	edit(snap.Rope.ByteLen(), snap.Rope.ByteLen(), "// end\n")           // append at EOF

	// A stale/unknown base must fall back to full text, never a bad delta.
	other, _ := text.NewRope("package other\n")
	bogus := snap
	bogus.Rope = other
	bogus.Revision++
	if err := sup.SyncDocumentEdit(bogus, lsp.TextEdit{Before: rp, Start: 0, Deleted: 0, Inserted: 0}); err != nil {
		t.Fatal(err)
	}
	expect("full", "package other\n")

	// After undo the revision goes backwards; the LSP version must still increase.
	prev := bogus
	undone := snap // older revision, different content than the server holds
	if err := sup.SyncDocument(undone); err != nil {
		t.Fatal(err)
	}
	d := expect("full", undone.Rope.String())
	if v, _ := strconv.Atoi(d.Code); uint64(v) <= prev.Revision {
		t.Fatalf("LSP version must increase after undo, got %d after %d", v, prev.Revision)
	}
}

func TestSupervisorFullSyncWhenServerLacksIncremental(t *testing.T) {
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
	sup.SetDiagnosticsHandler(func(path string, diags []lsp.PublishedDiagnostic) { diagCh <- diags })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sup.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = sup.Stop(context.Background()) }()

	rp, _ := text.NewRope("package main\n")
	snap := doc.BufferSnapshot{ID: doc.DocID(mainPath), Path: mainPath, Language: doc.LangGo, Revision: 1, Rope: rp}
	if err := sup.SyncDocument(snap); err != nil {
		t.Fatal(err)
	}
	<-diagCh
	ins := "func main() {\n\tundefinedSym()\n}\n"
	next, _ := rp.Insert(rp.ByteLen(), ins)
	after := snap.RebaseAfterEdit(next, rp.ByteLen(), 0, len(ins))
	// The default helper only understands full-text changes; an incremental
	// delta would hide the undefinedSym diagnostic it looks for.
	if err := sup.SyncDocumentEdit(after, lsp.TextEdit{Before: rp, Start: rp.ByteLen(), Inserted: len(ins)}); err != nil {
		t.Fatal(err)
	}
	select {
	case diags := <-diagCh:
		if len(diags) != 1 {
			t.Fatalf("expected full-text sync to reach the server, got %+v", diags)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out")
	}
}

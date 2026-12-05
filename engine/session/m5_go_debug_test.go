package session_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/dap"
	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/langgo"
	"mach.dev/engine/lsp"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM5HelperGoplsProcess(t *testing.T) {
	if os.Getenv("MACH_M5_LSP_HELPER") != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		raw, err := lsp.ReadContentLengthFrame(reader)
		if err != nil {
			os.Exit(0)
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(raw, &req) != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"capabilities": map[string]any{}},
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
			if strings.Contains(txt, "brokenCall()") {
				diags = append(diags, map[string]any{
					"range": map[string]any{
						"start": map[string]any{"line": 0, "character": 0},
						"end":   map[string]any{"line": 0, "character": 10},
					},
					"severity": 1,
					"source":   "gopls",
					"message":  "undefined: brokenCall",
				})
			}
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
				"params": map[string]any{"uri": p.TextDocument.URI, "diagnostics": diags},
			})
		case "textDocument/definition":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(req.Params, &p)
			_ = lsp.WriteContentLengthFrame(os.Stdout, map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": []map[string]any{
					{"uri": p.TextDocument.URI, "range": map[string]any{"start": map[string]any{"line": 2, "character": 5}, "end": map[string]any{"line": 2, "character": 11}}},
				},
			})
		case "exit":
			os.Exit(0)
		}
	}
}

func TestM5HelperDelveDAPProcess(t *testing.T) {
	if os.Getenv("MACH_M5_DAP_HELPER") != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	seq := 1
	send := func(m map[string]any) {
		m["seq"] = seq
		seq++
		_ = dap.WriteFrame(os.Stdout, m)
	}
	for {
		raw, err := dap.ReadFrame(reader)
		if err != nil {
			os.Exit(0)
		}
		var req struct {
			Seq     int64  `json:"seq"`
			Command string `json:"command"`
		}
		if json.Unmarshal(raw, &req) != nil {
			continue
		}
		switch req.Command {
		case "initialize", "launch", "setBreakpoints":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true})
		case "configurationDone":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true})
			send(map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"reason": "breakpoint", "threadId": 9}})
		case "threads":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"threads": []map[string]any{
					{"id": 1, "name": "runtime.main"},
					{"id": 9, "name": "TestSub.func1"},
				}},
			})
		case "stackTrace":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"stackFrames": []map[string]any{
					{"id": 42, "name": "TestSub.func1", "line": 8, "column": 3, "source": map[string]any{"path": "sub_test.go"}},
				}},
			})
		case "scopes":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"scopes": []map[string]any{{"name": "Locals", "variablesReference": 77}}},
			})
		case "variables":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"variables": []map[string]any{{"name": "x", "value": "99", "type": "int"}}},
			})
		case "evaluate":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"result": "100", "type": "int"},
			})
		case "next":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true})
			send(map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"reason": "step", "threadId": 9}})
		case "continue":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true})
			send(map[string]any{"type": "event", "event": "terminated", "body": map[string]any{}})
		case "disconnect":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true})
			os.Exit(0)
		}
	}
}

func TestM5EndToEndGoToolchainSubtestRunnerLSPAndDelveDebug(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m5e2e\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	testPath := filepath.Join(dir, "sub_test.go")
	testSrc := `package m5e2e

import "testing"

type Runner interface {
	Run() int
}

type FastRunner struct{}

func (FastRunner) Run() int { return 99 }

func TestSub(t *testing.T) {
	t.Run("fast path", func(t *testing.T) {
		var r Runner = FastRunner{}
		x := r.Run()
		if x != 99 {
			t.Fatalf("got %d", x)
		}
	})
}
`
	if err := os.WriteFile(testPath, []byte(testSrc), 0o644); err != nil {
		t.Fatalf("write sub_test.go: %v", err)
	}

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()

	// 1. Discover & select Go toolchain.
	tcRes, err := s.Dispatch("go.toolchains", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("go.toolchains: %v", err)
	}
	activeTC := tcRes.(map[string]any)["active"].(langgo.ToolchainInfo)
	if activeTC.GoBinary == "" {
		t.Fatalf("expected discovered Go toolchain")
	}
	setTCRaw, _ := json.Marshal(map[string]any{"goBinary": activeTC.GoBinary})
	if _, err := s.Dispatch("go.setToolchain", setTCRaw); err != nil {
		t.Fatalf("go.setToolchain: %v", err)
	}

	// 2. Open workspace & Go test file.
	openWSRaw, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWSRaw); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	openDocRaw, _ := json.Marshal(map[string]any{"path": testPath})
	if _, err := s.Dispatch("doc.open", openDocRaw); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// 3. Run real `t.Run` subtest via `go.runTarget`.
	runRes, err := s.Dispatch("go.runTarget", json.RawMessage(`{"package":".","target":"TestSub/fast path","kind":"go.subtest"}`))
	if err != nil {
		t.Fatalf("go.runTarget: %v", err)
	}
	rr := runRes.(langgo.RunResult)
	if !rr.Passed || rr.ExitCode != 0 {
		t.Fatalf("expected go.runTarget subtest pass, got %+v", rr)
	}

	// 4. Go to Declaration & Implementation via AST fallback first (`Runner` on line 14 col 9).
	implReq, _ := json.Marshal(map[string]any{"docId": testPath, "line": 14, "col": 9})
	implRes, err := s.Dispatch("navigate.goToImplementation", implReq)
	if err != nil {
		t.Fatalf("goToImplementation: %v", err)
	}
	implLocs := implRes.(map[string]any)["locations"].([]langgo.SymbolLocation)
	if len(implLocs) != 1 || implLocs[0].Name != "FastRunner" {
		t.Fatalf("expected FastRunner implementation, got %+v", implLocs)
	}

	// 5. Attach supervised LSP helper, edit unsaved buffer, verify live diagnostic + gopls definition.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.ConfigureGoLSP(ctx, lsp.SupervisorSpec{
		Name:     "gopls",
		Language: doc.LangGo,
		Binary:   exe,
		Args:     []string{"-test.run=^TestM5HelperGoplsProcess$"},
		RootDir:  dir,
		Env:      append(os.Environ(), "MACH_M5_LSP_HELPER=1"),
	}); err != nil {
		t.Fatalf("ConfigureGoLSP: %v", err)
	}

	lspStRes, _ := s.Dispatch("go.lspStatus", json.RawMessage(`{}`))
	if !lspStRes.(lsp.Status).Attached {
		t.Fatalf("expected go.lspStatus attached=true")
	}

	declReq, _ := json.Marshal(map[string]any{"docId": testPath, "line": 14, "col": 9})
	declRes, err := s.Dispatch("navigate.goToDeclaration", declReq)
	if err != nil {
		t.Fatalf("goToDeclaration via gopls: %v", err)
	}
	if declRes.(map[string]any)["source"] != "gopls" {
		t.Fatalf("expected source=gopls, got %+v", declRes)
	}

	// 6. Set conditional breakpoint on line 16 (`x := r.Run()`), verify rebase on edit & display snapshot!
	bpRaw, _ := json.Marshal(map[string]any{"docId": testPath, "line": 16, "condition": "x == 99"})
	if _, err := s.Dispatch("debug.setBreakpoint", bpRaw); err != nil {
		t.Fatalf("debug.setBreakpoint: %v", err)
	}
	// Insert a comment line at offset 0 -> breakpoint should rebase from line 16 to line 17!
	insRaw, _ := json.Marshal(map[string]any{"docId": testPath, "offset": 0, "text": "// brokenCall()\n"})
	if _, err := s.Dispatch("doc.insert", insRaw); err != nil {
		t.Fatalf("doc.insert: %v", err)
	}

	// Poll briefly for asynchronous publishDiagnostics from our helper LSP.
	var sawErrorLine, sawRebasedBP bool
	for attempt := 0; attempt < 20; attempt++ {
		snapRaw, _ := json.Marshal(map[string]any{"docId": testPath, "startLine": 0, "maxLines": 30})
		dsRes, _ := s.Dispatch("editor.displaySnapshot", snapRaw)
		ds := dsRes.(editorview.EditorDisplaySnapshot)
		for _, ln := range ds.Lines {
			if ln.LineNumber == 1 && ln.HasError {
				sawErrorLine = true
			}
			if ln.LineNumber == 17 && ln.HasBreakpoint && ln.BreakpointCondition == "x == 99" {
				sawRebasedBP = true
			}
		}
		if sawErrorLine && sawRebasedBP {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !sawRebasedBP {
		t.Fatalf("expected conditional breakpoint to rebase to line 17 in EditorDisplaySnapshot")
	}
	if !sawErrorLine {
		t.Fatalf("expected live LSP diagnostic error underline on line 1 in EditorDisplaySnapshot")
	}

	// 7. Launch Delve DAP helper for `TestSub/fast path`, inspect goroutines/locals/watch, step & continue!
	s.ConfigureDelveLauncher(exe, []string{"-test.run=^TestM5HelperDelveDAPProcess$"}, append(os.Environ(), "MACH_M5_DAP_HELPER=1"))
	startRes, err := s.Dispatch("debug.startDelve", json.RawMessage(`{"target":"TestSub/fast path","mode":"test"}`))
	if err != nil {
		t.Fatalf("debug.startDelve: %v", err)
	}
	if !startRes.(dap.SessionStatus).Attached {
		t.Fatalf("expected attached Delve DAP session, got %+v", startRes)
	}

	select {
	case <-s.DAPClient().StoppedChan():
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for DAP breakpoint stop")
	}

	inspRes, err := s.Dispatch("debug.inspect", json.RawMessage(`{"watchExpr":"x + 1"}`))
	if err != nil {
		t.Fatalf("debug.inspect: %v", err)
	}
	im := inspRes.(map[string]any)
	goroutines := im["goroutines"].([]dap.GoroutineSummary)
	locals := im["locals"].([]dap.Variable)
	watch := im["watch"].(*dap.Variable)
	if len(goroutines) != 2 || len(locals) != 1 || locals[0].Name != "x" || watch == nil || watch.Value != "100" {
		t.Fatalf("unexpected debug.inspect payload: %+v", im)
	}

	if _, err := s.Dispatch("debug.step", json.RawMessage(`{"action":"next","threadId":9}`)); err != nil {
		t.Fatalf("debug.step next: %v", err)
	}
	if _, err := s.Dispatch("debug.step", json.RawMessage(`{"action":"continue","threadId":9}`)); err != nil {
		t.Fatalf("debug.step continue: %v", err)
	}
}

package dap_test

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
)

// TestHelperDAPServer speaks genuine Content-Length DAP frames over stdio
// (simulating `dlv dap` paused at a conditional breakpoint inside a `t.Run` subtest).
func TestHelperDAPServer(t *testing.T) {
	if os.Getenv("MACH_TEST_DAP_HELPER") != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	seq := 1
	send := func(payload map[string]any) {
		payload["seq"] = seq
		seq++
		_ = dap.WriteFrame(os.Stdout, payload)
	}

	var capturedFilter string
	var capturedCondition string

	for {
		raw, err := dap.ReadFrame(reader)
		if err != nil {
			os.Exit(0)
		}
		var req struct {
			Seq       int64           `json:"seq"`
			Command   string          `json:"command"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(raw, &req) != nil {
			continue
		}
		switch req.Command {
		case "initialize":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"supportsConditionalBreakpoints": true},
			})
		case "launch":
			var a struct {
				Args []string `json:"args"`
			}
			_ = json.Unmarshal(req.Arguments, &a)
			capturedFilter = strings.Join(a.Args, " ")
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
			})
		case "setBreakpoints":
			var a struct {
				Breakpoints []struct {
					Line      int    `json:"line"`
					Condition string `json:"condition"`
				} `json:"breakpoints"`
			}
			_ = json.Unmarshal(req.Arguments, &a)
			if len(a.Breakpoints) > 0 {
				capturedCondition = a.Breakpoints[0].Condition
			}
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"breakpoints": []map[string]any{{"verified": true}}},
			})
		case "configurationDone":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
			})
			send(map[string]any{
				"type": "event", "event": "output",
				"body": map[string]any{"output": "launched " + capturedFilter + " cond=" + capturedCondition + "\n"},
			})
			send(map[string]any{
				"type": "event", "event": "stopped",
				"body": map[string]any{"reason": "breakpoint", "threadId": 7},
			})
		case "threads":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{
					"threads": []map[string]any{
						{"id": 1, "name": "runtime.main"},
						{"id": 7, "name": "TestTable.func1 (t.Run subtest)"},
					},
				},
			})
		case "stackTrace":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{
					"stackFrames": []map[string]any{
						{"id": 101, "name": "TestTable.func1", "line": 14, "column": 2, "source": map[string]any{"path": "table_test.go"}},
					},
				},
			})
		case "scopes":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{
					"scopes": []map[string]any{{"name": "Locals", "variablesReference": 500}},
				},
			})
		case "variables":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{
					"variables": []map[string]any{
						{"name": "want", "value": "42", "type": "int"},
						{"name": "got", "value": "42", "type": "int"},
					},
				},
			})
		case "evaluate":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
				"body": map[string]any{"result": "true", "type": "bool"},
			})
		case "next":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
			})
			send(map[string]any{
				"type": "event", "event": "stopped",
				"body": map[string]any{"reason": "step", "threadId": 7},
			})
		case "continue":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
			})
			send(map[string]any{"type": "event", "event": "terminated", "body": map[string]any{}})
		case "disconnect":
			send(map[string]any{
				"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true,
			})
			os.Exit(0)
		}
	}
}

func TestDAPSubtestConditionalBreakpointGoroutinesLocalsAndStep(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	dir := t.TempDir()
	testFile := filepath.Join(dir, "table_test.go")

	filter := dap.SubtestRunFilter("TestTable/case 1")
	if filter != "^TestTable$/^case_1$" {
		t.Fatalf("unexpected subtest filter: %q", filter)
	}

	client := dap.NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	st, err := client.Start(ctx, dap.LaunchSpec{
		Adapter:    dap.AdapterDelve,
		Binary:     exe,
		Args:       []string{"-test.run=^TestHelperDAPServer$"},
		Env:        append(os.Environ(), "MACH_TEST_DAP_HELPER=1"),
		WorkingDir: dir,
		Mode:       "test",
		Program:    dir,
		TestFilter: filter,
	}, []dap.Breakpoint{
		{ID: "bp-1", Path: testFile, Line: 14, Condition: "want == 42", Enabled: true},
	})
	if err != nil || !st.Attached {
		t.Fatalf("Start failed: st=%+v err=%v", st, err)
	}
	defer func() { _ = client.Stop(context.Background()) }()

	select {
	case tid := <-client.StoppedChan():
		if tid != 7 {
			t.Fatalf("expected stopped goroutine 7, got %d", tid)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for breakpoint stop event")
	}

	goroutines, err := client.Goroutines(ctx)
	if err != nil || len(goroutines) != 2 {
		t.Fatalf("Goroutines failed: %+v err=%v", goroutines, err)
	}
	frames, err := client.StackTrace(ctx, 7)
	if err != nil || len(frames) != 1 || frames[0].Line != 14 {
		t.Fatalf("StackTrace failed: %+v err=%v", frames, err)
	}
	locals, err := client.Locals(ctx, frames[0].ID)
	if err != nil || len(locals) != 2 || locals[0].Name != "want" {
		t.Fatalf("Locals failed: %+v err=%v", locals, err)
	}
	watch, err := client.Evaluate(ctx, frames[0].ID, "want == got")
	if err != nil || watch.Value != "true" {
		t.Fatalf("Evaluate watch failed: %+v err=%v", watch, err)
	}

	// Step over (`next`), then resume (`continue`).
	if err := client.Step(ctx, "next", 7); err != nil {
		t.Fatalf("Step next: %v", err)
	}
	select {
	case <-client.StoppedChan():
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for step stop event")
	}
	if err := client.Step(ctx, "continue", 7); err != nil {
		t.Fatalf("Step continue: %v", err)
	}
}

func TestDAPHonestWhenDelveNotInstalled(t *testing.T) {
	client := dap.NewClient()
	st, err := client.Start(context.Background(), dap.LaunchSpec{
		Adapter:     dap.AdapterDelve,
		Binary:      "nonexistent-dlv-binary-xyz",
		WorkingDir:  t.TempDir(),
		Mode:        "test",
		Program:     ".",
		InstallHint: "go install github.com/go-delve/delve/cmd/dlv@latest",
	}, nil)
	if err != nil {
		t.Fatalf("expected clean honest status without error, got %v", err)
	}
	if st.Attached || st.Status != "delve_not_installed" {
		t.Fatalf("expected unattached delve_not_installed, got %+v", st)
	}
}

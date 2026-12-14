package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestHelperFakeAgent acts as a cross-platform fake agent CLI binary when
// invoked by Manager tests with GO_WANT_FAKE_AGENT=1.
func TestHelperFakeAgent(t *testing.T) {
	if os.Getenv("GO_WANT_FAKE_AGENT") != "1" {
		return
	}
	mode := os.Getenv("FAKE_AGENT_MODE")
	switch mode {
	case "claude-stream":
		fmt.Println(`{"type":"system","session_id":"sess-claude-42","model":"claude-sonnet-4-6"}`)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"Inspecting workspace..."}}}`)
		fmt.Println(`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"tu_1","name":"Read","input":{"file_path":"engine/session/session.go"}}]}}`)
		fmt.Println(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu_1","content":"package session"}]}}`)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello "}}}`)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"from Claude!"}}}`)
		fmt.Println(`{"type":"result","session_id":"sess-claude-42","result":"Hello from Claude!","total_cost_usd":0.012,"usage":{"input_tokens":120,"output_tokens":45}}`)
	case "sleep":
		fmt.Println(`{"type":"system","session_id":"sess-sleep"}`)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Working..."}}}`)
		time.Sleep(10 * time.Second)
	default:
		// Echo args so resume tests can verify `--resume`.
		b, _ := json.Marshal(os.Args[1:])
		fmt.Println("ECHO_ARGS:" + string(b))
	}
	os.Exit(0)
}

func TestDiscoverAndAutoSeedInstalledAgents(t *testing.T) {
	lookPath := func(bin string) (string, string, bool) {
		switch bin {
		case "claude":
			return "/usr/local/bin/claude", "path", true
		case "codex":
			return "/home/user/.local/bin/codex", "local-bin", true
		case "copilot":
			return "/usr/bin/copilot", "path", true
		default:
			return "", "missing", false
		}
	}
	probe := func(_ context.Context, path string) (string, bool, string) {
		switch {
		case strings.HasSuffix(path, "claude"):
			return "2.1.346 (Claude Code)", true, ""
		case strings.HasSuffix(path, "codex"):
			return "codex-cli 0.177.4", true, ""
		case strings.HasSuffix(path, "copilot"):
			return "", false, "GitHub Copilot CLI was not found."
		default:
			return "", false, ""
		}
	}

	mgr := NewManager(ManagerOptions{
		PersistEnabled: false,
		LookPath:       lookPath,
		ProbeVersion:   probe,
	})
	detected := mgr.Discover(context.Background(), true)
	if len(detected) < 5 {
		t.Fatalf("expected built-in templates, got %d", len(detected))
	}

	byKind := map[string]DetectedAgent{}
	for _, d := range detected {
		byKind[d.Kind] = d
	}
	if !byKind["claude"].Installed || !byKind["claude"].Configured {
		t.Fatalf("expected claude to be installed and auto-configured: %+v", byKind["claude"])
	}
	if !byKind["codex"].Installed || !byKind["codex"].Configured {
		t.Fatalf("expected codex to be installed and auto-configured: %+v", byKind["codex"])
	}
	if byKind["copilot"].Installed {
		t.Fatalf("expected copilot shim to be reported as not installed: %+v", byKind["copilot"])
	}
	if byKind["gemini"].Installed {
		t.Fatalf("expected gemini to be reported as not installed")
	}

	providers := mgr.ListProviders(context.Background())
	if len(providers) != 2 {
		t.Fatalf("expected 2 auto-seeded providers (claude, codex), got %d", len(providers))
	}
}

func TestStreamParsers(t *testing.T) {
	t.Run("claude-stream-json", func(t *testing.T) {
		p := NewStreamParser(ProtocolClaudeStreamJSON)
		var msg Message
		lines := []string{
			`{"type":"system","session_id":"s1","model":"claude-sonnet-4-6"}`,
			`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"Plan: "}}}`,
			`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"check code"}}}`,
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Edit","input":{"file_path":"main.go"}}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`,
			`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Done!"}}}`,
			`{"type":"result","session_id":"s1","total_cost_usd":0.05,"usage":{"input_tokens":10,"output_tokens":20}}`,
		}
		for _, ln := range lines {
			p.FeedLine(ln, &msg)
		}
		if p.ExternalSessionID() != "s1" {
			t.Fatalf("expected session id s1, got %q", p.ExternalSessionID())
		}
		if msg.Content != "Done!" {
			t.Fatalf("unexpected content: %q", msg.Content)
		}
		if msg.Thinking != "Plan: check code" {
			t.Fatalf("unexpected thinking: %q", msg.Thinking)
		}
		if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].FilePath != "main.go" || msg.ToolCalls[0].Status != "completed" {
			t.Fatalf("unexpected tool calls: %+v", msg.ToolCalls)
		}
		if msg.InputTokens != 10 || msg.OutputTokens != 20 || msg.CostUSD != 0.05 {
			t.Fatalf("unexpected usage: %+v", msg)
		}
	})

	t.Run("codex-jsonl", func(t *testing.T) {
		p := NewStreamParser(ProtocolCodexJSONL)
		var msg Message
		lines := []string{
			`{"type":"thread.started","thread_id":"codex-th-9"}`,
			`{"type":"item.completed","item":{"id":"r1","type":"reasoning","text":"Checking tests"}}`,
			`{"type":"item.started","item":{"id":"c1","type":"command_execution","command":"go test ./..."}}`,
			`{"type":"item.completed","item":{"id":"c1","type":"command_execution","command":"go test ./...","aggregated_output":"PASS","exit_code":0,"status":"completed"}}`,
			`{"type":"item.completed","item":{"id":"f1","type":"file_change","changes":[{"path":"foo.go","kind":"update"}],"status":"completed"}}`,
			`{"type":"item.completed","item":{"id":"m1","type":"agent_message","text":"All tests pass."}}`,
			`{"type":"turn.completed","usage":{"input_tokens":50,"output_tokens":15}}`,
		}
		for _, ln := range lines {
			p.FeedLine(ln, &msg)
		}
		if p.ExternalSessionID() != "codex-th-9" {
			t.Fatalf("expected thread id codex-th-9, got %q", p.ExternalSessionID())
		}
		if msg.Content != "All tests pass." || msg.Thinking != "Checking tests" {
			t.Fatalf("unexpected message: %+v", msg)
		}
		if len(msg.ToolCalls) != 2 || msg.ToolCalls[0].Name != "Bash" || msg.ToolCalls[1].FilePath != "foo.go" {
			t.Fatalf("unexpected codex tool calls: %+v", msg.ToolCalls)
		}
	})

	t.Run("gemini-stream-json", func(t *testing.T) {
		p := NewStreamParser(ProtocolGeminiStreamJSON)
		var msg Message
		lines := []string{
			`{"type":"init","session_id":"gem-7","model":"gemini-2.5-pro"}`,
			`{"type":"tool_use","tool_id":"gt1","tool_name":"read_file","parameters":{"path":"README.md"}}`,
			`{"type":"tool_result","tool_id":"gt1","status":"success","output":"# Mach"}`,
			`{"type":"message","role":"assistant","content":"Hello ","delta":true}`,
			`{"type":"message","role":"assistant","content":"Gemini!","delta":true}`,
			`{"type":"result","stats":{"input_tokens":33,"output_tokens":12}}`,
		}
		for _, ln := range lines {
			p.FeedLine(ln, &msg)
		}
		if p.ExternalSessionID() != "gem-7" || msg.Model != "gemini-2.5-pro" {
			t.Fatalf("unexpected gemini init: sid=%q model=%q", p.ExternalSessionID(), msg.Model)
		}
		if msg.Content != "Hello Gemini!" {
			t.Fatalf("unexpected gemini content: %q", msg.Content)
		}
		if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].FilePath != "README.md" {
			t.Fatalf("unexpected gemini tools: %+v", msg.ToolCalls)
		}
	})
}

func TestBuildInvocationModes(t *testing.T) {
	codex := ProviderConfig{ID: "codex", Kind: "codex", DefaultModel: "gpt-5.4"}
	inv1 := BuildInvocation(codex, "/bin/codex", "fix bug", "", PermissionAutoEdit, "", "/repo")
	joined1 := strings.Join(inv1.Args, " ")
	if !strings.Contains(joined1, "exec --json") || !strings.Contains(joined1, "--full-auto") || !strings.Contains(joined1, "-C /repo") {
		t.Fatalf("unexpected initial codex args: %v", inv1.Args)
	}
	inv2 := BuildInvocation(codex, "/bin/codex", "next step", "o3", PermissionFullAuto, "th-123", "/repo")
	joined2 := strings.Join(inv2.Args, " ")
	if !strings.Contains(joined2, "exec resume th-123 --json") || !strings.Contains(joined2, "--model o3") {
		t.Fatalf("unexpected resume codex args: %v", inv2.Args)
	}

	custom := ProviderConfig{
		ID:        "my-agent",
		Kind:      "custom",
		ExtraArgs: []string{"--ask", "{prompt}", "--dir", "{cwd}"},
	}
	invCustom := BuildInvocation(custom, "/bin/myagent", "hi", "", "", "", "/ws")
	if strings.Join(invCustom.Args, "|") != "--ask|hi|--dir|/ws" {
		t.Fatalf("unexpected custom args: %v", invCustom.Args)
	}
}

func TestSendPollStopAndPersistence(t *testing.T) {
	tmp := t.TempDir()
	globalCfg := filepath.Join(tmp, "global", "agents.json")
	wsDir := filepath.Join(tmp, "workspace")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(ManagerOptions{
		GlobalConfigPath: globalCfg,
		PersistEnabled:   true,
		LookPath: func(bin string) (string, string, bool) {
			if bin == exe {
				return exe, "configured", true
			}
			return "", "missing", false
		},
		ProbeVersion: func(_ context.Context, _ string) (string, bool, string) {
			return "test-1.0", true, ""
		},
	})
	defer mgr.StopAll()
	mgr.SetWorkspace(wsDir)

	_, err = mgr.UpsertProvider(ProviderConfig{
		ID:         "fake-claude",
		Kind:       "custom",
		Name:       "Fake Claude",
		BinaryPath: exe,
		Protocol:   ProtocolClaudeStreamJSON,
		ExtraArgs:  []string{"-test.run=TestHelperFakeAgent", "--", "{prompt}"},
		Env: map[string]string{
			"GO_WANT_FAKE_AGENT": "1",
			"FAKE_AGENT_MODE":    "claude-stream",
		},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("UpsertProvider failed: %v", err)
	}

	snap, err := mgr.Send(SendRequest{
		ProviderID: "fake-claude",
		Prompt:     "Summarize session.go",
		Attachments: []Attachment{
			{Path: "engine/session/session.go", StartLine: 1, EndLine: 20},
		},
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	threadID := snap.Thread.ID

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		poll, err := mgr.Poll(threadID)
		if err != nil {
			t.Fatalf("Poll failed: %v", err)
		}
		if !poll.Running {
			if len(poll.Thread.Messages) != 2 {
				t.Fatalf("expected 2 messages, got %d", len(poll.Thread.Messages))
			}
			asst := poll.Thread.Messages[1]
			if asst.Status != "completed" {
				t.Fatalf("expected completed, got %q (err=%q)", asst.Status, asst.Error)
			}
			if asst.Content != "Hello from Claude!" {
				t.Fatalf("unexpected streamed content: %q", asst.Content)
			}
			if poll.Thread.ExternalSessionID != "sess-claude-42" {
				t.Fatalf("expected captured session_id, got %q", poll.Thread.ExternalSessionID)
			}
			if len(asst.ToolCalls) != 1 || asst.ToolCalls[0].FilePath != "engine/session/session.go" {
				t.Fatalf("unexpected tool calls: %+v", asst.ToolCalls)
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Verify persistence across Manager restart.
	mgr2 := NewManager(ManagerOptions{
		GlobalConfigPath: globalCfg,
		PersistEnabled:   true,
	})
	defer mgr2.StopAll()
	mgr2.SetWorkspace(wsDir)

	threads := mgr2.ListThreads()
	if len(threads) != 1 || threads[0].ID != threadID {
		t.Fatalf("expected persisted thread %s, got %+v", threadID, threads)
	}

	// Verify Stop cancels a long-running agent process.
	_, err = mgr.UpsertProvider(ProviderConfig{
		ID:         "fake-sleep",
		Kind:       "custom",
		Name:       "Fake Sleep",
		BinaryPath: exe,
		Protocol:   ProtocolClaudeStreamJSON,
		ExtraArgs:  []string{"-test.run=TestHelperFakeAgent"},
		Env: map[string]string{
			"GO_WANT_FAKE_AGENT": "1",
			"FAKE_AGENT_MODE":    "sleep",
		},
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sleepSnap, err := mgr.Send(SendRequest{ProviderID: "fake-sleep", Prompt: "wait forever"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if err := mgr.Stop(sleepSnap.Thread.ID); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	stopped, err := mgr.Poll(sleepSnap.Thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Running {
		t.Fatalf("expected stopped thread to not be running")
	}
	if stopped.Thread.Messages[1].Status != "stopped" {
		t.Fatalf("expected stopped status, got %q", stopped.Thread.Messages[1].Status)
	}
}

func TestLateAgentExitAfterStopCannotRewriteThread(t *testing.T) {
	for _, stopAll := range []bool{false, true} {
		t.Run(fmt.Sprintf("stopAll=%t", stopAll), func(t *testing.T) {
			root := t.TempDir()
			mgr := NewManager(ManagerOptions{
				PersistEnabled:   true,
				GlobalConfigPath: filepath.Join(root, "agents.json"),
			})
			mgr.SetWorkspace(root)
			th := &Thread{
				ID: "thread", Running: true, ActiveRunID: "old-run",
				Messages: []Message{{Role: "assistant", Status: "streaming"}},
			}
			mgr.threads[th.ID] = th
			mgr.threadOrder = []string{th.ID}
			mgr.runs[th.ID] = &activeRun{runID: th.ActiveRunID, cancel: func() {}}
			if stopAll {
				mgr.StopAll()
			} else if err := mgr.Stop(th.ID); err != nil {
				t.Fatal(err)
			}

			// Simulate workspace cleanup before the cancelled subprocess exits.
			dir := filepath.Dir(workspaceThreadsPath(root))
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			mgr.finishRun(th.ID, "old-run", 0, "stale-session", "error", "late exit", time.Now())
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("late exit recreated the workspace directory: %v", err)
			}
			if th.ExternalSessionID != "" || th.Messages[0].Status != "stopped" {
				t.Fatalf("unexpected thread after cancellation: %+v", th)
			}
		})
	}
}

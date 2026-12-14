package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// Use the test binary as agy to exercise the actual pipes and process lifetime
// without running a shell, accessing an account, or sending a project prompt.
func TestMain(m *testing.M) {
	if os.Getenv("MACH_TEST_ACP") == "1" {
		if len(os.Args) != 2 || os.Args[1] != "acp" {
			os.Exit(2)
		}
		fakeACP()
		return
	}
	os.Exit(m.Run())
}

func fakeACP() {
	in := json.NewDecoder(os.Stdin)
	for {
		var req struct {
			ID     any
			Method string
			Params struct {
				SessionID, ModelID, ModeID string
				Prompt                     []struct{ Text string }
			}
		}
		if in.Decode(&req) != nil {
			return
		}
		result := "{}"
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":1}`
		case "session/new":
			result = `{"sessionId":"existing"}`
		case "session/resume":
			if req.Params.SessionID != "existing" {
				return
			}
		case "session/set_mode":
			if req.Params.ModeID != "default" {
				return
			}
		case "session/set_model":
			if req.Params.ModelID != "chosen" {
				return
			}
		case "session/prompt":
			if req.Params.SessionID != "existing" || len(req.Params.Prompt) != 1 {
				return
			}
			fmt.Println(`{"method":"session/update","params":{"sessionId":"existing","update":{"sessionUpdate":"tool_call","toolCallId":"git","kind":"execute","title":"Inspect changes","rawInput":{"CommandLine":"git status && git log -n 10 --oneline"}}}}`)
			fmt.Println(`{"method":"session/request_permission","id":"a","params":{"sessionId":"existing","toolCall":{"toolCallId":"git"},"options":[{"kind":"allow_always","optionId":"all"},{"kind":"allow_once","optionId":"just-this"},{"kind":"reject_once","optionId":"reject"}]}}`)
			fmt.Println(`{"method":"session/request_permission","id":7,"params":{"sessionId":"existing","toolCall":{"toolCallId":"write","title":"Write file"},"options":[{"kind":"allow_always","optionId":"all"},{"kind":"reject_once","optionId":"no"}]}}`)
			for _, want := range []struct {
				id     any
				option string
			}{{"a", "just-this"}, {float64(7), "no"}} {
				var reply struct {
					ID     any
					Result struct {
						Outcome struct{ Outcome, OptionID string }
					}
				}
				if in.Decode(&reply) != nil || reply.ID != want.id || reply.Result.Outcome.Outcome != "selected" || reply.Result.Outcome.OptionID != want.option {
					return
				}
			}
			fmt.Println(`{"method":"session/update","params":{"sessionId":"existing","update":{"sessionUpdate":"tool_call_update","toolCallId":"git","status":"completed","content":[{"type":"content","content":{"type":"text","text":"clean"}}]}}}`)
			fmt.Println(`{"method":"session/update","params":{"sessionId":"existing","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Reviewed."}}}}`)
			result = `{"stopReason":"end_turn","usage":{"inputTokens":24,"outputTokens":4}}`
		default:
			return
		}
		fmt.Printf("{\"jsonrpc\":\"2.0\",\"id\":%v,\"result\":%s}\n", req.ID, result)
	}
}

func TestAntigravityInteractivePermissions(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(ManagerOptions{LookPath: func(string) (string, string, bool) { return exe, "test", true }})
	defer m.StopAll()
	cfg, err := m.UpsertProvider(ProviderConfig{Kind: "antigravity", Enabled: true, Env: map[string]string{"MACH_TEST_ACP": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	req := SendRequest{ProviderID: cfg.ID, Model: "chosen", InteractivePermissions: true, Prompt: "Review changes", WorkingDir: t.TempDir()}
	start, err := m.Send(req)
	if err != nil {
		t.Fatal(err)
	}
	id := start.Thread.ID
	wait := func() PollSnapshot {
		t.Helper()
		for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
			s, err := m.Poll(id)
			if err != nil {
				t.Fatal(err)
			}
			if !s.Running || s.Permission != nil {
				return s
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("no ACP response")
		return PollSnapshot{}
	}
	first := wait()
	if first.Permission == nil || !first.Permission.CanAllowOnce || !strings.Contains(first.Permission.Details, "git status && git log -n 10 --oneline") {
		t.Fatalf("missing full permission details: %+v", first)
	}
	if m.RespondPermission(id, "stale", first.Permission.ID, "allow-once") == nil || m.RespondPermission(id, start.RunID, first.Permission.ID, "allow-always") == nil {
		t.Fatal("accepted invalid decision")
	}
	if err := m.RespondPermission(id, start.RunID, first.Permission.ID, "allow-once"); err != nil {
		t.Fatal(err)
	}
	second := wait()
	if second.Permission == nil || second.Permission.CanAllowOnce || second.Permission.ID == first.Permission.ID {
		t.Fatalf("unsafe subsequent request: %+v", second)
	}
	if m.RespondPermission(id, start.RunID, first.Permission.ID, "allow-once") == nil || m.RespondPermission(id, start.RunID, second.Permission.ID, "allow-once") == nil {
		t.Fatal("allowed a stale or persistent approval")
	}
	if err := m.RespondPermission(id, start.RunID, second.Permission.ID, "deny"); err != nil {
		t.Fatal(err)
	}
	done := wait()
	msg := done.Thread.Messages[1]
	if done.Running || done.Permission != nil || done.Thread.ExternalSessionID != "existing" || msg.Status != "completed" || msg.Content != "Reviewed." || msg.InputTokens != 24 || len(msg.ToolCalls) != 2 || msg.ToolCalls[0].Output != "clean" || msg.ToolCalls[1].Status != "error" {
		t.Fatalf("unexpected final turn: %+v", done)
	}
	req.ThreadID = id
	if _, err := m.Send(req); err != nil {
		t.Fatal(err)
	}
	resumed := wait()
	if resumed.Permission == nil || resumed.RunID == start.RunID {
		t.Fatalf("failed to resume: %+v", resumed)
	}
	if err := m.Stop(id); err != nil {
		t.Fatal(err)
	}
	if m.RespondPermission(id, resumed.RunID, resumed.Permission.ID, "allow-once") == nil || wait().Permission != nil {
		t.Fatal("stopped turn retained its permission")
	}
}

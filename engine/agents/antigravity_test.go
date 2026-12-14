package agents

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestAntigravityDiscoveryAndInvocation(t *testing.T) {
	m := NewManager(ManagerOptions{
		LookPath: func(bin string) (string, string, bool) {
			return "/bin/agy", "path", bin == "agy" || bin == "/bin/agy"
		},
		ProbeVersion: func(context.Context, string) (string, bool, string) {
			return "1.5.30", true, ""
		},
	})
	providers := m.ListProviders(context.Background())
	if len(providers) != 1 || providers[0].Kind != "antigravity" || !providers[0].Installed || providers[0].BinaryPath != "/bin/agy" {
		t.Fatalf("unexpected auto-detected providers: %+v", providers)
	}
	cfg, err := m.UpsertProvider(ProviderConfig{Kind: "agy", Enabled: true})
	if err != nil || cfg.ID != "antigravity" || !cfg.BuiltIn || cfg.Protocol != ProtocolAntigravityStreamJSON {
		t.Fatalf("unexpected provider for agy: %+v, %v", cfg, err)
	}
	inv := BuildInvocation(cfg, "/bin/agy", "--mode auto", "", PermissionDefault, "", "/repo")
	if inv.WorkingDir != "/repo" || !slices.Equal(inv.Args, []string{"--print=--mode auto", "--output-format", "stream-json"}) {
		t.Fatalf("unexpected default invocation: %+v", inv)
	}
	inv = BuildInvocation(cfg, "/bin/agy", "next", "chosen-model", PermissionAutoEdit, "conversation-1", "/repo")
	want := []string{"--print=next", "--output-format", "stream-json", "--model", "chosen-model", "--conversation", "conversation-1", "--mode", "accept-edits"}
	if !slices.Equal(inv.Args, want) {
		t.Fatalf("unexpected resume invocation: %+v", inv)
	}
	inv = BuildInvocation(cfg, "/bin/agy", "go", "", PermissionFullAuto, "", "/repo")
	if !slices.Contains(inv.Args, "--dangerously-skip-permissions") {
		t.Fatalf("missing explicit full-auto mode: %v", inv.Args)
	}
}

func TestAntigravityStream(t *testing.T) {
	p := NewStreamParser(ProtocolAntigravityStreamJSON)
	var msg Message
	for _, line := range []string{
		`{"event":"init","conversation_id":"main","init":{"model":"example"}}`,
		`{"event":"step_update","step_update":{"step_type":"user_input","text_delta":"hidden"}}`,
		`{"event":"step_update","step_update":{"step_type":"tool","conversation_id":"main","step_index":1,"state":"ACTIVE","tool_name":"read_file","tool_info":{"parameters":{"AbsolutePath":"/repo/main.go"}}}}`,
		`{"event":"step_update","step_update":{"step_type":"tool","conversation_id":"main","step_index":1,"state":"DONE","tool_info":{"name":"read_file","output":"package main"}}}`,
		`{"event":"step_update","step_update":{"step_type":"tool","conversation_id":"main","step_index":2,"state":"DONE","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test"},"error":{"message":"failed"}}}}`,
		`{"event":"step_update","step_update":{"step_type":"agent_response","state":"ACTIVE","text_delta":"Tests "}}`,
		`{"event":"step_update","step_update":{"step_type":"agent_response","state":"DONE","text_delta":"failed."}}`,
	} {
		p.FeedLine(line, &msg)
	}
	if msg.Content != "Tests failed." || msg.Model != "example" || p.ExternalSessionID() != "main" {
		t.Fatalf("unexpected partial result: %+v", msg)
	}
	if len(msg.ToolCalls) != 2 || msg.ToolCalls[0].Status != "completed" || msg.ToolCalls[0].FilePath != "/repo/main.go" ||
		msg.ToolCalls[0].Output != "package main" || msg.ToolCalls[1].Status != "error" || msg.ToolCalls[1].InputSummary != "go test" {
		t.Fatalf("unexpected tool updates: %+v", msg.ToolCalls)
	}
	p.FeedLine(`{"event":"result","result":{"conversation_id":"main","status":"SUCCESS","response":"Tests failed.","usage":{"input_tokens":8,"output_tokens":4}}}`, &msg)
	if msg.Content != "Tests failed." || msg.Error != "" || msg.InputTokens != 8 || msg.OutputTokens != 4 {
		t.Fatalf("unexpected completed result: %+v", msg)
	}
}

func TestAntigravityTerminalResults(t *testing.T) {
	p := NewStreamParser(ProtocolAntigravityStreamJSON)
	var msg Message
	p.FeedLine(`{"event":"result","result":{"conversation_id":"id","status":"ERROR","response":"Partial","error":"Invalid model"}}`, &msg)
	if msg.Content != "Partial" || msg.Error != "Invalid model" || p.ExternalSessionID() != "id" {
		t.Fatalf("unexpected error result: %+v", msg)
	}
	msg = Message{}
	p.FeedLine(`{"event":"result","result":{"status":"SUCCESS","denied_actions":[{"action":"command"}]}}`, &msg)
	if !strings.Contains(msg.Error, "approval") {
		t.Fatalf("missing permission error: %+v", msg)
	}
}

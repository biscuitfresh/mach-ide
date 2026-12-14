package session_test

import (
	"encoding/json"
	"testing"

	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestAgentCommandsEndToEnd(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	defer s.Close()

	// 1. Discover templates cleanly in MemFS mode.
	raw, err := s.Dispatch("agent.discover", json.RawMessage(`{"refresh": true}`))
	if err != nil {
		t.Fatalf("agent.discover failed: %v", err)
	}
	disc, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("expected map response, got %T", raw)
	}
	if disc["detected"] == nil {
		t.Fatalf("expected detected slice")
	}

	// 2. Add a built-in provider (Claude) and a custom CLI provider.
	_, err = s.Dispatch("agent.upsertProvider", json.RawMessage(`{
		"kind": "claude",
		"name": "Claude Code",
		"defaultModel": "sonnet",
		"permissionMode": "auto-edit",
		"enabled": true
	}`))
	if err != nil {
		t.Fatalf("upsert claude failed: %v", err)
	}
	_, err = s.Dispatch("agent.upsertProvider", json.RawMessage(`{
		"id": "my-custom",
		"kind": "custom",
		"name": "My Local Agent",
		"binaryPath": "/nonexistent/my-agent",
		"protocol": "plain",
		"extraArgs": ["--ask", "{prompt}"]
	}`))
	if err != nil {
		t.Fatalf("upsert custom failed: %v", err)
	}

	listRaw, err := s.Dispatch("agent.listProviders", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("agent.listProviders failed: %v", err)
	}
	listMap := listRaw.(map[string]any)
	if listMap["count"] != 2 {
		t.Fatalf("expected 2 providers, got %v", listMap["count"])
	}

	// 3. Create, update, list, get, and delete a thread.
	crRaw, err := s.Dispatch("agent.createThread", json.RawMessage(`{
		"title": "Refactor auth",
		"providerId": "claude",
		"model": "opus",
		"permissionMode": "auto-edit"
	}`))
	if err != nil {
		t.Fatalf("agent.createThread failed: %v", err)
	}
	crBytes, _ := json.Marshal(crRaw)
	var cr struct {
		Thread struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			ProviderID string `json:"providerId"`
			Model      string `json:"model"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(crBytes, &cr); err != nil {
		t.Fatal(err)
	}
	if cr.Thread.ID == "" || cr.Thread.Title != "Refactor auth" || cr.Thread.Model != "opus" {
		t.Fatalf("unexpected created thread: %+v", cr.Thread)
	}

	// Update thread title & provider.
	_, err = s.Dispatch("agent.updateThread", json.RawMessage(`{
		"threadId": "`+cr.Thread.ID+`",
		"title": "Refactor auth v2",
		"providerId": "my-custom"
	}`))
	if err != nil {
		t.Fatalf("agent.updateThread failed: %v", err)
	}

	// Sending to a missing binary reports an honest error inside the assistant message without crashing.
	sendRaw, err := s.Dispatch("agent.send", json.RawMessage(`{
		"threadId": "`+cr.Thread.ID+`",
		"prompt": "Hello!",
		"attachments": [{"path": "README.md", "startLine": 1, "endLine": 10}]
	}`))
	if err != nil {
		t.Fatalf("agent.send failed: %v", err)
	}
	sendBytes, _ := json.Marshal(sendRaw)
	var sendRes struct {
		Running bool `json:"running"`
		Thread  struct {
			Messages []struct {
				Role   string `json:"role"`
				Status string `json:"status"`
				Error  string `json:"error"`
			} `json:"messages"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(sendBytes, &sendRes); err != nil {
		t.Fatal(err)
	}
	if sendRes.Running {
		t.Fatalf("expected missing binary to finish immediately with error")
	}
	if len(sendRes.Thread.Messages) != 2 || sendRes.Thread.Messages[1].Status != "error" || sendRes.Thread.Messages[1].Error == "" {
		t.Fatalf("expected honest missing-binary error message, got %+v", sendRes.Thread.Messages)
	}

	// Poll & stop should succeed cleanly.
	if _, err := s.Dispatch("agent.poll", json.RawMessage(`{"threadId":"`+cr.Thread.ID+`"}`)); err != nil {
		t.Fatalf("agent.poll failed: %v", err)
	}
	if _, err := s.Dispatch("agent.stop", json.RawMessage(`{"threadId":"`+cr.Thread.ID+`"}`)); err != nil {
		t.Fatalf("agent.stop failed: %v", err)
	}

	// Delete thread & remove custom provider.
	if _, err := s.Dispatch("agent.deleteThread", json.RawMessage(`{"threadId":"`+cr.Thread.ID+`"}`)); err != nil {
		t.Fatalf("agent.deleteThread failed: %v", err)
	}
	if _, err := s.Dispatch("agent.removeProvider", json.RawMessage(`{"id":"my-custom"}`)); err != nil {
		t.Fatalf("agent.removeProvider failed: %v", err)
	}
}

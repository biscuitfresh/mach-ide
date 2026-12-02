package protocol_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"testing"

	"mach.dev/engine/protocol"
)

func TestLineFramingAndCancelToken(t *testing.T) {
	var buf bytes.Buffer
	req := protocol.Request{
		JSONRPC: protocol.JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  "command.run",
		Params:  json.RawMessage(`{"id":"workspace.inspect"}`),
	}
	if err := protocol.WriteLineFrame(&buf, req); err != nil {
		t.Fatalf("WriteLineFrame: %v", err)
	}
	raw, err := protocol.ReadLineFrame(bufio.NewReader(&buf))
	if err != nil {
		t.Fatalf("ReadLineFrame: %v", err)
	}
	var decoded protocol.Request
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if decoded.Method != "command.run" {
		t.Fatalf("Method = %q, want command.run", decoded.Method)
	}

	tok := protocol.NewCancelToken()
	if tok.IsCancelled() {
		t.Fatalf("fresh token should not be cancelled")
	}
	tok.Cancel()
	if !tok.IsCancelled() {
		t.Fatalf("cancelled token should report true")
	}
}

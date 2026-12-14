package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Each interactive turn owns one agy acp process. Resume avoids replaying old
// messages into the new reply. Only one client RPC is outstanding at a time.
type antigravityTurn struct {
	prompt, model, effort, mode, session string
	out                                  *json.Encoder
	in                                   <-chan acpEvent
	seq                                  int
	tools                                map[string]map[string]any
	update                               func(func(*Message))
	ask                                  func(PermissionRequest) <-chan bool
}

type acpEvent struct {
	ID     json.RawMessage
	Method string
	Params struct {
		SessionID string
		Update    map[string]any
		ToolCall  map[string]any
		Options   []struct{ OptionID, Kind string }
	}
	Result struct {
		ProtocolVersion       int
		SessionID, StopReason string
		Models                struct{ CurrentModelID string }
		Usage                 struct{ InputTokens, OutputTokens int }
	}
	Error *struct{ Message string }
}

func (m *Manager) runAntigravity(ctx context.Context, cmd *exec.Cmd, turn *antigravityTurn, threadID, runID string, idx int) error {
	cwd, err := filepath.Abs(cmd.Dir)
	if err != nil {
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	turn.update = func(apply func(*Message)) {
		m.mu.Lock()
		defer m.mu.Unlock()
		th := m.threads[threadID]
		if th != nil && th.ActiveRunID == runID && idx >= 0 && idx < len(th.Messages) {
			th.ExternalSessionID = turn.session
			apply(&th.Messages[idx])
			th.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		}
	}
	turn.ask = func(request PermissionRequest) <-chan bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		if run := m.runs[threadID]; run != nil && run.runID == runID {
			request.ID = m.nextID("permission")
			run.permission = &request
			run.decision = make(chan bool, 1)
			return run.decision
		}
		return nil
	}

	// Keep reading even while a decision is pending so an exited server
	// cannot leave a permission card waiting indefinitely.
	events := make(chan acpEvent)
	turn.in, turn.out = events, json.NewEncoder(stdin)
	done := make(chan struct{})
	readErr := make(chan error, 1)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			var event acpEvent
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
				readErr <- fmt.Errorf("invalid ACP response: %w", err)
				return
			}
			select {
			case events <- event:
			case <-done:
				readErr <- nil
				return
			}
		}
		readErr <- scanner.Err()
	}()

	err = turn.run(ctx, cwd)
	close(done)
	stdin.Close()
	// agy normally exits on EOF. Bound shutdown for a broken server.
	timer := time.AfterFunc(2*time.Second, func() { stdout.Close(); _ = cmd.Process.Kill() })
	defer timer.Stop()
	scanErr := <-readErr
	waitErr := cmd.Wait()
	if scanErr != nil {
		return scanErr
	}
	if err == io.EOF {
		return fmt.Errorf("ACP server exited before replying. Check that agy supports 'agy acp' and is signed in")
	}
	if err != nil {
		return err
	}
	return waitErr
}

func (t *antigravityTurn) run(ctx context.Context, cwd string) error {
	init, err := t.call(ctx, "initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}})
	if err != nil {
		return err
	}
	if init.Result.ProtocolVersion != 1 {
		return fmt.Errorf("unsupported ACP protocol version %d", init.Result.ProtocolVersion)
	}
	method := "session/new"
	params := map[string]any{"cwd": cwd, "mcpServers": []any{}}
	if t.session != "" {
		method = "session/resume"
		params["sessionId"] = t.session
	}
	session, err := t.call(ctx, method, params)
	if err != nil {
		return err
	}
	if t.session == "" {
		t.session = session.Result.SessionID
	}
	if t.session == "" || (session.Result.SessionID != "" && session.Result.SessionID != t.session) {
		return fmt.Errorf("invalid ACP session ID")
	}
	mode := "default"
	if t.mode == PermissionAutoEdit {
		mode = "accept-edits"
	}
	if _, err := t.call(ctx, "session/set_mode", map[string]any{"sessionId": t.session, "modeId": mode}); err != nil {
		return err
	}
	if t.model != "" {
		if _, err := t.call(ctx, "session/set_model", map[string]any{"sessionId": t.session, "modelId": t.model}); err != nil {
			return err
		}
	} else {
		t.model = session.Result.Models.CurrentModelID
	}
	if t.effort != "" {
		if _, err := t.call(ctx, "session/set_config_option", map[string]any{"sessionId": t.session, "configId": "thought_level", "value": t.effort}); err != nil {
			return err
		}
	}
	t.update(func(msg *Message) { msg.Model = t.model })
	t.tools = make(map[string]map[string]any)
	result, err := t.call(ctx, "session/prompt", map[string]any{"sessionId": t.session, "prompt": []any{map[string]any{"type": "text", "text": t.prompt}}})
	if err != nil {
		return err
	}
	t.update(func(msg *Message) {
		msg.InputTokens, msg.OutputTokens = result.Result.Usage.InputTokens, result.Result.Usage.OutputTokens
	})
	if result.Result.StopReason != "end_turn" {
		return fmt.Errorf("turn stopped (%s)", result.Result.StopReason)
	}
	return nil
}

func (t *antigravityTurn) call(ctx context.Context, method string, params map[string]any) (acpEvent, error) {
	t.seq++
	var empty acpEvent
	if err := t.out.Encode(map[string]any{"jsonrpc": "2.0", "id": t.seq, "method": method, "params": params}); err != nil {
		return empty, err
	}
	parser := NewStreamParser(ProtocolAntigravityStreamJSON)
	var pending []acpEvent
	var decision <-chan bool
	for {
		if decision == nil && len(pending) > 0 {
			req := pending[0]
			call := req.Params.ToolCall
			if t.tools[stringField(call, "toolCallId")] == nil {
				call["sessionUpdate"] = "tool_call"
				t.handleUpdate(parser, call)
			}
			details := t.permissionDetails(call)
			decision = t.ask(PermissionRequest{Details: details, CanAllowOnce: details != "" && req.option("allow_once") != ""})
		}
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case allow := <-decision:
			req := pending[0]
			pending, decision = pending[1:], nil
			kind := "reject_once"
			if allow {
				kind = "allow_once"
			} else {
				t.update(func(msg *Message) {
					parser.upsertToolCall(msg, ToolCall{ID: stringField(req.Params.ToolCall, "toolCallId"), Status: "error", Output: "Permission denied."})
				})
			}
			outcome := map[string]string{"outcome": "cancelled"}
			if id := req.option(kind); id != "" {
				outcome = map[string]string{"outcome": "selected", "optionId": id}
			}
			if err := t.out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"outcome": outcome}}); err != nil {
				return empty, err
			}
		case ev, ok := <-t.in:
			if !ok {
				return empty, io.EOF
			}
			switch ev.Method {
			case "":
				if string(ev.ID) != fmt.Sprint(t.seq) {
					return empty, fmt.Errorf("unexpected ACP response ID")
				}
				if ev.Error != nil {
					return empty, fmt.Errorf("%s: %s", method, ev.Error.Message)
				}
				if len(pending) > 0 {
					return empty, fmt.Errorf("turn ended with pending permissions")
				}
				return ev, nil
			case "session/update":
				if method == "session/prompt" && ev.Params.SessionID == t.session {
					t.handleUpdate(parser, ev.Params.Update)
				}
			case "session/request_permission":
				if method != "session/prompt" || ev.Params.SessionID != t.session || len(ev.ID) == 0 || stringField(ev.Params.ToolCall, "toolCallId") == "" {
					return empty, fmt.Errorf("invalid permission request")
				}
				pending = append(pending, ev)
			default:
				if len(ev.ID) > 0 {
					if err := t.out.Encode(map[string]any{"jsonrpc": "2.0", "id": ev.ID, "error": map[string]any{"code": -32601, "message": "Method not supported"}}); err != nil {
						return empty, err
					}
				}
			}
		}
	}
}

func (e acpEvent) option(kind string) string {
	for _, opt := range e.Params.Options {
		if opt.Kind == kind {
			for _, other := range e.Params.Options {
				if other.OptionID == opt.OptionID && other.Kind != kind {
					return ""
				}
			}
			return opt.OptionID
		}
	}
	return ""
}

// ACP permission requests may contain just a toolCallId referencing an earlier
// update. Never use the truncated tool card summary to describe an approval.
func (t *antigravityTurn) permissionDetails(call map[string]any) string {
	previous := t.tools[stringField(call, "toolCallId")]
	var parts []string
	for _, key := range []string{"title", "rawInput", "locations", "content"} {
		v := call[key]
		if v == nil {
			v = previous[key]
		}
		if s, ok := v.(string); ok {
			if strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		} else if v != nil {
			var raw strings.Builder
			encoder := json.NewEncoder(&raw)
			encoder.SetEscapeHTML(false)
			encoder.SetIndent("", "  ")
			if encoder.Encode(v) == nil {
				text := strings.TrimSpace(raw.String())
				if text != "[]" && text != "{}" {
					parts = append(parts, text)
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

func (t *antigravityTurn) handleUpdate(parser *StreamParser, update map[string]any) {
	switch stringField(update, "sessionUpdate") {
	case "agent_message_chunk":
		content, _ := update["content"].(map[string]any)
		t.update(func(msg *Message) { msg.Content += stringField(content, "text") })
	case "tool_call", "tool_call_update":
		id := stringField(update, "toolCallId")
		if id == "" {
			return
		}
		if t.tools[id] == nil {
			t.tools[id] = make(map[string]any)
		}
		for k, v := range update {
			if v != nil {
				t.tools[id][k] = v
			}
		}
		tool := t.tools[id]
		tc := ToolCall{ID: id, Name: stringField(tool, "name"), InputSummary: truncateText(stringField(tool, "title"), 180)}
		if tc.Name == "" {
			tc.Name = stringField(tool, "kind")
		}
		if tc.Name == "" {
			tc.Name = "Tool"
		}
		switch stringField(tool, "status") {
		case "completed":
			tc.Status = "completed"
		case "failed":
			tc.Status = "error"
		}
		if locations, ok := tool["locations"].([]any); ok && len(locations) > 0 {
			location, _ := locations[0].(map[string]any)
			tc.FilePath = stringField(location, "path")
		}
		if tc.Status != "" {
			delete(t.tools, id)
		}
		content, _ := tool["content"].([]any)
		var output strings.Builder
		for _, item := range content {
			block, _ := item.(map[string]any)
			text, _ := block["content"].(map[string]any)
			output.WriteString(stringField(text, "text"))
		}
		tc.Output = output.String()
		if tc.Output == "" {
			tc.Output = extractContentText(tool["rawOutput"])
		}
		tc.Output = truncateText(tc.Output, 1200)
		t.update(func(msg *Message) { parser.upsertToolCall(msg, tc) })
	}
}

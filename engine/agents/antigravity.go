package agents

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Antigravity wraps each event in a payload with the same name. Only the
// top-level conversation should be resumed, never a tool's child conversation.
func (p *StreamParser) feedAntigravityLine(line string, msg *Message) bool {
	var ev map[string]any
	if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &ev) != nil {
		return false
	}
	event := stringField(ev, "event")
	data, _ := ev[event].(map[string]any)
	switch event {
	case "init":
		if id := stringField(ev, "conversation_id"); id != "" {
			p.externalSessionID = id
		}
		if model := stringField(data, "model"); model != "" {
			msg.Model = model
		}
	case "step_update":
		switch stringField(data, "step_type") {
		case "agent_response":
			msg.Content += stringField(data, "text_delta")
		case "tool":
			p.upsertToolCall(msg, antigravityTool(data))
		}
	case "result":
		if id := stringField(data, "conversation_id"); id != "" {
			p.externalSessionID = id
		}
		// The final response can repeat the streamed deltas or be the only
		// output, e.g. for built-in commands such as /help.
		if response := stringField(data, "response"); response != "" {
			msg.Content = response
		}
		if usage, ok := data["usage"].(map[string]any); ok {
			in, _ := usage["input_tokens"].(float64)
			out, _ := usage["output_tokens"].(float64)
			msg.InputTokens, msg.OutputTokens = int(in), int(out)
		}
		status := stringField(data, "status")
		switch {
		case stringField(data, "error") != "":
			msg.Error = stringField(data, "error")
		case status != "" && status != "SUCCESS":
			msg.Error = "Antigravity ended the turn with status " + status
		case stringField(data, "finished_reason") != "":
			msg.Error = "Antigravity stopped early: " + stringField(data, "finished_reason")
		case strings.TrimSpace(msg.Content) == "":
			if denied, _ := data["denied_actions"].([]any); len(denied) > 0 {
				msg.Error = "Antigravity needed tool approval. Headless mode cannot show a prompt. Use Mach’s Antigravity chat or an interactive agy session to review the action."
			}
		}
	}
	return true
}

func antigravityTool(step map[string]any) ToolCall {
	info, _ := step["tool_info"].(map[string]any)
	name := stringField(info, "name")
	if name == "" {
		name = stringField(step, "tool_name")
	}
	params, _ := info["parameters"].(map[string]any)
	summary, path := summarizeToolInput(name, params)
	if command := stringField(params, "CommandLine"); command != "" {
		summary = truncateText(command, 180)
	}
	for _, key := range []string{"AbsolutePath", "TargetFile", "FilePath"} {
		if file := stringField(params, key); file != "" {
			summary, path = file, file
			break
		}
	}
	call := ToolCall{
		Name: name, InputSummary: summary, FilePath: path,
		Status: "running", Output: truncateText(extractContentText(info["output"]), 1200),
	}
	if index, ok := step["step_index"].(float64); ok {
		call.ID = fmt.Sprintf("agy-%s-%d", stringField(step, "conversation_id"), int(index))
	}
	if toolErr, ok := info["error"].(map[string]any); ok {
		call.Status = "error"
		call.Output = truncateText(stringField(toolErr, "message"), 1200)
	} else if stringField(step, "state") == "DONE" {
		call.Status = "completed"
	}
	return call
}

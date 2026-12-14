package agents

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Invocation describes a resolved CLI command line to execute one agent turn.
type Invocation struct {
	Binary     string
	Args       []string
	WorkingDir string
	Env        []string
	StdinText  string // optional stdin payload if needed
	acp        *antigravityTurn
	Protocol   string
}

// FormatPromptWithAttachments prepends structured workspace file context to a prompt
// when the user attached files or selections from Mach's editor.
func FormatPromptWithAttachments(prompt string, attachments []Attachment) string {
	if len(attachments) == 0 {
		return prompt
	}
	var b strings.Builder
	b.WriteString("Attached workspace context:\n")
	for _, att := range attachments {
		p := strings.TrimSpace(att.Path)
		if p == "" {
			continue
		}
		if att.StartLine > 0 && att.EndLine >= att.StartLine {
			fmt.Fprintf(&b, "- %s (lines %d-%d)\n", p, att.StartLine, att.EndLine)
		} else if att.StartLine > 0 {
			fmt.Fprintf(&b, "- %s (line %d)\n", p, att.StartLine)
		} else {
			fmt.Fprintf(&b, "- %s\n", p)
		}
		if excerpt := strings.TrimSpace(att.Excerpt); excerpt != "" {
			b.WriteString("```\n")
			b.WriteString(truncateText(excerpt, 4000))
			b.WriteString("\n```\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(prompt)
	return b.String()
}

// BuildInvocation constructs the CLI command and arguments for executing a turn
// against a configured coding agent without an explicit effort override.
func BuildInvocation(
	provider ProviderConfig,
	binary string,
	prompt string,
	model string,
	permissionMode string,
	resumeSessionID string,
	workingDir string,
) Invocation {
	return BuildInvocationWithEffort(provider, binary, prompt, model, "", permissionMode, resumeSessionID, workingDir)
}

// BuildInvocationWithEffort constructs the CLI command and arguments for executing
// a turn against a configured coding agent, including an optional reasoning effort level.
func BuildInvocationWithEffort(
	provider ProviderConfig,
	binary string,
	prompt string,
	model string,
	effort string,
	permissionMode string,
	resumeSessionID string,
	workingDir string,
) Invocation {
	effectiveModel := strings.TrimSpace(model)
	if effectiveModel == "" {
		effectiveModel = strings.TrimSpace(provider.DefaultModel)
	}
	effectiveEffort := NormalizeEffort(effort)
	if effectiveEffort == "" {
		effectiveEffort = NormalizeEffort(provider.DefaultEffort)
	}
	perm := NormalizePermissionMode(permissionMode)
	if strings.TrimSpace(permissionMode) == "" {
		perm = NormalizePermissionMode(provider.PermissionMode)
	}
	proto := strings.TrimSpace(provider.Protocol)
	if proto == "" {
		if tpl, ok := TemplateByKind(provider.Kind); ok {
			proto = tpl.Protocol
		} else {
			proto = ProtocolPlain
		}
	}

	var args []string
	switch provider.Kind {
	case "claude":
		args = append(args,
			"-p", prompt,
			"--output-format", "stream-json",
			"--verbose",
			"--include-partial-messages",
		)
		if effectiveModel != "" {
			args = append(args, "--model", effectiveModel)
		}
		if effectiveEffort != "" {
			args = append(args, "--effort", effectiveEffort)
		}
		if strings.TrimSpace(resumeSessionID) != "" {
			args = append(args, "--resume", strings.TrimSpace(resumeSessionID))
		}
		switch perm {
		case PermissionAutoEdit:
			args = append(args, "--permission-mode", "acceptEdits")
		case PermissionFullAuto:
			args = append(args, "--permission-mode", "bypassPermissions")
		}
		args = append(args, provider.ExtraArgs...)

	case "codex":
		if strings.TrimSpace(resumeSessionID) != "" {
			args = append(args, "exec", "resume", strings.TrimSpace(resumeSessionID), "--json", "--skip-git-repo-check")
			if effectiveModel != "" {
				args = append(args, "--model", effectiveModel)
			}
			if effectiveEffort != "" {
				args = append(args, "-c", "model_reasoning_effort="+effectiveEffort)
			}
			switch perm {
			case PermissionAutoEdit:
				args = append(args, "--full-auto")
			case PermissionFullAuto:
				args = append(args, "--dangerously-bypass-approvals-and-sandbox")
			}
			args = append(args, provider.ExtraArgs...)
			args = append(args, prompt)
		} else {
			args = append(args, "exec", "--json", "--skip-git-repo-check")
			if strings.TrimSpace(workingDir) != "" {
				args = append(args, "-C", workingDir)
			}
			if effectiveModel != "" {
				args = append(args, "--model", effectiveModel)
			}
			if effectiveEffort != "" {
				args = append(args, "-c", "model_reasoning_effort="+effectiveEffort)
			}
			switch perm {
			case PermissionAutoEdit:
				args = append(args, "--full-auto")
			case PermissionFullAuto:
				args = append(args, "--dangerously-bypass-approvals-and-sandbox")
			}
			args = append(args, provider.ExtraArgs...)
			args = append(args, prompt)
		}

	case "gemini":
		args = append(args, "-p", prompt, "--output-format", "stream-json")
		if effectiveModel != "" {
			args = append(args, "--model", effectiveModel)
		}
		if strings.TrimSpace(resumeSessionID) != "" {
			args = append(args, "--resume", strings.TrimSpace(resumeSessionID))
		}
		switch perm {
		case PermissionAutoEdit:
			args = append(args, "--approval-mode", "auto_edit")
		case PermissionFullAuto:
			args = append(args, "--yolo")
		}
		args = append(args, provider.ExtraArgs...)

	case "antigravity":
		// Bind the prompt to the flag so a leading dash cannot become an option.
		args = append(args, "--print="+prompt, "--output-format", "stream-json")
		if effectiveModel != "" {
			args = append(args, "--model", effectiveModel)
		}
		if effectiveEffort != "" {
			args = append(args, "--effort", effectiveEffort)
		}
		if id := strings.TrimSpace(resumeSessionID); id != "" {
			args = append(args, "--conversation", id)
		}
		switch perm {
		case PermissionAutoEdit:
			args = append(args, "--mode", "accept-edits")
		case PermissionFullAuto:
			args = append(args, "--dangerously-skip-permissions")
		}
		args = append(args, provider.ExtraArgs...)

	case "grok":
		args = append(args,
			"-p", prompt,
			"--output-format", "stream-json",
			"--include-partial-messages",
		)
		if strings.TrimSpace(workingDir) != "" {
			args = append(args, "--cwd", workingDir)
		}
		if effectiveModel != "" {
			args = append(args, "--model", effectiveModel)
		}
		if effectiveEffort != "" {
			args = append(args, "--reasoning-effort", effectiveEffort)
		}
		if strings.TrimSpace(resumeSessionID) != "" {
			args = append(args, "--resume", strings.TrimSpace(resumeSessionID))
		}
		if perm == PermissionAutoEdit || perm == PermissionFullAuto {
			args = append(args, "--always-approve")
		}
		args = append(args, provider.ExtraArgs...)

	case "opencode":
		args = append(args, "run")
		if effectiveModel != "" {
			args = append(args, "--model", effectiveModel)
		}
		args = append(args, provider.ExtraArgs...)
		args = append(args, prompt)

	case "aider":
		args = append(args, "--message", prompt, "--no-auto-commits")
		if effectiveModel != "" {
			args = append(args, "--model", effectiveModel)
		}
		if perm == PermissionAutoEdit || perm == PermissionFullAuto {
			args = append(args, "--yes-always")
		}
		args = append(args, provider.ExtraArgs...)

	case "copilot":
		args = append(args, "-p", prompt)
		if effectiveModel != "" {
			args = append(args, "--model", effectiveModel)
		}
		args = append(args, provider.ExtraArgs...)

	default:
		// Custom CLI agent: support `{prompt}` / `{model}` / `{effort}` / `{cwd}` placeholders in ExtraArgs;
		// if no `{prompt}` placeholder is present, append prompt as the final positional argument.
		hasPromptPlaceholder := false
		for _, raw := range provider.ExtraArgs {
			replaced := strings.ReplaceAll(raw, "{model}", effectiveModel)
			replaced = strings.ReplaceAll(replaced, "{effort}", effectiveEffort)
			replaced = strings.ReplaceAll(replaced, "{cwd}", workingDir)
			if strings.Contains(replaced, "{prompt}") {
				hasPromptPlaceholder = true
				replaced = strings.ReplaceAll(replaced, "{prompt}", prompt)
			}
			args = append(args, replaced)
		}
		if !hasPromptPlaceholder {
			args = append(args, prompt)
		}
	}

	return Invocation{
		Binary:     binary,
		Args:       args,
		WorkingDir: workingDir,
		Protocol:   proto,
	}
}

// StreamParser incrementally decodes stdout lines from an agent CLI into a
// live Message snapshot + optional external session ID.
type StreamParser struct {
	protocol          string
	externalSessionID string
	sawTextDeltas     bool
	sawThinkingDeltas bool
	toolIndexByID     map[string]int
	codexTextByItem   map[string]string
	codexThinkByItem  map[string]string
}

// NewStreamParser initializes a parser for one streaming agent turn.
func NewStreamParser(protocol string) *StreamParser {
	if protocol == "" {
		protocol = ProtocolPlain
	}
	return &StreamParser{
		protocol:         protocol,
		toolIndexByID:    make(map[string]int),
		codexTextByItem:  make(map[string]string),
		codexThinkByItem: make(map[string]string),
	}
}

// ExternalSessionID returns the provider's native session/thread ID captured
// during this run (used to pass `--resume` on subsequent turns).
func (p *StreamParser) ExternalSessionID() string {
	return p.externalSessionID
}

// FeedLine processes one line of stdout and mutates msg in-place.
func (p *StreamParser) FeedLine(line string, msg *Message) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		if p.protocol == ProtocolPlain && msg.Content != "" {
			msg.Content += "\n"
		}
		return
	}

	switch p.protocol {
	case ProtocolClaudeStreamJSON:
		if !p.feedClaudeLine(trimmed, msg) {
			appendPlainLine(msg, line)
		}
	case ProtocolCodexJSONL:
		if !p.feedCodexLine(trimmed, msg) {
			appendPlainLine(msg, line)
		}
	case ProtocolAntigravityStreamJSON:
		if !p.feedAntigravityLine(trimmed, msg) {
			appendPlainLine(msg, line)
		}
	case ProtocolGeminiStreamJSON:
		if !p.feedGeminiLine(trimmed, msg) {
			appendPlainLine(msg, line)
		}
	default:
		appendPlainLine(msg, line)
	}
}

func appendPlainLine(msg *Message, line string) {
	if msg.Content != "" && !strings.HasSuffix(msg.Content, "\n") {
		msg.Content += "\n"
	}
	msg.Content += line
}

func (p *StreamParser) upsertToolCall(msg *Message, tc ToolCall) {
	id := strings.TrimSpace(tc.ID)
	if id == "" {
		id = fmt.Sprintf("tool-%d", len(msg.ToolCalls)+1)
		tc.ID = id
	}
	if idx, ok := p.toolIndexByID[id]; ok && idx >= 0 && idx < len(msg.ToolCalls) {
		existing := &msg.ToolCalls[idx]
		if tc.Name != "" {
			existing.Name = tc.Name
		}
		if tc.InputSummary != "" {
			existing.InputSummary = tc.InputSummary
		}
		if tc.Output != "" {
			existing.Output = tc.Output
		}
		if tc.Status != "" {
			existing.Status = tc.Status
		}
		if tc.FilePath != "" {
			existing.FilePath = tc.FilePath
		}
		return
	}
	if tc.Status == "" {
		tc.Status = "running"
	}
	p.toolIndexByID[id] = len(msg.ToolCalls)
	msg.ToolCalls = append(msg.ToolCalls, tc)
}

func (p *StreamParser) feedClaudeLine(line string, msg *Message) bool {
	if !strings.HasPrefix(line, "{") {
		return false
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		return false
	}
	if sid := stringField(ev, "session_id"); sid != "" {
		p.externalSessionID = sid
	}

	evType := stringField(ev, "type")
	switch evType {
	case "system":
		if model := stringField(ev, "model"); model != "" && msg.Model == "" {
			msg.Model = model
		}
		return true

	case "stream_event":
		inner, _ := ev["event"].(map[string]any)
		if inner == nil {
			return true
		}
		if stringField(inner, "type") == "content_block_delta" {
			delta, _ := inner["delta"].(map[string]any)
			if delta == nil {
				return true
			}
			switch stringField(delta, "type") {
			case "text_delta":
				if txt := stringField(delta, "text"); txt != "" {
					p.sawTextDeltas = true
					msg.Content += txt
				}
			case "thinking_delta":
				if th := stringField(delta, "thinking"); th != "" {
					p.sawThinkingDeltas = true
					msg.Thinking += th
				}
			}
		}
		return true

	case "assistant":
		inner, _ := ev["message"].(map[string]any)
		if inner == nil {
			return true
		}
		if model := stringField(inner, "model"); model != "" {
			msg.Model = model
		}
		content, _ := inner["content"].([]any)
		var blockTexts []string
		var blockThinking []string
		for _, rawBlock := range content {
			block, _ := rawBlock.(map[string]any)
			if block == nil {
				continue
			}
			switch stringField(block, "type") {
			case "text":
				if txt := stringField(block, "text"); txt != "" {
					blockTexts = append(blockTexts, txt)
				}
			case "thinking":
				if th := stringField(block, "thinking"); th != "" {
					blockThinking = append(blockThinking, th)
				}
			case "tool_use":
				id := stringField(block, "id")
				name := stringField(block, "name")
				inputMap, _ := block["input"].(map[string]any)
				summary, filePath := summarizeToolInput(name, inputMap)
				p.upsertToolCall(msg, ToolCall{
					ID:           id,
					Name:         name,
					InputSummary: summary,
					FilePath:     filePath,
					Status:       "running",
				})
			}
		}
		if !p.sawTextDeltas && len(blockTexts) > 0 {
			joined := strings.Join(blockTexts, "\n")
			if msg.Content != "" && !strings.HasSuffix(msg.Content, "\n") {
				msg.Content += "\n\n"
			}
			msg.Content += joined
		}
		if !p.sawThinkingDeltas && len(blockThinking) > 0 {
			joined := strings.Join(blockThinking, "\n")
			if msg.Thinking != "" {
				msg.Thinking += "\n"
			}
			msg.Thinking += joined
		}
		return true

	case "user":
		inner, _ := ev["message"].(map[string]any)
		if inner == nil {
			return true
		}
		content, _ := inner["content"].([]any)
		for _, rawBlock := range content {
			block, _ := rawBlock.(map[string]any)
			if block == nil || stringField(block, "type") != "tool_result" {
				continue
			}
			toolID := stringField(block, "tool_use_id")
			isErr, _ := block["is_error"].(bool)
			status := "completed"
			if isErr {
				status = "error"
			}
			output := extractContentText(block["content"])
			p.upsertToolCall(msg, ToolCall{
				ID:     toolID,
				Status: status,
				Output: truncateText(output, 1200),
			})
		}
		return true

	case "result":
		if resText := stringField(ev, "result"); resText != "" && strings.TrimSpace(msg.Content) == "" {
			msg.Content = resText
		}
		if isErr, _ := ev["is_error"].(bool); isErr {
			if msg.Error == "" {
				msg.Error = stringField(ev, "result")
			}
		}
		if cost, ok := ev["total_cost_usd"].(float64); ok && cost > 0 {
			msg.CostUSD = cost
		}
		if usage, ok := ev["usage"].(map[string]any); ok {
			if inTok, ok := usage["input_tokens"].(float64); ok {
				msg.InputTokens = int(inTok)
			}
			if outTok, ok := usage["output_tokens"].(float64); ok {
				msg.OutputTokens = int(outTok)
			}
		}
		// Mark any still-running tool calls completed on final result.
		for i := range msg.ToolCalls {
			if msg.ToolCalls[i].Status == "running" {
				msg.ToolCalls[i].Status = "completed"
			}
		}
		return true
	}

	return true
}

func (p *StreamParser) feedCodexLine(line string, msg *Message) bool {
	if !strings.HasPrefix(line, "{") {
		return false
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		return false
	}
	evType := stringField(ev, "type")
	switch evType {
	case "thread.started":
		if tid := stringField(ev, "thread_id"); tid != "" {
			p.externalSessionID = tid
		}
		return true

	case "item.started", "item.updated", "item.completed":
		item, _ := ev["item"].(map[string]any)
		if item == nil {
			return true
		}
		itemID := stringField(item, "id")
		itemType := stringField(item, "type")
		completed := evType == "item.completed"

		switch itemType {
		case "agent_message", "message":
			txt := stringField(item, "text")
			if txt == "" {
				txt = extractContentText(item["content"])
			}
			if txt != "" {
				prev := p.codexTextByItem[itemID]
				if prev == "" {
					if msg.Content != "" && !strings.HasSuffix(msg.Content, "\n") {
						msg.Content += "\n\n"
					}
					msg.Content += txt
				} else if strings.HasPrefix(txt, prev) {
					msg.Content += txt[len(prev):]
				} else if completed && txt != prev {
					msg.Content = txt
				}
				p.codexTextByItem[itemID] = txt
			}

		case "reasoning":
			txt := stringField(item, "text")
			if txt == "" {
				txt = extractContentText(item["summary"])
			}
			if txt != "" {
				prev := p.codexThinkByItem[itemID]
				if prev == "" {
					if msg.Thinking != "" {
						msg.Thinking += "\n"
					}
					msg.Thinking += txt
				} else if strings.HasPrefix(txt, prev) {
					msg.Thinking += txt[len(prev):]
				}
				p.codexThinkByItem[itemID] = txt
			}

		case "command_execution":
			cmdStr := stringField(item, "command")
			outStr := stringField(item, "aggregated_output")
			status := "running"
			if completed || stringField(item, "status") == "completed" {
				status = "completed"
				if exitCode, ok := item["exit_code"].(float64); ok && int(exitCode) != 0 {
					status = "error"
				}
			} else if stringField(item, "status") == "failed" {
				status = "error"
			}
			p.upsertToolCall(msg, ToolCall{
				ID:           itemID,
				Name:         "Bash",
				InputSummary: truncateText(cmdStr, 180),
				Output:       truncateText(outStr, 1200),
				Status:       status,
			})

		case "file_change":
			var paths []string
			if changes, ok := item["changes"].([]any); ok {
				for _, ch := range changes {
					if m, ok := ch.(map[string]any); ok {
						if fp := stringField(m, "path"); fp != "" {
							paths = append(paths, fp)
						}
					}
				}
			}
			firstPath := ""
			if len(paths) > 0 {
				firstPath = paths[0]
			}
			status := "running"
			if completed || stringField(item, "status") == "completed" {
				status = "completed"
			}
			p.upsertToolCall(msg, ToolCall{
				ID:           itemID,
				Name:         "FileChange",
				InputSummary: strings.Join(paths, ", "),
				FilePath:     firstPath,
				Status:       status,
			})

		case "mcp_tool_call":
			toolName := stringField(item, "tool")
			if server := stringField(item, "server"); server != "" {
				toolName = server + ":" + toolName
			}
			status := "running"
			if completed || stringField(item, "status") == "completed" {
				status = "completed"
			} else if stringField(item, "status") == "failed" {
				status = "error"
			}
			p.upsertToolCall(msg, ToolCall{
				ID:           itemID,
				Name:         toolName,
				InputSummary: truncateText(extractContentText(item["arguments"]), 160),
				Output:       truncateText(extractContentText(item["result"]), 1200),
				Status:       status,
			})
		}
		return true

	case "turn.completed":
		if usage, ok := ev["usage"].(map[string]any); ok {
			if inTok, ok := usage["input_tokens"].(float64); ok {
				msg.InputTokens = int(inTok)
			}
			if outTok, ok := usage["output_tokens"].(float64); ok {
				msg.OutputTokens = int(outTok)
			}
		}
		return true

	case "turn.failed", "error":
		if errObj, ok := ev["error"].(map[string]any); ok {
			if m := stringField(errObj, "message"); m != "" {
				msg.Error = m
			}
		} else if m := stringField(ev, "message"); m != "" {
			msg.Error = m
		}
		return true
	}
	return true
}

func (p *StreamParser) feedGeminiLine(line string, msg *Message) bool {
	if !strings.HasPrefix(line, "{") {
		return false
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		return false
	}
	if sid := stringField(ev, "session_id"); sid != "" {
		p.externalSessionID = sid
	}
	if model := stringField(ev, "model"); model != "" && msg.Model == "" {
		msg.Model = model
	}

	switch stringField(ev, "type") {
	case "init":
		return true

	case "message":
		role := stringField(ev, "role")
		if role != "assistant" && role != "model" && role != "" {
			return true
		}
		content := stringField(ev, "content")
		if content == "" {
			content = extractContentText(ev["parts"])
		}
		if content != "" {
			isDelta, _ := ev["delta"].(bool)
			if isDelta || msg.Content == "" {
				msg.Content += content
			} else if strings.HasPrefix(content, msg.Content) {
				msg.Content = content
			} else {
				msg.Content += content
			}
		}
		return true

	case "tool_use":
		id := stringField(ev, "tool_id")
		if id == "" {
			id = stringField(ev, "id")
		}
		name := stringField(ev, "tool_name")
		if name == "" {
			name = stringField(ev, "name")
		}
		params, _ := ev["parameters"].(map[string]any)
		summary, fp := summarizeToolInput(name, params)
		p.upsertToolCall(msg, ToolCall{
			ID:           id,
			Name:         name,
			InputSummary: summary,
			FilePath:     fp,
			Status:       "running",
		})
		return true

	case "tool_result":
		id := stringField(ev, "tool_id")
		if id == "" {
			id = stringField(ev, "id")
		}
		status := "completed"
		if strings.ToLower(stringField(ev, "status")) == "error" {
			status = "error"
		}
		out := stringField(ev, "output")
		if out == "" {
			out = extractContentText(ev["result"])
		}
		p.upsertToolCall(msg, ToolCall{
			ID:     id,
			Status: status,
			Output: truncateText(out, 1200),
		})
		return true

	case "result":
		if resp := stringField(ev, "response"); resp != "" && strings.TrimSpace(msg.Content) == "" {
			msg.Content = resp
		}
		if stats, ok := ev["stats"].(map[string]any); ok {
			if inTok, ok := stats["input_tokens"].(float64); ok {
				msg.InputTokens = int(inTok)
			}
			if outTok, ok := stats["output_tokens"].(float64); ok {
				msg.OutputTokens = int(outTok)
			}
		}
		return true

	case "error":
		if m := stringField(ev, "message"); m != "" {
			msg.Error = m
		}
		return true
	}
	return true
}

func stringField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func extractContentText(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case []any:
		var parts []string
		for _, item := range val {
			if m, ok := item.(map[string]any); ok {
				if t := stringField(m, "text"); t != "" {
					parts = append(parts, t)
				}
			} else if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		raw, err := json.Marshal(val)
		if err == nil {
			return string(raw)
		}
	}
	return ""
}

func summarizeToolInput(name string, input map[string]any) (summary string, filePath string) {
	if len(input) == 0 {
		return "", ""
	}
	for _, key := range []string{"file_path", "path", "file", "target_file"} {
		if fp := stringField(input, key); fp != "" {
			filePath = fp
			break
		}
	}
	if cmd := stringField(input, "command"); cmd != "" {
		return truncateText(cmd, 180), filePath
	}
	if pat := stringField(input, "pattern"); pat != "" {
		if filePath != "" {
			return truncateText(pat+" in "+filePath, 180), filePath
		}
		return truncateText(pat, 180), filePath
	}
	if q := stringField(input, "query"); q != "" {
		return truncateText(q, 180), filePath
	}
	if filePath != "" {
		return filePath, filePath
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", filePath
	}
	return truncateText(string(raw), 160), filePath
}

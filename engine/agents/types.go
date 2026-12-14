// Package agents provides Mach's L4 headless AI coding-agent discovery,
// provider registry, streaming subprocess runtime, protocol parsers, and
// thread state management.
//
// Layer: L4 (pure Go, CGO_ENABLED=0, zero internal Mach dependencies).
package agents

import "errors"

var (
	ErrUnknownProvider = errors.New("agents: unknown provider id")
	ErrUnknownThread   = errors.New("agents: unknown thread id")
	ErrThreadRunning   = errors.New("agents: thread already has an active run")
	ErrInvalidInput    = errors.New("agents: invalid input")
)

// Protocol constants describing how an agent CLI streams responses on stdout.
const (
	ProtocolClaudeStreamJSON      = "claude-stream-json"
	ProtocolCodexJSONL            = "codex-jsonl"
	ProtocolGeminiStreamJSON      = "gemini-stream-json"
	ProtocolAntigravityStreamJSON = "antigravity-stream-json"
	ProtocolPlain                 = "plain"
)

// Permission / approval mode constants mapped to provider-specific CLI flags.
const (
	PermissionDefault  = "default"
	PermissionAutoEdit = "auto-edit"
	PermissionFullAuto = "full-auto"
)

// ModelOption describes an available model for an agent provider, including
// human-readable display metadata, catalog section ("main" or "overflow"),
// and supported reasoning/effort levels.
type ModelOption struct {
	ID            string   `json:"id"`
	Name          string   `json:"name,omitempty"`
	Description   string   `json:"description,omitempty"`
	Section       string   `json:"section,omitempty"` // "main" (default) | "overflow"
	EffortLevels  []string `json:"effortLevels,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
}

// ProviderTemplate defines a well-known coding agent CLI that Mach can
// auto-discover and add in one click (similar to T3 Code).
type ProviderTemplate struct {
	Kind            string        `json:"kind"`
	Name            string        `json:"name"`
	Description     string        `json:"description"`
	BinaryNames     []string      `json:"binaryNames"`
	Protocol        string        `json:"protocol"`
	DefaultModel    string        `json:"defaultModel,omitempty"`
	SuggestedModels []string      `json:"suggestedModels,omitempty"`
	InstallHint     string        `json:"installHint"`
	DocsURL         string        `json:"docsUrl,omitempty"`
}

// DetectedAgent summarizes local availability of one well-known agent CLI.
type DetectedAgent struct {
	Kind            string        `json:"kind"`
	Name            string        `json:"name"`
	Description     string        `json:"description"`
	Installed       bool          `json:"installed"`
	BinaryPath      string        `json:"binaryPath,omitempty"`
	Version         string        `json:"version,omitempty"`
	Source          string        `json:"source"` // "path" | "local-bin" | "configured" | "missing"
	Protocol        string        `json:"protocol"`
	DefaultModel    string        `json:"defaultModel,omitempty"`
	SuggestedModels []string      `json:"suggestedModels,omitempty"`
	ModelOptions    []ModelOption `json:"modelOptions,omitempty"`
	InstallHint     string        `json:"installHint"`
	Configured      bool          `json:"configured"`
	ProviderID      string        `json:"providerId,omitempty"`
	StatusNote      string        `json:"statusNote,omitempty"`
}

// ProviderConfig is a user-configured agent entry persisted in `~/.mach/agents.json`.
type ProviderConfig struct {
	ID             string            `json:"id"`
	Kind           string            `json:"kind"` // "claude" | "codex" | "gemini" | "antigravity" | "grok" | "copilot" | "opencode" | "aider" | "custom"
	Name           string            `json:"name"`
	Description    string            `json:"description,omitempty"`
	BinaryPath     string            `json:"binaryPath,omitempty"` // explicit override or resolved path
	DefaultModel   string            `json:"defaultModel,omitempty"`
	DefaultEffort  string            `json:"defaultEffort,omitempty"`
	Models         []string          `json:"models,omitempty"`
	PermissionMode string            `json:"permissionMode,omitempty"` // "default" | "auto-edit" | "full-auto"
	Protocol       string            `json:"protocol,omitempty"`
	ExtraArgs      []string          `json:"extraArgs,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	Enabled        bool              `json:"enabled"`
	BuiltIn        bool              `json:"builtIn,omitempty"`

	// Live status fields populated on read (never treated as authoritative on disk).
	Installed    bool          `json:"installed"`
	ResolvedBin  string        `json:"resolvedBin,omitempty"`
	Version      string        `json:"version,omitempty"`
	InstallHint  string        `json:"installHint,omitempty"`
	ModelOptions []ModelOption `json:"modelOptions,omitempty"`
}

// Attachment represents a workspace file (or line range) attached to a user prompt.
type Attachment struct {
	Path      string `json:"path"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
	Excerpt   string `json:"excerpt,omitempty"`
}

// ToolCall tracks one structured tool invocation emitted by an agent turn.
type ToolCall struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	InputSummary string `json:"inputSummary,omitempty"`
	Output       string `json:"output,omitempty"`
	Status       string `json:"status"` // "running" | "completed" | "error"
	FilePath     string `json:"filePath,omitempty"`
}

// Message is one user, assistant, or system turn in an Agent conversation thread.
type Message struct {
	ID           string       `json:"id"`
	Role         string       `json:"role"` // "user" | "assistant" | "system"
	Content      string       `json:"content"`
	Thinking     string       `json:"thinking,omitempty"`
	ToolCalls    []ToolCall   `json:"toolCalls,omitempty"`
	Attachments  []Attachment `json:"attachments,omitempty"`
	Status       string       `json:"status"` // "streaming" | "completed" | "error" | "stopped"
	Error        string       `json:"error,omitempty"`
	ProviderID   string       `json:"providerId,omitempty"`
	ProviderName string       `json:"providerName,omitempty"`
	Model        string       `json:"model,omitempty"`
	Effort       string       `json:"effort,omitempty"`
	DurationMs   int64        `json:"durationMs,omitempty"`
	CostUSD      float64      `json:"costUsd,omitempty"`
	InputTokens  int          `json:"inputTokens,omitempty"`
	OutputTokens int          `json:"outputTokens,omitempty"`
	CreatedAt    string       `json:"createdAt"`
}

// Thread holds one persistent workspace conversation with an AI coding agent.
type Thread struct {
	ID                string    `json:"id"`
	Title             string    `json:"title"`
	ProviderID        string    `json:"providerId"`
	Model             string    `json:"model,omitempty"`
	Effort            string    `json:"effort,omitempty"`
	PermissionMode    string    `json:"permissionMode,omitempty"`
	ExternalSessionID string    `json:"externalSessionId,omitempty"`
	WorkingDir        string    `json:"workingDir,omitempty"`
	Messages          []Message `json:"messages"`
	Running           bool      `json:"running"`
	ActiveRunID       string    `json:"activeRunId,omitempty"`
	CreatedAt         string    `json:"createdAt"`
	UpdatedAt         string    `json:"updatedAt"`
}

// ThreadSummary is a lightweight entry returned by `agent.listThreads`.
type ThreadSummary struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	ProviderID   string `json:"providerId"`
	Model        string `json:"model,omitempty"`
	Effort       string `json:"effort,omitempty"`
	MessageCount int    `json:"messageCount"`
	LastPreview  string `json:"lastPreview,omitempty"`
	Running      bool   `json:"running"`
	UpdatedAt    string `json:"updatedAt"`
}

// PermissionRequest exists only for a live run and is never saved in thread history.
type PermissionRequest struct {
	ID           string `json:"id"`
	Details      string `json:"details"`
	CanAllowOnce bool   `json:"canAllowOnce"`
}

// PollSnapshot is returned by `agent.poll` while streaming or inspecting a thread.
type PollSnapshot struct {
	Thread     Thread             `json:"thread"`
	Running    bool               `json:"running"`
	RunID      string             `json:"runId,omitempty"`
	Permission *PermissionRequest `json:"permission,omitempty"`
}

// BuiltInTemplates returns Mach's catalog of well-known CLI coding agents.
func BuiltInTemplates() []ProviderTemplate {
	return []ProviderTemplate{
		{
			Kind:            "claude",
			Name:            "Claude Code",
			Description:     "Anthropic's Claude Code CLI with streaming JSON, tools, and session resume",
			BinaryNames:     []string{"claude"},
			Protocol:        ProtocolClaudeStreamJSON,
			DefaultModel:    "sonnet",
			SuggestedModels: []string{"sonnet", "opus", "haiku"},
			InstallHint:     "npm install -g @anthropic-ai/claude-code",
			DocsURL:         "https://docs.anthropic.com/en/docs/claude-code",
		},
		{
			Kind:            "codex",
			Name:            "Codex",
			Description:     "OpenAI Codex CLI (`codex exec --json`) with reasoning traces and session resume",
			BinaryNames:     []string{"codex"},
			Protocol:        ProtocolCodexJSONL,
			DefaultModel:    "",
			SuggestedModels: []string{"gpt-5.4", "gpt-5.3-codex", "o3"},
			InstallHint:     "npm install -g @openai/codex",
			DocsURL:         "https://github.com/openai/codex",
		},
		{
			Kind:            "gemini",
			Name:            "Gemini CLI",
			Description:     "Google Gemini CLI with streaming JSON, tool execution, and session resume",
			BinaryNames:     []string{"gemini"},
			Protocol:        ProtocolGeminiStreamJSON,
			DefaultModel:    "",
			SuggestedModels: []string{"gemini-2.5-pro", "gemini-2.5-flash"},
			InstallHint:     "npm install -g @google/gemini-cli",
			DocsURL:         "https://github.com/google-gemini/gemini-cli",
		},
		{
			Kind:            "antigravity",
			Name:            "Antigravity",
			Description:     "Google Antigravity CLI (agy) with streaming replies, tool calls, and conversation resume",
			BinaryNames:     []string{"agy"},
			Protocol:        ProtocolAntigravityStreamJSON,
			SuggestedModels: []string{"gemini-4-neon-high", "gemini-4-carbon-medium", "gemini-4-hydrogen-high", "claude-sonnet-5-5-medium", "claude-opus-5-5-medium"},
			InstallHint:     "curl -fsSL https://antigravity.google/cli/install.sh | bash",
			DocsURL:         "https://antigravity.google/docs/cli/headless/",
		},
		{
			Kind:            "grok",
			Name:            "Grok",
			Description:     "xAI Grok CLI with streaming JSON and workspace tool execution",
			BinaryNames:     []string{"grok"},
			Protocol:        ProtocolClaudeStreamJSON,
			DefaultModel:    "",
			SuggestedModels: []string{"grok-4", "grok-3"},
			InstallHint:     "curl -fsSL https://grok.x.ai/install.sh | sh",
			DocsURL:         "https://x.ai",
		},
		{
			Kind:            "copilot",
			Name:            "GitHub Copilot CLI",
			Description:     "GitHub Copilot agentic CLI",
			BinaryNames:     []string{"copilot"},
			Protocol:        ProtocolPlain,
			DefaultModel:    "",
			SuggestedModels: []string{"claude-sonnet-4.5", "gpt-5"},
			InstallHint:     "npm install -g @github/copilot",
			DocsURL:         "https://docs.github.com/en/copilot",
		},
		{
			Kind:            "opencode",
			Name:            "OpenCode",
			Description:     "Open-source multi-provider coding agent CLI",
			BinaryNames:     []string{"opencode"},
			Protocol:        ProtocolPlain,
			DefaultModel:    "",
			SuggestedModels: []string{},
			InstallHint:     "curl -fsSL https://opencode.ai/install | bash",
			DocsURL:         "https://opencode.ai",
		},
		{
			Kind:            "aider",
			Name:            "Aider",
			Description:     "AI pair programming in your git repository",
			BinaryNames:     []string{"aider"},
			Protocol:        ProtocolPlain,
			DefaultModel:    "",
			SuggestedModels: []string{"sonnet", "gpt-4o", "deepseek"},
			InstallHint:     "pip install aider-chat",
			DocsURL:         "https://aider.chat",
		},
	}
}

// TemplateByKind returns the built-in template matching kind, if any.
func TemplateByKind(kind string) (ProviderTemplate, bool) {
	for _, tpl := range BuiltInTemplates() {
		if tpl.Kind == kind {
			return tpl, true
		}
	}
	return ProviderTemplate{}, false
}

// IsValidProtocol checks whether proto is a supported agent stream protocol.
func IsValidProtocol(proto string) bool {
	switch proto {
	case "", ProtocolClaudeStreamJSON, ProtocolCodexJSONL, ProtocolGeminiStreamJSON, ProtocolAntigravityStreamJSON, ProtocolPlain:
		return true
	default:
		return false
	}
}

// NormalizePermissionMode clamps unknown values to PermissionDefault.
func NormalizePermissionMode(mode string) string {
	switch mode {
	case PermissionAutoEdit, PermissionFullAuto, PermissionDefault:
		return mode
	default:
		return PermissionDefault
	}
}

// NormalizeEffort sanitizes a reasoning/effort level string, rejecting control
// characters or whitespace and returning a lowercase token (or "" if empty/invalid).
func NormalizeEffort(effort string) string {
	var b []byte
	for i := 0; i < len(effort); i++ {
		c := effort[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			if len(b) == 0 {
				continue
			}
			// Reject internal whitespace; allow trailing whitespace.
			rest := effort[i:]
			allSpace := true
			for j := 0; j < len(rest); j++ {
				if rest[j] != ' ' && rest[j] != '\t' && rest[j] != '\r' && rest[j] != '\n' {
					allSpace = false
					break
				}
			}
			if allSpace {
				break
			}
			return ""
		}
		if c >= 'A' && c <= 'Z' {
			c = c - 'A' + 'a'
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b = append(b, c)
			if len(b) > 32 {
				return ""
			}
			continue
		}
		return ""
	}
	return string(b)
}

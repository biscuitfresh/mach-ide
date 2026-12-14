package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mach.dev/engine/agents"
)

func mapAgentErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, agents.ErrInvalidInput) ||
		errors.Is(err, agents.ErrUnknownProvider) ||
		errors.Is(err, agents.ErrUnknownThread) ||
		errors.Is(err, agents.ErrThreadRunning) {
		return fmt.Errorf("%w: %v", ErrInvalidParams, err)
	}
	return err
}

func registerAgentCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "agent.discover",
		Summary:     "Scan local PATH and user bin directories for installed AI coding agent CLIs (Claude, Codex, Gemini, Antigravity (agy), Grok, Copilot, OpenCode, Aider)",
		ParamSchema: `{"refresh": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Refresh bool `json:"refresh"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			detected := s.agentMgr.Discover(ctx, p.Refresh)
			providers := s.agentMgr.ListProviders(ctx)
			installedCount := 0
			for _, d := range detected {
				if d.Installed {
					installedCount++
				}
			}
			return map[string]any{
				"detected":       detected,
				"installedCount": installedCount,
				"providers":      providers,
				"providerCount":  len(providers),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.listProviders",
		Summary:     "List configured AI coding agents enriched with live local binary availability",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			providers := s.agentMgr.ListProviders(ctx)
			if providers == nil {
				providers = []agents.ProviderConfig{}
			}
			return map[string]any{
				"providers": providers,
				"count":     len(providers),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.upsertProvider",
		Summary:     "Add or update a built-in or custom CLI AI coding agent provider in ~/.mach/agents.json",
		ParamSchema: `{"id": "optional string", "kind": "claude|codex|gemini|antigravity|agy|grok|copilot|opencode|aider|custom", "name": "optional string", "binaryPath": "optional string", "defaultModel": "optional string", "defaultEffort": "optional string", "models": "optional []string", "permissionMode": "optional default|auto-edit|full-auto", "protocol": "optional claude-stream-json|codex-jsonl|gemini-stream-json|antigravity-stream-json|plain", "extraArgs": "optional []string", "env": "optional map[string]string", "enabled": "optional bool", "description": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ID             string            `json:"id"`
				Kind           string            `json:"kind"`
				Name           string            `json:"name"`
				Description    string            `json:"description"`
				BinaryPath     string            `json:"binaryPath"`
				DefaultModel   string            `json:"defaultModel"`
				DefaultEffort  string            `json:"defaultEffort"`
				Models         []string          `json:"models"`
				PermissionMode string            `json:"permissionMode"`
				Protocol       string            `json:"protocol"`
				ExtraArgs      []string          `json:"extraArgs"`
				Env            map[string]string `json:"env"`
				Enabled        *bool             `json:"enabled"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Kind) == "" && strings.TrimSpace(p.ID) == "" && strings.TrimSpace(p.Name) == "" {
				return nil, fmt.Errorf("%w: kind or name is required", ErrInvalidParams)
			}
			enabled := true
			if p.Enabled != nil {
				enabled = *p.Enabled
			}
			saved, err := s.agentMgr.UpsertProvider(agents.ProviderConfig{
				ID:             p.ID,
				Kind:           p.Kind,
				Name:           p.Name,
				Description:    p.Description,
				BinaryPath:     p.BinaryPath,
				DefaultModel:   p.DefaultModel,
				DefaultEffort:  p.DefaultEffort,
				Models:         p.Models,
				PermissionMode: p.PermissionMode,
				Protocol:       p.Protocol,
				ExtraArgs:      p.ExtraArgs,
				Env:            p.Env,
				Enabled:        enabled,
			})
			if err != nil {
				return nil, mapAgentErr(err)
			}
			return map[string]any{
				"provider": saved,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.removeProvider",
		Summary:     "Remove a configured AI coding agent provider by ID",
		ParamSchema: `{"id": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ID string `json:"id"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if err := s.agentMgr.RemoveProvider(p.ID); err != nil {
				return nil, mapAgentErr(err)
			}
			return map[string]any{
				"id":      strings.TrimSpace(p.ID),
				"removed": true,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.listThreads",
		Summary:     "List AI agent conversation threads for the active workspace",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			threads := s.agentMgr.ListThreads()
			if threads == nil {
				threads = []agents.ThreadSummary{}
			}
			return map[string]any{
				"threads": threads,
				"count":   len(threads),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.createThread",
		Summary:     "Create a new AI agent conversation thread in the active workspace",
		ParamSchema: `{"title": "optional string", "providerId": "optional string", "model": "optional string", "effort": "optional string", "permissionMode": "optional default|auto-edit|full-auto"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Title          string `json:"title"`
				ProviderID     string `json:"providerId"`
				Model          string `json:"model"`
				Effort         string `json:"effort"`
				PermissionMode string `json:"permissionMode"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			wsRoot := s.workspace.RootDir
			s.mu.RUnlock()
			th, err := s.agentMgr.CreateThread(p.Title, p.ProviderID, p.Model, p.Effort, p.PermissionMode, wsRoot)
			if err != nil {
				return nil, mapAgentErr(err)
			}
			return map[string]any{
				"thread": th,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.getThread",
		Summary:     "Retrieve a full AI agent conversation thread including messages, thinking traces, and tool calls",
		ParamSchema: `{"threadId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID string `json:"threadId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			th, err := s.agentMgr.GetThread(p.ThreadID)
			if err != nil {
				return nil, mapAgentErr(err)
			}
			return map[string]any{
				"thread": th,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.updateThread",
		Summary:     "Update an AI agent thread's title, provider, model, effort, or permission mode",
		ParamSchema: `{"threadId": "string", "title": "optional string", "providerId": "optional string", "model": "optional string", "effort": "optional string", "permissionMode": "optional default|auto-edit|full-auto"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID       string  `json:"threadId"`
				Title          *string `json:"title"`
				ProviderID     *string `json:"providerId"`
				Model          *string `json:"model"`
				Effort         *string `json:"effort"`
				PermissionMode *string `json:"permissionMode"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			th, err := s.agentMgr.UpdateThread(p.ThreadID, p.Title, p.ProviderID, p.Model, p.Effort, p.PermissionMode)
			if err != nil {
				return nil, mapAgentErr(err)
			}
			return map[string]any{
				"thread": th,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.deleteThread",
		Summary:     "Stop and delete an AI agent conversation thread from the workspace",
		ParamSchema: `{"threadId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID string `json:"threadId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if err := s.agentMgr.DeleteThread(p.ThreadID); err != nil {
				return nil, mapAgentErr(err)
			}
			return map[string]any{
				"threadId": strings.TrimSpace(p.ThreadID),
				"deleted":  true,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.send",
		Summary:     "Send a prompt (with optional file attachments) to an AI coding agent and start streaming its reply",
		ParamSchema: `{"threadId": "optional string", "providerId": "optional string", "model": "optional string", "effort": "optional string", "permissionMode": "optional default|auto-edit|full-auto", "interactivePermissions": "optional bool", "prompt": "string", "attachments": "optional [{path, startLine, endLine, excerpt}]"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID               string              `json:"threadId"`
				ProviderID             string              `json:"providerId"`
				Model                  string              `json:"model"`
				Effort                 string              `json:"effort"`
				PermissionMode         string              `json:"permissionMode"`
				Prompt                 string              `json:"prompt"`
				InteractivePermissions bool                `json:"interactivePermissions"`
				Attachments            []agents.Attachment `json:"attachments"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if len(p.Attachments) > 32 {
				return nil, fmt.Errorf("%w: attachments exceeds maximum of 32", ErrInvalidParams)
			}
			for _, att := range p.Attachments {
				if strings.ContainsRune(att.Path, '\x00') || strings.ContainsRune(att.Excerpt, '\x00') {
					return nil, fmt.Errorf("%w: attachment contains NUL byte", ErrInvalidParams)
				}
			}
			s.mu.RLock()
			wsRoot := s.workspace.RootDir
			s.mu.RUnlock()

			snap, err := s.agentMgr.Send(agents.SendRequest{
				ThreadID:               p.ThreadID,
				ProviderID:             p.ProviderID,
				Model:                  p.Model,
				Effort:                 p.Effort,
				PermissionMode:         p.PermissionMode,
				Prompt:                 p.Prompt,
				InteractivePermissions: p.InteractivePermissions,
				Attachments:            p.Attachments,
				WorkingDir:             wsRoot,
			})
			if err != nil {
				return nil, mapAgentErr(err)
			}
			return snap, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.poll",
		Summary:     "Poll a live streaming AI agent thread for updated markdown output, thinking trace, and tool calls",
		ParamSchema: `{"threadId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID string `json:"threadId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			snap, err := s.agentMgr.Poll(p.ThreadID)
			if err != nil {
				return nil, mapAgentErr(err)
			}
			return snap, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.respondPermission",
		Summary:     "Allow once or deny a pending agent tool request returned by agent.poll",
		ParamSchema: `{"threadId":"string","runId":"string","requestId":"string","decision":"allow-once|deny"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID  string `json:"threadId"`
				RunID     string `json:"runId"`
				RequestID string `json:"requestId"`
				Decision  string `json:"decision"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if err := s.agentMgr.RespondPermission(p.ThreadID, p.RunID, p.RequestID, p.Decision); err != nil {
				return nil, mapAgentErr(err)
			}
			return map[string]any{"decision": p.Decision}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "agent.stop",
		Summary:     "Cancel an active streaming AI agent turn",
		ParamSchema: `{"threadId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ThreadID string `json:"threadId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if err := s.agentMgr.Stop(p.ThreadID); err != nil {
				return nil, mapAgentErr(err)
			}
			th, _ := s.agentMgr.GetThread(p.ThreadID)
			return map[string]any{
				"threadId": strings.TrimSpace(p.ThreadID),
				"stopped":  true,
				"thread":   th,
			}, nil
		},
	})
}

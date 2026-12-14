package agents

import (
	"context"
	"strings"
	"testing"
)

func TestParseClaudeModelCatalog(t *testing.T) {
	raw := []byte(`{
		"version": 2,
		"catalog": {
			"surface": "cc",
			"config": {
				"id": "cc",
				"models": [
					{
						"id": "claude-opus-5-5",
						"name": "Opus 5.5",
						"description": "For complex work",
						"section": "main",
						"runtime": {
							"effort_levels": ["low", "medium", "high", "xhigh", "max"],
							"default_effort": "medium"
						}
					},
					{
						"id": "claude-sonnet-4-6",
						"name": "Sonnet 4.6",
						"section": "overflow",
						"thinking": {
							"effort_options": [{"id": "low"}, {"id": "high"}]
						}
					}
				]
			}
		}
	}`)

	opts := ParseClaudeModelCatalog(raw)
	if len(opts) != 2 {
		t.Fatalf("expected 2 models, got %d", len(opts))
	}
	if opts[0].ID != "claude-opus-5-5" || opts[0].Name != "Opus 5.5" || opts[0].Section != "main" {
		t.Fatalf("unexpected first model: %+v", opts[0])
	}
	if opts[0].DefaultEffort != "medium" || len(opts[0].EffortLevels) != 5 {
		t.Fatalf("unexpected effort metadata: %+v", opts[0])
	}
	if opts[1].ID != "claude-sonnet-4-6" || opts[1].Section != "overflow" || len(opts[1].EffortLevels) != 2 {
		t.Fatalf("unexpected overflow model: %+v", opts[1])
	}
	if ParseClaudeModelCatalog([]byte(`not json`)) != nil {
		t.Fatalf("expected nil on malformed JSON")
	}
}

func TestParseCodexModelsCache(t *testing.T) {
	raw := []byte(`{
		"models": [
			{"slug": "hidden-model", "display_name": "Hidden", "visibility": "hide", "priority": 1},
			{"slug": "m2", "display_name": "Model 2", "visibility": "list", "priority": 2, "default_reasoning_level": "medium", "supported_reasoning_levels": [{"effort": "low"}, {"effort": "medium"}, {"effort": "high"}]},
			{"slug": "m1", "display_name": "Model 1", "visibility": "list", "priority": 1},
			{"slug": "m3", "display_name": "Model 3", "visibility": "list", "priority": 3},
			{"slug": "m4", "display_name": "Model 4", "visibility": "list", "priority": 4},
			{"slug": "m5", "display_name": "Model 5", "visibility": "list", "priority": 5},
			{"slug": "m6", "display_name": "Model 6", "visibility": "list", "priority": 6}
		]
	}`)

	opts := ParseCodexModelsCache(raw)
	if len(opts) != 6 {
		t.Fatalf("expected 6 visible models, got %d", len(opts))
	}
	if opts[0].ID != "m1" || opts[0].Section != "main" {
		t.Fatalf("expected m1 first in main section, got %+v", opts[0])
	}
	if opts[1].ID != "m2" || opts[1].DefaultEffort != "medium" || len(opts[1].EffortLevels) != 3 {
		t.Fatalf("unexpected m2 effort metadata: %+v", opts[1])
	}
	if opts[5].ID != "m6" || opts[5].Section != "overflow" {
		t.Fatalf("expected 6th model in overflow section, got %+v", opts[5])
	}
}

func TestParseAgyAndGrokModelsOutput(t *testing.T) {
	agyOut := "Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\nclaude-opus-5-5-medium\tClaude Opus 5.5 (Medium)\n"
	agyOpts := ParseAgyModelsOutput(agyOut)
	if len(agyOpts) != 2 || agyOpts[0].ID != "gemini-4-neon-high" || agyOpts[0].Name != "Gemini 4 Neon (High)" {
		t.Fatalf("unexpected agy models: %+v", agyOpts)
	}

	grokOut := "You are logged in.\n\nDefault model: grok-4.7\n\nAvailable models:\n  * grok-4.7 (default)\n  - grok-4.6\n"
	grokOpts := ParseGrokModelsOutput(grokOut)
	if len(grokOpts) != 2 || grokOpts[0].ID != "grok-4.7" || grokOpts[1].ID != "grok-4.6" {
		t.Fatalf("unexpected grok models: %+v", grokOpts)
	}
}

func TestBuildInvocationWithEffort(t *testing.T) {
	claudeInv := BuildInvocationWithEffort(
		ProviderConfig{Kind: "claude"},
		"/bin/claude",
		"hi",
		"claude-opus-5-5",
		"xhigh",
		PermissionDefault,
		"",
		"/repo",
	)
	joined := strings.Join(claudeInv.Args, " ")
	if !strings.Contains(joined, "--model claude-opus-5-5") || !strings.Contains(joined, "--effort xhigh") {
		t.Fatalf("unexpected claude args: %v", claudeInv.Args)
	}

	codexInv := BuildInvocationWithEffort(
		ProviderConfig{Kind: "codex"},
		"/bin/codex",
		"hi",
		"gpt-6.3-astra",
		"high",
		PermissionDefault,
		"",
		"/repo",
	)
	joinedCodex := strings.Join(codexInv.Args, " ")
	if !strings.Contains(joinedCodex, "-c model_reasoning_effort=high") {
		t.Fatalf("unexpected codex args: %v", codexInv.Args)
	}

	codexResume := BuildInvocationWithEffort(
		ProviderConfig{Kind: "codex"},
		"/bin/codex",
		"next",
		"gpt-6.3-astra",
		"max",
		PermissionDefault,
		"sess-1",
		"/repo",
	)
	if !strings.Contains(strings.Join(codexResume.Args, " "), "-c model_reasoning_effort=max") {
		t.Fatalf("unexpected codex resume args: %v", codexResume.Args)
	}

	grokInv := BuildInvocationWithEffort(
		ProviderConfig{Kind: "grok"},
		"/bin/grok",
		"hi",
		"grok-4.7",
		"high",
		PermissionDefault,
		"",
		"/repo",
	)
	if !strings.Contains(strings.Join(grokInv.Args, " "), "--reasoning-effort high") {
		t.Fatalf("unexpected grok args: %v", grokInv.Args)
	}

	agyInv := BuildInvocationWithEffort(
		ProviderConfig{Kind: "antigravity"},
		"/bin/agy",
		"hi",
		"gemini-4-neon-high",
		"high",
		PermissionDefault,
		"",
		"/repo",
	)
	if !strings.Contains(strings.Join(agyInv.Args, " "), "--effort high") {
		t.Fatalf("unexpected agy args: %v", agyInv.Args)
	}
}

func TestNormalizeEffort(t *testing.T) {
	if got := NormalizeEffort("  XHigh \n"); got != "xhigh" {
		t.Fatalf("expected xhigh, got %q", got)
	}
	if got := NormalizeEffort("bad effort"); got != "" {
		t.Fatalf("expected empty for space-separated effort, got %q", got)
	}
	if got := NormalizeEffort("high\x00"); got != "" {
		t.Fatalf("expected empty for NUL byte, got %q", got)
	}
}

func TestManagerEnrichesProvidersWithLiveModels(t *testing.T) {
	mgr := NewManager(ManagerOptions{
		LookPath: func(bin string) (string, string, bool) {
			if bin == "claude" {
				return "/usr/local/bin/claude", "path", true
			}
			return "", "missing", false
		},
		ProbeVersion: func(ctx context.Context, bin string) (string, bool, string) {
			return "2.1.346 (Claude Code)", true, ""
		},
		ProbeModels: func(ctx context.Context, kind, bin string) []ModelOption {
			if kind == "claude" {
				return []ModelOption{
					{ID: "claude-opus-5-5", Name: "Opus 5.5", Section: "main", EffortLevels: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
					{ID: "claude-sonnet-4-6", Name: "Sonnet 4.6", Section: "overflow"},
				}
			}
			return nil
		},
	})

	providers := mgr.ListProviders(context.Background())
	if len(providers) != 1 || providers[0].Kind != "claude" {
		t.Fatalf("expected 1 auto-seeded claude provider, got %+v", providers)
	}
	if len(providers[0].ModelOptions) != 2 || providers[0].ModelOptions[0].Name != "Opus 5.5" {
		t.Fatalf("expected live ModelOptions on provider, got %+v", providers[0].ModelOptions)
	}
	if providers[0].DefaultModel != "" {
		t.Fatalf("expected defaultModel cleared when stale alias not in live catalog, got %q", providers[0].DefaultModel)
	}
}

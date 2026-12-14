package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ProbeModelsFunc discovers live available models (with display names, sections,
// and supported effort levels) for a given provider kind and resolved binary path.
type ProbeModelsFunc func(ctx context.Context, kind string, binaryPath string) []ModelOption

// DefaultProbeModels probes live model metadata for supported coding agent CLIs.
// For Claude and Codex it reads their local CLI model caches directly (no subprocess).
// For Antigravity (agy) and Grok it runs `<binary> models` with a short timeout.
func DefaultProbeModels(ctx context.Context, kind string, binaryPath string) []ModelOption {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "claude":
		return probeClaudeModelCatalog()
	case "codex":
		return probeCodexModelsCache()
	case "antigravity":
		return probeAgyModels(ctx, binaryPath)
	case "grok":
		return probeGrokModels(ctx, binaryPath)
	default:
		return nil
	}
}

// FallbackModelOptions converts a flat list of model IDs into basic ModelOptions.
func FallbackModelOptions(ids []string) []ModelOption {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]ModelOption, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, ModelOption{
			ID:      id,
			Name:    id,
			Section: "main",
		})
	}
	return out
}

// CloneModelOptions returns a deep copy of a ModelOption slice.
func CloneModelOptions(src []ModelOption) []ModelOption {
	if len(src) == 0 {
		return nil
	}
	out := make([]ModelOption, len(src))
	for i, opt := range src {
		cp := opt
		if len(opt.EffortLevels) > 0 {
			cp.EffortLevels = append([]string(nil), opt.EffortLevels...)
		}
		out[i] = cp
	}
	return out
}

// ModelIDsFromOptions extracts the ordered list of model IDs from options.
func ModelIDsFromOptions(opts []ModelOption) []string {
	if len(opts) == 0 {
		return nil
	}
	out := make([]string, 0, len(opts))
	for _, opt := range opts {
		if id := strings.TrimSpace(opt.ID); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func probeClaudeModelCatalog() []ModelOption {
	base := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return nil
		}
		base = filepath.Join(home, ".claude")
	}
	dir := filepath.Join(base, "cache", "model-catalog")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	type candidate struct {
		path    string
		modTime time.Time
	}
	var cands []candidate
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") ||
			strings.HasSuffix(name, ".badges.json") ||
			name == "published-floor.json" {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() == 0 || info.Size() > 2*1024*1024 {
			continue
		}
		cands = append(cands, candidate{
			path:    filepath.Join(dir, name),
			modTime: info.ModTime(),
		})
	}
	sort.Slice(cands, func(i, j int) bool {
		return cands[i].modTime.After(cands[j].modTime)
	})
	for _, c := range cands {
		data, err := os.ReadFile(c.path)
		if err != nil {
			continue
		}
		if opts := ParseClaudeModelCatalog(data); len(opts) > 0 {
			return opts
		}
	}
	return nil
}

// ParseClaudeModelCatalog extracts ModelOptions from Claude Code's cached
// model-catalog JSON (`~/.claude/cache/model-catalog/*-cc.json`).
func ParseClaudeModelCatalog(data []byte) []ModelOption {
	var doc struct {
		Catalog struct {
			Config struct {
				Models []struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					Description string `json:"description"`
					Section     string `json:"section"`
					Thinking    struct {
						EffortOptions []struct {
							ID string `json:"id"`
						} `json:"effort_options"`
					} `json:"thinking"`
					Runtime struct {
						EffortLevels  []string `json:"effort_levels"`
						DefaultEffort string   `json:"default_effort"`
					} `json:"runtime"`
				} `json:"models"`
			} `json:"config"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	seen := make(map[string]struct{}, len(doc.Catalog.Config.Models))
	out := make([]ModelOption, 0, len(doc.Catalog.Config.Models))
	for _, m := range doc.Catalog.Config.Models {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = id
		}
		section := strings.ToLower(strings.TrimSpace(m.Section))
		if section != "overflow" {
			section = "main"
		}
		efforts := normalizeEffortList(m.Runtime.EffortLevels)
		if len(efforts) == 0 && len(m.Thinking.EffortOptions) > 0 {
			raw := make([]string, 0, len(m.Thinking.EffortOptions))
			for _, eo := range m.Thinking.EffortOptions {
				raw = append(raw, eo.ID)
			}
			efforts = normalizeEffortList(raw)
		}
		out = append(out, ModelOption{
			ID:            id,
			Name:          name,
			Description:   strings.TrimSpace(m.Description),
			Section:       section,
			EffortLevels:  efforts,
			DefaultEffort: NormalizeEffort(m.Runtime.DefaultEffort),
		})
	}
	return out
}

func probeCodexModelsCache() []ModelOption {
	base := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return nil
		}
		base = filepath.Join(home, ".codex")
	}
	path := filepath.Join(base, "models_cache.json")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 4*1024*1024 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return ParseCodexModelsCache(data)
}

// ParseCodexModelsCache extracts visible ModelOptions from Codex CLI's
// `~/.codex/models_cache.json`.
func ParseCodexModelsCache(data []byte) []ModelOption {
	var doc struct {
		Models []struct {
			Slug                     string `json:"slug"`
			DisplayName              string `json:"display_name"`
			Description              string `json:"description"`
			Visibility               string `json:"visibility"`
			Priority                 int    `json:"priority"`
			DefaultReasoningLevel    string `json:"default_reasoning_level"`
			SupportedReasoningLevels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}

	type entry struct {
		opt      ModelOption
		priority int
		index    int
	}
	seen := make(map[string]struct{}, len(doc.Models))
	var items []entry
	for idx, m := range doc.Models {
		if strings.EqualFold(strings.TrimSpace(m.Visibility), "hide") {
			continue
		}
		id := strings.TrimSpace(m.Slug)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		name := strings.TrimSpace(m.DisplayName)
		if name == "" {
			name = id
		}
		rawEfforts := make([]string, 0, len(m.SupportedReasoningLevels))
		for _, lvl := range m.SupportedReasoningLevels {
			rawEfforts = append(rawEfforts, lvl.Effort)
		}
		items = append(items, entry{
			opt: ModelOption{
				ID:            id,
				Name:          name,
				Description:   strings.TrimSpace(m.Description),
				EffortLevels:  normalizeEffortList(rawEfforts),
				DefaultEffort: NormalizeEffort(m.DefaultReasoningLevel),
			},
			priority: m.Priority,
			index:    idx,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].priority != items[j].priority {
			return items[i].priority < items[j].priority
		}
		return items[i].index < items[j].index
	})

	const maxMainCodexModels = 5
	out := make([]ModelOption, 0, len(items))
	for i, item := range items {
		if i < maxMainCodexModels {
			item.opt.Section = "main"
		} else {
			item.opt.Section = "overflow"
		}
		out = append(out, item.opt)
	}
	return out
}

func probeAgyModels(ctx context.Context, binaryPath string) []ModelOption {
	bin := strings.TrimSpace(binaryPath)
	if bin == "" {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, bin, "models")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return ParseAgyModelsOutput(string(out))
}

// ParseAgyModelsOutput parses tab-separated `<id>\t<Display Name>` output from `agy models`.
func ParseAgyModelsOutput(raw string) []ModelOption {
	seen := make(map[string]struct{})
	var out []ModelOption
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || !strings.Contains(trimmed, "\t") {
			continue
		}
		parts := strings.SplitN(trimmed, "\t", 2)
		id := strings.TrimSpace(parts[0])
		name := strings.TrimSpace(parts[1])
		if id == "" || strings.ContainsAny(id, " \t\r\n") {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if name == "" {
			name = id
		}
		out = append(out, ModelOption{
			ID:      id,
			Name:    name,
			Section: "main",
		})
	}
	return out
}

func probeGrokModels(ctx context.Context, binaryPath string) []ModelOption {
	bin := strings.TrimSpace(binaryPath)
	if bin == "" {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, bin, "models")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return ParseGrokModelsOutput(string(out))
}

// ParseGrokModelsOutput parses model IDs from `grok models`.
func ParseGrokModelsOutput(raw string) []ModelOption {
	seen := make(map[string]struct{})
	var out []ModelOption
	inList := false
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.EqualFold(trimmed, "Available models:") {
			inList = true
			continue
		}
		if !inList {
			continue
		}
		if strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "- ") {
			item := strings.TrimSpace(trimmed[2:])
			fields := strings.Fields(item)
			if len(fields) == 0 {
				continue
			}
			id := fields[0]
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, ModelOption{
				ID:      id,
				Name:    id,
				Section: "main",
			})
		}
	}
	return out
}

func normalizeEffortList(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		e := NormalizeEffort(r)
		if e == "" {
			continue
		}
		if _, dup := seen[e]; dup {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	return out
}

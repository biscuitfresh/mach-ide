package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ProbeResult describes the result of checking a candidate agent binary on disk.
type ProbeResult struct {
	Found      bool
	BinaryPath string
	Version    string
	Source     string // "path" | "local-bin" | "configured" | "missing"
	StatusNote string
}

// LookPathFunc resolves an executable name to an absolute path and source label.
type LookPathFunc func(binary string) (path string, source string, ok bool)

// ProbeVersionFunc runs `--version` (or equivalent) on a resolved executable path
// and returns (versionString, isUsable, statusNote).
type ProbeVersionFunc func(ctx context.Context, binaryPath string) (version string, usable bool, note string)

// DefaultSearchDirs returns common user and system executable directories
// where coding agent CLIs (Claude, Codex, Gemini, Grok, OpenCode, etc.) install.
func DefaultSearchDirs() []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".claude", "local"),
			filepath.Join(home, ".grok", "bin"),
			filepath.Join(home, ".opencode", "bin"),
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, "bin"),
			filepath.Join(home, ".volta", "bin"),
		)
		if runtime.GOOS == "windows" {
			if appData := os.Getenv("APPDATA"); appData != "" {
				dirs = append(dirs, filepath.Join(appData, "npm"))
			}
			if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
				dirs = append(dirs, filepath.Join(localAppData, "Programs"))
			}
		}
	}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/usr/local/bin", "/opt/homebrew/bin", "/usr/bin")
	}
	return dirs
}

// DefaultLookPath searches PATH first, then well-known local bin directories.
func DefaultLookPath(binary string) (string, string, bool) {
	bin := strings.TrimSpace(binary)
	if bin == "" {
		return "", "missing", false
	}
	// Explicit path
	if filepath.IsAbs(bin) || strings.ContainsAny(bin, `/\`) {
		if info, err := os.Stat(bin); err == nil && !info.IsDir() {
			return bin, "configured", true
		}
		return "", "missing", false
	}
	if p, err := exec.LookPath(bin); err == nil && p != "" {
		return p, "path", true
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd", ".bat", ""}
	}
	for _, dir := range DefaultSearchDirs() {
		for _, ext := range exts {
			cand := filepath.Join(dir, bin+ext)
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
					continue
				}
				return cand, "local-bin", true
			}
		}
	}
	return "", "missing", false
}

// DefaultProbeVersion runs `<binary> --version` with a short timeout and detects
// stub shims (such as OS package wrappers that print "was not found").
func DefaultProbeVersion(ctx context.Context, binaryPath string) (string, bool, string) {
	if strings.TrimSpace(binaryPath) == "" {
		return "", false, ""
	}
	probeCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, binaryPath, "--version")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	firstLine := firstNonEmptyLine(text)
	lower := strings.ToLower(text)

	// Honest shim detection: e.g. `/usr/bin/copilot` stub printing "was not found".
	if strings.Contains(lower, "was not found") ||
		strings.Contains(lower, "not installed") ||
		strings.Contains(lower, "command not found") {
		return "", false, firstLine
	}

	if err != nil {
		// Some CLIs don't support --version cleanly but exist as real executables.
		if probeCtx.Err() == context.DeadlineExceeded {
			return "", true, "version probe timed out"
		}
		if firstLine != "" && !strings.Contains(lower, "no such file") {
			return truncateText(firstLine, 80), true, ""
		}
		return "", true, ""
	}
	return truncateText(firstLine, 80), true, ""
}

// DiscoverTemplates probes all built-in coding agent CLIs concurrently using
// DefaultProbeModels to discover live model catalogs.
func DiscoverTemplates(
	ctx context.Context,
	lookPath LookPathFunc,
	probeVersion ProbeVersionFunc,
	configuredByKind map[string]ProviderConfig,
) []DetectedAgent {
	return DiscoverTemplatesWithModels(ctx, lookPath, probeVersion, DefaultProbeModels, configuredByKind)
}

// DiscoverTemplatesWithModels probes all built-in coding agent CLIs concurrently
// and enriches installed providers with live ModelOptions via probeModels.
func DiscoverTemplatesWithModels(
	ctx context.Context,
	lookPath LookPathFunc,
	probeVersion ProbeVersionFunc,
	probeModels ProbeModelsFunc,
	configuredByKind map[string]ProviderConfig,
) []DetectedAgent {
	if lookPath == nil {
		lookPath = DefaultLookPath
	}
	if probeVersion == nil {
		probeVersion = DefaultProbeVersion
	}
	if probeModels == nil {
		probeModels = DefaultProbeModels
	}

	templates := BuiltInTemplates()
	results := make([]DetectedAgent, len(templates))

	var wg sync.WaitGroup
	for i, tpl := range templates {
		wg.Add(1)
		go func(idx int, t ProviderTemplate) {
			defer wg.Done()
			det := DetectedAgent{
				Kind:            t.Kind,
				Name:            t.Name,
				Description:     t.Description,
				Protocol:        t.Protocol,
				DefaultModel:    t.DefaultModel,
				SuggestedModels: append([]string(nil), t.SuggestedModels...),
				ModelOptions:    FallbackModelOptions(t.SuggestedModels),
				InstallHint:     t.InstallHint,
				Source:          "missing",
			}

			var cfg ProviderConfig
			var hasCfg bool
			if configuredByKind != nil {
				cfg, hasCfg = configuredByKind[t.Kind]
				if hasCfg {
					det.Configured = true
					det.ProviderID = cfg.ID
				}
			}

			candidates := make([]string, 0, len(t.BinaryNames)+1)
			if hasCfg && strings.TrimSpace(cfg.BinaryPath) != "" {
				candidates = append(candidates, strings.TrimSpace(cfg.BinaryPath))
			}
			candidates = append(candidates, t.BinaryNames...)

			for _, bin := range candidates {
				resolved, src, ok := lookPath(bin)
				if !ok {
					continue
				}
				ver, usable, note := probeVersion(ctx, resolved)
				det.BinaryPath = resolved
				det.Version = ver
				det.StatusNote = note
				if usable {
					det.Installed = true
					det.Source = src
					if liveModels := probeModels(ctx, t.Kind, resolved); len(liveModels) > 0 {
						det.ModelOptions = liveModels
						det.SuggestedModels = ModelIDsFromOptions(liveModels)
					}
					break
				}
				det.Installed = false
				det.Source = "missing"
				break
			}
			results[idx] = det
		}(i, tpl)
	}
	wg.Wait()
	return results
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncateText(s string, maxLen int) string {
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return s[:maxLen]
	}
	return s[:maxLen-1] + "…"
}

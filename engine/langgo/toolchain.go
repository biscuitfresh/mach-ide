package langgo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ToolchainInfo describes one installed Go SDK and associated Go developer binaries.
type ToolchainInfo struct {
	GoBinary  string `json:"goBinary"`
	Version   string `json:"version"`
	GoRoot    string `json:"goRoot,omitempty"`
	GoPath    string `json:"goPath,omitempty"`
	GoplsPath string `json:"goplsPath,omitempty"`
	DlvPath   string `json:"dlvPath,omitempty"`
}

// DiscoverToolchains locates installed Go SDKs (PATH, /usr/local/go, $HOME/sdk/go*)
// and checks for `gopls` and `dlv` in PATH and GOPATH/bin.
func DiscoverToolchains() []ToolchainInfo {
	candidates := make([]string, 0, 8)
	seen := make(map[string]bool)
	addCandidate := func(bin string) {
		if bin == "" {
			return
		}
		clean := filepath.Clean(bin)
		if seen[clean] {
			return
		}
		if st, err := os.Stat(clean); err == nil && !st.IsDir() {
			seen[clean] = true
			candidates = append(candidates, clean)
		}
	}

	if p, err := exec.LookPath("go"); err == nil {
		addCandidate(p)
	}
	addCandidate("/usr/local/go/bin/go")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if matches, err := filepath.Glob(filepath.Join(home, "sdk", "go*", "bin", "go")); err == nil {
			for _, m := range matches {
				addCandidate(m)
			}
		}
	}

	out := make([]ToolchainInfo, 0, len(candidates))
	for _, bin := range candidates {
		if info, err := InspectToolchain(bin); err == nil {
			out = append(out, info)
		}
	}
	return out
}

// InspectToolchain validates goBinary and collects its version, GOROOT, GOPATH,
// and resolved paths to `gopls` and `dlv`.
func InspectToolchain(goBinary string) (ToolchainInfo, error) {
	if strings.TrimSpace(goBinary) == "" {
		return ToolchainInfo{}, fmt.Errorf("langgo: goBinary is required")
	}
	resolved, err := exec.LookPath(goBinary)
	if err != nil {
		return ToolchainInfo{}, fmt.Errorf("langgo: go binary %q not found: %w", goBinary, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	verOut, err := exec.CommandContext(ctx, resolved, "version").Output()
	if err != nil {
		return ToolchainInfo{}, fmt.Errorf("langgo: failed to run %q version: %w", resolved, err)
	}
	version := strings.TrimSpace(string(verOut))
	fields := strings.Fields(version)
	if len(fields) >= 3 && strings.HasPrefix(fields[2], "go") {
		version = fields[2]
	}

	envOut, _ := exec.CommandContext(ctx, resolved, "env", "GOROOT", "GOPATH").Output()
	envLines := strings.Split(strings.TrimSpace(string(envOut)), "\n")
	var goRoot, goPath string
	if len(envLines) >= 1 {
		goRoot = strings.TrimSpace(envLines[0])
	}
	if len(envLines) >= 2 {
		goPath = strings.TrimSpace(envLines[1])
	}

	return ToolchainInfo{
		GoBinary:  resolved,
		Version:   version,
		GoRoot:    goRoot,
		GoPath:    goPath,
		GoplsPath: findGoTool("gopls", goPath),
		DlvPath:   findGoTool("dlv", goPath),
	}, nil
}

func findGoTool(name, goPath string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if goPath != "" {
		for _, dir := range filepath.SplitList(goPath) {
			candidate := filepath.Join(dir, "bin", name)
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				return candidate
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidate := filepath.Join(home, "go", "bin", name)
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	return ""
}

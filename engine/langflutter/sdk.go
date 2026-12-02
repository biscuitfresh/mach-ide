package langflutter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// SDKInfo describes one discovered Flutter + bundled Dart SDK installation.
type SDKInfo struct {
	FlutterBinary  string `json:"flutterBinary"`
	DartBinary     string `json:"dartBinary"`
	FlutterVersion string `json:"flutterVersion"`
	DartVersion    string `json:"dartVersion"`
	FlutterRoot    string `json:"flutterRoot,omitempty"`
}

var (
	flutterVerRe = regexp.MustCompile(`Flutter\s+([0-9]+\.[0-9]+\.[0-9]+[^\s]*)`)
	dartVerRe    = regexp.MustCompile(`Dart\s+(?:SDK\s+version:\s+)?([0-9]+\.[0-9]+\.[0-9]+[^\s]*)`)
)

// DiscoverSDKs locates installed Flutter/Dart SDKs via FLUTTER_BIN, FLUTTER_ROOT,
// PATH, and standard $HOME tool directories (without hardcoded personal paths).
func DiscoverSDKs() []SDKInfo {
	candidates := make([]string, 0, 8)
	seen := make(map[string]bool)
	add := func(bin string) {
		if strings.TrimSpace(bin) == "" {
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

	if envBin := os.Getenv("FLUTTER_BIN"); envBin != "" {
		add(envBin)
	}
	if p, err := exec.LookPath("flutter"); err == nil {
		add(p)
	}
	if root := os.Getenv("FLUTTER_ROOT"); root != "" {
		add(filepath.Join(root, "bin", "flutter"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, rel := range []string{
			filepath.Join("dev", "tools", "flutter", "bin", "flutter"),
			filepath.Join("development", "flutter", "bin", "flutter"),
			filepath.Join("flutter", "bin", "flutter"),
			filepath.Join("fvm", "default", "bin", "flutter"),
			filepath.Join("snap", "flutter", "common", "flutter", "bin", "flutter"),
		} {
			add(filepath.Join(home, rel))
		}
	}

	out := make([]SDKInfo, 0, len(candidates))
	for _, bin := range candidates {
		if info, err := InspectSDK(bin); err == nil {
			out = append(out, info)
		}
	}
	return out
}

// InspectSDK validates flutterBinary, locates its sibling `dart` binary, and
// reads version metadata cleanly.
func InspectSDK(flutterBinary string) (SDKInfo, error) {
	if strings.TrimSpace(flutterBinary) == "" {
		return SDKInfo{}, fmt.Errorf("langflutter: flutterBinary is required")
	}
	resolved, err := exec.LookPath(flutterBinary)
	if err != nil {
		return SDKInfo{}, fmt.Errorf("langflutter: flutter binary %q not found: %w", flutterBinary, err)
	}
	binDir := filepath.Dir(resolved)
	flutterRoot := filepath.Dir(binDir)
	dartBin := filepath.Join(binDir, "dart")
	if st, err := os.Stat(dartBin); err != nil || st.IsDir() {
		if p, lookErr := exec.LookPath("dart"); lookErr == nil {
			dartBin = p
		} else {
			dartBin = ""
		}
	}

	// Fast version read from Flutter SDK's `version` file first to avoid spawning
	// heavy Flutter CLI startup when inspecting SDK metadata repeatedly.
	flutterVer := readFastFlutterVersion(flutterRoot)
	dartVer := ""

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if dartBin != "" {
		if b, err := exec.CommandContext(ctx, dartBin, "--version").CombinedOutput(); err == nil {
			if m := dartVerRe.FindStringSubmatch(string(b)); m != nil {
				dartVer = m[1]
			}
		}
	}
	if flutterVer == "" {
		if b, err := exec.CommandContext(ctx, resolved, "--version").CombinedOutput(); err == nil {
			if m := flutterVerRe.FindStringSubmatch(string(b)); m != nil {
				flutterVer = m[1]
			}
			if dartVer == "" {
				if m := dartVerRe.FindStringSubmatch(string(b)); m != nil {
					dartVer = m[1]
				}
			}
		}
	}

	return SDKInfo{
		FlutterBinary:  resolved,
		DartBinary:     dartBin,
		FlutterVersion: flutterVer,
		DartVersion:    dartVer,
		FlutterRoot:    flutterRoot,
	}, nil
}

func readFastFlutterVersion(flutterRoot string) string {
	for _, rel := range []string{"version", filepath.Join("bin", "cache", "flutter.version.json")} {
		b, err := os.ReadFile(filepath.Join(flutterRoot, rel))
		if err != nil {
			continue
		}
		txt := strings.TrimSpace(string(b))
		if rel == "version" && txt != "" && !strings.Contains(txt, "\n") {
			return txt
		}
		if idx := strings.Index(txt, `"frameworkVersion"`); idx >= 0 {
			rest := txt[idx:]
			if m := regexp.MustCompile(`"([0-9]+\.[0-9]+\.[0-9]+[^"]*)"`).FindStringSubmatch(rest); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
	"mach.dev/engine/langjava"
	"mach.dev/engine/vfs"
)

// ToolchainEntry summarizes detection, configuration, and one-click download
// status for a single SDK or build tool in Mach's Settings > SDKs & Build Tools.
type ToolchainEntry struct {
	ID             string `json:"id"`             // "java" | "gradle" | "maven" | "go" | "flutter"
	Label          string `json:"label"`          // human-friendly name
	ConfiguredPath string `json:"configuredPath"` // persisted path from Preferences
	ResolvedPath   string `json:"resolvedPath"`   // active executable path if found
	HomeDir        string `json:"homeDir,omitempty"`
	Version        string `json:"version,omitempty"`
	Found          bool   `json:"found"`
	Source         string `json:"source"` // "configured" | "managed" | "system" | "missing"
	CanDownload    bool   `json:"canDownload"`
	DefaultVersion string `json:"defaultVersion,omitempty"`
	DownloadLabel  string `json:"downloadLabel,omitempty"`
}

type globalToolchainConfig struct {
	GoPath      string `json:"goPath,omitempty"`
	FlutterPath string `json:"flutterPath,omitempty"`
	JavaHome    string `json:"javaHome,omitempty"`
	GradlePath  string `json:"gradlePath,omitempty"`
	MavenPath   string `json:"mavenPath,omitempty"`
}

func globalToolchainsPath() string {
	if dir := strings.TrimSpace(os.Getenv("MACH_CONFIG_DIR")); dir != "" {
		return filepath.Join(filepath.Clean(dir), "toolchains.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".mach", "toolchains.json")
}

// loadGlobalToolchainsLocked hydrates any unset SDK paths in s.prefs from
// `~/.mach/toolchains.json` when backed by OSFS (never touching host files in MemFS tests).
func (s *Session) loadGlobalToolchainsLocked() {
	if _, ok := s.fsys.(*vfs.OSFS); !ok {
		return
	}
	cfgPath := globalToolchainsPath()
	if cfgPath == "" {
		return
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return
	}
	var cfg globalToolchainConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return
	}
	if strings.TrimSpace(s.prefs.GoPath) == "" && strings.TrimSpace(cfg.GoPath) != "" {
		s.prefs.GoPath = strings.TrimSpace(cfg.GoPath)
	}
	if strings.TrimSpace(s.prefs.FlutterPath) == "" && strings.TrimSpace(cfg.FlutterPath) != "" {
		s.prefs.FlutterPath = strings.TrimSpace(cfg.FlutterPath)
	}
	if strings.TrimSpace(s.prefs.JavaHome) == "" && strings.TrimSpace(cfg.JavaHome) != "" {
		s.prefs.JavaHome = strings.TrimSpace(cfg.JavaHome)
	}
	if strings.TrimSpace(s.prefs.GradlePath) == "" && strings.TrimSpace(cfg.GradlePath) != "" {
		s.prefs.GradlePath = strings.TrimSpace(cfg.GradlePath)
	}
	if strings.TrimSpace(s.prefs.MavenPath) == "" && strings.TrimSpace(cfg.MavenPath) != "" {
		s.prefs.MavenPath = strings.TrimSpace(cfg.MavenPath)
	}
}

func (s *Session) saveGlobalToolchainsLocked() {
	if _, ok := s.fsys.(*vfs.OSFS); !ok {
		return
	}
	cfgPath := globalToolchainsPath()
	if cfgPath == "" {
		return
	}
	cfg := globalToolchainConfig{
		GoPath:      strings.TrimSpace(s.prefs.GoPath),
		FlutterPath: strings.TrimSpace(s.prefs.FlutterPath),
		JavaHome:    strings.TrimSpace(s.prefs.JavaHome),
		GradlePath:  strings.TrimSpace(s.prefs.GradlePath),
		MavenPath:   strings.TrimSpace(s.prefs.MavenPath),
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(cfgPath, raw, 0o644)
}

func resolveSimpleExecutable(pathOrHome string, names []string) string {
	p := strings.TrimSpace(pathOrHome)
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	info, err := os.Stat(clean)
	if err != nil {
		return ""
	}
	if !info.IsDir() {
		return clean
	}
	for _, base := range []string{filepath.Join(clean, "bin"), clean} {
		for _, name := range names {
			cand := filepath.Join(base, name)
			if st, statErr := os.Stat(cand); statErr == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func resolveGoExecutable(pathOrHome string) string {
	names := []string{"go"}
	if runtime.GOOS == "windows" {
		names = []string{"go.exe", "go"}
	}
	return resolveSimpleExecutable(pathOrHome, names)
}

func resolveFlutterExecutable(pathOrHome string) string {
	names := []string{"flutter"}
	if runtime.GOOS == "windows" {
		names = []string{"flutter.bat", "flutter.exe", "flutter"}
	}
	return resolveSimpleExecutable(pathOrHome, names)
}

// applyToolchainPreferencesLocked applies configured Go, Flutter, Java, Gradle,
// and Maven paths from s.prefs directly onto the active session toolchains.
func (s *Session) applyToolchainPreferencesLocked() {
	goPath := strings.TrimSpace(s.prefs.GoPath)
	if goPath != "" {
		if bin := resolveGoExecutable(goPath); bin != "" {
			if info, err := langgo.InspectToolchain(bin); err == nil {
				s.goToolchain = info
			} else {
				s.goToolchain.GoBinary = bin
			}
		}
	} else {
		// Clear stale override so discovery can pick up system Go if needed.
		s.goToolchain = langgo.ToolchainInfo{}
	}

	flutterPath := strings.TrimSpace(s.prefs.FlutterPath)
	if flutterPath != "" {
		if bin := resolveFlutterExecutable(flutterPath); bin != "" {
			if info, err := langflutter.InspectSDK(bin); err == nil {
				s.flutterSDK = info
			} else {
				s.flutterSDK.FlutterBinary = bin
			}
		}
	} else {
		s.flutterSDK = langflutter.SDKInfo{}
	}

	javaHome := strings.TrimSpace(s.prefs.JavaHome)
	if javaHome != "" {
		if home, javaBin := langjava.ResolveJavaHomeAndBinary(javaHome); javaBin != "" {
			s.javaToolchain.JavaHome = home
			s.javaToolchain.JavaBinary = javaBin
			exeSuffix := ""
			if runtime.GOOS == "windows" {
				exeSuffix = ".exe"
			}
			javac := filepath.Join(filepath.Dir(javaBin), "javac"+exeSuffix)
			if st, err := os.Stat(javac); err == nil && !st.IsDir() {
				s.javaToolchain.JavacBinary = javac
			}
		}
	} else {
		s.javaToolchain.JavaHome = ""
		s.javaToolchain.JavaBinary = ""
		s.javaToolchain.JavacBinary = ""
		s.javaToolchain.Version = ""
	}

	gradlePath := strings.TrimSpace(s.prefs.GradlePath)
	if gradlePath != "" {
		if bin := langjava.ResolveGradleExecutable(gradlePath); bin != "" {
			s.javaToolchain.GradlePath = bin
		} else {
			s.javaToolchain.GradlePath = gradlePath
		}
	} else {
		s.javaToolchain.GradlePath = ""
	}

	mavenPath := strings.TrimSpace(s.prefs.MavenPath)
	if mavenPath != "" {
		if bin := langjava.ResolveMavenExecutable(mavenPath); bin != "" {
			s.javaToolchain.MavenPath = bin
		} else {
			s.javaToolchain.MavenPath = mavenPath
		}
	} else {
		s.javaToolchain.MavenPath = ""
	}
}

var versionInPathRe = regexp.MustCompile(`(?i)(?:gradle|maven|jdk|temurin|openjdk)[-_]?([0-9]+(?:\.[0-9]+)*)`)

func inferVersionFromPath(p string) string {
	if p == "" {
		return ""
	}
	if m := versionInPathRe.FindStringSubmatch(filepath.ToSlash(p)); len(m) >= 2 {
		return m[1]
	}
	return ""
}

func (s *Session) inspectAllToolchains() map[string]any {
	s.mu.RLock()
	prefs := s.prefs
	s.mu.RUnlock()

	managedDir := langjava.ManagedToolsDir()

	// 1. Java JDK (JAVA_HOME)
	javaEntry := ToolchainEntry{
		ID:             "java",
		Label:          "Java JDK (JAVA_HOME)",
		ConfiguredPath: strings.TrimSpace(prefs.JavaHome),
		Source:         "missing",
		CanDownload:    true,
		DefaultVersion: langjava.DefaultJDKVersion,
		DownloadLabel:  "Download JDK " + langjava.DefaultJDKVersion,
	}
	if javaEntry.ConfiguredPath != "" {
		if home, bin := langjava.ResolveJavaHomeAndBinary(javaEntry.ConfiguredPath); bin != "" {
			javaEntry.Found = true
			javaEntry.HomeDir = home
			javaEntry.ResolvedPath = bin
			javaEntry.Source = "configured"
			javaEntry.Version = inferVersionFromPath(home)
		}
	}
	if !javaEntry.Found {
		if home, bin := langjava.FindManagedTool("java"); bin != "" {
			javaEntry.Found = true
			javaEntry.HomeDir = home
			javaEntry.ResolvedPath = bin
			javaEntry.Source = "managed"
			javaEntry.Version = inferVersionFromPath(home)
		}
	}
	if !javaEntry.Found {
		if chains := langjava.DiscoverToolchains(); len(chains) > 0 {
			javaEntry.Found = true
			javaEntry.HomeDir = chains[0].JavaHome
			javaEntry.ResolvedPath = chains[0].JavaBinary
			javaEntry.Version = chains[0].Version
			javaEntry.Source = "system"
		}
	}

	// 2. Gradle
	gradleEntry := ToolchainEntry{
		ID:             "gradle",
		Label:          "Gradle",
		ConfiguredPath: strings.TrimSpace(prefs.GradlePath),
		Source:         "missing",
		CanDownload:    true,
		DefaultVersion: langjava.DefaultGradleVersion,
		DownloadLabel:  "Download Gradle " + langjava.DefaultGradleVersion,
	}
	if gradleEntry.ConfiguredPath != "" {
		if bin := langjava.ResolveGradleExecutable(gradleEntry.ConfiguredPath); bin != "" {
			gradleEntry.Found = true
			gradleEntry.ResolvedPath = bin
			gradleEntry.HomeDir = filepath.Dir(filepath.Dir(bin))
			gradleEntry.Source = "configured"
			gradleEntry.Version = inferVersionFromPath(bin)
		}
	}
	if !gradleEntry.Found {
		if home, bin := langjava.FindManagedTool("gradle"); bin != "" {
			gradleEntry.Found = true
			gradleEntry.HomeDir = home
			gradleEntry.ResolvedPath = bin
			gradleEntry.Source = "managed"
			gradleEntry.Version = inferVersionFromPath(home)
		}
	}
	if !gradleEntry.Found {
		if p, err := exec.LookPath("gradle"); err == nil && p != "" {
			gradleEntry.Found = true
			gradleEntry.ResolvedPath = p
			gradleEntry.HomeDir = filepath.Dir(filepath.Dir(p))
			gradleEntry.Source = "system"
			gradleEntry.Version = inferVersionFromPath(p)
		}
	}

	// 3. Maven
	mavenEntry := ToolchainEntry{
		ID:             "maven",
		Label:          "Maven",
		ConfiguredPath: strings.TrimSpace(prefs.MavenPath),
		Source:         "missing",
		CanDownload:    true,
		DefaultVersion: langjava.DefaultMavenVersion,
		DownloadLabel:  "Download Maven " + langjava.DefaultMavenVersion,
	}
	if mavenEntry.ConfiguredPath != "" {
		if bin := langjava.ResolveMavenExecutable(mavenEntry.ConfiguredPath); bin != "" {
			mavenEntry.Found = true
			mavenEntry.ResolvedPath = bin
			mavenEntry.HomeDir = filepath.Dir(filepath.Dir(bin))
			mavenEntry.Source = "configured"
			mavenEntry.Version = inferVersionFromPath(bin)
		}
	}
	if !mavenEntry.Found {
		if home, bin := langjava.FindManagedTool("maven"); bin != "" {
			mavenEntry.Found = true
			mavenEntry.HomeDir = home
			mavenEntry.ResolvedPath = bin
			mavenEntry.Source = "managed"
			mavenEntry.Version = inferVersionFromPath(home)
		}
	}
	if !mavenEntry.Found {
		if p, err := exec.LookPath("mvn"); err == nil && p != "" {
			mavenEntry.Found = true
			mavenEntry.ResolvedPath = p
			mavenEntry.HomeDir = filepath.Dir(filepath.Dir(p))
			mavenEntry.Source = "system"
			mavenEntry.Version = inferVersionFromPath(p)
		}
	}

	// 4. Go SDK
	goEntry := ToolchainEntry{
		ID:             "go",
		Label:          "Go SDK",
		ConfiguredPath: strings.TrimSpace(prefs.GoPath),
		Source:         "missing",
	}
	if goEntry.ConfiguredPath != "" {
		if bin := resolveGoExecutable(goEntry.ConfiguredPath); bin != "" {
			goEntry.Found = true
			goEntry.ResolvedPath = bin
			goEntry.HomeDir = filepath.Dir(filepath.Dir(bin))
			goEntry.Source = "configured"
			if info, err := langgo.InspectToolchain(bin); err == nil {
				goEntry.Version = info.Version
				if info.GoRoot != "" {
					goEntry.HomeDir = info.GoRoot
				}
			}
		}
	}
	if !goEntry.Found {
		if chains := langgo.DiscoverToolchains(); len(chains) > 0 {
			goEntry.Found = true
			goEntry.ResolvedPath = chains[0].GoBinary
			goEntry.HomeDir = chains[0].GoRoot
			goEntry.Version = chains[0].Version
			goEntry.Source = "system"
		}
	}

	// 5. Flutter SDK
	flutterEntry := ToolchainEntry{
		ID:             "flutter",
		Label:          "Flutter SDK",
		ConfiguredPath: strings.TrimSpace(prefs.FlutterPath),
		Source:         "missing",
	}
	if flutterEntry.ConfiguredPath != "" {
		if bin := resolveFlutterExecutable(flutterEntry.ConfiguredPath); bin != "" {
			flutterEntry.Found = true
			flutterEntry.ResolvedPath = bin
			flutterEntry.HomeDir = filepath.Dir(filepath.Dir(bin))
			flutterEntry.Source = "configured"
			if info, err := langflutter.InspectSDK(bin); err == nil {
				flutterEntry.Version = info.FlutterVersion
				if info.FlutterRoot != "" {
					flutterEntry.HomeDir = info.FlutterRoot
				}
			}
		}
	}
	if !flutterEntry.Found {
		if sdks := langflutter.DiscoverSDKs(); len(sdks) > 0 {
			flutterEntry.Found = true
			flutterEntry.ResolvedPath = sdks[0].FlutterBinary
			flutterEntry.HomeDir = sdks[0].FlutterRoot
			flutterEntry.Version = sdks[0].FlutterVersion
			flutterEntry.Source = "system"
		}
	}

	return map[string]any{
		"managedDir": managedDir,
		"toolchains": []ToolchainEntry{
			javaEntry,
			gradleEntry,
			mavenEntry,
			goEntry,
			flutterEntry,
		},
		"preferences": map[string]string{
			"javaHome":    prefs.JavaHome,
			"gradlePath":  prefs.GradlePath,
			"mavenPath":   prefs.MavenPath,
			"goPath":      prefs.GoPath,
			"flutterPath": prefs.FlutterPath,
		},
	}
}

func registerToolchainCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "toolchains.inspect",
		Summary:     "Inspect configured, managed, and system SDK & build-tool paths (Java, Gradle, Maven, Go, Flutter)",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			return s.inspectAllToolchains(), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "toolchains.install",
		Summary:     "Download and configure a Mach-managed SDK or build tool (gradle, maven, or java) into ~/.mach/tools",
		ParamSchema: `{"tool": "gradle|maven|java", "version": "optional string", "downloadUrl": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Tool        string `json:"tool"`
				Version     string `json:"version"`
				DownloadURL string `json:"downloadUrl"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			tool := strings.ToLower(strings.TrimSpace(p.Tool))
			switch tool {
			case "gradle", "maven", "java":
			default:
				return nil, fmt.Errorf("%w: tool must be one of gradle, maven, java", ErrInvalidParams)
			}
			if strings.ContainsRune(p.Version, '\x00') || strings.ContainsRune(p.DownloadURL, '\x00') {
				return nil, fmt.Errorf("%w: version and downloadUrl must not contain NUL bytes", ErrInvalidParams)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()

			var res langjava.InstallResult
			var err error
			switch tool {
			case "gradle":
				res, err = langjava.InstallGradle(ctx, p.Version, "", p.DownloadURL)
			case "maven":
				res, err = langjava.InstallMaven(ctx, p.Version, "", p.DownloadURL)
			case "java":
				res, err = langjava.InstallJDK(ctx, p.Version, "", p.DownloadURL)
			}
			if err != nil {
				return nil, err
			}

			s.mu.Lock()
			switch tool {
			case "gradle":
				s.prefs.GradlePath = res.HomeDir
			case "maven":
				s.prefs.MavenPath = res.HomeDir
			case "java":
				s.prefs.JavaHome = res.HomeDir
			}
			s.applyToolchainPreferencesLocked()
			s.savePrefsToDiskLocked()
			s.saveGlobalToolchainsLocked()
			updatedPrefs := s.prefs
			s.mu.Unlock()

			inspected := s.inspectAllToolchains()
			return map[string]any{
				"installed":   res,
				"managedDir":  inspected["managedDir"],
				"toolchains":  inspected["toolchains"],
				"preferences": updatedPrefs,
			}, nil
		},
	})
}

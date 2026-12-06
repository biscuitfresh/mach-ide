package langjava

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ToolchainInfo describes a discovered JDK installation and companion Java build/LSP binaries.
type ToolchainInfo struct {
	JavaBinary  string `json:"javaBinary"`
	JavacBinary string `json:"javacBinary,omitempty"`
	JavaHome    string `json:"javaHome,omitempty"`
	Version     string `json:"version,omitempty"`
	MavenPath   string `json:"mavenPath,omitempty"`
	GradlePath  string `json:"gradlePath,omitempty"`
	JdtlsPath   string `json:"jdtlsPath,omitempty"`
	FormatPath  string `json:"formatPath,omitempty"`
	Active      bool   `json:"active,omitempty"`
}

// DiscoverToolchains probes JAVA_HOME, PATH, and standard OS JDK directories
// along with Maven, Gradle, eclipse.jdt.ls (`jdtls`), and `google-java-format`.
func DiscoverToolchains() []ToolchainInfo {
	seen := make(map[string]bool)
	var candidates []string
	add := func(javaBin string) {
		if javaBin == "" {
			return
		}
		abs, err := filepath.Abs(javaBin)
		if err != nil {
			abs = javaBin
		}
		if seen[abs] {
			return
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			return
		}
		seen[abs] = true
		candidates = append(candidates, abs)
	}

	exeSuffix := ""
	if runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}

	if jh := strings.TrimSpace(os.Getenv("JAVA_HOME")); jh != "" {
		add(filepath.Join(jh, "bin", "java"+exeSuffix))
	}
	if _, managedJava := FindManagedTool("java"); managedJava != "" {
		add(managedJava)
	}
	if p, err := exec.LookPath("java"); err == nil {
		add(p)
	}

	// Probe standard OS JDK install locations.
	var roots []string
	switch runtime.GOOS {
	case "linux":
		roots = []string{"/usr/lib/jvm"}
	case "darwin":
		roots = []string{"/Library/Java/JavaVirtualMachines"}
	case "windows":
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			roots = append(roots, filepath.Join(pf, "Java"), filepath.Join(pf, "Eclipse Adoptium"))
		}
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if runtime.GOOS == "darwin" {
				add(filepath.Join(root, e.Name(), "Contents", "Home", "bin", "java"))
			} else {
				add(filepath.Join(root, e.Name(), "bin", "java"+exeSuffix))
			}
		}
	}

	mvnPath, _ := exec.LookPath("mvn")
	if mvnPath == "" {
		_, mvnPath = FindManagedTool("maven")
	}
	gradlePath, _ := exec.LookPath("gradle")
	if gradlePath == "" {
		_, gradlePath = FindManagedTool("gradle")
	}
	jdtlsPath, _ := exec.LookPath("jdtls")
	fmtPath, _ := exec.LookPath("google-java-format")

	var out []ToolchainInfo
	for i, javaBin := range candidates {
		binDir := filepath.Dir(javaBin)
		homeDir := filepath.Dir(binDir)
		javacBin := filepath.Join(binDir, "javac"+exeSuffix)
		if _, err := os.Stat(javacBin); err != nil {
			javacBin, _ = exec.LookPath("javac")
		}
		ver := probeJavaVersion(javaBin)
		out = append(out, ToolchainInfo{
			JavaBinary:  javaBin,
			JavacBinary: javacBin,
			JavaHome:    homeDir,
			Version:     ver,
			MavenPath:   mvnPath,
			GradlePath:  gradlePath,
			JdtlsPath:   jdtlsPath,
			FormatPath:  fmtPath,
			Active:      i == 0,
		})
	}
	return out
}

func probeJavaVersion(javaBin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, javaBin, "-version").CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	return parseJavaVersionOutput(string(out))
}

func parseJavaVersionOutput(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i := strings.IndexByte(line, '"'); i >= 0 {
			rest := line[i+1:]
			if j := strings.IndexByte(rest, '"'); j > 0 {
				return rest[:j]
			}
		}
		return line
	}
	return ""
}

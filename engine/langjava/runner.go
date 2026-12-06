package langjava

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// CompileDiagnostic represents one javac error/warning line parsed from compiler output.
type CompileDiagnostic struct {
	Path     string `json:"path"`
	Line     int    `json:"line"` // 1-based
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// RunResult summarizes a Java build/run/test invocation.
type RunResult struct {
	Command     []string            `json:"command"`
	WorkingDir  string              `json:"workingDir"`
	Passed      bool                `json:"passed"`
	ExitCode    int                 `json:"exitCode"`
	DurationMs  int64               `json:"durationMs"`
	Output      string              `json:"output"`
	Diagnostics []CompileDiagnostic `json:"diagnostics,omitempty"`
	Error       string              `json:"error,omitempty"`
}

var javacDiagPattern = regexp.MustCompile(`^(.+\.java):(\d+):\s*(error|warning):\s*(.+)$`)

// ParseJavacDiagnostics extracts structured file/line/severity compiler messages from javac output.
func ParseJavacDiagnostics(output string) []CompileDiagnostic {
	var out []CompileDiagnostic
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		m := javacDiagPattern.FindStringSubmatch(line)
		if len(m) != 5 {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		out = append(out, CompileDiagnostic{
			Path:     m[1],
			Line:     ln,
			Severity: m[3],
			Message:  strings.TrimSpace(m[4]),
		})
	}
	return out
}

// DetectBuildTool chooses the best available build/run tool for workDir ("maven" | "gradle" | "jdk").
func DetectBuildTool(workDir string) string {
	if _, err := os.Stat(filepath.Join(workDir, "pom.xml")); err == nil {
		return "maven"
	}
	for _, g := range []string{"build.gradle", "build.gradle.kts"} {
		if _, err := os.Stat(filepath.Join(workDir, g)); err == nil {
			return "gradle"
		}
	}
	return "jdk"
}

// ResolveRunCommand builds the command slice to execute a Java main target or JUnit test.
func ResolveRunCommand(workDir string, kind RunTargetKind, target, filePath string, tc ToolchainInfo) (string, []string, error) {
	tool := DetectBuildTool(workDir)
	switch tool {
	case "maven":
		bin := filepath.Join(workDir, "mvnw")
		if _, err := os.Stat(bin); err != nil {
			if tc.MavenPath != "" {
				if resolved := ResolveMavenExecutable(tc.MavenPath); resolved != "" {
					bin = resolved
				} else {
					bin = tc.MavenPath
				}
			} else if p, err := exec.LookPath("mvn"); err == nil {
				bin = p
			} else if _, managed := FindManagedTool("maven"); managed != "" {
				bin = managed
			} else {
				bin = "mvn"
			}
		}
		if kind == TargetTest {
			args := []string{"test"}
			if strings.TrimSpace(target) != "" {
				args = append(args, "-Dtest="+strings.TrimSpace(target))
			}
			return bin, args, nil
		}
		args := []string{"compile", "exec:java"}
		if strings.TrimSpace(target) != "" {
			args = append(args, "-Dexec.mainClass="+strings.TrimSpace(target))
		}
		return bin, args, nil

	case "gradle":
		bin, _ := ResolveGradleBinary(workDir, tc)
		if kind == TargetTest {
			args := []string{"test"}
			if strings.TrimSpace(target) != "" {
				args = append(args, "--tests", strings.ReplaceAll(strings.TrimSpace(target), "#", "."))
			}
			return bin, args, nil
		}
		return bin, []string{"run"}, nil

	default:
		javaBin := tc.JavaBinary
		if javaBin == "" {
			javaBin = "java"
		}
		if kind == TargetMain && strings.TrimSpace(filePath) != "" {
			// Java 11+ source-file launch mode (`java Main.java`) runs single-file apps directly.
			return javaBin, []string{filePath}, nil
		}
		if strings.TrimSpace(target) != "" {
			return javaBin, []string{target}, nil
		}
		return "", nil, fmt.Errorf("langjava: no target class or .java file specified")
	}
}

// RunTargetCommand executes a resolved Java command with timeout protection and parses diagnostics.
func RunTargetCommand(ctx context.Context, workDir string, kind RunTargetKind, target, filePath string, tc ToolchainInfo) RunResult {
	bin, args, err := ResolveRunCommand(workDir, kind, target, filePath, tc)
	if err != nil {
		return RunResult{WorkingDir: workDir, Passed: false, ExitCode: -1, Error: err.Error()}
	}
	cmdLine := append([]string{bin}, args...)
	if _, lookErr := exec.LookPath(bin); lookErr != nil {
		if _, statErr := os.Stat(bin); statErr != nil {
			return RunResult{
				Command:    cmdLine,
				WorkingDir: workDir,
				Passed:     false,
				ExitCode:   -1,
				Error:      fmt.Sprintf("required Java tool %q not found — open Settings (Ctrl+Alt+S) → SDKs & Build Tools to configure or download it", bin),
			}
		}
	}

	start := time.Now()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = workDir
	cmd.Env = buildJavaProcessEnv(tc)
	out, runErr := cmd.CombinedOutput()
	dur := time.Since(start).Milliseconds()

	exitCode := 0
	errMsg := ""
	if runErr != nil {
		errMsg = runErr.Error()
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}

	outputStr := string(out)
	return RunResult{
		Command:     cmdLine,
		WorkingDir:  workDir,
		Passed:      runErr == nil,
		ExitCode:    exitCode,
		DurationMs:  dur,
		Output:      outputStr,
		Diagnostics: ParseJavacDiagnostics(outputStr),
		Error:       errMsg,
	}
}

func buildJavaProcessEnv(tc ToolchainInfo) []string {
	env := os.Environ()
	if strings.TrimSpace(tc.JavaHome) == "" {
		return env
	}
	javaHome := filepath.Clean(tc.JavaHome)
	javaBinDir := filepath.Join(javaHome, "bin")
	out := make([]string, 0, len(env)+2)
	pathUpdated := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "JAVA_HOME=") {
			continue
		}
		if strings.HasPrefix(kv, "PATH=") {
			out = append(out, "PATH="+javaBinDir+string(os.PathListSeparator)+strings.TrimPrefix(kv, "PATH="))
			pathUpdated = true
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "JAVA_HOME="+javaHome)
	if !pathUpdated {
		out = append(out, "PATH="+javaBinDir)
	}
	return out
}

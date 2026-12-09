package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mach.dev/engine/langjava"
	"mach.dev/engine/runengine"
)

func buildJavaSubprocessEnv(tc langjava.ToolchainInfo) []string {
	env := os.Environ()
	var extraPaths []string
	if tc.JavaHome != "" {
		env = append(env, "JAVA_HOME="+tc.JavaHome)
		extraPaths = append(extraPaths, filepath.Join(tc.JavaHome, "bin"))
	} else if tc.JavaBinary != "" {
		extraPaths = append(extraPaths, filepath.Dir(tc.JavaBinary))
	}
	if tc.GradlePath != "" {
		extraPaths = append(extraPaths, filepath.Dir(tc.GradlePath))
	}
	if tc.MavenPath != "" {
		extraPaths = append(extraPaths, filepath.Dir(tc.MavenPath))
	}
	if len(extraPaths) == 0 {
		return env
	}
	prefix := strings.Join(extraPaths, string(os.PathListSeparator))
	updated := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			updated = append(updated, "PATH="+prefix+string(os.PathListSeparator)+strings.TrimPrefix(kv, "PATH="))
			replaced = true
		} else {
			updated = append(updated, kv)
		}
	}
	if !replaced {
		updated = append(updated, "PATH="+prefix)
	}
	return updated
}

func registerStreamingRunCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "run.start",
		Summary:     "Launch a live-streaming Go, Java, or Gradle run/test job with real-time output, test parsing, and cancellation",
		ParamSchema: `{"kind": "go.test|go.main|go.benchmark|java.main|java.test|java.gradle", "dir": "optional string", "path": "optional string", "target": "optional string", "task": "optional string", "package": "optional string", "args": "optional []string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Kind    string   `json:"kind"`
				Dir     string   `json:"dir"`
				Path    string   `json:"path"`
				Target  string   `json:"target"`
				Task    string   `json:"task"`
				Package string   `json:"package"`
				Args    []string `json:"args"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			kind := strings.ToLower(strings.TrimSpace(p.Kind))
			if kind == "" {
				return nil, fmt.Errorf("%w: kind is required", ErrInvalidParams)
			}

			s.mu.Lock()
			workDir := strings.TrimSpace(p.Dir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			goBin := s.goToolchain.GoBinary
			if goBin == "" {
				goBin = "go"
			}
			javaTC := s.ensureJavaToolchainLocked()
			s.mu.Unlock()

			if workDir == "" {
				return nil, fmt.Errorf("%w: dir or open workspace is required", ErrInvalidParams)
			}

			var spec runengine.StreamSpec
			switch kind {
			case "go.test", "go.subtest":
				pkg := strings.TrimSpace(p.Package)
				if pkg == "" {
					pkg = "./..."
				}
				args := []string{"test", "-v", "-json", pkg}
				if t := strings.TrimSpace(p.Target); t != "" {
					args = append(args, "-run", "^"+t+"$")
				}
				args = append(args, p.Args...)
				title := "Go Test " + pkg
				if p.Target != "" {
					title = "Go Test " + p.Target
				}
				spec = runengine.StreamSpec{
					Title:      title,
					Kind:       "go.test",
					Binary:     goBin,
					Args:       args,
					WorkingDir: workDir,
					TestFormat: "go-json",
				}

			case "go.benchmark":
				pkg := strings.TrimSpace(p.Package)
				if pkg == "" {
					pkg = "."
				}
				bench := strings.TrimSpace(p.Target)
				if bench == "" {
					bench = "."
				}
				args := append([]string{"test", "-run=^$", "-bench=" + bench, "-benchmem", pkg}, p.Args...)
				spec = runengine.StreamSpec{
					Title:      "Go Benchmark " + bench,
					Kind:       "go.benchmark",
					Binary:     goBin,
					Args:       args,
					WorkingDir: workDir,
				}

			case "go.main", "go.binary":
				pkg := strings.TrimSpace(p.Package)
				if pkg == "" {
					pkg = "."
				}
				args := append([]string{"run", pkg}, p.Args...)
				spec = runengine.StreamSpec{
					Title:      "Go Run " + pkg,
					Kind:       "go.main",
					Binary:     goBin,
					Args:       args,
					WorkingDir: workDir,
				}

			case "java.gradle", "java.gradletask":
				task := strings.TrimSpace(p.Task)
				if task == "" {
					task = strings.TrimSpace(p.Target)
				}
				if task == "" {
					task = "build"
				}
				gradleBin, _ := langjava.ResolveGradleBinary(workDir, javaTC)
				if gradleBin == "" {
					gradleBin = "gradle"
				}
				args := append([]string{task, "--console=plain"}, p.Args...)
				testFmt := ""
				if strings.Contains(strings.ToLower(task), "test") || strings.ToLower(task) == "check" {
					testFmt = "java"
					args = append(args, "--info")
				}
				_ = s.upsertRunConfigForGradleTask(workDir, task, p.Args)
				spec = runengine.StreamSpec{
					Title:      "Gradle :" + task,
					Kind:       "java.gradle",
					Binary:     gradleBin,
					Args:       args,
					WorkingDir: workDir,
					Env:        buildJavaSubprocessEnv(javaTC),
					TestFormat: testFmt,
					MissingMsg: `required Java tool "gradle" not found on PATH — open Settings -> SDKs & Build Tools to configure a local Gradle path or download Gradle automatically`,
				}

			case "java.main", "java.test":
				runKind := langjava.TargetMain
				testFmt := ""
				if kind == "java.test" {
					runKind = langjava.TargetTest
					testFmt = "java"
				}
				bin, args, resolveErr := langjava.ResolveRunCommand(workDir, runKind, p.Target, p.Path, javaTC)
				if resolveErr != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, resolveErr)
				}
				if langjava.DetectBuildTool(workDir) == "gradle" {
					args = append(args, "--console=plain")
				}
				args = append(args, p.Args...)
				_ = s.upsertRunConfigForJavaTarget(workDir, p.Target, p.Path, runKind)
				title := "Java " + strings.TrimSpace(p.Target)
				if strings.TrimSpace(p.Target) == "" {
					title = "Java " + kind
				}
				spec = runengine.StreamSpec{
					Title:      title,
					Kind:       kind,
					Binary:     bin,
					Args:       args,
					WorkingDir: workDir,
					Env:        buildJavaSubprocessEnv(javaTC),
					TestFormat: testFmt,
					MissingMsg: fmt.Sprintf("required Java tool %q not found on PATH — open Settings -> SDKs & Build Tools to configure a local path or download it automatically", filepath.Base(bin)),
				}

			default:
				return nil, fmt.Errorf("%w: unsupported run kind %q", ErrInvalidParams, p.Kind)
			}

			snap := s.streamRunner.Start(spec)
			return snap, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.poll",
		Summary:     "Poll live streaming stdout/stderr lines and structured test results for an active or completed run",
		ParamSchema: `{"runId": "string", "since": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				RunID string `json:"runId"`
				Since int    `json:"since"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.RunID) == "" || p.Since < 0 {
				return nil, fmt.Errorf("%w: runId and non-negative since are required", ErrInvalidParams)
			}
			snap, err := s.streamRunner.Poll(p.RunID, p.Since)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return snap, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.stop",
		Summary:     "Cancel and terminate an active streaming run or test execution",
		ParamSchema: `{"runId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				RunID string `json:"runId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.RunID) == "" {
				return nil, fmt.Errorf("%w: runId is required", ErrInvalidParams)
			}
			snap, err := s.streamRunner.Stop(p.RunID)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return snap, nil
		},
	})
}

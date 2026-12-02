package langgo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// RunRequest describes a Go gutter target execution (`go test -json` or `go run`).
type RunRequest struct {
	GoBinary   string        `json:"goBinary,omitempty"`
	WorkingDir string        `json:"workingDir"`
	Package    string        `json:"package"` // e.g. "./engine/langgo" or "."
	Target     string        `json:"target"`  // e.g. "TestFoo" or "TestFoo/subtest"
	Kind       RunTargetKind `json:"kind"`    // go.test | go.subtest | go.benchmark | go.main
	Race       bool          `json:"race,omitempty"`
}

// TestEvent mirrors one JSON line emitted by `go test -json`.
type TestEvent struct {
	Action  string  `json:"action"`
	Package string  `json:"package,omitempty"`
	Test    string  `json:"test,omitempty"`
	Elapsed float64 `json:"elapsed,omitempty"`
	Output  string  `json:"output,omitempty"`
}

// RunResult summarizes a completed Go gutter execution.
type RunResult struct {
	Command     string      `json:"command"`
	WorkingDir  string      `json:"workingDir"`
	Passed      bool        `json:"passed"`
	ExitCode    int         `json:"exitCode"`
	DurationMs  float64     `json:"durationMs"`
	Events      []TestEvent `json:"events,omitempty"`
	OutputLines []string    `json:"outputLines,omitempty"`
}

// AnchorTestRunRegex converts a target like `TestAuth/valid token` into an
// anchored `-run` expression (`^TestAuth$/^valid_token$`).
func AnchorTestRunRegex(target string) string {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		escaped := strings.ReplaceAll(p, " ", "_")
		out = append(out, "^"+quoteRegexMinimal(escaped)+"$")
	}
	return strings.Join(out, "/")
}

func quoteRegexMinimal(s string) string {
	const meta = `\.+*?()|[]{}^$`
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(meta, s[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ExecuteTarget executes a Go test, subtest, benchmark, or main package using the
// specified Go toolchain binary and parses structured `go test -json` output.
func ExecuteTarget(ctx context.Context, req RunRequest) (RunResult, error) {
	goBin := strings.TrimSpace(req.GoBinary)
	if goBin == "" {
		var err error
		goBin, err = exec.LookPath("go")
		if err != nil {
			return RunResult{}, fmt.Errorf("langgo: go binary not found: %w", err)
		}
	}
	pkg := strings.TrimSpace(req.Package)
	if pkg == "" {
		pkg = "."
	}

	var args []string
	switch req.Kind {
	case TargetMain:
		args = []string{"run", pkg}
	case TargetBenchmark:
		args = []string{"test", "-v", "-json", "-run=^$", "-bench", AnchorTestRunRegex(req.Target), pkg}
	default: // TargetTest, TargetSubtest, or empty
		args = []string{"test", "-v", "-json", "-count=1"}
		if req.Race {
			args = append(args, "-race")
		}
		if filter := AnchorTestRunRegex(req.Target); filter != "" {
			args = append(args, "-run", filter)
		}
		args = append(args, pkg)
	}

	start := time.Now()
	cmd := exec.CommandContext(ctx, goBin, args...)
	if req.WorkingDir != "" {
		cmd.Dir = req.WorkingDir
	}
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	runErr := cmd.Run()
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0

	exitCode := 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			return RunResult{}, runErr
		}
	}

	var events []TestEvent
	var outputLines []string
	scanner := bufio.NewScanner(&outBuf)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		var ev TestEvent
		if req.Kind != TargetMain && strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &ev) == nil && ev.Action != "" {
			events = append(events, ev)
			if ev.Output != "" {
				trimmed := strings.TrimRight(ev.Output, "\r\n")
				if trimmed != "" && len(outputLines) < 500 {
					outputLines = append(outputLines, trimmed)
				}
			}
			continue
		}
		if len(outputLines) < 500 {
			outputLines = append(outputLines, line)
		}
	}

	return RunResult{
		Command:     goBin + " " + strings.Join(args, " "),
		WorkingDir:  req.WorkingDir,
		Passed:      exitCode == 0,
		ExitCode:    exitCode,
		DurationMs:  elapsedMs,
		Events:      events,
		OutputLines: outputLines,
	}, nil
}

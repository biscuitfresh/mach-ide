package runengine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mach.dev/engine/terminal"
)

var ErrUnknownRun = errors.New("runengine: unknown run id")

// StreamSpec describes one live-streamed build, run, or test execution.
type StreamSpec struct {
	Title      string
	Kind       string // "go.test" | "go.main" | "go.benchmark" | "java.main" | "java.test" | "java.gradle"
	Binary     string
	Args       []string
	WorkingDir string
	Env        []string
	TestFormat string // "" | "go-json" | "java"
	MissingMsg string // optional actionable error if binary is absent
}

// StreamLine is one live output line with parsed clickable Go/Dart/Java stack links.
type StreamLine struct {
	Index      int                  `json:"index"`
	Stream     string               `json:"stream"` // "stdout" | "stderr" | "system"
	Text       string               `json:"text"`
	StackLinks []terminal.StackLink `json:"stackLinks,omitempty"`
}

// TestNode models one live test or nested subtest in Mach's Test Explorer tree.
type TestNode struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ParentID   string `json:"parentId,omitempty"`
	Package    string `json:"package,omitempty"`
	Status     string `json:"status"` // "running" | "passed" | "failed" | "skipped"
	DurationMs int64  `json:"durationMs"`
	Output     string `json:"output,omitempty"`
}

// TestSummary aggregates test counts for a streaming run.
type TestSummary struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	Running int `json:"running"`
}

// StreamSnapshot is returned by `run.poll` / `run.start` for live UI updates.
type StreamSnapshot struct {
	RunID       string       `json:"runId"`
	Title       string       `json:"title"`
	Kind        string       `json:"kind"`
	Command     string       `json:"command"`
	WorkingDir  string       `json:"workingDir"`
	Running     bool         `json:"running"`
	Passed      bool         `json:"passed"`
	Stopped     bool         `json:"stopped"`
	ExitCode    int          `json:"exitCode"`
	Error       string       `json:"error,omitempty"`
	DurationMs  int64        `json:"durationMs"`
	LineCount   int          `json:"lineCount"`
	Lines       []StreamLine `json:"lines"`
	TestResults []TestNode   `json:"testResults"`
	Summary     TestSummary  `json:"summary"`
}

const maxStreamLines = 4000

type streamRun struct {
	mu          sync.RWMutex
	runID       string
	title       string
	kind        string
	command     string
	workingDir  string
	testFormat  string
	startedAt   time.Time
	finishedAt  time.Time
	running     bool
	passed      bool
	stopped     bool
	exitCode    int
	errMsg      string
	cancel      context.CancelFunc
	done        chan struct{}
	lines       []StreamLine
	nextIdx     int
	testOrder   []string
	tests       map[string]*TestNode
}

// StreamRunner manages concurrent streaming runs and test executions with live
// output capture, structured test parsing, and instant cancellation.
type StreamRunner struct {
	mu   sync.RWMutex
	seq  atomic.Uint64
	runs map[string]*streamRun
}

// NewStreamRunner creates an empty streaming run manager.
func NewStreamRunner() *StreamRunner {
	return &StreamRunner{runs: make(map[string]*streamRun)}
}

func resolveRunBinary(bin string) (string, bool) {
	b := strings.TrimSpace(bin)
	if b == "" {
		return "", false
	}
	if strings.ContainsAny(b, `/\`) {
		if st, err := os.Stat(b); err == nil && !st.IsDir() {
			return b, true
		}
		return "", false
	}
	p, err := exec.LookPath(b)
	if err != nil {
		return "", false
	}
	return p, true
}

// Start launches a command asynchronously and returns its initial StreamSnapshot.
func (r *StreamRunner) Start(spec StreamSpec) StreamSnapshot {
	id := fmt.Sprintf("run-%d", r.seq.Add(1))
	cmdLine := strings.TrimSpace(spec.Binary + " " + strings.Join(spec.Args, " "))
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = cmdLine
	}

	sr := &streamRun{
		runID:      id,
		title:      title,
		kind:       spec.Kind,
		command:    cmdLine,
		workingDir: spec.WorkingDir,
		testFormat: spec.TestFormat,
		startedAt:  time.Now(),
		running:    true,
		done:       make(chan struct{}),
		tests:      make(map[string]*TestNode),
	}

	r.mu.Lock()
	r.runs[id] = sr
	r.mu.Unlock()

	resolvedBin, ok := resolveRunBinary(spec.Binary)
	if !ok {
		msg := spec.MissingMsg
		if msg == "" {
			msg = fmt.Sprintf("required tool %q not found on PATH (configure in Settings -> SDKs & Build Tools)", filepath.Base(spec.Binary))
		}
		sr.mu.Lock()
		sr.running = false
		sr.passed = false
		sr.exitCode = -1
		sr.errMsg = msg
		sr.finishedAt = time.Now()
		sr.appendLineLocked("stderr", "ERROR: "+msg)
		sr.mu.Unlock()
		close(sr.done)
		return sr.snapshot(0)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	sr.mu.Lock()
	sr.cancel = cancel
	sr.mu.Unlock()

	cmd := exec.CommandContext(ctx, resolvedBin, spec.Args...)
	configureStreamCmd(cmd)
	if strings.TrimSpace(spec.WorkingDir) != "" {
		cmd.Dir = spec.WorkingDir
	}
	if len(spec.Env) > 0 {
		cmd.Env = spec.Env
	}

	stdout, err1 := cmd.StdoutPipe()
	stderr, err2 := cmd.StderrPipe()
	if err1 != nil || err2 != nil {
		cancel()
		sr.mu.Lock()
		sr.running = false
		sr.exitCode = -1
		sr.errMsg = "failed to create process pipes"
		sr.finishedAt = time.Now()
		sr.appendLineLocked("stderr", "ERROR: "+sr.errMsg)
		sr.mu.Unlock()
		close(sr.done)
		return sr.snapshot(0)
	}

	if err := cmd.Start(); err != nil {
		cancel()
		sr.mu.Lock()
		sr.running = false
		sr.exitCode = -1
		sr.errMsg = err.Error()
		sr.finishedAt = time.Now()
		sr.appendLineLocked("stderr", "ERROR: "+err.Error())
		sr.mu.Unlock()
		close(sr.done)
		return sr.snapshot(0)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go sr.pump("stdout", stdout, &wg)
	go sr.pump("stderr", stderr, &wg)

	go func() {
		defer close(sr.done)
		defer cancel()
		wg.Wait()
		waitErr := cmd.Wait()
		exitCode := 0
		passed := waitErr == nil
		var errMsg string
		if waitErr != nil {
			if ee, ok := waitErr.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else {
				exitCode = -1
			}
			errMsg = waitErr.Error()
		}
		sr.mu.Lock()
		sr.running = false
		sr.finishedAt = time.Now()
		sr.exitCode = exitCode
		if sr.stopped {
			sr.passed = false
			sr.appendLineLocked("system", "Run cancelled by user")
		} else {
			sr.passed = passed
			if errMsg != "" && sr.errMsg == "" {
				sr.errMsg = errMsg
			}
		}
		// Mark any still-running tests as failed if process exited non-zero or stopped.
		for _, node := range sr.tests {
			if node.Status == "running" {
				if sr.passed {
					node.Status = "passed"
				} else {
					node.Status = "failed"
				}
			}
		}
		sr.mu.Unlock()
	}()

	return sr.snapshot(0)
}

// Poll returns the current state, live lines with Index >= since, and structured test results.
func (r *StreamRunner) Poll(runID string, since int) (StreamSnapshot, error) {
	r.mu.RLock()
	sr, ok := r.runs[runID]
	r.mu.RUnlock()
	if !ok {
		return StreamSnapshot{}, ErrUnknownRun
	}
	return sr.snapshot(since), nil
}

// Stop cancels a running streamed execution cleanly.
func (r *StreamRunner) Stop(runID string) (StreamSnapshot, error) {
	r.mu.RLock()
	sr, ok := r.runs[runID]
	r.mu.RUnlock()
	if !ok {
		return StreamSnapshot{}, ErrUnknownRun
	}
	sr.mu.Lock()
	cancel := sr.cancel
	if sr.running {
		sr.stopped = true
	}
	sr.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	select {
	case <-sr.done:
	case <-time.After(1500 * time.Millisecond):
	}
	return sr.snapshot(0), nil
}

// StopAll cancels every active streaming run (called on Session.Close).
func (r *StreamRunner) StopAll() {
	r.mu.RLock()
	all := make([]*streamRun, 0, len(r.runs))
	for _, sr := range r.runs {
		all = append(all, sr)
	}
	r.mu.RUnlock()
	for _, sr := range all {
		sr.mu.Lock()
		cancel := sr.cancel
		sr.stopped = true
		sr.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	}
}

func (sr *streamRun) pump(stream string, r io.Reader, wg *sync.WaitGroup) {
	defer wg.Done()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 16*1024), 512*1024)
	for sc.Scan() {
		raw := strings.TrimSuffix(sc.Text(), "\r")
		clean := terminal.StripANSI(raw)
		sr.mu.Lock()
		if stream == "stdout" && sr.testFormat == "go-json" {
			sr.ingestGoJSONLineLocked(clean)
		} else {
			if sr.testFormat == "java" {
				sr.ingestJavaTestLineLocked(clean)
			}
			sr.appendLineLocked(stream, clean)
		}
		sr.mu.Unlock()
	}
}

func (sr *streamRun) appendLineLocked(stream, text string) {
	ln := StreamLine{
		Index:      sr.nextIdx,
		Stream:     stream,
		Text:       text,
		StackLinks: terminal.ExtractStackLinks(text),
	}
	sr.nextIdx++
	sr.lines = append(sr.lines, ln)
	if len(sr.lines) > maxStreamLines {
		sr.lines = sr.lines[len(sr.lines)-maxStreamLines:]
	}
}

type goTestJSONEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
	Output  string  `json:"Output"`
}

func (sr *streamRun) ensureTestNodeLocked(id, name, parentID, pkg string) *TestNode {
	if existing, ok := sr.tests[id]; ok {
		return existing
	}
	node := &TestNode{
		ID:       id,
		Name:     name,
		ParentID: parentID,
		Package:  pkg,
		Status:   "running",
	}
	sr.tests[id] = node
	sr.testOrder = append(sr.testOrder, id)
	return node
}

func (sr *streamRun) ingestGoJSONLineLocked(line string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	var ev goTestJSONEvent
	if !strings.HasPrefix(trimmed, "{") || json.Unmarshal([]byte(trimmed), &ev) != nil || ev.Action == "" {
		sr.appendLineLocked("stdout", line)
		return
	}
	if ev.Output != "" {
		txt := strings.TrimRight(ev.Output, "\r\n")
		if txt != "" {
			sr.appendLineLocked("stdout", txt)
		}
	}
	if ev.Test == "" {
		return
	}

	id := ev.Test
	if ev.Package != "" {
		id = ev.Package + "::" + ev.Test
	}
	parentID := ""
	displayName := ev.Test
	if slash := strings.LastIndex(ev.Test, "/"); slash > 0 {
		parentName := ev.Test[:slash]
		displayName = ev.Test[slash+1:]
		parentID = parentName
		if ev.Package != "" {
			parentID = ev.Package + "::" + parentName
		}
		sr.ensureTestNodeLocked(parentID, parentName, "", ev.Package)
	}

	node := sr.ensureTestNodeLocked(id, displayName, parentID, ev.Package)
	if ev.Output != "" {
		if len(node.Output) < 4096 {
			node.Output += ev.Output
		}
	}
	switch ev.Action {
	case "run":
		node.Status = "running"
	case "pass":
		node.Status = "passed"
		node.DurationMs = int64(ev.Elapsed * 1000)
	case "fail":
		node.Status = "failed"
		node.DurationMs = int64(ev.Elapsed * 1000)
	case "skip":
		node.Status = "skipped"
		node.DurationMs = int64(ev.Elapsed * 1000)
	}
}

var (
	gradleTestResultRe = regexp.MustCompile(`^\s*([A-Za-z0-9_.$]+)\s*>\s*([A-Za-z0-9_.$()\[\]\s]+?)\s+(PASSED|FAILED|SKIPPED)\b`)
	mavenRunningRe     = regexp.MustCompile(`Running\s+([A-Za-z0-9_.$]+Test[A-Za-z0-9_.$]*)`)
	mavenSummaryRe     = regexp.MustCompile(`Tests run:\s*(\d+),\s*Failures:\s*(\d+),\s*Errors:\s*(\d+),\s*Skipped:\s*(\d+)`)
)

func (sr *streamRun) ingestJavaTestLineLocked(line string) {
	if m := gradleTestResultRe.FindStringSubmatch(line); len(m) == 4 {
		cls := strings.TrimSpace(m[1])
		method := strings.TrimSpace(m[2])
		rawStatus := m[3]
		status := "passed"
		if rawStatus == "FAILED" {
			status = "failed"
		} else if rawStatus == "SKIPPED" {
			status = "skipped"
		}
		id := cls + "#" + method
		node := sr.ensureTestNodeLocked(id, method, cls, cls)
		node.Status = status
		return
	}
	if m := mavenRunningRe.FindStringSubmatch(line); len(m) == 2 {
		cls := strings.TrimSpace(m[1])
		sr.ensureTestNodeLocked(cls, cls, "", cls)
		return
	}
	if m := mavenSummaryRe.FindStringSubmatch(line); len(m) == 5 && len(sr.testOrder) > 0 {
		lastID := sr.testOrder[len(sr.testOrder)-1]
		if node, ok := sr.tests[lastID]; ok && node.Status == "running" {
			if m[2] != "0" || m[3] != "0" {
				node.Status = "failed"
			} else {
				node.Status = "passed"
			}
		}
	}
}

func (sr *streamRun) snapshot(since int) StreamSnapshot {
	sr.mu.RLock()
	defer sr.mu.RUnlock()

	end := sr.finishedAt
	if sr.running || end.IsZero() {
		end = time.Now()
	}
	durMs := end.Sub(sr.startedAt).Milliseconds()
	if durMs < 0 {
		durMs = 0
	}

	lines := make([]StreamLine, 0)
	for _, ln := range sr.lines {
		if ln.Index >= since {
			lines = append(lines, ln)
		}
	}

	results := make([]TestNode, 0, len(sr.testOrder))
	var sum TestSummary
	for _, id := range sr.testOrder {
		if node, ok := sr.tests[id]; ok {
			results = append(results, *node)
			sum.Total++
			switch node.Status {
			case "passed":
				sum.Passed++
			case "failed":
				sum.Failed++
			case "skipped":
				sum.Skipped++
			default:
				sum.Running++
			}
		}
	}

	return StreamSnapshot{
		RunID:       sr.runID,
		Title:       sr.title,
		Kind:        sr.kind,
		Command:     sr.command,
		WorkingDir:  sr.workingDir,
		Running:     sr.running,
		Passed:      sr.passed,
		Stopped:     sr.stopped,
		ExitCode:    sr.exitCode,
		Error:       sr.errMsg,
		DurationMs:  durMs,
		LineCount:   sr.nextIdx,
		Lines:       lines,
		TestResults: results,
		Summary:     sum,
	}
}

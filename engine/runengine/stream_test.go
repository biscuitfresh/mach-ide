package runengine

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func waitStreamFinished(t *testing.T, r *StreamRunner, runID string, timeout time.Duration) StreamSnapshot {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		snap, err := r.Poll(runID, 0)
		if err != nil {
			t.Fatalf("Poll(%s): %v", runID, err)
		}
		if !snap.Running {
			return snap
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for stream run %s to finish", runID)
	return StreamSnapshot{}
}

func TestStreamRunnerGoTestJSONAndSubtests(t *testing.T) {
	dir := t.TempDir()
	goMod := "module example.com/streamdemo\n\ngo 1.22\n"
	goTest := `package streamdemo

import "testing"

func TestMath(t *testing.T) {
	t.Run("add", func(t *testing.T) {
		if 1+1 != 2 {
			t.Fatal("bad add")
		}
	})
	t.Run("fail_case", func(t *testing.T) {
		t.Log("about to fail")
		t.Fatal("boom expected")
	})
}

func TestSkipped(t *testing.T) {
	t.Skip("not today")
}
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "math_test.go"), []byte(goTest), 0o644); err != nil {
		t.Fatal(err)
	}

	runner := NewStreamRunner()
	defer runner.StopAll()

	start := runner.Start(StreamSpec{
		Title:      "Go Test ./...",
		Kind:       "go.test",
		Binary:     "go",
		Args:       []string{"test", "-v", "-json", "./..."},
		WorkingDir: dir,
		TestFormat: "go-json",
	})
	if start.RunID == "" {
		t.Fatalf("expected non-empty runId")
	}

	done := waitStreamFinished(t, runner, start.RunID, 20*time.Second)
	if done.Passed {
		t.Fatalf("expected failing test suite, got Passed=true")
	}
	if done.ExitCode == 0 {
		t.Fatalf("expected non-zero exit code, got 0")
	}
	if done.Summary.Failed < 2 { // TestMath + TestMath/fail_case
		t.Fatalf("expected >= 2 failed test nodes (parent + subtest), got summary %+v", done.Summary)
	}
	if done.Summary.Passed < 1 {
		t.Fatalf("expected >= 1 passed subtest, got summary %+v", done.Summary)
	}
	if done.Summary.Skipped < 1 {
		t.Fatalf("expected >= 1 skipped test, got summary %+v", done.Summary)
	}

	var sawParent, sawSubPass, sawSubFail bool
	for _, n := range done.TestResults {
		switch {
		case n.Name == "TestMath" && n.Status == "failed":
			sawParent = true
		case n.Name == "add" && strings.HasSuffix(n.ID, "::TestMath/add") && n.Status == "passed" && strings.HasSuffix(n.ParentID, "::TestMath"):
			sawSubPass = true
		case n.Name == "fail_case" && strings.HasSuffix(n.ID, "::TestMath/fail_case") && n.Status == "failed" && strings.Contains(n.Output, "boom expected"):
			sawSubFail = true
		}
	}
	if !sawParent || !sawSubPass || !sawSubFail {
		t.Fatalf("missing expected Go test tree nodes: parent=%v subPass=%v subFail=%v nodes=%+v",
			sawParent, sawSubPass, sawSubFail, done.TestResults)
	}

	// Incremental Poll(since) returns only lines after since.
	inc, err := runner.Poll(start.RunID, done.LineCount)
	if err != nil {
		t.Fatalf("incremental poll: %v", err)
	}
	if len(inc.Lines) != 0 {
		t.Fatalf("expected 0 incremental lines at LineCount=%d, got %d", done.LineCount, len(inc.Lines))
	}
}

func TestStreamRunnerJavaGradleTestParsing(t *testing.T) {
	sr := &streamRun{
		runID:      "run-java",
		testFormat: "java",
		tests:      make(map[string]*TestNode),
	}
	lines := []string{
		"> Task :test",
		"com.example.AppTest > testGreeting() PASSED",
		"com.example.AppTest > testBroken() FAILED",
		"com.example.AppTest > testLater() SKIPPED",
		"BUILD FAILED in 1s",
	}
	for _, ln := range lines {
		sr.mu.Lock()
		sr.ingestJavaTestLineLocked(ln)
		sr.appendLineLocked("stdout", ln)
		sr.mu.Unlock()
	}
	snap := sr.snapshot(0)
	if snap.Summary.Total != 3 || snap.Summary.Passed != 1 || snap.Summary.Failed != 1 || snap.Summary.Skipped != 1 {
		t.Fatalf("unexpected Java test summary: %+v, nodes=%+v", snap.Summary, snap.TestResults)
	}
}

func TestStreamRunnerStopCancelsProcess(t *testing.T) {
	runner := NewStreamRunner()
	defer runner.StopAll()

	bin := "sh"
	args := []string{"-c", "echo started; sleep 30"}
	if runtime.GOOS == "windows" {
		bin = "cmd"
		args = []string{"/c", "echo started & ping -n 30 127.0.0.1 >nul"}
	}
	start := runner.Start(StreamSpec{
		Title:      "Long sleep",
		Kind:       "go.main",
		Binary:     bin,
		Args:       args,
		WorkingDir: t.TempDir(),
	})

	// Wait briefly until first line arrives or process starts.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap, _ := runner.Poll(start.RunID, 0)
		if snap.LineCount > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	stopped, err := runner.Stop(start.RunID)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !stopped.Stopped || stopped.Running {
		t.Fatalf("expected Stopped=true Running=false, got %+v", stopped)
	}
}

func TestStreamRunnerMissingBinaryReportsActionableError(t *testing.T) {
	runner := NewStreamRunner()
	defer runner.StopAll()

	snap := runner.Start(StreamSpec{
		Title:      "Missing tool",
		Kind:       "java.gradle",
		Binary:     "nonexistent-mach-binary-xyz-999",
		Args:       []string{"build"},
		WorkingDir: t.TempDir(),
		MissingMsg: `required Java tool "gradle" not found on PATH`,
	})
	if snap.Running || snap.Passed {
		t.Fatalf("expected immediate failed snapshot, got %+v", snap)
	}
	if !strings.Contains(snap.Error, "gradle") {
		t.Fatalf("expected actionable missing tool error, got %q", snap.Error)
	}
}

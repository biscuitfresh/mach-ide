package session_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/session"
	"mach.dev/engine/terminal"
	"mach.dev/engine/vcs"
	"mach.dev/engine/vfs"
)

func gitExec(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Mach Tester",
		"GIT_AUTHOR_EMAIL=test@mach.dev",
		"GIT_COMMITTER_NAME=Mach Tester",
		"GIT_COMMITTER_EMAIL=test@mach.dev",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestM9ThreeWayMergeResolutionAndGitWorkflowThroughSession(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	dir := t.TempDir()
	gitExec(t, dir, "init", "-b", "main")
	gitExec(t, dir, "config", "user.name", "Mach Tester")
	gitExec(t, dir, "config", "user.email", "test@mach.dev")

	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m9\n\ngo 1.24\n"), 0o644)
	cfgPath := filepath.Join(dir, "config.go")
	_ = os.WriteFile(cfgPath, []byte("package m9\n\nconst Mode = \"base\"\n\nconst Timeout = 5\n"), 0o644)
	gitExec(t, dir, "add", ".")
	gitExec(t, dir, "commit", "-m", "base")

	gitExec(t, dir, "checkout", "-b", "feature")
	_ = os.WriteFile(cfgPath, []byte("package m9\n\nconst Mode = \"feature\"\n\nconst Timeout = 5\n"), 0o644)
	gitExec(t, dir, "add", ".")
	gitExec(t, dir, "commit", "-m", "feature mode")

	gitExec(t, dir, "checkout", "main")
	_ = os.WriteFile(cfgPath, []byte("package m9\n\nconst Mode = \"main\"\n\nconst Timeout = 5\n"), 0o644)
	gitExec(t, dir, "add", ".")
	gitExec(t, dir, "commit", "-m", "main mode")

	mergeCmd := exec.Command("git", "merge", "feature")
	mergeCmd.Dir = dir
	_ = mergeCmd.Run()

	osfs := vfs.NewOSFS(dir)
	s := session.New(osfs)
	defer s.Close()

	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	// 1. vcs.status detects the conflict.
	stRes, err := s.Dispatch("vcs.status", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("vcs.status: %v", err)
	}
	st := stRes.(vcs.RepoStatus)
	if !st.IsRepo || st.Conflicts != 1 {
		t.Fatalf("expected 1 conflict in status, got %+v", st)
	}

	// 2. Open the conflicted file in the editor and inspect conflicts via vcs.threeWayMerge.
	openDoc, _ := json.Marshal(map[string]any{"path": cfgPath})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatalf("doc.open: %v", err)
	}
	inspectRes, err := s.Dispatch("vcs.threeWayMerge", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("vcs.threeWayMerge inspect: %v", err)
	}
	if cnt, _ := inspectRes.(map[string]any)["count"].(int); cnt != 1 {
		t.Fatalf("expected 1 conflicted document, got %+v", inspectRes)
	}

	// 3. Resolve conflict 0 choosing "theirs" ("feature"), apply to disk + open buffer, and stage.
	resolveReq, _ := json.Marshal(map[string]any{
		"path":       "config.go",
		"apply":      true,
		"stageAfter": true,
		"resolutions": map[string]any{
			"0": map[string]any{"choice": "theirs"},
		},
	})
	resOut, err := s.Dispatch("vcs.threeWayMerge", resolveReq)
	if err != nil {
		t.Fatalf("vcs.threeWayMerge apply: %v", err)
	}
	resMap := resOut.(map[string]any)
	if !resMap["allResolved"].(bool) || !resMap["applied"].(bool) || !resMap["staged"].(bool) {
		t.Fatalf("expected resolved+applied+staged, got %+v", resMap)
	}
	diskAfter, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(diskAfter), `const Mode = "feature"`) || strings.Contains(string(diskAfter), "<<<<<<<") {
		t.Fatalf("unexpected resolved disk content:\n%s", string(diskAfter))
	}

	// 4. Commit the merge resolution and inspect vcs.log.
	if _, err := s.Dispatch("vcs.commit", json.RawMessage(`{"message":"resolve merge conflict via Mach 3-way resolver"}`)); err != nil {
		t.Fatalf("vcs.commit: %v", err)
	}
	logRes, err := s.Dispatch("vcs.log", json.RawMessage(`{"limit":10}`))
	if err != nil {
		t.Fatalf("vcs.log: %v", err)
	}
	if cnt, _ := logRes.(map[string]any)["count"].(int); cnt < 4 {
		t.Fatalf("expected >=4 commits after merge, got %+v", logRes)
	}

	// 5. Modify Timeout -> 99, verify vcs.diff and vcs.rollbackHunk reverts it cleanly.
	_ = os.WriteFile(cfgPath, []byte("package m9\n\nconst Mode = \"feature\"\n\nconst Timeout = 99\n"), 0o644)
	diffRes, err := s.Dispatch("vcs.diff", json.RawMessage(`{"path":"config.go"}`))
	if err != nil {
		t.Fatalf("vcs.diff: %v", err)
	}
	if len(diffRes.(vcs.FileDiffResult).Hunks) != 1 {
		t.Fatalf("expected 1 diff hunk, got %+v", diffRes)
	}
	if _, err := s.Dispatch("vcs.rollbackHunk", json.RawMessage(`{"path":"config.go","hunkIndex":0}`)); err != nil {
		t.Fatalf("vcs.rollbackHunk: %v", err)
	}
	afterRollback, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(afterRollback), "const Timeout = 5") {
		t.Fatalf("expected Timeout rolled back to 5, got:\n%s", string(afterRollback))
	}
}

func TestM9TerminalInteractiveSessionAndStackLinkJump(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.Join(dir, "main.go")
	dartPath := filepath.Join(dir, "apps", "demo", "lib", "view.dart")
	_ = os.MkdirAll(filepath.Dir(dartPath), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/term\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(goPath, []byte("package main\n\nfunc main() {\n\tpanic(\"boom\")\n}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "apps", "demo", "pubspec.yaml"), []byte("name: demo\n"), 0o644)
	_ = os.WriteFile(dartPath, []byte("class View {\n  void build() {}\n}\n"), 0o644)

	osfs := vfs.NewOSFS(dir)
	s := session.New(osfs)
	defer s.Close()

	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	openRes, err := s.Dispatch("terminal.open", json.RawMessage(`{"cols":100,"rows":25}`))
	if err != nil {
		t.Fatalf("terminal.open: %v", err)
	}
	info := openRes.(terminal.SessionInfo)
	if !info.Running {
		t.Fatalf("expected running terminal session, got %+v", info)
	}

	termCmd := "printf 'panic: main.go:4:2\\nerror: package:demo/view.dart:2:3\\n'\n"
	if runtime.GOOS == "windows" {
		termCmd = "Write-Output 'panic: main.go:4:2'; Write-Output 'error: package:demo/view.dart:2:3'\r\n"
	}
	writePayload, _ := json.Marshal(map[string]any{
		"sessionId": info.SessionID,
		"input":     termCmd,
	})
	if _, err := s.Dispatch("terminal.write", writePayload); err != nil {
		t.Fatalf("terminal.write: %v", err)
	}

	var goLink, dartLink *terminal.StackLink
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		readRes, err := s.Dispatch("terminal.read", json.RawMessage(fmt.Sprintf(`{"sessionId":%q,"since":0}`, info.SessionID)))
		if err != nil {
			t.Fatalf("terminal.read: %v", err)
		}
		rr := readRes.(terminal.ReadResult)
		for _, ln := range rr.Lines {
			for i := range ln.StackLinks {
				lk := ln.StackLinks[i]
				if lk.Path == "main.go" && lk.Line == 4 {
					copyLk := lk
					goLink = &copyLk
				}
				if lk.Path == "package:demo/view.dart" && lk.Line == 2 {
					copyLk := lk
					dartLink = &copyLk
				}
			}
		}
		if goLink != nil && dartLink != nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if goLink == nil || dartLink == nil {
		t.Fatalf("missing terminal stack links: go=%v dart=%v", goLink, dartLink)
	}

	// Clicking the Dart package: URI stack link resolves to apps/demo/lib/view.dart and opens it.
	jumpPayload, _ := json.Marshal(map[string]any{
		"path": dartLink.Path,
		"line": dartLink.Line,
		"col":  dartLink.Col,
	})
	jumpRes, err := s.Dispatch("terminal.resolveLink", jumpPayload)
	if err != nil {
		t.Fatalf("terminal.resolveLink: %v", err)
	}
	jm := jumpRes.(map[string]any)
	if !jm["exists"].(bool) || !jm["opened"].(bool) || jm["resolvedPath"].(string) != dartPath {
		t.Fatalf("unexpected jump result: %+v", jm)
	}

	if _, err := s.Dispatch("terminal.close", json.RawMessage(fmt.Sprintf(`{"sessionId":%q}`, info.SessionID))); err != nil {
		t.Fatalf("terminal.close: %v", err)
	}
}

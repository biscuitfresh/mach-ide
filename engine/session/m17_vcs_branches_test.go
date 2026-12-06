package session

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"mach.dev/engine/vfs"
)

func TestM17VCSBranchesMergeAndCustomThreeWayResolution(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not installed")
	}
	dir := t.TempDir()
	runGitCmd := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGitCmd("init", "-b", "main")
	runGitCmd("config", "user.name", "Mach Tester")
	runGitCmd("config", "user.email", "tester@mach.dev")

	cfgPath := filepath.Join(dir, "config.go")
	if err := os.WriteFile(cfgPath, []byte("package app\n\nconst Port = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitCmd("add", "config.go")
	runGitCmd("commit", "-m", "initial")

	s := New(vfs.NewOSFS(dir))
	if _, err := s.Dispatch("workspace.open", json.RawMessage(`{"rootDir":`+strconv.Quote(dir)+`}`)); err != nil {
		t.Fatalf("workspace.open failed: %v", err)
	}
	if _, err := s.Dispatch("doc.open", json.RawMessage(`{"path":`+strconv.Quote(cfgPath)+`}`)); err != nil {
		t.Fatalf("doc.open failed: %v", err)
	}

	// Create feature branch via vcs.checkout
	if _, err := s.Dispatch("vcs.checkout", json.RawMessage(`{"branch":"feature/port","create":true}`)); err != nil {
		t.Fatalf("vcs.checkout create failed: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte("package app\n\nconst Port = 9090\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch("vcs.stage", json.RawMessage(`{"path":"config.go"}`)); err != nil {
		t.Fatalf("vcs.stage failed: %v", err)
	}
	if _, err := s.Dispatch("vcs.commit", json.RawMessage(`{"message":"feature port 9090"}`)); err != nil {
		t.Fatalf("vcs.commit failed: %v", err)
	}

	// Switch back to main and commit conflicting change
	if _, err := s.Dispatch("vcs.checkout", json.RawMessage(`{"branch":"main"}`)); err != nil {
		t.Fatalf("vcs.checkout main failed: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte("package app\n\nconst Port = 7070\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch("vcs.stage", json.RawMessage(`{"path":"config.go"}`)); err != nil {
		t.Fatalf("vcs.stage main failed: %v", err)
	}
	if _, err := s.Dispatch("vcs.commit", json.RawMessage(`{"message":"main port 7070"}`)); err != nil {
		t.Fatalf("vcs.commit main failed: %v", err)
	}

	// Verify vcs.branches lists both branches
	brRaw, err := s.Dispatch("vcs.branches", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("vcs.branches failed: %v", err)
	}
	brBytes, _ := json.Marshal(brRaw)
	if !strings.Contains(string(brBytes), `"feature/port"`) || !strings.Contains(string(brBytes), `"main"`) {
		t.Fatalf("expected main and feature/port in vcs.branches, got %s", string(brBytes))
	}

	// Merge feature/port -> diff3 conflict with segments exposed
	mergeRaw, err := s.Dispatch("vcs.merge", json.RawMessage(`{"branch":"feature/port"}`))
	if err != nil {
		t.Fatalf("vcs.merge failed: %v", err)
	}
	mergeBytes, _ := json.Marshal(mergeRaw)
	if !strings.Contains(string(mergeBytes), `"hasConflicts":true`) ||
		!strings.Contains(string(mergeBytes), `"segments"`) ||
		!strings.Contains(string(mergeBytes), `const Port = 8080`) {
		t.Fatalf("expected diff3 conflict with segments in vcs.merge, got %s", string(mergeBytes))
	}

	// Resolve with custom choice + stageAfter
	resRaw, err := s.Dispatch("vcs.threeWayMerge", json.RawMessage(`{
		"path": "config.go",
		"resolutions": {"0": {"choice": "custom", "customText": "const Port = 8888"}},
		"apply": true,
		"stageAfter": true
	}`))
	if err != nil {
		t.Fatalf("vcs.threeWayMerge custom failed: %v", err)
	}
	resBytes, _ := json.Marshal(resRaw)
	if !strings.Contains(string(resBytes), `"applied":true`) || !strings.Contains(string(resBytes), `"staged":true`) {
		t.Fatalf("expected applied+staged custom merge, got %s", string(resBytes))
	}

	diskBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(diskBytes), "const Port = 8888") || strings.Contains(string(diskBytes), "<<<<<<<") {
		t.Fatalf("unexpected resolved file contents: %q", string(diskBytes))
	}

	// Complete the merge commit
	if _, err := s.Dispatch("vcs.commit", json.RawMessage(`{"message":"merge feature/port with custom port 8888"}`)); err != nil {
		t.Fatalf("merge commit failed: %v", err)
	}
}

func TestVCSInitAndUnbornBranchCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := New(vfs.NewOSFS(filepath.Join(t.TempDir(), "history")))
	defer s.Close()
	openRaw, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openRaw); err != nil {
		t.Fatalf("workspace.open failed: %v", err)
	}

	// Before vcs.init, vcs.checkout returns a clear non-repo message.
	if _, err := s.Dispatch("vcs.checkout", json.RawMessage(`{"branch":"feat/a","create":true}`)); err == nil || !strings.Contains(err.Error(), "not a Git repository") {
		t.Fatalf("expected non-repo error before vcs.init, got %v", err)
	}

	// Initialize Git repository with default branch "main".
	initRaw, err := s.Dispatch("vcs.init", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("vcs.init failed: %v", err)
	}
	initBytes, _ := json.Marshal(initRaw)
	if !strings.Contains(string(initBytes), `"initialized":true`) || !strings.Contains(string(initBytes), `"branch":"main"`) {
		t.Fatalf("unexpected vcs.init response: %s", string(initBytes))
	}

	// Creating a new branch on an unborn repo (0 commits yet) works seamlessly.
	coRaw, err := s.Dispatch("vcs.checkout", json.RawMessage(`{"branch":"feat/init","create":true}`))
	if err != nil {
		t.Fatalf("vcs.checkout on unborn repo failed: %v", err)
	}
	coBytes, _ := json.Marshal(coRaw)
	if !strings.Contains(string(coBytes), `"branch":"feat/init"`) {
		t.Fatalf("expected feat/init branch, got %s", string(coBytes))
	}
}

func TestVCSRemotesPushPullFetch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}

	// Create a bare Git repository to serve as the remote.
	bareDir := t.TempDir()
	cmd := exec.Command("git", "init", "--bare", bareDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "hello.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := New(vfs.NewOSFS(filepath.Join(t.TempDir(), "history")))
	defer s.Close()
	openRaw, _ := json.Marshal(map[string]any{"rootDir": workDir})
	if _, err := s.Dispatch("workspace.open", openRaw); err != nil {
		t.Fatalf("workspace.open failed: %v", err)
	}
	if _, err := s.Dispatch("vcs.init", json.RawMessage(`{"branch":"main"}`)); err != nil {
		t.Fatalf("vcs.init failed: %v", err)
	}
	// Configure local git identity for test commit.
	for _, cfg := range [][]string{
		{"config", "user.name", "Mach Tester"},
		{"config", "user.email", "tester@mach.dev"},
	} {
		c := exec.Command("git", cfg...)
		c.Dir = workDir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", cfg, err, string(out))
		}
	}
	if _, err := s.Dispatch("vcs.stage", json.RawMessage(`{"path":"hello.go"}`)); err != nil {
		t.Fatalf("vcs.stage failed: %v", err)
	}
	if _, err := s.Dispatch("vcs.commit", json.RawMessage(`{"message":"initial commit"}`)); err != nil {
		t.Fatalf("vcs.commit failed: %v", err)
	}

	// Push before adding a remote fails with a clear message.
	if _, err := s.Dispatch("vcs.push", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "no Git remote configured") {
		t.Fatalf("expected no remote error before adding origin, got %v", err)
	}

	// Reject option-injection URLs cleanly.
	if _, err := s.Dispatch("vcs.remotes", json.RawMessage(`{"action":"add","name":"origin","url":"--upload-pack=evil"}`)); err == nil {
		t.Fatalf("expected option-injection URL to be rejected")
	}

	// Add `origin` remote pointing at bareDir.
	addRaw, _ := json.Marshal(map[string]any{"action": "add", "name": "origin", "url": bareDir})
	remRes, err := s.Dispatch("vcs.remotes", addRaw)
	if err != nil {
		t.Fatalf("vcs.remotes add failed: %v", err)
	}
	remBytes, _ := json.Marshal(remRes)
	if !strings.Contains(string(remBytes), `"name":"origin"`) {
		t.Fatalf("expected origin in vcs.remotes, got %s", string(remBytes))
	}

	// Push main -> origin with setUpstream=true.
	pushRes, err := s.Dispatch("vcs.push", json.RawMessage(`{"remote":"origin","branch":"main","setUpstream":true}`))
	if err != nil {
		t.Fatalf("vcs.push failed: %v", err)
	}
	pushBytes, _ := json.Marshal(pushRes)
	if !strings.Contains(string(pushBytes), `"action":"push"`) || !strings.Contains(string(pushBytes), `"remote":"origin"`) {
		t.Fatalf("unexpected vcs.push response: %s", string(pushBytes))
	}

	// Fetch and Pull from origin succeed cleanly.
	if _, err := s.Dispatch("vcs.fetch", json.RawMessage(`{"remote":"origin","prune":true}`)); err != nil {
		t.Fatalf("vcs.fetch failed: %v", err)
	}
	if _, err := s.Dispatch("vcs.pull", json.RawMessage(`{"remote":"origin","branch":"main"}`)); err != nil {
		t.Fatalf("vcs.pull failed: %v", err)
	}

	// Update remote URL and remove remote.
	updRaw, _ := json.Marshal(map[string]any{"action": "set-url", "name": "origin", "url": bareDir})
	if _, err := s.Dispatch("vcs.remotes", updRaw); err != nil {
		t.Fatalf("vcs.remotes set-url failed: %v", err)
	}
	rmRes, err := s.Dispatch("vcs.remotes", json.RawMessage(`{"action":"remove","name":"origin"}`))
	if err != nil {
		t.Fatalf("vcs.remotes remove failed: %v", err)
	}
	rmBytes, _ := json.Marshal(rmRes)
	if strings.Contains(string(rmBytes), `"name":"origin"`) {
		t.Fatalf("expected origin to be removed, got %s", string(rmBytes))
	}
}

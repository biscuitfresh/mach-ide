package vcs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not on PATH")
	}
	dir := t.TempDir()
	ctx := context.Background()
	mustGit := func(args ...string) {
		t.Helper()
		_, stderr, err := runGit(ctx, dir, nil, args...)
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, stderr)
		}
	}
	mustGit("init")
	mustGit("config", "user.email", "test@mach.dev")
	mustGit("config", "user.name", "Mach Tester")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package main\n\nfunc greet() string {\n\treturn \"v1\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", "app.go")
	mustGit("commit", "-m", "initial commit")
	return dir
}

func TestStashSaveListPopDrop(t *testing.T) {
	dir := initTempGitRepo(t)
	ctx := context.Background()
	appPath := filepath.Join(dir, "app.go")

	if err := os.WriteFile(appPath, []byte("package main\n\nfunc greet() string {\n\treturn \"wip-stash\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := StashSave(ctx, dir, "wip greeting", false); err != nil {
		t.Fatalf("StashSave: %v", err)
	}
	stashes, err := StashList(ctx, dir)
	if err != nil {
		t.Fatalf("StashList: %v", err)
	}
	if len(stashes) != 1 || !strings.Contains(stashes[0].Message, "wip greeting") {
		t.Fatalf("unexpected stashes: %+v", stashes)
	}

	// File should be reverted to v1 after stash.
	b, _ := os.ReadFile(appPath)
	if !strings.Contains(string(b), `"v1"`) {
		t.Fatalf("expected working tree reverted to v1, got %q", string(b))
	}

	// Pop restores wip-stash and empties stack.
	if _, err := StashPop(ctx, dir, "stash@{0}"); err != nil {
		t.Fatalf("StashPop: %v", err)
	}
	b2, _ := os.ReadFile(appPath)
	if !strings.Contains(string(b2), `"wip-stash"`) {
		t.Fatalf("expected working tree restored to wip-stash, got %q", string(b2))
	}

	// Save another and Drop it.
	if _, err := StashSave(ctx, dir, "drop me", false); err != nil {
		t.Fatalf("StashSave #2: %v", err)
	}
	if _, err := StashDrop(ctx, dir, "stash@{0}"); err != nil {
		t.Fatalf("StashDrop: %v", err)
	}
	stashesAfter, err := StashList(ctx, dir)
	if err != nil {
		t.Fatalf("StashList after drop: %v", err)
	}
	if len(stashesAfter) != 0 {
		t.Fatalf("expected 0 stashes after drop, got %+v", stashesAfter)
	}
}

func TestBlameAndSideBySideDiff(t *testing.T) {
	dir := initTempGitRepo(t)
	ctx := context.Background()
	appPath := filepath.Join(dir, "app.go")

	blame, err := BlameFile(ctx, dir, "app.go")
	if err != nil {
		t.Fatalf("BlameFile: %v", err)
	}
	if len(blame) < 4 {
		t.Fatalf("expected >=4 blame lines, got %d", len(blame))
	}
	if blame[0].Author != "Mach Tester" || blame[0].Summary != "initial commit" || !blame[0].Committed {
		t.Fatalf("unexpected blame line 1: %+v", blame[0])
	}

	// Modify line 4 and add line 6 -> verify side-by-side diff rows!
	updated := "package main\n\nfunc greet() string {\n\treturn \"v2-updated\"\n}\n// trailing\n"
	if err := os.WriteFile(appPath, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	sbs, err := SideBySideDiff(ctx, dir, "app.go", false)
	if err != nil {
		t.Fatalf("SideBySideDiff: %v", err)
	}
	var sawModified, sawAdded bool
	for _, r := range sbs.Rows {
		if r.Kind == "modified" && strings.Contains(r.LeftText, "v1") && strings.Contains(r.RightText, "v2-updated") {
			sawModified = true
		}
		if r.Kind == "added" && strings.Contains(r.RightText, "// trailing") {
			sawAdded = true
		}
	}
	if !sawModified || !sawAdded {
		t.Fatalf("expected modified + added rows, got %+v", sbs.Rows)
	}
}

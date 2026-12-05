package vcs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBranchesCheckoutAndDiff3MergeConflictFlow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not installed")
	}
	ctx := context.Background()
	dir := t.TempDir()
	mustGit := func(args ...string) {
		t.Helper()
		_, stderr, err := runGit(ctx, dir, nil, args...)
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, stderr)
		}
	}
	mustGit("init", "-b", "main")
	mustGit("config", "core.autocrlf", "false")
	mustGit("config", "user.name", "Mach Tester")
	mustGit("config", "user.email", "tester@mach.dev")

	cfgPath := filepath.Join(dir, "config.go")
	if err := os.WriteFile(cfgPath, []byte("package app\n\nconst Port = 8080\nconst Name = \"mach\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", "config.go")
	mustGit("commit", "-m", "initial")

	// Create and switch to feature branch.
	st, err := CheckoutBranch(ctx, dir, "feature/port", true)
	if err != nil {
		t.Fatalf("CheckoutBranch create failed: %v", err)
	}
	if st.Branch != "feature/port" {
		t.Fatalf("expected branch feature/port, got %q", st.Branch)
	}
	if err := os.WriteFile(cfgPath, []byte("package app\n\nconst Port = 9090\nconst Name = \"mach\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", "config.go")
	mustGit("commit", "-m", "bump port to 9090")

	// Switch back to main and make a conflicting edit.
	if _, err := CheckoutBranch(ctx, dir, "main", false); err != nil {
		t.Fatalf("CheckoutBranch main failed: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte("package app\n\nconst Port = 7070\nconst Name = \"mach\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", "config.go")
	mustGit("commit", "-m", "bump port to 7070")

	// ListBranches should list both main (current) and feature/port.
	br, err := ListBranches(ctx, dir)
	if err != nil {
		t.Fatalf("ListBranches failed: %v", err)
	}
	if br.Current != "main" || len(br.Branches) < 2 || br.Merging {
		t.Fatalf("unexpected ListBranches result: %+v", br)
	}

	// Merge feature/port into main -> diff3 conflict with BASE preserved!
	mres, err := MergeBranch(ctx, dir, "feature/port", false)
	if err != nil {
		t.Fatalf("MergeBranch returned unexpected error: %v", err)
	}
	if mres.Merged || !mres.HasConflicts || len(mres.ConflictFiles) != 1 || mres.ConflictFiles[0] != "config.go" {
		t.Fatalf("expected conflict on config.go, got %+v", mres)
	}
	if !IsMerging(ctx, dir) {
		t.Fatal("expected IsMerging == true while conflict active")
	}

	docs, err := InspectConflicts(ctx, dir)
	if err != nil || len(docs) != 1 {
		t.Fatalf("InspectConflicts failed: docs=%+v err=%v", docs, err)
	}
	if docs[0].Regions[0].BaseText != "const Port = 8080" ||
		docs[0].Regions[0].OursText != "const Port = 7070" ||
		docs[0].Regions[0].TheirsText != "const Port = 9090" {
		t.Fatalf("expected full diff3 ours/base/theirs, got %+v", docs[0].Regions[0])
	}
	if len(docs[0].Segments) < 3 {
		t.Fatalf("expected surrounding clean + conflict segments, got %d", len(docs[0].Segments))
	}

	// Abort merge and verify clean tree.
	aborted, err := MergeBranch(ctx, dir, "", true)
	if err != nil || !aborted.Aborted {
		t.Fatalf("MergeBranch abort failed: res=%+v err=%v", aborted, err)
	}
	if IsMerging(ctx, dir) {
		t.Fatal("expected IsMerging == false after abort")
	}
}

func TestSanitizeBranchNameRejectsFlagInjection(t *testing.T) {
	bad := []string{"", "  ", "-rf", "--exec", "a..b", "foo bar", "bad~1", "bad.lock"}
	for _, b := range bad {
		if _, err := sanitizeBranchName(b); err == nil {
			t.Fatalf("expected sanitizeBranchName(%q) to fail", b)
		}
	}
	good := []string{"main", "feature/vcs-ui", "release/v1.2.3"}
	for _, g := range good {
		if got, err := sanitizeBranchName(g); err != nil || got != g {
			t.Fatalf("expected sanitizeBranchName(%q) to succeed, got %q err=%v", g, got, err)
		}
	}
}

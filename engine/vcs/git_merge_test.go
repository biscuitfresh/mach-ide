package vcs_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/vcs"
)

func runGitCmd(t *testing.T, dir string, args ...string) {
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

func TestM9GitStatusHunkStageRollbackCommitAndLog(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", "main")
	runGitCmd(t, dir, "config", "core.autocrlf", "false")
	runGitCmd(t, dir, "config", "user.name", "Mach Tester")
	runGitCmd(t, dir, "config", "user.email", "test@mach.dev")

	file := filepath.Join(dir, "app.go")
	base := "package app\n\nfunc A() int {\n\treturn 1\n}\n\nfunc B() int {\n\treturn 2\n}\n"
	if err := os.WriteFile(file, []byte(base), 0o644); err != nil {
		t.Fatalf("write base: %v", err)
	}
	if err := vcs.Stage(ctx, dir, []string{"app.go"}); err != nil {
		t.Fatalf("Stage initial: %v", err)
	}
	c1, err := vcs.Commit(ctx, dir, "initial commit")
	if err != nil {
		t.Fatalf("Commit initial: %v", err)
	}
	if c1.ShortHash == "" || c1.Subject != "initial commit" {
		t.Fatalf("unexpected commit entry: %+v", c1)
	}

	// Edit two separate functions to produce 2 independent hunks.
	edited := "package app\n\nfunc A() int {\n\treturn 10\n}\n\nfunc B() int {\n\treturn 20\n}\n"
	if err := os.WriteFile(file, []byte(edited), 0o644); err != nil {
		t.Fatalf("write edited: %v", err)
	}

	st := vcs.Status(ctx, dir)
	if !st.IsRepo || st.Branch != "main" || len(st.Files) != 1 || st.Files[0].Status != vcs.StatusModified {
		t.Fatalf("unexpected status: %+v", st)
	}

	diffRes, err := vcs.FileDiff(ctx, dir, "app.go", false)
	if err != nil {
		t.Fatalf("FileDiff: %v", err)
	}
	if len(diffRes.Hunks) != 2 {
		t.Fatalf("expected 2 diff hunks, got %d: %+v", len(diffRes.Hunks), diffRes.Hunks)
	}
	if len(diffRes.Gutter) < 2 {
		t.Fatalf("expected >=2 gutter changes, got %+v", diffRes.Gutter)
	}

	// Stage only hunk #0 (A -> 10), then rollback hunk #0 of the remaining working diff (B -> 20).
	if err := vcs.StageHunk(ctx, dir, "app.go", 0); err != nil {
		t.Fatalf("StageHunk 0: %v", err)
	}
	stagedDiff, err := vcs.FileDiff(ctx, dir, "app.go", true)
	if err != nil || len(stagedDiff.Hunks) != 1 || !strings.Contains(stagedDiff.Hunks[0].PatchText, "return 10") {
		t.Fatalf("expected hunk 0 staged, got %+v err=%v", stagedDiff, err)
	}

	if err := vcs.RollbackHunk(ctx, dir, "app.go", 0); err != nil {
		t.Fatalf("RollbackHunk 0: %v", err)
	}
	afterRollback, _ := os.ReadFile(file)
	normRollback := strings.ReplaceAll(string(afterRollback), "\r\n", "\n")
	if !strings.Contains(normRollback, "return 10") || !strings.Contains(normRollback, "return 2\n") {
		t.Fatalf("expected A=10 preserved and B rolled back to 2, got:\n%s", string(afterRollback))
	}

	if _, err := vcs.Commit(ctx, dir, "update A to 10"); err != nil {
		t.Fatalf("Commit second: %v", err)
	}
	entries, err := vcs.Log(ctx, dir, 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 log commits, got %d err=%v", len(entries), err)
	}
	if entries[0].Subject != "update A to 10" || len(entries[0].Parents) != 1 {
		t.Fatalf("unexpected head commit: %+v", entries[0])
	}
}

func TestM9ThreeWayMergeConflictInspectAndResolve(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", "main")
	runGitCmd(t, dir, "config", "core.autocrlf", "false")
	runGitCmd(t, dir, "config", "user.name", "Mach Tester")
	runGitCmd(t, dir, "config", "user.email", "test@mach.dev")

	// Create 2 files on main.
	f1 := filepath.Join(dir, "config.go")
	f2 := filepath.Join(dir, "routes.go")
	_ = os.WriteFile(f1, []byte("package cfg\nconst Port = 8080\n"), 0o644)
	_ = os.WriteFile(f2, []byte("package cfg\nconst Route = \"/v1\"\n"), 0o644)
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "base")

	// Feature branch edits both files.
	runGitCmd(t, dir, "checkout", "-b", "feature")
	_ = os.WriteFile(f1, []byte("package cfg\nconst Port = 9090\n"), 0o644)
	_ = os.WriteFile(f2, []byte("package cfg\nconst Route = \"/v2-feature\"\n"), 0o644)
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "feature changes")

	// Main branch makes conflicting edits to both files.
	runGitCmd(t, dir, "checkout", "main")
	_ = os.WriteFile(f1, []byte("package cfg\nconst Port = 7070\n"), 0o644)
	_ = os.WriteFile(f2, []byte("package cfg\nconst Route = \"/v2-main\"\n"), 0o644)
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "main changes")

	// Merge feature into main -> expected multi-file conflict (non-zero exit).
	mergeCmd := exec.Command("git", "merge", "feature")
	mergeCmd.Dir = dir
	_ = mergeCmd.Run()

	st := vcs.Status(ctx, dir)
	if st.Conflicts != 2 {
		t.Fatalf("expected 2 conflicted files, got %+v", st)
	}

	conflicts, err := vcs.InspectConflicts(ctx, dir)
	if err != nil || len(conflicts) != 2 {
		t.Fatalf("expected 2 MergeDocuments, got %d err=%v", len(conflicts), err)
	}
	for _, md := range conflicts {
		if !md.HasConflicts || len(md.Regions) != 1 {
			t.Fatalf("expected 1 conflict region in %s, got %+v", md.Path, md)
		}
		if md.Regions[0].BaseText == "" {
			t.Fatalf("expected stage :1: base text recovered for %s", md.Path)
		}
	}

	// Resolve config.go with "ours" (7070) and routes.go with "theirs" ("/v2-feature").
	res1, err := vcs.ResolveConflict(conflicts[0], map[int]vcs.MergeResolution{
		0: {Choice: vcs.MergeChoiceOurs},
	})
	if err != nil || !res1.AllResolved || !strings.Contains(res1.MergedText, "7070") {
		t.Fatalf("unexpected res1: %+v err=%v", res1, err)
	}
	res2, err := vcs.ResolveConflict(conflicts[1], map[int]vcs.MergeResolution{
		0: {Choice: vcs.MergeChoiceTheirs},
	})
	if err != nil || !res2.AllResolved || !strings.Contains(res2.MergedText, "/v2-feature") {
		t.Fatalf("unexpected res2: %+v err=%v", res2, err)
	}
}

func TestM9ParseDiff3AndPartialResolution(t *testing.T) {
	src := strings.Join([]string{
		"header",
		"<<<<<<< HEAD",
		"oursA",
		"||||||| base",
		"baseA",
		"=======",
		"theirsA",
		">>>>>>> branch",
		"middle",
		"<<<<<<< HEAD",
		"oursB",
		"=======",
		"theirsB",
		">>>>>>> branch",
		"footer",
	}, "\n")

	md := vcs.ParseConflictMarkers("doc.go", src)
	if md.ConflictCount != 2 {
		t.Fatalf("expected 2 conflicts, got %d", md.ConflictCount)
	}
	if md.Regions[0].BaseText != "baseA" || md.Regions[0].OursText != "oursA" || md.Regions[0].TheirsText != "theirsA" {
		t.Fatalf("unexpected region 0: %+v", md.Regions[0])
	}

	// Resolve only conflict 0 (both_ours_first) and leave conflict 1 unresolved.
	partial, err := vcs.ResolveConflict(md, map[int]vcs.MergeResolution{
		0: {Choice: vcs.MergeChoiceBothOursFirst},
	})
	if err != nil {
		t.Fatalf("partial ResolveConflict: %v", err)
	}
	if partial.AllResolved || partial.ResolvedCount != 1 || partial.UnresolvedCount != 1 {
		t.Fatalf("unexpected partial state: %+v", partial)
	}
	if !strings.Contains(partial.MergedText, "oursA\ntheirsA") || !strings.Contains(partial.MergedText, "<<<<<<<") {
		t.Fatalf("unexpected partial merged text:\n%s", partial.MergedText)
	}
}

package vcs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// RepoStatus summarizes Git branch state and working-tree/index file changes.
type RepoStatus struct {
	GitAvailable bool         `json:"gitAvailable"`
	IsRepo       bool         `json:"isRepo"`
	Branch       string       `json:"branch,omitempty"`
	Ahead        int          `json:"ahead,omitempty"`
	Behind       int          `json:"behind,omitempty"`
	Files        []FileStatus `json:"files"`
	Conflicts    int          `json:"conflicts"`
	Error        string       `json:"error,omitempty"`
}

// GutterChange marks one line in the editor gutter for inline Git diff indicators.
type GutterChange struct {
	Line      int    `json:"line"`                // 1-based line in current file
	Kind      string `json:"kind"`                // "added" | "modified" | "deleted"
	HunkIndex int    `json:"hunkIndex,omitempty"` // 0-based index into FileDiffResult.Hunks
}

// FileDiffResult holds structured hunks and gutter markers for a file.
type FileDiffResult struct {
	Path   string         `json:"path"`
	Staged bool           `json:"staged"`
	Hunks  []DiffHunk     `json:"hunks"`
	Gutter []GutterChange `json:"gutter"`
}

// CommitEntry represents one node in the Git commit log graph.
type CommitEntry struct {
	Hash      string   `json:"hash"`
	ShortHash string   `json:"shortHash"`
	Parents   []string `json:"parents,omitempty"`
	Author    string   `json:"author"`
	Date      string   `json:"date"`
	Subject   string   `json:"subject"`
	Refs      string   `json:"refs,omitempty"`
	Lane      int      `json:"lane"`
}

func runGit(ctx context.Context, rootDir string, stdin []byte, args ...string) (string, string, error) {
	return runGitEnv(ctx, rootDir, nil, stdin, args...)
}

func runGitEnv(ctx context.Context, rootDir string, extraEnv []string, stdin []byte, args ...string) (string, string, error) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return "", "", fmt.Errorf("git binary not found: %w", err)
	}
	cmd := exec.CommandContext(ctx, gitBin, args...)
	cmd.Dir = rootDir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	return stdout.String(), stderr.String(), err
}

func sanitizeRelPath(rootDir, relPath string) (string, error) {
	p := strings.TrimSpace(relPath)
	if p == "" || strings.ContainsRune(p, '\x00') {
		return "", errors.New("vcs: path is empty or contains NUL")
	}
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return "", fmt.Errorf("vcs: path outside workspace: %w", err)
		}
		p = rel
	}
	clean := filepath.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("vcs: path %q escapes repository root", relPath)
	}
	return filepath.ToSlash(clean), nil
}

// Status inspects Git branch, staged/unstaged files, untracked files, and conflicts.
func Status(ctx context.Context, rootDir string) RepoStatus {
	if _, err := exec.LookPath("git"); err != nil {
		return RepoStatus{
			GitAvailable: false,
			IsRepo:       false,
			Files:        []FileStatus{},
			Error:        "git binary not found on PATH",
		}
	}
	if strings.TrimSpace(rootDir) == "" {
		return RepoStatus{
			GitAvailable: true,
			IsRepo:       false,
			Files:        []FileStatus{},
			Error:        "workspace rootDir is empty",
		}
	}
	out, stderr, err := runGit(ctx, rootDir, nil, "status", "--porcelain=v1", "-b")
	if err != nil {
		return RepoStatus{
			GitAvailable: true,
			IsRepo:       false,
			Files:        []FileStatus{},
			Error:        strings.TrimSpace(stderr),
		}
	}

	st := RepoStatus{
		GitAvailable: true,
		IsRepo:       true,
		Files:        []FileStatus{},
	}
	for _, rawLine := range strings.Split(out, "\n") {
		if rawLine == "" {
			continue
		}
		if strings.HasPrefix(rawLine, "## ") {
			parseBranchHeader(rawLine[3:], &st)
			continue
		}
		if len(rawLine) < 4 {
			continue
		}
		x := rawLine[0]
		y := rawLine[1]
		path := strings.TrimSpace(rawLine[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = path[idx+4:]
		}
		path = strings.Trim(path, `"`)

		if isConflictCode(x, y) {
			st.Conflicts++
			st.Files = append(st.Files, FileStatus{
				Path:   path,
				Status: StatusConflict,
				Staged: false,
			})
			continue
		}
		if x == '?' && y == '?' {
			st.Files = append(st.Files, FileStatus{
				Path:   path,
				Status: StatusUntracked,
				Staged: false,
			})
			continue
		}
		if x != ' ' && x != '?' {
			st.Files = append(st.Files, FileStatus{
				Path:   path,
				Status: porcelainKind(x),
				Staged: true,
			})
		}
		if y != ' ' && y != '?' {
			st.Files = append(st.Files, FileStatus{
				Path:   path,
				Status: porcelainKind(y),
				Staged: false,
			})
		}
	}
	return st
}

func parseBranchHeader(hdr string, st *RepoStatus) {
	hdr = strings.TrimSpace(hdr)
	if strings.HasPrefix(hdr, "No commits yet on ") {
		st.Branch = strings.TrimPrefix(hdr, "No commits yet on ")
		return
	}
	if idx := strings.Index(hdr, "..."); idx >= 0 {
		st.Branch = hdr[:idx]
		rest := hdr[idx+3:]
		if l := strings.IndexByte(rest, '['); l >= 0 {
			if r := strings.IndexByte(rest[l:], ']'); r > 0 {
				bracket := rest[l+1 : l+r]
				for _, part := range strings.Split(bracket, ",") {
					part = strings.TrimSpace(part)
					if strings.HasPrefix(part, "ahead ") {
						st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(part, "ahead "))
					} else if strings.HasPrefix(part, "behind ") {
						st.Behind, _ = strconv.Atoi(strings.TrimPrefix(part, "behind "))
					}
				}
			}
		}
		return
	}
	st.Branch = hdr
}

func isConflictCode(x, y byte) bool {
	if x == 'U' || y == 'U' {
		return true
	}
	return (x == 'A' && y == 'A') || (x == 'D' && y == 'D')
}

func porcelainKind(b byte) StatusKind {
	switch b {
	case 'A':
		return StatusAdded
	case 'D':
		return StatusDeleted
	case '?':
		return StatusUntracked
	default:
		return StatusModified
	}
}

func buildGutterChanges(hunks []DiffHunk) []GutterChange {
	gutter := make([]GutterChange, 0, len(hunks)*2)
	for idx, h := range hunks {
		switch {
		case h.OldLines == 0 && h.NewLines > 0:
			for ln := h.NewStartLine; ln < h.NewStartLine+h.NewLines; ln++ {
				gutter = append(gutter, GutterChange{Line: max(1, ln), Kind: "added", HunkIndex: idx})
			}
		case h.NewLines == 0 && h.OldLines > 0:
			gutter = append(gutter, GutterChange{Line: max(1, h.NewStartLine), Kind: "deleted", HunkIndex: idx})
		default:
			for ln := h.NewStartLine; ln < h.NewStartLine+h.NewLines; ln++ {
				gutter = append(gutter, GutterChange{Line: max(1, ln), Kind: "modified", HunkIndex: idx})
			}
		}
	}
	return gutter
}

// FileDiff returns Myers DiffHunks and gutter markers for relPath comparing
// HEAD vs index (when staged=true) or index/HEAD vs working tree (staged=false).
func FileDiff(ctx context.Context, rootDir, relPath string, staged bool) (FileDiffResult, error) {
	cleanRel, err := sanitizeRelPath(rootDir, relPath)
	if err != nil {
		return FileDiffResult{}, err
	}
	var oldText, newText string
	if staged {
		oldText, _, _ = runGit(ctx, rootDir, nil, "show", "HEAD:"+cleanRel)
		newText, _, _ = runGit(ctx, rootDir, nil, "show", ":"+cleanRel)
	} else {
		var indexErr error
		oldText, _, indexErr = runGit(ctx, rootDir, nil, "show", ":"+cleanRel)
		if indexErr != nil {
			oldText, _, _ = runGit(ctx, rootDir, nil, "show", "HEAD:"+cleanRel)
		}
		b, readErr := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(cleanRel)))
		if readErr == nil {
			newText = string(b)
		}
	}

	hunks := DiffLines(oldText, newText)
	if hunks == nil {
		hunks = []DiffHunk{}
	}
	return FileDiffResult{
		Path:   cleanRel,
		Staged: staged,
		Hunks:  hunks,
		Gutter: buildGutterChanges(hunks),
	}, nil
}

// FileDiffWithText diffs an in-memory buffer string against the Git index (falling back to HEAD)
// so editor gutter markers update live even before saving to disk.
func FileDiffWithText(ctx context.Context, rootDir, relPath, currentText string) (FileDiffResult, error) {
	cleanRel, err := sanitizeRelPath(rootDir, relPath)
	if err != nil {
		return FileDiffResult{}, err
	}
	oldText, _, indexErr := runGit(ctx, rootDir, nil, "show", ":"+cleanRel)
	if indexErr != nil {
		oldText, _, _ = runGit(ctx, rootDir, nil, "show", "HEAD:"+cleanRel)
	}
	hunks := DiffLines(oldText, currentText)
	if hunks == nil {
		hunks = []DiffHunk{}
	}
	return FileDiffResult{
		Path:   cleanRel,
		Staged: false,
		Hunks:  hunks,
		Gutter: buildGutterChanges(hunks),
	}, nil
}

// Stage stages one or more relative paths into the Git index.
func Stage(ctx context.Context, rootDir string, paths []string) error {
	if len(paths) == 0 {
		return errors.New("vcs: at least one path is required to stage")
	}
	args := []string{"add", "--"}
	for _, p := range paths {
		clean, err := sanitizeRelPath(rootDir, p)
		if err != nil {
			return err
		}
		args = append(args, clean)
	}
	_, stderr, err := runGit(ctx, rootDir, nil, args...)
	if err != nil {
		return fmt.Errorf("git add failed: %s", strings.TrimSpace(stderr))
	}
	return nil
}

// Unstage removes paths from the Git index without altering the working tree.
func Unstage(ctx context.Context, rootDir string, paths []string) error {
	if len(paths) == 0 {
		return errors.New("vcs: at least one path is required to unstage")
	}
	args := []string{"reset", "HEAD", "--"}
	for _, p := range paths {
		clean, err := sanitizeRelPath(rootDir, p)
		if err != nil {
			return err
		}
		args = append(args, clean)
	}
	_, stderr, err := runGit(ctx, rootDir, nil, args...)
	if err != nil {
		// On an unborn branch (no HEAD yet), fall back to `git rm --cached`.
		rmArgs := append([]string{"rm", "--cached", "--"}, args[3:]...)
		_, stderr2, err2 := runGit(ctx, rootDir, nil, rmArgs...)
		if err2 != nil {
			return fmt.Errorf("git unstage failed: %s (%s)", strings.TrimSpace(stderr), strings.TrimSpace(stderr2))
		}
	}
	return nil
}

// StageHunk stages a single 0-based DiffHunk of relPath into the Git index.
func StageHunk(ctx context.Context, rootDir, relPath string, hunkIndex int) error {
	diffRes, err := FileDiff(ctx, rootDir, relPath, false)
	if err != nil {
		return err
	}
	if hunkIndex < 0 || hunkIndex >= len(diffRes.Hunks) {
		return fmt.Errorf("vcs: hunkIndex %d out of range (0..%d)", hunkIndex, len(diffRes.Hunks)-1)
	}
	patch := buildSingleHunkPatch(diffRes.Path, diffRes.Hunks[hunkIndex])
	_, stderr, err := runGit(ctx, rootDir, []byte(patch), "apply", "--cached", "--unidiff-zero", "-")
	if err != nil {
		return fmt.Errorf("git apply --cached failed: %s", strings.TrimSpace(stderr))
	}
	return nil
}

// RollbackHunk reverts a single 0-based working-tree DiffHunk of relPath back to the index version.
func RollbackHunk(ctx context.Context, rootDir, relPath string, hunkIndex int) error {
	diffRes, err := FileDiff(ctx, rootDir, relPath, false)
	if err != nil {
		return err
	}
	if hunkIndex < 0 || hunkIndex >= len(diffRes.Hunks) {
		return fmt.Errorf("vcs: hunkIndex %d out of range (0..%d)", hunkIndex, len(diffRes.Hunks)-1)
	}
	patch := buildSingleHunkPatch(diffRes.Path, diffRes.Hunks[hunkIndex])
	_, stderr, err := runGit(ctx, rootDir, []byte(patch), "apply", "-R", "--unidiff-zero", "-")
	if err != nil {
		return fmt.Errorf("git apply -R failed: %s", strings.TrimSpace(stderr))
	}
	return nil
}

func buildSingleHunkPatch(cleanRel string, h DiffHunk) string {
	var b strings.Builder
	b.WriteString("diff --git a/")
	b.WriteString(cleanRel)
	b.WriteString(" b/")
	b.WriteString(cleanRel)
	b.WriteString("\n--- a/")
	b.WriteString(cleanRel)
	b.WriteString("\n+++ b/")
	b.WriteString(cleanRel)
	b.WriteByte('\n')
	b.WriteString(h.PatchText)
	if !strings.HasSuffix(h.PatchText, "\n") {
		b.WriteByte('\n')
	}
	return b.String()
}

// Commit creates a Git commit with the staged changes and returns the new CommitEntry.
func Commit(ctx context.Context, rootDir, message string) (CommitEntry, error) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return CommitEntry{}, errors.New("vcs: commit message is required")
	}
	_, stderr, err := runGit(ctx, rootDir, nil, "commit", "-m", msg)
	if err != nil {
		return CommitEntry{}, fmt.Errorf("git commit failed: %s", strings.TrimSpace(stderr))
	}
	entries, logErr := Log(ctx, rootDir, 1)
	if logErr == nil && len(entries) > 0 {
		return entries[0], nil
	}
	return CommitEntry{Subject: msg}, nil
}

// Log returns up to limit commits formatted with parent links and computed graph lanes.
func Log(ctx context.Context, rootDir string, limit int) ([]CommitEntry, error) {
	if limit <= 0 {
		limit = 30
	}
	if limit > 200 {
		limit = 200
	}
	const sep = "\x1f"
	format := strings.Join([]string{"%H", "%h", "%P", "%an", "%ad", "%s", "%D"}, sep)
	out, stderr, err := runGit(ctx, rootDir, nil, "log", "-n", strconv.Itoa(limit), "--date=short", "--format="+format)
	if err != nil {
		trimmed := strings.TrimSpace(stderr)
		if strings.Contains(strings.ToLower(trimmed), "does not have any commits yet") {
			return []CommitEntry{}, nil
		}
		return nil, fmt.Errorf("git log failed: %s", trimmed)
	}

	var entries []CommitEntry
	lanes := []string{}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, sep)
		if len(parts) < 6 {
			continue
		}
		hash := parts[0]
		var parents []string
		if strings.TrimSpace(parts[2]) != "" {
			parents = strings.Fields(parts[2])
		}
		refs := ""
		if len(parts) >= 7 {
			refs = strings.TrimSpace(parts[6])
		}
		lane := assignGraphLane(&lanes, hash, parents)
		entries = append(entries, CommitEntry{
			Hash:      hash,
			ShortHash: parts[1],
			Parents:   parents,
			Author:    parts[3],
			Date:      parts[4],
			Subject:   parts[5],
			Refs:      refs,
			Lane:      lane,
		})
	}
	if entries == nil {
		entries = []CommitEntry{}
	}
	return entries, nil
}

func assignGraphLane(lanes *[]string, hash string, parents []string) int {
	list := *lanes
	lane := -1
	for i, tip := range list {
		if tip == hash {
			lane = i
			break
		}
	}
	if lane < 0 {
		lane = len(list)
		list = append(list, hash)
	}
	if len(parents) == 0 {
		list = append(list[:lane], list[lane+1:]...)
	} else {
		list[lane] = parents[0]
		for _, extra := range parents[1:] {
			found := false
			for _, tip := range list {
				if tip == extra {
					found = true
					break
				}
			}
			if !found {
				list = append(list, extra)
			}
		}
	}
	*lanes = list
	return lane
}

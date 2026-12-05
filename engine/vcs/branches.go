package vcs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BranchInfo describes one local or remote Git branch reference.
type BranchInfo struct {
	Name      string `json:"name"`
	Current   bool   `json:"current"`
	ShortHash string `json:"shortHash,omitempty"`
	Upstream  string `json:"upstream,omitempty"`
	Subject   string `json:"subject,omitempty"`
	Remote    bool   `json:"remote,omitempty"`
}

// BranchesResult summarizes local/remote Git branches and merge state.
type BranchesResult struct {
	Current  string       `json:"current"`
	Branches []BranchInfo `json:"branches"`
	Merging  bool         `json:"merging"`
}

// MergeBranchResult describes the outcome of merging a branch or aborting a merge.
type MergeBranchResult struct {
	SourceBranch  string   `json:"sourceBranch,omitempty"`
	TargetBranch  string   `json:"targetBranch,omitempty"`
	Merged        bool     `json:"merged"`
	Aborted       bool     `json:"aborted,omitempty"`
	HasConflicts  bool     `json:"hasConflicts"`
	ConflictFiles []string `json:"conflictFiles"`
	Summary       string   `json:"summary"`
}

func sanitizeBranchName(name string) (string, error) {
	b := strings.TrimSpace(name)
	if b == "" {
		return "", errors.New("vcs: branch name is required")
	}
	if strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") ||
		strings.HasSuffix(b, ".") || strings.HasSuffix(b, ".lock") {
		return "", fmt.Errorf("vcs: invalid branch name %q", name)
	}
	if strings.Contains(b, "..") || strings.Contains(b, "@{") || strings.Contains(b, "//") {
		return "", fmt.Errorf("vcs: invalid branch name %q", name)
	}
	for _, r := range b {
		if r <= 0x20 || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r) {
			return "", fmt.Errorf("vcs: invalid character in branch name %q", name)
		}
	}
	return b, nil
}

// IsMerging reports whether the repository currently has an in-progress merge (MERGE_HEAD).
func IsMerging(ctx context.Context, rootDir string) bool {
	out, _, err := runGit(ctx, rootDir, nil, "rev-parse", "--git-path", "MERGE_HEAD")
	if err != nil {
		return false
	}
	p := strings.TrimSpace(out)
	if p == "" {
		return false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(rootDir, p)
	}
	_, statErr := os.Stat(p)
	return statErr == nil
}

// ListBranches returns local (and remote-tracking) branches along with current branch and merge status.
func ListBranches(ctx context.Context, rootDir string) (BranchesResult, error) {
	st := Status(ctx, rootDir)
	if !st.IsRepo {
		return BranchesResult{Branches: []BranchInfo{}}, fmt.Errorf("vcs: not a git repository: %s", st.Error)
	}
	const sep = "\x1f"
	format := strings.Join([]string{
		"%(HEAD)",
		"%(refname)",
		"%(refname:short)",
		"%(objectname:short)",
		"%(upstream:short)",
		"%(contents:subject)",
	}, sep)
	out, stderr, err := runGit(ctx, rootDir, nil, "for-each-ref", "--sort=-committerdate", "--format="+format, "refs/heads", "refs/remotes")
	if err != nil {
		return BranchesResult{Branches: []BranchInfo{}}, fmt.Errorf("git for-each-ref failed: %s", strings.TrimSpace(stderr))
	}

	res := BranchesResult{
		Current:  st.Branch,
		Branches: make([]BranchInfo, 0, 8),
		Merging:  IsMerging(ctx, rootDir),
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, sep)
		if len(parts) < 6 {
			continue
		}
		fullRef := parts[1]
		shortRef := parts[2]
		if strings.HasSuffix(shortRef, "/HEAD") {
			continue
		}
		isCurrent := strings.TrimSpace(parts[0]) == "*"
		if isCurrent {
			res.Current = shortRef
		}
		res.Branches = append(res.Branches, BranchInfo{
			Name:      shortRef,
			Current:   isCurrent,
			ShortHash: parts[3],
			Upstream:  parts[4],
			Subject:   parts[5],
			Remote:    strings.HasPrefix(fullRef, "refs/remotes/"),
		})
	}
	if len(res.Branches) == 0 && res.Current != "" {
		res.Branches = append(res.Branches, BranchInfo{
			Name:    res.Current,
			Current: true,
		})
	}
	return res, nil
}

// InitRepository initializes a Git repository in rootDir with initialBranch (default "main").
// If rootDir is already a Git repository, it returns its current status without failing.
func InitRepository(ctx context.Context, rootDir, initialBranch string) (RepoStatus, error) {
	dir := strings.TrimSpace(rootDir)
	if dir == "" {
		return RepoStatus{}, errors.New("vcs: workspace rootDir is required")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return RepoStatus{}, fmt.Errorf("vcs: directory %q does not exist", dir)
	}
	branch := strings.TrimSpace(initialBranch)
	if branch == "" {
		branch = "main"
	} else {
		clean, err := sanitizeBranchName(branch)
		if err != nil {
			return RepoStatus{}, err
		}
		branch = clean
	}
	if cur := Status(ctx, dir); cur.IsRepo {
		return cur, nil
	}
	if _, stderr, err := runGit(ctx, dir, nil, "init", "-b", branch); err != nil {
		// Fallback for older Git binaries that do not support `git init -b`.
		if _, stderr2, err2 := runGit(ctx, dir, nil, "init"); err2 != nil {
			msg := strings.TrimSpace(stderr2)
			if msg == "" {
				msg = strings.TrimSpace(stderr)
			}
			return RepoStatus{}, fmt.Errorf("git init failed: %s", msg)
		}
		_, _, _ = runGit(ctx, dir, nil, "symbolic-ref", "HEAD", "refs/heads/"+branch)
	}
	return Status(ctx, dir), nil
}

// CheckoutBranch switches to an existing branch or creates and switches to a new branch when create=true.
func CheckoutBranch(ctx context.Context, rootDir, branch string, create bool) (RepoStatus, error) {
	clean, err := sanitizeBranchName(branch)
	if err != nil {
		return RepoStatus{}, err
	}
	if st := Status(ctx, rootDir); !st.IsRepo {
		return RepoStatus{}, errors.New("vcs: workspace is not a Git repository (initialize Git with vcs.init first)")
	}
	var args []string
	if create {
		args = []string{"checkout", "-b", clean}
	} else {
		args = []string{"checkout", clean}
	}
	_, stderr, err := runGit(ctx, rootDir, nil, args...)
	if err != nil {
		return RepoStatus{}, fmt.Errorf("git checkout failed: %s", strings.TrimSpace(stderr))
	}
	return Status(ctx, rootDir), nil
}

// MergeBranch merges sourceBranch into the current branch using diff3 conflict markers so
// 3-way conflict resolution always has BASE, OURS, and THEIRS regions. When abort=true,
// aborts an in-progress merge.
func MergeBranch(ctx context.Context, rootDir, sourceBranch string, abort bool) (MergeBranchResult, error) {
	before := Status(ctx, rootDir)
	if !before.IsRepo {
		return MergeBranchResult{ConflictFiles: []string{}}, fmt.Errorf("vcs: not a git repository: %s", before.Error)
	}
	if abort {
		_, stderr, err := runGit(ctx, rootDir, nil, "merge", "--abort")
		if err != nil {
			return MergeBranchResult{ConflictFiles: []string{}}, fmt.Errorf("git merge --abort failed: %s", strings.TrimSpace(stderr))
		}
		return MergeBranchResult{
			TargetBranch:  before.Branch,
			Aborted:       true,
			ConflictFiles: []string{},
			Summary:       "Aborted in-progress merge",
		}, nil
	}

	clean, err := sanitizeBranchName(sourceBranch)
	if err != nil {
		return MergeBranchResult{ConflictFiles: []string{}}, err
	}
	stdout, stderr, mergeErr := runGit(ctx, rootDir, nil, "-c", "merge.conflictStyle=diff3", "merge", "--no-edit", clean)
	after := Status(ctx, rootDir)
	conflictFiles := make([]string, 0, after.Conflicts)
	for _, f := range after.Files {
		if f.Status == StatusConflict {
			conflictFiles = append(conflictFiles, f.Path)
		}
	}
	if mergeErr != nil {
		if len(conflictFiles) > 0 {
			return MergeBranchResult{
				SourceBranch:  clean,
				TargetBranch:  before.Branch,
				Merged:        false,
				HasConflicts:  true,
				ConflictFiles: conflictFiles,
				Summary:       fmt.Sprintf("Merge of %s into %s has %d conflicted file(s) ready for 3-way resolution", clean, before.Branch, len(conflictFiles)),
			}, nil
		}
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(stdout)
		}
		return MergeBranchResult{ConflictFiles: []string{}}, fmt.Errorf("git merge failed: %s", msg)
	}
	summary := strings.TrimSpace(stdout)
	if idx := strings.IndexByte(summary, '\n'); idx >= 0 {
		summary = strings.TrimSpace(summary[:idx])
	}
	if summary == "" {
		summary = fmt.Sprintf("Merged %s into %s cleanly", clean, before.Branch)
	}
	return MergeBranchResult{
		SourceBranch:  clean,
		TargetBranch:  before.Branch,
		Merged:        true,
		HasConflicts:  false,
		ConflictFiles: []string{},
		Summary:       summary,
	}, nil
}

// CloneResult summarizes a `git clone` operation.
type CloneResult struct {
	URL       string `json:"url"`
	TargetDir string `json:"targetDir"`
	Branch    string `json:"branch,omitempty"`
}

// CloneRepository clones repoURL into targetDir after rejecting option-flag injection.
func CloneRepository(ctx context.Context, repoURL, targetDir string) (CloneResult, error) {
	u := strings.TrimSpace(repoURL)
	dst := strings.TrimSpace(targetDir)
	if u == "" || strings.HasPrefix(u, "-") || strings.ContainsRune(u, '\x00') {
		return CloneResult{}, fmt.Errorf("vcs: invalid repository URL %q", repoURL)
	}
	if dst == "" || strings.HasPrefix(dst, "-") || strings.ContainsRune(dst, '\x00') {
		return CloneResult{}, fmt.Errorf("vcs: invalid target directory %q", targetDir)
	}
	absDst, err := filepath.Abs(dst)
	if err != nil {
		return CloneResult{}, fmt.Errorf("vcs: invalid target directory: %w", err)
	}
	if _, statErr := os.Stat(absDst); statErr == nil {
		return CloneResult{}, fmt.Errorf("vcs: target directory %q already exists", absDst)
	}
	parent := filepath.Dir(absDst)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return CloneResult{}, fmt.Errorf("vcs: create parent dir: %w", err)
	}
	_, stderr, err := runGit(ctx, parent, nil, "clone", "--", u, absDst)
	if err != nil {
		return CloneResult{}, fmt.Errorf("git clone failed: %s", strings.TrimSpace(stderr))
	}
	st := Status(ctx, absDst)
	return CloneResult{
		URL:       u,
		TargetDir: absDst,
		Branch:    st.Branch,
	}, nil
}

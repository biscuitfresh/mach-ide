package vcs

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// RemoteInfo describes one configured Git remote (`git remote -v`).
type RemoteInfo struct {
	Name     string `json:"name"`
	FetchURL string `json:"fetchUrl,omitempty"`
	PushURL  string `json:"pushUrl,omitempty"`
}

// RemotesResult holds the list of configured remotes for a repository.
type RemotesResult struct {
	Remotes []RemoteInfo `json:"remotes"`
}

// SyncResult summarizes the outcome of a Git push, pull, or fetch operation.
type SyncResult struct {
	Action      string `json:"action"`
	Remote      string `json:"remote,omitempty"`
	Branch      string `json:"branch,omitempty"`
	SetUpstream bool   `json:"setUpstream,omitempty"`
	Summary     string `json:"summary"`
	Output      string `json:"output,omitempty"`
}

var nonInteractiveGitEnv = []string{"GIT_TERMINAL_PROMPT=0"}

func sanitizeRemoteName(name string) (string, error) {
	r := strings.TrimSpace(name)
	if r == "" {
		return "", errors.New("vcs: remote name is required")
	}
	if strings.HasPrefix(r, "-") || strings.Contains(r, "..") || strings.Contains(r, "@{") ||
		strings.Contains(r, "//") || strings.HasPrefix(r, "/") || strings.HasSuffix(r, "/") {
		return "", fmt.Errorf("vcs: invalid remote name %q", name)
	}
	for _, ch := range r {
		if ch <= 0x20 || ch == 0x7f || strings.ContainsRune(`~^:?*[\`, ch) {
			return "", fmt.Errorf("vcs: invalid character in remote name %q", name)
		}
	}
	return r, nil
}

func sanitizeRemoteURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" || strings.HasPrefix(u, "-") || strings.ContainsAny(u, "\x00\r\n") {
		return "", fmt.Errorf("vcs: invalid remote URL %q", raw)
	}
	return u, nil
}

// ListRemotes returns all configured Git remotes sorted with `origin` first.
func ListRemotes(ctx context.Context, rootDir string) (RemotesResult, error) {
	st := Status(ctx, rootDir)
	if !st.IsRepo {
		return RemotesResult{Remotes: []RemoteInfo{}}, fmt.Errorf("vcs: not a git repository: %s", st.Error)
	}
	out, stderr, err := runGit(ctx, rootDir, nil, "remote", "-v")
	if err != nil {
		return RemotesResult{Remotes: []RemoteInfo{}}, fmt.Errorf("git remote -v failed: %s", strings.TrimSpace(stderr))
	}
	byName := make(map[string]*RemoteInfo)
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		tabIdx := strings.IndexByte(line, '\t')
		if tabIdx <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:tabIdx])
		rest := strings.TrimSpace(line[tabIdx+1:])
		info, ok := byName[name]
		if !ok {
			info = &RemoteInfo{Name: name}
			byName[name] = info
		}
		if strings.HasSuffix(rest, " (fetch)") {
			info.FetchURL = strings.TrimSpace(strings.TrimSuffix(rest, " (fetch)"))
		} else if strings.HasSuffix(rest, " (push)") {
			info.PushURL = strings.TrimSpace(strings.TrimSuffix(rest, " (push)"))
		} else if info.FetchURL == "" {
			info.FetchURL = rest
		}
	}
	remotes := make([]RemoteInfo, 0, len(byName))
	for _, r := range byName {
		if r.PushURL == "" {
			r.PushURL = r.FetchURL
		}
		if r.FetchURL == "" {
			r.FetchURL = r.PushURL
		}
		remotes = append(remotes, *r)
	}
	sort.Slice(remotes, func(i, j int) bool {
		if remotes[i].Name == "origin" && remotes[j].Name != "origin" {
			return true
		}
		if remotes[j].Name == "origin" && remotes[i].Name != "origin" {
			return false
		}
		return remotes[i].Name < remotes[j].Name
	})
	return RemotesResult{Remotes: remotes}, nil
}

// ManageRemote lists, adds, updates, or removes Git remotes.
func ManageRemote(ctx context.Context, rootDir, action, name, url string) (RemotesResult, error) {
	act := strings.ToLower(strings.TrimSpace(action))
	if act == "" || act == "list" {
		return ListRemotes(ctx, rootDir)
	}
	st := Status(ctx, rootDir)
	if !st.IsRepo {
		return RemotesResult{Remotes: []RemoteInfo{}}, fmt.Errorf("vcs: not a git repository: %s", st.Error)
	}
	cleanName, err := sanitizeRemoteName(name)
	if err != nil {
		return RemotesResult{Remotes: []RemoteInfo{}}, err
	}
	switch act {
	case "add":
		cleanURL, err := sanitizeRemoteURL(url)
		if err != nil {
			return RemotesResult{Remotes: []RemoteInfo{}}, err
		}
		if _, stderr, err := runGit(ctx, rootDir, nil, "remote", "add", "--", cleanName, cleanURL); err != nil {
			return RemotesResult{Remotes: []RemoteInfo{}}, fmt.Errorf("git remote add failed: %s", strings.TrimSpace(stderr))
		}
	case "set-url", "update":
		cleanURL, err := sanitizeRemoteURL(url)
		if err != nil {
			return RemotesResult{Remotes: []RemoteInfo{}}, err
		}
		if _, stderr, err := runGit(ctx, rootDir, nil, "remote", "set-url", "--", cleanName, cleanURL); err != nil {
			return RemotesResult{Remotes: []RemoteInfo{}}, fmt.Errorf("git remote set-url failed: %s", strings.TrimSpace(stderr))
		}
	case "remove", "delete":
		if _, stderr, err := runGit(ctx, rootDir, nil, "remote", "remove", "--", cleanName); err != nil {
			return RemotesResult{Remotes: []RemoteInfo{}}, fmt.Errorf("git remote remove failed: %s", strings.TrimSpace(stderr))
		}
	default:
		return RemotesResult{Remotes: []RemoteInfo{}}, fmt.Errorf("vcs: unsupported remote action %q (expected list, add, set-url, or remove)", action)
	}
	return ListRemotes(ctx, rootDir)
}

func resolveDefaultRemote(ctx context.Context, rootDir, requested string) (string, error) {
	if strings.TrimSpace(requested) != "" {
		return sanitizeRemoteName(requested)
	}
	rems, err := ListRemotes(ctx, rootDir)
	if err != nil {
		return "", err
	}
	if len(rems.Remotes) == 0 {
		return "", errors.New("vcs: no Git remote configured (add one with vcs.remotes)")
	}
	for _, r := range rems.Remotes {
		if r.Name == "origin" {
			return "origin", nil
		}
	}
	return rems.Remotes[0].Name, nil
}

func combineGitOutput(stdout, stderr string) string {
	out := strings.TrimSpace(stdout)
	errOut := strings.TrimSpace(stderr)
	switch {
	case out != "" && errOut != "":
		return out + "\n" + errOut
	case errOut != "":
		return errOut
	default:
		return out
	}
}

// Push pushes branch (defaulting to current branch) to remote (defaulting to origin or first remote).
func Push(ctx context.Context, rootDir, remote, branch string, setUpstream bool) (SyncResult, error) {
	st := Status(ctx, rootDir)
	if !st.IsRepo {
		return SyncResult{}, errors.New("vcs: workspace is not a Git repository (initialize Git with vcs.init first)")
	}
	rem, err := resolveDefaultRemote(ctx, rootDir, remote)
	if err != nil {
		return SyncResult{}, err
	}
	br := strings.TrimSpace(branch)
	if br == "" {
		br = strings.TrimSpace(st.Branch)
	}
	if br == "" || br == "HEAD" || strings.HasPrefix(br, "HEAD ") {
		return SyncResult{}, errors.New("vcs: cannot push detached HEAD without specifying a branch")
	}
	cleanBr, err := sanitizeBranchName(br)
	if err != nil {
		return SyncResult{}, err
	}
	args := []string{"push"}
	if setUpstream {
		args = append(args, "--set-upstream")
	}
	args = append(args, "--", rem, cleanBr)
	stdout, stderr, err := runGitEnv(ctx, rootDir, nonInteractiveGitEnv, nil, args...)
	combined := combineGitOutput(stdout, stderr)
	if err != nil {
		msg := combined
		if msg == "" {
			msg = err.Error()
		}
		return SyncResult{}, fmt.Errorf("git push failed: %s", msg)
	}
	summary := fmt.Sprintf("Pushed %s → %s/%s", cleanBr, rem, cleanBr)
	if strings.Contains(combined, "Everything up-to-date") {
		summary = fmt.Sprintf("Everything up-to-date (%s/%s)", rem, cleanBr)
	}
	return SyncResult{
		Action:      "push",
		Remote:      rem,
		Branch:      cleanBr,
		SetUpstream: setUpstream,
		Summary:     summary,
		Output:      combined,
	}, nil
}

// Pull fetches and integrates changes from remote into the current branch.
func Pull(ctx context.Context, rootDir, remote, branch string, rebase bool) (SyncResult, error) {
	st := Status(ctx, rootDir)
	if !st.IsRepo {
		return SyncResult{}, errors.New("vcs: workspace is not a Git repository (initialize Git with vcs.init first)")
	}
	rem, err := resolveDefaultRemote(ctx, rootDir, remote)
	if err != nil {
		return SyncResult{}, err
	}
	br := strings.TrimSpace(branch)
	if br == "" {
		br = strings.TrimSpace(st.Branch)
	}
	if br != "" && br != "HEAD" && !strings.HasPrefix(br, "HEAD ") {
		cleanBr, err := sanitizeBranchName(br)
		if err != nil {
			return SyncResult{}, err
		}
		br = cleanBr
	} else {
		br = ""
	}
	args := []string{"pull"}
	if rebase {
		args = append(args, "--rebase")
	}
	args = append(args, "--", rem)
	if br != "" {
		args = append(args, br)
	}
	stdout, stderr, err := runGitEnv(ctx, rootDir, nonInteractiveGitEnv, nil, args...)
	combined := combineGitOutput(stdout, stderr)
	if err != nil {
		msg := combined
		if msg == "" {
			msg = err.Error()
		}
		return SyncResult{}, fmt.Errorf("git pull failed: %s", msg)
	}
	summary := fmt.Sprintf("Pulled from %s", rem)
	if br != "" {
		summary = fmt.Sprintf("Pulled %s/%s", rem, br)
	}
	if strings.Contains(combined, "Already up to date") {
		summary = fmt.Sprintf("Already up to date (%s)", rem)
	}
	return SyncResult{
		Action:  "pull",
		Remote:  rem,
		Branch:  br,
		Summary: summary,
		Output:  combined,
	}, nil
}

// Fetch downloads refs and objects from remote (or all remotes if remote is empty).
func Fetch(ctx context.Context, rootDir, remote string, prune bool) (SyncResult, error) {
	st := Status(ctx, rootDir)
	if !st.IsRepo {
		return SyncResult{}, errors.New("vcs: workspace is not a Git repository (initialize Git with vcs.init first)")
	}
	args := []string{"fetch"}
	if prune {
		args = append(args, "--prune")
	}
	rem := strings.TrimSpace(remote)
	if rem != "" {
		cleanRem, err := sanitizeRemoteName(rem)
		if err != nil {
			return SyncResult{}, err
		}
		rem = cleanRem
		args = append(args, "--", rem)
	} else {
		rems, err := ListRemotes(ctx, rootDir)
		if err != nil {
			return SyncResult{}, err
		}
		if len(rems.Remotes) == 0 {
			return SyncResult{}, errors.New("vcs: no Git remote configured (add one with vcs.remotes)")
		}
		args = append(args, "--all")
	}
	stdout, stderr, err := runGitEnv(ctx, rootDir, nonInteractiveGitEnv, nil, args...)
	combined := combineGitOutput(stdout, stderr)
	if err != nil {
		msg := combined
		if msg == "" {
			msg = err.Error()
		}
		return SyncResult{}, fmt.Errorf("git fetch failed: %s", msg)
	}
	targetLabel := rem
	if targetLabel == "" {
		targetLabel = "all remotes"
	}
	return SyncResult{
		Action:  "fetch",
		Remote:  rem,
		Summary: fmt.Sprintf("Fetched from %s", targetLabel),
		Output:  combined,
	}, nil
}

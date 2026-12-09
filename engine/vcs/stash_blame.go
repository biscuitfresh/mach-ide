package vcs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// StashEntry represents one entry from `git stash list`.
type StashEntry struct {
	Ref     string `json:"ref"`     // e.g. "stash@{0}"
	Index   int    `json:"index"`   // 0, 1, ...
	Branch  string `json:"branch"`  // extracted branch name if present
	Message string `json:"message"` // human-readable stash message
	Date    string `json:"date"`    // ISO-8601 author date
}

// BlameLine represents Git authorship metadata for one 1-based source line.
type BlameLine struct {
	Line      int    `json:"line"`
	Hash      string `json:"hash"`
	ShortHash string `json:"shortHash"`
	Author    string `json:"author"`
	Date      string `json:"date"` // relative or YYYY-MM-DD
	Summary   string `json:"summary"`
	Committed bool   `json:"committed"`
}

// SideBySideRow models one aligned left/right row for Mach's Side-by-Side Git Diff Viewer.
type SideBySideRow struct {
	LeftLine  int    `json:"leftLine"`  // 0 if blank spacer
	RightLine int    `json:"rightLine"` // 0 if blank spacer
	LeftText  string `json:"leftText"`
	RightText string `json:"rightText"`
	Kind      string `json:"kind"` // "equal" | "added" | "deleted" | "modified"
}

// SideBySideDiffResult carries full aligned side-by-side rows plus structured hunks.
type SideBySideDiffResult struct {
	Path       string          `json:"path"`
	Staged     bool            `json:"staged"`
	LeftLabel  string          `json:"leftLabel"`
	RightLabel string          `json:"rightLabel"`
	Rows       []SideBySideRow `json:"rows"`
	Hunks      []DiffHunk      `json:"hunks"`
}

// StashList returns all stashes in the repository ordered newest-first.
func StashList(ctx context.Context, rootDir string) ([]StashEntry, error) {
	out, stderr, err := runGit(ctx, rootDir, nil, "stash", "list", "--format=%gd%x1f%ai%x1f%gs")
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("vcs: git stash list failed: %s", msg)
	}
	entries := []StashEntry{}
	for idx, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		parts := strings.SplitN(raw, "\x1f", 3)
		if len(parts) < 3 {
			continue
		}
		ref := strings.TrimSpace(parts[0])
		date := strings.TrimSpace(parts[1])
		msg := strings.TrimSpace(parts[2])
		branch := ""
		if i := strings.Index(msg, "On "); i == 0 {
			if colon := strings.IndexByte(msg, ':'); colon > 3 {
				branch = strings.TrimSpace(msg[3:colon])
			}
		} else if i := strings.Index(msg, "WIP on "); i == 0 {
			if colon := strings.IndexByte(msg, ':'); colon > 7 {
				branch = strings.TrimSpace(msg[7:colon])
			}
		}
		entries = append(entries, StashEntry{
			Ref:     ref,
			Index:   idx,
			Branch:  branch,
			Message: msg,
			Date:    date,
		})
	}
	return entries, nil
}

// StashSave creates a new stash with an optional message and untracked-file flag.
func StashSave(ctx context.Context, rootDir, message string, includeUntracked bool) (string, error) {
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if m := strings.TrimSpace(message); m != "" {
		args = append(args, "-m", m)
	}
	out, stderr, err := runGit(ctx, rootDir, nil, args...)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(out)
		}
		return "", fmt.Errorf("vcs: git stash push failed: %s", msg)
	}
	return strings.TrimSpace(out), nil
}

func validateStashRef(ref string) (string, error) {
	clean := strings.TrimSpace(ref)
	if clean == "" {
		return "stash@{0}", nil
	}
	if !strings.HasPrefix(clean, "stash@{") || !strings.HasSuffix(clean, "}") {
		return "", fmt.Errorf("vcs: invalid stash ref %q", ref)
	}
	inner := clean[len("stash@{") : len(clean)-1]
	if _, err := strconv.Atoi(inner); err != nil {
		return "", fmt.Errorf("vcs: invalid stash index in %q", ref)
	}
	return clean, nil
}

// StashPop applies and drops a stash entry (defaults to stash@{0}).
func StashPop(ctx context.Context, rootDir, ref string) (string, error) {
	cleanRef, err := validateStashRef(ref)
	if err != nil {
		return "", err
	}
	out, stderr, err := runGit(ctx, rootDir, nil, "stash", "pop", cleanRef)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(out)
		}
		return "", fmt.Errorf("vcs: git stash pop failed: %s", msg)
	}
	return strings.TrimSpace(out), nil
}

// StashDrop removes a stash entry without applying it (defaults to stash@{0}).
func StashDrop(ctx context.Context, rootDir, ref string) (string, error) {
	cleanRef, err := validateStashRef(ref)
	if err != nil {
		return "", err
	}
	out, stderr, err := runGit(ctx, rootDir, nil, "stash", "drop", cleanRef)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(out)
		}
		return "", fmt.Errorf("vcs: git stash drop failed: %s", msg)
	}
	return strings.TrimSpace(out), nil
}

// BlameFile runs `git blame --line-porcelain` for relPath and returns per-line authorship info.
func BlameFile(ctx context.Context, rootDir, relPath string) ([]BlameLine, error) {
	clean, err := sanitizeRelPath(rootDir, relPath)
	if err != nil {
		return nil, err
	}
	out, stderr, err := runGit(ctx, rootDir, nil, "blame", "--line-porcelain", "--", clean)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("vcs: git blame failed: %s", msg)
	}
	return ParsePorcelainBlame(out), nil
}

// ParsePorcelainBlame parses `git blame --line-porcelain` output into BlameLine slices.
func ParsePorcelainBlame(raw string) []BlameLine {
	lines := strings.Split(raw, "\n")
	out := make([]BlameLine, 0)
	var cur BlameLine
	inEntry := false
	for _, ln := range lines {
		if strings.HasPrefix(ln, "\t") {
			if inEntry {
				if cur.Line == 0 {
					cur.Line = len(out) + 1
				}
				out = append(out, cur)
				cur = BlameLine{}
				inEntry = false
			}
			continue
		}
		if !inEntry {
			fields := strings.Fields(ln)
			if len(fields) >= 3 && len(fields[0]) >= 7 {
				hash := fields[0]
				finalLine, _ := strconv.Atoi(fields[2])
				committed := !strings.HasPrefix(hash, "00000000")
				short := hash
				if len(short) > 7 {
					short = short[:7]
				}
				cur = BlameLine{
					Line:      finalLine,
					Hash:      hash,
					ShortHash: short,
					Committed: committed,
				}
				inEntry = true
			}
			continue
		}
		switch {
		case strings.HasPrefix(ln, "author "):
			cur.Author = strings.TrimSpace(strings.TrimPrefix(ln, "author "))
		case strings.HasPrefix(ln, "author-time "):
			if sec, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(ln, "author-time ")), 10, 64); err == nil {
				cur.Date = time.Unix(sec, 0).UTC().Format("2006-01-02")
			}
		case strings.HasPrefix(ln, "summary "):
			cur.Summary = strings.TrimSpace(strings.TrimPrefix(ln, "summary "))
		}
	}
	return out
}

// SideBySideDiff returns aligned left/right rows and hunks for a file's working-tree or staged diff.
func SideBySideDiff(ctx context.Context, rootDir, relPath string, staged bool) (SideBySideDiffResult, error) {
	clean, err := sanitizeRelPath(rootDir, relPath)
	if err != nil {
		return SideBySideDiffResult{}, err
	}

	diffRes, err := FileDiff(ctx, rootDir, clean, staged)
	if err != nil {
		return SideBySideDiffResult{}, err
	}

	var leftLabel, rightLabel string
	var leftContent, rightContent string

	if staged {
		leftLabel = "HEAD"
		rightLabel = "Staged (Index)"
		if out, _, showErr := runGit(ctx, rootDir, nil, "show", "HEAD:"+clean); showErr == nil {
			leftContent = out
		}
		if out, _, showErr := runGit(ctx, rootDir, nil, "show", ":0:"+clean); showErr == nil {
			rightContent = out
		}
	} else {
		leftLabel = "HEAD / Index"
		rightLabel = "Working Tree"
		if out, _, showErr := runGit(ctx, rootDir, nil, "show", ":0:"+clean); showErr == nil {
			leftContent = out
		} else if out, _, showErr := runGit(ctx, rootDir, nil, "show", "HEAD:"+clean); showErr == nil {
			leftContent = out
		}
		if b, rErr := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(clean))); rErr == nil {
			rightContent = string(b)
		}
	}

	rows := BuildSideBySideRows(leftContent, rightContent, diffRes.Hunks)
	return SideBySideDiffResult{
		Path:       clean,
		Staged:     staged,
		LeftLabel:  leftLabel,
		RightLabel: rightLabel,
		Rows:       rows,
		Hunks:      diffRes.Hunks,
	}, nil
}

// BuildSideBySideRows aligns left and right file contents using parsed unified diff hunks.
func BuildSideBySideRows(leftContent, rightContent string, hunks []DiffHunk) []SideBySideRow {
	splitLines := func(s string) []string {
		if s == "" {
			return nil
		}
		s = strings.TrimSuffix(s, "\n")
		parts := strings.Split(s, "\n")
		for i := range parts {
			parts[i] = strings.TrimSuffix(parts[i], "\r")
		}
		return parts
	}
	leftLines := splitLines(leftContent)
	rightLines := splitLines(rightContent)

	if len(hunks) == 0 {
		// Untracked/new or identical file fallback.
		if len(leftLines) == 0 && len(rightLines) > 0 {
			rows := make([]SideBySideRow, 0, len(rightLines))
			for i, txt := range rightLines {
				rows = append(rows, SideBySideRow{
					RightLine: i + 1,
					RightText: txt,
					Kind:      "added",
				})
			}
			return rows
		}
		n := len(leftLines)
		if len(rightLines) > n {
			n = len(rightLines)
		}
		rows := make([]SideBySideRow, 0, n)
		for i := 0; i < n; i++ {
			var lNum, rNum int
			var lTxt, rTxt string
			if i < len(leftLines) {
				lNum = i + 1
				lTxt = leftLines[i]
			}
			if i < len(rightLines) {
				rNum = i + 1
				rTxt = rightLines[i]
			}
			kind := "equal"
			if lNum == 0 {
				kind = "added"
			} else if rNum == 0 {
				kind = "deleted"
			} else if lTxt != rTxt {
				kind = "modified"
			}
			rows = append(rows, SideBySideRow{
				LeftLine:  lNum,
				RightLine: rNum,
				LeftText:  lTxt,
				RightText: rTxt,
				Kind:      kind,
			})
		}
		return rows
	}

	var rows []SideBySideRow
	lCur := 1
	rCur := 1

	for _, h := range hunks {
		targetL := h.OldStartLine
		if targetL == 0 {
			targetL = lCur
		}
		targetR := h.NewStartLine
		if targetR == 0 {
			targetR = rCur
		}
		for lCur < targetL && rCur < targetR && lCur <= len(leftLines) && rCur <= len(rightLines) {
			rows = append(rows, SideBySideRow{
				LeftLine:  lCur,
				RightLine: rCur,
				LeftText:  leftLines[lCur-1],
				RightText: rightLines[rCur-1],
				Kind:      "equal",
			})
			lCur++
			rCur++
		}

		// Parse hunk lines, pairing consecutive `-` and `+` blocks as modified rows.
		hunkLines := strings.Split(strings.TrimSuffix(h.PatchText, "\n"), "\n")
		var delBuf []SideBySideRow
		var addBuf []SideBySideRow
		flushPaired := func() {
			n := len(delBuf)
			if len(addBuf) > n {
				n = len(addBuf)
			}
			for i := 0; i < n; i++ {
				hasD := i < len(delBuf)
				hasA := i < len(addBuf)
				switch {
				case hasD && hasA:
					rows = append(rows, SideBySideRow{
						LeftLine:  delBuf[i].LeftLine,
						RightLine: addBuf[i].RightLine,
						LeftText:  delBuf[i].LeftText,
						RightText: addBuf[i].RightText,
						Kind:      "modified",
					})
				case hasD:
					rows = append(rows, delBuf[i])
				default:
					rows = append(rows, addBuf[i])
				}
			}
			delBuf = delBuf[:0]
			addBuf = addBuf[:0]
		}

		for _, hl := range hunkLines {
			if strings.HasPrefix(hl, "@@") || strings.HasPrefix(hl, `\ No newline`) {
				continue
			}
			if strings.HasPrefix(hl, "-") {
				delBuf = append(delBuf, SideBySideRow{
					LeftLine: lCur,
					LeftText: strings.TrimPrefix(hl, "-"),
					Kind:     "deleted",
				})
				lCur++
			} else if strings.HasPrefix(hl, "+") {
				addBuf = append(addBuf, SideBySideRow{
					RightLine: rCur,
					RightText: strings.TrimPrefix(hl, "+"),
					Kind:      "added",
				})
				rCur++
			} else if strings.HasPrefix(hl, " ") {
				flushPaired()
				txt := strings.TrimPrefix(hl, " ")
				rows = append(rows, SideBySideRow{
					LeftLine:  lCur,
					RightLine: rCur,
					LeftText:  txt,
					RightText: txt,
					Kind:      "equal",
				})
				lCur++
				rCur++
			}
		}
		flushPaired()
	}

	// Trailing unchanged lines after the final hunk.
	for lCur <= len(leftLines) && rCur <= len(rightLines) {
		rows = append(rows, SideBySideRow{
			LeftLine:  lCur,
			RightLine: rCur,
			LeftText:  leftLines[lCur-1],
			RightText: rightLines[rCur-1],
			Kind:      "equal",
		})
		lCur++
		rCur++
	}
	if rows == nil {
		rows = []SideBySideRow{}
	}
	return rows
}

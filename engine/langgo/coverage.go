package langgo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// CoverageRequest configures a real `go test -coverprofile` execution.
type CoverageRequest struct {
	GoBinary    string `json:"goBinary,omitempty"`
	WorkingDir  string `json:"workingDir"`
	Package     string `json:"package,omitempty"`
	ProfilePath string `json:"profilePath,omitempty"` // optional existing coverprofile to parse
}

// FileCoverage holds per-line gutter coverage status and summary percentage for one file.
type FileCoverage struct {
	Path              string         `json:"path"`
	CoveredLines      []int          `json:"coveredLines"`
	UncoveredLines    []int          `json:"uncoveredLines"`
	LineStatus        map[int]string `json:"lineStatus"` // 1-based line -> "covered" | "uncovered"
	TotalStatements   int            `json:"totalStatements"`
	CoveredStatements int            `json:"coveredStatements"`
	CoveragePct       float64        `json:"coveragePct"`
}

// CoverageReport aggregates Go test coverage across files in a workspace.
type CoverageReport struct {
	Kind              string         `json:"kind"` // "go" | "flutter"
	Mode              string         `json:"mode,omitempty"`
	Package           string         `json:"package,omitempty"`
	TotalStatements   int            `json:"totalStatements"`
	CoveredStatements int            `json:"coveredStatements"`
	CoveragePct       float64        `json:"coveragePct"`
	Files             []FileCoverage `json:"files"`
	Command           string         `json:"command,omitempty"`
}

var (
	coverLineRe = regexp.MustCompile(`^(.+):(\d+)\.\d+,(\d+)\.\d+\s+(\d+)\s+(\d+)$`)
	goModNameRe = regexp.MustCompile(`(?m)^\s*module\s+(\S+)`)
)

// ParseGoCoverProfile parses a standard Go `coverprofile` document into per-file
// line coverage maps suitable for editor coverage gutters.
func ParseGoCoverProfile(modulePath, rootDir, raw string) CoverageReport {
	report := CoverageReport{
		Kind:  "go",
		Files: []FileCoverage{},
	}

	type accum struct {
		path       string
		lineStatus map[int]string
		totalStmt  int
		covStmt    int
	}
	byFile := make(map[string]*accum)

	for _, ln := range strings.Split(raw, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "mode:") {
			report.Mode = strings.TrimSpace(strings.TrimPrefix(ln, "mode:"))
			continue
		}
		m := coverLineRe.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		fileRef := m[1]
		startLine, _ := strconv.Atoi(m[2])
		endLine, _ := strconv.Atoi(m[3])
		numStmt, _ := strconv.Atoi(m[4])
		count, _ := strconv.Atoi(m[5])

		resolved := resolveCoverFilePath(modulePath, rootDir, fileRef)
		acc, ok := byFile[resolved]
		if !ok {
			acc = &accum{
				path:       resolved,
				lineStatus: make(map[int]string),
			}
			byFile[resolved] = acc
		}
		acc.totalStmt += numStmt
		report.TotalStatements += numStmt
		if count > 0 {
			acc.covStmt += numStmt
			report.CoveredStatements += numStmt
		}
		for line := startLine; line <= endLine; line++ {
			if line <= 0 {
				continue
			}
			if count > 0 {
				acc.lineStatus[line] = "covered"
			} else if acc.lineStatus[line] != "covered" {
				acc.lineStatus[line] = "uncovered"
			}
		}
	}

	paths := make([]string, 0, len(byFile))
	for p := range byFile {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, p := range paths {
		acc := byFile[p]
		var cov, uncov []int
		for ln, st := range acc.lineStatus {
			if st == "covered" {
				cov = append(cov, ln)
			} else {
				uncov = append(uncov, ln)
			}
		}
		sort.Ints(cov)
		sort.Ints(uncov)
		if cov == nil {
			cov = []int{}
		}
		if uncov == nil {
			uncov = []int{}
		}
		pct := 0.0
		if acc.totalStmt > 0 {
			pct = (float64(acc.covStmt) * 100.0) / float64(acc.totalStmt)
		}
		report.Files = append(report.Files, FileCoverage{
			Path:              acc.path,
			CoveredLines:      cov,
			UncoveredLines:    uncov,
			LineStatus:        acc.lineStatus,
			TotalStatements:   acc.totalStmt,
			CoveredStatements: acc.covStmt,
			CoveragePct:       roundOneDecimal(pct),
		})
	}
	if report.TotalStatements > 0 {
		report.CoveragePct = roundOneDecimal((float64(report.CoveredStatements) * 100.0) / float64(report.TotalStatements))
	}
	return report
}

func resolveCoverFilePath(modulePath, rootDir, fileRef string) string {
	cleanRef := filepath.ToSlash(fileRef)
	if modulePath != "" && strings.HasPrefix(cleanRef, modulePath+"/") {
		rel := strings.TrimPrefix(cleanRef, modulePath+"/")
		if rootDir != "" {
			return filepath.Clean(filepath.Join(rootDir, filepath.FromSlash(rel)))
		}
		return filepath.Clean(rel)
	}
	if !filepath.IsAbs(fileRef) && rootDir != "" {
		cand := filepath.Join(rootDir, filepath.FromSlash(cleanRef))
		if _, err := os.Stat(cand); err == nil {
			return filepath.Clean(cand)
		}
	}
	return filepath.Clean(fileRef)
}

func readGoModulePath(rootDir string) string {
	if rootDir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(rootDir, "go.mod"))
	if err != nil {
		return ""
	}
	if m := goModNameRe.FindSubmatch(b); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

func roundOneDecimal(v float64) float64 {
	return float64(int(v*10+0.5)) / 10.0
}

// RunGoCoverage executes `go test -coverprofile` (or parses ProfilePath if supplied)
// and returns a structured CoverageReport for gutter highlighting.
func RunGoCoverage(ctx context.Context, req CoverageRequest) (CoverageReport, error) {
	if strings.TrimSpace(req.WorkingDir) == "" && strings.TrimSpace(req.ProfilePath) == "" {
		return CoverageReport{}, errors.New("langgo: workingDir or profilePath is required")
	}
	modPath := readGoModulePath(req.WorkingDir)

	if strings.TrimSpace(req.ProfilePath) != "" {
		b, err := os.ReadFile(filepath.Clean(req.ProfilePath))
		if err != nil {
			return CoverageReport{}, fmt.Errorf("langgo: read coverprofile: %w", err)
		}
		rep := ParseGoCoverProfile(modPath, req.WorkingDir, string(b))
		rep.Package = req.Package
		return rep, nil
	}

	goBin := strings.TrimSpace(req.GoBinary)
	if goBin == "" {
		goBin = "go"
	}
	pkg := strings.TrimSpace(req.Package)
	if pkg == "" {
		pkg = "./..."
	}

	tmpFile, err := os.CreateTemp("", "mach-cover-*.out")
	if err != nil {
		return CoverageReport{}, err
	}
	coverPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(coverPath)

	args := []string{"test", "-coverprofile=" + coverPath, pkg}
	cmd := exec.CommandContext(ctx, goBin, args...)
	cmd.Dir = req.WorkingDir
	out, runErr := cmd.CombinedOutput()

	raw, readErr := os.ReadFile(coverPath)
	if readErr != nil || len(raw) == 0 {
		if runErr != nil {
			return CoverageReport{}, fmt.Errorf("go test -coverprofile failed: %v (%s)", runErr, strings.TrimSpace(string(out)))
		}
		return CoverageReport{}, errors.New("langgo: go test produced an empty coverage profile")
	}

	rep := ParseGoCoverProfile(modPath, req.WorkingDir, string(raw))
	rep.Package = pkg
	rep.Command = goBin + " " + strings.Join(args, " ")
	return rep, nil
}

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

// ProfileRequest configures a live Go benchmark CPU + memory profiling run.
type ProfileRequest struct {
	GoBinary   string `json:"goBinary,omitempty"`
	WorkingDir string `json:"workingDir"`
	Package    string `json:"package,omitempty"`
	Benchmark  string `json:"benchmark"`
	BenchTime  string `json:"benchTime,omitempty"` // e.g. "200ms", "50x"
	Mode       string `json:"mode,omitempty"`      // "cpu" | "mem" | "both"
}

// FlameNode represents one frame in a hierarchical CPU or memory flamegraph.
type FlameNode struct {
	Name       string      `json:"name"`
	File       string      `json:"file,omitempty"`
	Line       int         `json:"line,omitempty"`
	SelfValue  string      `json:"selfValue,omitempty"`
	TotalValue string      `json:"totalValue,omitempty"`
	SelfPct    float64     `json:"selfPct"`
	TotalPct   float64     `json:"totalPct"`
	Children   []FlameNode `json:"children,omitempty"`
}

// ProfileAnnotation attaches inline CPU/allocation profiling hints to a source line.
type ProfileAnnotation struct {
	Path       string  `json:"path"`
	Line       int     `json:"line"` // 1-based line number
	Function   string  `json:"function"`
	CPUCumPct  float64 `json:"cpuCumPct,omitempty"`
	AllocValue string  `json:"allocValue,omitempty"`
	Label      string  `json:"label"`
}

// ProfileReport holds structured flamegraph trees and per-line inline annotations.
type ProfileReport struct {
	Mode         string              `json:"mode"`
	Package      string              `json:"package"`
	Benchmark    string              `json:"benchmark"`
	Command      string              `json:"command"`
	CPUFlame     FlameNode           `json:"cpuFlame"`
	MemFlame     FlameNode           `json:"memFlame"`
	TopCPU       []FlameNode         `json:"topCpu"`
	TopMem       []FlameNode         `json:"topMem"`
	Annotations  []ProfileAnnotation `json:"annotations"`
	BenchOutput  []string            `json:"benchOutput"`
}

// Sample row from `go tool pprof -lines -top -cum`:
// `  20ms  10.00% 10.00%   80ms  40.00%  example.com/pkg.HotFunc /path/to/file.go:42`
var pprofTopLineRe = regexp.MustCompile(
	`^\s*(\S+)\s+([0-9.]+)%\s+[0-9.]+%\s+(\S+)\s+([0-9.]+)%\s+(\S+)(?:\s+(.+):(\d+))?\s*$`,
)

// ParsePprofTopLines parses `go tool pprof -lines -top -cum` output into sorted
// FlameNodes and a 2-level Flamegraph tree (root -> package/function -> line frames).
func ParsePprofTopLines(rootName, raw string) (FlameNode, []FlameNode) {
	var flat []FlameNode
	for _, ln := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		m := pprofTopLineRe.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		selfVal := m[1]
		selfPct, _ := strconv.ParseFloat(m[2], 64)
		cumVal := m[3]
		cumPct, _ := strconv.ParseFloat(m[4], 64)
		fnName := m[5]
		filePath := ""
		lineNum := 0
		if len(m) >= 8 && m[6] != "" {
			filePath = filepath.Clean(strings.TrimSpace(m[6]))
			lineNum, _ = strconv.Atoi(m[7])
		}
		flat = append(flat, FlameNode{
			Name:       fnName,
			File:       filePath,
			Line:       lineNum,
			SelfValue:  selfVal,
			TotalValue: cumVal,
			SelfPct:    roundOneDecimal(selfPct),
			TotalPct:   roundOneDecimal(cumPct),
		})
	}
	if flat == nil {
		flat = []FlameNode{}
	}

	// Group line-level samples under parent function frames for flamegraph rendering.
	byFn := make(map[string]*FlameNode)
	var fnOrder []string
	for _, node := range flat {
		parent, ok := byFn[node.Name]
		if !ok {
			copyNode := FlameNode{
				Name:       node.Name,
				File:       node.File,
				Line:       node.Line,
				SelfValue:  node.SelfValue,
				TotalValue: node.TotalValue,
				SelfPct:    node.SelfPct,
				TotalPct:   node.TotalPct,
			}
			byFn[node.Name] = &copyNode
			fnOrder = append(fnOrder, node.Name)
			parent = &copyNode
		} else {
			if node.TotalPct > parent.TotalPct {
				parent.TotalPct = node.TotalPct
				parent.TotalValue = node.TotalValue
			}
			parent.SelfPct = roundOneDecimal(parent.SelfPct + node.SelfPct)
		}
		if node.File != "" && node.Line > 0 {
			parent.Children = append(parent.Children, FlameNode{
				Name:       fmt.Sprintf("%s:%d", filepath.Base(node.File), node.Line),
				File:       node.File,
				Line:       node.Line,
				SelfValue:  node.SelfValue,
				TotalValue: node.TotalValue,
				SelfPct:    node.SelfPct,
				TotalPct:   node.TotalPct,
			})
		}
	}

	children := make([]FlameNode, 0, len(fnOrder))
	for _, k := range fnOrder {
		children = append(children, *byFn[k])
	}
	sort.Slice(children, func(i, j int) bool {
		return children[i].TotalPct > children[j].TotalPct
	})

	root := FlameNode{
		Name:     rootName,
		TotalPct: 100.0,
		Children: children,
	}
	return root, flat
}

// BuildProfileAnnotations merges CPU and memory line-level FlameNodes into
// deduplicated per-file, per-line inline editor hints.
func BuildProfileAnnotations(cpuNodes, memNodes []FlameNode) []ProfileAnnotation {
	type key struct {
		path string
		line int
	}
	merged := make(map[key]*ProfileAnnotation)

	for _, n := range cpuNodes {
		if n.File == "" || n.Line <= 0 {
			continue
		}
		k := key{path: filepath.Clean(n.File), line: n.Line}
		ann, ok := merged[k]
		if !ok {
			ann = &ProfileAnnotation{
				Path:     k.path,
				Line:     k.line,
				Function: n.Name,
			}
			merged[k] = ann
		}
		if n.TotalPct > ann.CPUCumPct {
			ann.CPUCumPct = n.TotalPct
		}
	}
	for _, n := range memNodes {
		if n.File == "" || n.Line <= 0 {
			continue
		}
		k := key{path: filepath.Clean(n.File), line: n.Line}
		ann, ok := merged[k]
		if !ok {
			ann = &ProfileAnnotation{
				Path:     k.path,
				Line:     k.line,
				Function: n.Name,
			}
			merged[k] = ann
		}
		if ann.AllocValue == "" {
			ann.AllocValue = n.TotalValue
		}
	}

	out := make([]ProfileAnnotation, 0, len(merged))
	for _, ann := range merged {
		var parts []string
		if ann.CPUCumPct > 0 {
			parts = append(parts, fmt.Sprintf("CPU %.1f%%", ann.CPUCumPct))
		}
		if ann.AllocValue != "" && ann.AllocValue != "0" {
			parts = append(parts, "alloc "+ann.AllocValue)
		}
		if len(parts) == 0 {
			continue
		}
		ann.Label = strings.Join(parts, " · ")
		out = append(out, *ann)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CPUCumPct != out[j].CPUCumPct {
			return out[i].CPUCumPct > out[j].CPUCumPct
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out
}

// ProfileBenchmark runs `go test -bench -cpuprofile -memprofile` and analyzes the
// captured pprof profiles via `go tool pprof -lines -top -cum` to produce live
// CPU/memory flamegraphs and per-line inline editor annotations.
func ProfileBenchmark(ctx context.Context, req ProfileRequest) (ProfileReport, error) {
	if strings.TrimSpace(req.WorkingDir) == "" {
		return ProfileReport{}, errors.New("langgo: workingDir is required for profiling")
	}
	bench := strings.TrimSpace(req.Benchmark)
	if bench == "" {
		bench = "."
	}
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "both"
	}
	switch mode {
	case "cpu", "mem", "both":
	default:
		return ProfileReport{}, fmt.Errorf("langgo: unsupported profile mode %q", mode)
	}
	goBin := strings.TrimSpace(req.GoBinary)
	if goBin == "" {
		goBin = "go"
	}
	pkg := strings.TrimSpace(req.Package)
	if pkg == "" {
		pkg = "."
	}
	benchTime := strings.TrimSpace(req.BenchTime)
	if benchTime == "" {
		benchTime = "250ms"
	}

	tmpDir, err := os.MkdirTemp("", "mach-pprof-*")
	if err != nil {
		return ProfileReport{}, err
	}
	defer os.RemoveAll(tmpDir)

	cpuFile := filepath.Join(tmpDir, "cpu.prof")
	memFile := filepath.Join(tmpDir, "mem.prof")

	args := []string{"test", "-run=^$", "-bench=" + bench, "-benchtime=" + benchTime, "-benchmem"}
	if mode == "cpu" || mode == "both" {
		args = append(args, "-cpuprofile="+cpuFile)
	}
	if mode == "mem" || mode == "both" {
		args = append(args, "-memprofile="+memFile)
	}
	args = append(args, pkg)

	cmd := exec.CommandContext(ctx, goBin, args...)
	cmd.Dir = req.WorkingDir
	rawBenchOut, err := cmd.CombinedOutput()
	benchLines := splitNonEmptyLines(string(rawBenchOut))
	if err != nil {
		return ProfileReport{}, fmt.Errorf("go test -bench failed: %v (%s)", err, strings.TrimSpace(string(rawBenchOut)))
	}

	report := ProfileReport{
		Mode:        mode,
		Package:     pkg,
		Benchmark:   bench,
		Command:     goBin + " " + strings.Join(args, " "),
		TopCPU:      []FlameNode{},
		TopMem:      []FlameNode{},
		Annotations: []ProfileAnnotation{},
		BenchOutput: benchLines,
	}

	if (mode == "cpu" || mode == "both") && fileNonEmpty(cpuFile) {
		pprofCmd := exec.CommandContext(ctx, goBin, "tool", "pprof", "-lines", "-top", "-cum", "-nodecount=40", cpuFile)
		pprofCmd.Dir = req.WorkingDir
		if out, pErr := pprofCmd.CombinedOutput(); pErr == nil {
			report.CPUFlame, report.TopCPU = ParsePprofTopLines("CPU ("+bench+")", string(out))
		}
	}
	if (mode == "mem" || mode == "both") && fileNonEmpty(memFile) {
		pprofCmd := exec.CommandContext(ctx, goBin, "tool", "pprof", "-alloc_space", "-lines", "-top", "-cum", "-nodecount=40", memFile)
		pprofCmd.Dir = req.WorkingDir
		if out, pErr := pprofCmd.CombinedOutput(); pErr == nil {
			report.MemFlame, report.TopMem = ParsePprofTopLines("Alloc ("+bench+")", string(out))
		}
	}

	report.Annotations = BuildProfileAnnotations(report.TopCPU, report.TopMem)
	return report, nil
}

func fileNonEmpty(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

func splitNonEmptyLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			out = append(out, t)
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

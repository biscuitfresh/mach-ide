// Command xtask enforces Mach's PhotoCraft-inspired engineering invariants:
//   - `layers`    : verifies acyclic L0..L7 package imports & CGO_ENABLED=0
//   - `parity`    : generates or checks docs/parity-checklist.md
//   - `scorecard` : generates or checks docs/scorecard.md & audits 0 dead settings
//   - `ci`        : runs layers, go vet, go test, parity --check, scorecard --check, and Flutter checks
//
// Layer: L7.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"mach.dev/engine/catalog"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

const modulePrefix = "mach.dev/"

// Registered workspace package layers. Any new package under mach.dev/ MUST be
// added here or `go run ./cmd/xtask layers` fails immediately.
var packageLayers = map[string]int{
	// L0: Foundation (zero workspace deps)
	"mach.dev/engine/text":     0,
	"mach.dev/engine/vfs":      0,
	"mach.dev/engine/protocol": 0,

	// L1: Workspace & Document Model
	"mach.dev/engine/doc":     1,
	"mach.dev/engine/project": 1,

	// L2: Core IDE Services
	"mach.dev/engine/ops":      2,
	"mach.dev/engine/syntax":   2,
	"mach.dev/engine/index":    2,
	"mach.dev/engine/vcs":      2,
	"mach.dev/engine/terminal": 2,

	// L3: Toolchain & Language Subsystems
	"mach.dev/engine/lsp":         3,
	"mach.dev/engine/dap":         3,
	"mach.dev/engine/langgo":      3,
	"mach.dev/engine/langflutter": 3,
	"mach.dev/engine/langjava":    3,
	"mach.dev/engine/polyglot":    3,

	// L4: Presentation Planner, Refactoring & Extensibility
	"mach.dev/engine/editorview": 4,
	"mach.dev/engine/refactor":   4,
	"mach.dev/engine/runengine":  4,
	"mach.dev/engine/plugins":    4,
	"mach.dev/engine/agents":     4,

	// L5: Engine Facade & Canonical Catalog
	"mach.dev/engine/catalog": 5,
	"mach.dev/engine/session": 5,

	// L6: Automation & Daemon Server
	"mach.dev/engine/automation": 6,

	// L7: Binaries & Build Verifiers
	"mach.dev/cmd/mach-cli": 7,
	"mach.dev/cmd/xtask":    7,
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "xtask failed: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println("Usage: go run ./cmd/xtask <layers|parity|scorecard|crossbuild|ci> [--check]")
		return nil
	}
	switch args[0] {
	case "layers":
		return checkLayers()
	case "parity":
		return runParity(args[1:])
	case "scorecard":
		return runScorecard(args[1:])
	case "crossbuild":
		return runCrossBuild()
	case "ci":
		return runCI()
	default:
		return fmt.Errorf("unknown xtask subcommand %q", args[0])
	}
}

type goListPkg struct {
	ImportPath string   `json:"ImportPath"`
	Imports    []string `json:"Imports"`
	CgoFiles   []string `json:"CgoFiles"`
}

func checkLayers() error {
	cmd := exec.Command("go", "list", "-json", "./engine/...", "./cmd/...")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("go list failed: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(out))
	checked := 0
	for {
		var p goListPkg
		if err := dec.Decode(&p); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		checked++
		layer, ok := packageLayers[p.ImportPath]
		if !ok {
			return fmt.Errorf("unregistered package %q: register its layer in cmd/xtask/main.go", p.ImportPath)
		}
		if len(p.CgoFiles) > 0 {
			return fmt.Errorf("package %q uses CGo (%v); CGO_ENABLED=0 is mandatory in L0-L7", p.ImportPath, p.CgoFiles)
		}
		for _, imp := range p.Imports {
			if imp == "C" {
				return fmt.Errorf("package %q imports \"C\"", p.ImportPath)
			}
			if !strings.HasPrefix(imp, modulePrefix) {
				continue
			}
			depLayer, exists := packageLayers[imp]
			if !exists {
				return fmt.Errorf("package %q imports unregistered internal package %q", p.ImportPath, imp)
			}
			if layer == 0 {
				return fmt.Errorf("L0 foundation package %q must have zero internal dependencies, found %q", p.ImportPath, imp)
			}
			if depLayer >= layer {
				return fmt.Errorf("layer violation: %s (L%d) may not import %s (L%d); dependencies must strictly point downward", p.ImportPath, layer, imp, depLayer)
			}
		}
	}
	fmt.Printf("xtask layers: OK (%d packages verified across L0..L7, CGO_ENABLED=0)\n", checked)
	return nil
}

func runParity(args []string) error {
	fs := flag.NewFlagSet("parity", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "Verify docs/parity-checklist.md is up to date")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rendered := generateParityMarkdown()
	target := filepath.Join("docs", "parity-checklist.md")
	if *checkOnly {
		existing, err := os.ReadFile(target)
		if err != nil {
			return fmt.Errorf("read %s: %w", target, err)
		}
		if strings.ReplaceAll(string(existing), "\r\n", "\n") != rendered {
			return fmt.Errorf("%s is out of date; run 'go run ./cmd/xtask parity'", target)
		}
		fmt.Println("xtask parity: OK (docs/parity-checklist.md is current)")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, []byte(rendered), 0o644); err != nil {
		return err
	}
	fmt.Printf("xtask parity: wrote %s\n", target)
	return nil
}

func generateParityMarkdown() string {
	items := catalog.Items()
	reg := session.New(vfs.NewMemFS()).Registry()

	menuOrder := []string{"File", "Edit", "View", "Navigate", "Code", "Refactor", "Run", "VCS", "Tools", "Help"}
	type counts struct{ live, total int }
	byMenu := make(map[string]*counts)
	for _, m := range menuOrder {
		byMenu[m] = &counts{}
	}

	headlessYes := 0
	windowOnly := 0
	engineGap := 0
	var unimplemented []catalog.Item
	var nonHeadless []catalog.Item

	for _, it := range items {
		c, ok := byMenu[it.Menu]
		if !ok {
			c = &counts{}
			byMenu[it.Menu] = c
			menuOrder = append(menuOrder, it.Menu)
		}
		c.total++
		_, inEngine := reg.Find(it.ID)
		if inEngine {
			c.live++
			headlessYes++
		} else if it.ExpectedReach == catalog.ReachWindow {
			c.live++ // handled by desktop window shell
			windowOnly++
			nonHeadless = append(nonHeadless, it)
		} else {
			engineGap++
			unimplemented = append(unimplemented, it)
			nonHeadless = append(nonHeadless, it)
		}
	}

	totalLive := headlessYes + windowOnly
	totalItems := len(items)
	pct := 0.0
	if totalItems > 0 {
		pct = float64(totalLive) * 100.0 / float64(totalItems)
	}

	var b strings.Builder
	b.WriteString("# Mach action & menu parity\n\n")
	b.WriteString("Generated by `go run ./cmd/xtask parity` from `engine/catalog/catalog.go` and the live `session.CommandRegistry`. Do not edit by hand.\n\n")
	fmt.Fprintf(&b, "**%d of %d catalog actions live (%.1f%%).**\n\n", totalLive, totalItems, pct)
	b.WriteString("| Menu | Live | Total | % |\n|---|---:|---:|---:|\n")
	for _, m := range menuOrder {
		c := byMenu[m]
		if c.total == 0 {
			continue
		}
		mp := int(float64(c.live)*100.0/float64(c.total) + 0.5)
		fmt.Fprintf(&b, "| %s | %d | %d | %d%% |\n", m, c.live, c.total, mp)
	}
	fmt.Fprintf(&b, "\n**Headless reach: %d yes (engine), %d no (window %d, engine-gap %d).**\n\n",
		headlessYes, windowOnly+engineGap, windowOnly, engineGap)
	b.WriteString("An item is `headless: yes` only when `session.CommandRegistry` registers its ID so `mach-cli` and `mach-cli mcp` execute it without a GUI window.\n\n")

	b.WriteString("## Not yet implemented in Engine\n\n")
	if len(unimplemented) == 0 {
		b.WriteString("All catalog engine actions are implemented.\n\n")
	} else {
		for _, it := range unimplemented {
			fmt.Fprintf(&b, "* %s (`%s`): reach: `%s`\n", strings.Join(it.MenuPath, " › "), it.ID, it.ExpectedReach)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Not headless\n\n")
	for _, it := range nonHeadless {
		reason := "desktop window / dock toggle"
		if it.ExpectedReach == catalog.ReachEngineGap {
			reason = "planned semantic command (engine-gap)"
		}
		fmt.Fprintf(&b, "* %s (`%s`): headless: `no`, reach: `%s` (%s)\n",
			strings.Join(it.MenuPath, " › "), it.ID, it.ExpectedReach, reason)
	}
	return b.String()
}

type budgetSpec struct {
	ID       string
	Scenario string
	Target   string
	MaxP95   float64
	Enforced bool
}

type baselineMetric struct {
	P50Ms float64 `json:"p50_ms"`
	P95Ms float64 `json:"p95_ms"`
	MaxMs float64 `json:"max_ms"`
	RSSMB int     `json:"rss_mb"`
}

type baselineFile struct {
	RecordedAt   string                    `json:"recorded_at"`
	Machine      string                    `json:"machine"`
	Commit       string                    `json:"commit"`
	Measurements map[string]baselineMetric `json:"measurements"`
}

type checklistItem struct {
	ID     string
	Area   string
	Title  string
	Status string
}

func runScorecard(args []string) error {
	fs := flag.NewFlagSet("scorecard", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "Verify docs/scorecard.md is current and enforced checks pass")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rendered, deadPrefs, budgetFailures, err := generateScorecardMarkdown()
	if err != nil {
		return err
	}
	if len(deadPrefs) > 0 {
		return fmt.Errorf("dead settings detected in session.Preferences (must be 0): %v", deadPrefs)
	}
	if len(budgetFailures) > 0 {
		return fmt.Errorf("enforced performance budget failures: %v", budgetFailures)
	}

	target := filepath.Join("docs", "scorecard.md")
	if *checkOnly {
		existing, err := os.ReadFile(target)
		if err != nil {
			return fmt.Errorf("read %s: %w", target, err)
		}
		if strings.ReplaceAll(string(existing), "\r\n", "\n") != rendered {
			return fmt.Errorf("%s is out of date; run 'go run ./cmd/xtask scorecard'", target)
		}
		fmt.Println("xtask scorecard: OK (docs/scorecard.md is current, 0 dead settings, enforced budgets pass)")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, []byte(rendered), 0o644); err != nil {
		return err
	}
	fmt.Printf("xtask scorecard: wrote %s\n", target)
	return nil
}

func generateScorecardMarkdown() (string, []string, []string, error) {
	budgetsRaw, err := os.ReadFile(filepath.Join("perf", "budgets.toml"))
	if err != nil {
		return "", nil, nil, err
	}
	budgets := parseBudgetsTOML(string(budgetsRaw))

	baseRaw, err := os.ReadFile(filepath.Join("perf", "baseline.json"))
	if err != nil {
		return "", nil, nil, err
	}
	var base baselineFile
	if err := json.Unmarshal(baseRaw, &base); err != nil {
		return "", nil, nil, err
	}

	checksRaw, err := os.ReadFile(filepath.Join("scorecard", "checklists.toml"))
	if err != nil {
		return "", nil, nil, err
	}
	checks := parseChecklistsTOML(string(checksRaw))

	totalPrefs, deadPrefs, err := auditPreferencesUsage()
	if err != nil {
		return "", nil, nil, err
	}

	var passBudgets, overBudgets, notRunBudgets int
	var budgetFailures []string
	for _, bg := range budgets {
		m, ok := base.Measurements[bg.ID]
		if !ok {
			notRunBudgets++
			if bg.Enforced {
				budgetFailures = append(budgetFailures, fmt.Sprintf("%s missing from perf/baseline.json", bg.ID))
			}
			continue
		}
		if m.P95Ms <= bg.MaxP95 {
			passBudgets++
		} else {
			overBudgets++
			if bg.Enforced {
				budgetFailures = append(budgetFailures, fmt.Sprintf("%s p95 %.2fms > %.2fms", bg.ID, m.P95Ms, bg.MaxP95))
			}
		}
	}

	areaOrder := []string{}
	type tally struct{ done, partial, missing int }
	byArea := make(map[string]*tally)
	for _, it := range checks {
		tl, ok := byArea[it.Area]
		if !ok {
			tl = &tally{}
			byArea[it.Area] = tl
			areaOrder = append(areaOrder, it.Area)
		}
		switch it.Status {
		case "done":
			tl.done++
		case "partial":
			tl.partial++
		default:
			tl.missing++
		}
	}

	regCount := len(session.New(vfs.NewMemFS()).Registry().List())

	var b strings.Builder
	b.WriteString("# Mach scorecard\n\n")
	b.WriteString("Generated by `go run ./cmd/xtask scorecard` from `perf/budgets.toml`, `perf/baseline.json`, `scorecard/checklists.toml`, and `engine/session/preferences.go`. Do not edit by hand (CI runs `go run ./cmd/xtask scorecard --check`).\n\n")
	b.WriteString("## Summary\n\n")
	b.WriteString("| Area | Done | Partial | Missing | Key numbers |\n|---|---:|---:|---:|---|\n")
	fmt.Fprintf(&b, "| [Performance](#performance) | %d | %d | %d | %d scenarios: %d pass, %d over budget, %d not run yet (baseline `%s`) |\n",
		passBudgets, overBudgets, notRunBudgets, len(budgets), passBudgets, overBudgets, notRunBudgets, base.RecordedAt)
	for _, area := range areaOrder {
		tl := byArea[area]
		note := ""
		if area == "Workspace & UI" {
			note = fmt.Sprintf("settings that do nothing: %d of %d (target 0)", len(deadPrefs), totalPrefs)
		} else if area == "Automation & Agents" {
			note = fmt.Sprintf("%d headless Engine commands live", regCount)
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %s |\n", area, tl.done, tl.partial, tl.missing, note)
	}

	b.WriteString("\n## Performance\n\n")
	fmt.Fprintf(&b, "Baseline: `%s` on `%s` (commit `%s`).\n\n", base.RecordedAt, base.Machine, base.Commit)
	b.WriteString("| ID | Scenario | Target | p50 ms | p95 ms | max ms | RSS | Enforced | Status |\n")
	b.WriteString("|---|---|---|---:|---:|---:|---:|---|---|\n")
	for _, bg := range budgets {
		enf := "no"
		if bg.Enforced {
			enf = "yes"
		}
		if m, ok := base.Measurements[bg.ID]; ok {
			status := "pass"
			if m.P95Ms > bg.MaxP95 {
				status = "over budget"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %.2f | %.2f | %.2f | %d MB | %s | %s |\n",
				bg.ID, bg.Scenario, bg.Target, m.P50Ms, m.P95Ms, m.MaxMs, m.RSSMB, enf, status)
		} else {
			fmt.Fprintf(&b, "| %s | %s | %s | – | – | – | – | %s | not run |\n",
				bg.ID, bg.Scenario, bg.Target, enf)
		}
	}

	b.WriteString("\n## Checklist items\n\n")
	b.WriteString("| ID | Area | Item | Status |\n|---|---|---|---|\n")
	for _, it := range checks {
		fmt.Fprintf(&b, "| `%s` | %s | %s | `%s` |\n", it.ID, it.Area, it.Title, it.Status)
	}

	return b.String(), deadPrefs, budgetFailures, nil
}

func auditPreferencesUsage() (int, []string, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, filepath.Join("engine", "session"), func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		return 0, nil, err
	}
	pkg := pkgs["session"]
	if pkg == nil {
		return 0, nil, errors.New("session package AST not found")
	}

	var prefFields []string
	reads := make(map[string]int)

	for _, file := range pkg.Files {
		for _, decl := range file.Decls {
			if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.TYPE {
				for _, sp := range gd.Specs {
					ts, ok := sp.(*ast.TypeSpec)
					if !ok || ts.Name.Name != "Preferences" {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					for _, fld := range st.Fields.List {
						for _, nm := range fld.Names {
							if nm.IsExported() {
								prefFields = append(prefFields, nm.Name)
							}
						}
					}
				}
			}
		}
	}

	// Count selector reads outside DefaultPreferences and ValidatePreferences.
	for _, file := range pkg.Files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if fn.Name.Name == "DefaultPreferences" || fn.Name.Name == "ValidatePreferences" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if ok && sel.Sel != nil {
					reads[sel.Sel.Name]++
				}
				return true
			})
		}
	}

	sort.Strings(prefFields)
	var dead []string
	for _, f := range prefFields {
		if reads[f] == 0 {
			dead = append(dead, f)
		}
	}
	return len(prefFields), dead, nil
}

func parseBudgetsTOML(src string) []budgetSpec {
	var out []budgetSpec
	var cur *budgetSpec
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "[[budget]]" {
			if cur != nil {
				out = append(out, *cur)
			}
			cur = &budgetSpec{}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := splitKV(line)
		if !ok {
			continue
		}
		switch k {
		case "id":
			cur.ID = unquoteTOML(v)
		case "scenario":
			cur.Scenario = unquoteTOML(v)
		case "target":
			cur.Target = unquoteTOML(v)
		case "max_p95_ms":
			cur.MaxP95, _ = strconv.ParseFloat(v, 64)
		case "enforced":
			cur.Enforced = (v == "true")
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

func parseChecklistsTOML(src string) []checklistItem {
	var out []checklistItem
	var cur *checklistItem
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "[[item]]" {
			if cur != nil {
				out = append(out, *cur)
			}
			cur = &checklistItem{}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := splitKV(line)
		if !ok {
			continue
		}
		switch k {
		case "id":
			cur.ID = unquoteTOML(v)
		case "area":
			cur.Area = unquoteTOML(v)
		case "title":
			cur.Title = unquoteTOML(v)
		case "status":
			cur.Status = unquoteTOML(v)
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

func splitKV(line string) (string, string, bool) {
	idx := strings.IndexByte(line, '=')
	if idx < 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:idx]), strings.TrimSpace(line[idx+1:]), true
}

func unquoteTOML(v string) string {
	s, err := strconv.Unquote(v)
	if err == nil {
		return s
	}
	return strings.Trim(v, `"'`)
}

func runCI() error {
	if err := checkLayers(); err != nil {
		return err
	}
	if err := runCmd("", map[string]string{"CGO_ENABLED": "0"}, "go", "vet", "./..."); err != nil {
		return err
	}
	if err := runCmd("", map[string]string{"CGO_ENABLED": "0"}, "go", "test", "./..."); err != nil {
		return err
	}
	if err := runParity([]string{"--check"}); err != nil {
		return err
	}
	if err := runScorecard([]string{"--check"}); err != nil {
		return err
	}

	flutterDir := filepath.Join("apps", "mach_desktop")
	if _, err := os.Stat(filepath.Join(flutterDir, "pubspec.yaml")); err == nil {
		flutterBin := resolveFlutterBin()
		if flutterBin != "" {
			if err := runCmd(flutterDir, nil, flutterBin, "analyze"); err != nil {
				return err
			}
			// Keep the frame budget isolated from parallel widget test processes.
			if err := runCmd(flutterDir, nil, flutterBin, "test", "--exclude-tags", "performance"); err != nil {
				return err
			}
			if err := runCmd(flutterDir, nil, flutterBin, "test", "test/editor_m3_test.dart", "--tags", "performance", "--reporter", "expanded"); err != nil {
				return err
			}
		}
	}
	fmt.Println("xtask ci: ALL CHECKS PASSED")
	return nil
}

func runCrossBuild() error {
	targets := [][2]string{
		{"linux", "amd64"},
		{"darwin", "arm64"},
		{"windows", "amd64"},
	}
	tmpDir, err := os.MkdirTemp("", "mach-crossbuild-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	for _, t := range targets {
		goos, goarch := t[0], t[1]
		outName := fmt.Sprintf("mach-cli-%s-%s", goos, goarch)
		if goos == "windows" {
			outName += ".exe"
		}
		outPath := filepath.Join(tmpDir, outName)
		if err := runCmd("", map[string]string{
			"CGO_ENABLED": "0",
			"GOOS":        goos,
			"GOARCH":      goarch,
		}, "go", "build", "-trimpath", "-o", outPath, "./cmd/mach-cli"); err != nil {
			return fmt.Errorf("crossbuild %s/%s failed: %w", goos, goarch, err)
		}
	}
	fmt.Println("xtask crossbuild: OK (linux/amd64, darwin/arm64, windows/amd64 built with CGO_ENABLED=0)")
	return nil
}

func resolveFlutterBin() string {
	if envBin := strings.TrimSpace(os.Getenv("FLUTTER_BIN")); envBin != "" {
		if _, err := os.Stat(envBin); err == nil {
			return envBin
		}
	}
	if p, err := exec.LookPath("flutter"); err == nil {
		return p
	}
	if root := strings.TrimSpace(os.Getenv("FLUTTER_ROOT")); root != "" {
		candidate := filepath.Join(root, "bin", "flutter")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates := []string{
			filepath.Join(home, "dev", "tools", "flutter", "bin", "flutter"),
			filepath.Join(home, "flutter", "bin", "flutter"),
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				return c
			}
		}
	}
	return ""
}

func runCmd(dir string, extraEnv map[string]string, name string, args ...string) error {
	fmt.Printf("==> %s %s\n", name, strings.Join(args, " "))
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Env = os.Environ()
	for k, v := range extraEnv {
		c.Env = append(c.Env, k+"="+v)
	}
	return c.Run()
}

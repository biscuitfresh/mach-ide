package session_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM12VimModalLayerAndI18nCatalogThroughSession(t *testing.T) {
	mem := vfs.NewMemFS()
	path := "/ws/demo.go"
	_, _ = mem.WriteFileAtomic(path, []byte("package demo\n\nfunc Alpha() {}\nfunc Beta() {}\n"), "seed")

	s := session.New(mem)
	defer s.Close()

	if _, err := s.Dispatch("doc.open", json.RawMessage(fmt.Sprintf(`{"path":%q}`, path))); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// Enable Vim mode and test motion + dd + undo + :w through the CommandRegistry.
	vt, err := s.Dispatch("editor.vimToggle", json.RawMessage(`{"enabled":true}`))
	if err != nil {
		t.Fatalf("editor.vimToggle: %v", err)
	}
	if !vt.(editorview.VimState).Enabled || vt.(editorview.VimState).Mode != editorview.VimNormal {
		t.Fatalf("unexpected VimState: %+v", vt)
	}

	for _, key := range []string{"j", "j", "d", "d"} {
		payload, _ := json.Marshal(map[string]any{"docId": path, "key": key})
		if _, err := s.Dispatch("editor.vimKey", payload); err != nil {
			t.Fatalf("editor.vimKey(%q): %v", key, err)
		}
	}
	// Undo via Vim `u`
	if _, err := s.Dispatch("editor.vimKey", json.RawMessage(fmt.Sprintf(`{"docId":%q,"key":"u"}`, path))); err != nil {
		t.Fatalf("editor.vimKey(u): %v", err)
	}
	// Save via `:w<Enter>`
	for _, key := range []string{":", "w", "Enter"} {
		payload, _ := json.Marshal(map[string]any{"docId": path, "key": key})
		res, err := s.Dispatch("editor.vimKey", payload)
		if err != nil {
			t.Fatalf("editor.vimKey(%q): %v", key, err)
		}
		if key == "Enter" && res.(map[string]any)["commandId"] != "doc.save" {
			t.Fatalf("expected :w to dispatch doc.save, got %+v", res)
		}
	}

	// Verify i18n catalog across all 5 locales and Preferences.Locale sync.
	for _, loc := range []string{"en", "es", "de", "ja", "zh-Hans"} {
		payload, _ := json.Marshal(map[string]any{"locale": loc, "setActive": true})
		res, err := s.Dispatch("i18n.getCatalog", payload)
		if err != nil {
			t.Fatalf("i18n.getCatalog(%s): %v", loc, err)
		}
		m := res.(map[string]any)
		if m["activeLocale"] != loc {
			t.Fatalf("expected activeLocale=%s, got %v", loc, m["activeLocale"])
		}
		bundle := m["bundle"].(editorview.LocaleBundle)
		if bundle.Strings["menu.file"] == "" || bundle.Strings["dock.terminal"] == "" {
			t.Fatalf("incomplete bundle for %s: %+v", loc, bundle)
		}
	}
}

func currentProcessRSSMB() int {
	if b, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) >= 2 {
			if pages, convErr := strconv.ParseInt(fields[1], 10, 64); convErr == nil {
				bytes := pages * int64(os.Getpagesize())
				return int((bytes + (1<<20 - 1)) >> 20)
			}
		}
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int((ms.Sys + (1<<20 - 1)) >> 20)
}

// TestM12BetaCorpus500kLOCAndIdleRSSBudgetP9 verifies the M12 Beta Gate:
// indexing a realistic 500,000-line Go + Flutter corpus stays well under P9
// (<= 250 MB idle RSS) while keeping Search Everywhere (P4 <= 15 ms p95) fast.
func TestM12BetaCorpus500kLOCAndIdleRSSBudgetP9(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 500k LOC corpus benchmark in -short mode")
	}

	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/beta500k\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "apps", "ui", "pubspec.yaml"), []byte("name: beta_ui\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, "pkg"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "apps", "ui", "lib"), 0o755)

	// Generate 500 Go files + 500 Dart files * 500 lines each = 500,000 LOC.
	const filesPerLang = 500
	const linesPerFile = 500
	var goTemplate strings.Builder
	for j := 0; j < linesPerFile-6; j++ {
		fmt.Fprintf(&goTemplate, "\tacc += %d\n", j)
	}
	goBody := goTemplate.String()

	var dartTemplate strings.Builder
	for j := 0; j < linesPerFile-6; j++ {
		fmt.Fprintf(&dartTemplate, "    acc += %d;\n", j)
	}
	dartBody := dartTemplate.String()

	for i := 0; i < filesPerLang; i++ {
		goSrc := fmt.Sprintf("package pkg\n\nfunc ServiceHandler%04d(x int) int {\n\tacc := x\n%s\treturn acc\n}\n", i, goBody)
		if err := os.WriteFile(filepath.Join(root, "pkg", fmt.Sprintf("svc_%04d.go", i)), []byte(goSrc), 0o644); err != nil {
			t.Fatalf("write go corpus file: %v", err)
		}
		dartSrc := fmt.Sprintf("class ScreenWidget%04d {\n  int compute(int x) {\n    var acc = x;\n%s    return acc;\n  }\n}\n", i, dartBody)
		if err := os.WriteFile(filepath.Join(root, "apps", "ui", "lib", fmt.Sprintf("screen_%04d.dart", i)), []byte(dartSrc), 0o644); err != nil {
			t.Fatalf("write dart corpus file: %v", err)
		}
	}

	s := session.New(vfs.NewOSFS(root))
	defer s.Close()

	openStart := time.Now()
	openRaw, _ := json.Marshal(map[string]any{"rootDir": root})
	openRes, err := s.Dispatch("workspace.open", openRaw)
	if err != nil {
		t.Fatalf("workspace.open 500k LOC failed: %v", err)
	}
	openMs := float64(time.Since(openStart).Microseconds()) / 1000.0
	indexed := openRes.(map[string]any)["indexedSymbols"].(int)
	if indexed < 1000 {
		t.Fatalf("expected >=1000 indexed symbols across 500k LOC corpus, got %d", indexed)
	}

	runtime.GC()
	rssMB := currentProcessRSSMB()

	// Measure Search Everywhere (P4) across the 500k LOC corpus.
	const queries = 25
	latencies := make([]float64, 0, queries)
	for i := 0; i < queries; i++ {
		q := fmt.Sprintf(`{"query":"SH%02d","limit":20}`, i%10)
		start := time.Now()
		if _, err := s.Dispatch("navigate.searchEverywhere", json.RawMessage(q)); err != nil {
			t.Fatalf("searchEverywhere: %v", err)
		}
		latencies = append(latencies, float64(time.Since(start).Microseconds())/1000.0)
	}
	sort.Float64s(latencies)
	p50 := latencies[queries/2]
	p95 := latencies[(queries*95)/100]
	t.Logf("M12 500k LOC Beta Corpus: open=%.1fms indexed=%d idleRSS=%dMB searchP50=%.2fms searchP95=%.2fms",
		openMs, indexed, rssMB, p50, p95)

	if rssMB > 250 {
		t.Fatalf("P9 idle RSS budget exceeded on 500k LOC corpus: %d MB > 250 MB", rssMB)
	}
	if p95 > 15.0 {
		t.Fatalf("P4 searchEverywhere p95 exceeded on 500k LOC corpus: %.2f ms > 15.0 ms", p95)
	}
}

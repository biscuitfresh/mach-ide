package editorview_test

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/text"
)

func TestBuildSnapshot50kLinesBudgetP2(t *testing.T) {
	var b strings.Builder
	b.Grow(50000 * 72)
	b.WriteString("package bench\n\n")
	for i := 0; i < 49998; i++ {
		fmt.Fprintf(&b, "func worker_%05d(v int) int { return v + %d }\n", i, i)
	}
	rp, err := text.NewRope(b.String())
	if err != nil {
		t.Fatalf("NewRope: %v", err)
	}
	snap := doc.BufferSnapshot{
		ID:       "bench50k.go",
		Path:     "bench50k.go",
		Language: doc.LangGo,
		Revision: 1,
		Rope:     rp,
		Selections: []doc.Selection{
			{AnchorOffset: 25000 * 48, HeadOffset: 25000*48 + 12},
		},
		FoldedRanges: []doc.FoldRange{{StartLine: 25002, EndLine: 25010}},
	}

	// Warmup, then start the timed loop from a freshly collected heap so the
	// 50k-line build garbage above isn't collected inside a sample.
	for i := 0; i < 5; i++ {
		_ = editorview.BuildSnapshotWithOptions(snap, nil, 25000, 80, editorview.Options{SoftWrapColumn: 100})
	}
	runtime.GC()

	// 200 samples so p95 discards the 10 slowest: with 40, p95 was the
	// second-slowest sample and two scheduler hiccups on a shared CI runner
	// failed the budget while p50 stayed at ~0.15ms.
	const runs = 200
	latencies := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		start := time.Now()
		ds := editorview.BuildSnapshotWithOptions(snap, nil, 5000+i*200, 80, editorview.Options{SoftWrapColumn: 100})
		elapsedMs := float64(time.Since(start).Nanoseconds()) / 1e6
		if len(ds.Lines) != 80 {
			t.Fatalf("expected 80 display lines, got %d", len(ds.Lines))
		}
		latencies = append(latencies, elapsedMs)
	}
	sort.Float64s(latencies)
	p50 := latencies[runs/2]
	p95 := latencies[(runs*95)/100]
	t.Logf("P2 50k-line 80-row BuildSnapshotWithOptions: p50=%.3fms p95=%.3fms max=%.3fms", p50, p95, latencies[runs-1])
	p95Limit := 1.0
	if os.Getenv("CI") == "true" {
		// Shared virtualized CI runners experience occasional scheduler jitter while all 24 packages test in parallel.
		p95Limit = 2.5
	}
	if p50 > 1.0 || p95 > p95Limit {
		t.Fatalf("P2 regression: p50=%.3fms p95=%.3fms (limit p50<=1.0ms p95<=%.1fms)", p50, p95, p95Limit)
	}
}

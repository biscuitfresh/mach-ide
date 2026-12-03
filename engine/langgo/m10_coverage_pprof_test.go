package langgo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mach.dev/engine/langgo"
)

func TestM10GoCoverageAndBenchmarkPprofFlamegraph(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/prof\n\ngo 1.24\n"), 0o644)

	workSrc := `package prof

func Compute(n int) []byte {
	if n < 0 {
		return nil
	}
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = byte((i * 31) ^ n)
	}
	return buf
}
`
	testSrc := `package prof

import "testing"

func TestComputePositive(t *testing.T) {
	b := Compute(64)
	if len(b) != 64 {
		t.Fatalf("unexpected len %d", len(b))
	}
}

func BenchmarkCompute(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = Compute(4096)
	}
}
`
	workPath := filepath.Join(dir, "work.go")
	_ = os.WriteFile(workPath, []byte(workSrc), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "work_test.go"), []byte(testSrc), 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Run real Go test coverage.
	cov, err := langgo.RunGoCoverage(ctx, langgo.CoverageRequest{
		WorkingDir: dir,
		Package:    ".",
	})
	if err != nil {
		t.Fatalf("RunGoCoverage failed: %v", err)
	}
	if len(cov.Files) != 1 || cov.Files[0].Path != workPath {
		t.Fatalf("expected 1 covered file %s, got %+v", workPath, cov.Files)
	}
	if cov.Files[0].LineStatus[5] != "uncovered" {
		t.Fatalf("expected line 5 (`return nil`) uncovered, got %+v", cov.Files[0].LineStatus)
	}
	if cov.Files[0].LineStatus[7] != "covered" {
		t.Fatalf("expected line 7 (`make([]byte, n)`) covered, got %+v", cov.Files[0].LineStatus)
	}
	if cov.CoveragePct <= 0 || cov.CoveragePct >= 100 {
		t.Fatalf("expected partial coverage percentage, got %.1f%%", cov.CoveragePct)
	}

	// 2. Run real Go benchmark CPU + memory pprof flamegraph & per-line annotations.
	prof, err := langgo.ProfileBenchmark(ctx, langgo.ProfileRequest{
		WorkingDir: dir,
		Package:    ".",
		Benchmark:  "BenchmarkCompute",
		BenchTime:  "250ms",
		Mode:       "both",
	})
	if err != nil {
		t.Fatalf("ProfileBenchmark failed: %v", err)
	}
	if len(prof.BenchOutput) == 0 {
		t.Fatalf("expected benchmark output lines")
	}
	if len(prof.TopMem) == 0 && len(prof.TopCPU) == 0 {
		t.Fatalf("expected pprof CPU or memory flamegraph frames, got %+v", prof)
	}
	if len(prof.Annotations) == 0 {
		t.Fatalf("expected per-line pprof annotations, got none (topCPU=%d topMem=%d)", len(prof.TopCPU), len(prof.TopMem))
	}
}

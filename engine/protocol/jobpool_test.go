package protocol_test

import (
	"sort"
	"testing"
	"time"

	"mach.dev/engine/protocol"
)

func TestJobPoolRunProgressAndCancelBudgetP10(t *testing.T) {
	pool := protocol.NewJobPool(4)
	defer pool.Close()

	// 1. Verify normal completion + progress updates.
	doneJob := pool.Submit("index", "Index sample", func(tok *protocol.CancelToken, report func(float64)) error {
		report(0.5)
		return nil
	})
	res, ok := pool.Wait(doneJob.ID, time.Second)
	if !ok || res.Status != protocol.JobCompleted || res.Progress != 1.0 {
		t.Fatalf("expected completed job with progress 1.0, got %+v (ok=%v)", res, ok)
	}

	// 2. Measure P10: Cancel background job via CancelToken until worker exits (<= 50 ms p95).
	const runs = 25
	latencies := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		started := make(chan struct{})
		j := pool.Submit("index", "Long indexing loop", func(tok *protocol.CancelToken, report func(float64)) error {
			close(started)
			deadline := time.Now().Add(5 * time.Second)
			for step := 0; time.Now().Before(deadline); step++ {
				if tok.IsCancelled() {
					return nil
				}
				if step%1024 == 0 {
					report(0.5)
				}
				time.Sleep(50 * time.Microsecond)
			}
			return nil
		})
		<-started
		t0 := time.Now()
		if _, exists := pool.Cancel(j.ID); !exists {
			t.Fatalf("Cancel(%s) returned not found", j.ID)
		}
		finalInfo, exists := pool.Wait(j.ID, 2*time.Second)
		elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
		if !exists || finalInfo.Status != protocol.JobCancelled {
			t.Fatalf("expected cancelled status, got %+v", finalInfo)
		}
		latencies = append(latencies, elapsedMs)
	}

	sort.Float64s(latencies)
	p50 := latencies[runs/2]
	p95 := latencies[(runs*95)/100]
	t.Logf("P10 CancelToken job exit latency: p50=%.3fms p95=%.3fms max=%.3fms", p50, p95, latencies[runs-1])
	if p95 > 50.0 {
		t.Fatalf("P10 budget violated: p95=%.3fms > 50.0ms", p95)
	}
}

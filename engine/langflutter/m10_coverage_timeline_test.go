package langflutter_test

import (
	"path/filepath"
	"testing"

	"mach.dev/engine/langflutter"
)

func TestM10ParseLCOVAndDartTimeline(t *testing.T) {
	lcov := `SF:lib/src/editor/code_canvas.dart
DA:10,5
DA:11,5
DA:12,0
DA:13,2
end_of_record
`
	cov := langflutter.ParseLCOV("/ws/app", lcov)
	if len(cov.Files) != 1 || cov.Files[0].Path != filepath.Clean("/ws/app/lib/src/editor/code_canvas.dart") {
		t.Fatalf("unexpected LCOV files: %+v", cov.Files)
	}
	if cov.Files[0].LineStatus[10] != "covered" || cov.Files[0].LineStatus[12] != "uncovered" {
		t.Fatalf("unexpected LCOV line statuses: %+v", cov.Files[0].LineStatus)
	}
	if cov.CoveragePct != 75.0 {
		t.Fatalf("expected 75.0%% coverage, got %.1f%%", cov.CoveragePct)
	}

	trace := `{"traceEvents":[
		{"name":"VsyncProcessCallback","ph":"X","ts":1000,"dur":2100},
		{"name":"GPURasterizer::Draw","ph":"X","ts":3200,"dur":1900},
		{"name":"VsyncProcessCallback","ph":"X","ts":16000,"dur":6400},
		{"name":"GPURasterizer::Draw","ph":"X","ts":22500,"dur":5800}
	]}`
	tl, err := langflutter.ParseDartTimeline(trace, 8.33)
	if err != nil {
		t.Fatalf("ParseDartTimeline failed: %v", err)
	}
	if tl.FrameCount != 2 || tl.JankFrames != 1 {
		t.Fatalf("expected 2 frames with 1 jank (>8.33ms), got %+v", tl)
	}
	if tl.MaxMs < 12.0 {
		t.Fatalf("expected max frame >12ms, got %.2f", tl.MaxMs)
	}
}

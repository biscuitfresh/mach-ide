package langgo_test

import (
	"testing"

	"mach.dev/engine/langgo"
)

func TestInspectSourceDiscoversMainTestsSubtestsAndTypes(t *testing.T) {
	src := `package demo

import "testing"

type Engine interface { Run() error }
type Worker struct{}

func TestSuite(t *testing.T) {
	t.Run("alpha case", func(t *testing.T) {})
	t.Run("beta case", func(t *testing.T) {})
}

func BenchmarkThroughput(b *testing.B) {}
`
	targets, stubs, err := langgo.InspectSource("demo_test.go", src)
	if err != nil {
		t.Fatalf("InspectSource: %v", err)
	}
	if len(targets) != 4 {
		t.Fatalf("targets = %+v, want 4 (TestSuite, 2 subtests, BenchmarkThroughput)", targets)
	}
	if targets[1].Kind != langgo.TargetSubtest || targets[1].Name != "TestSuite/alpha case" {
		t.Fatalf("unexpected subtest target: %+v", targets[1])
	}
	if len(stubs) < 4 {
		t.Fatalf("expected >= 4 symbol stubs, got %+v", stubs)
	}
}

package langgo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mach.dev/engine/langgo"
	"mach.dev/engine/vfs"
)

func TestM5DiscoverToolchainsAndRunSubtestJSON(t *testing.T) {
	chains := langgo.DiscoverToolchains()
	if len(chains) == 0 {
		t.Fatalf("expected at least one Go toolchain on host")
	}
	if chains[0].GoBinary == "" || chains[0].Version == "" {
		t.Fatalf("incomplete toolchain info: %+v", chains[0])
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m5demo\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	testSrc := `package m5demo

import "testing"

func TestCalc(t *testing.T) {
	t.Run("adds positive", func(t *testing.T) {
		if 2+2 != 4 {
			t.Fatal("math broken")
		}
	})
	t.Run("would fail if run", func(t *testing.T) {
		t.Fatal("should not execute when subtest filtered")
	})
}
`
	if err := os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatalf("write calc_test.go: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := langgo.ExecuteTarget(ctx, langgo.RunRequest{
		GoBinary:   chains[0].GoBinary,
		WorkingDir: dir,
		Package:    ".",
		Target:     "TestCalc/adds positive",
		Kind:       langgo.TargetSubtest,
	})
	if err != nil {
		t.Fatalf("RunTarget: %v", err)
	}
	if !res.Passed || res.ExitCode != 0 {
		t.Fatalf("expected subtest to pass without running sibling failing subtest: %+v", res)
	}
	sawSubtestPass := false
	for _, ev := range res.Events {
		if ev.Action == "pass" && ev.Test == "TestCalc/adds_positive" {
			sawSubtestPass = true
		}
	}
	if !sawSubtestPass {
		t.Fatalf("expected pass event for TestCalc/adds_positive, got %+v", res.Events)
	}
}

func TestM5FindDeclarationsAndInterfaceImplementations(t *testing.T) {
	mem := vfs.NewMemFS()
	ifaceSrc := "package store\n\ntype Engine interface {\n\tRun() error\n\tClose() error\n}\n"
	implSrc := "package store\n\ntype MemEngine struct{}\n\nfunc (m *MemEngine) Run() error { return nil }\nfunc (m *MemEngine) Close() error { return nil }\n\nfunc Use(e Engine) error { return e.Run() }\n"

	_, _ = mem.WriteFileAtomic("/ws/iface.go", []byte(ifaceSrc), "seed")
	_, _ = mem.WriteFileAtomic("/ws/impl.go", []byte(implSrc), "seed")

	// Line 7 in impl.go: `func Use(e Engine) error { return e.Run() }` -> col 12 is `Engine`.
	decls := langgo.FindDeclarations(mem, "/ws", nil, "/ws/impl.go", 7, 12)
	if len(decls) != 1 || filepath.ToSlash(decls[0].Path) != "/ws/iface.go" || decls[0].Kind != "interface" {
		t.Fatalf("expected Engine interface declaration in iface.go, got %+v", decls)
	}

	impls := langgo.FindImplementations(mem, "/ws", nil, "/ws/impl.go", 7, 12)
	if len(impls) != 1 || impls[0].Name != "MemEngine" || filepath.ToSlash(impls[0].Path) != "/ws/impl.go" {
		t.Fatalf("expected MemEngine implementation of Engine, got %+v", impls)
	}
}

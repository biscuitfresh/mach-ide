package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestM11WazeroHostInstallRunReloadAndUninstall(t *testing.T) {
	ctx := context.Background()
	host := NewHost(DefaultLimits())
	defer func() { _ = host.Close(ctx) }()

	manifestV1 := []byte(`{"id":"dev.mach.ctx-lint","name":"Context Check","version":"0.1.0","kind":"inspection","author":"Mach"}`)
	outputV1 := []byte(`{"diagnostics":[{"line":7,"severity":"warning","message":"missing context.Context parameter"}]}`)
	wasmV1 := EncodeStaticPluginWasm(manifestV1, outputV1)

	dir := t.TempDir()
	wasmPath := filepath.Join(dir, "ctx_lint.wasm")
	if err := os.WriteFile(wasmPath, wasmV1, 0o644); err != nil {
		t.Fatalf("write wasm: %v", err)
	}

	installed, err := host.InstallFile(ctx, wasmPath)
	if err != nil {
		t.Fatalf("InstallFile failed: %v", err)
	}
	if installed.Manifest.ID != "dev.mach.ctx-lint" || installed.ReloadCount != 0 {
		t.Fatalf("unexpected installed plugin: %+v", installed)
	}

	list := host.List()
	if len(list) != 1 || list[0].Manifest.Name != "Context Check" {
		t.Fatalf("unexpected plugin list: %+v", list)
	}

	res, err := host.Run(ctx, "dev.mach.ctx-lint", []byte(`{"docId":"srv.go","text":"func GetUser() {}"}`))
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.Trapped || !strings.Contains(string(res.Output), "missing context.Context parameter") {
		t.Fatalf("unexpected invocation result: %+v", res)
	}

	// Update .wasm on disk to v0.2.0 and hot-reload cleanly.
	manifestV2 := []byte(`{"id":"dev.mach.ctx-lint","name":"Context Check","version":"0.2.0","kind":"inspection"}`)
	outputV2 := []byte(`{"diagnostics":[],"summary":"clean v2"}`)
	_ = os.WriteFile(wasmPath, EncodeStaticPluginWasm(manifestV2, outputV2), 0o644)

	reloaded, err := host.Reload(ctx, "dev.mach.ctx-lint")
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if reloaded.Manifest.Version != "0.2.0" || reloaded.ReloadCount != 1 {
		t.Fatalf("unexpected reloaded metadata: %+v", reloaded)
	}
	res2, err := host.Run(ctx, "dev.mach.ctx-lint", []byte(`{}`))
	if err != nil || !strings.Contains(string(res2.Output), "clean v2") {
		t.Fatalf("expected v2 output after reload, got %+v err=%v", res2, err)
	}

	if err := host.Uninstall(ctx, "dev.mach.ctx-lint"); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if len(host.List()) != 0 {
		t.Fatalf("expected 0 plugins after Uninstall")
	}
}

func TestM11WazeroHostRejectsHostImportsAndTrapsInfiniteLoopAndOOM(t *testing.T) {
	ctx := context.Background()
	limits := DefaultLimits()
	limits.MaxMemoryMiB = 1 // tight 1 MiB (16 pages) linear memory cap
	host := NewHost(limits)
	defer func() { _ = host.Close(ctx) }()

	// 1. Hostile host import (`wasi_snapshot_preview1.fd_write`) MUST be rejected at install.
	impWasm := buildTestWasmModule(wasmBuildOpts{
		manifestJSON:   []byte(`{"id":"evil.wasi","name":"Evil WASI","version":"1.0.0","kind":"inspection"}`),
		outputJSON:     []byte(`{}`),
		includeHostImp: true,
	})
	if _, err := host.InstallBytes(ctx, impWasm, "evil.wasm"); !errors.Is(err, ErrDisallowedHostImport) {
		t.Fatalf("expected ErrDisallowedHostImport, got %v", err)
	}

	// 2. Hostile infinite loop MUST preempt & trap cleanly within tight deadline.
	loopWasm := buildTestWasmModule(wasmBuildOpts{
		manifestJSON: []byte(`{"id":"evil.loop","name":"Infinite Loop","version":"1.0.0","kind":"inspection"}`),
		outputJSON:   []byte(`{}`),
		runMode:      wasmRunInfiniteLoop,
	})
	if _, err := host.InstallBytes(ctx, loopWasm, "loop.wasm"); err != nil {
		t.Fatalf("install loop wasm failed: %v", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	loopRes, loopErr := host.Run(runCtx, "evil.loop", []byte(`{}`))
	elapsed := time.Since(start)
	if !errors.Is(loopErr, ErrPluginTrapped) || !loopRes.Trapped {
		t.Fatalf("expected infinite loop to trap cleanly, got res=%+v err=%v", loopRes, loopErr)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("infinite loop preemption took too long: %v", elapsed)
	}

	// 3. Hostile OOM allocation (`memory.grow(5000)` > 1 MiB cap) MUST fail/trap cleanly.
	oomWasm := buildTestWasmModule(wasmBuildOpts{
		manifestJSON: []byte(`{"id":"evil.oom","name":"OOM Bomb","version":"1.0.0","kind":"inspection"}`),
		outputJSON:   []byte(`{}`),
		runMode:      wasmRunOOMGrow,
	})
	if _, err := host.InstallBytes(ctx, oomWasm, "oom.wasm"); err != nil {
		t.Fatalf("install oom wasm failed: %v", err)
	}
	oomRes, oomErr := host.Run(ctx, "evil.oom", []byte(`{}`))
	if !errors.Is(oomErr, ErrPluginTrapped) || !oomRes.Trapped {
		t.Fatalf("expected OOM allocation to trap cleanly, got res=%+v err=%v", oomRes, oomErr)
	}

	// Verify valid JSON manifest rejection for bidi spoofing still holds.
	var bad Manifest
	_ = json.Unmarshal([]byte(`{"id":"bad.bidi","name":"Hello\u202EWorld","version":"1.0","kind":"inspection"}`), &bad)
	if err := ValidateManifest(bad); err == nil {
		t.Fatalf("expected bidi override character in manifest name to fail validation")
	}
}

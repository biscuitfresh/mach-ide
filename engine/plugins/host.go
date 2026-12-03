package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

var (
	ErrModuleTooLarge       = errors.New("plugins: wasm module exceeds MaxModuleBytes")
	ErrDisallowedHostImport = errors.New("plugins: module declares disallowed host imports (zero ambient authority)")
	ErrMissingABIExport     = errors.New("plugins: module missing required ABI v1 export")
	ErrUnknownPlugin        = errors.New("plugins: plugin id is not installed")
	ErrPluginTrapped        = errors.New("plugins: wasm execution trapped or exceeded resource budget")
)

const wasmPageBytes = 65536

// InstalledPlugin describes a validated, compiled `.wasm` plug-in registered in Host.
type InstalledPlugin struct {
	Manifest    Manifest  `json:"manifest"`
	SourcePath  string    `json:"sourcePath,omitempty"`
	ModuleBytes int       `json:"moduleBytes"`
	InstalledAt time.Time `json:"installedAt"`
	ReloadCount int       `json:"reloadCount"`
}

// InvocationResult is the structured output of one isolated `.wasm` plug-in call.
type InvocationResult struct {
	PluginID   string          `json:"pluginId"`
	DurationMs float64         `json:"durationMs"`
	Output     json.RawMessage `json:"output,omitempty"`
	Trapped    bool            `json:"trapped"`
	Error      string          `json:"error,omitempty"`
}

type loadedPlugin struct {
	info     InstalledPlugin
	compiled wazero.CompiledModule
}

// Host manages a pure-Go (`CGO_ENABLED=0`) wazero runtime enforcing capability-free
// execution, linear memory limits, and context/wall-clock preemption.
type Host struct {
	mu      sync.RWMutex
	limits  Limits
	rt      wazero.Runtime
	plugins map[string]*loadedPlugin
	closed  bool
}

// NewHost initializes a sandboxed wazero plug-in runtime with strict memory caps
// and context-cancellation preemption enabled.
func NewHost(limits Limits) *Host {
	if limits.MaxModuleBytes <= 0 {
		limits.MaxModuleBytes = DefaultLimits().MaxModuleBytes
	}
	if limits.MaxMemoryMiB <= 0 {
		limits.MaxMemoryMiB = DefaultLimits().MaxMemoryMiB
	}
	if limits.MaxWallClockSec <= 0 {
		limits.MaxWallClockSec = DefaultLimits().MaxWallClockSec
	}
	maxPages := uint32(limits.MaxMemoryMiB) * 16 // 16 * 64 KiB = 1 MiB
	if maxPages == 0 {
		maxPages = 16
	}
	cfg := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(maxPages).
		WithCloseOnContextDone(true)
	rt := wazero.NewRuntimeWithConfig(context.Background(), cfg)
	return &Host{
		limits:  limits,
		rt:      rt,
		plugins: make(map[string]*loadedPlugin),
	}
}

// Limits returns the sandbox resource caps enforced by this Host.
func (h *Host) Limits() Limits {
	return h.limits
}

// Close releases all compiled modules and shuts down the wazero runtime.
func (h *Host) Close(ctx context.Context) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	h.plugins = make(map[string]*loadedPlugin)
	rt := h.rt
	h.mu.Unlock()
	if rt != nil {
		return rt.Close(ctx)
	}
	return nil
}

// InstallFile loads a `.wasm` binary from disk, validates its ABI & manifest, and registers it.
func (h *Host) InstallFile(ctx context.Context, wasmPath string) (InstalledPlugin, error) {
	clean := filepath.Clean(wasmPath)
	raw, err := os.ReadFile(clean)
	if err != nil {
		return InstalledPlugin{}, err
	}
	return h.InstallBytes(ctx, raw, clean)
}

// InstallBytes compiles, validates (zero host imports, valid ABI v1 exports & manifest),
// and installs (or hot-reloads) a `.wasm` module inside the sandbox.
func (h *Host) InstallBytes(ctx context.Context, wasmBytes []byte, sourcePath string) (InstalledPlugin, error) {
	if len(wasmBytes) == 0 {
		return InstalledPlugin{}, errors.New("plugins: wasm binary is empty")
	}
	if len(wasmBytes) > h.limits.MaxModuleBytes {
		return InstalledPlugin{}, fmt.Errorf("%w: %d > %d", ErrModuleTooLarge, len(wasmBytes), h.limits.MaxModuleBytes)
	}

	h.mu.RLock()
	closed := h.closed
	rt := h.rt
	h.mu.RUnlock()
	if closed || rt == nil {
		return InstalledPlugin{}, errors.New("plugins: host is closed")
	}

	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("plugins: compile wasm: %w", err)
	}

	// Enforce zero ambient authority: reject ANY host imports when AllowHostImport is false.
	if !h.limits.AllowHostImport {
		if imps := compiled.ImportedFunctions(); len(imps) > 0 {
			_ = compiled.Close(ctx)
			modName, fnName, _ := imps[0].Import()
			return InstalledPlugin{}, fmt.Errorf("%w: %s.%s", ErrDisallowedHostImport, modName, fnName)
		}
		if mems := compiled.ImportedMemories(); len(mems) > 0 {
			_ = compiled.Close(ctx)
			return InstalledPlugin{}, fmt.Errorf("%w: imported memory", ErrDisallowedHostImport)
		}
	}

	// Verify ABI v1 exports: memory, mach_manifest, mach_run.
	exports := compiled.ExportedFunctions()
	if _, ok := exports["mach_manifest"]; !ok {
		_ = compiled.Close(ctx)
		return InstalledPlugin{}, fmt.Errorf("%w: mach_manifest", ErrMissingABIExport)
	}
	if _, ok := exports["mach_run"]; !ok {
		_ = compiled.Close(ctx)
		return InstalledPlugin{}, fmt.Errorf("%w: mach_run", ErrMissingABIExport)
	}
	if _, ok := compiled.ExportedMemories()["memory"]; !ok {
		_ = compiled.Close(ctx)
		return InstalledPlugin{}, fmt.Errorf("%w: memory", ErrMissingABIExport)
	}

	// Execute `mach_manifest` inside a short-lived sandboxed instance to extract and validate Manifest.
	manCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	manifest, err := h.readManifest(manCtx, compiled)
	if err != nil {
		_ = compiled.Close(ctx)
		return InstalledPlugin{}, err
	}
	if err := ValidateManifest(manifest); err != nil {
		_ = compiled.Close(ctx)
		return InstalledPlugin{}, err
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		_ = compiled.Close(ctx)
		return InstalledPlugin{}, errors.New("plugins: host is closed")
	}

	reloadCount := 0
	if prev, exists := h.plugins[manifest.ID]; exists {
		reloadCount = prev.info.ReloadCount + 1
		if prev.compiled != nil {
			_ = prev.compiled.Close(ctx)
		}
	}

	info := InstalledPlugin{
		Manifest:    manifest,
		SourcePath:  sourcePath,
		ModuleBytes: len(wasmBytes),
		InstalledAt: time.Now().UTC(),
		ReloadCount: reloadCount,
	}
	h.plugins[manifest.ID] = &loadedPlugin{
		info:     info,
		compiled: compiled,
	}
	return info, nil
}

// Reload re-reads a disk-installed `.wasm` plug-in and swaps its compiled module live.
func (h *Host) Reload(ctx context.Context, pluginID string) (InstalledPlugin, error) {
	h.mu.RLock()
	lp, ok := h.plugins[pluginID]
	var src string
	if ok {
		src = lp.info.SourcePath
	}
	h.mu.RUnlock()
	if !ok {
		return InstalledPlugin{}, ErrUnknownPlugin
	}
	if src == "" {
		return InstalledPlugin{}, errors.New("plugins: cannot reload in-memory plugin without sourcePath")
	}
	return h.InstallFile(ctx, src)
}

// Uninstall removes pluginID and closes its compiled module.
func (h *Host) Uninstall(ctx context.Context, pluginID string) error {
	h.mu.Lock()
	lp, ok := h.plugins[pluginID]
	if ok {
		delete(h.plugins, pluginID)
	}
	h.mu.Unlock()
	if !ok {
		return ErrUnknownPlugin
	}
	if lp.compiled != nil {
		return lp.compiled.Close(ctx)
	}
	return nil
}

// List returns all installed plug-ins sorted deterministically by manifest ID.
func (h *Host) List() []InstalledPlugin {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]InstalledPlugin, 0, len(h.plugins))
	for _, lp := range h.plugins {
		out = append(out, lp.info)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Manifest.ID < out[j].Manifest.ID
	})
	return out
}

// Run executes `mach_run(ptr, len)` on an isolated, ephemeral instance of pluginID
// bounded by wall-clock deadline and linear memory limits. Hostile infinite loops or
// OOM allocations trap cleanly without destabilizing the Engine.
func (h *Host) Run(ctx context.Context, pluginID string, inputJSON []byte) (InvocationResult, error) {
	h.mu.RLock()
	if h.closed {
		h.mu.RUnlock()
		return InvocationResult{}, errors.New("plugins: host is closed")
	}
	lp, ok := h.plugins[pluginID]
	rt := h.rt
	var compiled wazero.CompiledModule
	if ok {
		compiled = lp.compiled
	}
	h.mu.RUnlock()
	if !ok || compiled == nil {
		return InvocationResult{}, ErrUnknownPlugin
	}

	wallLimit := time.Duration(h.limits.MaxWallClockSec) * time.Second
	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, wallLimit)
		defer cancel()
	}

	start := time.Now()
	mod, err := rt.InstantiateModule(runCtx, compiled, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return InvocationResult{
			PluginID:   pluginID,
			DurationMs: elapsedMs(start),
			Trapped:    true,
			Error:      err.Error(),
		}, fmt.Errorf("%w: %v", ErrPluginTrapped, err)
	}
	defer func() { _ = mod.Close(context.Background()) }()

	mem := mod.Memory()
	if mem == nil {
		return InvocationResult{}, fmt.Errorf("%w: memory", ErrMissingABIExport)
	}

	var inPtr uint32
	inLen := uint32(len(inputJSON))
	if inLen > 0 {
		allocFn := mod.ExportedFunction("mach_alloc")
		if allocFn != nil {
			res, aErr := allocFn.Call(runCtx, uint64(inLen))
			if aErr != nil {
				return InvocationResult{
					PluginID:   pluginID,
					DurationMs: elapsedMs(start),
					Trapped:    true,
					Error:      aErr.Error(),
				}, fmt.Errorf("%w: mach_alloc: %v", ErrPluginTrapped, aErr)
			}
			inPtr = uint32(res[0])
		} else {
			// Fallback scratch region at offset 4096 if module does not export mach_alloc.
			inPtr = 4096
		}
		if !mem.Write(inPtr, inputJSON) {
			return InvocationResult{
				PluginID:   pluginID,
				DurationMs: elapsedMs(start),
				Trapped:    true,
				Error:      "input payload exceeds guest linear memory",
			}, fmt.Errorf("%w: input write out of bounds", ErrPluginTrapped)
		}
	}

	runFn := mod.ExportedFunction("mach_run")
	res, err := runFn.Call(runCtx, uint64(inPtr), uint64(inLen))
	if err != nil {
		return InvocationResult{
			PluginID:   pluginID,
			DurationMs: elapsedMs(start),
			Trapped:    true,
			Error:      err.Error(),
		}, fmt.Errorf("%w: %v", ErrPluginTrapped, err)
	}
	if len(res) == 0 {
		return InvocationResult{
			PluginID:   pluginID,
			DurationMs: elapsedMs(start),
			Output:     json.RawMessage(`{}`),
		}, nil
	}

	outBytes, err := readPackedSlice(mem, res[0])
	if err != nil {
		return InvocationResult{
			PluginID:   pluginID,
			DurationMs: elapsedMs(start),
			Trapped:    true,
			Error:      err.Error(),
		}, fmt.Errorf("%w: %v", ErrPluginTrapped, err)
	}
	if len(outBytes) == 0 {
		outBytes = []byte(`{}`)
	}
	if !json.Valid(outBytes) {
		return InvocationResult{
			PluginID:   pluginID,
			DurationMs: elapsedMs(start),
			Trapped:    true,
			Error:      "plugin returned invalid JSON",
		}, fmt.Errorf("%w: invalid JSON output", ErrPluginTrapped)
	}

	return InvocationResult{
		PluginID:   pluginID,
		DurationMs: elapsedMs(start),
		Output:     json.RawMessage(append([]byte(nil), outBytes...)),
		Trapped:    false,
	}, nil
}

func (h *Host) readManifest(ctx context.Context, compiled wazero.CompiledModule) (Manifest, error) {
	mod, err := h.rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return Manifest{}, fmt.Errorf("plugins: instantiate for manifest: %w", err)
	}
	defer func() { _ = mod.Close(context.Background()) }()

	fn := mod.ExportedFunction("mach_manifest")
	res, err := fn.Call(ctx)
	if err != nil {
		return Manifest{}, fmt.Errorf("plugins: mach_manifest trapped: %w", err)
	}
	if len(res) == 0 {
		return Manifest{}, errors.New("plugins: mach_manifest returned no pointer/length")
	}
	raw, err := readPackedSlice(mod.Memory(), res[0])
	if err != nil {
		return Manifest{}, fmt.Errorf("plugins: read manifest bytes: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("plugins: decode manifest JSON: %w", err)
	}
	return m, nil
}

func readPackedSlice(mem api.Memory, packed uint64) ([]byte, error) {
	ptr := uint32(packed >> 32)
	length := uint32(packed & 0xffffffff)
	if length == 0 {
		return nil, nil
	}
	if length > 4<<20 { // 4 MiB output cap
		return nil, fmt.Errorf("output slice %d bytes exceeds 4 MiB cap", length)
	}
	data, ok := mem.Read(ptr, length)
	if !ok {
		return nil, fmt.Errorf("out-of-bounds memory read ptr=%d len=%d", ptr, length)
	}
	return data, nil
}

func elapsedMs(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
}

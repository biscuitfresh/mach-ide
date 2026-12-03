package session_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/plugins"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM11PluginLifecycleAndMCPClientRegistrationCommands(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m11\n\ngo 1.24\n"), 0o644)
	goFile := filepath.Join(dir, "service.go")
	_ = os.WriteFile(goFile, []byte("package m11\n\nfunc Handle() {}\n"), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()

	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	openDoc, _ := json.Marshal(map[string]any{"path": goFile})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// 1. Install a real .wasm inspection plug-in from disk.
	wasmV1 := plugins.EncodeStaticPluginWasm(
		[]byte(`{"id":"dev.mach.demo-lint","name":"Demo Wasm Lint","version":"1.0.0","kind":"inspection"}`),
		[]byte(`{"diagnostics":[{"line":3,"message":"wasm inspection finding"}]}`),
	)
	wasmPath := filepath.Join(dir, "demo.wasm")
	_ = os.WriteFile(wasmPath, wasmV1, 0o644)

	installPayload, _ := json.Marshal(map[string]any{"path": wasmPath})
	instRes, err := s.Dispatch("plugin.install", installPayload)
	if err != nil {
		t.Fatalf("plugin.install file: %v", err)
	}
	if instRes.(plugins.InstalledPlugin).Manifest.ID != "dev.mach.demo-lint" {
		t.Fatalf("unexpected install result: %+v", instRes)
	}

	// 2. List installed plug-ins.
	listRes, err := s.Dispatch("plugin.list", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("plugin.list: %v", err)
	}
	if cnt, _ := listRes.(map[string]any)["count"].(int); cnt != 1 {
		t.Fatalf("expected 1 installed plugin, got %+v", listRes)
	}

	// 3. Run the installed plug-in against the open Go document inside wazero.
	runPayload, _ := json.Marshal(map[string]any{
		"id":    "dev.mach.demo-lint",
		"docId": goFile,
	})
	runRes, err := s.Dispatch("plugin.run", runPayload)
	if err != nil {
		t.Fatalf("plugin.run: %v", err)
	}
	inv := runRes.(plugins.InvocationResult)
	if inv.Trapped || !strings.Contains(string(inv.Output), "wasm inspection finding") {
		t.Fatalf("unexpected plugin.run result: %+v", inv)
	}

	// 4. Hot-reload updated .wasm from disk and verify ReloadCount == 1.
	wasmV2 := plugins.EncodeStaticPluginWasm(
		[]byte(`{"id":"dev.mach.demo-lint","name":"Demo Wasm Lint","version":"1.1.0","kind":"inspection"}`),
		[]byte(`{"diagnostics":[],"version":"1.1.0"}`),
	)
	_ = os.WriteFile(wasmPath, wasmV2, 0o644)
	reloadRes, err := s.Dispatch("plugin.reload", json.RawMessage(`{"id":"dev.mach.demo-lint"}`))
	if err != nil {
		t.Fatalf("plugin.reload: %v", err)
	}
	if reloadRes.(plugins.InstalledPlugin).ReloadCount != 1 {
		t.Fatalf("expected reloadCount=1, got %+v", reloadRes)
	}

	// 5. Install second plug-in via wasmBase64 and uninstall both cleanly.
	b64Payload, _ := json.Marshal(map[string]any{
		"wasmBase64": base64.StdEncoding.EncodeToString(plugins.EncodeStaticPluginWasm(
			[]byte(`{"id":"dev.mach.gen","name":"Code Gen","version":"0.1.0","kind":"generator"}`),
			[]byte(`{"generated":true}`),
		)),
	})
	if _, err := s.Dispatch("plugin.install", b64Payload); err != nil {
		t.Fatalf("plugin.install base64: %v", err)
	}
	if _, err := s.Dispatch("plugin.uninstall", json.RawMessage(`{"id":"dev.mach.demo-lint"}`)); err != nil {
		t.Fatalf("plugin.uninstall: %v", err)
	}

	// 6. Generate 1-click MCP client registration configs (claude-desktop, cursor, vscode).
	for _, client := range []string{"claude-desktop", "cursor", "vscode"} {
		cfgPayload, _ := json.Marshal(map[string]any{"client": client})
		cfgRes, err := s.Dispatch("ai.mcpConfig", cfgPayload)
		if err != nil {
			t.Fatalf("ai.mcpConfig(%s): %v", client, err)
		}
		m := cfgRes.(map[string]any)
		cfgJSON := m["configJson"].(string)
		if !strings.Contains(cfgJSON, "--automation-read-root") || !strings.Contains(cfgJSON, "--automation-write-root") {
			t.Fatalf("ai.mcpConfig(%s) missing mandatory root flags:\n%s", client, cfgJSON)
		}
		if m["toolCount"].(int) < 100 {
			t.Fatalf("expected >=100 MCP tools exposed, got %v", m["toolCount"])
		}
	}
}

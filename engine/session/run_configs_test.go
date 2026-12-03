package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/runengine"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestRunConfigurationsAutoAddAndCustomizePersist(t *testing.T) {
	wsRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsRoot, "go.mod"), []byte("module example.com/demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdDir := filepath.Join(wsRoot, "cmd", "hello")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello mach\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := session.New(vfs.NewOSFS(filepath.Join(wsRoot, ".mach", "history")))
	defer s.Close()

	if _, err := s.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": wsRoot})); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	// 1. Running a gutter/sidebar Go main target auto-adds it to run.listConfigurations.
	if _, err := s.Dispatch("go.runTarget", mustJSON(t, map[string]any{
		"workingDir": cmdDir,
		"package":    ".",
		"target":     "main",
		"kind":       "go.main",
	})); err != nil {
		t.Fatalf("go.runTarget: %v", err)
	}

	listRes, err := s.Dispatch("run.listConfigurations", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("run.listConfigurations: %v", err)
	}
	cfgs := listRes.([]runengine.Configuration)
	foundGutter := false
	var gutterID string
	for _, c := range cfgs {
		if c.Kind == runengine.ConfigGoBinary && strings.Contains(c.Name, "cmd/hello") {
			foundGutter = true
			gutterID = c.ID
		}
	}
	if !foundGutter {
		t.Fatalf("expected gutter Go Run config for cmd/hello in %+v", cfgs)
	}

	// 2. Customize & add a shell.command configuration with custom env.
	saveRes, err := s.Dispatch("run.saveConfiguration", mustJSON(t, map[string]any{
		"name":       "Custom Echo",
		"kind":       "shell.command",
		"workingDir": wsRoot,
		"target":     "echo $MACH_CUSTOM_GREETING",
		"env":        []string{"MACH_CUSTOM_GREETING=hi-from-custom-run"},
	}))
	if err != nil {
		t.Fatalf("run.saveConfiguration: %v", err)
	}
	savedCfg := saveRes.(map[string]any)["configuration"].(runengine.Configuration)
	if savedCfg.ID == "" || savedCfg.Name != "Custom Echo" {
		t.Fatalf("unexpected saved config: %+v", savedCfg)
	}

	// 3. Reorder so "Custom Echo" is first, gutter config second.
	if _, err := s.Dispatch("run.reorderConfigurations", mustJSON(t, map[string]any{
		"ids": []string{savedCfg.ID, gutterID},
	})); err != nil {
		t.Fatalf("run.reorderConfigurations: %v", err)
	}

	// 4. Delete the auto-synthesized "Go Tests (example.com/demo)" default config.
	if _, err := s.Dispatch("run.deleteConfiguration", mustJSON(t, map[string]any{
		"id": "go-test:example.com/demo",
	})); err != nil {
		t.Fatalf("run.deleteConfiguration: %v", err)
	}

	// 5. Execute the custom shell.command config through run.startCompound and verify env!
	if _, err := s.Dispatch("run.startCompound", mustJSON(t, map[string]any{
		"configId": savedCfg.ID,
	})); err != nil {
		t.Fatalf("run.startCompound custom shell: %v", err)
	}
	sawOutput := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		logRes, _ := s.Dispatch("run.logs", json.RawMessage(`{"since":0}`))
		if m, ok := logRes.(map[string]any); ok {
			if entries, ok := m["logs"].([]runengine.LogEntry); ok {
				for _, e := range entries {
					if strings.Contains(e.Line, "hi-from-custom-run") {
						sawOutput = true
						break
					}
				}
			}
		}
		if sawOutput {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !sawOutput {
		t.Fatalf("expected custom shell.command output with custom env")
	}

	// 6. Restart Session and reopen workspace — verify order, custom config, gutter config, and deletion persist!
	s2 := session.New(vfs.NewOSFS(filepath.Join(wsRoot, ".mach", "history")))
	defer s2.Close()
	if _, err := s2.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": wsRoot})); err != nil {
		t.Fatalf("s2 workspace.open: %v", err)
	}
	listRes2, err := s2.Dispatch("run.listConfigurations", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("s2 run.listConfigurations: %v", err)
	}
	cfgs2 := listRes2.([]runengine.Configuration)
	if len(cfgs2) != 2 {
		t.Fatalf("expected 2 persisted configs (custom + gutter, default deleted), got %d: %+v", len(cfgs2), cfgs2)
	}
	if cfgs2[0].ID != savedCfg.ID || cfgs2[1].ID != gutterID {
		t.Fatalf("expected persisted order [%s, %s], got [%s, %s]", savedCfg.ID, gutterID, cfgs2[0].ID, cfgs2[1].ID)
	}
}

package session_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"mach.dev/engine/protocol"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM4KeymapPresetsOverridesConflictsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	osfs := vfs.NewOSFS(dir)
	if _, err := osfs.WriteFileAtomic(filepath.Join(dir, "go.mod"), []byte("module example.com/km\n\ngo 1.26\n"), "seed"); err != nil {
		t.Fatalf("seed go.mod: %v", err)
	}

	s1 := session.New(osfs)
	defer s1.Close()

	openRaw, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s1.Dispatch("workspace.open", openRaw); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	// Switch to VS Code preset.
	res, err := s1.Dispatch("keymap.setPreset", json.RawMessage(`{"preset":"vscode"}`))
	if err != nil {
		t.Fatalf("keymap.setPreset: %v", err)
	}
	prof := res.(session.KeymapProfile)
	if prof.Preset != "vscode" {
		t.Fatalf("expected vscode preset, got %q", prof.Preset)
	}

	// Create an intentional shortcut conflict by binding doc.save to Ctrl+Z (same as edit.undo).
	res, err = s1.Dispatch("keymap.setBinding", json.RawMessage(`{"actionId":"doc.save","shortcut":"Ctrl+Z"}`))
	if err != nil {
		t.Fatalf("keymap.setBinding conflict: %v", err)
	}
	prof = res.(session.KeymapProfile)
	if len(prof.Conflicts) == 0 {
		t.Fatalf("expected shortcut conflict to be reported for Ctrl+Z")
	}

	// Rebind doc.save cleanly to Ctrl+Alt+S (resolves conflict).
	res, err = s1.Dispatch("keymap.setBinding", json.RawMessage(`{"actionId":"doc.save","shortcut":"Ctrl+Alt+S"}`))
	if err != nil {
		t.Fatalf("keymap.setBinding clean: %v", err)
	}
	prof = res.(session.KeymapProfile)
	if len(prof.Conflicts) != 0 {
		t.Fatalf("expected 0 conflicts after rebinding, got %+v", prof.Conflicts)
	}
	if prof.Overrides["doc.save"] != "Ctrl+Alt+S" {
		t.Fatalf("expected override Ctrl+Alt+S, got %+v", prof.Overrides)
	}

	// Simulate fresh IDE session restart and verify .mach/keymap.json loaded.
	s2 := session.New(vfs.NewOSFS(dir))
	defer s2.Close()
	if _, err := s2.Dispatch("workspace.open", openRaw); err != nil {
		t.Fatalf("s2 workspace.open: %v", err)
	}
	gotRes, err := s2.Dispatch("keymap.get", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("s2 keymap.get: %v", err)
	}
	got := gotRes.(session.KeymapProfile)
	if got.Preset != "vscode" || got.Overrides["doc.save"] != "Ctrl+Alt+S" {
		t.Fatalf("expected persisted keymap after restart, got %+v", got)
	}

	// Verify Eclipse preset (and all presets) have zero default conflicts and Eclipse bindings persist.
	for _, presetName := range []string{"intellij", "vscode", "macos", "eclipse"} {
		sClean := session.New(vfs.NewMemFS())
		rawP, err := sClean.Dispatch("keymap.setPreset", mustJSON(t, map[string]any{"preset": presetName}))
		if err != nil {
			sClean.Close()
			t.Fatalf("keymap.setPreset(%s): %v", presetName, err)
		}
		p := rawP.(session.KeymapProfile)
		if len(p.Conflicts) != 0 {
			sClean.Close()
			t.Fatalf("preset %q has default conflicts: %+v", presetName, p.Conflicts)
		}
		if presetName == "eclipse" {
			found := map[string]string{}
			for _, b := range p.Bindings {
				found[b.ActionID] = b.Shortcut
			}
			if found["editor.deleteLine"] != "Ctrl+D" || found["edit.redo"] != "Ctrl+Y" || found["navigate.searchEverywhere"] != "Ctrl+3" {
				sClean.Close()
				t.Fatalf("unexpected Eclipse shortcuts: %+v", found)
			}
		}
		sClean.Close()
	}
}

func TestM4BackgroundJobPoolStartListAndCancel(t *testing.T) {
	dir := t.TempDir()
	osfs := vfs.NewOSFS(dir)
	if _, err := osfs.WriteFileAtomic(filepath.Join(dir, "go.mod"), []byte("module example.com/jobs\n\ngo 1.26\n"), "seed"); err != nil {
		t.Fatalf("seed go.mod: %v", err)
	}
	for i := 0; i < 60; i++ {
		p := filepath.Join(dir, fmt.Sprintf("pkg_%02d.go", i))
		src := fmt.Sprintf("package jobs\n\nfunc Worker%02d() int { return %d }\n", i, i)
		if _, err := osfs.WriteFileAtomic(p, []byte(src), "seed"); err != nil {
			t.Fatalf("seed file: %v", err)
		}
	}

	s := session.New(osfs)
	defer s.Close()
	openRaw, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openRaw); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	startRes, err := s.Dispatch("jobs.startIndex", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("jobs.startIndex: %v", err)
	}
	job := startRes.(protocol.JobInfo)
	if job.ID == "" || job.Kind != "index" {
		t.Fatalf("unexpected JobInfo: %+v", job)
	}
	done, ok := s.JobPool().Wait(job.ID, 5*time.Second)
	if !ok || done.Status != protocol.JobCompleted {
		t.Fatalf("expected completed index job, got %+v (ok=%v)", done, ok)
	}

	listRes, err := s.Dispatch("jobs.list", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("jobs.list: %v", err)
	}
	lm := listRes.(map[string]any)
	if lm["count"].(int) < 1 {
		t.Fatalf("expected >= 1 tracked job, got %+v", lm)
	}

	// Verify cooperative cancellation via jobs.cancel command.
	started := make(chan struct{})
	longJob := s.JobPool().Submit("index", "Cancellable scan", func(tok *protocol.CancelToken, report func(float64)) error {
		close(started)
		for !tok.IsCancelled() {
			time.Sleep(100 * time.Microsecond)
		}
		return nil
	})
	<-started
	cancelRaw, _ := json.Marshal(map[string]any{"jobId": longJob.ID})
	if _, err := s.Dispatch("jobs.cancel", cancelRaw); err != nil {
		t.Fatalf("jobs.cancel: %v", err)
	}
	finalInfo, ok := s.JobPool().Wait(longJob.ID, 2*time.Second)
	if !ok || finalInfo.Status != protocol.JobCancelled {
		t.Fatalf("expected cancelled job, got %+v", finalInfo)
	}
	if finalInfo.CancelLatencyMs > 50.0 {
		t.Fatalf("cancel latency %.3fms exceeded 50ms budget", finalInfo.CancelLatencyMs)
	}
}

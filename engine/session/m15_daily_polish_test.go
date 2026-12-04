package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/refactor"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestWorkspaceStatePersistsTabsAcrossRestarts(t *testing.T) {
	wsRoot := t.TempDir()
	mainGo := filepath.Join(wsRoot, "main.go")
	helperGo := filepath.Join(wsRoot, "helper.go")
	if err := os.WriteFile(filepath.Join(wsRoot, "go.mod"), []byte("module example.com/tabs\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainGo, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperGo, []byte("package main\n\nfunc helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s1 := session.New(vfs.NewOSFS(filepath.Join(wsRoot, ".mach", "history")))
	defer s1.Close()
	if _, err := s1.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": wsRoot})); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	if _, err := s1.Dispatch("workspace.saveState", mustJSON(t, map[string]any{
		"openFiles": []map[string]any{
			{"path": mainGo, "line": 2, "col": 5},
			{"path": helperGo, "line": 2, "col": 1},
		},
		"activePath": helperGo,
	})); err != nil {
		t.Fatalf("workspace.saveState: %v", err)
	}

	// Brand new Session restart must restore the exact open tabs & active file!
	s2 := session.New(vfs.NewOSFS(filepath.Join(wsRoot, ".mach", "history")))
	defer s2.Close()
	if _, err := s2.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": wsRoot})); err != nil {
		t.Fatalf("s2 workspace.open: %v", err)
	}
	raw, err := s2.Dispatch("workspace.getState", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("workspace.getState: %v", err)
	}
	st := raw.(session.WorkspaceState)
	if len(st.OpenFiles) != 2 || st.ActivePath != helperGo {
		t.Fatalf("unexpected restored WorkspaceState: %+v", st)
	}
	if st.OpenFiles[0].Path != mainGo || st.OpenFiles[0].Line != 2 || st.OpenFiles[0].Col != 5 {
		t.Fatalf("unexpected first tab state: %+v", st.OpenFiles[0])
	}
}

func TestGoSaveOrganizesImportsAndContextActionQuickFix(t *testing.T) {
	mem := vfs.NewMemFS()
	src := "package main\n\nimport \"os\"\n\nfunc main() {\n\tfmt.Println(strings.ToUpper(\"mach\"))\n}\n"
	if _, err := mem.WriteFileAtomic("/ws/app.go", []byte(src), "seed"); err != nil {
		t.Fatal(err)
	}

	s := session.New(mem)
	defer s.Close()
	if _, err := s.Dispatch("doc.open", json.RawMessage(`{"path":"/ws/app.go"}`)); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// 1. Alt+Enter contextActions should discover "go.organizeImports".
	ctxRes, err := s.Dispatch("code.contextActions", json.RawMessage(`{"docId":"/ws/app.go","line":2,"col":0}`))
	if err != nil {
		t.Fatalf("code.contextActions: %v", err)
	}
	actions := ctxRes.(map[string]any)["actions"].([]refactor.ContextAction)
	found := false
	for _, a := range actions {
		if a.ID == "go.organizeImports" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected go.organizeImports in contextActions, got %+v", actions)
	}

	// 2. Applying quick fix organizes imports and supports single-step undo.
	if _, err := s.Dispatch("code.contextActions", json.RawMessage(`{"docId":"/ws/app.go","applyActionId":"go.organizeImports"}`)); err != nil {
		t.Fatalf("apply go.organizeImports: %v", err)
	}
	snap := mustSnapshot(t, s, "/ws/app.go")
	got := snapshotText(snap)
	if strings.Contains(got, "\"os\"") || !strings.Contains(got, "\"fmt\"") || !strings.Contains(got, "\"strings\"") {
		t.Fatalf("expected unused os removed and fmt/strings added, got:\n%s", got)
	}
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("undo quickfix: %v", err)
	}

	// 3. doc.save with FormatOnSave automatically organizes imports & formats!
	if _, err := s.Dispatch("doc.save", json.RawMessage(`{"docId":"/ws/app.go"}`)); err != nil {
		t.Fatalf("doc.save: %v", err)
	}
	savedBytes, err := mem.ReadFile("/ws/app.go", 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	saved := string(savedBytes)
	if strings.Contains(saved, "\"os\"") || !strings.Contains(saved, "\"fmt\"") || !strings.Contains(saved, "\"strings\"") {
		t.Fatalf("expected doc.save to organize imports, got:\n%s", saved)
	}
}

func TestCompletionRanksMostProbableAndDotMembersFirst(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	defer s.Close()

	// 1. Typing `fmt.` should suggest Println first, and `fmt.Sp` should rank Sprintf #1!
	if _, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"main.go","language":"go","text":"package main\nfunc main() {\n\tfmt.\n}\n"}`)); err != nil {
		t.Fatalf("seed main.go: %v", err)
	}
	resDot, err := s.Dispatch("code.complete", json.RawMessage(`{"docId":"main.go","line":2,"col":5}`))
	if err != nil {
		t.Fatalf("code.complete fmt.: %v", err)
	}
	itemsDot := resDot.(map[string]any)["items"].([]session.CompletionCandidate)
	if len(itemsDot) == 0 || itemsDot[0].Label != "Println" {
		t.Fatalf("expected fmt. top completion to be Println, got %+v", itemsDot)
	}

	// Keep typing `Sp` after `fmt.` -> Sprintf must become #1!
	if _, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"main2.go","language":"go","text":"package main\nfunc main() {\n\tfmt.Sp\n}\n"}`)); err != nil {
		t.Fatalf("seed main2.go: %v", err)
	}
	resSp, err := s.Dispatch("code.complete", json.RawMessage(`{"docId":"main2.go","line":2,"col":7}`))
	if err != nil {
		t.Fatalf("code.complete fmt.Sp: %v", err)
	}
	itemsSp := resSp.(map[string]any)["items"].([]session.CompletionCandidate)
	if len(itemsSp) == 0 || itemsSp[0].Label != "Sprintf" {
		t.Fatalf("expected fmt.Sp top completion to be Sprintf, got %+v", itemsSp)
	}
}

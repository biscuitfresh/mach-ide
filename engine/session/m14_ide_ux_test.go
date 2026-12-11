package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM14CodeCompleteHoverAndLiveSquiggleDiagnostics(t *testing.T) {
	tmp := t.TempDir()
	fsys := vfs.NewOSFS(filepath.Join(tmp, ".mach", "history"))
	if _, err := fsys.WriteFileAtomic(filepath.Join(tmp, "go.mod"), []byte("module example.com/m14\n\ngo 1.24\n"), "seed"); err != nil {
		t.Fatalf("seed go.mod: %v", err)
	}
	goFile := filepath.Join(tmp, "service.go")
	goSrc := "package main\n\n// ComputeScore calculates the weighted ranking score.\nfunc ComputeScore(base int) int {\n\treturn base * 2\n}\n\nfunc caller() int {\n\treturn Comp\n}\n"
	if _, err := fsys.WriteFileAtomic(goFile, []byte(goSrc), "seed"); err != nil {
		t.Fatalf("seed service.go: %v", err)
	}

	s := session.New(fsys)
	defer s.Close()
	if _, err := s.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": tmp})); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": goFile})); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// 1. Code completion on prefix `Comp` at line 8 (`\treturn Comp`, col 12) returns `ComputeScore`.
	rawComp, err := s.Dispatch("code.complete", mustJSON(t, map[string]any{
		"docId": goFile,
		"line":  8,
		"col":   12,
	}))
	if err != nil {
		t.Fatalf("code.complete: %v", err)
	}
	compMap := rawComp.(map[string]any)
	if compMap["prefix"].(string) != "Comp" {
		t.Fatalf("expected prefix 'Comp', got %q", compMap["prefix"])
	}
	items := compMap["items"].([]session.CompletionCandidate)
	foundCompute := false
	for _, it := range items {
		if it.Label == "ComputeScore" {
			foundCompute = true
			break
		}
	}
	if !foundCompute {
		t.Fatalf("expected ComputeScore in completions, got %+v", items)
	}

	// 2. Hover on `ComputeScore` at line 3 returns signature + doc comment.
	rawHover, err := s.Dispatch("code.hover", mustJSON(t, map[string]any{
		"docId": goFile,
		"line":  3,
		"col":   8,
	}))
	if err != nil {
		t.Fatalf("code.hover: %v", err)
	}
	hoverMap := rawHover.(map[string]any)
	if hoverMap["symbol"].(string) != "ComputeScore" {
		t.Fatalf("expected hover symbol ComputeScore, got %+v", hoverMap)
	}
	if !strings.Contains(hoverMap["signature"].(string), "func ComputeScore(base int) int") {
		t.Fatalf("expected signature in hover, got %+v", hoverMap)
	}
	if !strings.Contains(hoverMap["documentation"].(string), "weighted ranking score") {
		t.Fatalf("expected doc comment in hover, got %+v", hoverMap)
	}

	// 3. Introduce a Go syntax error -> live go/parser diagnostic appears in BOTH displaySnapshot squiggles & workspace.problems!
	badFile := filepath.Join(tmp, "broken.go")
	if _, err := fsys.WriteFileAtomic(badFile, []byte("package main\n\nfunc Broken() {\n\tx := 1 +\n}\n"), "seed"); err != nil {
		t.Fatalf("seed broken.go: %v", err)
	}
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": badFile})); err != nil {
		t.Fatalf("doc.open broken.go: %v", err)
	}
	rawSnap, err := s.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{
		"docId":     badFile,
		"startLine": 0,
		"maxLines":  20,
	}))
	if err != nil {
		t.Fatalf("editor.displaySnapshot: %v", err)
	}
	ds := rawSnap.(editorview.EditorDisplaySnapshot)
	diagCount := 0
	for _, row := range ds.Lines {
		diagCount += len(row.Diagnostics)
	}
	if diagCount == 0 {
		t.Fatalf("expected live DiagnosticSpan squiggles in EditorDisplaySnapshot for syntax error")
	}

	rawProb, err := s.Dispatch("workspace.problems", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("workspace.problems: %v", err)
	}
	if rawProb.(map[string]any)["errors"].(int) == 0 {
		t.Fatalf("expected >=1 error in workspace.problems, got %+v", rawProb)
	}

	// 4. Dart fallback completion includes Flutter widgets.
	if _, err := s.Dispatch("doc.newScratch", mustJSON(t, map[string]any{
		"id":       "widget.dart",
		"language": "dart",
		"text":     "class MyCard extends State\n",
	})); err != nil {
		t.Fatalf("doc.newScratch dart: %v", err)
	}
	rawDart, err := s.Dispatch("code.complete", mustJSON(t, map[string]any{
		"docId": "widget.dart",
		"line":  0,
		"col":   26,
	}))
	if err != nil {
		t.Fatalf("code.complete dart: %v", err)
	}
	dartItems := rawDart.(map[string]any)["items"].([]session.CompletionCandidate)
	foundWidget := false
	for _, it := range dartItems {
		if it.Label == "StatelessWidget" || it.Label == "StatefulWidget" {
			foundWidget = true
			break
		}
	}
	if !foundWidget {
		t.Fatalf("expected StatelessWidget/StatefulWidget in Dart completions, got %+v", dartItems)
	}
}

func TestWorkspaceSwitchClearsOldProblemsDocsAndSymbols(t *testing.T) {
	wsA := t.TempDir()
	wsB := t.TempDir()

	// Project A has a Go file with a syntax error and a distinct symbol.
	if err := os.WriteFile(filepath.Join(wsA, "go.mod"), []byte("module example.com/proja\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	brokenA := filepath.Join(wsA, "broken_a.go")
	if err := os.WriteFile(brokenA, []byte("package proja\n\nfunc OldProjectSymbolOnlyInA() {\n\tif (\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Project B is completely clean with its own symbol.
	if err := os.WriteFile(filepath.Join(wsB, "go.mod"), []byte("module example.com/projb\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanB := filepath.Join(wsB, "clean_b.go")
	if err := os.WriteFile(cleanB, []byte("package projb\n\nfunc FreshSymbolInB() int { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := session.New(vfs.NewOSFS(filepath.Join(wsA, ".mach", "history")))
	defer s.Close()

	// 1. Open Project A and open broken_a.go -> Problems reports >= 1 error.
	if _, err := s.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": wsA})); err != nil {
		t.Fatalf("workspace.open A: %v", err)
	}
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": brokenA})); err != nil {
		t.Fatalf("doc.open broken_a.go: %v", err)
	}
	probA, err := s.Dispatch("workspace.problems", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("workspace.problems A: %v", err)
	}
	if probA.(map[string]any)["errors"].(int) == 0 {
		t.Fatalf("expected >=1 error in Project A before switch, got %+v", probA)
	}

	// 2. Switch to Project B -> old open docs, problems, and symbols from Project A MUST be gone.
	if _, err := s.Dispatch("workspace.open", mustJSON(t, map[string]any{"rootDir": wsB})); err != nil {
		t.Fatalf("workspace.open B: %v", err)
	}
	probB, err := s.Dispatch("workspace.problems", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("workspace.problems B: %v", err)
	}
	if probB.(map[string]any)["total"].(int) != 0 {
		t.Fatalf("expected 0 problems after switching to clean Project B, got %+v", probB)
	}

	// Open clean_b.go and verify Problems stays 0 and StubIndex no longer contains OldProjectSymbolOnlyInA.
	if _, err := s.Dispatch("doc.open", mustJSON(t, map[string]any{"path": cleanB})); err != nil {
		t.Fatalf("doc.open clean_b.go: %v", err)
	}
	probBAfterOpen, err := s.Dispatch("workspace.problems", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("workspace.problems B after open: %v", err)
	}
	if probBAfterOpen.(map[string]any)["total"].(int) != 0 {
		t.Fatalf("expected 0 problems for clean_b.go, got %+v", probBAfterOpen)
	}

	searchOld, err := s.Dispatch("navigate.searchEverywhere", mustJSON(t, map[string]any{"query": "OldProjectSymbolOnlyInA"}))
	if err != nil {
		t.Fatalf("searchEverywhere: %v", err)
	}
	rawJSON, _ := json.Marshal(searchOld)
	if strings.Contains(string(rawJSON), "OldProjectSymbolOnlyInA") {
		t.Fatalf("expected OldProjectSymbolOnlyInA to be cleared on workspace switch, got %s", string(rawJSON))
	}
}

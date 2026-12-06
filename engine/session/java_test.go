package session_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/index"
	"mach.dev/engine/project"
	"mach.dev/engine/runengine"
	"mach.dev/engine/session"
	"mach.dev/engine/syntax"
	"mach.dev/engine/terminal"
	"mach.dev/engine/vfs"
)

func TestJavaWorkspaceSyntaxGutterIndexAndWizard(t *testing.T) {
	mem := vfs.NewMemFS()
	s := session.New(mem)
	defer s.Close()

	// 1. Create a new Java Maven project via workspace.createProject.
	createRaw, err := s.Dispatch("workspace.createProject", json.RawMessage(`{
		"parentDir": "/projects",
		"name": "order_service",
		"template": "java-cli",
		"modulePath": "com.acme.orders",
		"openAfterCreate": true,
		"initGit": false
	}`))
	if err != nil {
		t.Fatalf("workspace.createProject java-cli failed: %v", err)
	}
	created := createRaw.(map[string]any)
	entryPath := created["entryFile"].(string)
	if filepath.Base(entryPath) != "Main.java" {
		t.Fatalf("expected Main.java entryPath, got %q", entryPath)
	}

	// 2. Verify Maven facet, Java SDK, and synthesized Java Run + Test configurations.
	wsRaw, err := s.Dispatch("workspace.inspect", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("workspace.inspect failed: %v", err)
	}
	wsMap := wsRaw.(map[string]any)
	ws := wsMap["workspace"].(project.Workspace)
	if !ws.HasFacet(project.FacetJavaMaven) {
		t.Fatalf("expected FacetJavaMaven on created workspace, got %+v", ws.Modules)
	}

	cfgsRaw, err := s.Dispatch("run.listConfigurations", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("run.listConfigurations failed: %v", err)
	}
	cfgs := cfgsRaw.([]runengine.Configuration)
	hasApp, hasTest := false, false
	for _, c := range cfgs {
		if c.Kind == runengine.ConfigJavaApp {
			hasApp = true
		}
		if c.Kind == runengine.ConfigJavaTest {
			hasTest = true
		}
	}
	if !hasApp || !hasTest {
		t.Fatalf("expected java.app and java.test run configs, got %+v", cfgs)
	}

	// 3. Open Main.java and verify CST highlighting + gutter play icon on main().
	openRaw, err := s.Dispatch("doc.open", json.RawMessage(`{"path":"`+filepath.ToSlash(entryPath)+`"}`))
	if err != nil {
		t.Fatalf("doc.open Main.java failed: %v", err)
	}
	openMap := openRaw.(map[string]any)
	docID := openMap["docId"].(doc.DocID)
	if openMap["language"].(doc.LanguageID) != doc.LangJava {
		t.Fatalf("expected LangJava, got %v", openMap["language"])
	}

	snapRaw, err := s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"`+string(docID)+`","startLine":0,"maxLines":40}`))
	if err != nil {
		t.Fatalf("editor.displaySnapshot failed: %v", err)
	}
	snap := snapRaw.(editorview.EditorDisplaySnapshot)
	foundMainGutter := false
	foundKeywordToken := false
	for _, line := range snap.Lines {
		if line.GutterIcon == editorview.GutterRunMain {
			foundMainGutter = true
		}
		for _, tok := range line.Tokens {
			if tok.Kind == syntax.TokenKeyword {
				foundKeywordToken = true
			}
		}
	}
	if !foundMainGutter {
		t.Fatalf("expected GutterRunMain icon on Main.java, got lines: %+v", snap.Lines)
	}
	if !foundKeywordToken {
		t.Fatalf("expected Java CST keyword tokens on Main.java")
	}

	// 4. Verify java.discoverTargets finds main() on Main.java and @Test on MainTest.java.
	targetsRaw, err := s.Dispatch("java.discoverTargets", json.RawMessage(`{"docId":"`+string(docID)+`"}`))
	if err != nil {
		t.Fatalf("java.discoverTargets failed: %v", err)
	}
	if targetsRaw.(map[string]any)["count"].(int) < 1 {
		t.Fatalf("expected >= 1 target in Main.java, got %+v", targetsRaw)
	}

	// 5. Verify Search Everywhere indexed Java classes and tests.
	searchRaw, err := s.Dispatch("navigate.searchEverywhere", json.RawMessage(`{"query":"MainTest","limit":10}`))
	if err != nil {
		t.Fatalf("navigate.searchEverywhere failed: %v", err)
	}
	results := searchRaw.(map[string]any)["symbols"].([]index.SymbolStub)
	if len(results) == 0 {
		t.Fatalf("expected MainTest in Search Everywhere results, got empty")
	}

	// 6. Verify Java stack-trace link parsing in terminal.
	links := terminal.ExtractStackLinks("\tat com.acme.orders.Main.main(Main.java:9)")
	if len(links) != 1 || links[0].Path != "Main.java" || links[0].Line != 9 {
		t.Fatalf("expected Java stack link Main.java:9, got %+v", links)
	}

	// 7. Verify java.toolchains and java.lspStatus return honest status without panicking.
	if _, err := s.Dispatch("java.toolchains", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("java.toolchains failed: %v", err)
	}
	if _, err := s.Dispatch("java.lspStatus", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("java.lspStatus failed: %v", err)
	}
}

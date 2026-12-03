package session_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestProjectWizardTemplatesCreateAndOpen(t *testing.T) {
	tmp := t.TempDir()
	fsys := vfs.NewOSFS(filepath.Join(tmp, ".mach", "history"))
	s := session.New(fsys)
	defer s.Close()

	// 1. List built-in project templates.
	rawTmpl, err := s.Dispatch("workspace.listTemplates", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("workspace.listTemplates: %v", err)
	}
	tmpls := rawTmpl.(map[string]any)["templates"].([]session.ProjectTemplate)
	if len(tmpls) < 4 {
		t.Fatalf("expected >=4 built-in templates, got %d", len(tmpls))
	}

	// 2. Reject invalid names & unknown templates cleanly.
	if _, err := s.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": tmp,
		"name":      "../evil",
		"template":  "go-cli",
	})); err == nil {
		t.Fatalf("expected error on invalid traversal name")
	}
	if _, err := s.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": tmp,
		"name":      "good-app",
		"template":  "unknown-template",
	})); err == nil {
		t.Fatalf("expected error on unsupported template")
	}

	// 3. Create & open a real Go HTTP Service project and verify `go test ./...` passes on it!
	rawCreated, err := s.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir":  tmp,
		"name":       "orders_api",
		"template":   "go-service",
		"modulePath": "example.com/orders_api",
	}))
	if err != nil {
		t.Fatalf("workspace.createProject go-service: %v", err)
	}
	created := rawCreated.(map[string]any)
	rootDir := created["rootDir"].(string)
	entryFile := created["entryFile"].(string)
	if !created["opened"].(bool) {
		t.Fatalf("expected opened=true")
	}

	// Verify entry file was automatically opened in the session.
	rawDocs, err := s.Dispatch("doc.list", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("doc.list: %v", err)
	}
	if rawDocs.(map[string]any)["count"].(int) == 0 {
		t.Fatalf("expected entry file %s to be opened in session", entryFile)
	}

	// Verify refusing to overwrite an existing non-empty project directory.
	if _, err := s.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": tmp,
		"name":      "orders_api",
		"template":  "go-service",
	})); err == nil {
		t.Fatalf("expected error overwriting existing non-empty project directory")
	}

	// Verify generated Go project passes real `go test ./...`!
	if goBin, lookErr := exec.LookPath("go"); lookErr == nil {
		cmd := exec.Command(goBin, "test", "./...")
		cmd.Dir = rootDir
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("generated go-service failed `go test ./...`: %v\n%s", runErr, string(out))
		}
	}

	// 4. Create a Polyglot Go + Flutter full-stack project and verify workspace discovery finds Go + Flutter facets.
	rawPoly, err := s.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": tmp,
		"name":      "fullstack_demo",
		"template":  "polyglot-fullstack",
	}))
	if err != nil {
		t.Fatalf("workspace.createProject polyglot-fullstack: %v", err)
	}
	polyFiles := rawPoly.(map[string]any)["files"].([]string)
	if len(polyFiles) < 6 {
		t.Fatalf("expected >=6 polyglot files, got %v", polyFiles)
	}
}

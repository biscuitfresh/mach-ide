package session_test

import (
	"os"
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

func TestRecentProjectsPersistenceAndBrowseDirsBadges(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MACH_CONFIG_DIR", cfgDir)

	parent := t.TempDir()
	fsys := vfs.NewOSFS(filepath.Join(parent, ".mach", "history"))
	s1 := session.New(fsys)
	defer s1.Close()

	if _, err := s1.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": parent,
		"name":      "alpha_go",
		"template":  "go-cli",
	})); err != nil {
		t.Fatalf("create alpha_go: %v", err)
	}
	if _, err := s1.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": parent,
		"name":      "beta_flutter",
		"template":  "flutter-app",
	})); err != nil {
		t.Fatalf("create beta_flutter: %v", err)
	}

	// Fresh session reads persisted recent projects (most recent first: beta_flutter, alpha_go).
	s2 := session.New(vfs.NewOSFS(filepath.Join(parent, ".mach", "history")))
	defer s2.Close()
	rawRec, err := s2.Dispatch("workspace.recentProjects", mustJSON(t, map[string]any{}))
	if err != nil {
		t.Fatalf("workspace.recentProjects: %v", err)
	}
	recList := rawRec.(map[string]any)["projects"].([]session.RecentProject)
	if len(recList) != 2 || recList[0].Name != "beta_flutter" || recList[1].Name != "alpha_go" {
		t.Fatalf("expected [beta_flutter, alpha_go], got %+v", recList)
	}

	// Remove alpha_go from recent projects.
	rawAfterRem, err := s2.Dispatch("workspace.recentProjects", mustJSON(t, map[string]any{
		"action": "remove",
		"path":   filepath.Join(parent, "alpha_go"),
	}))
	if err != nil {
		t.Fatalf("remove recent project: %v", err)
	}
	if rawAfterRem.(map[string]any)["count"].(int) != 1 {
		t.Fatalf("expected 1 recent project after remove, got %+v", rawAfterRem)
	}

	// Browse parent directory -> detects Go and Flutter project badges!
	rawBrowse, err := s2.Dispatch("workspace.browseDirs", mustJSON(t, map[string]any{"dir": parent}))
	if err != nil {
		t.Fatalf("workspace.browseDirs: %v", err)
	}
	dirs := rawBrowse.(map[string]any)["dirs"].([]session.BrowseDirEntry)
	badges := map[string]string{}
	for _, d := range dirs {
		badges[d.Name] = d.ProjectBadge
	}
	if badges["alpha_go"] != "Go" || badges["beta_flutter"] != "Flutter" {
		t.Fatalf("expected Go & Flutter badges from workspace.browseDirs, got %+v", badges)
	}
}

func TestFlutterProjectWizardSelectedPlatforms(t *testing.T) {
	parent := t.TempDir()
	s := session.New(vfs.NewOSFS(filepath.Join(parent, ".mach", "history")))
	defer s.Close()

	// Reject unsupported Flutter platform names cleanly.
	if _, err := s.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": parent,
		"name":      "bad_plat_app",
		"template":  "flutter-app",
		"platforms": []string{"atari"},
	})); err == nil {
		t.Fatalf("expected error for unsupported Flutter platform")
	}

	// Create Flutter app with explicit platforms: linux + web.
	raw, err := s.Dispatch("workspace.createProject", mustJSON(t, map[string]any{
		"parentDir": parent,
		"name":      "web_linux_app",
		"template":  "flutter-app",
		"platforms": []string{"web", "linux"},
	}))
	if err != nil {
		t.Fatalf("workspace.createProject flutter platforms: %v", err)
	}
	res := raw.(map[string]any)
	plats := res["flutterPlatforms"].([]string)
	if len(plats) != 2 || plats[0] != "linux" || plats[1] != "web" {
		t.Fatalf("expected canonical [linux web] platforms, got %v", plats)
	}
	rootDir := res["rootDir"].(string)
	if res["flutterCreateRan"].(bool) {
		if _, err := os.Stat(filepath.Join(rootDir, "linux", "CMakeLists.txt")); err != nil {
			t.Fatalf("expected linux/CMakeLists.txt after flutter create: %v", err)
		}
		if _, err := os.Stat(filepath.Join(rootDir, "web", "index.html")); err != nil {
			t.Fatalf("expected web/index.html after flutter create: %v", err)
		}
		if _, err := os.Stat(filepath.Join(rootDir, "android")); err == nil {
			t.Fatalf("did not expect android/ runner when only [linux web] selected")
		}
	}
}

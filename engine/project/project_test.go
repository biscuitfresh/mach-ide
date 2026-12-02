package project_test

import (
	"testing"

	"mach.dev/engine/project"
	"mach.dev/engine/vfs"
)

func TestDiscoverPolyglotGoAndFlutterWorkspace(t *testing.T) {
	mem := vfs.NewMemFS()
	_, _ = mem.WriteFileAtomic("/repo/go.mod", []byte("module example.com/api\n\ngo 1.26.5\n"), "init")
	_, _ = mem.WriteFileAtomic("/repo/cmd/server/main.go", []byte("package main\nfunc main() {}\n"), "init")
	_, _ = mem.WriteFileAtomic("/repo/proto/user.proto", []byte("syntax = \"proto3\";\n"), "init")
	_, _ = mem.WriteFileAtomic("/repo/apps/client/pubspec.yaml", []byte("name: client_app\nenvironment:\n  sdk: ^3.12.0\ndependencies:\n  flutter:\n    sdk: flutter\n"), "init")

	ws, err := project.Discover(mem, "/repo")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if !ws.HasFacet(project.FacetGoModule) {
		t.Fatalf("expected FacetGoModule in %+v", ws.Modules)
	}
	if !ws.HasFacet(project.FacetFlutterApp) {
		t.Fatalf("expected FacetFlutterApp in %+v", ws.Modules)
	}
	if !ws.HasFacet(project.FacetProtobuf) {
		t.Fatalf("expected FacetProtobuf in %+v", ws.Modules)
	}
}

package session

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/vfs"
)

func TestWorkspaceCopyFileAdaptsJavaClassPackageAndFolders(t *testing.T) {
	fsys := vfs.NewMemFS()
	root := "/ws"
	_ = fsys.MkdirAll(filepath.Join(root, "src/main/java/com/example/a"))
	_ = fsys.MkdirAll(filepath.Join(root, "src/main/java/com/example/b"))

	helperSrc := "package com.example.a;\n\npublic class Helper {\n    public static String tag() { return \"hi\"; }\n}\n"
	greeterSrc := "package com.example.a;\n\npublic class Greeter {\n    public Greeter() {}\n    public String greet() { return Helper.tag(); }\n}\n"

	_, _ = fsys.WriteFileAtomic(filepath.Join(root, "pom.xml"), []byte("<project/>"), "seed")
	_, _ = fsys.WriteFileAtomic(filepath.Join(root, "src/main/java/com/example/a/Helper.java"), []byte(helperSrc), "seed")
	_, _ = fsys.WriteFileAtomic(filepath.Join(root, "src/main/java/com/example/a/Greeter.java"), []byte(greeterSrc), "seed")

	s := New(fsys)
	defer s.Close()
	if _, err := s.Dispatch("workspace.open", json.RawMessage(`{"rootDir":"/ws"}`)); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	// 1. Copy Java class within the same package under a new class name.
	rawRes, err := s.Dispatch("workspace.copyFile", json.RawMessage(`{
		"sourcePath": "src/main/java/com/example/a/Greeter.java",
		"destPath": "src/main/java/com/example/a/Farewell.java"
	}`))
	if err != nil {
		t.Fatalf("workspace.copyFile same-pkg: %v", err)
	}
	res := rawRes.(map[string]any)
	if res["adaptedJavaFiles"] != 1 {
		t.Fatalf("expected adaptedJavaFiles=1, got %v", res["adaptedJavaFiles"])
	}
	farewellBytes, err := fsys.ReadFile(filepath.Join(root, "src/main/java/com/example/a/Farewell.java"), 1<<20)
	if err != nil {
		t.Fatalf("read Farewell.java: %v", err)
	}
	farewell := string(farewellBytes)
	if !strings.Contains(farewell, "package com.example.a;") ||
		!strings.Contains(farewell, "public class Farewell") ||
		!strings.Contains(farewell, "public Farewell()") {
		t.Fatalf("unexpected Farewell.java content:\n%s", farewell)
	}
	// Original file must remain intact.
	origBytes, _ := fsys.ReadFile(filepath.Join(root, "src/main/java/com/example/a/Greeter.java"), 1<<20)
	if string(origBytes) != greeterSrc {
		t.Fatalf("original Greeter.java was modified:\n%s", string(origBytes))
	}

	// 2. Copy Java class into a different package; package decl + sibling Helper import should update.
	if _, err := s.Dispatch("workspace.copyFile", json.RawMessage(`{
		"sourcePath": "src/main/java/com/example/a/Greeter.java",
		"destPath": "src/main/java/com/example/b/Greeter.java"
	}`)); err != nil {
		t.Fatalf("workspace.copyFile cross-pkg: %v", err)
	}
	copiedBytes, err := fsys.ReadFile(filepath.Join(root, "src/main/java/com/example/b/Greeter.java"), 1<<20)
	if err != nil {
		t.Fatalf("read b/Greeter.java: %v", err)
	}
	copied := string(copiedBytes)
	if !strings.Contains(copied, "package com.example.b;") {
		t.Fatalf("expected package com.example.b; got:\n%s", copied)
	}
	if !strings.Contains(copied, "import com.example.a.Helper;") {
		t.Fatalf("expected sibling import com.example.a.Helper; got:\n%s", copied)
	}

	// 3. Copy entire directory into a new package folder.
	if _, err := s.Dispatch("workspace.copyFile", json.RawMessage(`{
		"sourcePath": "src/main/java/com/example/a",
		"destPath": "src/main/java/com/example/c"
	}`)); err != nil {
		t.Fatalf("workspace.copyFile dir: %v", err)
	}
	cHelperBytes, err := fsys.ReadFile(filepath.Join(root, "src/main/java/com/example/c/Helper.java"), 1<<20)
	if err != nil {
		t.Fatalf("read c/Helper.java: %v", err)
	}
	if !strings.Contains(string(cHelperBytes), "package com.example.c;") {
		t.Fatalf("expected package com.example.c; got:\n%s", string(cHelperBytes))
	}

	// 4. Reject copying a directory into itself and rejecting existing destination.
	if _, err := s.Dispatch("workspace.copyFile", json.RawMessage(`{
		"sourcePath": "src/main/java/com/example/a",
		"destPath": "src/main/java/com/example/a/nested"
	}`)); err == nil {
		t.Fatal("expected error when copying directory into itself")
	}
	if _, err := s.Dispatch("workspace.copyFile", json.RawMessage(`{
		"sourcePath": "src/main/java/com/example/a/Greeter.java",
		"destPath": "src/main/java/com/example/b/Greeter.java"
	}`)); err == nil {
		t.Fatal("expected error when destination already exists")
	}
}

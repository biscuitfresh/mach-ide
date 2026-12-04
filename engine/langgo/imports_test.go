package langgo_test

import (
	"testing"

	"mach.dev/engine/langgo"
)

func TestOrganizeImportsRemovesUnusedAddsStdlibAndGroups(t *testing.T) {
	src := `package main

import (
	"example.com/pkg/helper"
	"os"
	_ "embed"
	"net/http"
)

func main() {
	url := "https://example.com"
	_ = strings.TrimSpace(url)
	fmt.Println(filepath.Join("a", "b"), helper.Run())
	_ = http.StatusOK
}
`
	got, changed, err := langgo.OrganizeImports(src)
	if err != nil {
		t.Fatalf("OrganizeImports failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true")
	}

	want := `package main

import (
	_ "embed"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"example.com/pkg/helper"
)

func main() {
	url := "https://example.com"
	_ = strings.TrimSpace(url)
	fmt.Println(filepath.Join("a", "b"), helper.Run())
	_ = http.StatusOK
}
`
	if got != want {
		t.Fatalf("OrganizeImports mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}

	// Second pass must be idempotent.
	got2, changed2, err := langgo.OrganizeImports(got)
	if err != nil || changed2 || got2 != got {
		t.Fatalf("expected idempotent second pass, changed=%v err=%v", changed2, err)
	}
}

func TestOrganizeImportsAddsFirstImportBlockWhenNoneExists(t *testing.T) {
	src := "package main\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"
	got, changed, err := langgo.OrganizeImports(src)
	if err != nil {
		t.Fatalf("OrganizeImports: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true")
	}
	want := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

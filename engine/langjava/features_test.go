package langjava

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestOrganizeImportsRemovesUnusedSortsGroupsAndAddsMissing(t *testing.T) {
	src := `package com.acme.demo;

import java.util.Set;
import java.io.IOException;
import static org.junit.jupiter.api.Assertions.assertEquals;
import com.google.common.collect.ImmutableList;
import java.util.List;
import java.util.List;
import javax.sql.DataSource;

public class Demo {
    private DataSource ds;
    private ImmutableList<String> items;
    private Optional<Path> config;

    public List<String> run() throws IOException {
        assertEquals(1, 1);
        return items;
    }
}
`
	res := OrganizeImports(src, true)
	if !res.Changed {
		t.Fatalf("expected OrganizeImports to report changed=true")
	}
	// Set is unused and duplicate List should be removed.
	if len(res.Removed) < 2 {
		t.Fatalf("expected at least 2 removed imports (unused Set + duplicate List), got %v", res.Removed)
	}
	if strings.Contains(res.Source, "import java.util.Set;") {
		t.Fatalf("expected unused Set import to be removed:\n%s", res.Source)
	}
	// Missing Optional and Path should be added automatically.
	if !strings.Contains(res.Source, "import java.util.Optional;") || !strings.Contains(res.Source, "import java.nio.file.Path;") {
		t.Fatalf("expected Optional and Path to be auto-imported:\n%s", res.Source)
	}
	// Verify IntelliJ-style group ordering: third-party -> javax -> java -> static.
	idxThird := strings.Index(res.Source, "import com.google.common.collect.ImmutableList;")
	idxJavax := strings.Index(res.Source, "import javax.sql.DataSource;")
	idxJava := strings.Index(res.Source, "import java.io.IOException;")
	idxStatic := strings.Index(res.Source, "import static org.junit.jupiter.api.Assertions.assertEquals;")
	if !(idxThird >= 0 && idxThird < idxJavax && idxJavax < idxJava && idxJava < idxStatic) {
		t.Fatalf("unexpected import group order:\n%s", res.Source)
	}
}

func TestFormatJavaPureGoIndentsCleanly(t *testing.T) {
	messy := `package demo;

import java.util.Unused;
import java.util.List;

public class App {
public static void main(String[] args) {
List<String> items = List.of("a", "b");
if (items.size() > 0) {
System.out.println(items);
}
}
}
`
	got := formatJavaPureGo(OrganizeImports(messy, false).Source)
	if strings.Contains(got, "Unused") {
		t.Fatalf("expected unused import removed:\n%s", got)
	}
	if !strings.Contains(got, "    public static void main(String[] args) {\n        List<String> items") {
		t.Fatalf("expected 4-space nested indentation:\n%s", got)
	}
	if !strings.Contains(got, "            System.out.println(items);\n        }\n    }\n}") {
		t.Fatalf("expected balanced closing brace indentation:\n%s", got)
	}
}

func TestCheckSyntaxDiagnosticsCatchesErrors(t *testing.T) {
	bad := `package demo
public class Broken {
    void run() {
        String s = "unterminated
    }
`
	diags := CheckSyntaxDiagnostics(bad)
	if len(diags) < 3 {
		t.Fatalf("expected >= 3 diagnostics (missing semicolon, unclosed string, unclosed brace), got %+v", diags)
	}
}

func TestInspectGradleProjectParsesSettingsPluginsDepsAndCustomTasks(t *testing.T) {
	// Build fixture paths with filepath so they use the OS separator and match
	// the paths InspectGradleProject constructs with filepath.Join (backslashes on Windows).
	root := filepath.FromSlash("/ws")
	files := map[string]string{
		filepath.Join(root, "settings.gradle.kts"): `rootProject.name = "mach-orders"
include(":api", ":worker")
`,
		filepath.Join(root, "build.gradle.kts"): `plugins {
    java
    application
    id("org.springframework.boot") version "3.4.0"
}

java {
    toolchain {
        languageVersion = JavaLanguageVersion.of(21)
    }
}

application {
    mainClass = "com.acme.orders.App"
}

dependencies {
    implementation("org.slf4j:slf4j-api:2.0.16")
    testImplementation("org.junit.jupiter:junit-jupiter:5.11.3")
}

tasks.register("smokeCheck") {
    doLast { println("ok") }
}
`,
	}
	proj := InspectGradleProject(root, func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, &notFoundErr{}
	})
	if proj.RootName != "mach-orders" {
		t.Fatalf("expected rootName mach-orders, got %q", proj.RootName)
	}
	if proj.JavaVersion != "21" {
		t.Fatalf("expected javaVersion 21, got %q", proj.JavaVersion)
	}
	if proj.MainClass != "com.acme.orders.App" {
		t.Fatalf("expected mainClass com.acme.orders.App, got %q", proj.MainClass)
	}
	if len(proj.Subprojects) != 2 || proj.Subprojects[0] != ":api" || proj.Subprojects[1] != ":worker" {
		t.Fatalf("expected subprojects [:api :worker], got %v", proj.Subprojects)
	}
	if len(proj.Dependencies) != 2 {
		t.Fatalf("expected 2 dependencies, got %+v", proj.Dependencies)
	}
	wantTasks := map[string]bool{"run": false, "bootRun": false, "build": false, "test": false, ":api:test": false, "smokeCheck": false}
	for _, tk := range proj.Tasks {
		if _, ok := wantTasks[tk.Name]; ok {
			wantTasks[tk.Name] = true
		}
	}
	for name, seen := range wantTasks {
		if !seen {
			t.Fatalf("expected Gradle task %q in %+v", name, proj.Tasks)
		}
	}
}

type notFoundErr struct{}

func (*notFoundErr) Error() string { return "not found" }

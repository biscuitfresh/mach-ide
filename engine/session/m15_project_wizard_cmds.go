package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"mach.dev/engine/project"
	"mach.dev/engine/vcs"
	"mach.dev/engine/vfs"
)

// RecentProject stores metadata for one recently opened workspace in Mach's
// IntelliJ-style Project Switcher dropdown.
type RecentProject struct {
	Path         string   `json:"path"`
	Name         string   `json:"name"`
	LastOpenedAt string   `json:"lastOpenedAt"`
	Facets       []string `json:"facets,omitempty"`
}

// BrowseDirEntry describes one subdirectory inside the visual Folder Picker.
type BrowseDirEntry struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	IsProject    bool   `json:"isProject,omitempty"`
	ProjectBadge string `json:"projectBadge,omitempty"`
}

// ProjectTemplate describes a built-in clean-room starter project template.
type ProjectTemplate struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Category    string   `json:"category"` // "Go" | "Flutter" | "Java" | "Full-Stack" | "General"
	Description string   `json:"description"`
	EntryFile   string   `json:"entryFile"`
	Files       []string `json:"files"`
}

func builtinProjectTemplates() []ProjectTemplate {
	return []ProjectTemplate{
		{
			ID:          "go-cli",
			Name:        "Go Application",
			Category:    "Go",
			Description: "Pure Go module with runnable main.go, table-driven unit test, and .gitignore",
			EntryFile:   "main.go",
			Files:       []string{"go.mod", "main.go", "main_test.go", ".gitignore"},
		},
		{
			ID:          "go-service",
			Name:        "Go HTTP Service",
			Category:    "Go",
			Description: "Go net/http JSON API server with /health handler, httptest suite, and .http client file",
			EntryFile:   "main.go",
			Files:       []string{"go.mod", "main.go", "main_test.go", "requests.http", ".gitignore"},
		},
		{
			ID:          "flutter-app",
			Name:        "Flutter App",
			Category:    "Flutter",
			Description: "Flutter application with Material 3 app scaffold, widget test, and pubspec.yaml",
			EntryFile:   "lib/main.dart",
			Files:       []string{"pubspec.yaml", "lib/main.dart", "test/widget_test.dart", ".gitignore"},
		},
		{
			ID:          "polyglot-fullstack",
			Name:        "Full-Stack Go + Flutter",
			Category:    "Full-Stack",
			Description: "Connected Go JSON API backend + Flutter frontend with go.work and Compound Run config",
			EntryFile:   "backend/main.go",
			Files: []string{
				"go.work",
				"backend/go.mod",
				"backend/main.go",
				"backend/main_test.go",
				"frontend/pubspec.yaml",
				"frontend/lib/main.dart",
				"requests.http",
				".gitignore",
			},
		},
		{
			ID:          "java-cli",
			Name:        "Java Application (Maven)",
			Category:    "Java",
			Description: "Java 21 Maven project with Main.java, JUnit 5 test suite, pom.xml, and .gitignore",
			EntryFile:   "src/main/java/com/example/Main.java",
			Files: []string{
				"pom.xml",
				"src/main/java/com/example/Main.java",
				"src/test/java/com/example/MainTest.java",
				".gitignore",
			},
		},
		{
			ID:          "java-gradle",
			Name:        "Java Application (Gradle)",
			Category:    "Java",
			Description: "Java 21 Gradle Kotlin DSL project with build.gradle.kts, settings.gradle.kts, Main.java, and JUnit 5 tests",
			EntryFile:   "src/main/java/com/example/Main.java",
			Files: []string{
				"settings.gradle.kts",
				"build.gradle.kts",
				"src/main/java/com/example/Main.java",
				"src/test/java/com/example/MainTest.java",
				".gitignore",
			},
		},
		{
			ID:          "empty",
			Name:        "Empty Project",
			Category:    "General",
			Description: "Minimal empty workspace with README.md and .gitignore",
			EntryFile:   "README.md",
			Files:       []string{"README.md", ".gitignore"},
		},
	}
}

func validateProjectName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("%w: project name is required", ErrInvalidParams)
	}
	if len(trimmed) > 80 {
		return fmt.Errorf("%w: project name too long (max 80 chars)", ErrInvalidParams)
	}
	if trimmed == "." || trimmed == ".." || strings.ContainsAny(trimmed, `/\:`+"\x00") {
		return fmt.Errorf("%w: project name %q contains invalid path characters", ErrInvalidParams, name)
	}
	for _, r := range trimmed {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return fmt.Errorf("%w: project name %q may only contain letters, digits, '-' or '_'", ErrInvalidParams, name)
		}
	}
	return nil
}

func dartPackageSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" || (out[0] >= '0' && out[0] <= '9') {
		out = "app_" + out
	}
	return out
}

func sanitizeJavaPackage(rawPkg, projectName string) string {
	candidate := strings.TrimSpace(rawPkg)
	// Ignore Go-style module paths (contain '/') when defaulting Java package.
	if candidate == "" || strings.Contains(candidate, "/") {
		return "com.example." + dartPackageSlug(projectName)
	}
	parts := strings.Split(candidate, ".")
	var clean []string
	for _, seg := range parts {
		var b strings.Builder
		for _, r := range strings.ToLower(strings.TrimSpace(seg)) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
				b.WriteRune(r)
			}
		}
		s := b.String()
		if s == "" {
			continue
		}
		if s[0] >= '0' && s[0] <= '9' {
			s = "p" + s
		}
		clean = append(clean, s)
	}
	if len(clean) == 0 {
		return "com.example." + dartPackageSlug(projectName)
	}
	return strings.Join(clean, ".")
}

func renderTemplateFiles(templateID, projectName, modulePath string) (map[string]string, string, error) {
	if strings.TrimSpace(modulePath) == "" {
		modulePath = "example.com/" + strings.ToLower(projectName)
	}
	dartPkg := dartPackageSlug(projectName)
	const gitignore = ".mach/\nbuild/\n.dart_tool/\ndist/\n*.test\n*.out\n"

	switch templateID {
	case "go-cli":
		return map[string]string{
			"go.mod": fmt.Sprintf("module %s\n\ngo 1.24\n", modulePath),
			"main.go": fmt.Sprintf(`package main

import "fmt"

// Greet formats a welcome greeting for the %s application.
func Greet(target string) string {
	if target == "" {
		target = "world"
	}
	return "Hello from %s, " + target + "!"
}

func main() {
	fmt.Println(Greet("Mach"))
}
`, projectName, projectName),
			"main_test.go": fmt.Sprintf(`package main

import "testing"

func TestGreet(t *testing.T) {
	t.Run("default target", func(t *testing.T) {
		got := Greet("")
		want := "Hello from %s, world!"
		if got != want {
			t.Fatalf("got %%q, want %%q", got, want)
		}
	})
}
`, projectName),
			".gitignore": gitignore,
		}, "main.go", nil

	case "go-service":
		return map[string]string{
			"go.mod": fmt.Sprintf("module %s\n\ngo 1.24\n", modulePath),
			"main.go": fmt.Sprintf(`package main

import (
	"encoding/json"
	"log"
	"net/http"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"service": %q,
			"status":  "ok",
		})
	})
	return mux
}

func main() {
	addr := "127.0.0.1:8080"
	log.Printf("%s listening on http://%%s", addr)
	log.Fatal(http.ListenAndServe(addr, newMux()))
}
`, projectName, projectName),
			"main_test.go": `package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthEndpoint(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
}
`,
			"requests.http": "### Health Check\nGET http://127.0.0.1:8080/health\nAccept: application/json\n",
			".gitignore":    gitignore,
		}, "main.go", nil

	case "flutter-app":
		return map[string]string{
			"pubspec.yaml": fmt.Sprintf(`name: %s
description: %s Flutter application created with Mach IDE.
publish_to: 'none'
version: 0.1.0+1

environment:
  sdk: '>=3.4.0 <4.0.0'

dependencies:
  flutter:
    sdk: flutter

dev_dependencies:
  flutter_test:
    sdk: flutter
  flutter_lints: ^5.0.0

flutter:
  uses-material-design: true
`, dartPkg, projectName),
			"lib/main.dart": fmt.Sprintf(`import 'package:flutter/material.dart';

void main() => runApp(const App());

class App extends StatelessWidget {
  const App({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: '%s',
      theme: ThemeData.dark(useMaterial3: true),
      home: const HomePage(),
    );
  }
}

class HomePage extends StatefulWidget {
  const HomePage({super.key});

  @override
  State<HomePage> createState() => _HomePageState();
}

class _HomePageState extends State<HomePage> {
  int _counter = 0;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('%s')),
      body: Center(
        child: Text('Count: $_counter', style: Theme.of(context).textTheme.headlineMedium),
      ),
      floatingActionButton: FloatingActionButton(
        onPressed: () => setState(() => _counter++),
        child: const Icon(Icons.add),
      ),
    );
  }
}
`, projectName, projectName),
			"test/widget_test.dart": fmt.Sprintf(`import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:%s/main.dart';

void main() {
  testWidgets('Counter increments smoke test', (WidgetTester tester) async {
    await tester.pumpWidget(const App());
    expect(find.text('Count: 0'), findsOneWidget);
    await tester.tap(find.byIcon(Icons.add));
    await tester.pump();
    expect(find.text('Count: 1'), findsOneWidget);
  });
}
`, dartPkg),
			".gitignore": gitignore,
		}, "lib/main.dart", nil

	case "polyglot-fullstack":
		return map[string]string{
			"go.work": "go 1.24\n\nuse ./backend\n",
			"backend/go.mod": fmt.Sprintf("module %s/backend\n\ngo 1.24\n", modulePath),
			"backend/main.go": fmt.Sprintf(`package main

import (
	"encoding/json"
	"log"
	"net/http"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"project": %q,
			"status":  "ok",
		})
	})
	return mux
}

func main() {
	log.Println("Backend listening on http://127.0.0.1:8080")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", newMux()))
}
`, projectName),
			"backend/main_test.go": `package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIHealth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
}
`,
			"frontend/pubspec.yaml": fmt.Sprintf(`name: %s_app
description: Flutter frontend for %s.
publish_to: 'none'
version: 0.1.0+1

environment:
  sdk: '>=3.4.0 <4.0.0'

dependencies:
  flutter:
    sdk: flutter

flutter:
  uses-material-design: true
`, dartPkg, projectName),
			"frontend/lib/main.dart": fmt.Sprintf(`import 'package:flutter/material.dart';

const String kBackendHealthEndpoint = '/api/health';

void main() => runApp(const FullStackApp());

class FullStackApp extends StatelessWidget {
  const FullStackApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: '%s',
      theme: ThemeData.dark(useMaterial3: true),
      home: const Scaffold(
        body: Center(child: Text('%s · Connected to $kBackendHealthEndpoint')),
      ),
    );
  }
}
`, projectName, projectName),
			"requests.http": "### Backend Health\nGET http://127.0.0.1:8080/api/health\nAccept: application/json\n",
			".gitignore":    gitignore,
		}, "backend/main.go", nil

	case "java-cli":
		pkg := sanitizeJavaPackage(modulePath, projectName)
		pkgDir := strings.ReplaceAll(pkg, ".", "/")
		artifact := strings.ToLower(strings.ReplaceAll(projectName, "_", "-"))
		groupID := pkg
		if dot := strings.LastIndexByte(pkg, '.'); dot > 0 {
			groupID = pkg[:dot]
		}
		mainRel := fmt.Sprintf("src/main/java/%s/Main.java", pkgDir)
		testRel := fmt.Sprintf("src/test/java/%s/MainTest.java", pkgDir)
		javaGitignore := gitignore + "target/\n.gradle/\n*.class\n*.jar\n"
		return map[string]string{
			"pom.xml": fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0"
         xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
         xsi:schemaLocation="http://maven.apache.org/POM/4.0.0 http://maven.apache.org/xsd/maven-4.0.0.xsd">
    <modelVersion>4.0.0</modelVersion>

    <groupId>%s</groupId>
    <artifactId>%s</artifactId>
    <version>1.0.0-SNAPSHOT</version>

    <properties>
        <maven.compiler.release>21</maven.compiler.release>
        <project.build.sourceEncoding>UTF-8</project.build.sourceEncoding>
    </properties>

    <dependencies>
        <dependency>
            <groupId>org.junit.jupiter</groupId>
            <artifactId>junit-jupiter</artifactId>
            <version>5.11.3</version>
            <scope>test</scope>
        </dependency>
    </dependencies>

    <build>
        <plugins>
            <plugin>
                <groupId>org.codehaus.mojo</groupId>
                <artifactId>exec-maven-plugin</artifactId>
                <version>3.5.0</version>
                <configuration>
                    <mainClass>%s.Main</mainClass>
                </configuration>
            </plugin>
        </plugins>
    </build>
</project>
`, groupID, artifact, pkg),
			mainRel: fmt.Sprintf(`package %s;

public class Main {
    public static String greet(String target) {
        return "Hello from " + target + "!";
    }

    public static void main(String[] args) {
        System.out.println(greet("%s"));
    }
}
`, pkg, projectName),
			testRel: fmt.Sprintf(`package %s;

import org.junit.jupiter.api.Test;
import static org.junit.jupiter.api.Assertions.assertEquals;

class MainTest {
    @Test
    void greetsProject() {
        assertEquals("Hello from %s!", Main.greet("%s"));
    }
}
`, pkg, projectName, projectName),
			".gitignore": javaGitignore,
		}, mainRel, nil

	case "java-gradle":
		pkg := sanitizeJavaPackage(modulePath, projectName)
		pkgDir := strings.ReplaceAll(pkg, ".", "/")
		artifact := strings.ToLower(strings.ReplaceAll(projectName, "_", "-"))
		groupID := pkg
		if dot := strings.LastIndexByte(pkg, '.'); dot > 0 {
			groupID = pkg[:dot]
		}
		mainRel := fmt.Sprintf("src/main/java/%s/Main.java", pkgDir)
		testRel := fmt.Sprintf("src/test/java/%s/MainTest.java", pkgDir)
		javaGitignore := gitignore + "target/\n.gradle/\n*.class\n*.jar\n"
		return map[string]string{
			"settings.gradle.kts": fmt.Sprintf("rootProject.name = \"%s\"\n", artifact),
			"build.gradle.kts": fmt.Sprintf(`plugins {
    java
    application
}

group = "%s"
version = "1.0.0-SNAPSHOT"

java {
    toolchain {
        languageVersion = JavaLanguageVersion.of(21)
    }
}

repositories {
    mavenCentral()
}

dependencies {
    testImplementation(platform("org.junit:junit-bom:5.11.3"))
    testImplementation("org.junit.jupiter:junit-jupiter")
}

application {
    mainClass = "%s.Main"
}

tasks.test {
    useJUnitPlatform()
}
`, groupID, pkg),
			mainRel: fmt.Sprintf(`package %s;

public class Main {
    public static String greet(String target) {
        return "Hello from " + target + "!";
    }

    public static void main(String[] args) {
        System.out.println(greet("%s"));
    }
}
`, pkg, projectName),
			testRel: fmt.Sprintf(`package %s;

import org.junit.jupiter.api.Test;
import static org.junit.jupiter.api.Assertions.assertEquals;

class MainTest {
    @Test
    void greetsProject() {
        assertEquals("Hello from %s!", Main.greet("%s"));
    }
}
`, pkg, projectName, projectName),
			".gitignore": javaGitignore,
		}, mainRel, nil

	case "empty":
		return map[string]string{
			"README.md":  fmt.Sprintf("# %s\n\nCreated with Mach IDE.\n", projectName),
			".gitignore": gitignore,
		}, "README.md", nil

	default:
		return nil, "", fmt.Errorf("%w: unsupported template %q", ErrInvalidParams, templateID)
	}
}

func registerProjectWizardCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "workspace.listTemplates",
		Summary:     "List built-in starter project templates (Go, Flutter, Java, Full-Stack, Empty)",
		ParamSchema: `{}`,
		Run: func(_ *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			templates := builtinProjectTemplates()
			return map[string]any{
				"templates": templates,
				"count":     len(templates),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.createProject",
		Summary:     "Scaffold a new Go, Flutter, Java, Full-Stack, or Empty project and optionally open it as the active workspace",
		ParamSchema: `{"parentDir": "string", "name": "string", "template": "string", "modulePath": "optional string", "platforms": "optional []string (android|ios|linux|macos|windows|web)", "org": "optional string", "openAfterCreate": "optional bool", "initGit": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ParentDir       string   `json:"parentDir"`
				Name            string   `json:"name"`
				Template        string   `json:"template"`
				ModulePath      string   `json:"modulePath"`
				Platforms       []string `json:"platforms"`
				Org             string   `json:"org"`
				OpenAfterCreate *bool    `json:"openAfterCreate"`
				InitGit         *bool    `json:"initGit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.ParentDir) == "" || strings.ContainsRune(p.ParentDir, '\x00') {
				return nil, fmt.Errorf("%w: parentDir is required", ErrInvalidParams)
			}
			if err := validateProjectName(p.Name); err != nil {
				return nil, err
			}
			tmplID := strings.TrimSpace(p.Template)
			if tmplID == "" {
				tmplID = "go-cli"
			}
			platforms, err := normalizeFlutterPlatforms(p.Platforms)
			if err != nil {
				return nil, err
			}
			org, err := sanitizeFlutterOrg(p.Org)
			if err != nil {
				return nil, err
			}
			files, entryRel, err := renderTemplateFiles(tmplID, strings.TrimSpace(p.Name), p.ModulePath)
			if err != nil {
				return nil, err
			}

			targetRoot := filepath.Join(filepath.Clean(p.ParentDir), strings.TrimSpace(p.Name))
			if existing, walkErr := s.fsys.WalkFiles(targetRoot, 1); walkErr == nil && len(existing) > 0 {
				return nil, fmt.Errorf("%w: target directory %q already contains files", ErrInvalidParams, targetRoot)
			}

			if err := s.fsys.MkdirAll(targetRoot); err != nil {
				return nil, err
			}

			flutterCreateRan := false
			flutterCreateNotice := ""
			if len(platforms) > 0 && (tmplID == "flutter-app" || tmplID == "polyglot-fullstack") {
				flutterDir := targetRoot
				flutterPkg := dartPackageSlug(strings.TrimSpace(p.Name))
				if tmplID == "polyglot-fullstack" {
					flutterDir = filepath.Join(targetRoot, "frontend")
					flutterPkg = flutterPkg + "_app"
				}
				if err := s.fsys.MkdirAll(flutterDir); err != nil {
					return nil, err
				}
				if _, isOSFS := s.fsys.(*vfs.OSFS); isOSFS {
					if flutterBin := resolveFlutterSDKBinary(); flutterBin != "" {
						fctx, fcancel := context.WithTimeout(context.Background(), 60*time.Second)
						cmd := exec.CommandContext(
							fctx,
							flutterBin,
							"create",
							"--no-pub",
							"--project-name", flutterPkg,
							"--org", org,
							"--platforms="+strings.Join(platforms, ","),
							".",
						)
						cmd.Dir = flutterDir
						out, runErr := cmd.CombinedOutput()
						fcancel()
						if runErr == nil {
							flutterCreateRan = true
						} else {
							msg := strings.TrimSpace(string(out))
							if len(msg) > 240 {
								msg = msg[:240] + "…"
							}
							flutterCreateNotice = fmt.Sprintf("flutter create failed: %v (%s)", runErr, msg)
						}
					} else {
						flutterCreateNotice = fmt.Sprintf(
							"flutter SDK not found on PATH; run 'flutter create --platforms=%s .' to generate native runners",
							strings.Join(platforms, ","),
						)
					}
				}
			}

			createdRel := make([]string, 0, len(files))
			for rel, content := range files {
				abs := filepath.Join(targetRoot, filepath.FromSlash(rel))
				if err := s.fsys.MkdirAll(filepath.Dir(abs)); err != nil {
					return nil, err
				}
				if _, err := s.fsys.WriteFileAtomic(abs, []byte(content), "workspace.createProject"); err != nil {
					return nil, err
				}
				createdRel = append(createdRel, rel)
			}

			initGit := true
			if p.InitGit != nil {
				initGit = *p.InitGit
			}
			gitInitialized := false
			if initGit {
				gctx, gcancel := context.WithTimeout(context.Background(), 5*time.Second)
				if st, gitErr := vcs.InitRepository(gctx, targetRoot, "main"); gitErr == nil && st.IsRepo {
					gitInitialized = true
				}
				gcancel()
			}

			entryAbs := filepath.Join(targetRoot, filepath.FromSlash(entryRel))
			openAfter := true
			if p.OpenAfterCreate != nil {
				openAfter = *p.OpenAfterCreate
			}

			var openResult any
			if openAfter {
				openRaw, _ := json.Marshal(map[string]any{"rootDir": targetRoot})
				res, openErr := s.Dispatch("workspace.open", openRaw)
				if openErr != nil {
					return nil, openErr
				}
				openResult = res
				docRaw, _ := json.Marshal(map[string]any{"path": entryAbs})
				_, _ = s.Dispatch("doc.open", docRaw)
			}

			resp := map[string]any{
				"rootDir":          targetRoot,
				"name":             strings.TrimSpace(p.Name),
				"template":         tmplID,
				"entryFile":        entryAbs,
				"entryRel":         entryRel,
				"files":            createdRel,
				"opened":           openAfter,
				"gitInitialized":   gitInitialized,
				"flutterPlatforms": platforms,
				"flutterCreateRan": flutterCreateRan,
				"workspace":        openResult,
			}
			if flutterCreateNotice != "" {
				resp["flutterCreateNotice"] = flutterCreateNotice
			}
			return resp, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.recentProjects",
		Summary:     "List, remove, or clear recently opened Mach workspaces for the Project Switcher dropdown",
		ParamSchema: `{"action": "optional list|remove|clear", "path": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Action string `json:"action"`
				Path   string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			action := strings.TrimSpace(p.Action)
			if action == "" {
				action = "list"
			}
			switch action {
			case "list":
				projects := s.loadRecentProjects()
				return map[string]any{
					"projects": projects,
					"count":    len(projects),
				}, nil
			case "remove":
				if strings.TrimSpace(p.Path) == "" {
					return nil, fmt.Errorf("%w: path is required for remove", ErrInvalidParams)
				}
				projects := s.removeRecentProject(filepath.Clean(p.Path))
				return map[string]any{
					"projects": projects,
					"count":    len(projects),
				}, nil
			case "clear":
				s.clearRecentProjects()
				return map[string]any{
					"projects": []RecentProject{},
					"count":    0,
				}, nil
			default:
				return nil, fmt.Errorf("%w: unsupported action %q (expected list|remove|clear)", ErrInvalidParams, action)
			}
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.browseDirs",
		Summary:     "List subdirectories, parent path, and Go/Flutter project badges for the visual Folder Picker",
		ParamSchema: `{"dir": "optional string", "showHidden": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Dir        string `json:"dir"`
				ShowHidden bool   `json:"showHidden"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			target := strings.TrimSpace(p.Dir)
			if strings.ContainsRune(target, '\x00') {
				return nil, fmt.Errorf("%w: invalid dir", ErrInvalidParams)
			}
			if target == "" {
				s.mu.RLock()
				wsRoot := s.workspace.RootDir
				s.mu.RUnlock()
				if wsRoot != "" {
					target = filepath.Dir(wsRoot)
				} else if home, err := os.UserHomeDir(); err == nil && home != "" {
					target = home
				} else {
					target = "/"
				}
			}
			cleanDir := filepath.Clean(target)
			info, err := os.Stat(cleanDir)
			if err != nil {
				return nil, fmt.Errorf("%w: cannot open %q: %v", ErrInvalidParams, cleanDir, err)
			}
			if !info.IsDir() {
				cleanDir = filepath.Dir(cleanDir)
			}

			entries, err := os.ReadDir(cleanDir)
			if err != nil {
				return nil, fmt.Errorf("%w: cannot list %q: %v", ErrInvalidParams, cleanDir, err)
			}
			dirs := make([]BrowseDirEntry, 0, len(entries))
			for _, de := range entries {
				if !de.IsDir() {
					continue
				}
				name := de.Name()
				if !p.ShowHidden && strings.HasPrefix(name, ".") {
					continue
				}
				full := filepath.Join(cleanDir, name)
				badge := detectQuickProjectBadge(full)
				dirs = append(dirs, BrowseDirEntry{
					Name:         name,
					Path:         full,
					IsProject:    badge != "",
					ProjectBadge: badge,
				})
			}
			sort.Slice(dirs, func(i, j int) bool {
				return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
			})

			quickRoots := buildQuickBrowseRoots(s)
			return map[string]any{
				"currentDir": cleanDir,
				"parentDir":  filepath.Dir(cleanDir),
				"quickRoots": quickRoots,
				"dirs":       dirs,
				"count":      len(dirs),
			}, nil
		},
	})
}

func detectQuickProjectBadge(dir string) string {
	hasGo := fileExists(filepath.Join(dir, "go.mod")) || fileExists(filepath.Join(dir, "go.work"))
	hasFlutter := fileExists(filepath.Join(dir, "pubspec.yaml"))
	switch {
	case hasGo && hasFlutter:
		return "Go + Flutter"
	case hasGo:
		return "Go"
	case hasFlutter:
		return "Flutter"
	case fileExists(filepath.Join(dir, ".git")):
		return "Git"
	default:
		return ""
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func buildQuickBrowseRoots(s *Session) []map[string]string {
	var roots []map[string]string
	seen := make(map[string]bool)
	add := func(label, p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		if st, err := os.Stat(clean); err == nil && st.IsDir() {
			seen[clean] = true
			roots = append(roots, map[string]string{"label": label, "path": clean})
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add("Home", home)
		add("dev", filepath.Join(home, "dev"))
		add("projects", filepath.Join(home, "projects"))
	}
	s.mu.RLock()
	wsRoot := s.workspace.RootDir
	s.mu.RUnlock()
	if wsRoot != "" {
		add("Current", wsRoot)
	}
	add("Root", "/")
	return roots
}

func recentProjectsFilePath() (string, bool) {
	if explicit := strings.TrimSpace(os.Getenv("MACH_CONFIG_DIR")); explicit != "" {
		return filepath.Join(explicit, "recent_projects.json"), true
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return "", false
	}
	return filepath.Join(cfgDir, "mach", "recent_projects.json"), false
}

func isTempWorkspacePath(cleanPath string) bool {
	tmp := filepath.Clean(os.TempDir())
	return cleanPath == tmp || strings.HasPrefix(cleanPath, tmp+string(filepath.Separator))
}

func (s *Session) loadRecentProjects() []RecentProject {
	s.mu.RLock()
	mem := make([]RecentProject, len(s.recentProjects))
	copy(mem, s.recentProjects)
	s.mu.RUnlock()

	if _, isOS := s.fsys.(*vfs.OSFS); !isOS && strings.TrimSpace(os.Getenv("MACH_CONFIG_DIR")) == "" {
		return mem
	}
	cfgPath, _ := recentProjectsFilePath()
	if cfgPath == "" {
		return mem
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return mem
	}
	var disk []RecentProject
	if err := json.Unmarshal(raw, &disk); err != nil {
		return mem
	}
	// Merge in-memory items ahead of disk items without duplicates.
	seen := make(map[string]bool, len(mem)+len(disk))
	merged := make([]RecentProject, 0, len(mem)+len(disk))
	for _, it := range mem {
		clean := filepath.Clean(it.Path)
		if !seen[clean] {
			seen[clean] = true
			merged = append(merged, it)
		}
	}
	for _, it := range disk {
		clean := filepath.Clean(it.Path)
		if !seen[clean] {
			seen[clean] = true
			merged = append(merged, it)
		}
	}
	if len(merged) > 15 {
		merged = merged[:15]
	}
	return merged
}

func (s *Session) saveRecentProjectsToDisk(list []RecentProject) {
	if _, isOS := s.fsys.(*vfs.OSFS); !isOS && strings.TrimSpace(os.Getenv("MACH_CONFIG_DIR")) == "" {
		return
	}
	cfgPath, explicit := recentProjectsFilePath()
	if cfgPath == "" {
		return
	}
	filtered := make([]RecentProject, 0, len(list))
	for _, it := range list {
		if !explicit && isTempWorkspacePath(filepath.Clean(it.Path)) {
			continue
		}
		filtered = append(filtered, it)
	}
	if !explicit && len(filtered) == 0 && len(list) > 0 {
		return
	}
	_ = os.MkdirAll(filepath.Dir(cfgPath), 0o700)
	if raw, err := json.MarshalIndent(filtered, "", "  "); err == nil {
		_ = os.WriteFile(cfgPath, raw, 0o600)
	}
}

func (s *Session) recordRecentProject(ws project.Workspace) {
	cleanRoot := filepath.Clean(strings.TrimSpace(ws.RootDir))
	if cleanRoot == "" || cleanRoot == "." {
		return
	}
	facetSet := make(map[string]bool)
	var facets []string
	for _, mod := range ws.Modules {
		for _, fc := range mod.Facets {
			k := string(fc.Kind)
			if !facetSet[k] {
				facetSet[k] = true
				facets = append(facets, k)
			}
		}
	}
	entry := RecentProject{
		Path:         cleanRoot,
		Name:         filepath.Base(cleanRoot),
		LastOpenedAt: time.Now().UTC().Format(time.RFC3339),
		Facets:       facets,
	}

	existing := s.loadRecentProjects()
	next := make([]RecentProject, 0, len(existing)+1)
	next = append(next, entry)
	for _, it := range existing {
		if filepath.Clean(it.Path) != cleanRoot {
			next = append(next, it)
		}
	}
	if len(next) > 15 {
		next = next[:15]
	}
	s.mu.Lock()
	s.recentProjects = next
	s.mu.Unlock()
	s.saveRecentProjectsToDisk(next)
}

func (s *Session) removeRecentProject(cleanPath string) []RecentProject {
	existing := s.loadRecentProjects()
	next := make([]RecentProject, 0, len(existing))
	for _, it := range existing {
		if filepath.Clean(it.Path) != cleanPath {
			next = append(next, it)
		}
	}
	s.mu.Lock()
	s.recentProjects = next
	s.mu.Unlock()
	s.saveRecentProjectsToDisk(next)
	return next
}

func (s *Session) clearRecentProjects() {
	s.mu.Lock()
	s.recentProjects = nil
	s.mu.Unlock()
	s.saveRecentProjectsToDisk(nil)
}

var allowedFlutterPlatforms = []string{"android", "ios", "linux", "macos", "windows", "web"}

func normalizeFlutterPlatforms(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		p := strings.ToLower(strings.TrimSpace(item))
		if p == "" {
			continue
		}
		valid := false
		for _, a := range allowedFlutterPlatforms {
			if p == a {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("%w: unsupported Flutter platform %q (allowed: %s)", ErrInvalidParams, item, strings.Join(allowedFlutterPlatforms, ", "))
		}
		seen[p] = true
	}
	out := make([]string, 0, len(seen))
	for _, a := range allowedFlutterPlatforms {
		if seen[a] {
			out = append(out, a)
		}
	}
	return out, nil
}

func sanitizeFlutterOrg(raw string) (string, error) {
	org := strings.TrimSpace(raw)
	if org == "" {
		return "com.example", nil
	}
	if strings.HasPrefix(org, "-") || strings.HasPrefix(org, ".") || strings.HasSuffix(org, ".") || strings.Contains(org, "..") {
		return "", fmt.Errorf("%w: invalid Flutter organization %q", ErrInvalidParams, raw)
	}
	for _, r := range org {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-') {
			return "", fmt.Errorf("%w: invalid character in Flutter organization %q", ErrInvalidParams, raw)
		}
	}
	return org, nil
}

func resolveFlutterSDKBinary() string {
	if bin := strings.TrimSpace(os.Getenv("FLUTTER_BIN")); bin != "" {
		if info, err := os.Stat(bin); err == nil && !info.IsDir() {
			return bin
		}
	}
	if p, err := exec.LookPath("flutter"); err == nil {
		return p
	}
	candidates := []string{}
	if root := strings.TrimSpace(os.Getenv("FLUTTER_ROOT")); root != "" {
		candidates = append(candidates, filepath.Join(root, "bin", "flutter"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "dev", "tools", "flutter", "bin", "flutter"),
			filepath.Join(home, "flutter", "bin", "flutter"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

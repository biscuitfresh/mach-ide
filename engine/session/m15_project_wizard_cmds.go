package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

// ProjectTemplate describes a built-in clean-room starter project template.
type ProjectTemplate struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Category    string   `json:"category"` // "Go" | "Flutter" | "Polyglot" | "General"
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
			Name:        "Polyglot Go + Flutter Stack",
			Category:    "Polyglot",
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

void main() => runApp(const PolyglotApp());

class PolyglotApp extends StatelessWidget {
  const PolyglotApp({super.key});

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
		Summary:     "List built-in starter project templates (Go, Flutter, Polyglot Full-Stack, Empty)",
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
		Summary:     "Scaffold a new Go, Flutter, Polyglot, or Empty project and optionally open it as the active workspace",
		ParamSchema: `{"parentDir": "string", "name": "string", "template": "string", "modulePath": "optional string", "openAfterCreate": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ParentDir       string `json:"parentDir"`
				Name            string `json:"name"`
				Template        string `json:"template"`
				ModulePath      string `json:"modulePath"`
				OpenAfterCreate *bool  `json:"openAfterCreate"`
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

			return map[string]any{
				"rootDir":    targetRoot,
				"name":       strings.TrimSpace(p.Name),
				"template":   tmplID,
				"entryFile":  entryAbs,
				"entryRel":   entryRel,
				"files":      createdRel,
				"opened":     openAfter,
				"workspace":  openResult,
			}, nil
		},
	})
}

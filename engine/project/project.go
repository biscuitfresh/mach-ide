// Package project models Mach's L1 IntelliJ-style Polyglot Workspace:
// Modules, ContentRoots, Facets (Go modules/workspaces, Flutter apps, Dart
// packages, Protobuf schemas), and explicit SDK references.
//
// Layer: L1 (depends only on L0).
package project

import (
	"path/filepath"
	"sort"
	"strings"

	"mach.dev/engine/vfs"
)

// FacetKind describes language/framework capabilities attached to a Module.
type FacetKind string

const (
	FacetGoModule    FacetKind = "go.module"
	FacetGoWorkspace FacetKind = "go.workspace"
	FacetFlutterApp  FacetKind = "flutter.app"
	FacetDartPackage FacetKind = "dart.package"
	FacetJavaMaven   FacetKind = "java.maven"
	FacetJavaGradle  FacetKind = "java.gradle"
	FacetJavaProject FacetKind = "java.project"
	FacetProtobuf    FacetKind = "proto.schema"
)

// Facet holds parsed metadata for a specific capability on a Module.
type Facet struct {
	Kind       FacetKind         `json:"kind"`
	ConfigPath string            `json:"configPath"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

// SDKRef identifies an explicit Go or Flutter/Dart SDK bound to a Module or Workspace.
type SDKRef struct {
	Kind    string `json:"kind"` // "go" | "flutter" | "dart"
	Version string `json:"version"`
	HomeDir string `json:"homeDir,omitempty"`
}

// Module is an IntelliJ-style unit of source roots and facets within a Workspace.
type Module struct {
	Name         string   `json:"name"`
	RootDir      string   `json:"rootDir"`
	ContentRoots []string `json:"contentRoots"`
	Facets       []Facet  `json:"facets"`
}

// Workspace is the top-level polyglot project model owned by Engine Session.
type Workspace struct {
	Name      string   `json:"name"`
	RootDir   string   `json:"rootDir"`
	FileCount int      `json:"fileCount"`
	Modules   []Module `json:"modules"`
	SDKs      []SDKRef `json:"sdks,omitempty"`
}

// HasFacet reports whether any module in the workspace carries the given FacetKind.
func (w Workspace) HasFacet(kind FacetKind) bool {
	for _, m := range w.Modules {
		for _, f := range m.Facets {
			if f.Kind == kind {
				return true
			}
		}
	}
	return false
}

// Discover scans rootDir via fsys and constructs a multi-module polyglot Workspace,
// detecting Go workspaces/modules, Flutter apps, Dart packages, and Protobuf schemas.
func Discover(fsys vfs.FS, rootDir string) (Workspace, error) {
	cleanRoot := filepath.Clean(rootDir)
	files, err := fsys.WalkFiles(cleanRoot, 50000)
	if err != nil {
		return Workspace{}, err
	}

	byDir := make(map[string]*Module)
	ensureModule := func(dir, defaultName string) *Module {
		m, ok := byDir[dir]
		if !ok {
			m = &Module{
				Name:         defaultName,
				RootDir:      dir,
				ContentRoots: []string{dir},
			}
			byDir[dir] = m
		}
		return m
	}

	var sdks []SDKRef
	seenGoSDK := false
	seenDartSDK := false
	seenJavaSDK := false
	var javaFiles []string

	for _, f := range files {
		base := filepath.Base(f)
		dir := filepath.Dir(f)
		switch base {
		case "go.work":
			raw, _ := fsys.ReadFile(f, 1<<20)
			meta := parseGoDirective(string(raw))
			mod := ensureModule(dir, filepath.Base(dir))
			mod.Facets = append(mod.Facets, Facet{
				Kind:       FacetGoWorkspace,
				ConfigPath: f,
				Metadata:   meta,
			})
		case "go.mod":
			raw, _ := fsys.ReadFile(f, 1<<20)
			meta := parseGoMod(string(raw))
			name := meta["module"]
			if name == "" {
				name = filepath.Base(dir)
			}
			mod := ensureModule(dir, name)
			mod.Name = name
			mod.Facets = append(mod.Facets, Facet{
				Kind:       FacetGoModule,
				ConfigPath: f,
				Metadata:   meta,
			})
			if v := meta["go"]; v != "" && !seenGoSDK {
				seenGoSDK = true
				sdks = append(sdks, SDKRef{Kind: "go", Version: v})
			}
		case "pubspec.yaml":
			raw, _ := fsys.ReadFile(f, 1<<20)
			name, isFlutter, sdkConstraint := parsePubspec(string(raw))
			if name == "" {
				name = filepath.Base(dir)
			}
			mod := ensureModule(dir, name)
			mod.Name = name
			kind := FacetDartPackage
			if isFlutter {
				kind = FacetFlutterApp
			}
			meta := map[string]string{"package": name}
			if sdkConstraint != "" {
				meta["dart_sdk"] = sdkConstraint
			}
			mod.Facets = append(mod.Facets, Facet{
				Kind:       kind,
				ConfigPath: f,
				Metadata:   meta,
			})
			if !seenDartSDK {
				seenDartSDK = true
				sdkKind := "dart"
				if isFlutter {
					sdkKind = "flutter"
				}
				sdks = append(sdks, SDKRef{Kind: sdkKind, Version: sdkConstraint})
			}
		case "pom.xml":
			raw, _ := fsys.ReadFile(f, 1<<20)
			meta := parsePomXML(string(raw))
			name := meta["artifactId"]
			if name == "" {
				name = filepath.Base(dir)
			}
			mod := ensureModule(dir, name)
			mod.Name = name
			mod.Facets = append(mod.Facets, Facet{
				Kind:       FacetJavaMaven,
				ConfigPath: f,
				Metadata:   meta,
			})
			if !seenJavaSDK {
				seenJavaSDK = true
				sdks = append(sdks, SDKRef{Kind: "java", Version: meta["java"]})
			}
		case "settings.gradle", "settings.gradle.kts":
			raw, _ := fsys.ReadFile(f, 1<<20)
			if rn := parseGradleRootName(string(raw)); rn != "" {
				mod := ensureModule(dir, rn)
				mod.Name = rn
			}
		case "build.gradle", "build.gradle.kts":
			raw, _ := fsys.ReadFile(f, 1<<20)
			meta := parseGradleBuild(string(raw))
			name := meta["project"]
			if existing, ok := byDir[dir]; ok && existing.Name != "" && name == "" {
				name = existing.Name
			}
			if name == "" {
				name = filepath.Base(dir)
			}
			mod := ensureModule(dir, name)
			mod.Name = name
			mod.Facets = append(mod.Facets, Facet{
				Kind:       FacetJavaGradle,
				ConfigPath: f,
				Metadata:   meta,
			})
			if !seenJavaSDK {
				seenJavaSDK = true
				sdks = append(sdks, SDKRef{Kind: "java", Version: meta["java"]})
			}
		default:
			if strings.HasSuffix(base, ".java") {
				javaFiles = append(javaFiles, f)
			}
			if strings.HasSuffix(base, ".proto") {
				mod := ensureModule(dir, filepath.Base(dir))
				hasProto := false
				for _, fc := range mod.Facets {
					if fc.Kind == FacetProtobuf {
						hasProto = true
						break
					}
				}
				if !hasProto {
					mod.Facets = append(mod.Facets, Facet{
						Kind:       FacetProtobuf,
						ConfigPath: f,
					})
				}
			}
		}
	}

	if !seenJavaSDK && len(javaFiles) > 0 {
		seenJavaSDK = true
		mod := ensureModule(cleanRoot, filepath.Base(cleanRoot))
		mod.Facets = append(mod.Facets, Facet{
			Kind:       FacetJavaProject,
			ConfigPath: javaFiles[0],
			Metadata:   map[string]string{"build": "javac"},
		})
		sdks = append(sdks, SDKRef{Kind: "java"})
	}

	modules := make([]Module, 0, len(byDir))
	for _, m := range byDir {
		modules = append(modules, *m)
	}
	sort.Slice(modules, func(i, j int) bool {
		return modules[i].RootDir < modules[j].RootDir
	})

	return Workspace{
		Name:      filepath.Base(cleanRoot),
		RootDir:   cleanRoot,
		FileCount: len(files),
		Modules:   modules,
		SDKs:      sdks,
	}, nil
}

func parseGoMod(src string) map[string]string {
	meta := make(map[string]string)
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			meta["module"] = strings.TrimSpace(strings.TrimPrefix(line, "module "))
		} else if strings.HasPrefix(line, "go ") {
			meta["go"] = strings.TrimSpace(strings.TrimPrefix(line, "go "))
		}
	}
	return meta
}

func parseGoDirective(src string) map[string]string {
	meta := make(map[string]string)
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "go ") {
			meta["go"] = strings.TrimSpace(strings.TrimPrefix(line, "go "))
		}
	}
	return meta
}

func parsePubspec(src string) (name string, isFlutter bool, sdkConstraint string) {
	lines := strings.Split(src, "\n")
	inEnv := false
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
			inEnv = strings.HasPrefix(trimmed, "environment:")
			if strings.HasPrefix(trimmed, "name:") {
				name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "name:")), `"'`)
			}
			if strings.HasPrefix(trimmed, "flutter:") {
				isFlutter = true
			}
			continue
		}
		if trimmed == "sdk: flutter" {
			isFlutter = true
		}
		if inEnv && strings.HasPrefix(trimmed, "sdk:") {
			sdkConstraint = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "sdk:")), `"'`)
		}
	}
	return name, isFlutter, sdkConstraint
}

func parsePomXML(src string) map[string]string {
	meta := map[string]string{"build": "maven"}
	extract := func(tag string) string {
		open := "<" + tag + ">"
		close := "</" + tag + ">"
		i := strings.Index(src, open)
		if i < 0 {
			return ""
		}
		rest := src[i+len(open):]
		j := strings.Index(rest, close)
		if j < 0 {
			return ""
		}
		return strings.TrimSpace(rest[:j])
	}
	// Strip <parent>...</parent> block when finding the module's own groupId/artifactId.
	trimmed := src
	if pStart := strings.Index(trimmed, "<parent>"); pStart >= 0 {
		if pEnd := strings.Index(trimmed[pStart:], "</parent>"); pEnd >= 0 {
			trimmed = trimmed[:pStart] + trimmed[pStart+pEnd+len("</parent>"):]
		}
	}
	extractFrom := func(body, tag string) string {
		open := "<" + tag + ">"
		close := "</" + tag + ">"
		i := strings.Index(body, open)
		if i < 0 {
			return ""
		}
		rest := body[i+len(open):]
		j := strings.Index(rest, close)
		if j < 0 {
			return ""
		}
		return strings.TrimSpace(rest[:j])
	}
	if g := extractFrom(trimmed, "groupId"); g != "" {
		meta["groupId"] = g
	}
	if a := extractFrom(trimmed, "artifactId"); a != "" {
		meta["artifactId"] = a
	}
	for _, verTag := range []string{"maven.compiler.release", "java.version", "maven.compiler.source"} {
		if v := extract(verTag); v != "" && !strings.HasPrefix(v, "${") {
			meta["java"] = v
			break
		}
	}
	return meta
}

func parseGradleBuild(src string) map[string]string {
	meta := map[string]string{"build": "gradle"}
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if idx := strings.Index(line, "JavaLanguageVersion.of("); idx >= 0 {
			rest := line[idx+len("JavaLanguageVersion.of("):]
			if end := strings.IndexByte(rest, ')'); end > 0 {
				meta["java"] = strings.Trim(strings.TrimSpace(rest[:end]), `"'`)
			}
		} else if strings.HasPrefix(line, "sourceCompatibility") {
			if eq := strings.IndexByte(line, '='); eq >= 0 {
				v := strings.Trim(strings.TrimSpace(line[eq+1:]), `"'`)
				v = strings.TrimPrefix(v, "JavaVersion.VERSION_")
				v = strings.ReplaceAll(v, "_", ".")
				if v != "" {
					meta["java"] = v
				}
			}
		} else if strings.HasPrefix(line, "group") && strings.Contains(line, "=") {
			if eq := strings.IndexByte(line, '='); eq >= 0 {
				if g := strings.Trim(strings.TrimSpace(line[eq+1:]), `"'`); g != "" {
					meta["group"] = g
				}
			}
		} else if strings.Contains(line, "mainClass") && (strings.Contains(line, "=") || strings.Contains(line, ".set(")) {
			if q1 := strings.IndexAny(line, `"'`); q1 >= 0 {
				rest := line[q1+1:]
				if q2 := strings.IndexAny(rest, `"'`); q2 > 0 {
					meta["mainClass"] = rest[:q2]
				}
			}
		}
		if strings.Contains(line, "org.springframework.boot") {
			meta["springBoot"] = "true"
		}
		if line == "application" || strings.Contains(line, `id("application")`) || strings.Contains(line, `id 'application'`) {
			meta["application"] = "true"
		}
	}
	return meta
}

func parseGradleRootName(src string) string {
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "rootProject.name") {
			if eq := strings.IndexByte(line, '='); eq >= 0 {
				return strings.Trim(strings.TrimSpace(line[eq+1:]), `"'`)
			}
		}
	}
	return ""
}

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
		default:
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

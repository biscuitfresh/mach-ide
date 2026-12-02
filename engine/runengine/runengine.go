// Package runengine models Mach's L4 schema-typed Run/Debug Configurations
// (replacing VS Code's raw launch.json with IntelliJ-style structured runners,
// including Compound Go Backend + Flutter App configurations).
//
// Layer: L4 (depends only on L0-L3).
package runengine

import (
	"path/filepath"

	"mach.dev/engine/dap"
	"mach.dev/engine/project"
)

type ConfigKind string

const (
	ConfigGoBinary      ConfigKind = "go.binary"
	ConfigGoTest        ConfigKind = "go.test"
	ConfigFlutterApp    ConfigKind = "flutter.app"
	ConfigFlutterTest   ConfigKind = "flutter.test"
	ConfigCompoundStack ConfigKind = "compound.fullstack"
)

// Configuration is a typed Run/Debug configuration synthesized from or saved in a Workspace.
type Configuration struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Kind        ConfigKind     `json:"kind"`
	WorkingDir  string         `json:"workingDir"`
	Target      string         `json:"target"`
	Args        []string       `json:"args,omitempty"`
	Debugger    dap.AdapterKind `json:"debugger,omitempty"`
	CompoundIDs []string       `json:"compoundIds,omitempty"`
}

// SynthesizeDefaults generates ready-to-run IntelliJ-style configurations from
// discovered Go and Flutter modules — including a 1-click Compound stack when both exist!
func SynthesizeDefaults(ws project.Workspace) []Configuration {
	var configs []Configuration
	var goID, flutterID string

	for _, mod := range ws.Modules {
		for _, fc := range mod.Facets {
			switch fc.Kind {
			case project.FacetGoModule:
				id := "go-test:" + mod.Name
				configs = append(configs, Configuration{
					ID:         id,
					Name:       "Go Tests (" + mod.Name + ")",
					Kind:       ConfigGoTest,
					WorkingDir: mod.RootDir,
					Target:     "./...",
					Debugger:   dap.AdapterDelve,
				})
				if goID == "" {
					goID = id
				}
			case project.FacetFlutterApp:
				id := "flutter-run:" + mod.Name
				configs = append(configs, Configuration{
					ID:         id,
					Name:       "Flutter Run (" + filepath.Base(mod.RootDir) + ")",
					Kind:       ConfigFlutterApp,
					WorkingDir: mod.RootDir,
					Target:     "lib/main.dart",
					Debugger:   dap.AdapterDart,
				})
				if flutterID == "" {
					flutterID = id
				}
			}
		}
	}

	if goID != "" && flutterID != "" {
		configs = append(configs, Configuration{
			ID:          "compound:go+flutter",
			Name:        "Full Stack: Go Engine + Flutter Desktop",
			Kind:        ConfigCompoundStack,
			WorkingDir:  ws.RootDir,
			CompoundIDs: []string{goID, flutterID},
		})
	}
	return configs
}

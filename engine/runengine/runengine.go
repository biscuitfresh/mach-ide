// Package runengine models Mach's L4 schema-typed Run/Debug Configurations
// (replacing VS Code's raw launch.json with IntelliJ-style structured runners,
// including Compound Go Backend + Flutter App configurations).
//
// Layer: L4 (depends only on L0-L3).
package runengine

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"mach.dev/engine/dap"
	"mach.dev/engine/project"
)

type ConfigKind string

const (
	ConfigGoBinary      ConfigKind = "go.binary"
	ConfigGoTest        ConfigKind = "go.test"
	ConfigFlutterApp    ConfigKind = "flutter.app"
	ConfigFlutterTest   ConfigKind = "flutter.test"
	ConfigJavaApp       ConfigKind = "java.app"
	ConfigJavaTest      ConfigKind = "java.test"
	ConfigGradleTask    ConfigKind = "java.gradleTask"
	ConfigCompoundStack ConfigKind = "compound.fullstack"
	ConfigShellCommand  ConfigKind = "shell.command"
)

// Configuration is a typed Run/Debug configuration synthesized from or saved in a Workspace.
type Configuration struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Kind        ConfigKind      `json:"kind"`
	WorkingDir  string          `json:"workingDir"`
	Target      string          `json:"target"`
	Args        []string        `json:"args,omitempty"`
	Env         []string        `json:"env,omitempty"`
	Debugger    dap.AdapterKind `json:"debugger,omitempty"`
	CompoundIDs []string        `json:"compoundIds,omitempty"`
	Temporary   bool            `json:"temporary,omitempty"`
}

// ValidateConfiguration verifies a user-created or persisted Run Configuration.
func ValidateConfiguration(cfg Configuration) error {
	if strings.TrimSpace(cfg.Name) == "" {
		return errors.New("run configuration name is required")
	}
	if len(cfg.Name) > 120 {
		return errors.New("run configuration name must be <= 120 characters")
	}
	for _, s := range []string{cfg.ID, cfg.Name, cfg.WorkingDir, cfg.Target} {
		if strings.ContainsRune(s, '\x00') {
			return errors.New("run configuration contains invalid NUL byte")
		}
	}
	switch cfg.Kind {
	case ConfigGoBinary, ConfigGoTest, ConfigFlutterApp, ConfigFlutterTest, ConfigJavaApp, ConfigJavaTest, ConfigGradleTask, ConfigCompoundStack, ConfigShellCommand:
	default:
		return fmt.Errorf("unsupported run configuration kind %q", cfg.Kind)
	}
	if cfg.Kind == ConfigShellCommand && strings.TrimSpace(cfg.Target) == "" {
		return errors.New("shell.command configuration requires a non-empty target command")
	}
	for _, a := range cfg.Args {
		if strings.ContainsRune(a, '\x00') {
			return errors.New("run configuration arg contains invalid NUL byte")
		}
	}
	for _, e := range cfg.Env {
		if strings.ContainsRune(e, '\x00') {
			return errors.New("run configuration env contains invalid NUL byte")
		}
		if e != "" && !strings.Contains(e, "=") {
			return fmt.Errorf("run configuration env %q must be KEY=VALUE", e)
		}
	}
	return nil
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
			case project.FacetJavaGradle:
				runTask := "run"
				runName := "Gradle Run (" + mod.Name + ")"
				if fc.Metadata["springBoot"] == "true" {
					runTask = "bootRun"
					runName = "Spring Boot Run (" + mod.Name + ")"
				}
				configs = append(configs,
					Configuration{
						ID:         "gradle-run:" + mod.Name,
						Name:       runName,
						Kind:       ConfigGradleTask,
						WorkingDir: mod.RootDir,
						Target:     runTask,
						Debugger:   dap.AdapterJava,
					},
					Configuration{
						ID:         "gradle-test:" + mod.Name,
						Name:       "Gradle Tests (" + mod.Name + ")",
						Kind:       ConfigGradleTask,
						WorkingDir: mod.RootDir,
						Target:     "test",
						Debugger:   dap.AdapterJava,
					},
					Configuration{
						ID:         "gradle-build:" + mod.Name,
						Name:       "Gradle Build (" + mod.Name + ")",
						Kind:       ConfigGradleTask,
						WorkingDir: mod.RootDir,
						Target:     "build",
						Debugger:   dap.AdapterJava,
					},
				)
			case project.FacetJavaMaven, project.FacetJavaProject:
				appID := "java-run:" + mod.Name
				configs = append(configs, Configuration{
					ID:         appID,
					Name:       "Java Run (" + mod.Name + ")",
					Kind:       ConfigJavaApp,
					WorkingDir: mod.RootDir,
					Target:     "",
					Debugger:   dap.AdapterJava,
				})
				if fc.Kind == project.FacetJavaMaven {
					configs = append(configs, Configuration{
						ID:         "java-test:" + mod.Name,
						Name:       "Java Tests (" + mod.Name + ")",
						Kind:       ConfigJavaTest,
						WorkingDir: mod.RootDir,
						Target:     "",
						Debugger:   dap.AdapterJava,
					})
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

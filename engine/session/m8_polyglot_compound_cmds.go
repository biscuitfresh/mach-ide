package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"mach.dev/engine/doc"
	"mach.dev/engine/langjava"
	"mach.dev/engine/lsp"
	"mach.dev/engine/polyglot"
	"mach.dev/engine/runengine"
)

func (s *Session) polyglotOverlaysLocked() map[string]string {
	out := make(map[string]string, len(s.docs))
	for _, snap := range s.docs {
		ext := strings.ToLower(filepath.Ext(snap.Path))
		switch ext {
		case ".go", ".dart", ".proto", ".yaml", ".yml":
			out[filepath.Clean(snap.Path)] = snap.Rope.String()
		}
	}
	return out
}

func (s *Session) rebuildPolyglotGraph() polyglot.Graph {
	s.mu.RLock()
	rootDir := s.workspace.RootDir
	overlays := s.polyglotOverlaysLocked()
	s.mu.RUnlock()

	graph, _ := polyglot.BuildGraph(s.fsys, rootDir, overlays)
	if graph.Edges == nil {
		graph.Edges = []polyglot.CrossLangEdge{}
	}
	if graph.ByKind == nil {
		graph.ByKind = make(map[polyglot.BridgeKind]int)
	}

	s.mu.Lock()
	s.polyglotGraph = graph
	s.mu.Unlock()
	return graph
}

func (s *Session) ensurePolyglotGraph() polyglot.Graph {
	s.mu.RLock()
	g := s.polyglotGraph
	hasEdges := len(g.Edges) > 0
	s.mu.RUnlock()
	if hasEdges {
		return g
	}
	return s.rebuildPolyglotGraph()
}

func polyglotTargetsForEdges(fromLang doc.LanguageID, edges []polyglot.CrossLangEdge) []lsp.Location {
	locs := make([]lsp.Location, 0, len(edges))
	for _, e := range edges {
		var target polyglot.EndpointRef
		if fromLang == doc.LangDart {
			target = e.GoSide
		} else {
			target = e.DartSide
		}
		line0 := target.Line - 1
		if line0 < 0 {
			line0 = 0
		}
		locs = append(locs, lsp.Location{
			Path:   target.Path,
			Line:   line0,
			Col:    0,
			Source: "polyglot:" + string(e.Kind),
		})
	}
	return locs
}

func (s *Session) resolveConfigToSpecsLocked(cfg runengine.Configuration, byID map[string]runengine.Configuration, seen map[string]bool) []runengine.ProcessSpec {
	if seen[cfg.ID] && cfg.ID != "" {
		return nil
	}
	if cfg.ID != "" {
		seen[cfg.ID] = true
	}
	goBin := s.goToolchain.GoBinary
	if goBin == "" {
		goBin = "go"
	}
	flutterBin := s.flutterSDK.FlutterBinary
	if flutterBin == "" {
		flutterBin = "flutter"
	}

	switch cfg.Kind {
	case runengine.ConfigCompoundStack:
		var specs []runengine.ProcessSpec
		for _, subID := range cfg.CompoundIDs {
			if sub, ok := byID[subID]; ok {
				specs = append(specs, s.resolveConfigToSpecsLocked(sub, byID, seen)...)
			}
		}
		return specs
	case runengine.ConfigGoTest:
		target := cfg.Target
		if target == "" {
			target = "./..."
		}
		args := append([]string{"test", target}, cfg.Args...)
		return []runengine.ProcessSpec{{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Kind:       cfg.Kind,
			Binary:     goBin,
			Args:       args,
			WorkingDir: cfg.WorkingDir,
			Env:        append([]string(nil), cfg.Env...),
		}}
	case runengine.ConfigGoBinary:
		target := cfg.Target
		if target == "" {
			target = "."
		}
		args := append([]string{"run", target}, cfg.Args...)
		return []runengine.ProcessSpec{{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Kind:       cfg.Kind,
			Binary:     goBin,
			Args:       args,
			WorkingDir: cfg.WorkingDir,
			Env:        append([]string(nil), cfg.Env...),
		}}
	case runengine.ConfigFlutterApp:
		args := []string{"run"}
		if cfg.Target != "" {
			args = append(args, "-t", cfg.Target)
		}
		args = append(args, cfg.Args...)
		return []runengine.ProcessSpec{{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Kind:       cfg.Kind,
			Binary:     flutterBin,
			Args:       args,
			WorkingDir: cfg.WorkingDir,
			Env:        append([]string(nil), cfg.Env...),
		}}
	case runengine.ConfigFlutterTest:
		args := []string{"test"}
		if cfg.Target != "" {
			args = append(args, cfg.Target)
		}
		args = append(args, cfg.Args...)
		return []runengine.ProcessSpec{{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Kind:       cfg.Kind,
			Binary:     flutterBin,
			Args:       args,
			WorkingDir: cfg.WorkingDir,
			Env:        append([]string(nil), cfg.Env...),
		}}
	case runengine.ConfigJavaApp, runengine.ConfigJavaTest:
		kind := langjava.TargetMain
		if cfg.Kind == runengine.ConfigJavaTest {
			kind = langjava.TargetTest
		}
		bin, args, err := langjava.ResolveRunCommand(cfg.WorkingDir, kind, cfg.Target, cfg.Target, s.javaToolchain)
		if err != nil {
			return nil
		}
		args = append(args, cfg.Args...)
		return []runengine.ProcessSpec{{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Kind:       cfg.Kind,
			Binary:     bin,
			Args:       args,
			WorkingDir: cfg.WorkingDir,
			Env:        append([]string(nil), cfg.Env...),
		}}
	case runengine.ConfigGradleTask:
		task := strings.TrimSpace(cfg.Target)
		if task == "" {
			task = "build"
		}
		bin, _ := langjava.ResolveGradleBinary(cfg.WorkingDir, s.javaToolchain)
		args := append([]string{task}, cfg.Args...)
		return []runengine.ProcessSpec{{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Kind:       cfg.Kind,
			Binary:     bin,
			Args:       args,
			WorkingDir: cfg.WorkingDir,
			Env:        append([]string(nil), cfg.Env...),
		}}
	case runengine.ConfigShellCommand:
		cmdLine := strings.TrimSpace(cfg.Target)
		if cmdLine == "" {
			return nil
		}
		if len(cfg.Args) > 0 {
			cmdLine = cmdLine + " " + strings.Join(cfg.Args, " ")
		}
		return []runengine.ProcessSpec{{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Kind:       cfg.Kind,
			Binary:     "sh",
			Args:       []string{"-c", cmdLine},
			WorkingDir: cfg.WorkingDir,
			Env:        append([]string(nil), cfg.Env...),
		}}
	default:
		return nil
	}
}

func (s *Session) resolveCompoundSpecs(configID, configName string) (string, []runengine.ProcessSpec, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.runConfigs) == 0 {
		return "", nil, fmt.Errorf("%w: no run configurations available; open a workspace or pass specs", ErrInvalidParams)
	}
	byID := make(map[string]runengine.Configuration, len(s.runConfigs))
	for _, c := range s.runConfigs {
		byID[c.ID] = c
	}

	var chosen *runengine.Configuration
	if id := strings.TrimSpace(configID); id != "" {
		if c, ok := byID[id]; ok {
			chosen = &c
		} else {
			return "", nil, fmt.Errorf("%w: unknown run configuration %q", ErrInvalidParams, id)
		}
	} else if name := strings.TrimSpace(configName); name != "" {
		for i := range s.runConfigs {
			if s.runConfigs[i].Name == name {
				chosen = &s.runConfigs[i]
				break
			}
		}
		if chosen == nil {
			return "", nil, fmt.Errorf("%w: unknown run configuration %q", ErrInvalidParams, name)
		}
	} else {
		for i := range s.runConfigs {
			if s.runConfigs[i].Kind == runengine.ConfigCompoundStack {
				chosen = &s.runConfigs[i]
				break
			}
		}
		if chosen == nil {
			chosen = &s.runConfigs[0]
		}
	}

	specs := s.resolveConfigToSpecsLocked(*chosen, byID, make(map[string]bool))
	if len(specs) == 0 {
		return "", nil, fmt.Errorf("%w: configuration %q produced zero runnable processes", ErrInvalidParams, chosen.Name)
	}
	return chosen.Name, specs, nil
}

func registerM8PolyglotAndCompoundCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "polyglot.graph",
		Summary:     "Build or inspect the cross-language Go <-> Flutter/Dart symbol bridge graph (Protobuf/gRPC, JSON-RPC, OpenAPI, dart:ffi)",
		ParamSchema: `{"refresh": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Refresh bool `json:"refresh"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			var graph polyglot.Graph
			if p.Refresh {
				graph = s.rebuildPolyglotGraph()
			} else {
				graph = s.ensurePolyglotGraph()
			}
			edges := graph.Edges
			if edges == nil {
				edges = []polyglot.CrossLangEdge{}
			}
			byKind := graph.ByKind
			if byKind == nil {
				byKind = make(map[polyglot.BridgeKind]int)
			}
			return map[string]any{
				"edges":  edges,
				"byKind": byKind,
				"total":  len(edges),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "polyglot.navigate",
		Summary:     "Resolve cross-language Go <-> Dart bridge targets at a document line (gRPC, JSON-RPC, OpenAPI, FFI)",
		ParamSchema: `{"docId": "string", "line": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Line  int    `json:"line"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Line < 0 {
				return nil, fmt.Errorf("%w: line must be non-negative", ErrInvalidParams)
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			lineText := ""
			if p.Line < snap.Rope.LineCount() {
				lineText, _ = snap.Rope.LineText(p.Line)
			}
			graph := s.ensurePolyglotGraph()
			edges := graph.ResolveAt(snap.Path, p.Line, lineText)
			if edges == nil {
				edges = []polyglot.CrossLangEdge{}
			}
			targets := polyglotTargetsForEdges(snap.Language, edges)
			return map[string]any{
				"docId":   snap.ID,
				"line":    p.Line,
				"edges":   edges,
				"targets": targets,
				"count":   len(edges),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.startCompound",
		Summary:     "Launch a single or Compound Go + Flutter process group inside the unified log Multiplexer",
		ParamSchema: `{"configId": "optional string", "configName": "optional string", "specs": "optional []ProcessSpec"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ConfigID   string                  `json:"configId"`
				ConfigName string                  `json:"configName"`
				Specs      []runengine.ProcessSpec `json:"specs"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}

			cfgName := strings.TrimSpace(p.ConfigName)
			var specs []runengine.ProcessSpec
			if len(p.Specs) > 0 {
				for i, sp := range p.Specs {
					bin := strings.TrimSpace(sp.Binary)
					if bin == "" || strings.ContainsRune(bin, '\x00') {
						return nil, fmt.Errorf("%w: specs[%d].binary is invalid", ErrInvalidParams, i)
					}
					if strings.ContainsRune(sp.WorkingDir, '\x00') {
						return nil, fmt.Errorf("%w: specs[%d].workingDir is invalid", ErrInvalidParams, i)
					}
				}
				if cfgName == "" {
					cfgName = "Compound Run"
				}
				specs = p.Specs
			} else {
				var err error
				cfgName, specs, err = s.resolveCompoundSpecs(p.ConfigID, p.ConfigName)
				if err != nil {
					return nil, err
				}
			}

			st, err := s.multiplexer.Start(cfgName, specs)
			if err != nil {
				return nil, err
			}
			return st, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.logs",
		Summary:     "Read live multiplexed stdout/stderr logs (with parsed Go/Dart stack links) and process status",
		ParamSchema: `{"since": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Since int `json:"since"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Since < 0 {
				return nil, fmt.Errorf("%w: since must be non-negative", ErrInvalidParams)
			}
			logs := s.multiplexer.Logs(p.Since)
			if logs == nil {
				logs = []runengine.LogEntry{}
			}
			return map[string]any{
				"status": s.multiplexer.Status(),
				"logs":   logs,
				"count":  len(logs),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.stopCompound",
		Summary:     "Stop all running child processes in the active Compound Multiplexer run",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.multiplexer.Stop()
			return s.multiplexer.Status(), nil
		},
	})
}

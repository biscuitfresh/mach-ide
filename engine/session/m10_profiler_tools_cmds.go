package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
	"mach.dev/engine/runengine"
)

func (s *Session) coverageForDocLocked(path string) map[int]string {
	clean := filepath.Clean(path)
	src := s.coverageLines[clean]
	if len(src) == 0 {
		return nil
	}
	out := make(map[int]string, len(src))
	for ln, st := range src {
		out[ln] = st
	}
	return out
}

func (s *Session) profileHintsForDocLocked(path string) map[int]string {
	clean := filepath.Clean(path)
	src := s.profileHints[clean]
	if len(src) == 0 {
		return nil
	}
	out := make(map[int]string, len(src))
	for ln, label := range src {
		out[ln] = label
	}
	return out
}

func registerM10ProfilerAndToolsCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "profile.goBenchmark",
		Summary:     "Profile a Go benchmark with CPU & memory pprof flamegraphs and populate inline per-line editor annotations",
		ParamSchema: `{"workingDir": "optional string", "package": "optional string", "benchmark": "string", "benchTime": "optional string", "mode": "optional cpu|mem|both"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir string `json:"workingDir"`
				Package    string `json:"package"`
				Benchmark  string `json:"benchmark"`
				BenchTime  string `json:"benchTime"`
				Mode       string `json:"mode"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			goBin := s.goToolchain.GoBinary
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			s.mu.RUnlock()

			if workDir == "" {
				return nil, fmt.Errorf("%w: workingDir is required when no workspace is open", ErrInvalidParams)
			}
			if strings.TrimSpace(p.Benchmark) == "" {
				return nil, fmt.Errorf("%w: benchmark is required", ErrInvalidParams)
			}
			switch p.Mode {
			case "", "cpu", "mem", "both":
			default:
				return nil, fmt.Errorf("%w: mode must be cpu|mem|both", ErrInvalidParams)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			rep, err := langgo.ProfileBenchmark(ctx, langgo.ProfileRequest{
				GoBinary:   goBin,
				WorkingDir: filepath.Clean(workDir),
				Package:    p.Package,
				Benchmark:  p.Benchmark,
				BenchTime:  p.BenchTime,
				Mode:       p.Mode,
			})
			if err != nil {
				return nil, err
			}

			s.mu.Lock()
			s.profileHints = make(map[string]map[int]string)
			for _, ann := range rep.Annotations {
				clean := filepath.Clean(ann.Path)
				if s.profileHints[clean] == nil {
					s.profileHints[clean] = make(map[int]string)
				}
				s.profileHints[clean][ann.Line] = ann.Label
			}
			s.mu.Unlock()
			return rep, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "coverage.run",
		Summary:     "Run or import Go (`go test -coverprofile`) or Flutter (`lcov.info`) test coverage and update editor coverage gutters",
		ParamSchema: `{"workingDir": "optional string", "kind": "go|flutter", "package": "optional string", "profilePath": "optional string", "rawProfile": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir  string `json:"workingDir"`
				Kind        string `json:"kind"`
				Package     string `json:"package"`
				ProfilePath string `json:"profilePath"`
				RawProfile  string `json:"rawProfile"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			kind := strings.TrimSpace(p.Kind)
			if kind == "" {
				kind = "go"
			}
			if kind != "go" && kind != "flutter" {
				return nil, fmt.Errorf("%w: kind must be \"go\" or \"flutter\"", ErrInvalidParams)
			}

			s.mu.RLock()
			goBin := s.goToolchain.GoBinary
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			s.mu.RUnlock()

			if kind == "flutter" {
				lcovRaw := p.RawProfile
				if strings.TrimSpace(lcovRaw) == "" {
					lcovPath := strings.TrimSpace(p.ProfilePath)
					if lcovPath == "" && workDir != "" {
						lcovPath = filepath.Join(workDir, "coverage", "lcov.info")
					}
					if lcovPath == "" {
						return nil, fmt.Errorf("%w: profilePath, rawProfile, or open workspace is required", ErrInvalidParams)
					}
					b, err := os.ReadFile(filepath.Clean(lcovPath))
					if err != nil {
						return nil, fmt.Errorf("%w: read lcov.info: %v", ErrInvalidParams, err)
					}
					lcovRaw = string(b)
				}
				rep := langflutter.ParseLCOV(workDir, lcovRaw)
				s.mu.Lock()
				for _, f := range rep.Files {
					clean := filepath.Clean(f.Path)
					s.coverageLines[clean] = f.LineStatus
				}
				s.mu.Unlock()
				return rep, nil
			}

			var rep langgo.CoverageReport
			if strings.TrimSpace(p.RawProfile) != "" {
				rep = langgo.ParseGoCoverProfile("", workDir, p.RawProfile)
			} else {
				if workDir == "" && strings.TrimSpace(p.ProfilePath) == "" {
					return nil, fmt.Errorf("%w: workingDir, profilePath, or rawProfile is required", ErrInvalidParams)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				var err error
				rep, err = langgo.RunGoCoverage(ctx, langgo.CoverageRequest{
					GoBinary:    goBin,
					WorkingDir:  filepath.Clean(workDir),
					Package:     p.Package,
					ProfilePath: p.ProfilePath,
				})
				if err != nil {
					return nil, err
				}
			}

			s.mu.Lock()
			for _, f := range rep.Files {
				clean := filepath.Clean(f.Path)
				s.coverageLines[clean] = f.LineStatus
			}
			s.mu.Unlock()
			return rep, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "profile.dartTimeline",
		Summary:     "Analyze Flutter/Dart frame timeline trace events for UI/Raster durations and jank frames",
		ParamSchema: `{"traceJson": "optional string", "tracePath": "optional string", "budgetMs": "optional number"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				TraceJSON string  `json:"traceJson"`
				TracePath string  `json:"tracePath"`
				BudgetMs  float64 `json:"budgetMs"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.BudgetMs < 0 || p.BudgetMs > 1000 {
				return nil, fmt.Errorf("%w: budgetMs must be in 0..1000", ErrInvalidParams)
			}
			budget := p.BudgetMs
			if budget == 0 {
				budget = 8.33
			}

			traceRaw := strings.TrimSpace(p.TraceJSON)
			if traceRaw == "" && strings.TrimSpace(p.TracePath) != "" {
				b, err := os.ReadFile(filepath.Clean(p.TracePath))
				if err != nil {
					return nil, fmt.Errorf("%w: read tracePath: %v", ErrInvalidParams, err)
				}
				traceRaw = string(b)
			}
			if traceRaw == "" {
				return langflutter.TimelineReport{
					Attached: false,
					Source:   "vm-unattached",
					BudgetMs: budget,
					Frames:   []langflutter.FrameTiming{},
				}, nil
			}
			rep, err := langflutter.ParseDartTimeline(traceRaw, budget)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return rep, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "tools.runHttp",
		Summary:     "Parse and execute an HTTP request from an IntelliJ-style .http file or inline source",
		ParamSchema: `{"docId": "optional string", "path": "optional string", "source": "optional string", "requestIndex": "optional int", "variables": "optional map[string]string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID        string            `json:"docId"`
				Path         string            `json:"path"`
				Source       string            `json:"source"`
				RequestIndex int               `json:"requestIndex"`
				Variables    map[string]string `json:"variables"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.RequestIndex < 0 {
				return nil, fmt.Errorf("%w: requestIndex must be non-negative", ErrInvalidParams)
			}
			src := p.Source
			if strings.TrimSpace(src) == "" && strings.TrimSpace(p.DocID) != "" {
				s.mu.RLock()
				snap, ok := s.docs[doc.DocID(p.DocID)]
				s.mu.RUnlock()
				if !ok {
					return nil, ErrUnknownDoc
				}
				src = snap.Rope.String()
			} else if strings.TrimSpace(src) == "" && strings.TrimSpace(p.Path) != "" {
				b, err := s.fsys.ReadFile(filepath.Clean(p.Path), 4<<20)
				if err != nil {
					return nil, err
				}
				src = string(b)
			}
			if strings.TrimSpace(src) == "" {
				return nil, fmt.Errorf("%w: source, docId, or path is required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			resp, specs, err := runengine.RunHTTPRequestFromSource(ctx, src, p.RequestIndex, p.Variables)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return map[string]any{
				"response":     resp,
				"requestCount": len(specs),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "tools.dbSchema",
		Summary:     "Browse SQLite, PostgreSQL, or .sql DDL schemas (tables, columns, keys, indexes) without CGo",
		ParamSchema: `{"path": "optional string", "dsn": "optional string", "query": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path  string `json:"path"`
				DSN   string `json:"dsn"`
				Query string `json:"query"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			targetPath := strings.TrimSpace(p.Path)
			if targetPath != "" && !filepath.IsAbs(targetPath) {
				s.mu.RLock()
				root := s.workspace.RootDir
				s.mu.RUnlock()
				if root != "" {
					targetPath = filepath.Join(root, filepath.FromSlash(targetPath))
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			rep, err := runengine.InspectDatabaseSchema(ctx, targetPath, p.DSN, p.Query)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return rep, nil
		},
	})
}

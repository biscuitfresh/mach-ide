package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"mach.dev/engine/dap"
)

const javaDAPInstallHint = "Install java-debug-adapter (Microsoft java-debug) on PATH or configure in Settings -> SDKs & Build Tools"

// WatchEval holds one watch expression and its most recent evaluated result.
type WatchEval struct {
	Expr               string `json:"expr"`
	Value              string `json:"value,omitempty"`
	Type               string `json:"type,omitempty"`
	VariablesReference int64  `json:"variablesReference,omitempty"`
	Error              string `json:"error,omitempty"`
}

// ConfigureJavaDAPLauncher overrides the Java DAP binary/args/env used by `debug.startJava`
// (used by integration tests or custom java-debug setups).
func (s *Session) ConfigureJavaDAPLauncher(binary string, args []string, env []string) {
	s.mu.Lock()
	s.javaDAPBin = binary
	s.javaDAPArgs = append([]string(nil), args...)
	s.javaDAPEnv = append([]string(nil), env...)
	s.mu.Unlock()
}

func (s *Session) clearDebugExecutionLocked() {
	s.debugActivePath = ""
	s.debugActiveLine = 0
	s.debugActiveFrameID = 0
	s.debugInlineValues = nil
}

func formatDebugInlineSummary(locals []dap.Variable) string {
	if len(locals) == 0 {
		return ""
	}
	var parts []string
	total := 0
	for _, v := range locals {
		name := strings.TrimSpace(v.Name)
		val := strings.TrimSpace(v.Value)
		if name == "" || val == "" {
			continue
		}
		if len(val) > 28 {
			val = val[:25] + "..."
		}
		seg := name + " = " + val
		if total > 0 && total+len(seg)+2 > 100 {
			break
		}
		parts = append(parts, seg)
		total += len(seg) + 2
		if len(parts) >= 4 {
			break
		}
	}
	return strings.Join(parts, ", ")
}

func (s *Session) setDebugExecutionLocked(path string, line int, frameID int64, locals []dap.Variable) {
	clean := strings.TrimSpace(path)
	if clean == "" || line <= 0 {
		s.clearDebugExecutionLocked()
		return
	}
	clean = filepath.Clean(clean)
	s.debugActivePath = clean
	s.debugActiveLine = line
	s.debugActiveFrameID = frameID
	summary := formatDebugInlineSummary(locals)
	if summary != "" {
		s.debugInlineValues = map[string]map[int]string{
			clean: {line: summary},
		}
	} else {
		s.debugInlineValues = nil
	}
}

func (s *Session) debugOverlayForDocLocked(path string) (int, map[int]string) {
	if s.debugActiveLine <= 0 || s.debugActivePath == "" {
		return 0, nil
	}
	clean := filepath.Clean(path)
	if clean != s.debugActivePath {
		return 0, nil
	}
	return s.debugActiveLine, s.debugInlineValues[clean]
}

func (s *Session) evaluateWatches(ctx context.Context, client *dap.Client, frameID int64) []WatchEval {
	s.mu.RLock()
	exprs := append([]string(nil), s.debugWatches...)
	s.mu.RUnlock()
	if len(exprs) == 0 {
		return []WatchEval{}
	}
	attached := client != nil && client.Status().Attached && frameID > 0
	out := make([]WatchEval, 0, len(exprs))
	for _, expr := range exprs {
		we := WatchEval{Expr: expr}
		if !attached {
			we.Value = "<not paused>"
			out = append(out, we)
			continue
		}
		v, err := client.Evaluate(ctx, frameID, expr)
		if err != nil {
			we.Error = err.Error()
		} else {
			we.Value = v.Value
			we.Type = v.Type
			we.VariablesReference = v.VariablesReference
		}
		out = append(out, we)
	}
	return out
}

func registerTier1DebugCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "debug.startJava",
		Summary:     "Launch a supervised Java DAP session for a Java main class or Gradle/Maven test target",
		ParamSchema: `{"workingDir": "optional string", "mainClass": "optional string", "program": "optional string", "classPaths": "optional []string", "mode": "optional debug|test"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				WorkingDir string   `json:"workingDir"`
				MainClass  string   `json:"mainClass"`
				Program    string   `json:"program"`
				ClassPaths []string `json:"classPaths"`
				Mode       string   `json:"mode"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			mode := strings.TrimSpace(p.Mode)
			if mode == "" {
				mode = "debug"
			}
			if mode != "debug" && mode != "test" {
				return nil, fmt.Errorf("%w: mode must be \"debug\" or \"test\"", ErrInvalidParams)
			}
			if strings.ContainsRune(p.MainClass, '\x00') || strings.ContainsRune(p.Program, '\x00') {
				return nil, fmt.Errorf("%w: invalid mainClass or program", ErrInvalidParams)
			}

			s.mu.RLock()
			workDir := strings.TrimSpace(p.WorkingDir)
			if workDir == "" {
				workDir = s.workspace.RootDir
			}
			javaDAPBin := s.javaDAPBin
			javaDAPArgs := append([]string(nil), s.javaDAPArgs...)
			javaDAPEnv := append([]string(nil), s.javaDAPEnv...)
			allBPs := s.allBreakpointsLocked()
			client := s.dapClient
			s.mu.RUnlock()

			if workDir == "" {
				return nil, fmt.Errorf("%w: workingDir is required when no workspace is open", ErrInvalidParams)
			}
			if javaDAPBin == "" {
				if found, err := exec.LookPath("java-debug-adapter"); err == nil {
					javaDAPBin = found
				} else {
					javaDAPBin = "java-debug-adapter"
				}
			}
			program := strings.TrimSpace(p.Program)
			if program == "" {
				program = workDir
			}

			s.mu.Lock()
			s.clearDebugExecutionLocked()
			s.mu.Unlock()

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st, err := client.Start(ctx, dap.LaunchSpec{
				Adapter:     dap.AdapterJava,
				Binary:      javaDAPBin,
				Args:        javaDAPArgs,
				Env:         javaDAPEnv,
				WorkingDir:  filepath.Clean(workDir),
				Mode:        mode,
				Program:     program,
				MainClass:   strings.TrimSpace(p.MainClass),
				ClassPaths:  p.ClassPaths,
				InstallHint: javaDAPInstallHint,
			}, allBPs)
			if err != nil {
				return st, err
			}
			return st, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.eval",
		Summary:     "Evaluate an expression in the active or specified DAP stack frame",
		ParamSchema: `{"expr": "string", "frameId": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Expr    string `json:"expr"`
				FrameID int64  `json:"frameId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			expr := strings.TrimSpace(p.Expr)
			if expr == "" || len(expr) > 2048 || strings.ContainsRune(expr, '\x00') {
				return nil, fmt.Errorf("%w: expr must be a non-empty string (<= 2048 bytes)", ErrInvalidParams)
			}
			s.mu.RLock()
			client := s.dapClient
			fid := p.FrameID
			if fid <= 0 {
				fid = s.debugActiveFrameID
			}
			s.mu.RUnlock()
			st := client.Status()
			if !st.Attached {
				return map[string]any{
					"attached": false,
					"expr":     expr,
					"error":    "debugger is not attached",
				}, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if fid <= 0 {
				tid := st.StoppedThreadID
				if tid <= 0 {
					if gs, err := client.Goroutines(ctx); err == nil && len(gs) > 0 {
						tid = gs[0].ID
					}
				}
				if tid > 0 {
					if frames, err := client.StackTrace(ctx, tid); err == nil && len(frames) > 0 {
						fid = frames[0].ID
					}
				}
			}
			if fid <= 0 {
				return map[string]any{
					"attached": true,
					"expr":     expr,
					"error":    "no paused stack frame available",
				}, nil
			}
			v, err := client.Evaluate(ctx, fid, expr)
			if err != nil {
				return map[string]any{
					"attached": true,
					"expr":     expr,
					"frameId":  fid,
					"error":    err.Error(),
				}, nil
			}
			return map[string]any{
				"attached": true,
				"expr":     expr,
				"frameId":  fid,
				"result":   v,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.variables",
		Summary:     "Expand child variables for a DAP variablesReference handle",
		ParamSchema: `{"variablesReference": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				VariablesReference int64 `json:"variablesReference"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.VariablesReference <= 0 {
				return nil, fmt.Errorf("%w: variablesReference must be > 0", ErrInvalidParams)
			}
			s.mu.RLock()
			client := s.dapClient
			s.mu.RUnlock()
			if !client.Status().Attached {
				return map[string]any{
					"attached":           false,
					"variablesReference": p.VariablesReference,
					"variables":          []dap.Variable{},
				}, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			vars, err := client.ChildVariables(ctx, p.VariablesReference)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"attached":           true,
				"variablesReference": p.VariablesReference,
				"variables":          vars,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "debug.watches",
		Summary:     "List, add, remove, or clear debugger watch expressions and evaluate them in the active frame",
		ParamSchema: `{"action": "optional list|add|remove|clear", "expr": "optional string", "frameId": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Action  string `json:"action"`
				Expr    string `json:"expr"`
				FrameID int64  `json:"frameId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			action := strings.TrimSpace(p.Action)
			if action == "" {
				action = "list"
			}
			expr := strings.TrimSpace(p.Expr)
			if strings.ContainsRune(expr, '\x00') || len(expr) > 512 {
				return nil, fmt.Errorf("%w: invalid watch expression", ErrInvalidParams)
			}

			s.mu.Lock()
			switch action {
			case "list":
			case "add":
				if expr == "" {
					s.mu.Unlock()
					return nil, fmt.Errorf("%w: expr is required for add", ErrInvalidParams)
				}
				exists := false
				for _, w := range s.debugWatches {
					if w == expr {
						exists = true
						break
					}
				}
				if !exists {
					if len(s.debugWatches) >= 32 {
						s.mu.Unlock()
						return nil, fmt.Errorf("%w: maximum of 32 watch expressions reached", ErrInvalidParams)
					}
					s.debugWatches = append(s.debugWatches, expr)
				}
			case "remove":
				if expr == "" {
					s.mu.Unlock()
					return nil, fmt.Errorf("%w: expr is required for remove", ErrInvalidParams)
				}
				next := s.debugWatches[:0]
				for _, w := range s.debugWatches {
					if w != expr {
						next = append(next, w)
					}
				}
				s.debugWatches = next
			case "clear":
				s.debugWatches = nil
			default:
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: action must be list|add|remove|clear", ErrInvalidParams)
			}
			client := s.dapClient
			fid := p.FrameID
			if fid <= 0 {
				fid = s.debugActiveFrameID
			}
			s.mu.Unlock()

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			evals := s.evaluateWatches(ctx, client, fid)
			return map[string]any{
				"attached": client.Status().Attached,
				"watches":  evals,
				"count":    len(evals),
			}, nil
		},
	})
}

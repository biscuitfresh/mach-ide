package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"mach.dev/engine/doc"
	"mach.dev/engine/langgo"
	"mach.dev/engine/langjava"
	"mach.dev/engine/refactor"
	"mach.dev/engine/text"
)

// ProblemEntry represents one diagnostic in the workspace-wide Problems dock.
type ProblemEntry struct {
	DocID    doc.DocID    `json:"docId"`
	Path     string       `json:"path"`
	Line     int          `json:"line"` // 1-based
	Col      int          `json:"col"`  // 1-based
	Severity doc.Severity `json:"severity"`
	Source   string       `json:"source"`
	Code     string       `json:"code,omitempty"`
	Message  string       `json:"message"`
}

func (s *Session) collectLanguageSnapshots(lang doc.LanguageID) map[string]doc.BufferSnapshot {
	s.mu.RLock()
	rootDir := s.workspace.RootDir
	out := make(map[string]doc.BufferSnapshot, len(s.docs))
	for _, snap := range s.docs {
		if snap.Language == lang {
			out[filepath.Clean(snap.Path)] = snap
		}
	}
	s.mu.RUnlock()

	if rootDir != "" && s.fsys != nil {
		ext := ".go"
		switch lang {
		case doc.LangDart:
			ext = ".dart"
		case doc.LangJava:
			ext = ".java"
		}
		if files, err := s.fsys.WalkFiles(rootDir, 2000); err == nil {
			for _, f := range files {
				if !strings.HasSuffix(f, ext) {
					continue
				}
				clean := filepath.Clean(f)
				if _, already := out[clean]; already {
					continue
				}
				b, err := s.fsys.ReadFile(clean, 2<<20)
				if err != nil {
					continue
				}
				rp, err := text.NewRopeFromBytes(b)
				if err != nil {
					continue
				}
				out[clean] = doc.BufferSnapshot{
					ID:         doc.DocID(clean),
					Path:       clean,
					Language:   lang,
					Revision:   1,
					Rope:       rp,
					Selections: []doc.Selection{{AnchorOffset: 0, HeadOffset: 0}},
				}
			}
		}
	}
	return out
}

func (s *Session) commitRefactorPlan(plan refactor.Plan, previewOnly bool) map[string]any {
	if !previewOnly {
		s.mu.Lock()
		for _, step := range plan.Transaction.Steps {
			s.docs[step.DocID] = step.After
			s.rebuildSyntaxTreeLocked(step.After)
		}
		s.history.Push(plan.Transaction)
		s.mu.Unlock()

		for _, step := range plan.Transaction.Steps {
			s.postEditSync(step.After)
		}
	}
	return map[string]any{
		"kind":        plan.Kind,
		"description": plan.Description,
		"applied":     !previewOnly,
		"fileCount":   len(plan.Files),
		"files":       plan.Files,
	}
}

func resolveSelectionRange(snap doc.BufferSnapshot, startOpt, endOpt *int) (int, int, error) {
	var lo, hi int
	if startOpt != nil && endOpt != nil {
		lo = min(*startOpt, *endOpt)
		hi = max(*startOpt, *endOpt)
	} else if len(snap.Selections) > 0 {
		lo = min(snap.Selections[0].AnchorOffset, snap.Selections[0].HeadOffset)
		hi = max(snap.Selections[0].AnchorOffset, snap.Selections[0].HeadOffset)
	}
	if lo < 0 || hi <= lo || hi > snap.Rope.ByteLen() {
		return 0, 0, fmt.Errorf("%w: non-empty selection range required", ErrInvalidParams)
	}
	return lo, hi, nil
}

func registerM7RefactorCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "code.contextActions",
		Summary:     "Discover or apply IntelliJ Alt+Enter context actions (Go JSON tags, Implement Interface, Flutter Wrap Widget, Rename/Extract)",
		ParamSchema: `{"docId": "string", "line": "optional int", "col": "optional int", "applyActionId": "optional string", "previewOnly": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID         string `json:"docId"`
				Line          *int   `json:"line"`
				Col           *int   `json:"col"`
				ApplyActionID string `json:"applyActionId"`
				PreviewOnly   bool   `json:"previewOnly"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			line, col := 0, 0
			if len(snap.Selections) > 0 {
				if lc, err := snap.Rope.ByteToLineCol(clampInt(snap.Selections[0].HeadOffset, 0, snap.Rope.ByteLen())); err == nil {
					line, col = lc.Line, lc.Col
				}
			}
			if p.Line != nil {
				if *p.Line < 0 {
					return nil, fmt.Errorf("%w: line must be non-negative", ErrInvalidParams)
				}
				line = *p.Line
			}
			if p.Col != nil {
				if *p.Col < 0 {
					return nil, fmt.Errorf("%w: col must be non-negative", ErrInvalidParams)
				}
				col = *p.Col
			}

			if strings.TrimSpace(p.ApplyActionID) != "" {
				var plan refactor.Plan
				var err error
				switch p.ApplyActionID {
				case "go.organizeImports":
					orig := snap.Rope.String()
					updated, changed, orgErr := langgo.OrganizeImports(orig)
					if orgErr != nil {
						return nil, fmt.Errorf("%w: %v", ErrInvalidParams, orgErr)
					}
					if !changed {
						return map[string]any{"applied": false, "changed": false}, nil
					}
					cleanPath := filepath.Clean(snap.Path)
					plan, err = refactor.BuildPlan(
						refactor.Kind("go.organizeImports"),
						"Organize Go Imports & Format",
						map[string]doc.BufferSnapshot{cleanPath: snap},
						map[string][]refactor.TextEdit{
							cleanPath: {{StartOffset: 0, EndOffset: len(orig), NewText: updated}},
						},
					)
				case "go.addJsonTags":
					plan, err = refactor.PlanGoAddJSONTags(snap, line)
				case "flutter.wrapPadding":
					lo, hi, selErr := resolveSelectionRange(snap, nil, nil)
					if selErr != nil {
						return nil, selErr
					}
					plan, err = refactor.PlanWrapFlutterWidget(snap, lo, hi, "Padding")
				case "flutter.wrapColumn":
					lo, hi, selErr := resolveSelectionRange(snap, nil, nil)
					if selErr != nil {
						return nil, selErr
					}
					plan, err = refactor.PlanWrapFlutterWidget(snap, lo, hi, "Column")
				case "flutter.wrapRow":
					lo, hi, selErr := resolveSelectionRange(snap, nil, nil)
					if selErr != nil {
						return nil, selErr
					}
					plan, err = refactor.PlanWrapFlutterWidget(snap, lo, hi, "Row")
				case "flutter.wrapBuilder":
					lo, hi, selErr := resolveSelectionRange(snap, nil, nil)
					if selErr != nil {
						return nil, selErr
					}
					plan, err = refactor.PlanWrapFlutterWidget(snap, lo, hi, "Builder")
				case "flutter.wrapCenter":
					lo, hi, selErr := resolveSelectionRange(snap, nil, nil)
					if selErr != nil {
						return nil, selErr
					}
					plan, err = refactor.PlanWrapFlutterWidget(snap, lo, hi, "Center")
				case "java.generateGettersSetters":
					plan, err = refactor.PlanJavaGenerateGettersSetters(snap, line)
				case "java.generateConstructor":
					plan, err = refactor.PlanJavaGenerateConstructor(snap, line)
				case "java.generateToString":
					plan, err = refactor.PlanJavaGenerateToString(snap, line)
				case "java.organizeImports":
					orig := snap.Rope.String()
					org := langjava.OrganizeImports(orig, true)
					if !org.Changed {
						return map[string]any{
							"applied": false,
							"changed": false,
							"summary": "Java imports already organized",
						}, nil
					}
					cleanPath := filepath.Clean(snap.Path)
					plan, err = refactor.BuildPlan(
						refactor.Kind("java.organizeImports"),
						"Organize Java Imports",
						map[string]doc.BufferSnapshot{cleanPath: snap},
						map[string][]refactor.TextEdit{
							cleanPath: {{StartOffset: 0, EndOffset: len(orig), NewText: org.Source}},
						},
					)
				case "java.format":
					orig := snap.Rope.String()
					formatted, changed, _, fmtErr := langjava.FormatSource(orig, "")
					if fmtErr != nil {
						return nil, fmt.Errorf("%w: %v", ErrInvalidParams, fmtErr)
					}
					if !changed {
						return map[string]any{
							"applied": false,
							"changed": false,
							"summary": "Java file already formatted",
						}, nil
					}
					cleanPath := filepath.Clean(snap.Path)
					plan, err = refactor.BuildPlan(
						refactor.Kind("java.format"),
						"Reformat Java File",
						map[string]doc.BufferSnapshot{cleanPath: snap},
						map[string][]refactor.TextEdit{
							cleanPath: {{StartOffset: 0, EndOffset: len(orig), NewText: formatted}},
						},
					)
				default:
					if strings.HasPrefix(p.ApplyActionID, "java.addImport:") {
						fqn := strings.TrimPrefix(p.ApplyActionID, "java.addImport:")
						orig := snap.Rope.String()
						nextSrc, changed := langjava.AddImport(orig, fqn)
						if !changed {
							return map[string]any{
								"applied": false,
								"changed": false,
								"summary": "Import already present",
							}, nil
						}
						cleanPath := filepath.Clean(snap.Path)
						plan, err = refactor.BuildPlan(
							refactor.Kind("java.addImport"),
							"Import "+fqn,
							map[string]doc.BufferSnapshot{cleanPath: snap},
							map[string][]refactor.TextEdit{
								cleanPath: {{StartOffset: 0, EndOffset: len(orig), NewText: nextSrc}},
							},
						)
					} else {
						return nil, fmt.Errorf("%w: unknown quick intention %q", ErrInvalidParams, p.ApplyActionID)
					}
				}
				if err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
				return s.commitRefactorPlan(plan, p.PreviewOnly), nil
			}

			snaps := s.collectLanguageSnapshots(snap.Language)
			snaps[filepath.Clean(snap.Path)] = snap
			actions := refactor.DiscoverContextActions(snaps, snap, line, col)
			if snap.Language == doc.LangGo {
				if _, changed, orgErr := langgo.OrganizeImports(snap.Rope.String()); orgErr == nil && changed {
					actions = append([]refactor.ContextAction{{
						ID:        "go.organizeImports",
						Title:     "Organize Go Imports & Format (gofmt)",
						Kind:      refactor.Kind("go.organizeImports"),
						CommandID: "code.contextActions",
						Params:    map[string]any{"docId": snap.ID, "applyActionId": "go.organizeImports"},
					}}, actions...)
				}
			}
			if snap.Language == doc.LangJava {
				javaSrc := snap.Rope.String()
				missing := langjava.MissingImportsForSource(javaSrc)
				for _, fqn := range missing {
					actionID := "java.addImport:" + fqn
					actions = append(actions, refactor.ContextAction{
						ID:        actionID,
						Title:     "Import '" + fqn + "'",
						Kind:      refactor.Kind("java.addImport"),
						CommandID: "code.contextActions",
						Params:    map[string]any{"docId": snap.ID, "applyActionId": actionID},
					})
				}
				if org := langjava.OrganizeImports(javaSrc, true); org.Changed {
					actions = append(actions, refactor.ContextAction{
						ID:        "java.organizeImports",
						Title:     "Organize Java Imports (Ctrl+Alt+O)",
						Kind:      refactor.Kind("java.organizeImports"),
						CommandID: "code.contextActions",
						Params:    map[string]any{"docId": snap.ID, "applyActionId": "java.organizeImports"},
					})
				}
				actions = append(actions, refactor.ContextAction{
					ID:        "java.format",
					Title:     "Reformat Java File (Ctrl+Alt+L)",
					Kind:      refactor.Kind("java.format"),
					CommandID: "code.contextActions",
					Params:    map[string]any{"docId": snap.ID, "applyActionId": "java.format"},
				})
			}
			return map[string]any{
				"docId":   snap.ID,
				"line":    line,
				"col":     col,
				"actions": actions,
				"count":   len(actions),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "refactor.rename",
		Summary:     "Preview or atomically apply a multi-file AST/token-aware Rename refactoring (Shift+F6, single-step Ctrl+Z undo)",
		ParamSchema: `{"docId": "string", "newName": "string", "line": "optional int", "col": "optional int", "previewOnly": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID       string `json:"docId"`
				NewName     string `json:"newName"`
				Line        *int   `json:"line"`
				Col         *int   `json:"col"`
				PreviewOnly bool   `json:"previewOnly"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			line, col := 0, 0
			if len(snap.Selections) > 0 {
				if lc, err := snap.Rope.ByteToLineCol(clampInt(snap.Selections[0].HeadOffset, 0, snap.Rope.ByteLen())); err == nil {
					line, col = lc.Line, lc.Col
				}
			}
			if p.Line != nil {
				if *p.Line < 0 {
					return nil, fmt.Errorf("%w: line must be non-negative", ErrInvalidParams)
				}
				line = *p.Line
			}
			if p.Col != nil {
				if *p.Col < 0 {
					return nil, fmt.Errorf("%w: col must be non-negative", ErrInvalidParams)
				}
				col = *p.Col
			}
			snaps := s.collectLanguageSnapshots(snap.Language)
			snaps[filepath.Clean(snap.Path)] = snap

			plan, err := refactor.PlanRename(snaps, snap.Path, line, col, p.NewName)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return s.commitRefactorPlan(plan, p.PreviewOnly), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "refactor.extractFunction",
		Summary:     "Preview or atomically extract selected statements into a new Go, Dart, or Java function/method (Ctrl+Alt+M)",
		ParamSchema: `{"docId": "string", "name": "string", "startOffset": "optional int", "endOffset": "optional int", "previewOnly": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID       string `json:"docId"`
				Name        string `json:"name"`
				StartOffset *int   `json:"startOffset"`
				EndOffset   *int   `json:"endOffset"`
				PreviewOnly bool   `json:"previewOnly"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			lo, hi, err := resolveSelectionRange(snap, p.StartOffset, p.EndOffset)
			if err != nil {
				return nil, err
			}
			plan, err := refactor.PlanExtractFunction(snap, lo, hi, p.Name)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return s.commitRefactorPlan(plan, p.PreviewOnly), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "refactor.javaExtractVariable",
		Summary:     "Preview or atomically extract a selected Java expression into a local variable (Ctrl+Alt+V)",
		ParamSchema: `{"docId": "string", "name": "string", "startOffset": "optional int", "endOffset": "optional int", "previewOnly": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID       string `json:"docId"`
				Name        string `json:"name"`
				StartOffset *int   `json:"startOffset"`
				EndOffset   *int   `json:"endOffset"`
				PreviewOnly bool   `json:"previewOnly"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			if snap.Language != doc.LangJava {
				return nil, fmt.Errorf("%w: document %q is not a Java file", ErrInvalidParams, p.DocID)
			}
			lo, hi, err := resolveSelectionRange(snap, p.StartOffset, p.EndOffset)
			if err != nil {
				return nil, err
			}
			plan, err := refactor.PlanJavaExtractVariable(snap, lo, hi, p.Name)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return s.commitRefactorPlan(plan, p.PreviewOnly), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "refactor.extractFlutterWidget",
		Summary:     "Preview or atomically extract a selected Dart widget expression into a StatelessWidget class (Ctrl+Alt+W)",
		ParamSchema: `{"docId": "string", "name": "string", "startOffset": "optional int", "endOffset": "optional int", "previewOnly": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID       string `json:"docId"`
				Name        string `json:"name"`
				StartOffset *int   `json:"startOffset"`
				EndOffset   *int   `json:"endOffset"`
				PreviewOnly bool   `json:"previewOnly"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			lo, hi, err := resolveSelectionRange(snap, p.StartOffset, p.EndOffset)
			if err != nil {
				return nil, err
			}
			plan, err := refactor.PlanExtractFlutterWidget(snap, lo, hi, p.Name)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return s.commitRefactorPlan(plan, p.PreviewOnly), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "refactor.goImplementInterface",
		Summary:     "Preview or atomically generate missing Go interface method stubs on a struct (Ctrl+I)",
		ParamSchema: `{"docId": "string", "structName": "string", "interfaceName": "string", "previewOnly": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID         string `json:"docId"`
				StructName    string `json:"structName"`
				InterfaceName string `json:"interfaceName"`
				PreviewOnly   bool   `json:"previewOnly"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			snaps := s.collectLanguageSnapshots(doc.LangGo)
			snaps[filepath.Clean(snap.Path)] = snap

			plan, err := refactor.PlanGoImplementInterface(snaps, snap.Path, p.StructName, p.InterfaceName)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return s.commitRefactorPlan(plan, p.PreviewOnly), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.problems",
		Summary:     "Aggregate all live error, warning, and hint diagnostics across open workspace buffers",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.fallbackDiags.flushAll()
			s.mu.RLock()
			var problems []ProblemEntry
			errCount, warnCount := 0, 0
			for _, snap := range s.docs {
				for _, dg := range snap.Diagnostics {
					lc, _ := snap.Rope.ByteToLineCol(clampInt(dg.Start.Offset, 0, snap.Rope.ByteLen()))
					if dg.Severity == doc.SeverityError {
						errCount++
					} else if dg.Severity == doc.SeverityWarning || dg.Severity == doc.SeverityWeakWarning {
						warnCount++
					}
					problems = append(problems, ProblemEntry{
						DocID:    snap.ID,
						Path:     snap.Path,
						Line:     lc.Line + 1,
						Col:      lc.Col + 1,
						Severity: dg.Severity,
						Source:   dg.Source,
						Code:     dg.Code,
						Message:  dg.Message,
					})
				}
			}
			s.mu.RUnlock()

			sort.Slice(problems, func(i, j int) bool {
				if problems[i].Path != problems[j].Path {
					return problems[i].Path < problems[j].Path
				}
				return problems[i].Line < problems[j].Line
			})
			return map[string]any{
				"problems": problems,
				"total":    len(problems),
				"errors":   errCount,
				"warnings": warnCount,
			}, nil
		},
	})
}

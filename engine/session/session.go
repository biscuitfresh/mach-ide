// Package session is Mach's L5 Engine Facade (`Session` + `CommandRegistry`).
// Desktop UI (`mach_desktop`), `mach-cli`, the local JSON-RPC daemon, and the
// MCP server all dispatch operations exclusively through registered commands.
//
// Layer: L5 (depends only on L0-L4 + catalog).
package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mach.dev/engine/agents"
	"mach.dev/engine/dap"
	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/index"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
	"mach.dev/engine/langjava"
	"mach.dev/engine/lsp"
	"mach.dev/engine/ops"
	"mach.dev/engine/plugins"
	"mach.dev/engine/polyglot"
	"mach.dev/engine/project"
	"mach.dev/engine/protocol"
	"mach.dev/engine/runengine"
	"mach.dev/engine/syntax"
	"mach.dev/engine/terminal"
	"mach.dev/engine/text"
	"mach.dev/engine/vcs"
	"mach.dev/engine/vfs"
)

var (
	ErrUnknownCommand = errors.New("session: unknown command id")
	ErrInvalidParams  = errors.New("session: invalid command parameters")
	ErrUnknownDoc     = errors.New("session: document is not open")
)

// CommandHandler executes a validated command against a Session.
type CommandHandler func(s *Session, rawParams json.RawMessage) (any, error)

// CommandSpec describes one entry in the Engine CommandRegistry.
type CommandSpec struct {
	ID          string         `json:"id"`
	Summary     string         `json:"summary"`
	ParamSchema string         `json:"paramSchema"`
	Run         CommandHandler `json:"-"`
}

// CommandRegistry stores all headless-capable IDE Engine commands.
type CommandRegistry struct {
	specs map[string]CommandSpec
	order []string
}

func NewCommandRegistry() *CommandRegistry {
	return &CommandRegistry{specs: make(map[string]CommandSpec)}
}

func (r *CommandRegistry) Register(spec CommandSpec) {
	if _, exists := r.specs[spec.ID]; !exists {
		r.order = append(r.order, spec.ID)
		sort.Strings(r.order)
	}
	r.specs[spec.ID] = spec
}

func (r *CommandRegistry) Find(id string) (CommandSpec, bool) {
	sp, ok := r.specs[id]
	return sp, ok
}

func (r *CommandRegistry) List() []CommandSpec {
	out := make([]CommandSpec, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.specs[id])
	}
	return out
}

// Session owns open workspaces, immutable buffer snapshots, incremental CSTs,
// history, the persistent stub/trigram index, run configurations, preferences,
// and command dispatch.
type Session struct {
	mu             sync.RWMutex
	fsys           vfs.FS
	registry       *CommandRegistry
	prefs          Preferences
	workspace      project.Workspace
	docs           map[doc.DocID]doc.BufferSnapshot
	syntaxTrees    map[doc.DocID]*syntax.IncrementalTree
	selectionStack map[doc.DocID][]doc.Selection
	history        *ops.History
	stubIndex         *index.StubIndex
	polyglotGraph      polyglot.Graph
	runConfigs         []runengine.Configuration
	hiddenRunConfigIDs map[string]bool
	multiplexer        *runengine.Multiplexer
	terminals         *terminal.Manager
	pluginHost        *plugins.Host
	vimState          editorview.VimState
	dockLayout        DockLayout
	keymap            persistedKeymap
	jobPool           *protocol.JobPool
	goToolchain       langgo.ToolchainInfo
	goLSP             *lsp.Supervisor
	flutterSDK        langflutter.SDKInfo
	dartLSP           *lsp.Supervisor
	javaToolchain     langjava.ToolchainInfo
	javaLSP           *lsp.Supervisor
	flutterDaemon     *langflutter.DaemonSupervisor
	vmInspector       *langflutter.VMInspectorClient
	dapClient         *dap.Client
	breakpoints       map[string][]dap.Breakpoint
	coverageLines     map[string]map[int]string
	profileHints      map[string]map[int]string
	delveOverrideBin  string
	delveOverrideArgs []string
	delveOverrideEnv  []string
	flutterDaemonBin  string
	flutterDaemonArgs []string
	flutterDaemonEnv  []string
	dartDAPBin        string
	dartDAPArgs       []string
	dartDAPEnv        []string
	javaDAPBin        string
	javaDAPArgs       []string
	javaDAPEnv        []string
	debugActivePath    string
	debugActiveLine    int
	debugActiveFrameID int64
	debugInlineValues  map[string]map[int]string
	debugWatches       []string
	gitGutter          map[string]map[int]editorview.GitGutterMark
	gitHunks           map[string][]vcs.DiffHunk
	navHistory         []NavLocation
	navIndex           int
	recentFiles        []RecentFileEntry
	bookmarks          []BookmarkEntry
	reloadCount        int
	recentProjects    []RecentProject
	recovery          *recoveryWriter
	fallbackDiags     *diagDebouncer
	lspEdits          map[doc.DocID]pendingLSPEdit // latest single edit per doc, for incremental didChange
	viewCache         *editorview.Cache // gutter/fold memoization for editor.displaySnapshot
	watchMu           sync.Mutex
	watcher           vfs.Watcher
	watcherStop       chan struct{}
	watchVersion      uint64
	watchEvents       []workspaceWatchDelta
	watchConflicts    map[doc.DocID]string
	watchDiskHashes   map[doc.DocID][32]byte
	watchReindex      coalescer // single-flight StubIndex refresh for watcher events
	streamRunner      *runengine.StreamRunner
	agentMgr          *agents.Manager
	updateMgr         *updateInstaller
}

// New creates a Session over fsys with all built-in Engine commands registered.
func New(fsys vfs.FS) *Session {
	if fsys == nil {
		fsys = vfs.NewMemFS()
	}
	prefs := DefaultPreferences()
	_, isOSFS := fsys.(*vfs.OSFS)
	var agentOpts agents.ManagerOptions
	if isOSFS {
		agentOpts = agents.ManagerOptions{PersistEnabled: true}
	} else {
		agentOpts = agents.ManagerOptions{
			PersistEnabled: false,
			LookPath: func(string) (string, string, bool) {
				return "", "missing", false
			},
			ProbeVersion: func(context.Context, string) (string, bool, string) {
				return "", false, ""
			},
		}
	}

	s := &Session{
		fsys:           fsys,
		registry:       NewDefaultRegistry(),
		prefs:          prefs,
		docs:           make(map[doc.DocID]doc.BufferSnapshot),
		syntaxTrees:    make(map[doc.DocID]*syntax.IncrementalTree),
		selectionStack: make(map[doc.DocID][]doc.Selection),
		history:        ops.NewHistory(prefs.HistoryMaxDepth),
		stubIndex:      index.NewStubIndex(),
		multiplexer:    runengine.NewMultiplexer(),
		terminals:      terminal.NewManager(),
		pluginHost:     plugins.NewHost(plugins.DefaultLimits()),
		vimState:       editorview.DefaultVimState(prefs.VimMode),
		dockLayout:     DefaultDockLayout(),
		keymap:         defaultPersistedKeymap(),
		jobPool:        protocol.NewJobPool(4),
		flutterDaemon:  langflutter.NewDaemonSupervisor(),
		vmInspector:    langflutter.NewVMInspectorClient(),
		dapClient:      dap.NewClient(),
		breakpoints:    make(map[string][]dap.Breakpoint),
		coverageLines:  make(map[string]map[int]string),
		profileHints:   make(map[string]map[int]string),
		recovery:       newRecoveryWriter(fsys, recoveryDebounce),
		lspEdits:       make(map[doc.DocID]pendingLSPEdit),
		viewCache:       editorview.NewCache(),
		watchConflicts:  make(map[doc.DocID]string),
		watchDiskHashes: make(map[doc.DocID][32]byte),
		streamRunner:    runengine.NewStreamRunner(),
		agentMgr:        agents.NewManager(agentOpts),
		updateMgr:       newUpdateInstaller(),
		gitGutter:      make(map[string]map[int]editorview.GitGutterMark),
		gitHunks:       make(map[string][]vcs.DiffHunk),
		navIndex:       -1,
	}
	s.fallbackDiags = newDiagDebouncer(fallbackDiagDebounce, s.applyFallbackDiagnostics)
	s.loadGlobalToolchainsLocked()
	s.applyToolchainPreferencesLocked()
	return s
}

// JobPool returns the session's cancellable background job pool.
func (s *Session) JobPool() *protocol.JobPool { return s.jobPool }

// DAPClient returns the session's supervised Debug Adapter Protocol client.
func (s *Session) DAPClient() *dap.Client { return s.dapClient }

// AgentManager returns the session's AI coding agent manager.
func (s *Session) AgentManager() *agents.Manager { return s.agentMgr }

// Close cancels in-flight background jobs, stops LSP/DAP/Flutter supervisors, and releases CST handles.
// resetStateForWorkspaceSwitch tears down per-workspace buffers, diagnostics,
// syntax trees, symbol index, git gutters, and LSP supervisors when switching
// to a different workspace folder so state from the previous project never leaks.
func (s *Session) resetStateForWorkspaceSwitch() {
	s.stopWorkspaceWatcher()
	if s.streamRunner != nil {
		s.streamRunner.StopAll()
	}
	if s.agentMgr != nil {
		s.agentMgr.StopAll()
	}
	s.fallbackDiags.clearAll()

	s.watchMu.Lock()
	s.watchEvents = nil
	s.watchConflicts = make(map[doc.DocID]string)
	s.watchDiskHashes = make(map[doc.DocID][32]byte)
	s.watchMu.Unlock()

	s.mu.Lock()
	for id, tree := range s.syntaxTrees {
		if tree != nil {
			tree.Close()
		}
		delete(s.syntaxTrees, id)
	}
	s.docs = make(map[doc.DocID]doc.BufferSnapshot)
	s.selectionStack = make(map[doc.DocID][]doc.Selection)
	s.lspEdits = make(map[doc.DocID]pendingLSPEdit)
	oldViewCache := s.viewCache
	s.viewCache = editorview.NewCache()
	s.history = ops.NewHistory(s.prefs.HistoryMaxDepth)
	s.stubIndex = index.NewStubIndex()
	s.breakpoints = make(map[string][]dap.Breakpoint)
	s.coverageLines = make(map[string]map[int]string)
	s.profileHints = make(map[string]map[int]string)
	s.gitGutter = make(map[string]map[int]editorview.GitGutterMark)
	s.gitHunks = make(map[string][]vcs.DiffHunk)
	s.debugActivePath = ""
	s.debugActiveLine = 0
	s.debugActiveFrameID = 0
	s.debugInlineValues = nil
	s.navHistory = nil
	s.navIndex = -1
	s.recentFiles = nil
	s.bookmarks = nil
	oldGoLSP := s.goLSP
	s.goLSP = nil
	oldDartLSP := s.dartLSP
	s.dartLSP = nil
	oldJavaLSP := s.javaLSP
	s.javaLSP = nil
	s.mu.Unlock()

	if oldViewCache != nil {
		oldViewCache.Close()
	}
	if oldGoLSP != nil {
		_ = oldGoLSP.Stop(context.Background())
	}
	if oldDartLSP != nil {
		_ = oldDartLSP.Stop(context.Background())
	}
	if oldJavaLSP != nil {
		_ = oldJavaLSP.Stop(context.Background())
	}
}

// Close releases any background watchers, timers, and language/debug processes.
func (s *Session) Close() {
	// Persist any debounced crash-recovery snapshots and stop background timers before tearing down.
	s.stopWorkspaceWatcher()
	if s.streamRunner != nil {
		s.streamRunner.StopAll()
	}
	if s.agentMgr != nil {
		s.agentMgr.StopAll()
	}
	if s.updateMgr != nil {
		s.updateMgr.Close()
	}
	s.fallbackDiags.close()
	s.viewCache.Close()
	s.recovery.close()
	if s.jobPool != nil {
		s.jobPool.Close()
	}
	s.mu.Lock()
	goLSP := s.goLSP
	s.goLSP = nil
	dartLSP := s.dartLSP
	s.dartLSP = nil
	javaLSP := s.javaLSP
	s.javaLSP = nil
	flutterDaemon := s.flutterDaemon
	vmInspector := s.vmInspector
	dapClient := s.dapClient
	for id, tree := range s.syntaxTrees {
		if tree != nil {
			tree.Close()
		}
		delete(s.syntaxTrees, id)
	}
	s.mu.Unlock()
	if goLSP != nil {
		_ = goLSP.Stop(context.Background())
	}
	if dartLSP != nil {
		_ = dartLSP.Stop(context.Background())
	}
	if javaLSP != nil {
		_ = javaLSP.Stop(context.Background())
	}
	if vmInspector != nil {
		vmInspector.Detach()
	}
	if flutterDaemon != nil {
		_ = flutterDaemon.Stop(context.Background())
	}
	if dapClient != nil {
		_ = dapClient.Stop(context.Background())
	}
	if s.multiplexer != nil {
		s.multiplexer.Stop()
	}
	if s.terminals != nil {
		s.terminals.CloseAll()
	}
	if s.pluginHost != nil {
		_ = s.pluginHost.Close(context.Background())
	}
}

const maxCSTBytes = 2 << 20 // 2 MiB guard so 100 MiB logs never thrash CST parsing

func (s *Session) rebuildSyntaxTreeLocked(snap doc.BufferSnapshot) {
	if old, ok := s.syntaxTrees[snap.ID]; ok && old != nil {
		old.Close()
		delete(s.syntaxTrees, snap.ID)
	}
	delete(s.selectionStack, snap.ID)
	if snap.Rope.ByteLen() == 0 || snap.Rope.ByteLen() > maxCSTBytes {
		return
	}
	if inc, err := syntax.NewIncrementalWith(snap.Language, snap.Rope.AppendBytes); err == nil {
		s.syntaxTrees[snap.ID] = inc
	}
}

func (s *Session) applySyntaxEditLocked(before, after doc.BufferSnapshot, editStart, deletedBytes, insertedBytes int) {
	delete(s.selectionStack, before.ID)
	if after.Rope.ByteLen() > maxCSTBytes {
		if old, ok := s.syntaxTrees[before.ID]; ok && old != nil {
			old.Close()
			delete(s.syntaxTrees, before.ID)
		}
		return
	}
	inc, ok := s.syntaxTrees[before.ID]
	if !ok || inc == nil {
		s.rebuildSyntaxTreeLocked(after)
		return
	}
	startLC, err1 := before.Rope.ByteToLineCol(editStart)
	oldEndLC, err2 := before.Rope.ByteToLineCol(editStart + deletedBytes)
	newEndLC, err3 := after.Rope.ByteToLineCol(editStart + insertedBytes)
	if err1 != nil || err2 != nil || err3 != nil {
		s.rebuildSyntaxTreeLocked(after)
		return
	}
	edit := syntax.EditInput{
		StartByte:  uint32(editStart),
		OldEndByte: uint32(editStart + deletedBytes),
		NewEndByte: uint32(editStart + insertedBytes),
		StartRow:   uint32(startLC.Line),
		StartCol:   uint32(startLC.Col),
		OldEndRow:  uint32(oldEndLC.Line),
		OldEndCol:  uint32(oldEndLC.Col),
		NewEndRow:  uint32(newEndLC.Line),
		NewEndCol:  uint32(newEndLC.Col),
	}
	if _, err := inc.ApplyEditWith(after.Rope.AppendBytes, edit); err != nil {
		s.rebuildSyntaxTreeLocked(after)
	}
}

func (s *Session) Registry() *CommandRegistry { return s.registry }

// Dispatch validates command existence and invokes the command handler safely.
func (s *Session) Dispatch(id string, rawParams json.RawMessage) (any, error) {
	spec, ok := s.registry.Find(id)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownCommand, id)
	}
	return spec.Run(s, rawParams)
}

func decodeStrict[T any](raw json.RawMessage, dst *T) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("%w: params must be a JSON object", ErrInvalidParams)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidParams, err)
	}
	return nil
}

// NewDefaultRegistry registers Mach's built-in engine commands.
func NewDefaultRegistry() *CommandRegistry {
	reg := NewCommandRegistry()

	reg.Register(CommandSpec{
		ID:          "session.ping",
		Summary:     "Health check returning engine status and appearance tokens",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			defer s.mu.RUnlock()
			return map[string]any{
				"engine":     "mach",
				"status":     "ok",
				"openDocs":   len(s.docs),
				"Appearance": s.prefs.Appearance(),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.open",
		Summary:     "Open a directory, discover Go & Flutter facets, synthesize run configs, and populate StubIndex",
		ParamSchema: `{"rootDir": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				RootDir string `json:"rootDir"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.RootDir) == "" {
				return nil, fmt.Errorf("%w: rootDir is required", ErrInvalidParams)
			}
			ws, err := project.Discover(s.fsys, p.RootDir)
			if err != nil {
				return nil, err
			}

			s.mu.RLock()
			prevRoot := s.workspace.RootDir
			s.mu.RUnlock()
			switchingWorkspace := strings.TrimSpace(prevRoot) != "" &&
				filepath.Clean(prevRoot) != filepath.Clean(ws.RootDir)
			if switchingWorkspace {
				s.resetStateForWorkspaceSwitch()
			}

			warmLoaded := false
			indexPath := filepath.Join(ws.RootDir, ".mach", "index", "mach.idx")
			_, isOSFS := s.fsys.(*vfs.OSFS)
			if isOSFS {
				if loadErr := s.stubIndex.LoadFile(indexPath); loadErr == nil {
					warmLoaded = true
				}
			}

			stats, idxErr := s.stubIndex.IndexWorkspace(s.fsys, ws.RootDir, nil)
			if idxErr != nil {
				return nil, idxErr
			}
			// After a warm load with no changes the on-disk index is already
			// current, so skip re-encoding and rewriting it.
			if isOSFS && s.stubIndex.NeedsSave() {
				_ = s.stubIndex.SaveFile(indexPath)
			}

			configs := runengine.SynthesizeDefaults(ws)

			s.mu.Lock()
			s.workspace = ws
			s.runConfigs = configs
			if isOSFS {
				for _, mod := range ws.Modules {
					for _, fc := range mod.Facets {
						if fc.Kind == project.FacetGoModule && s.goLSP == nil {
							s.initGoLSPLocked(mod.RootDir)
						}
						if (fc.Kind == project.FacetFlutterApp || fc.Kind == project.FacetDartPackage) && s.dartLSP == nil {
							s.initDartLSPLocked(mod.RootDir)
						}
						if (fc.Kind == project.FacetJavaMaven || fc.Kind == project.FacetJavaGradle || fc.Kind == project.FacetJavaProject) && s.javaLSP == nil {
							s.initJavaLSPLocked(mod.RootDir)
						}
					}
				}
			}
			s.mu.Unlock()
			s.loadDockLayoutFromDisk(ws.RootDir)
			s.loadKeymapFromDisk(ws.RootDir)
			s.loadPrefsFromDisk(ws.RootDir)
			s.loadRunConfigsFromDisk(ws.RootDir, configs)
			s.loadBookmarksAndRecentFiles(ws.RootDir)
			s.recordRecentProject(ws)
			if s.agentMgr != nil {
				s.agentMgr.SetWorkspace(ws.RootDir)
			}
			s.startWorkspaceWatcher(ws.RootDir)
			polyGraph := s.rebuildPolyglotGraph()

			s.mu.RLock()
			activeConfigs := append([]runengine.Configuration(nil), s.runConfigs...)
			s.mu.RUnlock()

			return map[string]any{
				"workspace":         ws,
				"indexedSymbols":    stats.TotalSymbols,
				"indexStats":        stats,
				"warmIndexLoaded":   warmLoaded,
				"runConfigurations": activeConfigs,
				"polyglotEdges":     len(polyGraph.Edges),
				"recoverableDocs":   recoverySummaries(s.recovery),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.inspect",
		Summary:     "Return current polyglot Workspace model, indexed stub count, and Run Configurations",
		ParamSchema: `{"rootDir": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				RootDir string `json:"rootDir"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.RootDir) != "" {
				if _, err := s.Dispatch("workspace.open", raw); err != nil {
					return nil, err
				}
			}
			s.mu.RLock()
			ws := s.workspace
			cfgs := s.runConfigs
			s.mu.RUnlock()
			return map[string]any{
				"workspace":         ws,
				"indexedSymbols":    s.stubIndex.Count(),
				"runConfigurations": cfgs,
				"recoverableDocs":   recoverySummaries(s.recovery),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "workspace.recoverUnsaved",
		Summary:     "Restore unsaved dirty buffers from Mach's crash-recovery journal into open session documents",
		ParamSchema: `{"docId": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			entries, err := s.recovery.list()
			if err != nil {
				return nil, err
			}
			filterID := strings.TrimSpace(p.DocID)
			var recovered []string
			for _, entry := range entries {
				if filterID != "" && entry.DocID != filterID && entry.DocID != filepath.Clean(filterID) {
					continue
				}
				rp, err := text.NewRope(entry.Content)
				if err != nil {
					return nil, fmt.Errorf("%w: corrupt recovery buffer for %q", ErrInvalidParams, entry.DocID)
				}
				rev := entry.Revision
				if rev == 0 {
					rev = 1
				}
				snap := doc.BufferSnapshot{
					ID:         doc.DocID(entry.DocID),
					Path:       entry.Path,
					Language:   doc.DetectLanguage(entry.Path),
					Revision:   rev,
					Dirty:      true,
					Rope:       rp,
					Selections: []doc.Selection{{AnchorOffset: 0, HeadOffset: 0}},
				}
				s.mu.Lock()
				s.docs[snap.ID] = snap
				s.rebuildSyntaxTreeLocked(snap)
				s.mu.Unlock()
				if diskBytes, rErr := s.fsys.ReadFile(filepath.Clean(snap.Path), 32<<20); rErr == nil {
					s.setDocDiskBaseline(snap.ID, diskBytes)
				}
				recovered = append(recovered, entry.DocID)
			}
			if filterID != "" && len(recovered) == 0 {
				return nil, ErrUnknownDoc
			}
			return map[string]any{
				"recoveredDocIds": recovered,
				"count":           len(recovered),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.newScratch",
		Summary:     "Create an in-memory scratch buffer with optional initial text and language",
		ParamSchema: `{"id": "string", "language": "string", "text": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ID       string `json:"id"`
				Language string `json:"language"`
				Text     string `json:"text"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.ID) == "" {
				return nil, fmt.Errorf("%w: id is required", ErrInvalidParams)
			}
			rp, err := text.NewRope(p.Text)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			lang := doc.LanguageID(p.Language)
			if lang == "" {
				lang = doc.DetectLanguage(p.ID)
			}
			snap := doc.BufferSnapshot{
				ID:         doc.DocID(p.ID),
				Path:       p.ID,
				Language:   lang,
				Revision:   1,
				Dirty:      false,
				Rope:       rp,
				Selections: []doc.Selection{{AnchorOffset: 0, HeadOffset: 0}},
			}
			s.mu.Lock()
			s.docs[snap.ID] = snap
			s.rebuildSyntaxTreeLocked(snap)
			s.mu.Unlock()
			return map[string]any{"docId": snap.ID, "lines": rp.LineCount(), "bytes": rp.ByteLen()}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.open",
		Summary:     "Open a file from VFS into an immutable Rope BufferSnapshot",
		ParamSchema: `{"path": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" {
				return nil, fmt.Errorf("%w: path is required", ErrInvalidParams)
			}
			clean := filepath.Clean(p.Path)
			docKey := clean
			if strings.HasPrefix(p.Path, "/") && !strings.ContainsRune(p.Path, '\\') && !strings.ContainsRune(p.Path, ':') {
				docKey = filepath.ToSlash(clean)
			}
			data, err := s.fsys.ReadFile(clean, 128<<20) // 128 MiB safety cap
			if err != nil {
				return nil, err
			}
			rp, err := text.NewRopeFromBytes(data)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			snap := doc.BufferSnapshot{
				ID:         doc.DocID(docKey),
				Path:       docKey,
				Language:   doc.DetectLanguage(docKey),
				Revision:   1,
				Dirty:      false,
				Rope:       rp,
				Selections: []doc.Selection{{AnchorOffset: 0, HeadOffset: 0}},
			}
			s.mu.Lock()
			s.docs[snap.ID] = snap
			s.rebuildSyntaxTreeLocked(snap)
			s.mu.Unlock()
			s.setDocDiskBaseline(snap.ID, data)
			s.recordRecentFile(snap.Path, 1, 0)
			s.syncDocToLSPImmediate(snap)
			return map[string]any{"docId": snap.ID, "language": snap.Language, "lines": rp.LineCount()}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.insert",
		Summary:     "Insert UTF-8 text at a byte offset in an open document as one undoable Transaction",
		ParamSchema: `{"docId": "string", "offset": "int", "text": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID  string `json:"docId"`
				Offset int    `json:"offset"`
				Text   string `json:"text"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			nextRope, err := before.Rope.Insert(p.Offset, p.Text)
			if err != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			after := before.RebaseAfterEdit(nextRope, p.Offset, 0, len(p.Text))
			s.docs[before.ID] = after
			s.rebaseBreakpointsLocked(after, p.Offset, 0, len(p.Text))
			s.noteLSPEditLocked(before, after, p.Offset, 0, len(p.Text))
			s.applySyntaxEditLocked(before, after, p.Offset, 0, len(p.Text))
			s.history.Push(ops.Transaction{
				Label: "Insert Text",
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()
			s.syncDocToLSP(after)

			s.recovery.schedule(after)
			return map[string]any{"revision": after.Revision, "bytes": after.Rope.ByteLen()}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.delete",
		Summary:     "Delete byte range [start, end) in an open document as one undoable Transaction",
		ParamSchema: `{"docId": "string", "start": "int", "end": "int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Start int    `json:"start"`
				End   int    `json:"end"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			before, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			nextRope, err := before.Rope.Delete(p.Start, p.End)
			if err != nil {
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			after := before.RebaseAfterEdit(nextRope, p.Start, p.End-p.Start, 0)
			s.docs[before.ID] = after
			s.rebaseBreakpointsLocked(after, p.Start, p.End-p.Start, 0)
			s.noteLSPEditLocked(before, after, p.Start, p.End-p.Start, 0)
			s.applySyntaxEditLocked(before, after, p.Start, p.End-p.Start, 0)
			s.history.Push(ops.Transaction{
				Label: "Delete Text",
				Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
			})
			s.mu.Unlock()
			s.syncDocToLSP(after)

			s.recovery.schedule(after)
			return map[string]any{"revision": after.Revision, "bytes": after.Rope.ByteLen()}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.save",
		Summary:     "Atomically save an open document through VFS, record Local History, organize/format Go imports, and trigger Hot Reload if enabled",
		ParamSchema: `{"docId": "string", "skipFormat": "optional bool", "reason": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID      string `json:"docId"`
				SkipFormat bool   `json:"skipFormat"`
				Reason     string `json:"reason"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				s.mu.Unlock()
				return nil, ErrUnknownDoc
			}
			hotReloadEnabled := s.prefs.HotReloadOnSave
			formatOnSave := s.prefs.FormatOnSave && !p.SkipFormat
			s.mu.Unlock()

			formatted := false
			var formatErrMsg string
			if formatOnSave && snap.Language == doc.LangGo {
				origSrc := snap.Rope.String()
				if fmtStr, changed, fmtErr := langgo.OrganizeImports(origSrc); fmtErr != nil {
					formatErrMsg = fmtErr.Error()
				} else if changed {
					if nextRope, rErr := text.NewRope(fmtStr); rErr == nil {
						s.mu.Lock()
						if cur, exists := s.docs[snap.ID]; exists && cur.Revision == snap.Revision {
							sels := activeOrDefaultSelections(cur)
							origLC, _ := cur.Rope.ByteToLineCol(sels[0].HeadOffset)
							after := cur.RebaseAfterEdit(nextRope, 0, cur.Rope.ByteLen(), nextRope.ByteLen())
							caret := clampLineColToByte(nextRope, origLC.Line, origLC.Col)
							after.Selections = []doc.Selection{{AnchorOffset: caret, HeadOffset: caret}}
							s.docs[cur.ID] = after
							s.rebuildSyntaxTreeLocked(after)
							s.history.Push(ops.Transaction{
								Label: "Format on Save",
								Steps: []ops.BufferStep{{DocID: cur.ID, Before: cur, After: after}},
							})
							snap = after
							formatted = true
						}
						s.mu.Unlock()
						if formatted {
							s.syncDocToLSPImmediate(snap)
						}
					}
				}
			}
			s.fallbackDiags.flushAll()

			label := strings.TrimSpace(p.Reason)
			if label == "" || len(label) > 48 || strings.ContainsRune(label, '\x00') {
				label = "doc.save"
			}
			saveBytes := []byte(snap.Rope.String())
			prevHash, hadPrev := s.getDocDiskBaseline(snap.ID)
			s.setDocDiskBaseline(snap.ID, saveBytes)
			diagW := time.Now()
			rec, err := s.fsys.WriteFileAtomic(snap.Path, saveBytes, label)
			diagWrite := time.Since(diagW)
			defer func() {
				if total := time.Since(diagW); total > 30*time.Millisecond {
					fmt.Fprintf(os.Stderr, "DIAG doc.save total(after format)=%v write=%v\n", total, diagWrite)
				}
			}()
			if err != nil {
				s.restoreDocDiskBaseline(snap.ID, prevHash, hadPrev)
				return nil, err
			}
			_ = s.recovery.clear(string(snap.ID))

			s.mu.Lock()
			if cur, exists := s.docs[snap.ID]; exists && cur.Revision == snap.Revision {
				cur.Dirty = false
				s.docs[snap.ID] = cur
			}
			s.mu.Unlock()

			triggeredHotReload := false
			var reloadReport *langflutter.HotReloadReport
			if hotReloadEnabled && snap.Language == doc.LangDart {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				diagH := time.Now()
				rep := s.flutterDaemon.HotReload(ctx, false)
				cancel()
				if hd := time.Since(diagH); hd > 20*time.Millisecond {
					fmt.Fprintf(os.Stderr, "DIAG hotReload=%v\n", hd)
				}
				reloadReport = &rep
				if rep.DaemonAttached {
					s.mu.Lock()
					s.reloadCount++
					s.mu.Unlock()
					triggeredHotReload = true
				}
			}

			res := map[string]any{
				"historyRecord":      rec,
				"formatted":          formatted,
				"revision":           snap.Revision,
				"triggeredHotReload": triggeredHotReload,
				"hotReloadReport":    reloadReport,
			}
			if formatErrMsg != "" {
				res["formatError"] = formatErrMsg
			}
			return res, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "doc.saveAll",
		Summary:     "Save all dirty open documents atomically (used by Auto-Save on focus loss, tab close, and app exit)",
		ParamSchema: `{"skipFormat": "optional bool", "reason": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				SkipFormat bool   `json:"skipFormat"`
				Reason     string `json:"reason"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.RLock()
			autoSaveEnabled := s.prefs.AutoSave
			dirtyIDs := make([]string, 0)
			for id, snap := range s.docs {
				if snap.Dirty && strings.TrimSpace(snap.Path) != "" && !strings.HasPrefix(string(id), "scratch") {
					dirtyIDs = append(dirtyIDs, string(id))
				}
			}
			s.mu.RUnlock()
			sort.Strings(dirtyIDs)

			if p.Reason == "autosave" && !autoSaveEnabled {
				return map[string]any{"savedCount": 0, "savedIds": []string{}, "autoSaveEnabled": false}, nil
			}
			savedIDs := make([]string, 0, len(dirtyIDs))
			for _, docID := range dirtyIDs {
				if p.Reason == "autosave" && s.hasWatchConflict(doc.DocID(docID)) {
					continue
				}
				payload, _ := json.Marshal(map[string]any{
					"docId":      docID,
					"skipFormat": p.SkipFormat,
					"reason":     p.Reason,
				})
				if _, err := s.Dispatch("doc.save", payload); err == nil {
					savedIDs = append(savedIDs, docID)
				}
			}
			return map[string]any{
				"savedCount":      len(savedIDs),
				"savedIds":        savedIDs,
				"autoSaveEnabled": autoSaveEnabled,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.localHistory",
		Summary:     "List content-addressed Local History snapshots recorded for a path",
		ParamSchema: `{"path": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" {
				return nil, fmt.Errorf("%w: path is required", ErrInvalidParams)
			}
			return s.fsys.LocalHistory(p.Path), nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.localHistoryDiff",
		Summary:     "Compute line diff hunks between a Local History snapshot and current file/buffer text",
		ParamSchema: `{"path": "string", "sha256": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path   string `json:"path"`
				SHA256 string `json:"sha256"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" || strings.TrimSpace(p.SHA256) == "" {
				return nil, fmt.Errorf("%w: path and sha256 are required", ErrInvalidParams)
			}
			cleanPath := filepath.Clean(p.Path)
			histBytes, err := s.fsys.ReadHistoryBlob(p.SHA256)
			if err != nil {
				return nil, err
			}

			var currentText string
			s.mu.RLock()
			openSnap, isOpen := s.docs[doc.DocID(cleanPath)]
			s.mu.RUnlock()
			if isOpen {
				currentText = openSnap.Rope.String()
			} else {
				curBytes, readErr := s.fsys.ReadFile(cleanPath, 32<<20)
				if readErr != nil {
					return nil, readErr
				}
				currentText = string(curBytes)
			}

			return map[string]any{
				"path":   cleanPath,
				"sha256": p.SHA256,
				"hunks":  vcs.DiffLines(string(histBytes), currentText),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "vcs.restoreHistory",
		Summary:     "Atomically restore a Local History snapshot to disk and rebase any matching open buffer",
		ParamSchema: `{"path": "string", "sha256": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path   string `json:"path"`
				SHA256 string `json:"sha256"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" || strings.TrimSpace(p.SHA256) == "" {
				return nil, fmt.Errorf("%w: path and sha256 are required", ErrInvalidParams)
			}
			cleanPath := filepath.Clean(p.Path)
			blob, err := s.fsys.ReadHistoryBlob(p.SHA256)
			if err != nil {
				return nil, err
			}
			nextRope, err := text.NewRopeFromBytes(blob)
			if err != nil {
				return nil, fmt.Errorf("%w: history blob is not valid UTF-8: %v", ErrInvalidParams, err)
			}
			s.setDocDiskBaselineByPath(cleanPath, blob)
			rec, err := s.fsys.WriteFileAtomic(cleanPath, blob, "vcs.restoreHistory")
			if err != nil {
				return nil, err
			}
			_ = s.recovery.clear(cleanPath)

			reloadedOpenDoc := false
			s.mu.Lock()
			if before, ok := s.docs[doc.DocID(cleanPath)]; ok {
				after := before.RebaseAfterEdit(nextRope, 0, before.Rope.ByteLen(), nextRope.ByteLen())
				after.Dirty = false
				s.docs[before.ID] = after
				s.rebuildSyntaxTreeLocked(after)
				s.history.Push(ops.Transaction{
					Label: "Restore Local History",
					Steps: []ops.BufferStep{{DocID: before.ID, Before: before, After: after}},
				})
				reloadedOpenDoc = true
			}
			s.mu.Unlock()

			return map[string]any{
				"path":            cleanPath,
				"historyRecord":   rec,
				"reloadedOpenDoc": reloadedOpenDoc,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "edit.undo",
		Summary:     "Undo the most recent multi-buffer Transaction",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			tx, err := s.history.PopUndo()
			if err != nil {
				return nil, err
			}
			for i := len(tx.Steps) - 1; i >= 0; i-- {
				step := tx.Steps[i]
				s.docs[step.DocID] = step.Before
				s.rebuildSyntaxTreeLocked(step.Before)
			}
			return map[string]any{"undone": tx.Label, "remainingUndo": s.history.UndoDepth()}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "edit.redo",
		Summary:     "Redo the most recently undone Transaction",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			tx, err := s.history.PopRedo()
			if err != nil {
				return nil, err
			}
			for _, step := range tx.Steps {
				s.docs[step.DocID] = step.After
				s.rebuildSyntaxTreeLocked(step.After)
			}
			return map[string]any{"redone": tx.Label, "remainingRedo": s.history.RedoDepth()}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "edit.expandSelection",
		Summary:     "Expand primary selection to the next enclosing gotreesitter CST node (IntelliJ Ctrl+W)",
		ParamSchema: `{"docId": "string", "offset": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID  string `json:"docId"`
				Offset *int   `json:"offset"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			inc, hasTree := s.syntaxTrees[snap.ID]
			if !hasTree || inc == nil {
				s.rebuildSyntaxTreeLocked(snap)
				inc = s.syntaxTrees[snap.ID]
			}
			tree := inc.Snapshot()
			if tree == nil || tree.Root() == 0 {
				return nil, fmt.Errorf("%w: no CST available for language %q", ErrInvalidParams, snap.Language)
			}

			var curSel doc.Selection
			if len(snap.Selections) > 0 {
				curSel = snap.Selections[0]
			}
			if p.Offset != nil {
				if *p.Offset < 0 || *p.Offset > snap.Rope.ByteLen() {
					return nil, fmt.Errorf("%w: offset out of bounds", ErrInvalidParams)
				}
				curSel = doc.Selection{AnchorOffset: *p.Offset, HeadOffset: *p.Offset}
				delete(s.selectionStack, snap.ID)
			}

			lo := min(curSel.AnchorOffset, curSel.HeadOffset)
			hi := max(curSel.AnchorOffset, curSel.HeadOffset)
			ns, ne, nodeKind, expanded := tree.ExpandSelection(uint32(lo), uint32(hi))
			if expanded {
				s.selectionStack[snap.ID] = append(s.selectionStack[snap.ID], curSel)
				if len(snap.Selections) == 0 {
					snap.Selections = []doc.Selection{{AnchorOffset: int(ns), HeadOffset: int(ne)}}
				} else {
					snap.Selections[0] = doc.Selection{AnchorOffset: int(ns), HeadOffset: int(ne)}
				}
				s.docs[snap.ID] = snap
			}
			selected, _ := snap.Rope.Slice(int(ns), int(ne))
			return map[string]any{
				"docId":        snap.ID,
				"anchorOffset": int(ns),
				"headOffset":   int(ne),
				"nodeKind":     nodeKind,
				"expanded":     expanded,
				"selectedText": selected,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "edit.shrinkSelection",
		Summary:     "Restore the previous selection before the last Extend Selection step (IntelliJ Ctrl+Shift+W)",
		ParamSchema: `{"docId": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			if !ok {
				return nil, ErrUnknownDoc
			}
			stack := s.selectionStack[snap.ID]
			if len(stack) == 0 {
				var cur doc.Selection
				if len(snap.Selections) > 0 {
					cur = snap.Selections[0]
				}
				return map[string]any{
					"docId":        snap.ID,
					"anchorOffset": cur.AnchorOffset,
					"headOffset":   cur.HeadOffset,
					"shrunk":       false,
				}, nil
			}
			prev := stack[len(stack)-1]
			s.selectionStack[snap.ID] = stack[:len(stack)-1]
			if len(snap.Selections) == 0 {
				snap.Selections = []doc.Selection{prev}
			} else {
				snap.Selections[0] = prev
			}
			s.docs[snap.ID] = snap
			return map[string]any{
				"docId":        snap.ID,
				"anchorOffset": prev.AnchorOffset,
				"headOffset":   prev.HeadOffset,
				"shrunk":       true,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.displaySnapshot",
		Summary:     "Build a virtualized EditorDisplaySnapshot for [startLine, startLine+maxLines)",
		ParamSchema: `{"docId": "string", "startLine": "int", "maxLines": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID     string `json:"docId"`
				StartLine int    `json:"startLine"`
				MaxLines  int    `json:"maxLines"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.StartLine < 0 || p.MaxLines < 0 {
				return nil, fmt.Errorf("%w: startLine and maxLines must be non-negative", ErrInvalidParams)
			}
			return s.buildDisplaySnapshot(doc.DocID(p.DocID), p.StartLine, p.MaxLines, 0, false, false)
		},
	})

	reg.Register(CommandSpec{
		ID:          "editor.applyAndSnapshot",
		Summary:     "Execute an editor/document command and return its result plus the updated EditorDisplaySnapshot in a single RPC round trip",
		ParamSchema: `{"command": "string", "params": "optional object", "docId": "optional string", "startLine": "optional int", "maxLines": "optional int", "visibleLines": "optional int", "ensureCaretVisible": "optional bool", "allowStaleGutter": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Command            string          `json:"command"`
				Params             json.RawMessage `json:"params"`
				DocID              string          `json:"docId"`
				StartLine          int             `json:"startLine"`
				MaxLines           int             `json:"maxLines"`
				VisibleLines       int             `json:"visibleLines"`
				EnsureCaretVisible bool            `json:"ensureCaretVisible"`
				AllowStaleGutter   bool            `json:"allowStaleGutter"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			cmdID := strings.TrimSpace(p.Command)
			if cmdID == "" || cmdID == "editor.applyAndSnapshot" {
				return nil, fmt.Errorf("%w: valid non-recursive command is required", ErrInvalidParams)
			}
			if p.StartLine < 0 || p.MaxLines < 0 || p.VisibleLines < 0 {
				return nil, fmt.Errorf("%w: startLine, maxLines, and visibleLines must be non-negative", ErrInvalidParams)
			}
			innerParams := p.Params
			if len(innerParams) == 0 {
				innerParams = json.RawMessage(`{}`)
			}
			res, err := s.Dispatch(cmdID, innerParams)
			if err != nil {
				return nil, err
			}
			targetDocID := doc.DocID(p.DocID)
			if targetDocID == "" {
				if m, ok := res.(map[string]any); ok {
					if idStr, ok := m["docId"].(string); ok && idStr != "" {
						targetDocID = doc.DocID(idStr)
					} else if idVal, ok := m["docId"].(doc.DocID); ok && idVal != "" {
						targetDocID = idVal
					}
				}
			}
			if targetDocID == "" {
				return map[string]any{"result": res}, nil
			}
			snap, snapErr := s.buildDisplaySnapshot(
				targetDocID,
				p.StartLine,
				p.MaxLines,
				p.VisibleLines,
				p.EnsureCaretVisible,
				p.AllowStaleGutter,
			)
			if snapErr != nil {
				return map[string]any{"result": res}, nil
			}
			return map[string]any{
				"result":   res,
				"snapshot": snap,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.searchEverywhere",
		Summary:     "Query the StubIndex and Action Catalog using CamelHump / fuzzy ranking",
		ParamSchema: `{"query": "string", "limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if p.Limit < 0 || p.Limit > 200 {
				return nil, fmt.Errorf("%w: limit must be in 0..200", ErrInvalidParams)
			}
			limit := p.Limit
			if limit == 0 {
				limit = 20
			}
			return map[string]any{
				"symbols": s.stubIndex.Search(p.Query, limit),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "navigate.findInFiles",
		Summary:     "Trigram-accelerated full-text search across the indexed workspace (IntelliJ Ctrl+Shift+F)",
		ParamSchema: `{"query": "string", "caseSensitive": "optional bool", "limit": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Query         string `json:"query"`
				CaseSensitive bool   `json:"caseSensitive"`
				Limit         int    `json:"limit"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Query) == "" {
				return nil, fmt.Errorf("%w: query is required", ErrInvalidParams)
			}
			if p.Limit < 0 || p.Limit > 500 {
				return nil, fmt.Errorf("%w: limit must be in 0..500", ErrInvalidParams)
			}
			limit := p.Limit
			if limit == 0 {
				limit = 100
			}
			matches, err := s.stubIndex.Grep(s.fsys, p.Query, p.CaseSensitive, limit)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"query":   p.Query,
				"matches": matches,
				"count":   len(matches),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "go.discoverTargets",
		Summary:     "Discover Go main(), TestX, BenchmarkX, and t.Run subtest gutter targets in an open buffer or path",
		ParamSchema: `{"docId": "optional string", "path": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID string `json:"docId"`
				Path  string `json:"path"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			var src, targetPath string
			if p.DocID != "" {
				s.mu.RLock()
				snap, ok := s.docs[doc.DocID(p.DocID)]
				s.mu.RUnlock()
				if !ok {
					return nil, ErrUnknownDoc
				}
				src = snap.Rope.String()
				targetPath = snap.Path
			} else if strings.TrimSpace(p.Path) != "" {
				b, err := s.fsys.ReadFile(filepath.Clean(p.Path), 8<<20)
				if err != nil {
					return nil, err
				}
				src = string(b)
				targetPath = filepath.Clean(p.Path)
			} else {
				return nil, fmt.Errorf("%w: docId or path is required", ErrInvalidParams)
			}
			targets, _, err := langgo.InspectSource(targetPath, src)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return targets, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "flutter.hotReload",
		Summary:     "Request a Stateful Hot Reload or Hot Restart on the supervised Flutter session",
		ParamSchema: `{"restart": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Restart bool `json:"restart"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			rep := s.flutterDaemon.HotReload(ctx, p.Restart)
			if rep.DaemonAttached {
				s.mu.Lock()
				s.reloadCount++
				s.mu.Unlock()
			}
			return rep, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "run.listConfigurations",
		Summary:     "List synthesized and saved Go, Flutter, and Compound Run/Debug Configurations",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			defer s.mu.RUnlock()
			return s.runConfigs, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "prefs.get",
		Summary:     "Return current validated Preferences",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			s.mu.RLock()
			defer s.mu.RUnlock()
			return s.prefs, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "prefs.set",
		Summary:     "Validate and apply updated Preferences immediately",
		ParamSchema: `{"preferences": "Preferences"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			next := Preferences{FormatOnSave: true, AutoSave: true}
			if err := decodeStrict(raw, &next); err != nil {
				return nil, err
			}
			if next.Locale == "" {
				next.Locale = "en"
			}
			if next.UIZoom == 0 {
				next.UIZoom = 1.35
			}
			if err := ValidatePreferences(next); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			s.mu.Lock()
			s.prefs = next
			s.vimState.Enabled = next.VimMode
			s.history = ops.NewHistory(next.HistoryMaxDepth)
			s.applyToolchainPreferencesLocked()
			s.savePrefsToDiskLocked()
			s.saveGlobalToolchainsLocked()
			s.mu.Unlock()
			return next, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "plugin.validateManifest",
		Summary:     "Validate an untrusted WebAssembly plug-in ABI v1 manifest and return sandbox limits",
		ParamSchema: `{"id": "string", "name": "string", "version": "string", "kind": "string"}`,
		Run: func(_ *Session, raw json.RawMessage) (any, error) {
			var m plugins.Manifest
			if err := decodeStrict(raw, &m); err != nil {
				return nil, err
			}
			if err := plugins.ValidateManifest(m); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return map[string]any{
				"manifest": m,
				"limits":   plugins.DefaultLimits(),
			}, nil
		},
	})

	registerEditorAndDockCommands(reg)
	registerEditorPowerEditingCommands(reg)
	registerM4KeymapAndJobCommands(reg)
	registerM5GoAndDebugCommands(reg)
	registerM6FlutterCommands(reg)
	registerJavaCommands(reg)
	registerM7RefactorCommands(reg)
	registerM8PolyglotAndCompoundCommands(reg)
	registerM9VCSAndTerminalCommands(reg)
	registerM10ProfilerAndToolsCommands(reg)
	registerM11PluginsAndAgentHubCommands(reg)
	registerM12VimAndI18nCommands(reg)
	registerM13DailyDriverCommands(reg)
	registerM14IDEUXCommands(reg)
	registerProjectWizardCommands(reg)
	registerRunConfigCommands(reg)
	registerWorkspaceStateCommands(reg)
	registerToolchainCommands(reg)
	registerWorkspaceWatchCommands(reg)
	registerStreamingRunCommands(reg)
	registerTier2SearchAndUsagesCommands(reg)
	registerTier2VCSCommands(reg)
	registerTier3EditorIntelCommands(reg)
	registerTier1DebugCommands(reg)
	registerTier1GitAndNavCommands(reg)
	registerTier2CanvasIntelCommands(reg)
	registerTier3WorkspaceToolsCommands(reg)
	registerUpdateInstallCommands(reg)
	registerAgentCommands(reg)

	return reg
}

type recoverySummary struct {
	DocID    string `json:"docId"`
	Path     string `json:"path"`
	Revision uint64 `json:"revision"`
	SavedAt  string `json:"savedAt"`
}

func recoverySummaries(w *recoveryWriter) []recoverySummary {
	entries, err := w.list()
	if err != nil || len(entries) == 0 {
		return nil
	}
	out := make([]recoverySummary, 0, len(entries))
	for _, e := range entries {
		out = append(out, recoverySummary{
			DocID:    e.DocID,
			Path:     e.Path,
			Revision: e.Revision,
			SavedAt:  e.SavedAt.Format(time.RFC3339),
		})
	}
	return out
}

func (s *Session) buildDisplaySnapshot(
	id doc.DocID,
	startLine, maxLines, visibleLines int,
	ensureCaretVisible, allowStaleGutter bool,
) (editorview.EditorDisplaySnapshot, error) {
	s.mu.RLock()
	snap, ok := s.docs[id]
	inc := s.syntaxTrees[id]
	defaultMax := s.prefs.ViewportMaxLines
	softWrap := s.prefs.SoftWrapColumn
	var bpLines map[int]string
	var covLines map[int]string
	var profHints map[int]string
	var debugActiveLine int
	var debugInlineValues map[int]string
	var gitGutterLines map[int]editorview.GitGutterMark
	var bookmarkLines map[int]string
	if ok {
		bpLines = s.breakpointLinesForDocLocked(snap.Path)
		covLines = s.coverageForDocLocked(snap.Path)
		profHints = s.profileHintsForDocLocked(snap.Path)
		debugActiveLine, debugInlineValues = s.debugOverlayForDocLocked(snap.Path)
		gitGutterLines = s.gitGutterForDocLocked(snap.Path)
		bookmarkLines = s.bookmarkLinesForDocLocked(snap.Path)
	}
	s.mu.RUnlock()
	if !ok {
		return editorview.EditorDisplaySnapshot{}, ErrUnknownDoc
	}
	if maxLines <= 0 {
		maxLines = defaultMax
	}
	if ensureCaretVisible && len(snap.Selections) > 0 {
		head := snap.Selections[0].HeadOffset
		if head < 0 {
			head = 0
		}
		if bl := snap.Rope.ByteLen(); head > bl {
			head = bl
		}
		if lc, err := snap.Rope.ByteToLineCol(head); err == nil {
			vis := visibleLines
			if vis <= 0 {
				vis = maxLines
			}
			active := lc.Line
			if active < startLine {
				startLine = max(0, active-2)
			} else if active >= startLine+max(1, vis-2) {
				startLine = max(0, active-vis+4)
			}
			total := snap.Rope.LineCount()
			if total > 0 && startLine >= total {
				startLine = total - 1
			}
		}
	}
	return editorview.BuildSnapshotWithOptions(
		snap,
		inc.Snapshot(),
		startLine,
		maxLines,
		editorview.Options{
			SoftWrapColumn:    softWrap,
			BreakpointLines:   bpLines,
			DebugActiveLine:   debugActiveLine,
			DebugInlineValues: debugInlineValues,
			GitGutterLines:    gitGutterLines,
			BookmarkLines:     bookmarkLines,
			CoverageLines:     covLines,
			ProfileHints:      profHints,
			Cache:             s.viewCache,
			AllowStaleGutter:  allowStaleGutter,
		},
	), nil
}

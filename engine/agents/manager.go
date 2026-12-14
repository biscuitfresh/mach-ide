package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type activeRun struct {
	runID      string
	cancel     context.CancelFunc
	permission *PermissionRequest
	decision   chan bool
}

// Manager coordinates AI coding agent discovery, provider configurations,
// persistent workspace threads, and live-streaming CLI turns.
type Manager struct {
	mu               sync.RWMutex
	providers        map[string]ProviderConfig
	providerOrder    []string
	detected         []DetectedAgent
	detectedLoaded   bool
	seededBuiltIns   bool
	threads          map[string]*Thread
	threadOrder      []string
	runs             map[string]*activeRun // threadID -> activeRun
	workspaceDir     string
	globalConfigPath string
	persistEnabled   bool
	seq              atomic.Uint64

	lookPath     LookPathFunc
	probeVersion ProbeVersionFunc
	probeModels  ProbeModelsFunc
}

// ManagerOptions customizes storage and binary probing (used for tests and OSFS).
type ManagerOptions struct {
	GlobalConfigPath string
	PersistEnabled   bool
	LookPath         LookPathFunc
	ProbeVersion     ProbeVersionFunc
	ProbeModels      ProbeModelsFunc
}

// NewManager constructs an Agent Manager. When PersistEnabled is true, it loads
// global provider config from GlobalConfigPath (or `~/.mach/agents.json`).
func NewManager(opts ManagerOptions) *Manager {
	m := &Manager{
		providers:        make(map[string]ProviderConfig),
		threads:          make(map[string]*Thread),
		runs:             make(map[string]*activeRun),
		globalConfigPath: strings.TrimSpace(opts.GlobalConfigPath),
		persistEnabled:   opts.PersistEnabled,
		lookPath:         opts.LookPath,
		probeVersion:     opts.ProbeVersion,
		probeModels:      opts.ProbeModels,
	}
	if m.persistEnabled {
		if m.globalConfigPath == "" {
			m.globalConfigPath = DefaultGlobalConfigPath()
		}
		m.loadGlobalConfigLocked()
	}
	return m
}

// DefaultGlobalConfigPath returns `~/.mach/agents.json` (or `$MACH_CONFIG_DIR/agents.json`).
func DefaultGlobalConfigPath() string {
	if dir := strings.TrimSpace(os.Getenv("MACH_CONFIG_DIR")); dir != "" {
		return filepath.Join(filepath.Clean(dir), "agents.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".mach", "agents.json")
}

func (m *Manager) nextID(prefix string) string {
	n := m.seq.Add(1)
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixMilli(), n)
}

type persistedGlobalConfig struct {
	SeededBuiltIns bool             `json:"seededBuiltIns"`
	Providers      []ProviderConfig `json:"providers"`
}

func (m *Manager) loadGlobalConfigLocked() {
	if !m.persistEnabled || m.globalConfigPath == "" {
		return
	}
	raw, err := os.ReadFile(m.globalConfigPath)
	if err != nil {
		return
	}
	var cfg persistedGlobalConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return
	}
	m.seededBuiltIns = cfg.SeededBuiltIns
	for _, p := range cfg.Providers {
		if strings.TrimSpace(p.ID) == "" {
			continue
		}
		m.providers[p.ID] = p
		m.providerOrder = append(m.providerOrder, p.ID)
	}
}

func (m *Manager) saveGlobalConfigLocked() {
	if !m.persistEnabled || m.globalConfigPath == "" {
		return
	}
	cfg := persistedGlobalConfig{
		SeededBuiltIns: m.seededBuiltIns,
		Providers:      make([]ProviderConfig, 0, len(m.providerOrder)),
	}
	for _, id := range m.providerOrder {
		if p, ok := m.providers[id]; ok {
			// Strip transient probe fields before saving.
			p.Installed = false
			p.ResolvedBin = ""
			p.Version = ""
			p.ModelOptions = nil
			cfg.Providers = append(cfg.Providers, p)
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(m.globalConfigPath), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(m.globalConfigPath, append(data, '\n'), 0o600)
}

func workspaceThreadsPath(rootDir string) string {
	return filepath.Join(rootDir, ".mach", "agent-threads.json")
}

// SetWorkspace switches the active workspace directory, stopping any active
// agent runs from the previous workspace and loading the new workspace's threads.
func (m *Manager) SetWorkspace(rootDir string) {
	m.StopAll()
	clean := strings.TrimSpace(rootDir)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.workspaceDir = clean
	m.threads = make(map[string]*Thread)
	m.threadOrder = nil
	if m.persistEnabled && clean != "" {
		m.loadWorkspaceThreadsLocked(clean)
	}
}

type persistedThreadsFile struct {
	Threads []Thread `json:"threads"`
}

func (m *Manager) loadWorkspaceThreadsLocked(rootDir string) {
	raw, err := os.ReadFile(workspaceThreadsPath(rootDir))
	if err != nil {
		return
	}
	var tf persistedThreadsFile
	if err := json.Unmarshal(raw, &tf); err != nil {
		return
	}
	for i := range tf.Threads {
		th := tf.Threads[i]
		if strings.TrimSpace(th.ID) == "" {
			continue
		}
		th.Running = false
		th.ActiveRunID = ""
		for j := range th.Messages {
			if th.Messages[j].Status == "streaming" {
				th.Messages[j].Status = "stopped"
			}
		}
		if th.Messages == nil {
			th.Messages = []Message{}
		}
		cp := cloneThread(&th)
		m.threads[cp.ID] = &cp
		m.threadOrder = append(m.threadOrder, cp.ID)
	}
}

func (m *Manager) saveWorkspaceThreadsLocked() {
	if !m.persistEnabled || strings.TrimSpace(m.workspaceDir) == "" {
		return
	}
	tf := persistedThreadsFile{
		Threads: make([]Thread, 0, len(m.threadOrder)),
	}
	for _, id := range m.threadOrder {
		if th, ok := m.threads[id]; ok {
			cp := cloneThread(th)
			cp.Running = false
			cp.ActiveRunID = ""
			tf.Threads = append(tf.Threads, cp)
		}
	}
	data, err := json.MarshalIndent(tf, "", "  ")
	if err != nil {
		return
	}
	target := workspaceThreadsPath(m.workspaceDir)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(target, append(data, '\n'), 0o644)
}

// Discover scans local coding agent CLIs and updates cached availability.
// On first discovery (when no agents have been seeded yet), any installed
// built-in agents are automatically added so the user can chat immediately.
func (m *Manager) Discover(ctx context.Context, refresh bool) []DetectedAgent {
	m.mu.RLock()
	if m.detectedLoaded && !refresh {
		out := m.annotateDetectedLocked(m.detected)
		m.mu.RUnlock()
		return out
	}
	byKind := make(map[string]ProviderConfig, len(m.providers))
	for _, id := range m.providerOrder {
		if p, ok := m.providers[id]; ok {
			if _, exists := byKind[p.Kind]; !exists {
				byKind[p.Kind] = p
			}
		}
	}
	lookPath := m.lookPath
	probeVersion := m.probeVersion
	probeModels := m.probeModels
	m.mu.RUnlock()

	detected := DiscoverTemplatesWithModels(ctx, lookPath, probeVersion, probeModels, byKind)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.detected = detected
	m.detectedLoaded = true

	// Auto-add any installed built-in agents on first discovery so Mach feels
	// as instant as T3 Code when you already have claude / codex / gemini / grok.
	if !m.seededBuiltIns && len(m.providers) == 0 {
		addedAny := false
		for _, det := range detected {
			if !det.Installed {
				continue
			}
			tpl, _ := TemplateByKind(det.Kind)
			seededModels := append([]string(nil), det.SuggestedModels...)
			if len(seededModels) == 0 {
				seededModels = append([]string(nil), tpl.SuggestedModels...)
			}
			defaultModel := tpl.DefaultModel
			if len(det.ModelOptions) > 0 && defaultModel != "" && !modelOptionsContain(det.ModelOptions, defaultModel) {
				defaultModel = ""
			}
			p := ProviderConfig{
				ID:             det.Kind,
				Kind:           det.Kind,
				Name:           det.Name,
				Description:    det.Description,
				BinaryPath:     det.BinaryPath,
				DefaultModel:   defaultModel,
				Models:         seededModels,
				PermissionMode: PermissionDefault,
				Protocol:       det.Protocol,
				Enabled:        true,
				BuiltIn:        true,
				InstallHint:    det.InstallHint,
			}
			m.providers[p.ID] = p
			m.providerOrder = append(m.providerOrder, p.ID)
			addedAny = true
		}
		m.seededBuiltIns = true
		if addedAny {
			m.saveGlobalConfigLocked()
		}
	}

	return m.annotateDetectedLocked(m.detected)
}

func (m *Manager) annotateDetectedLocked(raw []DetectedAgent) []DetectedAgent {
	byKind := make(map[string]ProviderConfig, len(m.providers))
	for _, id := range m.providerOrder {
		if p, ok := m.providers[id]; ok {
			if _, exists := byKind[p.Kind]; !exists {
				byKind[p.Kind] = p
			}
		}
	}
	out := make([]DetectedAgent, len(raw))
	for i, d := range raw {
		cp := d
		if d.SuggestedModels != nil {
			cp.SuggestedModels = append([]string(nil), d.SuggestedModels...)
		}
		if d.ModelOptions != nil {
			cp.ModelOptions = CloneModelOptions(d.ModelOptions)
		}
		if cfg, ok := byKind[d.Kind]; ok {
			cp.Configured = true
			cp.ProviderID = cfg.ID
		} else {
			cp.Configured = false
			cp.ProviderID = ""
		}
		out[i] = cp
	}
	return out
}

// ListProviders returns all configured providers enriched with live availability.
func (m *Manager) ListProviders(ctx context.Context) []ProviderConfig {
	m.mu.RLock()
	needDiscover := !m.detectedLoaded
	m.mu.RUnlock()
	if needDiscover {
		m.Discover(ctx, false)
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	detByKind := make(map[string]DetectedAgent, len(m.detected))
	for _, d := range m.detected {
		detByKind[d.Kind] = d
	}

	lookPath := m.lookPath
	if lookPath == nil {
		lookPath = DefaultLookPath
	}

	out := make([]ProviderConfig, 0, len(m.providerOrder))
	for _, id := range m.providerOrder {
		p, ok := m.providers[id]
		if !ok {
			continue
		}
		cp := cloneProvider(p)
		if tpl, ok := TemplateByKind(cp.Kind); ok && cp.InstallHint == "" {
			cp.InstallHint = tpl.InstallHint
		}
		if det, ok := detByKind[cp.Kind]; ok && (cp.BinaryPath == "" || cp.BinaryPath == det.BinaryPath) {
			cp.Installed = det.Installed
			cp.ResolvedBin = det.BinaryPath
			cp.Version = det.Version
			if len(det.ModelOptions) > 0 {
				cp.ModelOptions = mergeProviderModelOptions(det.ModelOptions, cp.Models, cp.Kind)
				if len(cp.Models) == 0 || matchesTemplateModels(cp.Kind, cp.Models) {
					cp.Models = ModelIDsFromOptions(cp.ModelOptions)
				}
			}
		} else if strings.TrimSpace(cp.BinaryPath) != "" {
			if resolved, _, ok := lookPath(cp.BinaryPath); ok {
				cp.Installed = true
				cp.ResolvedBin = resolved
			}
		}
		if len(cp.ModelOptions) == 0 && len(cp.Models) > 0 {
			cp.ModelOptions = FallbackModelOptions(cp.Models)
		}
		out = append(out, cp)
	}
	return out
}

// UpsertProvider adds or updates an agent provider configuration.
func (m *Manager) UpsertProvider(cfg ProviderConfig) (ProviderConfig, error) {
	kind := strings.ToLower(strings.TrimSpace(cfg.Kind))
	if kind == "agy" {
		kind = "antigravity"
	}
	if kind == "" {
		kind = "custom"
	}
	if strings.ContainsRune(kind, '\x00') {
		return ProviderConfig{}, fmt.Errorf("%w: kind contains NUL byte", ErrInvalidInput)
	}
	tpl, isBuiltIn := TemplateByKind(kind)

	id := strings.TrimSpace(cfg.ID)
	if id == "" {
		if isBuiltIn {
			id = kind
		} else {
			id = m.nextID("agent")
		}
	}
	if strings.ContainsRune(id, '\x00') || len(id) > 64 {
		return ProviderConfig{}, fmt.Errorf("%w: invalid provider id", ErrInvalidInput)
	}
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		if isBuiltIn {
			name = tpl.Name
		} else {
			return ProviderConfig{}, fmt.Errorf("%w: name is required for custom agent", ErrInvalidInput)
		}
	}
	if strings.ContainsRune(name, '\x00') {
		return ProviderConfig{}, fmt.Errorf("%w: name contains NUL byte", ErrInvalidInput)
	}
	bin := strings.TrimSpace(cfg.BinaryPath)
	if strings.ContainsRune(bin, '\x00') {
		return ProviderConfig{}, fmt.Errorf("%w: binaryPath contains NUL byte", ErrInvalidInput)
	}
	if !isBuiltIn && bin == "" {
		return ProviderConfig{}, fmt.Errorf("%w: binaryPath is required for custom agent", ErrInvalidInput)
	}
	proto := strings.TrimSpace(cfg.Protocol)
	if !IsValidProtocol(proto) {
		return ProviderConfig{}, fmt.Errorf("%w: unsupported protocol %q", ErrInvalidInput, proto)
	}
	if proto == "" {
		if isBuiltIn {
			proto = tpl.Protocol
		} else {
			proto = ProtocolPlain
		}
	}
	for _, a := range cfg.ExtraArgs {
		if strings.ContainsRune(a, '\x00') {
			return ProviderConfig{}, fmt.Errorf("%w: extraArgs contains NUL byte", ErrInvalidInput)
		}
	}
	for k, v := range cfg.Env {
		if strings.TrimSpace(k) == "" || strings.ContainsRune(k, '\x00') || strings.ContainsRune(v, '\x00') {
			return ProviderConfig{}, fmt.Errorf("%w: invalid env entry", ErrInvalidInput)
		}
	}

	models := cfg.Models
	if len(models) == 0 && isBuiltIn {
		models = append([]string(nil), tpl.SuggestedModels...)
	}
	defaultModel := strings.TrimSpace(cfg.DefaultModel)
	if defaultModel == "" && isBuiltIn && cfg.DefaultModel == "" {
		defaultModel = tpl.DefaultModel
	}
	desc := strings.TrimSpace(cfg.Description)
	if desc == "" && isBuiltIn {
		desc = tpl.Description
	}
	hint := strings.TrimSpace(cfg.InstallHint)
	if hint == "" && isBuiltIn {
		hint = tpl.InstallHint
	}

	entry := ProviderConfig{
		ID:             id,
		Kind:           kind,
		Name:           name,
		Description:    desc,
		BinaryPath:     bin,
		DefaultModel:   defaultModel,
		DefaultEffort:  NormalizeEffort(cfg.DefaultEffort),
		Models:         append([]string(nil), models...),
		PermissionMode: NormalizePermissionMode(cfg.PermissionMode),
		Protocol:       proto,
		ExtraArgs:      append([]string(nil), cfg.ExtraArgs...),
		Env:            cloneStringMap(cfg.Env),
		Enabled:        cfg.Enabled,
		BuiltIn:        isBuiltIn,
		InstallHint:    hint,
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.providers[id]; !exists {
		m.providerOrder = append(m.providerOrder, id)
	}
	m.providers[id] = entry
	m.seededBuiltIns = true
	m.saveGlobalConfigLocked()

	// Enrich with availability right away.
	cp := cloneProvider(entry)
	lookPath := m.lookPath
	if lookPath == nil {
		lookPath = DefaultLookPath
	}
	cand := cp.BinaryPath
	if cand == "" && isBuiltIn && len(tpl.BinaryNames) > 0 {
		cand = tpl.BinaryNames[0]
	}
	if cand != "" {
		if resolved, _, ok := lookPath(cand); ok {
			cp.Installed = true
			cp.ResolvedBin = resolved
		}
	}
	return cp, nil
}

// RemoveProvider deletes a configured provider by ID.
func (m *Manager) RemoveProvider(id string) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return fmt.Errorf("%w: id is required", ErrInvalidInput)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.providers[cleanID]; !ok {
		return ErrUnknownProvider
	}
	delete(m.providers, cleanID)
	nextOrder := make([]string, 0, len(m.providerOrder))
	for _, existing := range m.providerOrder {
		if existing != cleanID {
			nextOrder = append(nextOrder, existing)
		}
	}
	m.providerOrder = nextOrder
	m.seededBuiltIns = true
	m.saveGlobalConfigLocked()
	return nil
}

// ListThreads returns summaries of all workspace threads sorted by most recently updated.
func (m *Manager) ListThreads() []ThreadSummary {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]ThreadSummary, 0, len(m.threads))
	for _, th := range m.threads {
		preview := ""
		for i := len(th.Messages) - 1; i >= 0; i-- {
			txt := strings.TrimSpace(th.Messages[i].Content)
			if txt != "" {
				preview = truncateText(firstNonEmptyLine(txt), 90)
				break
			}
		}
		out = append(out, ThreadSummary{
			ID:           th.ID,
			Title:        th.Title,
			ProviderID:   th.ProviderID,
			Model:        th.Model,
			Effort:       th.Effort,
			MessageCount: len(th.Messages),
			LastPreview:  preview,
			Running:      th.Running,
			UpdatedAt:    th.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// CreateThread creates a new conversation thread bound to a provider and optional model/effort.
func (m *Manager) CreateThread(title, providerID, model, effort, permissionMode, workingDir string) (Thread, error) {
	if strings.ContainsRune(title, '\x00') || strings.ContainsRune(model, '\x00') || strings.ContainsRune(effort, '\x00') || strings.ContainsRune(workingDir, '\x00') {
		return Thread{}, fmt.Errorf("%w: input contains NUL byte", ErrInvalidInput)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	pid := strings.TrimSpace(providerID)
	if pid == "" {
		// Pick first enabled configured provider if available.
		for _, id := range m.providerOrder {
			if p, ok := m.providers[id]; ok && p.Enabled {
				pid = id
				break
			}
		}
		if pid == "" && len(m.providerOrder) > 0 {
			pid = m.providerOrder[0]
		}
	}
	effModel := strings.TrimSpace(model)
	effEffort := NormalizeEffort(effort)
	effPerm := strings.TrimSpace(permissionMode)
	if pid != "" {
		if p, ok := m.providers[pid]; ok {
			if effModel == "" {
				effModel = p.DefaultModel
			}
			if effEffort == "" {
				effEffort = NormalizeEffort(p.DefaultEffort)
			}
			if effPerm == "" {
				effPerm = p.PermissionMode
			}
		}
	}
	effPerm = NormalizePermissionMode(effPerm)

	tTitle := strings.TrimSpace(title)
	if tTitle == "" {
		tTitle = "New chat"
	}
	wd := strings.TrimSpace(workingDir)
	if wd == "" {
		wd = m.workspaceDir
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	th := &Thread{
		ID:             m.nextID("thread"),
		Title:          tTitle,
		ProviderID:     pid,
		Model:          effModel,
		Effort:         effEffort,
		PermissionMode: effPerm,
		WorkingDir:     wd,
		Messages:       []Message{},
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	m.threads[th.ID] = th
	m.threadOrder = append(m.threadOrder, th.ID)
	m.saveWorkspaceThreadsLocked()
	return cloneThread(th), nil
}

// GetThread returns a deep copy of a thread by ID.
func (m *Manager) GetThread(threadID string) (Thread, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.getThreadLocked(threadID)
}

func (m *Manager) getThreadLocked(threadID string) (Thread, error) {
	cleanID := strings.TrimSpace(threadID)
	if cleanID == "" {
		return Thread{}, fmt.Errorf("%w: threadId is required", ErrInvalidInput)
	}
	th, ok := m.threads[cleanID]
	if !ok {
		return Thread{}, ErrUnknownThread
	}
	return cloneThread(th), nil
}

// UpdateThread updates a thread's title, provider, model, effort, or permission mode.
func (m *Manager) UpdateThread(threadID string, title, providerID, model, effort, permissionMode *string) (Thread, error) {
	cleanID := strings.TrimSpace(threadID)
	if cleanID == "" {
		return Thread{}, fmt.Errorf("%w: threadId is required", ErrInvalidInput)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	th, ok := m.threads[cleanID]
	if !ok {
		return Thread{}, ErrUnknownThread
	}
	if title != nil {
		if strings.ContainsRune(*title, '\x00') {
			return Thread{}, fmt.Errorf("%w: title contains NUL byte", ErrInvalidInput)
		}
		t := strings.TrimSpace(*title)
		if t != "" {
			th.Title = truncateText(t, 120)
		}
	}
	if providerID != nil {
		pid := strings.TrimSpace(*providerID)
		if pid != "" && pid != th.ProviderID {
			th.ProviderID = pid
			// Switching provider resets native resume session ID.
			th.ExternalSessionID = ""
		}
	}
	if model != nil {
		if strings.ContainsRune(*model, '\x00') {
			return Thread{}, fmt.Errorf("%w: model contains NUL byte", ErrInvalidInput)
		}
		th.Model = strings.TrimSpace(*model)
	}
	if effort != nil {
		if strings.ContainsRune(*effort, '\x00') {
			return Thread{}, fmt.Errorf("%w: effort contains NUL byte", ErrInvalidInput)
		}
		th.Effort = NormalizeEffort(*effort)
	}
	if permissionMode != nil && strings.TrimSpace(*permissionMode) != "" {
		th.PermissionMode = NormalizePermissionMode(strings.TrimSpace(*permissionMode))
	}
	th.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	m.saveWorkspaceThreadsLocked()
	return cloneThread(th), nil
}

// DeleteThread stops any active run on the thread and removes it.
func (m *Manager) DeleteThread(threadID string) error {
	cleanID := strings.TrimSpace(threadID)
	if cleanID == "" {
		return fmt.Errorf("%w: threadId is required", ErrInvalidInput)
	}
	_ = m.Stop(cleanID)

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.threads[cleanID]; !ok {
		return ErrUnknownThread
	}
	delete(m.threads, cleanID)
	nextOrder := make([]string, 0, len(m.threadOrder))
	for _, id := range m.threadOrder {
		if id != cleanID {
			nextOrder = append(nextOrder, id)
		}
	}
	m.threadOrder = nextOrder
	m.saveWorkspaceThreadsLocked()
	return nil
}

// SendRequest contains parameters for sending a prompt turn to an agent.
type SendRequest struct {
	InteractivePermissions bool
	ThreadID               string
	ProviderID             string
	Model                  string
	Effort                 string
	PermissionMode         string
	Prompt                 string
	Attachments            []Attachment
	WorkingDir             string
}

// Send appends the user message, launches the selected agent CLI asynchronously,
// and returns immediately with the updated Thread snapshot and runID.
func (m *Manager) Send(req SendRequest) (PollSnapshot, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return PollSnapshot{}, fmt.Errorf("%w: prompt is required", ErrInvalidInput)
	}
	if strings.ContainsRune(prompt, '\x00') {
		return PollSnapshot{}, fmt.Errorf("%w: prompt contains NUL byte", ErrInvalidInput)
	}

	m.mu.Lock()
	var th *Thread
	if strings.TrimSpace(req.ThreadID) != "" {
		existing, ok := m.threads[strings.TrimSpace(req.ThreadID)]
		if !ok {
			m.mu.Unlock()
			return PollSnapshot{}, ErrUnknownThread
		}
		th = existing
	} else {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		th = &Thread{
			ID:             m.nextID("thread"),
			Title:          truncateText(firstNonEmptyLine(prompt), 64),
			ProviderID:     strings.TrimSpace(req.ProviderID),
			Model:          strings.TrimSpace(req.Model),
			Effort:         NormalizeEffort(req.Effort),
			PermissionMode: NormalizePermissionMode(req.PermissionMode),
			WorkingDir:     strings.TrimSpace(req.WorkingDir),
			Messages:       []Message{},
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if th.WorkingDir == "" {
			th.WorkingDir = m.workspaceDir
		}
		m.threads[th.ID] = th
		m.threadOrder = append(m.threadOrder, th.ID)
	}

	if th.Running {
		m.mu.Unlock()
		return PollSnapshot{}, ErrThreadRunning
	}

	pid := strings.TrimSpace(req.ProviderID)
	if pid == "" {
		pid = th.ProviderID
	}
	if pid == "" {
		for _, id := range m.providerOrder {
			if p, ok := m.providers[id]; ok && p.Enabled {
				pid = id
				break
			}
		}
	}
	provider, ok := m.providers[pid]
	if !ok {
		m.mu.Unlock()
		return PollSnapshot{}, fmt.Errorf("%w: %q (add an agent first via Quick Add)", ErrUnknownProvider, pid)
	}

	if pid != th.ProviderID {
		th.ProviderID = pid
		th.ExternalSessionID = ""
	}
	if strings.TrimSpace(req.Model) != "" {
		th.Model = strings.TrimSpace(req.Model)
	} else if th.Model == "" {
		th.Model = provider.DefaultModel
	}
	if strings.TrimSpace(req.Effort) != "" {
		th.Effort = NormalizeEffort(req.Effort)
	} else if th.Effort == "" {
		th.Effort = NormalizeEffort(provider.DefaultEffort)
	}
	if strings.TrimSpace(req.PermissionMode) != "" {
		th.PermissionMode = NormalizePermissionMode(req.PermissionMode)
	} else if th.PermissionMode == "" {
		th.PermissionMode = NormalizePermissionMode(provider.PermissionMode)
	}
	if strings.TrimSpace(req.WorkingDir) != "" {
		th.WorkingDir = strings.TrimSpace(req.WorkingDir)
	} else if th.WorkingDir == "" {
		th.WorkingDir = m.workspaceDir
	}

	// Auto-title empty or default-titled threads from the first user prompt.
	if len(th.Messages) == 0 && (th.Title == "" || th.Title == "New chat") {
		th.Title = truncateText(firstNonEmptyLine(prompt), 64)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	userMsg := Message{
		ID:          m.nextID("msg"),
		Role:        "user",
		Content:     prompt,
		Attachments: append([]Attachment(nil), req.Attachments...),
		Status:      "completed",
		CreatedAt:   now,
	}
	assistantMsg := Message{
		ID:           m.nextID("msg"),
		Role:         "assistant",
		Content:      "",
		Status:       "streaming",
		ProviderID:   provider.ID,
		ProviderName: provider.Name,
		Model:        th.Model,
		Effort:       th.Effort,
		CreatedAt:    now,
	}
	th.Messages = append(th.Messages, userMsg, assistantMsg)
	assistantIdx := len(th.Messages) - 1
	runID := m.nextID("run")
	th.Running = true
	th.ActiveRunID = runID
	th.UpdatedAt = now

	// Resolve executable path.
	lookPath := m.lookPath
	if lookPath == nil {
		lookPath = DefaultLookPath
	}
	binCandidate := strings.TrimSpace(provider.BinaryPath)
	if binCandidate == "" {
		if tpl, hasTpl := TemplateByKind(provider.Kind); hasTpl && len(tpl.BinaryNames) > 0 {
			binCandidate = tpl.BinaryNames[0]
		}
	}
	resolvedBin, _, found := lookPath(binCandidate)
	if !found {
		hint := provider.InstallHint
		if hint != "" {
			hint = " — install with: " + hint
		}
		th.Messages[assistantIdx].Status = "error"
		th.Messages[assistantIdx].Error = fmt.Sprintf("Agent binary %q was not found on PATH%s", binCandidate, hint)
		th.Running = false
		th.ActiveRunID = ""
		m.saveWorkspaceThreadsLocked()
		snap := PollSnapshot{Thread: cloneThread(th), Running: false}
		m.mu.Unlock()
		return snap, nil
	}

	fullPrompt := FormatPromptWithAttachments(prompt, req.Attachments)
	var inv Invocation
	// Only clients that can present and answer permission requests should
	// start ACP. Keep the noninteractive CLI contract for unattended callers.
	if req.InteractivePermissions && provider.Kind == "antigravity" && th.PermissionMode != PermissionFullAuto {
		inv = Invocation{Binary: resolvedBin, WorkingDir: th.WorkingDir, Args: append([]string{"acp"}, provider.ExtraArgs...)}
		inv.acp = &antigravityTurn{
			prompt: fullPrompt, model: th.Model, effort: th.Effort,
			mode: th.PermissionMode, session: th.ExternalSessionID,
		}
	} else {
		inv = BuildInvocationWithEffort(provider, resolvedBin, fullPrompt, th.Model, th.Effort,
			th.PermissionMode, th.ExternalSessionID, th.WorkingDir)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	m.runs[th.ID] = &activeRun{runID: runID, cancel: cancel}
	m.saveWorkspaceThreadsLocked()

	snap := PollSnapshot{
		Thread:  cloneThread(th),
		Running: true,
		RunID:   runID,
	}
	threadID := th.ID
	providerEnv := cloneStringMap(provider.Env)
	m.mu.Unlock()

	go m.executeRun(runCtx, cancel, threadID, runID, assistantIdx, inv, providerEnv)
	return snap, nil
}

func (m *Manager) executeRun(
	ctx context.Context,
	cancel context.CancelFunc,
	threadID string,
	runID string,
	assistantIdx int,
	inv Invocation,
	extraEnv map[string]string,
) {
	defer cancel()
	started := time.Now()

	cmd := exec.CommandContext(ctx, inv.Binary, inv.Args...)
	if inv.acp != nil {
		// Never fall back to the daemon's directory for an approval workflow.
		cmd.Dir = inv.WorkingDir
	} else if strings.TrimSpace(inv.WorkingDir) != "" {
		if info, err := os.Stat(inv.WorkingDir); err == nil && info.IsDir() {
			cmd.Dir = inv.WorkingDir
		}
	}
	env := os.Environ()
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	if inv.acp != nil {
		err := m.runAntigravity(ctx, cmd, inv.acp, threadID, runID, assistantIdx)
		status, reason := "completed", ""
		if ctx.Err() != nil {
			status = "stopped"
		} else if err != nil {
			status, reason = "error", "Antigravity: "+err.Error()
		}
		m.finishRun(threadID, runID, assistantIdx, inv.acp.session, status, reason, started)
		return
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.finishRun(threadID, runID, assistantIdx, "", "error", fmt.Sprintf("stdout pipe failed: %v", err), started)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.finishRun(threadID, runID, assistantIdx, "", "error", fmt.Sprintf("stderr pipe failed: %v", err), started)
		return
	}
	if err := cmd.Start(); err != nil {
		m.finishRun(threadID, runID, assistantIdx, "", "error", fmt.Sprintf("failed to start %s: %v", inv.Binary, err), started)
		return
	}

	parser := NewStreamParser(inv.Protocol)
	var stderrBuf strings.Builder
	var stderrMu sync.Mutex

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		scanLines(stdout, func(line string) {
			m.mu.Lock()
			th, ok := m.threads[threadID]
			if ok && assistantIdx >= 0 && assistantIdx < len(th.Messages) && th.ActiveRunID == runID {
				parser.FeedLine(line, &th.Messages[assistantIdx])
				if sid := parser.ExternalSessionID(); sid != "" {
					th.ExternalSessionID = sid
				}
				th.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			}
			m.mu.Unlock()
		})
	}()

	go func() {
		defer wg.Done()
		scanLines(stderr, func(line string) {
			stderrMu.Lock()
			if stderrBuf.Len() < 16*1024 {
				if stderrBuf.Len() > 0 {
					stderrBuf.WriteByte('\n')
				}
				stderrBuf.WriteString(line)
			}
			stderrMu.Unlock()
		})
	}()

	wg.Wait()
	waitErr := cmd.Wait()

	stderrMu.Lock()
	errText := strings.TrimSpace(stderrBuf.String())
	stderrMu.Unlock()

	finalStatus := "completed"
	finalErr := ""
	if ctx.Err() == context.Canceled {
		finalStatus = "stopped"
	} else if waitErr != nil {
		finalStatus = "error"
		if errText != "" {
			finalErr = truncateText(errText, 800)
		} else {
			finalErr = waitErr.Error()
		}
	}
	m.finishRun(threadID, runID, assistantIdx, parser.ExternalSessionID(), finalStatus, finalErr, started)
}

func (m *Manager) finishRun(
	threadID string,
	runID string,
	assistantIdx int,
	externalSessionID string,
	status string,
	errMsg string,
	started time.Time,
) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Stop and StopAll revoke ownership before cancelling the process. A
	// late exit must not rewrite a closed workspace or a subsequent turn.
	active := m.runs[threadID]
	th := m.threads[threadID]
	if active == nil || active.runID != runID || th == nil || th.ActiveRunID != runID {
		return
	}
	delete(m.runs, threadID)
	if externalSessionID != "" {
		th.ExternalSessionID = externalSessionID
	}
	if assistantIdx >= 0 && assistantIdx < len(th.Messages) {
		msg := &th.Messages[assistantIdx]
		msg.DurationMs = time.Since(started).Milliseconds()
		if errMsg != "" && msg.Error == "" {
			msg.Error = errMsg
		}
		if msg.Error != "" && status == "completed" {
			status = "error"
		}
		msg.Status = status
		for i := range msg.ToolCalls {
			if msg.ToolCalls[i].Status == "running" {
				if status == "error" || status == "stopped" {
					msg.ToolCalls[i].Status = "error"
				} else {
					msg.ToolCalls[i].Status = "completed"
				}
			}
		}
	}
	th.Running = false
	th.ActiveRunID = ""
	th.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	m.saveWorkspaceThreadsLocked()
}

// Poll returns the live snapshot of a thread (used while streaming).
func (m *Manager) Poll(threadID string) (PollSnapshot, error) {
	id := strings.TrimSpace(threadID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	th, err := m.getThreadLocked(id)
	if err != nil {
		return PollSnapshot{}, err
	}
	snapshot := PollSnapshot{Thread: th, Running: th.Running, RunID: th.ActiveRunID}
	if run := m.runs[id]; run != nil && run.permission != nil {
		request := *run.permission
		snapshot.Permission = &request
	}
	return snapshot, nil
}

// RespondPermission consumes exactly one request. An old UI event must never
// authorize the next operation, even within the same prompt.
func (m *Manager) RespondPermission(threadID, runID, requestID, decision string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	run := m.runs[threadID]
	if run == nil || run.runID != runID || run.permission == nil || run.permission.ID != requestID {
		return fmt.Errorf("%w: permission request is no longer active", ErrInvalidInput)
	}
	allow := decision == "allow-once"
	if (!allow && decision != "deny") || (allow && !run.permission.CanAllowOnce) {
		return fmt.Errorf("%w: unsupported permission decision", ErrInvalidInput)
	}
	run.decision <- allow
	run.permission, run.decision = nil, nil
	return nil
}

// Stop cancels an active run on threadID, if any.
func (m *Manager) Stop(threadID string) error {
	cleanID := strings.TrimSpace(threadID)
	if cleanID == "" {
		return fmt.Errorf("%w: threadId is required", ErrInvalidInput)
	}
	m.mu.Lock()
	th, exists := m.threads[cleanID]
	if !exists {
		m.mu.Unlock()
		return ErrUnknownThread
	}
	run := m.runs[cleanID]
	if run != nil {
		delete(m.runs, cleanID)
	}
	markThreadStopped(th)
	m.saveWorkspaceThreadsLocked()
	m.mu.Unlock()

	if run != nil && run.cancel != nil {
		run.cancel()
	}
	return nil
}

func markThreadStopped(th *Thread) {
	th.Running = false
	th.ActiveRunID = ""
	th.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if n := len(th.Messages); n > 0 && th.Messages[n-1].Status == "streaming" {
		msg := &th.Messages[n-1]
		msg.Status = "stopped"
		for i := range msg.ToolCalls {
			if msg.ToolCalls[i].Status == "running" {
				msg.ToolCalls[i].Status = "error"
			}
		}
	}
}

// StopAll cancels every active agent subprocess (called on Session.Close / workspace switch).
func (m *Manager) StopAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.runs))
	for id, run := range m.runs {
		if run != nil && run.cancel != nil {
			cancels = append(cancels, run.cancel)
		}
		delete(m.runs, id)
		if th := m.threads[id]; th != nil {
			markThreadStopped(th)
		}
	}
	if len(cancels) > 0 {
		m.saveWorkspaceThreadsLocked()
	}
	m.mu.Unlock()

	for _, c := range cancels {
		c()
	}
}

func scanLines(r io.Reader, fn func(string)) {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 4*1024*1024)
	for scanner.Scan() {
		fn(scanner.Text())
	}
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func cloneProvider(p ProviderConfig) ProviderConfig {
	cp := p
	if p.Models != nil {
		cp.Models = append([]string(nil), p.Models...)
	}
	if p.ModelOptions != nil {
		cp.ModelOptions = CloneModelOptions(p.ModelOptions)
	}
	if p.ExtraArgs != nil {
		cp.ExtraArgs = append([]string(nil), p.ExtraArgs...)
	}
	cp.Env = cloneStringMap(p.Env)
	return cp
}

func modelOptionsContain(opts []ModelOption, id string) bool {
	for _, opt := range opts {
		if opt.ID == id {
			return true
		}
	}
	return false
}

func matchesTemplateModels(kind string, models []string) bool {
	tpl, ok := TemplateByKind(kind)
	if !ok || len(models) != len(tpl.SuggestedModels) {
		return false
	}
	for i := range models {
		if models[i] != tpl.SuggestedModels[i] {
			return false
		}
	}
	return true
}

func mergeProviderModelOptions(live []ModelOption, configured []string, kind string) []ModelOption {
	out := CloneModelOptions(live)
	if len(configured) == 0 || matchesTemplateModels(kind, configured) {
		return out
	}
	seen := make(map[string]struct{}, len(out))
	for _, opt := range out {
		seen[opt.ID] = struct{}{}
	}
	for _, raw := range configured {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, ModelOption{
			ID:      id,
			Name:    id,
			Section: "main",
		})
	}
	return out
}

func cloneThread(th *Thread) Thread {
	cp := *th
	cp.Messages = make([]Message, len(th.Messages))
	for i, msg := range th.Messages {
		m := msg
		if msg.ToolCalls != nil {
			m.ToolCalls = append([]ToolCall(nil), msg.ToolCalls...)
		}
		if msg.Attachments != nil {
			m.Attachments = append([]Attachment(nil), msg.Attachments...)
		}
		cp.Messages[i] = m
	}
	return cp
}

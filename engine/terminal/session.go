package terminal

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrUnknownSession = errors.New("terminal: unknown session id")
	ansiEscapeRe      = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)
	pubspecNameRe     = regexp.MustCompile(`(?m)^\s*name:\s*([A-Za-z0-9_]+)\s*$`)
)

// StripANSI removes VT100/CSI/OSC escape sequences while preserving clean text.
func StripANSI(s string) string {
	return ansiEscapeRe.ReplaceAllString(s, "")
}

// SessionSpec configures a new interactive terminal session.
type SessionSpec struct {
	WorkingDir string   `json:"workingDir,omitempty"`
	Shell      string   `json:"shell,omitempty"`
	Args       []string `json:"args,omitempty"`
	Env        []string `json:"env,omitempty"`
	Cols       int      `json:"cols,omitempty"`
	Rows       int      `json:"rows,omitempty"`
}

// OutputLine is one VT-cleaned scrollback line with parsed clickable Go/Dart stack links.
type OutputLine struct {
	Index      int         `json:"index"`
	Timestamp  time.Time   `json:"timestamp"`
	Stream     string      `json:"stream"` // "stdout" | "stderr" | "system"
	Text       string      `json:"text"`
	StackLinks []StackLink `json:"stackLinks,omitempty"`
}

// SessionInfo describes the live state of an integrated terminal session.
type SessionInfo struct {
	SessionID  string `json:"sessionId"`
	Shell      string `json:"shell"`
	WorkingDir string `json:"workingDir"`
	Cols       int    `json:"cols"`
	Rows       int    `json:"rows"`
	PID        int    `json:"pid,omitempty"`
	Running    bool   `json:"running"`
	ExitCode   int    `json:"exitCode"`
	LineCount  int    `json:"lineCount"`
}

// ReadResult returns terminal session metadata and scrollback lines with Index >= since.
type ReadResult struct {
	Info  SessionInfo  `json:"info"`
	Lines []OutputLine `json:"lines"`
}

const maxTerminalScrollback = 2000

type liveSession struct {
	mu      sync.RWMutex
	info    SessionInfo
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	stdin   io.WriteCloser
	lines   []OutputLine
	nextIdx int
	done    chan struct{}
}

// Manager owns active integrated terminal sessions for a Mach Engine Session.
type Manager struct {
	mu       sync.RWMutex
	seq      atomic.Uint64
	sessions map[string]*liveSession
}

// NewManager creates an empty Terminal session manager.
func NewManager() *Manager {
	return &Manager{
		sessions: make(map[string]*liveSession),
	}
}

func defaultShell() (string, []string) {
	if runtime.GOOS == "windows" {
		if comspec := os.Getenv("COMSPEC"); comspec != "" {
			return comspec, nil
		}
		return "cmd.exe", nil
	}
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		if _, err := exec.LookPath(sh); err == nil {
			return sh, nil
		}
	}
	if sh, err := exec.LookPath("/bin/sh"); err == nil {
		return sh, nil
	}
	return "sh", nil
}

// Open starts an interactive shell/terminal session and returns its SessionInfo.
func (m *Manager) Open(spec SessionSpec) (SessionInfo, error) {
	shellBin := strings.TrimSpace(spec.Shell)
	args := spec.Args
	if shellBin == "" {
		shellBin, args = defaultShell()
	}
	if strings.ContainsRune(shellBin, '\x00') {
		return SessionInfo{}, errors.New("terminal: invalid shell path")
	}
	resolvedBin, err := exec.LookPath(shellBin)
	if err != nil {
		return SessionInfo{}, fmt.Errorf("terminal: shell %q not found: %w", shellBin, err)
	}

	cols := spec.Cols
	if cols <= 0 {
		cols = 120
	}
	rows := spec.Rows
	if rows <= 0 {
		rows = 30
	}

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, resolvedBin, args...)
	if spec.WorkingDir != "" {
		cmd.Dir = spec.WorkingDir
	}
	env := spec.Env
	if len(env) == 0 {
		env = os.Environ()
	}
	cmd.Env = append(append([]string(nil), env...),
		"TERM=xterm-256color",
		fmt.Sprintf("COLUMNS=%d", cols),
		fmt.Sprintf("LINES=%d", rows),
	)

	stdin, err1 := cmd.StdinPipe()
	stdout, err2 := cmd.StdoutPipe()
	stderr, err3 := cmd.StderrPipe()
	if err1 != nil || err2 != nil || err3 != nil {
		cancel()
		return SessionInfo{}, errors.New("terminal: failed to initialize stdio pipes")
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return SessionInfo{}, fmt.Errorf("terminal: start failed: %w", err)
	}

	id := fmt.Sprintf("term-%d", m.seq.Add(1))
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}

	ls := &liveSession{
		cmd:    cmd,
		cancel: cancel,
		stdin:  stdin,
		done:   make(chan struct{}),
		info: SessionInfo{
			SessionID:  id,
			Shell:      filepath.Base(resolvedBin),
			WorkingDir: spec.WorkingDir,
			Cols:       cols,
			Rows:       rows,
			PID:        pid,
			Running:    true,
		},
	}

	m.mu.Lock()
	m.sessions[id] = ls
	m.mu.Unlock()

	var ioWG sync.WaitGroup
	ioWG.Add(2)
	go ls.pump("stdout", stdout, &ioWG)
	go ls.pump("stderr", stderr, &ioWG)

	go func() {
		defer close(ls.done)
		ioWG.Wait()
		waitErr := cmd.Wait()
		code := 0
		if waitErr != nil {
			if ee, ok := waitErr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		ls.mu.Lock()
		ls.info.Running = false
		ls.info.ExitCode = code
		ls.appendLocked("system", fmt.Sprintf("process exited (code=%d)", code))
		ls.mu.Unlock()
	}()

	return ls.snapshotInfo(), nil
}

func (ls *liveSession) pump(stream string, r io.Reader, wg *sync.WaitGroup) {
	defer wg.Done()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16*1024), 512*1024)
	for scanner.Scan() {
		raw := strings.TrimSuffix(scanner.Text(), "\r")
		clean := StripANSI(raw)
		ls.mu.Lock()
		ls.appendLocked(stream, clean)
		ls.mu.Unlock()
	}
}

func (ls *liveSession) appendLocked(stream, cleanText string) {
	line := OutputLine{
		Index:      ls.nextIdx,
		Timestamp:  time.Now().UTC(),
		Stream:     stream,
		Text:       cleanText,
		StackLinks: ExtractStackLinks(cleanText),
	}
	ls.nextIdx++
	ls.info.LineCount = ls.nextIdx
	ls.lines = append(ls.lines, line)
	if len(ls.lines) > maxTerminalScrollback {
		ls.lines = ls.lines[len(ls.lines)-maxTerminalScrollback:]
	}
}

func (ls *liveSession) snapshotInfo() SessionInfo {
	ls.mu.RLock()
	defer ls.mu.RUnlock()
	return ls.info
}

// Write sends input text to the running terminal's stdin.
func (m *Manager) Write(sessionID, input string) error {
	m.mu.RLock()
	ls, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok {
		return ErrUnknownSession
	}
	ls.mu.RLock()
	running := ls.info.Running
	stdin := ls.stdin
	ls.mu.RUnlock()
	if !running || stdin == nil {
		return errors.New("terminal: session is no longer running")
	}
	// Echo submitted command lines into scrollback because piped shells do not
	// echo stdin (non-TTY). Skip raw control sequences (e.g. Ctrl+C \x03) and
	// leave StackLinks empty on echoed input so link extraction matches output.
	if strings.HasSuffix(input, "\n") {
		trimmed := strings.TrimSpace(input)
		if trimmed != "" && trimmed[0] >= 0x20 {
			ls.mu.Lock()
			line := OutputLine{
				Index:     ls.nextIdx,
				Timestamp: time.Now().UTC(),
				Stream:    "input",
				Text:      "$ " + trimmed,
			}
			ls.nextIdx++
			ls.info.LineCount = ls.nextIdx
			ls.lines = append(ls.lines, line)
			if len(ls.lines) > maxTerminalScrollback {
				ls.lines = ls.lines[len(ls.lines)-maxTerminalScrollback:]
			}
			ls.mu.Unlock()
		}
	}
	_, err := io.WriteString(stdin, input)
	return err
}

// Resize updates the VT grid dimensions for sessionID.
func (m *Manager) Resize(sessionID string, cols, rows int) (SessionInfo, error) {
	if cols < 10 || cols > 500 || rows < 4 || rows > 200 {
		return SessionInfo{}, errors.New("terminal: cols must be 10..500 and rows must be 4..200")
	}
	m.mu.RLock()
	ls, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok {
		return SessionInfo{}, ErrUnknownSession
	}
	ls.mu.Lock()
	ls.info.Cols = cols
	ls.info.Rows = rows
	info := ls.info
	ls.mu.Unlock()
	return info, nil
}

// Read returns session state and scrollback lines with Index >= sinceIndex.
func (m *Manager) Read(sessionID string, sinceIndex int) (ReadResult, error) {
	m.mu.RLock()
	ls, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok {
		return ReadResult{}, ErrUnknownSession
	}
	ls.mu.RLock()
	defer ls.mu.RUnlock()
	lines := make([]OutputLine, 0)
	for _, ln := range ls.lines {
		if ln.Index >= sinceIndex {
			lines = append(lines, ln)
		}
	}
	return ReadResult{Info: ls.info, Lines: lines}, nil
}

// List returns SessionInfo for all managed sessions.
func (m *Manager) List() []SessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]SessionInfo, 0, len(m.sessions))
	for _, ls := range m.sessions {
		out = append(out, ls.snapshotInfo())
	}
	return out
}

// Close terminates one terminal session cleanly.
func (m *Manager) Close(sessionID string) error {
	m.mu.Lock()
	ls, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()
	if !ok {
		return ErrUnknownSession
	}
	ls.stop()
	return nil
}

// CloseAll terminates every active terminal session cleanly.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	all := make([]*liveSession, 0, len(m.sessions))
	for id, ls := range m.sessions {
		all = append(all, ls)
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	for _, ls := range all {
		ls.stop()
	}
}

func (ls *liveSession) stop() {
	ls.mu.RLock()
	stdin := ls.stdin
	cancel := ls.cancel
	ls.mu.RUnlock()
	if stdin != nil {
		_ = stdin.Close()
	}
	if cancel != nil {
		cancel()
	}
	select {
	case <-ls.done:
	case <-time.After(2 * time.Second):
	}
}

// ResolveStackLink resolves a Go file path or Dart `package:<pkg>/<path>` URI
// against rootDir into a concrete file path (plus 1-based line and col).
func ResolveStackLink(rootDir, linkPath string, line, col int) (string, int, int, bool) {
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	p := strings.TrimSpace(linkPath)
	if p == "" {
		return "", line, col, false
	}
	if strings.HasPrefix(p, "package:") {
		rest := strings.TrimPrefix(p, "package:")
		slash := strings.IndexByte(rest, '/')
		if slash <= 0 || slash+1 >= len(rest) {
			return "", line, col, false
		}
		pkgName := rest[:slash]
		relUnderLib := filepath.FromSlash(rest[slash+1:])
		if pkgRoot := findDartPackageRoot(rootDir, pkgName); pkgRoot != "" {
			candidate := filepath.Join(pkgRoot, "lib", relUnderLib)
			if _, err := os.Stat(candidate); err == nil {
				return filepath.Clean(candidate), line, col, true
			}
		}
		return "", line, col, false
	}

	if filepath.IsAbs(p) {
		if _, err := os.Stat(p); err == nil {
			return filepath.Clean(p), line, col, true
		}
		return filepath.Clean(p), line, col, false
	}
	if rootDir != "" {
		joined := filepath.Join(rootDir, filepath.FromSlash(p))
		if _, err := os.Stat(joined); err == nil {
			return filepath.Clean(joined), line, col, true
		}
	}
	return filepath.Clean(p), line, col, false
}

func findDartPackageRoot(rootDir, pkgName string) string {
	if rootDir == "" {
		return ""
	}
	candidates := []string{filepath.Join(rootDir, "pubspec.yaml")}
	if appsDir := filepath.Join(rootDir, "apps"); appsDir != "" {
		if entries, err := os.ReadDir(appsDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					candidates = append(candidates, filepath.Join(appsDir, e.Name(), "pubspec.yaml"))
				}
			}
		}
	}
	if pkgsDir := filepath.Join(rootDir, "packages"); pkgsDir != "" {
		if entries, err := os.ReadDir(pkgsDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					candidates = append(candidates, filepath.Join(pkgsDir, e.Name(), "pubspec.yaml"))
				}
			}
		}
	}
	for _, pubspec := range candidates {
		b, err := os.ReadFile(pubspec)
		if err != nil {
			continue
		}
		if m := pubspecNameRe.FindSubmatch(b); m != nil && string(m[1]) == pkgName {
			return filepath.Dir(pubspec)
		}
	}
	return ""
}

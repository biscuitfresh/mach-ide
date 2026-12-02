package runengine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mach.dev/engine/terminal"
)

// ProcessSpec defines one runnable child process inside a single or Compound run.
type ProcessSpec struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       ConfigKind `json:"kind"`
	Binary     string     `json:"binary"`
	Args       []string   `json:"args,omitempty"`
	WorkingDir string     `json:"workingDir,omitempty"`
	Env        []string   `json:"env,omitempty"`
}

// LogEntry is one line emitted by any process in the Compound Multiplexer,
// tagged with its process name, stream, timestamp, and clickable Go/Dart stack links.
type LogEntry struct {
	Index      int                  `json:"index"`
	Timestamp  time.Time            `json:"timestamp"`
	ProcessID  string               `json:"processId"`
	Name       string               `json:"name"`
	Stream     string               `json:"stream"` // "stdout" | "stderr" | "system"
	Line       string               `json:"line"`
	StackLinks []terminal.StackLink `json:"stackLinks,omitempty"`
}

// ProcessStatus reports the live runtime state of one child process.
type ProcessStatus struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Kind     ConfigKind `json:"kind"`
	Command  string     `json:"command"`
	PID      int        `json:"pid,omitempty"`
	Running  bool       `json:"running"`
	ExitCode int        `json:"exitCode"`
	Error    string     `json:"error,omitempty"`
}

// CompoundRunStatus summarizes an active or completed Compound Go + Flutter execution.
type CompoundRunStatus struct {
	RunID      string          `json:"runId,omitempty"`
	ConfigName string          `json:"configName,omitempty"`
	Active     bool            `json:"active"`
	Processes  []ProcessStatus `json:"processes"`
	LogCount   int             `json:"logCount"`
}

const maxMultiplexedLogs = 2000

type managedProcess struct {
	spec   ProcessSpec
	cmd    *exec.Cmd
	cancel context.CancelFunc
	status ProcessStatus
	done   chan struct{}
}

// Multiplexer launches and coordinates multiple concurrent processes (e.g. a Go
// backend service alongside a Flutter desktop app) with unified tagged logging.
type Multiplexer struct {
	mu         sync.RWMutex
	runSeq     atomic.Uint64
	runID      string
	configName string
	procs      []*managedProcess
	logs       []LogEntry
	nextLogIdx int
}

// NewMultiplexer creates an idle Compound process multiplexer.
func NewMultiplexer() *Multiplexer {
	return &Multiplexer{}
}

// Start launches all specs concurrently under one Compound run group, stopping
// any previous run first.
func (m *Multiplexer) Start(configName string, specs []ProcessSpec) (CompoundRunStatus, error) {
	if len(specs) == 0 {
		return CompoundRunStatus{}, errors.New("runengine: at least one ProcessSpec is required")
	}
	m.Stop()

	runID := fmt.Sprintf("run-%d", m.runSeq.Add(1))
	m.mu.Lock()
	m.runID = runID
	m.configName = configName
	m.procs = make([]*managedProcess, 0, len(specs))
	m.logs = nil
	m.nextLogIdx = 0
	m.mu.Unlock()

	for i, sp := range specs {
		id := strings.TrimSpace(sp.ID)
		if id == "" {
			id = fmt.Sprintf("proc-%d", i+1)
		}
		name := strings.TrimSpace(sp.Name)
		if name == "" {
			name = id
		}
		sp.ID = id
		sp.Name = name
		m.launchOne(sp)
	}
	return m.Status(), nil
}

func (m *Multiplexer) launchOne(sp ProcessSpec) {
	cmdText := strings.TrimSpace(sp.Binary + " " + strings.Join(sp.Args, " "))
	mp := &managedProcess{
		spec: sp,
		done: make(chan struct{}),
		status: ProcessStatus{
			ID:      sp.ID,
			Name:    sp.Name,
			Kind:    sp.Kind,
			Command: cmdText,
		},
	}

	binPath, err := exec.LookPath(sp.Binary)
	if err != nil {
		mp.status.Error = fmt.Sprintf("binary %q not found: %v", sp.Binary, err)
		mp.status.ExitCode = -1
		close(mp.done)
		m.mu.Lock()
		m.procs = append(m.procs, mp)
		m.appendLogLocked(sp.ID, sp.Name, "system", mp.status.Error)
		m.mu.Unlock()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binPath, sp.Args...)
	if sp.WorkingDir != "" {
		cmd.Dir = sp.WorkingDir
	}
	if len(sp.Env) > 0 {
		cmd.Env = sp.Env
	}
	stdout, err1 := cmd.StdoutPipe()
	stderr, err2 := cmd.StderrPipe()
	if err1 != nil || err2 != nil {
		cancel()
		mp.status.Error = "failed to create stdio pipes"
		mp.status.ExitCode = -1
		close(mp.done)
		m.mu.Lock()
		m.procs = append(m.procs, mp)
		m.mu.Unlock()
		return
	}
	if err := cmd.Start(); err != nil {
		cancel()
		mp.status.Error = err.Error()
		mp.status.ExitCode = -1
		close(mp.done)
		m.mu.Lock()
		m.procs = append(m.procs, mp)
		m.appendLogLocked(sp.ID, sp.Name, "system", "failed to start: "+err.Error())
		m.mu.Unlock()
		return
	}

	mp.cmd = cmd
	mp.cancel = cancel
	mp.status.Running = true
	if cmd.Process != nil {
		mp.status.PID = cmd.Process.Pid
	}

	m.mu.Lock()
	m.procs = append(m.procs, mp)
	m.appendLogLocked(sp.ID, sp.Name, "system", fmt.Sprintf("started pid=%d (%s)", mp.status.PID, cmdText))
	m.mu.Unlock()

	var ioWG sync.WaitGroup
	ioWG.Add(2)
	go m.pumpStream(sp.ID, sp.Name, "stdout", stdout, &ioWG)
	go m.pumpStream(sp.ID, sp.Name, "stderr", stderr, &ioWG)

	go func() {
		defer close(mp.done)
		ioWG.Wait()
		waitErr := cmd.Wait()
		code := 0
		errMsg := ""
		if waitErr != nil {
			if ee, ok := waitErr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = -1
				errMsg = waitErr.Error()
			}
		}
		m.mu.Lock()
		mp.status.Running = false
		mp.status.ExitCode = code
		mp.status.Error = errMsg
		m.appendLogLocked(sp.ID, sp.Name, "system", fmt.Sprintf("exited code=%d", code))
		m.mu.Unlock()
	}()
}

func (m *Multiplexer) pumpStream(procID, name, stream string, r io.Reader, wg *sync.WaitGroup) {
	defer wg.Done()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16*1024), 512*1024)
	for scanner.Scan() {
		line := scanner.Text()
		m.mu.Lock()
		m.appendLogLocked(procID, name, stream, line)
		m.mu.Unlock()
	}
}

func (m *Multiplexer) appendLogLocked(procID, name, stream, line string) {
	entry := LogEntry{
		Index:      m.nextLogIdx,
		Timestamp:  time.Now().UTC(),
		ProcessID:  procID,
		Name:       name,
		Stream:     stream,
		Line:       line,
		StackLinks: terminal.ExtractStackLinks(line),
	}
	m.nextLogIdx++
	m.logs = append(m.logs, entry)
	if len(m.logs) > maxMultiplexedLogs {
		m.logs = m.logs[len(m.logs)-maxMultiplexedLogs:]
	}
}

// Status returns the current state of every process in the active compound run.
func (m *Multiplexer) Status() CompoundRunStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	procs := make([]ProcessStatus, 0, len(m.procs))
	active := false
	for _, mp := range m.procs {
		procs = append(procs, mp.status)
		if mp.status.Running {
			active = true
		}
	}
	return CompoundRunStatus{
		RunID:      m.runID,
		ConfigName: m.configName,
		Active:     active,
		Processes:  procs,
		LogCount:   m.nextLogIdx,
	}
}

// Logs returns multiplexed LogEntries with Index >= sinceIndex.
func (m *Multiplexer) Logs(sinceIndex int) []LogEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []LogEntry
	for _, entry := range m.logs {
		if entry.Index >= sinceIndex {
			out = append(out, entry)
		}
	}
	return out
}

// Wait blocks until all processes in the current run exit or timeout expires.
func (m *Multiplexer) Wait(timeout time.Duration) CompoundRunStatus {
	m.mu.RLock()
	doneChans := make([]chan struct{}, 0, len(m.procs))
	for _, mp := range m.procs {
		doneChans = append(doneChans, mp.done)
	}
	m.mu.RUnlock()

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for _, ch := range doneChans {
		select {
		case <-ch:
		case <-deadline.C:
			return m.Status()
		}
	}
	return m.Status()
}

// Stop terminates all running child processes in the compound group and waits cleanly.
func (m *Multiplexer) Stop() {
	m.mu.RLock()
	procs := append([]*managedProcess(nil), m.procs...)
	m.mu.RUnlock()

	for _, mp := range procs {
		if mp.cancel != nil {
			mp.cancel()
		}
	}
	for _, mp := range procs {
		select {
		case <-mp.done:
		case <-time.After(2 * time.Second):
		}
	}
}

// Package dap models Mach's L3 Debug Adapter Protocol supervisor supporting
// both Go Delve (`dlv dap`) goroutine debugging and Flutter/Dart VM debugging.
//
// Layer: L3 (depends only on L0-L2).
package dap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"mach.dev/engine/protocol"
	"mach.dev/engine/text"
)

type AdapterKind string

const (
	AdapterDelve AdapterKind = "dlv-dap"
	AdapterDart  AdapterKind = "dart-dap"
	AdapterJava  AdapterKind = "java-dap"
)

// Breakpoint attaches a line or conditional breakpoint to an edit-rebasing Anchor.
type Breakpoint struct {
	ID        string      `json:"id"`
	Path      string      `json:"path"`
	Line      int         `json:"line"` // 1-based line for DAP sync
	Anchor    text.Anchor `json:"anchor"`
	Condition string      `json:"condition,omitempty"`
	LogExpr   string      `json:"logExpr,omitempty"`
	Enabled   bool        `json:"enabled"`
}

// GoroutineSummary surfaces first-class Go runtime goroutine state in the Debug dock.
type GoroutineSummary struct {
	ID       int64  `json:"id"`
	Function string `json:"function"`
	State    string `json:"state"`
}

// StackFrame represents one frame in a paused goroutine's call stack.
type StackFrame struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	Line   int    `json:"line"`
	Column int    `json:"column,omitempty"`
}

// Variable holds one local, parameter, or watch variable value.
type Variable struct {
	Name               string `json:"name"`
	Value              string `json:"value"`
	Type               string `json:"type,omitempty"`
	VariablesReference int64  `json:"variablesReference,omitempty"`
}

// LaunchSpec configures a Delve (`dlv dap`), Dart DAP, or Java DAP debug launch.
type LaunchSpec struct {
	Adapter     AdapterKind `json:"adapter"`
	Binary      string      `json:"binary"`
	Args        []string    `json:"args,omitempty"`
	Env         []string    `json:"env,omitempty"`
	WorkingDir  string      `json:"workingDir"`
	Mode        string      `json:"mode"` // "test" | "debug"
	Program     string      `json:"program"`
	MainClass   string      `json:"mainClass,omitempty"`
	ClassPaths  []string    `json:"classPaths,omitempty"`
	TestFilter  string      `json:"testFilter,omitempty"` // e.g. "^TestFoo$/^subtest$"
	InstallHint string      `json:"installHint,omitempty"`
}

// SessionStatus reports honest runtime attachment and execution state of a DAP session.
type SessionStatus struct {
	Adapter         AdapterKind `json:"adapter"`
	Attached        bool        `json:"attached"`
	Status          string      `json:"status"` // "idle" | "running" | "stopped" | "terminated" | "delve_not_installed" | "error"
	StoppedThreadID int64       `json:"stoppedThreadId,omitempty"`
	StopReason      string      `json:"stopReason,omitempty"`
	LastError       string      `json:"lastError,omitempty"`
	InstallHint     string      `json:"installHint,omitempty"`
	OutputLines     []string    `json:"outputLines,omitempty"`
}

type dapMessage struct {
	Seq        int64           `json:"seq"`
	Type       string          `json:"type"` // "request" | "response" | "event"
	Command    string          `json:"command,omitempty"`
	RequestSeq int64           `json:"request_seq,omitempty"`
	Success    bool            `json:"success,omitempty"`
	Message    string          `json:"message,omitempty"`
	Event      string          `json:"event,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
}

// ReadFrame reads one DAP `Content-Length: N\r\n\r\n` message bounded by MaxFrameBytes.
func ReadFrame(r *bufio.Reader) ([]byte, error) {
	contentLength := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			break
		}
		if colon := strings.IndexByte(trimmed, ':'); colon > 0 {
			name := strings.TrimSpace(trimmed[:colon])
			val := strings.TrimSpace(trimmed[colon+1:])
			if strings.EqualFold(name, "Content-Length") {
				n, convErr := strconv.Atoi(val)
				if convErr != nil || n < 0 {
					return nil, fmt.Errorf("dap: invalid Content-Length %q", val)
				}
				contentLength = n
			}
		}
	}
	if contentLength < 0 {
		return nil, errors.New("dap: missing Content-Length header")
	}
	if contentLength > protocol.MaxFrameBytes {
		return nil, protocol.ErrFrameTooLarge
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

// WriteFrame writes one DAP JSON payload framed with `Content-Length`.
func WriteFrame(w io.Writer, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if len(raw) > protocol.MaxFrameBytes {
		return protocol.ErrFrameTooLarge
	}
	if _, err := io.WriteString(w, fmt.Sprintf("Content-Length: %d\r\n\r\n", len(raw))); err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

// SubtestRunFilter converts a Mach Go target name like `TestAuth/valid token`
// into an anchored Go `-test.run` regex (`^TestAuth$/^valid_token$`).
func SubtestRunFilter(targetName string) string {
	trimmed := strings.TrimSpace(targetName)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		escaped := strings.ReplaceAll(p, " ", "_")
		out = append(out, "^"+regexpQuoteMetaMinimal(escaped)+"$")
	}
	return strings.Join(out, "/")
}

func regexpQuoteMetaMinimal(s string) string {
	const special = `\.+*?()|[]{}^$`
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(special, s[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Client supervises one live DAP subprocess (e.g. `dlv dap`).
type Client struct {
	mu              sync.RWMutex
	spec            LaunchSpec
	attached        bool
	status          string
	stoppedThreadID int64
	stopReason      string
	lastErr         string
	outputLines     []string

	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	nextSeq   atomic.Int64
	pending   map[int64]chan dapMessage
	doneCh    chan struct{}
	stoppedCh chan int64
}

// NewClient creates an idle DAP Client.
func NewClient() *Client {
	return &Client{
		status:    "idle",
		pending:   make(map[int64]chan dapMessage),
		stoppedCh: make(chan int64, 8),
	}
}

// Status returns the honest current runtime state of this debug adapter.
func (c *Client) Status() SessionStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	outLines := make([]string, len(c.outputLines))
	copy(outLines, c.outputLines)
	return SessionStatus{
		Adapter:         c.spec.Adapter,
		Attached:        c.attached,
		Status:          c.status,
		StoppedThreadID: c.stoppedThreadID,
		StopReason:      c.stopReason,
		LastError:       c.lastErr,
		InstallHint:     c.spec.InstallHint,
		OutputLines:     outLines,
	}
}

// StoppedChan yields thread IDs whenever the debuggee pauses on a breakpoint or step.
// LastSpec returns the most recent LaunchSpec passed to Start.
func (c *Client) LastSpec() LaunchSpec {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.spec
}

func (c *Client) StoppedChan() <-chan int64 { return c.stoppedCh }

// Start spawns the DAP adapter binary, runs `initialize` + `launch` +
// `setBreakpoints` (for each file in breakpoints) + `configurationDone`.
func (c *Client) Start(ctx context.Context, spec LaunchSpec, breakpoints []Breakpoint) (SessionStatus, error) {
	_ = c.Stop(context.Background())

	c.mu.Lock()
	c.spec = spec
	c.outputLines = nil
	c.lastErr = ""
	c.stoppedThreadID = 0
	c.stopReason = ""
	c.mu.Unlock()

	if strings.TrimSpace(spec.Binary) == "" {
		return c.failNotInstalled(spec)
	}
	binPath, err := exec.LookPath(spec.Binary)
	if err != nil {
		return c.failNotInstalled(spec)
	}

	args := spec.Args
	if len(args) == 0 && spec.Adapter == AdapterDelve {
		args = []string{"dap"}
	}
	cmd := exec.Command(binPath, args...)
	if spec.WorkingDir != "" {
		cmd.Dir = spec.WorkingDir
	}
	if len(spec.Env) > 0 {
		cmd.Env = spec.Env
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return c.failErr(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return c.failErr(err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return c.failErr(err)
	}

	doneCh := make(chan struct{})
	c.mu.Lock()
	c.cmd = cmd
	c.stdin = stdin
	c.doneCh = doneCh
	c.attached = true
	c.status = "running"
	c.mu.Unlock()

	go c.readLoop(stdout, cmd, doneCh)

	if _, err := c.request(ctx, "initialize", map[string]any{
		"clientID":                     "mach",
		"clientName":                   "Mach IDE",
		"adapterID":                    string(spec.Adapter),
		"linesStartAt1":                true,
		"columnsStartAt1":              true,
		"pathFormat":                   "path",
		"supportsVariableType":         true,
		"supportsEvaluateForHovers":    true,
		"supportsConfigurationDoneRequest": true,
	}); err != nil {
		_ = c.Stop(context.Background())
		return c.failErr(err)
	}

	launchArgs := map[string]any{
		"request": "launch",
		"mode":    spec.Mode,
		"program": spec.Program,
	}
	if spec.WorkingDir != "" {
		launchArgs["cwd"] = spec.WorkingDir
	}
	if spec.Adapter == AdapterJava {
		if spec.MainClass != "" {
			launchArgs["mainClass"] = spec.MainClass
		}
		if len(spec.ClassPaths) > 0 {
			launchArgs["classPaths"] = spec.ClassPaths
		}
	}
	if spec.Mode == "test" && spec.TestFilter != "" {
		launchArgs["args"] = []string{"-test.run", spec.TestFilter}
	}
	if _, err := c.request(ctx, "launch", launchArgs); err != nil {
		_ = c.Stop(context.Background())
		return c.failErr(err)
	}

	if err := c.SyncBreakpoints(ctx, breakpoints); err != nil {
		_ = c.Stop(context.Background())
		return c.failErr(err)
	}
	if _, err := c.request(ctx, "configurationDone", map[string]any{}); err != nil {
		_ = c.Stop(context.Background())
		return c.failErr(err)
	}

	return c.Status(), nil
}

// SyncBreakpoints sends DAP `setBreakpoints` grouped by source file path.
func (c *Client) SyncBreakpoints(ctx context.Context, breakpoints []Breakpoint) error {
	if !c.Status().Attached {
		return nil
	}
	byPath := make(map[string][]map[string]any)
	for _, bp := range breakpoints {
		if !bp.Enabled || bp.Line <= 0 || bp.Path == "" {
			continue
		}
		clean := filepath.Clean(bp.Path)
		entry := map[string]any{"line": bp.Line}
		if bp.Condition != "" {
			entry["condition"] = bp.Condition
		}
		if bp.LogExpr != "" {
			entry["logMessage"] = bp.LogExpr
		}
		byPath[clean] = append(byPath[clean], entry)
	}
	for path, list := range byPath {
		if _, err := c.request(ctx, "setBreakpoints", map[string]any{
			"source":      map[string]any{"path": path},
			"breakpoints": list,
		}); err != nil {
			return err
		}
	}
	return nil
}

// Goroutines queries DAP `threads` (which Delve maps 1:1 to Go goroutines).
func (c *Client) Goroutines(ctx context.Context) ([]GoroutineSummary, error) {
	if !c.Status().Attached {
		return nil, errors.New("dap: not attached")
	}
	body, err := c.request(ctx, "threads", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Threads []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"threads"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	st := c.Status()
	out := make([]GoroutineSummary, 0, len(resp.Threads))
	for _, th := range resp.Threads {
		state := "running"
		if st.Status == "stopped" && th.ID == st.StoppedThreadID {
			state = "stopped (" + st.StopReason + ")"
		}
		out = append(out, GoroutineSummary{
			ID:       th.ID,
			Function: th.Name,
			State:    state,
		})
	}
	return out, nil
}

// StackTrace queries DAP `stackTrace` for threadID.
func (c *Client) StackTrace(ctx context.Context, threadID int64) ([]StackFrame, error) {
	if !c.Status().Attached {
		return nil, errors.New("dap: not attached")
	}
	body, err := c.request(ctx, "stackTrace", map[string]any{
		"threadId": threadID,
		"levels":   20,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		StackFrames []struct {
			ID     int64  `json:"id"`
			Name   string `json:"name"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
			Source *struct {
				Path string `json:"path"`
			} `json:"source"`
		} `json:"stackFrames"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	out := make([]StackFrame, 0, len(resp.StackFrames))
	for _, sf := range resp.StackFrames {
		p := ""
		if sf.Source != nil {
			p = sf.Source.Path
		}
		out = append(out, StackFrame{
			ID:     sf.ID,
			Name:   sf.Name,
			Path:   p,
			Line:   sf.Line,
			Column: sf.Column,
		})
	}
	return out, nil
}

// Locals queries DAP `scopes` + `variables` for frameID.
func (c *Client) Locals(ctx context.Context, frameID int64) ([]Variable, error) {
	if !c.Status().Attached {
		return nil, errors.New("dap: not attached")
	}
	scopesBody, err := c.request(ctx, "scopes", map[string]any{"frameId": frameID})
	if err != nil {
		return nil, err
	}
	var scopesResp struct {
		Scopes []struct {
			Name               string `json:"name"`
			VariablesReference int64  `json:"variablesReference"`
		} `json:"scopes"`
	}
	if err := json.Unmarshal(scopesBody, &scopesResp); err != nil {
		return nil, err
	}
	var vars []Variable
	for _, sc := range scopesResp.Scopes {
		if sc.VariablesReference == 0 {
			continue
		}
		vBody, vErr := c.request(ctx, "variables", map[string]any{
			"variablesReference": sc.VariablesReference,
		})
		if vErr != nil {
			continue
		}
		var vResp struct {
			Variables []Variable `json:"variables"`
		}
		if json.Unmarshal(vBody, &vResp) == nil {
			vars = append(vars, vResp.Variables...)
		}
	}
	return vars, nil
}

// ChildVariables queries DAP `variables` for an expandable parent variable reference.
func (c *Client) ChildVariables(ctx context.Context, variablesReference int64) ([]Variable, error) {
	if !c.Status().Attached {
		return nil, errors.New("dap: not attached")
	}
	if variablesReference <= 0 {
		return []Variable{}, nil
	}
	vBody, err := c.request(ctx, "variables", map[string]any{
		"variablesReference": variablesReference,
	})
	if err != nil {
		return nil, err
	}
	var vResp struct {
		Variables []Variable `json:"variables"`
	}
	if err := json.Unmarshal(vBody, &vResp); err != nil {
		return nil, err
	}
	if vResp.Variables == nil {
		return []Variable{}, nil
	}
	return vResp.Variables, nil
}

// Evaluate evaluates a watch/hover expression in frameID.
func (c *Client) Evaluate(ctx context.Context, frameID int64, expr string) (Variable, error) {
	if !c.Status().Attached {
		return Variable{}, errors.New("dap: not attached")
	}
	body, err := c.request(ctx, "evaluate", map[string]any{
		"expression": expr,
		"frameId":    frameID,
		"context":    "watch",
	})
	if err != nil {
		return Variable{}, err
	}
	var resp struct {
		Result             string `json:"result"`
		Type               string `json:"type"`
		VariablesReference int64  `json:"variablesReference"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return Variable{}, err
	}
	return Variable{
		Name:               expr,
		Value:              resp.Result,
		Type:               resp.Type,
		VariablesReference: resp.VariablesReference,
	}, nil
}

// Step issues one of `continue`, `next`, `stepIn`, `stepOut`, or `pause`.
func (c *Client) Step(ctx context.Context, action string, threadID int64) error {
	if !c.Status().Attached {
		return errors.New("dap: not attached")
	}
	if threadID <= 0 {
		threadID = c.Status().StoppedThreadID
	}
	if threadID <= 0 {
		threadID = 1
	}
	switch action {
	case "continue", "next", "stepIn", "stepOut", "pause":
		if _, err := c.request(ctx, action, map[string]any{"threadId": threadID}); err != nil {
			return err
		}
		if action != "pause" {
			c.mu.Lock()
			c.status = "running"
			c.mu.Unlock()
		}
		return nil
	default:
		return fmt.Errorf("dap: unsupported step action %q", action)
	}
}

// Stop sends `disconnect` and terminates the supervised DAP adapter cleanly.
func (c *Client) Stop(ctx context.Context) error {
	c.mu.Lock()
	cmd := c.cmd
	stdin := c.stdin
	doneCh := c.doneCh
	c.cmd = nil
	c.stdin = nil
	c.attached = false
	if c.status == "running" || c.status == "stopped" {
		c.status = "terminated"
	}
	c.mu.Unlock()

	if stdin != nil {
		seq := c.nextSeq.Add(1)
		c.writeMu.Lock()
		_ = WriteFrame(stdin, map[string]any{
			"seq":       seq,
			"type":      "request",
			"command":   "disconnect",
			"arguments": map[string]any{"terminateDebuggee": true},
		})
		c.writeMu.Unlock()
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil && doneCh != nil {
		select {
		case <-doneCh:
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-doneCh
		}
	}
	return nil
}

func (c *Client) failNotInstalled(spec LaunchSpec) (SessionStatus, error) {
	c.mu.Lock()
	c.attached = false
	switch spec.Adapter {
	case AdapterJava:
		c.status = "java_dap_not_installed"
		c.lastErr = fmt.Sprintf("Java debug adapter %q not found on PATH or in ~/.mach/tools", spec.Binary)
	case AdapterDart:
		c.status = "dart_not_installed"
		c.lastErr = fmt.Sprintf("Dart debug adapter %q not found on PATH", spec.Binary)
	default:
		c.status = "delve_not_installed"
		c.lastErr = fmt.Sprintf("debugger binary %q not found in PATH or GOPATH/bin", spec.Binary)
	}
	c.mu.Unlock()
	return c.Status(), nil
}

func (c *Client) failErr(err error) (SessionStatus, error) {
	c.mu.Lock()
	c.attached = false
	c.status = "error"
	c.lastErr = err.Error()
	c.mu.Unlock()
	return c.Status(), err
}

func (c *Client) request(ctx context.Context, command string, args any) (json.RawMessage, error) {
	seq := c.nextSeq.Add(1)
	ch := make(chan dapMessage, 1)

	c.mu.Lock()
	stdin := c.stdin
	if stdin == nil {
		c.mu.Unlock()
		return nil, errors.New("dap: transport closed")
	}
	c.pending[seq] = ch
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.pending, seq)
		c.mu.Unlock()
	}()

	req := map[string]any{
		"seq":     seq,
		"type":    "request",
		"command": command,
	}
	if args != nil {
		req["arguments"] = args
	}

	c.writeMu.Lock()
	writeErr := WriteFrame(stdin, req)
	c.writeMu.Unlock()
	if writeErr != nil {
		return nil, writeErr
	}

	select {
	case msg, ok := <-ch:
		if !ok {
			return nil, errors.New("dap: adapter exited before replying")
		}
		if !msg.Success {
			return nil, fmt.Errorf("dap %s failed: %s", command, msg.Message)
		}
		return msg.Body, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *Client) readLoop(stdout io.Reader, cmd *exec.Cmd, doneCh chan struct{}) {
	defer close(doneCh)
	reader := bufio.NewReader(stdout)
	for {
		raw, err := ReadFrame(reader)
		if err != nil {
			break
		}
		var msg dapMessage
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "response":
			c.mu.RLock()
			ch := c.pending[msg.RequestSeq]
			c.mu.RUnlock()
			if ch != nil {
				select {
				case ch <- msg:
				default:
				}
			}
		case "event":
			c.handleEvent(msg)
		}
	}

	_ = cmd.Wait()
	c.mu.Lock()
	for seq, ch := range c.pending {
		close(ch)
		delete(c.pending, seq)
	}
	c.attached = false
	if c.status == "running" || c.status == "stopped" {
		c.status = "terminated"
	}
	c.mu.Unlock()
}

func (c *Client) handleEvent(msg dapMessage) {
	switch msg.Event {
	case "stopped":
		var b struct {
			Reason   string `json:"reason"`
			ThreadID int64  `json:"threadId"`
		}
		if json.Unmarshal(msg.Body, &b) == nil {
			c.mu.Lock()
			c.status = "stopped"
			c.stoppedThreadID = b.ThreadID
			c.stopReason = b.Reason
			c.mu.Unlock()
			select {
			case c.stoppedCh <- b.ThreadID:
			default:
			}
		}
	case "output":
		var b struct {
			Output string `json:"output"`
		}
		if json.Unmarshal(msg.Body, &b) == nil && b.Output != "" {
			c.mu.Lock()
			if len(c.outputLines) < 500 {
				c.outputLines = append(c.outputLines, strings.TrimRight(b.Output, "\r\n"))
			}
			c.mu.Unlock()
		}
	case "terminated", "exited":
		c.mu.Lock()
		c.status = "terminated"
		c.attached = false
		c.mu.Unlock()
	}
}

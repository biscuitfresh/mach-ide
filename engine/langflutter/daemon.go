package langflutter

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mach.dev/engine/protocol"
)

// Device describes one target device reported by `flutter daemon` (`device.added`).
type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform,omitempty"`
	Category string `json:"category,omitempty"`
	Emulator bool   `json:"emulator,omitempty"`
}

// DaemonSpec configures a supervised `flutter daemon` subprocess.
type DaemonSpec struct {
	Binary     string   `json:"binary"`
	Args       []string `json:"args,omitempty"`
	Env        []string `json:"env,omitempty"`
	WorkingDir string   `json:"workingDir,omitempty"`
}

// DaemonStatus summarizes the live state of Mach's `flutter daemon` supervisor.
type DaemonStatus struct {
	Attached       bool     `json:"attached"`
	DaemonVersion  string   `json:"daemonVersion,omitempty"`
	ActiveAppID    string   `json:"activeAppId,omitempty"`
	ActiveDeviceID string   `json:"activeDeviceId,omitempty"`
	VMServiceURI   string   `json:"vmServiceUri,omitempty"`
	Devices        []Device `json:"devices"`
	LastError      string   `json:"lastError,omitempty"`
}

type daemonEnvelope struct {
	ID     int64           `json:"id,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
	Event  string          `json:"event,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

// DaemonSupervisor manages a child `flutter daemon` process speaking Flutter's
// JSON-array-per-line protocol (`[{"id":1,"method":"..."}]`).
type DaemonSupervisor struct {
	mu             sync.RWMutex
	attached       bool
	daemonVersion  string
	activeAppID    string
	activeDeviceID string
	vmServiceURI   string
	devices        map[string]Device
	lastErr        string

	cmd     *exec.Cmd
	stdin   io.WriteCloser
	writeMu sync.Mutex
	nextID  atomic.Int64
	pending map[int64]chan daemonEnvelope
	doneCh  chan struct{}
}

// NewDaemonSupervisor creates an idle Flutter daemon supervisor.
func NewDaemonSupervisor() *DaemonSupervisor {
	return &DaemonSupervisor{
		devices: make(map[string]Device),
		pending: make(map[int64]chan daemonEnvelope),
	}
}

// Status returns the honest current runtime attachment & device matrix.
func (d *DaemonSupervisor) Status() DaemonStatus {
	d.mu.RLock()
	defer d.mu.RUnlock()
	devs := make([]Device, 0, len(d.devices))
	for _, dev := range d.devices {
		devs = append(devs, dev)
	}
	return DaemonStatus{
		Attached:       d.attached,
		DaemonVersion:  d.daemonVersion,
		ActiveAppID:    d.activeAppID,
		ActiveDeviceID: d.activeDeviceID,
		VMServiceURI:   d.vmServiceURI,
		Devices:        devs,
		LastError:      d.lastErr,
	}
}

// Start spawns `flutter daemon`, queries `daemon.version`, and enables device polling.
func (d *DaemonSupervisor) Start(ctx context.Context, spec DaemonSpec) (DaemonStatus, error) {
	_ = d.Stop(context.Background())

	if strings.TrimSpace(spec.Binary) == "" {
		d.setErr("flutter binary not found")
		return d.Status(), errors.New("langflutter: flutter binary not found")
	}
	binPath, err := exec.LookPath(spec.Binary)
	if err != nil {
		d.setErr(fmt.Sprintf("flutter binary %q not found: %v", spec.Binary, err))
		return d.Status(), err
	}

	args := spec.Args
	if len(args) == 0 {
		args = []string{"daemon"}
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
		d.setErr(err.Error())
		return d.Status(), err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		d.setErr(err.Error())
		return d.Status(), err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		d.setErr(err.Error())
		return d.Status(), err
	}

	doneCh := make(chan struct{})
	d.mu.Lock()
	d.cmd = cmd
	d.stdin = stdin
	d.doneCh = doneCh
	d.attached = true
	d.lastErr = ""
	d.devices = make(map[string]Device)
	d.activeAppID = ""
	d.vmServiceURI = ""
	d.mu.Unlock()

	go d.readLoop(stdout, cmd, doneCh)

	var ver string
	if err := d.call(ctx, "daemon.version", nil, &ver); err != nil {
		_ = d.Stop(context.Background())
		d.setErr(err.Error())
		return d.Status(), err
	}
	d.mu.Lock()
	d.daemonVersion = ver
	d.mu.Unlock()

	_ = d.call(ctx, "device.enable", nil, nil)
	return d.Status(), nil
}

// LaunchApp starts a Flutter app session on deviceID through the attached daemon.
func (d *DaemonSupervisor) LaunchApp(ctx context.Context, deviceID, workingDir, target string) (DaemonStatus, error) {
	if !d.Status().Attached {
		return d.Status(), errors.New("langflutter: flutter daemon not attached")
	}
	params := map[string]any{
		"deviceId":  deviceID,
		"directory": workingDir,
	}
	if target != "" {
		params["target"] = target
	}
	var res struct {
		AppID        string `json:"appId"`
		VMServiceURI string `json:"wsUri"`
	}
	if err := d.call(ctx, "app.start", params, &res); err != nil {
		return d.Status(), err
	}
	d.mu.Lock()
	if res.AppID != "" {
		d.activeAppID = res.AppID
	}
	d.activeDeviceID = deviceID
	if res.VMServiceURI != "" {
		d.vmServiceURI = res.VMServiceURI
	}
	d.mu.Unlock()
	return d.Status(), nil
}

// HotReload dispatches a Stateful Hot Reload (`fullRestart=false`) or Hot Restart
// (`fullRestart=true`) via `app.restart` and returns exact measured latency.
func (d *DaemonSupervisor) HotReload(ctx context.Context, fullRestart bool) HotReloadReport {
	mode := "hot_reload"
	if fullRestart {
		mode = "hot_restart"
	}
	st := d.Status()
	if !st.Attached || st.ActiveAppID == "" {
		return HotReloadReport{
			Mode:           mode,
			Status:         "no_active_flutter_daemon_session",
			DaemonAttached: false,
		}
	}

	start := time.Now()
	var res struct {
		Code             int    `json:"code"`
		Message          string `json:"message"`
		ReloadedLibs     int    `json:"reloadedLibs"`
		ReassembledCount int    `json:"reassembledWidgets"`
	}
	err := d.call(ctx, "app.restart", map[string]any{
		"appId":       st.ActiveAppID,
		"fullRestart": fullRestart,
		"pause":       false,
		"reason":      "save",
	}, &res)
	elapsedMs := time.Since(start).Milliseconds()
	if err != nil {
		return HotReloadReport{
			Mode:           mode,
			Status:         "error: " + err.Error(),
			ElapsedMillis:  elapsedMs,
			DaemonAttached: true,
		}
	}
	status := "ok"
	if res.Code != 0 {
		status = fmt.Sprintf("code_%d: %s", res.Code, res.Message)
	}
	return HotReloadReport{
		Mode:           mode,
		Status:         status,
		ReloadedLibs:   res.ReloadedLibs,
		Reassembled:    res.ReassembledCount,
		ElapsedMillis:  elapsedMs,
		DaemonAttached: true,
	}
}

// Stop sends `daemon.shutdown` and waits cleanly for the child process to exit.
func (d *DaemonSupervisor) Stop(ctx context.Context) error {
	d.mu.Lock()
	cmd := d.cmd
	stdin := d.stdin
	doneCh := d.doneCh
	d.cmd = nil
	d.stdin = nil
	d.attached = false
	d.activeAppID = ""
	d.vmServiceURI = ""
	d.mu.Unlock()

	if stdin != nil {
		d.writeMu.Lock()
		_, _ = io.WriteString(stdin, `[{"id":999999,"method":"daemon.shutdown"}]`+"\n")
		d.writeMu.Unlock()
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

func (d *DaemonSupervisor) setErr(msg string) {
	d.mu.Lock()
	d.lastErr = msg
	d.attached = false
	d.mu.Unlock()
}

func (d *DaemonSupervisor) call(ctx context.Context, method string, params any, dst any) error {
	id := d.nextID.Add(1)
	ch := make(chan daemonEnvelope, 1)

	d.mu.Lock()
	stdin := d.stdin
	if stdin == nil {
		d.mu.Unlock()
		return errors.New("langflutter: daemon transport closed")
	}
	d.pending[id] = ch
	d.mu.Unlock()

	defer func() {
		d.mu.Lock()
		delete(d.pending, id)
		d.mu.Unlock()
	}()

	reqObj := map[string]any{"id": id, "method": method}
	if params != nil {
		reqObj["params"] = params
	}
	frame, err := json.Marshal([]any{reqObj})
	if err != nil {
		return err
	}
	if len(frame) > protocol.MaxFrameBytes {
		return protocol.ErrFrameTooLarge
	}

	d.writeMu.Lock()
	_, writeErr := stdin.Write(append(frame, '\n'))
	d.writeMu.Unlock()
	if writeErr != nil {
		return writeErr
	}

	select {
	case env, ok := <-ch:
		if !ok {
			return errors.New("langflutter: daemon exited before replying")
		}
		if len(env.Error) > 0 && string(env.Error) != "null" {
			return fmt.Errorf("flutter daemon %s error: %s", method, string(env.Error))
		}
		if dst != nil && len(env.Result) > 0 && string(env.Result) != "null" {
			return json.Unmarshal(env.Result, dst)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *DaemonSupervisor) readLoop(stdout io.Reader, cmd *exec.Cmd, doneCh chan struct{}) {
	defer close(doneCh)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), protocol.MaxFrameBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "[") {
			continue
		}
		var msgs []daemonEnvelope
		if json.Unmarshal([]byte(line), &msgs) != nil {
			continue
		}
		for _, env := range msgs {
			if env.ID != 0 {
				d.mu.RLock()
				ch := d.pending[env.ID]
				d.mu.RUnlock()
				if ch != nil {
					select {
					case ch <- env:
					default:
					}
				}
				continue
			}
			if env.Event != "" {
				d.handleEvent(env)
			}
		}
	}

	_ = cmd.Wait()
	d.mu.Lock()
	for id, ch := range d.pending {
		close(ch)
		delete(d.pending, id)
	}
	d.attached = false
	d.mu.Unlock()
}

func (d *DaemonSupervisor) handleEvent(env daemonEnvelope) {
	switch env.Event {
	case "device.added":
		var dev Device
		if json.Unmarshal(env.Params, &dev) == nil && dev.ID != "" {
			d.mu.Lock()
			d.devices[dev.ID] = dev
			d.mu.Unlock()
		}
	case "device.removed":
		var dev Device
		if json.Unmarshal(env.Params, &dev) == nil && dev.ID != "" {
			d.mu.Lock()
			delete(d.devices, dev.ID)
			d.mu.Unlock()
		}
	case "app.start":
		var p struct {
			AppID    string `json:"appId"`
			DeviceID string `json:"deviceId"`
		}
		if json.Unmarshal(env.Params, &p) == nil && p.AppID != "" {
			d.mu.Lock()
			d.activeAppID = p.AppID
			if p.DeviceID != "" {
				d.activeDeviceID = p.DeviceID
			}
			d.mu.Unlock()
		}
	case "app.debugPort":
		var p struct {
			AppID string `json:"appId"`
			WsURI string `json:"wsUri"`
		}
		if json.Unmarshal(env.Params, &p) == nil && p.WsURI != "" {
			d.mu.Lock()
			d.vmServiceURI = p.WsURI
			if p.AppID != "" {
				d.activeAppID = p.AppID
			}
			d.mu.Unlock()
		}
	case "app.stop":
		d.mu.Lock()
		d.activeAppID = ""
		d.vmServiceURI = ""
		d.mu.Unlock()
	}
}

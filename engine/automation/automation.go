// Package automation implements Mach's L6 Headless & Daemon transports:
//   - AuthorizedWorkspace: independent read/write root capability enforcement
//   - DaemonServer: local Unix-socket / loopback JSON-RPC 2.0 server (`mach-cli serve`)
//   - MCPServer: stdio Model Context Protocol server (`mach-cli mcp`)
//
// Layer: L6 (depends only on L0-L5).
package automation

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"mach.dev/engine/protocol"
	"mach.dev/engine/session"
)

var (
	ErrMissingRoots = errors.New("automation: both --automation-read-root and --automation-write-root are required")
	ErrForbidden    = errors.New("automation: path outside authorized workspace root")
	ErrUnauthorized = errors.New("automation: invalid or missing bearer token")
)

// AuthorizedWorkspace enforces PhotoCraft's capability model (`AGENTS.md` Rule #18):
// automation and MCP entry points fail closed when read/write roots are absent or
// when a requested path escapes the granted root (including via `..` or symlinks).
type AuthorizedWorkspace struct {
	readRoot  string
	writeRoot string
}

func NewAuthorizedWorkspace(readRoot, writeRoot string) (*AuthorizedWorkspace, error) {
	if strings.TrimSpace(readRoot) == "" || strings.TrimSpace(writeRoot) == "" {
		return nil, ErrMissingRoots
	}
	rAbs, err := resolveCanonicalRoot(readRoot)
	if err != nil {
		return nil, fmt.Errorf("automation read root: %w", err)
	}
	wAbs, err := resolveCanonicalRoot(writeRoot)
	if err != nil {
		return nil, fmt.Errorf("automation write root: %w", err)
	}
	return &AuthorizedWorkspace{readRoot: rAbs, writeRoot: wAbs}, nil
}

func resolveCanonicalRoot(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("root must be an existing directory")
	}
	return real, nil
}

func (a *AuthorizedWorkspace) CheckRead(target string) (string, error) {
	return checkBeneath(a.readRoot, target)
}

func (a *AuthorizedWorkspace) CheckWrite(target string) (string, error) {
	return checkBeneath(a.writeRoot, target)
}

func checkBeneath(root, target string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", ErrForbidden
	}
	candidate := target
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(root, candidate)
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", ErrForbidden
	}
	// Resolve symlinks on longest existing ancestor so symlink escapes fail closed.
	resolved, err := evalExistingAncestor(abs)
	if err != nil {
		return "", ErrForbidden
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return "", ErrForbidden
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %s", ErrForbidden, target)
	}
	return resolved, nil
}

func evalExistingAncestor(absPath string) (string, error) {
	cur := absPath
	var tail []string
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return filepath.Clean(real), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// DaemonServer serves Mach's Engine Session over a local Unix domain socket
// (or loopback TCP socket) with constant-time bearer token authentication.
type DaemonServer struct {
	Session *session.Session
	Token   string
	AuthWS  *AuthorizedWorkspace // optional capability restriction
}

// HandleRequest processes a single JSON-RPC 2.0 request against DaemonServer.
func (d *DaemonServer) HandleRequest(req protocol.Request) protocol.Response {
	if req.JSONRPC != protocol.JSONRPCVersion {
		return protocol.NewError(req.ID, protocol.CodeInvalidRequest, "jsonrpc must be '2.0'")
	}
	if d.Token != "" {
		if subtle.ConstantTimeCompare([]byte(req.Token), []byte(d.Token)) != 1 {
			return protocol.NewError(req.ID, protocol.CodeUnauthorized, ErrUnauthorized.Error())
		}
	}

	switch req.Method {
	case "command.list":
		return protocol.NewResult(req.ID, d.Session.Registry().List())
	case "command.run":
		var call struct {
			ID     string          `json:"id"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil || call.ID == "" {
			return protocol.NewError(req.ID, protocol.CodeInvalidParams, "expected {id, params}")
		}
		if err := d.authorizeCommandPaths(call.ID, call.Params); err != nil {
			return protocol.NewError(req.ID, protocol.CodeForbiddenPath, err.Error())
		}
		out, err := d.Session.Dispatch(call.ID, call.Params)
		if err != nil {
			return protocol.NewError(req.ID, protocol.CodeInvalidParams, err.Error())
		}
		return protocol.NewResult(req.ID, out)
	default:
		// Direct shorthand: allow invoking registered command IDs directly as method names.
		if _, ok := d.Session.Registry().Find(req.Method); ok {
			if err := d.authorizeCommandPaths(req.Method, req.Params); err != nil {
				return protocol.NewError(req.ID, protocol.CodeForbiddenPath, err.Error())
			}
			out, err := d.Session.Dispatch(req.Method, req.Params)
			if err != nil {
				return protocol.NewError(req.ID, protocol.CodeInvalidParams, err.Error())
			}
			return protocol.NewResult(req.ID, out)
		}
		return protocol.NewError(req.ID, protocol.CodeMethodNotFound, fmt.Sprintf("unknown method %q", req.Method))
	}
}

func (d *DaemonServer) authorizeCommandPaths(cmdID string, raw json.RawMessage) error {
	if d.AuthWS == nil {
		return nil
	}
	var fields struct {
		RootDir string `json:"rootDir"`
		Path    string `json:"path"`
		DocID   string `json:"docId"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &fields)
	}
	switch cmdID {
	case "workspace.open", "workspace.inspect":
		if fields.RootDir != "" {
			if _, err := d.AuthWS.CheckRead(fields.RootDir); err != nil {
				return err
			}
		}
	case "workspace.recoverUnsaved":
		if fields.DocID != "" {
			if _, err := d.AuthWS.CheckRead(fields.DocID); err != nil {
				return err
			}
		}
	case "doc.open", "vcs.localHistory", "vcs.localHistoryDiff", "go.discoverTargets", "plugin.install", "tools.dbSchema", "tools.runHttp":
		if fields.Path != "" {
			if _, err := d.AuthWS.CheckRead(fields.Path); err != nil {
				return err
			}
		}
	case "vcs.threeWayMerge":
		if fields.Path != "" {
			if _, err := d.AuthWS.CheckWrite(fields.Path); err != nil {
				return err
			}
		}
	case "doc.save":
		if _, err := d.AuthWS.CheckWrite(fields.DocID); err != nil {
			return err
		}
	case "vcs.restoreHistory":
		if _, err := d.AuthWS.CheckWrite(fields.Path); err != nil {
			return err
		}
	}
	return nil
}

// ServeConn handles newline-delimited JSON-RPC 2.0 frames over conn until EOF.
func (d *DaemonServer) ServeConn(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		frame, err := protocol.ReadLineFrame(reader)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				_ = protocol.WriteLineFrame(conn, protocol.NewError(nil, protocol.CodeParseError, err.Error()))
			}
			return
		}
		var req protocol.Request
		if err := json.Unmarshal(frame, &req); err != nil {
			_ = protocol.WriteLineFrame(conn, protocol.NewError(nil, protocol.CodeParseError, "malformed JSON"))
			continue
		}
		resp := d.HandleRequest(req)
		if len(req.ID) > 0 {
			_ = protocol.WriteLineFrame(conn, resp)
		}
	}
}

// ServeUnix creates a 0600 Unix domain socket at socketPath and serves requests
// until listener.Close() is called.
func (d *DaemonServer) ServeUnix(socketPath string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(socketPath), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(socketPath)
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(socketPath, 0o600)
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go d.ServeConn(conn)
		}
	}()
	return ln, nil
}

// ServeMCPStdio runs Mach's MCP JSON-RPC server over r/w, enforcing AuthorizedWorkspace.
func ServeMCPStdio(s *session.Session, auth *AuthorizedWorkspace, r io.Reader, w io.Writer) error {
	if auth == nil {
		return ErrMissingRoots
	}
	daemon := &DaemonServer{Session: s, AuthWS: auth}
	reader := bufio.NewReader(r)
	for {
		frame, err := protocol.ReadLineFrame(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var req protocol.Request
		if err := json.Unmarshal(frame, &req); err != nil {
			_ = protocol.WriteLineFrame(w, protocol.NewError(nil, protocol.CodeParseError, "malformed JSON"))
			continue
		}
		var resp protocol.Response
		switch req.Method {
		case "initialize":
			resp = protocol.NewResult(req.ID, map[string]any{
				"protocolVersion": "2025-06-18",
				"serverInfo":      map[string]string{"name": "mach-mcp", "version": "0.1.0-alpha"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			})
		case "tools/list":
			specs := s.Registry().List()
			tools := make([]map[string]any, 0, len(specs))
			for _, sp := range specs {
				tools = append(tools, map[string]any{
					"name":        strings.ReplaceAll(sp.ID, ".", "_"),
					"commandId":   sp.ID,
					"description": sp.Summary,
				})
			}
			resp = protocol.NewResult(req.ID, map[string]any{"tools": tools})
		case "tools/call":
			var call struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &call); err != nil {
				resp = protocol.NewError(req.ID, protocol.CodeInvalidParams, err.Error())
				break
			}
			cmdID := resolveMCPToolCommand(s, call.Name)
			subReq := protocol.Request{
				JSONRPC: protocol.JSONRPCVersion,
				ID:      req.ID,
				Method:  "command.run",
				Params:  mustMarshal(map[string]any{"id": cmdID, "params": call.Arguments}),
			}
			resp = daemon.HandleRequest(subReq)
		default:
			resp = daemon.HandleRequest(req)
		}
		if len(req.ID) > 0 {
			if err := protocol.WriteLineFrame(w, resp); err != nil {
				return err
			}
		}
	}
}

func resolveMCPToolCommand(s *session.Session, toolName string) string {
	for _, sp := range s.Registry().List() {
		if strings.ReplaceAll(sp.ID, ".", "_") == toolName || sp.ID == toolName {
			return sp.ID
		}
	}
	return toolName
}

func mustMarshal(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

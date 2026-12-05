package automation_test

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"mach.dev/engine/automation"
	"mach.dev/engine/protocol"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestAuthorizedWorkspaceRejectsMissingRootsAndEscapes(t *testing.T) {
	if _, err := automation.NewAuthorizedWorkspace("", ""); err == nil {
		t.Fatalf("expected error when roots are missing")
	}

	tmp := t.TempDir()
	readDir := filepath.Join(tmp, "read")
	writeDir := filepath.Join(tmp, "write")
	secretDir := filepath.Join(tmp, "secret")
	for _, d := range []string{readDir, writeDir, secretDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	auth, err := automation.NewAuthorizedWorkspace(readDir, writeDir)
	if err != nil {
		t.Fatalf("NewAuthorizedWorkspace: %v", err)
	}
	if _, err := auth.CheckRead(filepath.Join(readDir, "..", "secret", "keys.txt")); err == nil {
		t.Fatalf("expected path traversal outside readRoot to fail closed")
	}
	if _, err := auth.CheckWrite(filepath.Join(readDir, "file.go")); err == nil {
		t.Fatalf("expected write to read-only root to fail closed")
	}
	if _, err := auth.CheckWrite(filepath.Join(writeDir, "sub", "ok.go")); err != nil {
		t.Fatalf("valid write beneath writeRoot failed: %v", err)
	}
}

func TestUnixSocketDaemonRoundTripAndBearerToken(t *testing.T) {
	var tmp string
	if runtime.GOOS != "windows" {
		// Keep Unix socket path short (< 104 bytes) to satisfy macOS sockaddr_un.sun_path limit.
		var err error
		tmp, err = os.MkdirTemp("/tmp", "machd-*")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	} else {
		tmp = t.TempDir()
	}
	sock := filepath.Join(tmp, "machd.sock")
	srv := &automation.DaemonServer{
		Session: session.New(vfs.NewOSFS("")),
		Token:   "secret-token-123",
	}
	ln, err := srv.ServeUnix(sock)
	if err != nil {
		t.Fatalf("ServeUnix: %v", err)
	}
	defer ln.Close()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("Dial unix: %v", err)
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)

	// 1. Unauthenticated call must fail closed.
	_ = protocol.WriteLineFrame(conn, protocol.Request{
		JSONRPC: protocol.JSONRPCVersion,
		ID:      json.RawMessage(`1`),
		Method:  "session.ping",
	})
	raw1, err := protocol.ReadLineFrame(reader)
	if err != nil {
		t.Fatalf("ReadLineFrame 1: %v", err)
	}
	var resp1 protocol.Response
	_ = json.Unmarshal(raw1, &resp1)
	if resp1.Error == nil || resp1.Error.Code != protocol.CodeUnauthorized {
		t.Fatalf("expected unauthorized error, got %+v", resp1)
	}

	// 2. Authenticated call succeeds over Unix domain socket.
	_ = protocol.WriteLineFrame(conn, protocol.Request{
		JSONRPC: protocol.JSONRPCVersion,
		ID:      json.RawMessage(`2`),
		Method:  "session.ping",
		Token:   "secret-token-123",
	})
	raw2, err := protocol.ReadLineFrame(reader)
	if err != nil {
		t.Fatalf("ReadLineFrame 2: %v", err)
	}
	var resp2 protocol.Response
	_ = json.Unmarshal(raw2, &resp2)
	if resp2.Error != nil {
		t.Fatalf("unexpected RPC error: %+v", resp2.Error)
	}
}

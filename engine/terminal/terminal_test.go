package terminal_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/terminal"
)

func TestM9StripANSIAndResolveGoAndDartStackLinks(t *testing.T) {
	raw := "\x1b[31mFAIL:\x1b[0m panic at engine/session/session.go:42:7 and package:demo_app/src/main_view.dart:19:3"
	clean := terminal.StripANSI(raw)
	if strings.Contains(clean, "\x1b") {
		t.Fatalf("expected ANSI sequences stripped, got %q", clean)
	}
	links := terminal.ExtractStackLinks(clean)
	if len(links) != 2 {
		t.Fatalf("expected 2 stack links, got %+v", links)
	}
	if links[0].Path != "engine/session/session.go" || links[0].Line != 42 || links[0].Col != 7 {
		t.Fatalf("unexpected Go link: %+v", links[0])
	}
	if links[1].Path != "package:demo_app/src/main_view.dart" || links[1].Line != 19 || links[1].Col != 3 {
		t.Fatalf("unexpected Dart link: %+v", links[1])
	}

	root := t.TempDir()
	goPath := filepath.Join(root, "engine", "session", "session.go")
	dartPath := filepath.Join(root, "apps", "demo_app", "lib", "src", "main_view.dart")
	_ = os.MkdirAll(filepath.Dir(goPath), 0o755)
	_ = os.MkdirAll(filepath.Dir(dartPath), 0o755)
	_ = os.WriteFile(goPath, []byte("package session\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "apps", "demo_app", "pubspec.yaml"), []byte("name: demo_app\n"), 0o644)
	_ = os.WriteFile(dartPath, []byte("class MainView {}\n"), 0o644)

	resGo, lnGo, colGo, okGo := terminal.ResolveStackLink(root, links[0].Path, links[0].Line, links[0].Col)
	if !okGo || resGo != goPath || lnGo != 42 || colGo != 7 {
		t.Fatalf("Go link resolution failed: path=%q ln=%d col=%d ok=%v", resGo, lnGo, colGo, okGo)
	}
	resDart, lnDart, colDart, okDart := terminal.ResolveStackLink(root, links[1].Path, links[1].Line, links[1].Col)
	if !okDart || resDart != dartPath || lnDart != 19 || colDart != 3 {
		t.Fatalf("Dart package: link resolution failed: path=%q ln=%d col=%d ok=%v", resDart, lnDart, colDart, okDart)
	}
}

func TestM9InteractiveTerminalSessionReadWriteResizeClose(t *testing.T) {
	mgr := terminal.NewManager()
	defer mgr.CloseAll()

	info, err := mgr.Open(terminal.SessionSpec{
		WorkingDir: t.TempDir(),
		Cols:       100,
		Rows:       24,
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if !info.Running || info.SessionID == "" || info.Cols != 100 || info.Rows != 24 {
		t.Fatalf("unexpected session info: %+v", info)
	}

	resized, err := mgr.Resize(info.SessionID, 132, 40)
	if err != nil || resized.Cols != 132 || resized.Rows != 40 {
		t.Fatalf("Resize failed: %+v err=%v", resized, err)
	}

	cmd := "printf '\\033[32mOK\\033[0m engine/main.go:12:4\\npackage:mach_desktop/main.dart:8:2\\n'\n"
	if runtime.GOOS == "windows" {
		// PowerShell inside Windows ConPTY expects CR for Enter and Write-Output instead of POSIX printf.
		cmd = "Write-Output 'engine/main.go:12:4'; Write-Output 'package:mach_desktop/main.dart:8:2'\r\n"
	}
	if err := mgr.Write(info.SessionID, cmd); err != nil {
		t.Fatalf("Write failed: %v", err)
	}

	var sawGo, sawDart bool
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		res, err := mgr.Read(info.SessionID, 0)
		if err != nil {
			t.Fatalf("Read failed: %v", err)
		}
		for _, ln := range res.Lines {
			for _, link := range ln.StackLinks {
				if link.Path == "engine/main.go" && link.Line == 12 {
					sawGo = true
				}
				if link.Path == "package:mach_desktop/main.dart" && link.Line == 8 {
					sawDart = true
				}
			}
		}
		if sawGo && sawDart {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !sawGo || !sawDart {
		t.Fatalf("expected both Go and Dart stack links in terminal output (go=%v dart=%v)", sawGo, sawDart)
	}

	if err := mgr.Close(info.SessionID); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
}

func TestInteractiveTerminalIsRealPTYWithRawStream(t *testing.T) {
	mgr := terminal.NewManager()
	defer mgr.CloseAll()

	info, err := mgr.Open(terminal.SessionSpec{
		WorkingDir: t.TempDir(),
		Cols:       100,
		Rows:       30,
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if !info.PTY {
		t.Fatalf("expected real PTY session on %s, got PTY=false", runtime.GOOS)
	}

	probeCmd := "test -t 0 && test -t 1 && echo MACH_REAL_TTY_OK\n"
	if runtime.GOOS == "windows" {
		probeCmd = "if (![Console]::IsOutputRedirected) { Write-Output ('MACH_' + 'REAL_TTY_OK') }\r\n"
	}
	if err := mgr.Write(info.SessionID, probeCmd); err != nil {
		t.Fatalf("Write failed: %v", err)
	}

	rawOffset := 0
	var rawAll strings.Builder
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		res, err := mgr.ReadWithRaw(info.SessionID, 0, rawOffset)
		if err != nil {
			t.Fatalf("ReadWithRaw failed: %v", err)
		}
		if res.RawBase64 != "" {
			decoded, dErr := base64.StdEncoding.DecodeString(res.RawBase64)
			if dErr != nil {
				t.Fatalf("invalid rawBase64: %v", dErr)
			}
			rawAll.Write(decoded)
		}
		rawOffset = res.RawOffset
		if strings.Contains(rawAll.String(), "MACH_REAL_TTY_OK") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(rawAll.String(), "MACH_REAL_TTY_OK") {
		t.Fatalf("expected shell stdin/stdout to be a real TTY; raw output was:\n%q", rawAll.String())
	}
}

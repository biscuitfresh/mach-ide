package session_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/polyglot"
	"mach.dev/engine/runengine"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestHelperCompoundProcess(t *testing.T) {
	role := os.Getenv("MACH_M8_HELPER_ROLE")
	if role == "" {
		return
	}
	switch role {
	case "go-backend":
		fmt.Println("backend listening on :8080")
		fmt.Fprintln(os.Stderr, "panic stack: /ws/server/handler.go:42:5")
	case "flutter-app":
		fmt.Println("Flutter app connected to backend")
		fmt.Fprintln(os.Stderr, "package:app/main.dart:18:9: render warning")
	}
	os.Exit(0)
}

func TestM8PolyglotGraphAndGoToImplementationDartToGo(t *testing.T) {
	mem := vfs.NewMemFS()
	root := "/polyws"

	_, _ = mem.WriteFileAtomic(filepath.Join(root, "go.mod"), []byte("module example.com/poly\n\ngo 1.24\n"), "seed")
	_, _ = mem.WriteFileAtomic(filepath.Join(root, "proto", "user.proto"), []byte(`syntax = "proto3";
service UserService {
  rpc GetUser(GetUserReq) returns (GetUserResp);
}
`), "seed")

	goServerPath := filepath.Join(root, "server", "user_server.go")
	_, _ = mem.WriteFileAtomic(goServerPath, []byte(`package server

import "net/http"

type UserSrv struct{}

func (s *UserSrv) GetUser() {}

func registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/users", nil)
}

//export ComputeChecksum
func ComputeChecksum() int { return 7 }

type Cmd struct{ ID string }

var pingCmd = Cmd{ID: "session.ping"}
`), "seed")

	_, _ = mem.WriteFileAtomic(filepath.Join(root, "app", "pubspec.yaml"), []byte("name: poly_app\n"), "seed")
	dartClientPath := filepath.Join(root, "app", "lib", "user_repo.dart")
	_, _ = mem.WriteFileAtomic(dartClientPath, []byte(`class UserRepo {
  Future<void> load(dynamic grpcClient, dynamic rpc, dynamic dylib) async {
    await grpcClient.getUser();
    await rpc.dispatchCommand('session.ping');
    final url = '/api/v1/users';
    final fn = dylib.lookupFunction<void, void>('ComputeChecksum');
  }
}
`), "seed")

	s := session.New(mem)
	defer s.Close()

	openRes, err := s.Dispatch("workspace.open", json.RawMessage(`{"rootDir":"/polyws"}`))
	if err != nil {
		t.Fatalf("workspace.open failed: %v", err)
	}
	openMap := openRes.(map[string]any)
	if edgeCount, _ := openMap["polyglotEdges"].(int); edgeCount < 4 {
		t.Fatalf("expected >=4 polyglot edges on workspace.open, got %v", openMap["polyglotEdges"])
	}

	graphRes, err := s.Dispatch("polyglot.graph", json.RawMessage(`{"refresh":true}`))
	if err != nil {
		t.Fatalf("polyglot.graph failed: %v", err)
	}
	graphMap := graphRes.(map[string]any)
	byKind := graphMap["byKind"].(map[polyglot.BridgeKind]int)
	for _, wantKind := range []polyglot.BridgeKind{
		polyglot.BridgeProtobufRPC,
		polyglot.BridgeJSONRPC,
		polyglot.BridgeOpenAPI,
		polyglot.BridgeDartGoFFI,
	} {
		if byKind[wantKind] == 0 {
			t.Fatalf("expected non-zero edges for %s, got map=%v", wantKind, byKind)
		}
	}

	// Open the Dart client file and verify Go-to-Implementation (`Ctrl+Alt+B`) on the
	// gRPC call line (0-based line 2: `await grpcClient.getUser();`) jumps straight to Go!
	if _, err := s.Dispatch("doc.open", json.RawMessage(fmt.Sprintf(`{"path":%q}`, dartClientPath))); err != nil {
		t.Fatalf("doc.open dart failed: %v", err)
	}

	implRes, err := s.Dispatch("navigate.goToImplementation", json.RawMessage(fmt.Sprintf(`{"docId":%q,"line":2,"col":24}`, dartClientPath)))
	if err != nil {
		t.Fatalf("navigate.goToImplementation failed: %v", err)
	}
	raw, _ := json.Marshal(implRes)
	var decoded struct {
		Source    string `json:"source"`
		Locations []struct {
			Path string `json:"path"`
			Line int    `json:"line"`
		} `json:"locations"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal implRes: %v", err)
	}
	if decoded.Source != "polyglot:protobuf.rpc" {
		t.Fatalf("expected source polyglot:protobuf.rpc, got %q", decoded.Source)
	}
	if len(decoded.Locations) == 0 || filepath.Clean(decoded.Locations[0].Path) != filepath.Clean(goServerPath) {
		t.Fatalf("expected Go handler path %s, got %+v", goServerPath, decoded.Locations)
	}
	// Go `func (s *UserSrv) GetUser()` is 1-based line 7 -> 0-based line 6.
	if decoded.Locations[0].Line != 6 {
		t.Fatalf("expected 0-based Go handler line 6, got %d", decoded.Locations[0].Line)
	}

	// Also verify polyglot.navigate on the JSON-RPC dispatch line (0-based line 3).
	navRes, err := s.Dispatch("polyglot.navigate", json.RawMessage(fmt.Sprintf(`{"docId":%q,"line":3}`, dartClientPath)))
	if err != nil {
		t.Fatalf("polyglot.navigate failed: %v", err)
	}
	navMap := navRes.(map[string]any)
	if cnt, _ := navMap["count"].(int); cnt == 0 {
		t.Fatalf("expected JSON-RPC bridge edge at line 3, got %+v", navMap)
	}
}

func TestM8CompoundMultiplexerCommands(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	defer s.Close()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	payload, _ := json.Marshal(map[string]any{
		"configName": "Full Stack: Go + Flutter",
		"specs": []runengine.ProcessSpec{
			{
				ID:     "go-backend",
				Name:   "Go Backend",
				Kind:   runengine.ConfigGoBinary,
				Binary: exe,
				Args:   []string{"-test.run=^TestHelperCompoundProcess$"},
				Env:    append(os.Environ(), "MACH_M8_HELPER_ROLE=go-backend"),
			},
			{
				ID:     "flutter-app",
				Name:   "Flutter Desktop",
				Kind:   runengine.ConfigFlutterApp,
				Binary: exe,
				Args:   []string{"-test.run=^TestHelperCompoundProcess$"},
				Env:    append(os.Environ(), "MACH_M8_HELPER_ROLE=flutter-app"),
			},
		},
	})

	startRes, err := s.Dispatch("run.startCompound", payload)
	if err != nil {
		t.Fatalf("run.startCompound failed: %v", err)
	}
	st := startRes.(runengine.CompoundRunStatus)
	if len(st.Processes) != 2 {
		t.Fatalf("expected 2 compound processes, got %d", len(st.Processes))
	}

	// Poll run.logs until both processes finish emitting their stdout/stderr lines.
	var sawGo, sawFlutter, sawGoLink, sawDartLink bool
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		logsRes, err := s.Dispatch("run.logs", json.RawMessage(`{"since":0}`))
		if err != nil {
			t.Fatalf("run.logs failed: %v", err)
		}
		lm := logsRes.(map[string]any)
		entries := lm["logs"].([]runengine.LogEntry)
		for _, e := range entries {
			if e.ProcessID == "go-backend" && strings.Contains(e.Line, "backend listening") {
				sawGo = true
			}
			if e.ProcessID == "flutter-app" && strings.Contains(e.Line, "Flutter app connected") {
				sawFlutter = true
			}
			for _, link := range e.StackLinks {
				if strings.HasSuffix(link.Path, "handler.go") && link.Line == 42 {
					sawGoLink = true
				}
				if strings.Contains(link.Path, "main.dart") && link.Line == 18 {
					sawDartLink = true
				}
			}
		}
		if sawGo && sawFlutter && sawGoLink && sawDartLink {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !sawGo || !sawFlutter || !sawGoLink || !sawDartLink {
		t.Fatalf("missing multiplexed output: go=%v flutter=%v goLink=%v dartLink=%v", sawGo, sawFlutter, sawGoLink, sawDartLink)
	}

	stopRes, err := s.Dispatch("run.stopCompound", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("run.stopCompound failed: %v", err)
	}
	stopped := stopRes.(runengine.CompoundRunStatus)
	if stopped.Active {
		t.Fatalf("expected compound run inactive after run.stopCompound")
	}
}

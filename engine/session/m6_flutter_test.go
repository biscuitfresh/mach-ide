package session_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/dap"
	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/lsp"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM6HelperFlutterDaemonProcess(t *testing.T) {
	if os.Getenv("MACH_M6_FLUTTER_DAEMON") != "1" {
		return
	}
	vmURI := os.Getenv("MACH_M6_VM_URI")
	scanner := bufio.NewScanner(os.Stdin)
	writeObj := func(obj map[string]any) {
		raw, _ := json.Marshal([]any{obj})
		_, _ = fmt.Fprintln(os.Stdout, string(raw))
	}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "[") {
			continue
		}
		var reqs []struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal([]byte(line), &reqs) != nil {
			continue
		}
		for _, r := range reqs {
			switch r.Method {
			case "daemon.version":
				writeObj(map[string]any{"id": r.ID, "result": "0.6.1"})
			case "device.enable":
				writeObj(map[string]any{"id": r.ID, "result": true})
				writeObj(map[string]any{
					"event":  "device.added",
					"params": map[string]any{"id": "linux", "name": "Linux (desktop)", "platform": "linux-x64", "category": "desktop"},
				})
			case "app.start":
				writeObj(map[string]any{"event": "app.start", "params": map[string]any{"appId": "mach-app-1", "deviceId": "linux"}})
				writeObj(map[string]any{"event": "app.debugPort", "params": map[string]any{"appId": "mach-app-1", "wsUri": vmURI}})
				writeObj(map[string]any{"id": r.ID, "result": map[string]any{"appId": "mach-app-1", "wsUri": vmURI}})
			case "app.restart":
				writeObj(map[string]any{
					"id":     r.ID,
					"result": map[string]any{"code": 0, "message": "reloaded", "reloadedLibs": 1, "reassembledWidgets": 3},
				})
			case "daemon.shutdown":
				writeObj(map[string]any{"id": r.ID, "result": true})
				os.Exit(0)
			}
		}
	}
}

func TestM6AlphaSelfHostingFlutterDartWorkflow(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	dir := t.TempDir()
	pubspec := "name: demo_app\ndependencies:\n  flutter:\n    sdk: flutter\n"
	if err := os.WriteFile(filepath.Join(dir, "pubspec.yaml"), []byte(pubspec), 0o644); err != nil {
		t.Fatalf("write pubspec: %v", err)
	}
	libDir := filepath.Join(dir, "lib")
	_ = os.MkdirAll(libDir, 0o755)
	mainDart := filepath.Join(libDir, "main.dart")
	dartSrc := "class MachPreview extends StatelessWidget {\n  Widget build() => MachPreview();\n}\n"
	if err := os.WriteFile(mainDart, []byte(dartSrc), 0o644); err != nil {
		t.Fatalf("write main.dart: %v", err)
	}

	// Start loopback mock Dart VM Service JSON-RPC server for bidirectional Widget Inspector.
	vmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     string `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "getVM":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{"isolates": []map[string]any{{"id": "isolates/main", "name": "main"}}},
			})
		case "ext.flutter.inspector.getRootWidgetSummaryTreeWithPreviews":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{
					"result": map[string]any{
						"valueId":           "w-root",
						"widgetRuntimeType": "MachPreview",
						"creationLocation":  map[string]any{"file": "file:///" + strings.TrimPrefix(filepath.ToSlash(mainDart), "/"), "line": 1},
					},
				},
			})
		case "ext.flutter.inspector.setSelectionById":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{
					"result": map[string]any{
						"valueId":           "w-root",
						"widgetRuntimeType": "MachPreview",
						"creationLocation":  map[string]any{"file": "file:///" + strings.TrimPrefix(filepath.ToSlash(mainDart), "/"), "line": 1},
					},
				},
			})
		}
	}))
	defer vmServer.Close()
	vmWsURI := strings.Replace(vmServer.URL, "http://", "ws://", 1) + "/ws"

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()

	// 1. Discover SDKs (does not fail even on machines without Flutter; passes when present).
	if _, err := s.Dispatch("flutter.sdks", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("flutter.sdks: %v", err)
	}

	// 2. Open workspace & Dart buffer.
	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	openDoc, _ := json.Marshal(map[string]any{"path": mainDart})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// 3. Attach supervised Dart LSP helper, verify live diagnostics & Dart Go-to-Declaration.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.ConfigureDartLSP(ctx, lsp.SupervisorSpec{
		Name:     "dart-lsp",
		Language: doc.LangDart,
		Binary:   exe,
		Args:     []string{"-test.run=^TestM5HelperGoplsProcess$"},
		RootDir:  dir,
		Env:      append(os.Environ(), "MACH_M5_LSP_HELPER=1"),
	}); err != nil {
		t.Fatalf("ConfigureDartLSP: %v", err)
	}
	lspSt, _ := s.Dispatch("flutter.lspStatus", json.RawMessage(`{}`))
	if !lspSt.(lsp.Status).Attached {
		t.Fatalf("expected dart-lsp attached=true")
	}
	declReq, _ := json.Marshal(map[string]any{"docId": mainDart, "line": 1, "col": 20})
	declRes, err := s.Dispatch("navigate.goToDeclaration", declReq)
	if err != nil || declRes.(map[string]any)["source"] != "dart-lsp" {
		t.Fatalf("expected dart-lsp declaration, got %+v err=%v", declRes, err)
	}

	// 4. Launch supervised flutter daemon, verify devices, save `.dart` -> live <50ms Stateful Hot Reload!
	s.ConfigureFlutterDaemonLauncher(
		exe,
		[]string{"-test.run=^TestM6HelperFlutterDaemonProcess$"},
		append(os.Environ(), "MACH_M6_FLUTTER_DAEMON=1", "MACH_M6_VM_URI="+vmWsURI),
	)
	startRes, err := s.Dispatch("flutter.startDaemon", json.RawMessage(`{"deviceId":"linux","target":"lib/main.dart"}`))
	if err != nil {
		t.Fatalf("flutter.startDaemon: %v", err)
	}
	ds := startRes.(langflutter.DaemonStatus)
	if !ds.Attached || ds.ActiveAppID != "mach-app-1" {
		t.Fatalf("expected attached flutter daemon app session, got %+v", ds)
	}

	// Measure the same p95 budget as the daemon test, including the first
	// atomic save, Local History, and the round trip to the live helper.
	const saves = 25
	var latencies [saves]time.Duration
	insRaw, _ := json.Marshal(map[string]any{"docId": mainDart, "offset": 0, "text": "// brokenCall()\n"})
	saveRaw, _ := json.Marshal(map[string]any{"docId": mainDart})
	for i := range latencies {
		if _, err := s.Dispatch("doc.insert", insRaw); err != nil {
			t.Fatalf("doc.insert: %v", err)
		}
		start := time.Now()
		saveRes, err := s.Dispatch("doc.save", saveRaw)
		latencies[i] = time.Since(start)
		if err != nil {
			t.Fatalf("doc.save: %v", err)
		}
		sm := saveRes.(map[string]any)
		rep, _ := sm["hotReloadReport"].(*langflutter.HotReloadReport)
		if sm["triggeredHotReload"] != true || rep == nil || !rep.DaemonAttached || rep.Status != "ok" {
			t.Fatalf("expected live Stateful Hot Reload on doc.save, got %+v", sm)
		}
	}
	if runtime.GOOS == "windows" {
		raw := append([]time.Duration(nil), latencies[:]...)
		lines := vfs.DiagDrain()
		extra := make([]time.Duration, 0, 75)
		for i := 0; i < 75; i++ {
			_, _ = s.Dispatch("doc.insert", insRaw)
			st := time.Now()
			_, _ = s.Dispatch("doc.save", saveRaw)
			extra = append(extra, time.Since(st))
		}
		lines = append(lines, "---- extra 75 saves ----")
		lines = append(lines, vfs.DiagDrain()...)
		t.Errorf("TEMP DIAG (to be reverted)\nfirst25=%v\nextra75=%v\n%s", raw, extra, strings.Join(lines, "\n"))
	}
	slices.Sort(latencies[:])
	p95 := latencies[saves*95/100]
	t.Logf("P7 doc.save -> Hot Reload: p50=%v p95=%v max=%v", latencies[saves/2], p95, latencies[saves-1])
	if p95 > 50*time.Millisecond {
		t.Fatalf("P7 doc.save -> Hot Reload p95=%v > 50ms", p95)
	}

	// Verify live Dart LSP diagnostic reached EditorDisplaySnapshot.
	var sawDiag bool
	for i := 0; i < 20; i++ {
		snapReq, _ := json.Marshal(map[string]any{"docId": mainDart, "startLine": 0, "maxLines": 10})
		snapRes, _ := s.Dispatch("editor.displaySnapshot", snapReq)
		es := snapRes.(editorview.EditorDisplaySnapshot)
		if len(es.Lines) > 0 && es.Lines[0].HasError {
			sawDiag = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !sawDiag {
		t.Fatalf("expected Dart LSP diagnostic underline on line 1")
	}

	// 5. Bidirectional Dart VM Service Widget Inspector (`flutter.widgetTree` & `flutter.selectWidget`).
	wtRes, err := s.Dispatch("flutter.widgetTree", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("flutter.widgetTree: %v", err)
	}
	wtMap := wtRes.(map[string]any)
	if wtMap["attached"] != true || wtMap["root"].(langflutter.WidgetInspectorNode).WidgetType != "MachPreview" {
		t.Fatalf("unexpected widgetTree: %+v", wtMap)
	}
	selW2S, err := s.Dispatch("flutter.selectWidget", json.RawMessage(`{"widgetId":"w-root"}`))
	if err != nil || selW2S.(map[string]any)["direction"] != "widget_to_source" {
		t.Fatalf("widget_to_source select failed: %+v err=%v", selW2S, err)
	}
	selS2WRaw, _ := json.Marshal(map[string]any{"path": mainDart, "line": 1})
	selS2W, err := s.Dispatch("flutter.selectWidget", selS2WRaw)
	if err != nil || selS2W.(map[string]any)["direction"] != "source_to_widget" || selS2W.(map[string]any)["node"].(*langflutter.WidgetInspectorNode) == nil {
		t.Fatalf("source_to_widget select failed: %+v err=%v", selS2W, err)
	}

	// 6. Supervised Dart DAP debugger (`debug.startDart`).
	s.ConfigureDartDAPLauncher(exe, []string{"-test.run=^TestM5HelperDelveDAPProcess$"}, append(os.Environ(), "MACH_M5_DAP_HELPER=1"))
	dartDbgRes, err := s.Dispatch("debug.startDart", json.RawMessage(`{"mode":"debug"}`))
	if err != nil || !dartDbgRes.(dap.SessionStatus).Attached {
		t.Fatalf("debug.startDart failed: %+v err=%v", dartDbgRes, err)
	}
	if _, err := s.Dispatch("flutter.stopDaemon", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("flutter.stopDaemon: %v", err)
	}
}

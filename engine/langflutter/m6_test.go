package langflutter_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/langflutter"
	"mach.dev/engine/vfs"
)

// TestHelperFlutterDaemon speaks Flutter's real JSON-array-per-line daemon
// protocol when invoked with MACH_TEST_FLUTTER_DAEMON=1.
func TestHelperFlutterDaemon(t *testing.T) {
	if os.Getenv("MACH_TEST_FLUTTER_DAEMON") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	writeEvent := func(obj map[string]any) {
		raw, _ := json.Marshal([]any{obj})
		_, _ = fmt.Fprintln(os.Stdout, string(raw))
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "[") {
			continue
		}
		var reqs []struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal([]byte(line), &reqs) != nil {
			continue
		}
		for _, r := range reqs {
			switch r.Method {
			case "daemon.version":
				writeEvent(map[string]any{"id": r.ID, "result": "0.6.1"})
			case "device.enable":
				writeEvent(map[string]any{"id": r.ID, "result": true})
				writeEvent(map[string]any{
					"event": "device.added",
					"params": map[string]any{
						"id":       "linux",
						"name":     "Linux (desktop)",
						"platform": "linux-x64",
						"category": "desktop",
						"emulator": false,
					},
				})
			case "app.start":
				writeEvent(map[string]any{
					"event":  "app.start",
					"params": map[string]any{"appId": "app-mach-1", "deviceId": "linux"},
				})
				writeEvent(map[string]any{
					"event":  "app.debugPort",
					"params": map[string]any{"appId": "app-mach-1", "wsUri": "ws://127.0.0.1:43210/abc=/ws"},
				})
				writeEvent(map[string]any{
					"id":     r.ID,
					"result": map[string]any{"appId": "app-mach-1", "wsUri": "ws://127.0.0.1:43210/abc=/ws"},
				})
			case "app.restart":
				writeEvent(map[string]any{
					"id": r.ID,
					"result": map[string]any{
						"code":               0,
						"message":            "reloaded",
						"reloadedLibs":       1,
						"reassembledWidgets": 4,
					},
				})
			case "daemon.shutdown":
				writeEvent(map[string]any{"id": r.ID, "result": true})
				os.Exit(0)
			}
		}
	}
}

func TestM6FlutterSDKDiscovery(t *testing.T) {
	sdks := langflutter.DiscoverSDKs()
	if len(sdks) == 0 {
		t.Skip("no local Flutter SDK installed on this host")
	}
	if sdks[0].FlutterBinary == "" || sdks[0].DartBinary == "" {
		t.Fatalf("incomplete SDK info: %+v", sdks[0])
	}
	t.Logf("Discovered Flutter %s / Dart %s", sdks[0].FlutterVersion, sdks[0].DartVersion)
}

func TestM6FlutterDaemonDevicesAndHotReloadBudgetP7(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	sup := langflutter.NewDaemonSupervisor()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	st, err := sup.Start(ctx, langflutter.DaemonSpec{
		Binary: exe,
		Args:   []string{"-test.run=^TestHelperFlutterDaemon$"},
		Env:    append(os.Environ(), "MACH_TEST_FLUTTER_DAEMON=1"),
	})
	if err != nil || !st.Attached || st.DaemonVersion != "0.6.1" {
		t.Fatalf("Start failed: st=%+v err=%v", st, err)
	}
	defer func() { _ = sup.Stop(context.Background()) }()

	// Wait briefly for device.added event.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(sup.Status().Devices) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(sup.Status().Devices) != 1 || sup.Status().Devices[0].ID != "linux" {
		t.Fatalf("expected linux device, got %+v", sup.Status().Devices)
	}

	// Launch app session on linux device.
	launchSt, err := sup.LaunchApp(ctx, "linux", t.TempDir(), "lib/main.dart")
	if err != nil || launchSt.ActiveAppID != "app-mach-1" {
		t.Fatalf("LaunchApp failed: st=%+v err=%v", launchSt, err)
	}

	// Benchmark P7: Stateful Hot Reload dispatch latency <= 50 ms p95.
	const runs = 25
	latencies := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		t0 := time.Now()
		rep := sup.HotReload(ctx, false)
		elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
		if !rep.DaemonAttached || rep.Status != "ok" || rep.ReloadedLibs != 1 {
			t.Fatalf("unexpected HotReloadReport: %+v", rep)
		}
		latencies = append(latencies, elapsedMs)
	}
	sort.Float64s(latencies)
	p50 := latencies[runs/2]
	p95 := latencies[(runs*95)/100]
	t.Logf("P7 flutter daemon Stateful Hot Reload dispatch: p50=%.3fms p95=%.3fms max=%.3fms", p50, p95, latencies[runs-1])
	if p95 > 50.0 {
		t.Fatalf("P7 budget violated: p95=%.3fms > 50.0ms", p95)
	}
}

func TestM6BidirectionalVMServiceWidgetInspectorAndDartNavigation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     string         `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "getVM":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"isolates": []map[string]any{{"id": "isolates/101", "name": "main"}},
				},
			})
		case "ext.flutter.inspector.getRootWidgetSummaryTreeWithPreviews":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"result": map[string]any{
						"valueId":           "inspector-0",
						"widgetRuntimeType": "MachApp",
						"creationLocation":  map[string]any{"file": "file:///ws/lib/main.dart", "line": 30},
						"children": []map[string]any{
							{
								"valueId":           "inspector-1",
								"widgetRuntimeType": "CodeCanvas",
								"renderObjectType":  "CodeCanvasRenderBox",
								"creationLocation":  map[string]any{"file": "file:///ws/lib/src/editor/code_canvas.dart", "line": 42},
							},
						},
					},
				},
			})
		case "ext.flutter.inspector.setSelectionById":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"result": map[string]any{
						"valueId":           "inspector-1",
						"widgetRuntimeType": "CodeCanvas",
						"renderObjectType":  "CodeCanvasRenderBox",
						"creationLocation":  map[string]any{"file": "file:///ws/lib/src/editor/code_canvas.dart", "line": 42},
					},
				},
			})
		}
	}))
	defer srv.Close()

	insp := langflutter.NewVMInspectorClient()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Reject non-loopback host for security.
	if _, err := insp.Attach(ctx, "ws://evil.example.com:8181/ws"); err == nil {
		t.Fatalf("expected non-loopback VM Service URI to be rejected")
	}

	wsURI := strings.Replace(srv.URL, "http://", "ws://", 1) + "/ws"
	st, err := insp.Attach(ctx, wsURI)
	if err != nil || !st.Attached || st.IsolateID != "isolates/101" {
		t.Fatalf("Attach failed: st=%+v err=%v", st, err)
	}

	tree, err := insp.FetchWidgetTree(ctx)
	if err != nil || tree.WidgetType != "MachApp" || len(tree.Children) != 1 {
		t.Fatalf("FetchWidgetTree failed: tree=%+v err=%v", tree, err)
	}

	// Direction 1: Widget Tree -> Source coordinates.
	sel, err := insp.SelectWidget(ctx, "inspector-1")
	if err != nil || filepath.ToSlash(sel.SourcePath) != "/ws/lib/src/editor/code_canvas.dart" || sel.Line != 42 {
		t.Fatalf("SelectWidget failed: sel=%+v err=%v", sel, err)
	}

	// Direction 2: Source coordinates -> Widget Tree node.
	located := langflutter.LocateWidgetForSource(tree, "/ws/lib/src/editor/code_canvas.dart", 42)
	if located == nil || located.ID != "inspector-1" || located.WidgetType != "CodeCanvas" {
		t.Fatalf("LocateWidgetForSource failed: %+v", located)
	}

	// Dart in-process declaration lookup fallback.
	mem := vfs.NewMemFS()
	_, _ = mem.WriteFileAtomic("/ws/lib/canvas.dart", []byte("class CodeCanvas extends LeafRenderObjectWidget {}\n"), "seed")
	_, _ = mem.WriteFileAtomic("/ws/lib/shell.dart", []byte("Widget build() => CodeCanvas();\n"), "seed")
	decls := langflutter.FindDeclarations(mem, "/ws", nil, "/ws/lib/shell.dart", 0, 20)
	if len(decls) != 1 || filepath.ToSlash(decls[0].Path) != "/ws/lib/canvas.dart" || decls[0].Name != "CodeCanvas" {
		t.Fatalf("expected CodeCanvas declaration, got %+v", decls)
	}
}

package session_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/langflutter"
	"mach.dev/engine/langgo"
	"mach.dev/engine/runengine"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM10GoBenchmarkPprofCoverageGuttersAndInlineHintsInEditorSnapshot(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m10\n\ngo 1.24\n"), 0o644)
	srcPath := filepath.Join(dir, "calc.go")
	_ = os.WriteFile(srcPath, []byte(`package m10

var Sink []byte

//go:noinline
func AllocWork(n int) []byte {
	if n < 0 {
		return nil
	}
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(i * 17)
	}
	Sink = out
	return out
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "calc_test.go"), []byte(`package m10

import "testing"

func TestAllocWork(t *testing.T) {
	if len(AllocWork(32)) != 32 {
		t.Fatal("bad len")
	}
}

func BenchmarkAllocWork(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = AllocWork(4096)
	}
}
`), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()

	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	openDoc, _ := json.Marshal(map[string]any{"path": srcPath})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// 1. Run Go coverage and verify editor.displaySnapshot emits covered & uncovered gutter states.
	covRes, err := s.Dispatch("coverage.run", json.RawMessage(`{"kind":"go","package":"."}`))
	if err != nil {
		t.Fatalf("coverage.run go: %v", err)
	}
	cov := covRes.(langgo.CoverageReport)
	if cov.CoveragePct <= 0 || len(cov.Files) != 1 {
		t.Fatalf("unexpected coverage report: %+v", cov)
	}

	// 2. Profile Go benchmark and verify CPU/mem flamegraph + per-line annotations populate InlineHint.
	profRes, err := s.Dispatch("profile.goBenchmark", json.RawMessage(`{"package":".","benchmark":"BenchmarkAllocWork","benchTime":"250ms","mode":"both"}`))
	if err != nil {
		t.Fatalf("profile.goBenchmark: %v", err)
	}
	prof := profRes.(langgo.ProfileReport)
	if len(prof.Annotations) == 0 {
		t.Fatalf("expected pprof annotations, got none")
	}

	snapRes, err := s.Dispatch("editor.displaySnapshot", json.RawMessage(fmt.Sprintf(`{"docId":%q,"startLine":0,"maxLines":40}`, srcPath)))
	if err != nil {
		t.Fatalf("editor.displaySnapshot: %v", err)
	}
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	var sawCovered, sawUncovered, sawHint bool
	for _, ln := range snap.Lines {
		if ln.Coverage == "covered" {
			sawCovered = true
		}
		if ln.Coverage == "uncovered" {
			sawUncovered = true
		}
		if ln.InlineHint != "" {
			sawHint = true
		}
	}
	if !sawCovered || !sawUncovered {
		t.Fatalf("expected both covered and uncovered gutter lines in EditorDisplaySnapshot (cov=%v uncov=%v)", sawCovered, sawUncovered)
	}
	if !sawHint {
		t.Fatalf("expected inline pprof hint on hot line in EditorDisplaySnapshot (annotations=%+v)", prof.Annotations)
	}
}

func TestM10DartTimelineHTTPClientAndDBSchemaCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true,"via":"mach-http"}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	sqlPath := filepath.Join(dir, "schema.sql")
	_ = os.WriteFile(sqlPath, []byte(`CREATE TABLE projects (id INTEGER PRIMARY KEY, name TEXT NOT NULL);`), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()

	// 1. Dart timeline analysis.
	tlPayload, _ := json.Marshal(map[string]any{
		"budgetMs": 8.33,
		"traceJson": `{"traceEvents":[
			{"name":"VsyncProcessCallback","ph":"X","ts":100,"dur":2000},
			{"name":"GPURasterizer::Draw","ph":"X","ts":2200,"dur":1800},
			{"name":"VsyncProcessCallback","ph":"X","ts":16000,"dur":6000},
			{"name":"GPURasterizer::Draw","ph":"X","ts":22000,"dur":5000}
		]}`,
	})
	tlRes, err := s.Dispatch("profile.dartTimeline", tlPayload)
	if err != nil {
		t.Fatalf("profile.dartTimeline: %v", err)
	}
	tl := tlRes.(langflutter.TimelineReport)
	if tl.FrameCount != 2 || tl.JankFrames != 1 {
		t.Fatalf("unexpected timeline report: %+v", tl)
	}

	// 2. Flutter LCOV coverage import.
	lcovPayload, _ := json.Marshal(map[string]any{
		"kind":       "flutter",
		"workingDir": dir,
		"rawProfile": "SF:lib/app.dart\nDA:1,2\nDA:2,0\nend_of_record\n",
	})
	flCovRes, err := s.Dispatch("coverage.run", lcovPayload)
	if err != nil {
		t.Fatalf("coverage.run flutter: %v", err)
	}
	if flCovRes.(langflutter.DartCoverageReport).CoveragePct != 50.0 {
		t.Fatalf("unexpected flutter coverage: %+v", flCovRes)
	}

	// 3. .http runner against loopback test server.
	httpPayload, _ := json.Marshal(map[string]any{
		"source":       fmt.Sprintf("### Create\nPOST %s/items\nContent-Type: application/json\n\n{\"x\":1}\n", srv.URL),
		"requestIndex": 0,
	})
	httpRes, err := s.Dispatch("tools.runHttp", httpPayload)
	if err != nil {
		t.Fatalf("tools.runHttp: %v", err)
	}
	resp := httpRes.(map[string]any)["response"].(runengine.HTTPResponse)
	if resp.StatusCode != 201 {
		t.Fatalf("expected 201 Created, got %+v", resp)
	}

	// 4. DB schema inspection.
	dbPayload, _ := json.Marshal(map[string]any{"path": sqlPath})
	dbRes, err := s.Dispatch("tools.dbSchema", dbPayload)
	if err != nil {
		t.Fatalf("tools.dbSchema: %v", err)
	}
	dbRep := dbRes.(runengine.DBSchemaReport)
	if !dbRep.Attached || len(dbRep.Tables) != 1 || dbRep.Tables[0].Name != "projects" {
		t.Fatalf("unexpected DB schema report: %+v", dbRep)
	}
}

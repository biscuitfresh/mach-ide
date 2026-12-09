package session_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/dap"
	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

// TestHelperMockJavaDAP acts as an in-process mock DAP server when invoked with
// MACH_MOCK_JAVA_DAP=1 so Tier 1 debugger tests verify real DAP protocol framing,
// execution line highlighting, inline variable summaries, watches, eval, and child expansion.
func TestHelperMockJavaDAP(t *testing.T) {
	if os.Getenv("MACH_MOCK_JAVA_DAP") != "1" {
		return
	}
	targetFile := os.Getenv("MACH_MOCK_DAP_FILE")
	reader := bufio.NewReader(os.Stdin)
	seq := int64(1)
	send := func(msg map[string]any) {
		msg["seq"] = seq
		seq++
		_ = dap.WriteFrame(os.Stdout, msg)
	}
	for {
		raw, err := dap.ReadFrame(reader)
		if err != nil {
			os.Exit(0)
		}
		var req struct {
			Seq       int64           `json:"seq"`
			Command   string          `json:"command"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(raw, &req) != nil {
			continue
		}
		switch req.Command {
		case "initialize":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{}})
		case "launch", "setBreakpoints":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{}})
		case "configurationDone":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{}})
			send(map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"reason": "breakpoint", "threadId": 7}})
		case "threads":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{
				"threads": []map[string]any{{"id": 7, "name": "main (Java)"}},
			}})
		case "stackTrace":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{
				"stackFrames": []map[string]any{{
					"id":     101,
					"name":   "com.example.App.run",
					"source": map[string]any{"path": targetFile},
					"line":   3,
					"column": 1,
				}},
			}})
		case "scopes":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{
				"scopes": []map[string]any{{"name": "Locals", "variablesReference": 500}},
			}})
		case "variables":
			var a struct {
				VariablesReference int64 `json:"variablesReference"`
			}
			_ = json.Unmarshal(req.Arguments, &a)
			if a.VariablesReference == 500 {
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{
					"variables": []map[string]any{
						{"name": "count", "value": "42", "type": "int", "variablesReference": 0},
						{"name": "user", "value": "User{id=1}", "type": "User", "variablesReference": 501},
					},
				}})
			} else if a.VariablesReference == 501 {
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{
					"variables": []map[string]any{
						{"name": "id", "value": "1", "type": "long", "variablesReference": 0},
						{"name": "name", "value": "\"Mach\"", "type": "String", "variablesReference": 0},
					},
				}})
			} else {
				send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{"variables": []any{}}})
			}
		case "evaluate":
			var a struct {
				Expression string `json:"expression"`
			}
			_ = json.Unmarshal(req.Arguments, &a)
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{
				"result":             "eval(" + a.Expression + ")=84",
				"type":               "int",
				"variablesReference": 0,
			}})
		case "continue", "next", "stepIn", "stepOut", "pause":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{}})
		case "disconnect":
			send(map[string]any{"type": "response", "request_seq": req.Seq, "command": req.Command, "success": true, "body": map[string]any{}})
			os.Exit(0)
		}
	}
}

func TestTier1DebuggerJavaDAPExecutionHighlightWatchesAndEval(t *testing.T) {
	dir := t.TempDir()
	javaFile := filepath.Join(dir, "App.java")
	src := "package com.example;\npublic class App {\n    public static void main(String[] args) { int count = 42; }\n}\n"
	if err := os.WriteFile(javaFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()

	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	openDoc, _ := json.Marshal(map[string]any{"path": javaFile})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	// 1. Honest unattached status when adapter binary does not exist.
	s.ConfigureJavaDAPLauncher("mach-nonexistent-java-dap-bin", nil, nil)
	unattachedRaw, err := s.Dispatch("debug.startJava", json.RawMessage(`{"mainClass":"com.example.App"}`))
	if err != nil {
		t.Fatalf("debug.startJava (missing bin) returned error: %v", err)
	}
	stUnattached := unattachedRaw.(dap.SessionStatus)
	if stUnattached.Attached || stUnattached.Status != "java_dap_not_installed" || stUnattached.InstallHint == "" {
		t.Fatalf("expected honest java_dap_not_installed status, got %+v", stUnattached)
	}

	// 2. Attach to live mock Java DAP adapter.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s.ConfigureJavaDAPLauncher(
		exe,
		[]string{"-test.run=^TestHelperMockJavaDAP$"},
		append(os.Environ(), "MACH_MOCK_JAVA_DAP=1", "MACH_MOCK_DAP_FILE="+javaFile),
	)
	startRaw, err := s.Dispatch("debug.startJava", json.RawMessage(`{"mainClass":"com.example.App"}`))
	if err != nil {
		t.Fatalf("debug.startJava failed: %v", err)
	}
	st := startRaw.(dap.SessionStatus)
	if !st.Attached || st.Adapter != dap.AdapterJava {
		t.Fatalf("expected attached java-dap session, got %+v", st)
	}

	// Wait for mock stopped event.
	<-s.DAPClient().StoppedChan()

	// 3. Add watch expression, inspect frames/locals/watches, verify EditorDisplaySnapshot active line & inline values.
	if _, err := s.Dispatch("debug.watches", json.RawMessage(`{"action":"add","expr":"count * 2"}`)); err != nil {
		t.Fatalf("debug.watches add: %v", err)
	}
	inspRaw, err := s.Dispatch("debug.inspect", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("debug.inspect: %v", err)
	}
	insp := inspRaw.(map[string]any)
	if insp["attached"] != true || insp["activeLine"] != 3 {
		t.Fatalf("expected attached inspection paused at line 3, got %+v", insp)
	}
	watches := insp["watches"].([]session.WatchEval)
	if len(watches) != 1 || !strings.Contains(watches[0].Value, "eval(count * 2)=84") {
		t.Fatalf("expected evaluated watch, got %+v", watches)
	}

	snapReq, _ := json.Marshal(map[string]any{"docId": javaFile, "startLine": 0, "maxLines": 10})
	snapRaw, err := s.Dispatch("editor.displaySnapshot", snapReq)
	if err != nil {
		t.Fatalf("editor.displaySnapshot: %v", err)
	}
	snap := snapRaw.(editorview.EditorDisplaySnapshot)
	if len(snap.Lines) < 3 || !snap.Lines[2].IsDebugActiveLine || !strings.Contains(snap.Lines[2].DebugInlineValues, "count = 42") {
		t.Fatalf("expected line 3 debug active highlight & inline values, got %+v", snap.Lines)
	}

	// 4. Evaluate expression & expand child variables.
	evalRaw, err := s.Dispatch("debug.eval", json.RawMessage(`{"expr":"count + 42"}`))
	if err != nil {
		t.Fatalf("debug.eval: %v", err)
	}
	evalMap := evalRaw.(map[string]any)
	evalVar := evalMap["result"].(dap.Variable)
	if !strings.Contains(evalVar.Value, "eval(count + 42)=84") {
		t.Fatalf("unexpected eval result: %+v", evalMap)
	}

	varsRaw, err := s.Dispatch("debug.variables", json.RawMessage(`{"variablesReference":501}`))
	if err != nil {
		t.Fatalf("debug.variables: %v", err)
	}
	vars := varsRaw.(map[string]any)["variables"].([]dap.Variable)
	if len(vars) != 2 || vars[1].Name != "name" {
		t.Fatalf("expected 2 child variables for user, got %+v", vars)
	}

	// 5. Continue clears active execution line highlight.
	if _, err := s.Dispatch("debug.step", json.RawMessage(`{"action":"continue"}`)); err != nil {
		t.Fatalf("debug.step continue: %v", err)
	}
	snapAfterRaw, _ := s.Dispatch("editor.displaySnapshot", snapReq)
	snapAfter := snapAfterRaw.(editorview.EditorDisplaySnapshot)
	if snapAfter.Lines[2].IsDebugActiveLine {
		t.Fatalf("expected IsDebugActiveLine cleared after continue")
	}
	_, _ = s.Dispatch("debug.step", json.RawMessage(`{"action":"stop"}`))
}

func TestTier1GitGutterHunkAtLineAndRollback(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	gitExec(t, dir, "init", "-b", "main")
	gitExec(t, dir, "config", "user.name", "Mach Tester")
	gitExec(t, dir, "config", "user.email", "test@mach.dev")

	mainGo := filepath.Join(dir, "main.go")
	orig := "package main\n\nfunc main() {\n\tprintln(\"v1\")\n}\n"
	if err := os.WriteFile(mainGo, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	gitExec(t, dir, "add", ".")
	gitExec(t, dir, "commit", "-m", "initial")

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()
	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatal(err)
	}
	openDoc, _ := json.Marshal(map[string]any{"path": mainGo})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatal(err)
	}

	// Edit unsaved buffer in memory: replace "v1" with "v2" on line 4.
	idx := strings.Index(orig, "v1")
	delReq, _ := json.Marshal(map[string]any{"docId": mainGo, "start": idx, "end": idx + 2})
	if _, err := s.Dispatch("doc.delete", delReq); err != nil {
		t.Fatal(err)
	}
	insReq, _ := json.Marshal(map[string]any{"docId": mainGo, "offset": idx, "text": "v2"})
	if _, err := s.Dispatch("doc.insert", insReq); err != nil {
		t.Fatal(err)
	}

	// vcs.gutterDiff diffs the live unsaved buffer and caches gutter markers for EditorDisplaySnapshot.
	gutterReq, _ := json.Marshal(map[string]any{"docId": mainGo})
	gutterRaw, err := s.Dispatch("vcs.gutterDiff", gutterReq)
	if err != nil {
		t.Fatalf("vcs.gutterDiff: %v", err)
	}
	gm := gutterRaw.(map[string]any)
	if gm["isRepo"] != true || gm["dirty"] != true {
		t.Fatalf("expected repo dirty gutter diff, got %+v", gm)
	}

	snapReq, _ := json.Marshal(map[string]any{"docId": mainGo, "startLine": 0, "maxLines": 10})
	snapRaw, _ := s.Dispatch("editor.displaySnapshot", snapReq)
	snap := snapRaw.(editorview.EditorDisplaySnapshot)
	if len(snap.Lines) < 4 || snap.Lines[3].GitChangeKind != "modified" {
		t.Fatalf("expected line 4 GitChangeKind=modified, got %+v", snap.Lines)
	}

	// vcs.hunkAtLine returns oldText for line 4; saving enables stage/rollback.
	hunkReq, _ := json.Marshal(map[string]any{"docId": mainGo, "line": 4})
	hunkRaw, err := s.Dispatch("vcs.hunkAtLine", hunkReq)
	if err != nil {
		t.Fatalf("vcs.hunkAtLine: %v", err)
	}
	hm := hunkRaw.(map[string]any)
	if hm["found"] != true || !strings.Contains(hm["oldText"].(string), `println("v1")`) || hm["canRollback"] != false {
		t.Fatalf("unexpected dirty hunkAtLine: %+v", hm)
	}

	saveReq, _ := json.Marshal(map[string]any{"docId": mainGo, "skipFormat": true})
	if _, err := s.Dispatch("doc.save", saveReq); err != nil {
		t.Fatal(err)
	}
	hunkSavedRaw, _ := s.Dispatch("vcs.hunkAtLine", hunkReq)
	if hunkSavedRaw.(map[string]any)["canRollback"] != true {
		t.Fatalf("expected canRollback=true after save, got %+v", hunkSavedRaw)
	}

	// Rollback hunk clears the gutter marker in EditorDisplaySnapshot.
	rbReq, _ := json.Marshal(map[string]any{"path": "main.go", "hunkIndex": 0})
	if _, err := s.Dispatch("vcs.rollbackHunk", rbReq); err != nil {
		t.Fatalf("vcs.rollbackHunk: %v", err)
	}
	snapCleanRaw, _ := s.Dispatch("editor.displaySnapshot", snapReq)
	snapClean := snapCleanRaw.(editorview.EditorDisplaySnapshot)
	if snapClean.Lines[3].GitChangeKind != "" {
		t.Fatalf("expected GitChangeKind cleared after rollback, got %q", snapClean.Lines[3].GitChangeKind)
	}
}

func TestTier1NavigationHistoryRecentFilesAndPersistedBookmarks(t *testing.T) {
	dir := t.TempDir()
	fileA := filepath.Join(dir, "alpha.go")
	fileB := filepath.Join(dir, "beta.go")
	_ = os.WriteFile(fileA, []byte("package demo\n// line 2\n// line 3\n// line 4\nfunc Alpha() {}\n"), 0o644)
	_ = os.WriteFile(fileB, []byte("package demo\n// line 2\n// line 3\nfunc Beta() {}\n"), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()
	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatal(err)
	}

	// Open files -> recorded in Recent Files MRU.
	for _, f := range []string{fileA, fileB} {
		req, _ := json.Marshal(map[string]any{"path": f})
		if _, err := s.Dispatch("doc.open", req); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Navigation History Back/Forward across files & lines.
	rec1, _ := json.Marshal(map[string]any{"path": fileA, "line": 5, "col": 0, "label": "Alpha"})
	rec2, _ := json.Marshal(map[string]any{"path": fileB, "line": 4, "col": 0, "label": "Beta"})
	if _, err := s.Dispatch("navigate.record", rec1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch("navigate.record", rec2); err != nil {
		t.Fatal(err)
	}

	backRaw, err := s.Dispatch("navigate.back", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("navigate.back: %v", err)
	}
	backMap := backRaw.(map[string]any)
	if backMap["moved"] != true || backMap["canGoForward"] != true {
		t.Fatalf("expected back move with forward available, got %+v", backMap)
	}
	backLoc := backMap["location"].(session.NavLocation)
	if backLoc.Path != fileA || backLoc.Line != 5 {
		t.Fatalf("unexpected back location: %+v", backLoc)
	}

	fwdRaw, err := s.Dispatch("navigate.forward", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("navigate.forward: %v", err)
	}
	fwdLoc := fwdRaw.(map[string]any)["location"].(session.NavLocation)
	if fwdLoc.Path != fileB || fwdLoc.Line != 4 {
		t.Fatalf("unexpected forward location: %+v", fwdLoc)
	}

	// 2. Recent Files MRU & fuzzy filter.
	rfRaw, err := s.Dispatch("navigate.recentFiles", json.RawMessage(`{"query":"alp"}`))
	if err != nil {
		t.Fatalf("navigate.recentFiles: %v", err)
	}
	rfList := rfRaw.(map[string]any)["files"].([]session.RecentFileEntry)
	if len(rfList) != 1 || rfList[0].Name != "alpha.go" {
		t.Fatalf("expected fuzzy match alpha.go, got %+v", rfList)
	}

	// 3. Bookmarks with mnemonic, gutter reflection in EditorDisplaySnapshot, and disk persistence.
	bmReq, _ := json.Marshal(map[string]any{
		"path":        fileA,
		"line":        5,
		"mnemonic":    "1",
		"description": "Entry function Alpha",
	})
	if _, err := s.Dispatch("navigate.toggleBookmark", bmReq); err != nil {
		t.Fatalf("navigate.toggleBookmark: %v", err)
	}
	snapReq, _ := json.Marshal(map[string]any{"docId": fileA, "startLine": 0, "maxLines": 10})
	snapRaw, _ := s.Dispatch("editor.displaySnapshot", snapReq)
	snap := snapRaw.(editorview.EditorDisplaySnapshot)
	if len(snap.Lines) < 5 || !snap.Lines[4].HasBookmark || snap.Lines[4].BookmarkMnemonic != "1" {
		t.Fatalf("expected bookmark [1] on line 5 of snapshot, got %+v", snap.Lines)
	}

	// Reopen workspace in a fresh Session and confirm bookmarks + recent files persisted.
	s2 := session.New(vfs.NewOSFS(dir))
	defer s2.Close()
	if _, err := s2.Dispatch("workspace.open", openWS); err != nil {
		t.Fatal(err)
	}
	listRaw, err := s2.Dispatch("navigate.listBookmarks", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	bms := listRaw.(map[string]any)["bookmarks"].([]session.BookmarkEntry)
	if len(bms) != 1 || bms[0].Mnemonic != "1" || bms[0].Line != 5 {
		t.Fatalf("expected persisted bookmark [1] at line 5, got %+v", bms)
	}

	gotoRaw, err := s2.Dispatch("navigate.gotoBookmark", json.RawMessage(`{"mnemonic":"1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotoRaw.(map[string]any)["found"] != true {
		t.Fatalf("expected gotoBookmark [1] found, got %+v", gotoRaw)
	}

	if _, err := s2.Dispatch("navigate.clearBookmarks", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	listAfter, _ := s2.Dispatch("navigate.listBookmarks", json.RawMessage(`{}`))
	if fmt.Sprint(listAfter.(map[string]any)["count"]) != "0" {
		t.Fatalf("expected 0 bookmarks after clear, got %+v", listAfter)
	}
}

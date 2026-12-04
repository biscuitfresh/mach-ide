package session_test

import (
	"encoding/json"
	"testing"

	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

// TestPanicHuntSweepsEveryRegisteredCommand mirrors PhotoCraft's
// `crates/engine/tests/panic_hunt.rs`: every command in the registry must reject
// malformed, hostile, out-of-range, or contradictory inputs cleanly without panicking.
func TestPanicHuntSweepsEveryRegisteredCommand(t *testing.T) {
	adversarialInputs := []json.RawMessage{
		nil,
		json.RawMessage(`null`),
		json.RawMessage(`{}`),
		json.RawMessage(`[]`),
		json.RawMessage(`"not-an-object"`),
		json.RawMessage(`42`),
		json.RawMessage(`{"unknownField": true}`),
		json.RawMessage(`{"docId": "../../etc/passwd", "offset": -999999, "text": "x"}`),
		json.RawMessage(`{"docId": "missing.go", "start": 99999999, "end": -1}`),
		json.RawMessage(`{"docId": "scratch.go", "startLine": -50, "maxLines": 9999999}`),
		json.RawMessage(`{"query": "x", "limit": -5}`),
		json.RawMessage(`{"id": "bad id!", "name": "\u202Eevil", "version": "", "kind": "rootkit"}`),
		json.RawMessage(`{"theme": "nonexistent", "uiFontSize": -1, "editorFontSize": 9999}`),
		json.RawMessage(`{"path": "../../etc/passwd", "sha256": "../../bad"}`),
		json.RawMessage(`{"docId": "../../etc/passwd"}`),
		json.RawMessage(`{"docId": "scratch.go", "offset": -10}`),
		json.RawMessage(`{"docId": "scratch.go", "offset": 9999999}`),
		json.RawMessage(`{"query": "main", "caseSensitive": true, "limit": 9999}`),
		json.RawMessage(`{"docId": "scratch.go", "selections": [{"anchorOffset": -5, "headOffset": 999999}]}`),
		json.RawMessage(`{"docId": "scratch.go", "line": -1, "col": -1}`),
		json.RawMessage(`{"docId": "scratch.go", "startLine": 0, "startCol": 0, "endLine": 50000, "endCol": 50}`),
		json.RawMessage(`{"docId": "scratch.go", "direction": "diagonal", "extend": true}`),
		json.RawMessage(`{"docId": "scratch.go", "line": 99999}`),
		json.RawMessage(`{"showProject": true, "leftWidth": -10, "rightWidth": 9999, "bottomHeight": 0, "editorSplitMode": "invalid", "detachedPanels": ["rootkit"]}`),
		json.RawMessage(`{"preset": "emacs-evil"}`),
		json.RawMessage(`{"actionId": "../../etc/passwd", "shortcut": "BadMod+\u0000"}`),
		json.RawMessage(`{"jobId": "job-999999"}`),
		json.RawMessage(`{"rootDir": ""}`),
		json.RawMessage(`{"goBinary": "/nonexistent/go"}`),
		json.RawMessage(`{"workingDir": "", "kind": "rootkit"}`),
		json.RawMessage(`{"docId": "scratch.go", "line": -1, "col": -1}`),
		json.RawMessage(`{"docId": "scratch.go", "line": 0, "condition": "x == 1"}`),
		json.RawMessage(`{"workingDir": "", "mode": "kernel"}`),
		json.RawMessage(`{"action": "halt-and-catch-fire", "threadId": -99}`),
		json.RawMessage(`{"flutterBinary": "/nonexistent/flutter"}`),
		json.RawMessage(`{"serviceUri": "ws://evil.example.com:8181/ws"}`),
		json.RawMessage(`{"widgetId": "", "path": "", "line": -5}`),
		json.RawMessage(`{"workingDir": "", "mode": "exploit"}`),
		json.RawMessage(`{"docId": "scratch.go", "newName": "func", "line": -1, "col": 99999}`),
		json.RawMessage(`{"docId": "scratch.go", "name": "123bad", "startOffset": 999, "endOffset": 1}`),
		json.RawMessage(`{"docId": "scratch.go", "structName": "", "interfaceName": "Missing"}`),
		json.RawMessage(`{"docId": "scratch.go", "applyActionId": "unknown.action"}`),
		json.RawMessage(`{"refresh": true}`),
		json.RawMessage(`{"configId": "missing-config"}`),
		json.RawMessage(`{"specs": [{"binary": "", "workingDir": "\u0000"}]}`),
		json.RawMessage(`{"since": -42}`),
		json.RawMessage(`{"path": "../../etc/passwd", "hunkIndex": -1}`),
		json.RawMessage(`{"message": ""}`),
		json.RawMessage(`{"path": "../../etc/passwd", "resolutions": {"bad": {"choice": "explode"}}, "apply": true}`),
		json.RawMessage(`{"sessionId": "missing-term", "cols": -5, "rows": 9999}`),
		json.RawMessage(`{"sessionId": "missing-term", "input": "echo hi\n"}`),
		json.RawMessage(`{"path": "package:evil/../../etc/passwd", "line": -3}`),
		json.RawMessage(`{"benchmark": "", "mode": "quantum"}`),
		json.RawMessage(`{"kind": "cobol", "profilePath": "../../etc/passwd"}`),
		json.RawMessage(`{"traceJson": "{not-json", "budgetMs": -10}`),
		json.RawMessage(`{"source": "GET file:///etc/passwd", "requestIndex": -1}`),
		json.RawMessage(`{"path": "../../nonexistent.sqlite", "dsn": "ftp://evil"}`),
		json.RawMessage(`{"path": "../../etc/passwd", "wasmBase64": "!!!not-base64!!!"}`),
		json.RawMessage(`{"id": "missing.plugin", "timeoutMs": -50}`),
		json.RawMessage(`{"client": "evil-client", "readRoot": ""}`),
		json.RawMessage(`{"docId": "scratch.go", "key": "", "ctrl": true}`),
		json.RawMessage(`{"locale": "xx-INVALID", "setActive": true}`),
		json.RawMessage(`{"zoom": -5}`),
		json.RawMessage(`{"zoom": 999}`),
		json.RawMessage(`{"path": "../../etc/passwd", "isDir": false, "content": "pwn"}`),
		json.RawMessage(`{"oldPath": "../../etc/passwd", "newPath": "/tmp/pwn"}`),
		json.RawMessage(`{"docId": "scratch.go", "query": "[unclosed-regex", "regex": true}`),
		json.RawMessage(`{"docId": "scratch.go", "query": ".*", "replacement": "x", "regex": true, "replaceAll": true}`),
		json.RawMessage(`{"docId": "scratch.go", "line": -1, "col": 99999, "limit": -10}`),
		json.RawMessage(`{"docId": "missing.go", "line": 0, "col": 0}`),
		json.RawMessage(`{"parentDir": "", "name": "../escape", "template": "rootkit"}`),
		json.RawMessage(`{"parentDir": "/tmp", "name": "bad/name", "template": "go-cli"}`),
		json.RawMessage(`{"action": "explode", "path": ""}`),
		json.RawMessage(`{"dir": "/nonexistent/\u0000/dir", "showHidden": true}`),
		json.RawMessage(`{"docId": "scratch.go", "direction": "sideways"}`),
		json.RawMessage(`{"docId": "scratch.go", "mode": "quantum"}`),
		json.RawMessage(`{"docId": "../../etc/passwd", "direction": "unindent"}`),
		json.RawMessage(`{"name": "", "kind": "rootkit"}`),
		json.RawMessage(`{"name": "Bad\u0000Cfg", "kind": "shell.command", "target": ""}`),
		json.RawMessage(`{"name": "BadEnv", "kind": "go.binary", "env": ["NO_EQUALS_SIGN"]}`),
		json.RawMessage(`{"id": "missing-run-cfg-id"}`),
		json.RawMessage(`{"ids": []}`),
		json.RawMessage(`{"openFiles": [{"path": "bad\u0000path.go", "line": -1, "col": -5}], "activePath": ""}`),
		json.RawMessage(`{"activePath": "\u0000bad"}`),
		json.RawMessage(`{"skipFormat": true, "reason": "autosave"}`),
		json.RawMessage(`{"skipFormat": true, "reason": "\u0000evil"}`),
	}

	s := session.New(vfs.NewMemFS())
	defer s.Close()
	_, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"scratch.go","language":"go","text":"package main\nfunc main() {}\n"}`))
	if err != nil {
		t.Fatalf("seed scratch failed: %v", err)
	}

	specs := s.Registry().List()
	if len(specs) == 0 {
		t.Fatalf("expected non-empty CommandRegistry")
	}

	for _, spec := range specs {
		for i, payload := range adversarialInputs {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("PANIC in command %q on payload #%d (%s): %v", spec.ID, i, string(payload), r)
					}
				}()
				_, _ = s.Dispatch(spec.ID, payload)
			}()
		}
	}
}

func TestTransactionalEditUndoRedoAndDisplaySnapshot(t *testing.T) {
	mem := vfs.NewMemFS()
	_, _ = mem.WriteFileAtomic("/ws/main.go", []byte("package main\n\nfunc main() {\n}\n"), "seed")

	s := session.New(mem)
	if _, err := s.Dispatch("doc.open", json.RawMessage(`{"path":"/ws/main.go"}`)); err != nil {
		t.Fatalf("doc.open: %v", err)
	}
	if _, err := s.Dispatch("doc.insert", json.RawMessage(`{"docId":"/ws/main.go","offset":28,"text":"\tprintln(\"hi\")\n"}`)); err != nil {
		t.Fatalf("doc.insert: %v", err)
	}
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("edit.undo: %v", err)
	}
	if _, err := s.Dispatch("edit.redo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("edit.redo: %v", err)
	}
	res, err := s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"/ws/main.go","startLine":0,"maxLines":20}`))
	if err != nil {
		t.Fatalf("editor.displaySnapshot: %v", err)
	}
	raw, _ := json.Marshal(res)
	if len(raw) == 0 {
		t.Fatalf("expected serialized EditorDisplaySnapshot")
	}
}

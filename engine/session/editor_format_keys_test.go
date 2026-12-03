package session_test

import (
	"encoding/json"
	"strings"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func mustSnapshot(t *testing.T, s *session.Session, docID string) editorview.EditorDisplaySnapshot {
	t.Helper()
	raw, err := s.Dispatch("editor.displaySnapshot", mustJSON(t, map[string]any{
		"docId":     docID,
		"startLine": 0,
		"maxLines":  200,
	}))
	if err != nil {
		t.Fatalf("editor.displaySnapshot(%s): %v", docID, err)
	}
	return raw.(editorview.EditorDisplaySnapshot)
}

func snapshotText(snap editorview.EditorDisplaySnapshot) string {
	lines := make([]string, len(snap.Lines))
	for i, ln := range snap.Lines {
		lines[i] = ln.Text
	}
	return strings.Join(lines, "\n")
}

func TestGoFormatOnSaveAndEditorFormat(t *testing.T) {
	mem := vfs.NewMemFS()
	messyGo := "package main\nimport \"fmt\"\nfunc main(){\n    x:=1+2\n  fmt.Println(x)\n}\n"
	if _, err := mem.WriteFileAtomic("/ws/main.go", []byte(messyGo), "seed"); err != nil {
		t.Fatalf("seed main.go: %v", err)
	}

	s := session.New(mem)
	defer s.Close()

	if _, err := s.Dispatch("doc.open", json.RawMessage(`{"path":"/ws/main.go"}`)); err != nil {
		t.Fatalf("doc.open: %v", err)
	}

	saveRes, err := s.Dispatch("doc.save", json.RawMessage(`{"docId":"/ws/main.go"}`))
	if err != nil {
		t.Fatalf("doc.save: %v", err)
	}
	resMap, ok := saveRes.(map[string]any)
	if !ok || resMap["formatted"] != true {
		t.Fatalf("expected formatted=true on doc.save, got %+v", saveRes)
	}

	diskBytes, err := mem.ReadFile("/ws/main.go", 1<<20)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	wantGo := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tx := 1 + 2\n\tfmt.Println(x)\n}\n"
	if string(diskBytes) != wantGo {
		t.Fatalf("formatted Go mismatch:\ngot:\n%q\nwant:\n%q", string(diskBytes), wantGo)
	}

	// Open buffer should also reflect formatted contents and undo in one step.
	snap := mustSnapshot(t, s, "/ws/main.go")
	if got := snapshotText(snap); got != wantGo {
		t.Fatalf("open buffer not updated after format-on-save:\ngot:  %q\nwant: %q", got, wantGo)
	}
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("undo format-on-save: %v", err)
	}
	snapAfterUndo := mustSnapshot(t, s, "/ws/main.go")
	if got := snapshotText(snapAfterUndo); got != messyGo {
		t.Fatalf("expected undo to restore pre-format Go, got %q", got)
	}

	// Explicit editor.format should reformat cleanly.
	fmtRes, err := s.Dispatch("editor.format", json.RawMessage(`{"docId":"/ws/main.go"}`))
	if err != nil {
		t.Fatalf("editor.format: %v", err)
	}
	if fmtRes.(map[string]any)["changed"] != true {
		t.Fatalf("expected changed=true from editor.format, got %+v", fmtRes)
	}

	// Broken Go syntax must STILL save without failing doc.save (formatted=false).
	brokenGo := "package main\nfunc main( {\n"
	if _, err := mem.WriteFileAtomic("/ws/broken.go", []byte(brokenGo), "seed"); err != nil {
		t.Fatalf("seed broken.go: %v", err)
	}
	if _, err := s.Dispatch("doc.open", json.RawMessage(`{"path":"/ws/broken.go"}`)); err != nil {
		t.Fatalf("doc.open broken.go: %v", err)
	}
	brokenSave, err := s.Dispatch("doc.save", json.RawMessage(`{"docId":"/ws/broken.go"}`))
	if err != nil {
		t.Fatalf("doc.save must not fail on Go syntax error: %v", err)
	}
	if brokenSave.(map[string]any)["formatted"] != false {
		t.Fatalf("expected formatted=false for broken Go, got %+v", brokenSave)
	}

	// JSON formatting via editor.format.
	if _, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"cfg.json","language":"json","text":"{\"a\":1,\"b\":[2,3]}"}`)); err != nil {
		t.Fatalf("doc.newScratch json: %v", err)
	}
	if _, err := s.Dispatch("editor.format", json.RawMessage(`{"docId":"cfg.json"}`)); err != nil {
		t.Fatalf("editor.format json: %v", err)
	}
	jsonSnap := mustSnapshot(t, s, "cfg.json")
	if !strings.Contains(snapshotText(jsonSnap), "\n  \"a\": 1,") {
		t.Fatalf("expected indented JSON, got %q", snapshotText(jsonSnap))
	}
}

func TestEditorIndentAndSmartNewline(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	defer s.Close()

	// 1. Go Tab / Shift+Tab on multi-line selection.
	if _, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"main.go","language":"go","text":"func main() {\na := 1\nb := 2\n}\n"}`)); err != nil {
		t.Fatalf("seed main.go: %v", err)
	}
	// Select across lines 1 and 2 ("a := 1\nb := 2").
	if _, err := s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"main.go","selections":[{"anchorOffset":14,"headOffset":27}]}`)); err != nil {
		t.Fatalf("setSelections: %v", err)
	}
	if _, err := s.Dispatch("editor.indent", json.RawMessage(`{"docId":"main.go","direction":"indent"}`)); err != nil {
		t.Fatalf("editor.indent: %v", err)
	}
	snap := mustSnapshot(t, s, "main.go")
	wantIndented := "func main() {\n\ta := 1\n\tb := 2\n}\n"
	if got := snapshotText(snap); got != wantIndented {
		t.Fatalf("multi-line indent mismatch:\ngot:  %q\nwant: %q", got, wantIndented)
	}
	// Shift+Tab unindents both lines cleanly.
	if _, err := s.Dispatch("editor.indent", json.RawMessage(`{"docId":"main.go","direction":"unindent"}`)); err != nil {
		t.Fatalf("editor.indent unindent: %v", err)
	}
	snap = mustSnapshot(t, s, "main.go")
	if got := snapshotText(snap); got != "func main() {\na := 1\nb := 2\n}\n" {
		t.Fatalf("multi-line unindent mismatch: %q", got)
	}

	// Collapsed caret Tab in Go inserts `\t`.
	if _, err := s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"main.go","selections":[{"anchorOffset":14,"headOffset":14}]}`)); err != nil {
		t.Fatalf("setSelections collapsed: %v", err)
	}
	if _, err := s.Dispatch("editor.indent", json.RawMessage(`{"docId":"main.go"}`)); err != nil {
		t.Fatalf("editor.indent collapsed: %v", err)
	}
	snap = mustSnapshot(t, s, "main.go")
	if got := snapshotText(snap); got != "func main() {\n\ta := 1\nb := 2\n}\n" {
		t.Fatalf("collapsed Go Tab mismatch: %q", got)
	}

	// 2. Dart smart Enter between `{}` splits onto 3 lines with indented middle caret!
	if _, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"app.dart","language":"dart","text":"void main() {}\n"}`)); err != nil {
		t.Fatalf("seed app.dart: %v", err)
	}
	if _, err := s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"app.dart","selections":[{"anchorOffset":13,"headOffset":13}]}`)); err != nil {
		t.Fatalf("setSelections dart: %v", err)
	}
	if _, err := s.Dispatch("editor.newlineIndent", json.RawMessage(`{"docId":"app.dart"}`)); err != nil {
		t.Fatalf("smart newlineIndent: %v", err)
	}
	dartSnap := mustSnapshot(t, s, "app.dart")
	wantSplit := "void main() {\n    \n}\n"
	if got := snapshotText(dartSnap); got != wantSplit {
		t.Fatalf("smart brace split mismatch:\ngot:  %q\nwant: %q", got, wantSplit)
	}
	if len(dartSnap.Selections) == 0 || dartSnap.Selections[0].HeadOffset != 18 {
		t.Fatalf("expected caret at offset 18 (end of indented middle line), got %+v", dartSnap.Selections)
	}

	// Shift+Enter (mode: "below") opens a new line below without splitting current line.
	if _, err := s.Dispatch("editor.typeText", json.RawMessage(`{"docId":"app.dart","text":"print(1);"}`)); err != nil {
		t.Fatalf("typeText: %v", err)
	}
	if _, err := s.Dispatch("editor.moveCursor", json.RawMessage(`{"docId":"app.dart","direction":"left"}`)); err != nil {
		t.Fatalf("moveCursor left: %v", err)
	}
	if _, err := s.Dispatch("editor.newlineIndent", json.RawMessage(`{"docId":"app.dart","mode":"below"}`)); err != nil {
		t.Fatalf("newlineIndent below: %v", err)
	}
	dartSnap = mustSnapshot(t, s, "app.dart")
	wantBelow := "void main() {\n    print(1);\n    \n}\n"
	if got := snapshotText(dartSnap); got != wantBelow {
		t.Fatalf("Shift+Enter below mismatch:\ngot:  %q\nwant: %q", got, wantBelow)
	}

	// Verify all 4 keymap presets stay conflict-free with editor.format added.
	for _, preset := range []string{"intellij", "vscode", "macos", "eclipse"} {
		res, err := s.Dispatch("keymap.setPreset", json.RawMessage(`{"preset":"`+preset+`"}`))
		if err != nil {
			t.Fatalf("keymap.setPreset %s: %v", preset, err)
		}
		profile := res.(session.KeymapProfile)
		if len(profile.Conflicts) != 0 {
			t.Fatalf("keymap preset %s has conflicts: %+v", preset, profile.Conflicts)
		}
	}
}

package session_test

import (
	"encoding/json"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestEditorPowerEditingWordDeleteNavigationClipboardAndLines(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	defer s.Close()

	src := "package main\n\nfunc main() {\n\tfmt.Println(\"hello world\")\n}\n"
	payload, _ := json.Marshal(map[string]any{"id": "edit.go", "language": "go", "text": src})
	if _, err := s.Dispatch("doc.newScratch", payload); err != nil {
		t.Fatalf("newScratch: %v", err)
	}

	// Move to end of line 0 ("package main"), then Ctrl+Backspace deletes "main".
	if _, err := s.Dispatch("editor.moveCursor", json.RawMessage(`{"docId":"edit.go","direction":"end"}`)); err != nil {
		t.Fatalf("end: %v", err)
	}
	if _, err := s.Dispatch("editor.deleteWordBackward", json.RawMessage(`{"docId":"edit.go"}`)); err != nil {
		t.Fatalf("deleteWordBackward: %v", err)
	}
	snapRes, _ := s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	if snap.Lines[0].Text != "package " {
		t.Fatalf("expected 'package ' after Ctrl+Backspace, got %q", snap.Lines[0].Text)
	}

	// Undo restores "package main".
	_, _ = s.Dispatch("edit.undo", json.RawMessage(`{}`))

	// Move to start, Ctrl+Delete deletes "package".
	_, _ = s.Dispatch("editor.moveCursor", json.RawMessage(`{"docId":"edit.go","direction":"docStart"}`))
	_, _ = s.Dispatch("editor.deleteWordForward", json.RawMessage(`{"docId":"edit.go"}`))
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	if got := snapRes.(editorview.EditorDisplaySnapshot).Lines[0].Text; got != " main" {
		t.Fatalf("expected ' main' after Ctrl+Delete, got %q", got)
	}
	_, _ = s.Dispatch("edit.undo", json.RawMessage(`{}`))

	// Ctrl+Right word navigation + selectWord.
	_, _ = s.Dispatch("editor.moveCursor", json.RawMessage(`{"docId":"edit.go","direction":"docStart"}`))
	_, _ = s.Dispatch("editor.moveCursor", json.RawMessage(`{"docId":"edit.go","direction":"wordRight","extend":true}`))
	selRes, _ := s.Dispatch("editor.getSelectedText", json.RawMessage(`{"docId":"edit.go"}`))
	if selRes.(map[string]any)["text"] != "package" {
		t.Fatalf("expected wordRight extend to select 'package', got %+v", selRes)
	}

	// Ctrl+/ toggleComment on line 3 (`\tfmt.Println("hello world")`).
	_, _ = s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"edit.go","selections":[{"anchorOffset":30,"headOffset":30}]}`))
	_, _ = s.Dispatch("editor.toggleComment", json.RawMessage(`{"docId":"edit.go"}`))
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	if got := snapRes.(editorview.EditorDisplaySnapshot).Lines[3].Text; got != "\t// fmt.Println(\"hello world\")" {
		t.Fatalf("expected commented line, got %q", got)
	}
	// Toggle comment again removes `// `.
	_, _ = s.Dispatch("editor.toggleComment", json.RawMessage(`{"docId":"edit.go"}`))
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	if got := snapRes.(editorview.EditorDisplaySnapshot).Lines[3].Text; got != "\tfmt.Println(\"hello world\")" {
		t.Fatalf("expected uncommented line, got %q", got)
	}

	// Ctrl+D duplicateLine + Ctrl+Y deleteLine.
	_, _ = s.Dispatch("editor.duplicateLine", json.RawMessage(`{"docId":"edit.go"}`))
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	if snapRes.(editorview.EditorDisplaySnapshot).TotalLines != 7 {
		t.Fatalf("expected 7 lines after duplicateLine, got %d", snapRes.(editorview.EditorDisplaySnapshot).TotalLines)
	}
	_, _ = s.Dispatch("editor.deleteLine", json.RawMessage(`{"docId":"edit.go"}`))
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	if snapRes.(editorview.EditorDisplaySnapshot).TotalLines != 6 {
		t.Fatalf("expected 6 lines after deleteLine, got %d", snapRes.(editorview.EditorDisplaySnapshot).TotalLines)
	}

	// Place caret on line 3 (`\tfmt.Println("hello world")`) and Alt+Shift+Up swaps line 3 with line 2.
	_, _ = s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"edit.go","selections":[{"anchorOffset":30,"headOffset":30}]}`))
	_, _ = s.Dispatch("editor.moveLine", json.RawMessage(`{"docId":"edit.go","direction":"up"}`))
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	if got := snapRes.(editorview.EditorDisplaySnapshot).Lines[2].Text; got != "\tfmt.Println(\"hello world\")" {
		t.Fatalf("expected line 3 moved up to line 2, got %q", got)
	}

	// Smart Enter (`editor.newlineIndent`) after `{` adds a tab indent.
	_, _ = s.Dispatch("edit.undo", json.RawMessage(`{}`))
	// Line 2 is `func main() {` (offsets 14..27).
	_, _ = s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"edit.go","selections":[{"anchorOffset":27,"headOffset":27}]}`))
	_, _ = s.Dispatch("editor.newlineIndent", json.RawMessage(`{"docId":"edit.go"}`))
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"edit.go","startLine":0,"maxLines":10}`))
	if got := snapRes.(editorview.EditorDisplaySnapshot).Lines[3].Text; got != "\t" {
		t.Fatalf("expected auto-indented tab line after '{', got %q", got)
	}
}

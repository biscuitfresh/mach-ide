package session_test

import (
	"encoding/json"
	"strings"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM3MultiCursorTypingBackspaceAndSingleStepUndo(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	src := "alpha\nbeta\ngamma\n"
	if _, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"multi.go","language":"go","text":"alpha\nbeta\ngamma\n"}`)); err != nil {
		t.Fatalf("newScratch: %v", err)
	}
	// Place carets at col 0 on line 0, line 1, line 2.
	if _, err := s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"multi.go","selections":[{"anchorOffset":0,"headOffset":0}]}`)); err != nil {
		t.Fatalf("setSelections: %v", err)
	}
	if _, err := s.Dispatch("editor.addCursor", json.RawMessage(`{"docId":"multi.go","line":1,"col":0}`)); err != nil {
		t.Fatalf("addCursor line 1: %v", err)
	}
	if _, err := s.Dispatch("editor.addCursor", json.RawMessage(`{"docId":"multi.go","line":2,"col":0}`)); err != nil {
		t.Fatalf("addCursor line 2: %v", err)
	}

	if _, err := s.Dispatch("editor.typeText", json.RawMessage(`{"docId":"multi.go","text":"// "}`)); err != nil {
		t.Fatalf("typeText: %v", err)
	}

	snapRes, err := s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"multi.go","startLine":0,"maxLines":10}`))
	if err != nil {
		t.Fatalf("displaySnapshot: %v", err)
	}
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	if len(snap.Selections) != 3 {
		t.Fatalf("expected 3 cursors in snapshot, got %d", len(snap.Selections))
	}
	if snap.Lines[0].Text != "// alpha" || snap.Lines[1].Text != "// beta" || snap.Lines[2].Text != "// gamma" {
		t.Fatalf("unexpected multi-cursor lines: %q, %q, %q", snap.Lines[0].Text, snap.Lines[1].Text, snap.Lines[2].Text)
	}

	// Backspace removes the space at all 3 carets atomically.
	if _, err := s.Dispatch("editor.backspace", json.RawMessage(`{"docId":"multi.go"}`)); err != nil {
		t.Fatalf("backspace: %v", err)
	}
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"multi.go","startLine":0,"maxLines":10}`))
	snap = snapRes.(editorview.EditorDisplaySnapshot)
	if snap.Lines[0].Text != "//alpha" || snap.Lines[1].Text != "//beta" || snap.Lines[2].Text != "//gamma" {
		t.Fatalf("unexpected post-backspace lines: %q, %q, %q", snap.Lines[0].Text, snap.Lines[1].Text, snap.Lines[2].Text)
	}

	// Undo backspace, then undo typeText -> restores original text in 2 transactions.
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("undo 1: %v", err)
	}
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("undo 2: %v", err)
	}
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"multi.go","startLine":0,"maxLines":10}`))
	snap = snapRes.(editorview.EditorDisplaySnapshot)
	got := snap.Lines[0].Text + "\n" + snap.Lines[1].Text + "\n" + snap.Lines[2].Text + "\n"
	if got != src {
		t.Fatalf("expected %q after undo, got %q", src, got)
	}
}

func TestM3RectangularSelectAndUTF8CursorMovement(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	if _, err := s.Dispatch("doc.newScratch", json.RawMessage(`{"id":"rect.go","language":"go","text":"foo_1 🚀\nfoo_2 🚀\nfoo_3 🚀\n"}`)); err != nil {
		t.Fatalf("newScratch: %v", err)
	}
	// Rectangular select cols 0..3 ("foo") across lines 0..2 and replace with "bar".
	if _, err := s.Dispatch("editor.rectangularSelect", json.RawMessage(`{"docId":"rect.go","startLine":0,"startCol":0,"endLine":2,"endCol":3}`)); err != nil {
		t.Fatalf("rectangularSelect: %v", err)
	}
	if _, err := s.Dispatch("editor.typeText", json.RawMessage(`{"docId":"rect.go","text":"bar"}`)); err != nil {
		t.Fatalf("typeText: %v", err)
	}
	snapRes, _ := s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"rect.go","startLine":0,"maxLines":10}`))
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	if snap.Lines[0].Text != "bar_1 🚀" || snap.Lines[1].Text != "bar_2 🚀" || snap.Lines[2].Text != "bar_3 🚀" {
		t.Fatalf("unexpected rectangular replacement: %+v", snap.Lines)
	}

	// Move to end of line 0 (after 4-byte emoji), then left 1 rune with extend=true -> selects 🚀 cleanly.
	if _, err := s.Dispatch("editor.setSelections", json.RawMessage(`{"docId":"rect.go","selections":[{"anchorOffset":0,"headOffset":0}]}`)); err != nil {
		t.Fatalf("setSelections: %v", err)
	}
	if _, err := s.Dispatch("editor.moveCursor", json.RawMessage(`{"docId":"rect.go","direction":"end","extend":false}`)); err != nil {
		t.Fatalf("moveCursor end: %v", err)
	}
	if _, err := s.Dispatch("editor.moveCursor", json.RawMessage(`{"docId":"rect.go","direction":"left","extend":true}`)); err != nil {
		t.Fatalf("moveCursor left extend: %v", err)
	}
	if _, err := s.Dispatch("editor.typeText", json.RawMessage(`{"docId":"rect.go","text":"OK"}`)); err != nil {
		t.Fatalf("replace emoji: %v", err)
	}
	snapRes, _ = s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"rect.go","startLine":0,"maxLines":10}`))
	snap = snapRes.(editorview.EditorDisplaySnapshot)
	if snap.Lines[0].Text != "bar_1 OK" {
		t.Fatalf("expected UTF-8 emoji to be replaced cleanly, got %q", snap.Lines[0].Text)
	}
}

func TestM3CodeFoldingAndSoftWrap(t *testing.T) {
	s := session.New(vfs.NewMemFS())
	goSrc := strings.Join([]string{
		"package main",
		"",
		"func computeLongValue() int {",
		"	x := 1",
		"	y := 2",
		"	return x + y",
		"}",
		"",
		"func main() {",
		"	_ = computeLongValue()",
		"}",
	}, "\n") + "\n"
	payload, _ := json.Marshal(map[string]any{"id": "fold.go", "language": "go", "text": goSrc})
	if _, err := s.Dispatch("doc.newScratch", payload); err != nil {
		t.Fatalf("newScratch: %v", err)
	}

	// Line 2 is `func computeLongValue() int {` (0-based).
	foldRes, err := s.Dispatch("editor.toggleFold", json.RawMessage(`{"docId":"fold.go","line":2}`))
	if err != nil {
		t.Fatalf("toggleFold: %v", err)
	}
	fm := foldRes.(map[string]any)
	if fm["folded"] != true {
		t.Fatalf("expected line 2 to fold, got %+v", fm)
	}

	snapRes, _ := s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"fold.go","startLine":0,"maxLines":20}`))
	snap := snapRes.(editorview.EditorDisplaySnapshot)
	var sawFoldedLine bool
	for _, ln := range snap.Lines {
		if ln.LineNumber == 3 && ln.Folded && ln.FoldHiddenLines >= 4 {
			sawFoldedLine = true
		}
		if ln.LineNumber == 4 || ln.LineNumber == 5 || ln.LineNumber == 6 {
			t.Fatalf("line %d should be hidden by fold, got %+v", ln.LineNumber, ln)
		}
	}
	if !sawFoldedLine {
		t.Fatalf("expected folded line 3 in snapshot, got %+v", snap.Lines)
	}

	// Unfold line 2.
	if _, err := s.Dispatch("editor.toggleFold", json.RawMessage(`{"docId":"fold.go","line":2}`)); err != nil {
		t.Fatalf("unfold: %v", err)
	}

	// Enable SoftWrapColumn = 40 via prefs.set and verify a long line wraps without breaking UTF-8.
	prefs := session.DefaultPreferences()
	prefs.SoftWrapColumn = 40
	prefsRaw, _ := json.Marshal(prefs)
	if _, err := s.Dispatch("prefs.set", prefsRaw); err != nil {
		t.Fatalf("prefs.set: %v", err)
	}
	longLine := "package main\n// " + strings.Repeat("🚀abc", 20) + "\n"
	longPayload, _ := json.Marshal(map[string]any{"id": "wrap.go", "language": "go", "text": longLine})
	if _, err := s.Dispatch("doc.newScratch", longPayload); err != nil {
		t.Fatalf("newScratch wrap: %v", err)
	}
	wrapRes, err := s.Dispatch("editor.displaySnapshot", json.RawMessage(`{"docId":"wrap.go","startLine":0,"maxLines":20}`))
	if err != nil {
		t.Fatalf("displaySnapshot wrap: %v", err)
	}
	wrapSnap := wrapRes.(editorview.EditorDisplaySnapshot)
	if wrapSnap.SoftWrapColumn != 40 {
		t.Fatalf("expected SoftWrapColumn=40, got %d", wrapSnap.SoftWrapColumn)
	}
	segCount := 0
	var rebuilt strings.Builder
	for _, ln := range wrapSnap.Lines {
		if ln.LineNumber == 2 {
			segCount++
			rebuilt.WriteString(ln.Text)
		}
	}
	if segCount < 3 {
		t.Fatalf("expected >= 3 wrapped segments for long line, got %d", segCount)
	}
	if rebuilt.String() != "// "+strings.Repeat("🚀abc", 20) {
		t.Fatalf("wrapped segments corrupted UTF-8 line: %q", rebuilt.String())
	}
}

func TestM3DockLayoutPersistenceAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	osfs := vfs.NewOSFS(dir)
	if _, err := osfs.WriteFileAtomic(dir+"/go.mod", []byte("module example.com/demo\n\ngo 1.26\n"), "seed"); err != nil {
		t.Fatalf("seed go.mod: %v", err)
	}

	s1 := session.New(osfs)
	openRaw, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s1.Dispatch("workspace.open", openRaw); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}

	custom := session.DockLayout{
		ShowProject:          true,
		ShowBottom:           false,
		ShowFlutterInspector: true,
		LeftWidth:            310,
		RightWidth:           280,
		BottomHeight:         160,
		EditorSplitMode:      "vertical",
		DetachedPanels:       []string{"flutterInspector"},
	}
	customRaw, _ := json.Marshal(custom)
	if _, err := s1.Dispatch("workspace.setDockLayout", customRaw); err != nil {
		t.Fatalf("setDockLayout: %v", err)
	}

	// Simulate fresh IDE session restart on the same workspace directory.
	s2 := session.New(vfs.NewOSFS(dir))
	if _, err := s2.Dispatch("workspace.open", openRaw); err != nil {
		t.Fatalf("s2 workspace.open: %v", err)
	}
	gotRes, err := s2.Dispatch("workspace.getDockLayout", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("s2 getDockLayout: %v", err)
	}
	got := gotRes.(session.DockLayout)
	if got.EditorSplitMode != "vertical" || got.LeftWidth != 310 || got.ShowBottom != false || len(got.DetachedPanels) != 1 || got.DetachedPanels[0] != "flutterInspector" {
		t.Fatalf("expected persisted dock layout after restart, got %+v", got)
	}
}

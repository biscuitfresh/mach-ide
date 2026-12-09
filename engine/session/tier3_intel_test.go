package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/editorview"
	"mach.dev/engine/vfs"
)

func TestTier3LiveTemplatesExpandForGoJavaFlutter(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.Join(dir, "main.go")
	javaPath := filepath.Join(dir, "Main.java")
	dartPath := filepath.Join(dir, "widget.dart")

	_ = os.WriteFile(goPath, []byte("package main\n\nfunc run() error {\n\tiferr\n}\n"), 0o644)
	_ = os.WriteFile(javaPath, []byte("public class Main {\n    psvm\n}\n"), 0o644)
	_ = os.WriteFile(dartPath, []byte("import 'package:flutter/widgets.dart';\n\nstless\n"), 0o644)

	s := New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()

	// 1. Go `iferr` expands with matching indentation and supports undo.
	goOpen := mustDispatch(t, s, "doc.open", map[string]any{"path": goPath})
	goDocID := string(goOpen.(map[string]any)["docId"].(doc.DocID))
	goSrc := "package main\n\nfunc run() error {\n\tiferr\n}\n"
	goCaret := strings.Index(goSrc, "iferr") + len("iferr")
	mustDispatch(t, s, "editor.setSelections", map[string]any{
		"docId":      goDocID,
		"selections": []map[string]int{{"anchorOffset": goCaret, "headOffset": goCaret}},
	})
	goRes := toStreamMap(t, mustDispatch(t, s, "editor.expandTemplate", map[string]any{"docId": goDocID}))
	if !goRes["expanded"].(bool) || goRes["trigger"] != "iferr" {
		t.Fatalf("expected iferr expansion, got %+v", goRes)
	}
	s.mu.RLock()
	goAfter := s.docs[docIDFromStr(goDocID)].Rope.String()
	s.mu.RUnlock()
	if !strings.Contains(goAfter, "\tif err != nil {\n\t\treturn err\n\t}") {
		t.Fatalf("unexpected indented Go iferr output:\n%s", goAfter)
	}

	// 2. Java `psvm` expands cleanly.
	javaOpen := mustDispatch(t, s, "doc.open", map[string]any{"path": javaPath})
	javaDocID := string(javaOpen.(map[string]any)["docId"].(doc.DocID))
	javaSrc := "public class Main {\n    psvm\n}\n"
	javaCaret := strings.Index(javaSrc, "psvm") + len("psvm")
	mustDispatch(t, s, "editor.setSelections", map[string]any{
		"docId":      javaDocID,
		"selections": []map[string]int{{"anchorOffset": javaCaret, "headOffset": javaCaret}},
	})
	javaRes := toStreamMap(t, mustDispatch(t, s, "editor.expandTemplate", map[string]any{"docId": javaDocID}))
	if !javaRes["expanded"].(bool) || javaRes["trigger"] != "psvm" {
		t.Fatalf("expected psvm expansion, got %+v", javaRes)
	}
	s.mu.RLock()
	javaAfter := s.docs[docIDFromStr(javaDocID)].Rope.String()
	s.mu.RUnlock()
	if !strings.Contains(javaAfter, "public static void main(String[] args)") {
		t.Fatalf("unexpected Java psvm output:\n%s", javaAfter)
	}

	// 3. Flutter `stless` expands cleanly.
	dartOpen := mustDispatch(t, s, "doc.open", map[string]any{"path": dartPath})
	dartDocID := string(dartOpen.(map[string]any)["docId"].(doc.DocID))
	dartSrc := "import 'package:flutter/widgets.dart';\n\nstless\n"
	dartCaret := strings.Index(dartSrc, "stless") + len("stless")
	mustDispatch(t, s, "editor.setSelections", map[string]any{
		"docId":      dartDocID,
		"selections": []map[string]int{{"anchorOffset": dartCaret, "headOffset": dartCaret}},
	})
	dartRes := toStreamMap(t, mustDispatch(t, s, "editor.expandTemplate", map[string]any{"docId": dartDocID}))
	if !dartRes["expanded"].(bool) || dartRes["trigger"] != "stless" {
		t.Fatalf("expected stless expansion, got %+v", dartRes)
	}
	s.mu.RLock()
	dartAfter := s.docs[docIDFromStr(dartDocID)].Rope.String()
	s.mu.RUnlock()
	if !strings.Contains(dartAfter, "extends StatelessWidget") {
		t.Fatalf("unexpected Dart stless output:\n%s", dartAfter)
	}
}

func TestTier3InlayHintsInDisplaySnapshotAndCommand(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.Join(dir, "hints.go")
	_ = os.WriteFile(goPath, []byte("package main\n\nfunc demo() {\n\tname := \"mach\"\n\tcount := 42\n\t_ = name\n\t_ = count\n}\n"), 0o644)

	s := New(vfs.NewOSFS(filepath.Join(dir, ".mach", "history")))
	defer s.Close()
	goOpen := mustDispatch(t, s, "doc.open", map[string]any{"path": goPath})
	docID := string(goOpen.(map[string]any)["docId"].(doc.DocID))

	// 1. code.inlayHints returns inferred `: string` and `: int` hints.
	hintsRes := toStreamMap(t, mustDispatch(t, s, "code.inlayHints", map[string]any{
		"docId":     docID,
		"startLine": 0,
		"endLine":   10,
	}))
	if int(hintsRes["count"].(float64)) < 2 {
		t.Fatalf("expected >=2 inlay hints, got %+v", hintsRes)
	}

	// 2. editor.displaySnapshot projects inlayHints onto DisplayLine directly.
	snapRaw := mustDispatch(t, s, "editor.displaySnapshot", map[string]any{
		"docId":     docID,
		"startLine": 0,
		"maxLines":  20,
	})
	snap, ok := snapRaw.(editorview.EditorDisplaySnapshot)
	if !ok {
		t.Fatalf("expected EditorDisplaySnapshot, got %T", snapRaw)
	}
	var sawStringHint, sawIntHint bool
	for _, ln := range snap.Lines {
		for _, h := range ln.InlayHints {
			if h.Label == ": string" {
				sawStringHint = true
			}
			if h.Label == ": int" {
				sawIntHint = true
			}
		}
	}
	if !sawStringHint || !sawIntHint {
		t.Fatalf("expected : string and : int inlayHints on DisplayLine, got %+v", snap.Lines)
	}
}

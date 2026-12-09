package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/lsp"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestTier2SignatureHelpInProcessAndCrossFile(t *testing.T) {
	dir := t.TempDir()
	helperGo := filepath.Join(dir, "math_helper.go")
	mainGo := filepath.Join(dir, "main.go")
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/t2\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(helperGo, []byte("package main\n\nfunc ComputeDiscount(subtotal float64, rate float64, label string) float64 {\n\treturn subtotal * rate\n}\n"), 0o644)
	mainSrc := `package main

import "fmt"

func computeTotal(price float64, qty int, discount float64) float64 {
	return price * float64(qty) - discount
}

func main() {
	_ = computeTotal(9.99, 2, 0.5)
	_ = ComputeDiscount(100, 0.1, "vip")
	fmt.Printf("%f", 1.0)
}
`
	_ = os.WriteFile(mainGo, []byte(mainSrc), 0o644)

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

	// 1. Local function call: caret right after `computeTotal(9.99, ` (2nd arg -> activeParameter == 1).
	req1, _ := json.Marshal(map[string]any{"docId": mainGo, "line": 9, "col": 24})
	raw1, err := s.Dispatch("code.signatureHelp", req1)
	if err != nil {
		t.Fatalf("code.signatureHelp local: %v", err)
	}
	m1 := raw1.(map[string]any)
	sigs1 := m1["signatures"].([]lsp.SignatureInfo)
	if len(sigs1) == 0 || !strings.Contains(sigs1[0].Label, "computeTotal") {
		t.Fatalf("expected computeTotal signature, got %+v", m1)
	}
	if m1["activeParameter"] != 1 || len(sigs1[0].Parameters) != 3 {
		t.Fatalf("expected activeParameter=1 and 3 params, got active=%v params=%+v", m1["activeParameter"], sigs1[0].Parameters)
	}

	// 2. Cross-file workspace function (unopened math_helper.go via StubIndex): 3rd arg -> activeParameter == 2.
	req2, _ := json.Marshal(map[string]any{"docId": mainGo, "line": 10, "col": 32})
	raw2, err := s.Dispatch("code.signatureHelp", req2)
	if err != nil {
		t.Fatalf("code.signatureHelp cross-file: %v", err)
	}
	m2 := raw2.(map[string]any)
	sigs2 := m2["signatures"].([]lsp.SignatureInfo)
	if len(sigs2) == 0 || !strings.Contains(sigs2[0].Label, "ComputeDiscount") || m2["activeParameter"] != 2 {
		t.Fatalf("expected ComputeDiscount signature with activeParameter=2, got %+v", m2)
	}

	// 3. Stdlib builtin fmt.Printf: 2nd arg -> activeParameter == 1.
	req3, _ := json.Marshal(map[string]any{"docId": mainGo, "line": 11, "col": 20})
	raw3, err := s.Dispatch("code.signatureHelp", req3)
	if err != nil {
		t.Fatalf("code.signatureHelp builtin: %v", err)
	}
	m3 := raw3.(map[string]any)
	sigs3 := m3["signatures"].([]lsp.SignatureInfo)
	if len(sigs3) == 0 || !strings.Contains(sigs3[0].Label, "Printf") || m3["activeParameter"] != 1 {
		t.Fatalf("expected fmt.Printf signature with activeParameter=1, got %+v", m3)
	}
}

func TestTier2StickyScopesAndOverviewMarkersInSnapshot(t *testing.T) {
	dir := t.TempDir()
	javaFile := filepath.Join(dir, "OrderService.java")
	src := strings.Join([]string{
		"package com.example;",
		"",
		"public class OrderService {",
		"    private int count;",
		"",
		"    public void process(int id) {",
		"        int a = id + 1;",
		"        int b = a + 2;",
		"        int c = b + 3;",
		"        int d = c + 4;",
		"        int e = d + 5;",
		"        int f = e + 6;",
		"        System.out.println(f);",
		"    }",
		"}",
		"",
	}, "\n")
	_ = os.WriteFile(javaFile, []byte(src), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()
	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatal(err)
	}
	openDoc, _ := json.Marshal(map[string]any{"path": javaFile})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatal(err)
	}

	// Add a breakpoint on line 7 and a bookmark on line 10 so OverviewMarkers reflects both.
	bpReq, _ := json.Marshal(map[string]any{"docId": javaFile, "line": 7})
	if _, err := s.Dispatch("debug.setBreakpoint", bpReq); err != nil {
		t.Fatal(err)
	}
	bmReq, _ := json.Marshal(map[string]any{"docId": javaFile, "line": 10, "mnemonic": "2"})
	if _, err := s.Dispatch("navigate.toggleBookmark", bmReq); err != nil {
		t.Fatal(err)
	}

	// At startLine=0, StickyScopes is empty (zero overhead at top of file).
	topReq, _ := json.Marshal(map[string]any{"docId": javaFile, "startLine": 0, "maxLines": 10})
	topRaw, _ := s.Dispatch("editor.displaySnapshot", topReq)
	topSnap := topRaw.(editorview.EditorDisplaySnapshot)
	if len(topSnap.StickyScopes) != 0 {
		t.Fatalf("expected 0 sticky scopes at startLine=0, got %+v", topSnap.StickyScopes)
	}

	// Scrolled to line 10 (inside OrderService -> process), StickyScopes returns outermost -> innermost!
	midReq, _ := json.Marshal(map[string]any{"docId": javaFile, "startLine": 9, "maxLines": 8})
	midRaw, _ := s.Dispatch("editor.displaySnapshot", midReq)
	midSnap := midRaw.(editorview.EditorDisplaySnapshot)
	if len(midSnap.StickyScopes) != 2 {
		t.Fatalf("expected 2 sticky scopes [class, method], got %+v", midSnap.StickyScopes)
	}
	if !strings.Contains(midSnap.StickyScopes[0].Text, "class OrderService") ||
		!strings.Contains(midSnap.StickyScopes[1].Text, "void process") {
		t.Fatalf("unexpected sticky scope order/text: %+v", midSnap.StickyScopes)
	}

	var sawBP, sawBM bool
	for _, mk := range midSnap.OverviewMarkers {
		if mk.Line == 7 && mk.Kind == "breakpoint" {
			sawBP = true
		}
		if mk.Line == 10 && mk.Kind == "bookmark" {
			sawBM = true
		}
	}
	if !sawBP || !sawBM {
		t.Fatalf("expected breakpoint(7) and bookmark(10) in OverviewMarkers, got %+v", midSnap.OverviewMarkers)
	}
}

func TestTier2SelectNextOccurrenceMultiCursorEditAndUndo(t *testing.T) {
	dir := t.TempDir()
	goFile := filepath.Join(dir, "counter.go")
	src := "package demo\n\nfunc run() int {\n\tcount := 1\n\tcount += 2\n\treturn count\n}\n"
	_ = os.WriteFile(goFile, []byte(src), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()
	openDoc, _ := json.Marshal(map[string]any{"path": goFile})
	if _, err := s.Dispatch("doc.open", openDoc); err != nil {
		t.Fatal(err)
	}

	// Place caret on first `count`.
	firstIdx := strings.Index(src, "count")
	setSel, _ := json.Marshal(map[string]any{
		"docId":      goFile,
		"selections": []map[string]any{{"anchorOffset": firstIdx + 2, "headOffset": firstIdx + 2}},
	})
	if _, err := s.Dispatch("editor.setSelections", setSel); err != nil {
		t.Fatal(err)
	}

	// 1st Alt+J selects word `count`, 2nd & 3rd add the other two occurrences.
	nextReq, _ := json.Marshal(map[string]any{"docId": goFile})
	for expectedCount := 1; expectedCount <= 3; expectedCount++ {
		resRaw, err := s.Dispatch("editor.selectNextOccurrence", nextReq)
		if err != nil {
			t.Fatalf("selectNextOccurrence #%d: %v", expectedCount, err)
		}
		m := resRaw.(map[string]any)
		if m["count"] != expectedCount || m["needle"] != "count" {
			t.Fatalf("step %d: expected count=%d needle=count, got %+v", expectedCount, expectedCount, m)
		}
	}

	// Type `total` across all 3 selections in one atomic transaction!
	typeReq, _ := json.Marshal(map[string]any{"docId": goFile, "text": "total"})
	if _, err := s.Dispatch("editor.typeText", typeReq); err != nil {
		t.Fatalf("editor.typeText: %v", err)
	}
	snapReq, _ := json.Marshal(map[string]any{"docId": goFile, "startLine": 0, "maxLines": 20})
	snapRaw, _ := s.Dispatch("editor.displaySnapshot", snapReq)
	snap := snapRaw.(editorview.EditorDisplaySnapshot)
	var joined strings.Builder
	for _, ln := range snap.Lines {
		joined.WriteString(ln.Text + "\n")
	}
	if strings.Count(joined.String(), "total") != 3 || strings.Contains(joined.String(), "count") {
		t.Fatalf("expected all 3 occurrences renamed to total, got:\n%s", joined.String())
	}

	// Collapse multi-cursor back to 1.
	colReq, _ := json.Marshal(map[string]any{"docId": goFile, "collapse": true})
	colRaw, err := s.Dispatch("editor.selectNextOccurrence", colReq)
	if err != nil || colRaw.(map[string]any)["count"] != 1 {
		t.Fatalf("expected collapse to 1 cursor, got %+v err=%v", colRaw, err)
	}

	// Single undo restores all 3 occurrences of `count`!
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("edit.undo: %v", err)
	}
	undoRaw, _ := s.Dispatch("editor.displaySnapshot", snapReq)
	undoSnap := undoRaw.(editorview.EditorDisplaySnapshot)
	var undoJoined strings.Builder
	for _, ln := range undoSnap.Lines {
		undoJoined.WriteString(ln.Text + "\n")
	}
	if strings.Count(undoJoined.String(), "count") != 3 {
		t.Fatalf("expected single undo to restore all 3 count occurrences, got:\n%s", undoJoined.String())
	}
}

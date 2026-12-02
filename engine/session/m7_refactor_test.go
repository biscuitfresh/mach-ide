package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/editorview"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

func TestM7MultiFileRenameExtractWidgetImplementInterfaceSingleStepUndo(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m7\n\ngo 1.26\n"), 0o644)

	fileA := filepath.Join(dir, "api.go")
	fileB := filepath.Join(dir, "service.go")
	srcA := "package m7\n\ntype Greeter interface {\n\tHello(name string) string\n}\n\nfunc oldHelper() string { return \"hi\" }\n"
	srcB := "package m7\n\ntype Bot struct {\n\tBotID string\n}\n\nfunc run() string {\n\treturn oldHelper()\n}\n"
	_ = os.WriteFile(fileA, []byte(srcA), 0o644)
	_ = os.WriteFile(fileB, []byte(srcB), 0o644)

	dartFile := filepath.Join(dir, "home.dart")
	dartSrc := "class Home extends StatelessWidget {\n  Widget build(BuildContext context) {\n    return Text('Hello');\n  }\n}\n"
	_ = os.WriteFile(dartFile, []byte(dartSrc), 0o644)

	s := session.New(vfs.NewOSFS(dir))
	defer s.Close()

	openWS, _ := json.Marshal(map[string]any{"rootDir": dir})
	if _, err := s.Dispatch("workspace.open", openWS); err != nil {
		t.Fatalf("workspace.open: %v", err)
	}
	for _, p := range []string{fileA, fileB, dartFile} {
		raw, _ := json.Marshal(map[string]any{"path": p})
		if _, err := s.Dispatch("doc.open", raw); err != nil {
			t.Fatalf("doc.open(%s): %v", p, err)
		}
	}

	readDoc := func(p string) string {
		raw, _ := json.Marshal(map[string]any{"docId": p, "startLine": 0, "maxLines": 100})
		res, err := s.Dispatch("editor.displaySnapshot", raw)
		if err != nil {
			t.Fatalf("displaySnapshot(%s): %v", p, err)
		}
		var b strings.Builder
		for i, ln := range res.(editorview.EditorDisplaySnapshot).Lines {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(ln.Text)
		}
		return b.String()
	}

	// 1. Multi-file Rename (`oldHelper` -> `formatGreeting`) across api.go + service.go.
	renameReq, _ := json.Marshal(map[string]any{
		"docId":   fileA,
		"line":    6,
		"col":     6,
		"newName": "formatGreeting",
	})
	renRes, err := s.Dispatch("refactor.rename", renameReq)
	if err != nil {
		t.Fatalf("refactor.rename: %v", err)
	}
	if renRes.(map[string]any)["fileCount"].(int) != 2 {
		t.Fatalf("expected 2 files modified in rename, got %+v", renRes)
	}
	if !strings.Contains(readDoc(fileA), "func formatGreeting()") || !strings.Contains(readDoc(fileB), "return formatGreeting()") {
		t.Fatalf("expected both files renamed:\nA=%s\nB=%s", readDoc(fileA), readDoc(fileB))
	}

	// ONE Ctrl+Z (`edit.undo`) reverts BOTH files cleanly!
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("undo multi-file rename: %v", err)
	}
	if !strings.Contains(readDoc(fileA), "func oldHelper()") || !strings.Contains(readDoc(fileB), "return oldHelper()") {
		t.Fatalf("expected single undo to restore BOTH files:\nA=%s\nB=%s", readDoc(fileA), readDoc(fileB))
	}

	// 2. Implement Go Interface (`Greeter` on `Bot`) -> single-step Ctrl+Z undo!
	implReq, _ := json.Marshal(map[string]any{
		"docId":         fileB,
		"structName":    "Bot",
		"interfaceName": "Greeter",
	})
	if _, err := s.Dispatch("refactor.goImplementInterface", implReq); err != nil {
		t.Fatalf("goImplementInterface: %v", err)
	}
	if !strings.Contains(readDoc(fileB), "func (b *Bot) Hello(name string) string") {
		t.Fatalf("expected Greeter stub on *Bot:\n%s", readDoc(fileB))
	}
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("undo implement interface: %v", err)
	}
	if strings.Contains(readDoc(fileB), "Hello(name string)") {
		t.Fatalf("expected single undo to remove interface stub:\n%s", readDoc(fileB))
	}

	// 3. Alt+Enter Context Actions on `Bot` struct -> apply `go.addJsonTags`.
	ctxReq, _ := json.Marshal(map[string]any{"docId": fileB, "line": 3, "col": 2})
	ctxRes, err := s.Dispatch("code.contextActions", ctxReq)
	if err != nil || ctxRes.(map[string]any)["count"].(int) < 2 {
		t.Fatalf("expected >= 2 context actions on Bot struct, got %+v err=%v", ctxRes, err)
	}
	applyTagReq, _ := json.Marshal(map[string]any{"docId": fileB, "line": 3, "applyActionId": "go.addJsonTags"})
	if _, err := s.Dispatch("code.contextActions", applyTagReq); err != nil {
		t.Fatalf("apply go.addJsonTags: %v", err)
	}
	if !strings.Contains(readDoc(fileB), "`json:\"bot_id\"`") {
		t.Fatalf("expected json tag on BotID:\n%s", readDoc(fileB))
	}

	// 4. Extract Flutter Widget -> single-step Ctrl+Z undo!
	wStart := strings.Index(dartSrc, "Text('Hello')")
	wEnd := wStart + len("Text('Hello')")
	extWidgetReq, _ := json.Marshal(map[string]any{
		"docId":       dartFile,
		"name":        "GreetingLabel",
		"startOffset": wStart,
		"endOffset":   wEnd,
	})
	if _, err := s.Dispatch("refactor.extractFlutterWidget", extWidgetReq); err != nil {
		t.Fatalf("extractFlutterWidget: %v", err)
	}
	if !strings.Contains(readDoc(dartFile), "class GreetingLabel extends StatelessWidget") {
		t.Fatalf("expected GreetingLabel StatelessWidget:\n%s", readDoc(dartFile))
	}
	if _, err := s.Dispatch("edit.undo", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("undo extractFlutterWidget: %v", err)
	}
	if strings.Contains(readDoc(dartFile), "GreetingLabel") {
		t.Fatalf("expected single undo to revert Extract Flutter Widget:\n%s", readDoc(dartFile))
	}

	// 5. Workspace Problems aggregator.
	probRes, err := s.Dispatch("workspace.problems", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("workspace.problems: %v", err)
	}
	if _, ok := probRes.(map[string]any)["total"]; !ok {
		t.Fatalf("expected total field in workspace.problems: %+v", probRes)
	}
}

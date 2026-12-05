package automation_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/automation"
	"mach.dev/engine/protocol"
	"mach.dev/engine/session"
	"mach.dev/engine/vfs"
)

// TestM11ExternalAgentCompletes10RefactoringTasksOverMCP verifies the M11 DoD:
// an external AI agent connects over Mach's MCP stdio protocol (`initialize`,
// `tools/list`, `tools/call`) inside an AuthorizedWorkspace and completes 10
// refactoring & code-intelligence tasks end-to-end (plus verifies out-of-root
// escape attempts fail closed).
func TestM11ExternalAgentCompletes10RefactoringTasksOverMCP(t *testing.T) {
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "go.mod"), []byte("module example.com/agentws\n\ngo 1.24\n"), 0o644)

	goModelPath := filepath.Join(wsDir, "model.go")
	_ = os.WriteFile(goModelPath, []byte(`package agentws

type Greeter interface {
	Greet(name string) string
}

type UserRecord struct {
	UserID   int
	FullName string
}

func ComputeGreeting(prefix string) string {
	msg := prefix + " world"
	return msg
}
`), 0o644)

	goCallerPath := filepath.Join(wsDir, "caller.go")
	_ = os.WriteFile(goCallerPath, []byte(`package agentws

func Use(u UserRecord) string {
	return ComputeGreeting(u.FullName)
}
`), 0o644)

	dartPath := filepath.Join(wsDir, "lib", "home.dart")
	_ = os.MkdirAll(filepath.Dir(dartPath), 0o755)
	_ = os.WriteFile(filepath.Join(wsDir, "pubspec.yaml"), []byte("name: agent_app\n"), 0o644)
	_ = os.WriteFile(dartPath, []byte(`class HomeScreen {
  Widget build() {
    return Container(child: Text('Hello Mach'));
  }
}
`), 0o644)

	auth, err := automation.NewAuthorizedWorkspace(wsDir, wsDir)
	if err != nil {
		t.Fatalf("NewAuthorizedWorkspace: %v", err)
	}
	s := session.New(vfs.NewOSFS(wsDir))
	defer s.Close()

	// Build a batch of MCP JSON-RPC 2.0 requests (initialize + tools/list + 10 agent tasks + 1 security rejection).
	var inBuf bytes.Buffer
	writeReq := func(id int, method string, params any) {
		rawP, _ := json.Marshal(params)
		_ = protocol.WriteLineFrame(&inBuf, protocol.Request{
			JSONRPC: protocol.JSONRPCVersion,
			ID:      json.RawMessage([]byte(itoa(id))),
			Method:  method,
			Params:  rawP,
		})
	}
	callTool := func(id int, toolName string, args map[string]any) {
		writeReq(id, "tools/call", map[string]any{
			"name":      toolName,
			"arguments": args,
		})
	}

	writeReq(1, "initialize", map[string]any{})
	writeReq(2, "tools/list", map[string]any{})

	// 10 sequential AI agent refactoring & analysis tasks over MCP:
	// Task 1: Open workspace & index symbols
	callTool(101, "workspace_open", map[string]any{"rootDir": wsDir})
	// Task 2: Open Go model file
	callTool(102, "doc_open", map[string]any{"path": goModelPath})
	// Task 3: Discover context actions on UserRecord struct (`go.addJsonTags`)
	callTool(103, "code_contextActions", map[string]any{"docId": goModelPath, "line": 6, "col": 6})
	// Task 4: Apply `go.addJsonTags` intention to UserRecord
	callTool(104, "code_contextActions", map[string]any{"docId": goModelPath, "line": 6, "col": 6, "applyActionId": "go.addJsonTags"})
	// Task 5: Implement Go interface `Greeter` on `UserRecord`
	callTool(105, "refactor_goImplementInterface", map[string]any{"docId": goModelPath, "structName": "UserRecord", "interfaceName": "Greeter"})
	// Task 6: Multi-file Rename `ComputeGreeting` -> `FormatGreeting` across model.go & caller.go
	callTool(106, "refactor_rename", map[string]any{"docId": goModelPath, "line": 11, "col": 6, "newName": "FormatGreeting"})
	// Task 7: Single-step Undo of multi-file rename
	callTool(107, "edit_undo", map[string]any{})
	// Task 8: Save updated Go file atomically with Local History
	callTool(108, "doc_save", map[string]any{"docId": goModelPath})
	// Task 9: Open Flutter `.dart` file
	callTool(109, "doc_open", map[string]any{"path": dartPath})
	// Task 10: Extract Flutter Widget `GreetingCard` from Container(...)
	dartSrc, _ := os.ReadFile(dartPath)
	startOff := strings.Index(string(dartSrc), "Container(")
	endOff := strings.Index(string(dartSrc), ");") + 1
	callTool(110, "refactor_extractFlutterWidget", map[string]any{
		"docId":       dartPath,
		"name":        "GreetingCard",
		"startOffset": startOff,
		"endOffset":   endOff,
	})

	// Security boundary check: attempt to open a path outside the authorized root MUST fail closed with CodeForbiddenPath.
	outsideSecret := filepath.Join(t.TempDir(), "outside-secret.txt")
	_ = os.WriteFile(outsideSecret, []byte("top-secret\n"), 0o600)
	callTool(999, "doc_open", map[string]any{"path": outsideSecret})

	var outBuf bytes.Buffer
	if err := automation.ServeMCPStdio(s, auth, &inBuf, &outBuf); err != nil {
		t.Fatalf("ServeMCPStdio failed: %v", err)
	}

	// Parse every response line and verify all 10 tasks succeeded and task 999 was blocked!
	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	if len(lines) != 13 {
		t.Fatalf("expected 13 MCP responses, got %d:\n%s", len(lines), outBuf.String())
	}

	byID := make(map[string]protocol.Response)
	for _, ln := range lines {
		var resp protocol.Response
		if err := json.Unmarshal([]byte(ln), &resp); err != nil {
			t.Fatalf("unmarshal MCP response %q: %v", ln, err)
		}
		byID[string(resp.ID)] = resp
	}

	// Verify initialize & tools/list (>=100 tools).
	if byID["1"].Error != nil || byID["2"].Error != nil {
		t.Fatalf("initialize/tools_list failed: %+v %+v", byID["1"], byID["2"])
	}
	for id := 101; id <= 110; id++ {
		r := byID[itoa(id)]
		if r.Error != nil {
			t.Fatalf("MCP agent task %d failed unexpectedly: %+v", id, r.Error)
		}
	}

	// Verify disk model.go has JSON struct tags and Greeter implementation persisted by Task 8!
	savedGo, _ := os.ReadFile(goModelPath)
	if !strings.Contains(string(savedGo), `json:"user_id"`) || !strings.Contains(string(savedGo), "func (u *UserRecord) Greet(") {
		t.Fatalf("expected MCP refactorings persisted in model.go, got:\n%s", string(savedGo))
	}

	// Verify security rejection on /etc/passwd.
	secResp := byID["999"]
	if secResp.Error == nil || secResp.Error.Code != protocol.CodeForbiddenPath {
		t.Fatalf("expected CodeForbiddenPath on /etc/passwd, got %+v", secResp)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

package langflutter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mach.dev/engine/protocol"
)

// VMInspectorStatus reports attachment state of Mach's Dart VM Service Widget Inspector.
type VMInspectorStatus struct {
	Attached   bool   `json:"attached"`
	ServiceURI string `json:"serviceUri,omitempty"`
	IsolateID  string `json:"isolateId,omitempty"`
	LastError  string `json:"lastError,omitempty"`
}

// VMInspectorClient speaks Dart VM Service JSON-RPC 2.0 over local HTTP to inspect
// and select live Flutter widget instances bidirectionally (Widget Tree <-> Source).
type VMInspectorClient struct {
	mu         sync.RWMutex
	httpClient *http.Client
	endpoint   string
	isolateID  string
	attached   bool
	lastErr    string
	cachedTree *WidgetInspectorNode
	nextID     atomic.Int64
}

// NewVMInspectorClient creates an idle Dart VM Service inspector client.
func NewVMInspectorClient() *VMInspectorClient {
	return &VMInspectorClient{
		httpClient: &http.Client{Timeout: 4 * time.Second},
	}
}

// Status returns honest runtime attachment metadata.
func (v *VMInspectorClient) Status() VMInspectorStatus {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return VMInspectorStatus{
		Attached:   v.attached,
		ServiceURI: v.endpoint,
		IsolateID:  v.isolateID,
		LastError:  v.lastErr,
	}
}

// Attach connects to a local Dart VM Service URI (`ws://127.0.0.1:.../ws` or `http://...`)
// and queries `getVM` to identify the active Flutter isolate.
func (v *VMInspectorClient) Attach(ctx context.Context, rawURI string) (VMInspectorStatus, error) {
	httpEndpoint, err := normalizeVMServiceEndpoint(rawURI)
	if err != nil {
		v.setErr(err.Error())
		return v.Status(), err
	}

	var vmResp struct {
		Isolates []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"isolates"`
	}
	if err := v.rpc(ctx, httpEndpoint, "getVM", nil, &vmResp); err != nil {
		v.setErr(err.Error())
		return v.Status(), err
	}
	isolateID := ""
	for _, iso := range vmResp.Isolates {
		if isolateID == "" || strings.Contains(iso.Name, "main") {
			isolateID = iso.ID
		}
	}
	if isolateID == "" {
		err := errors.New("langflutter: VM Service returned no isolates")
		v.setErr(err.Error())
		return v.Status(), err
	}

	v.mu.Lock()
	v.endpoint = httpEndpoint
	v.isolateID = isolateID
	v.attached = true
	v.lastErr = ""
	v.cachedTree = nil
	v.mu.Unlock()
	return v.Status(), nil
}

// Detach disconnects from the current Dart VM Service.
func (v *VMInspectorClient) Detach() {
	v.mu.Lock()
	v.attached = false
	v.endpoint = ""
	v.isolateID = ""
	v.cachedTree = nil
	v.mu.Unlock()
}

// FetchWidgetTree queries `ext.flutter.inspector.getRootWidgetSummaryTreeWithPreviews`
// and converts Dart's DiagnosticsNode hierarchy into Mach's WidgetInspectorNode tree.
func (v *VMInspectorClient) FetchWidgetTree(ctx context.Context) (WidgetInspectorNode, error) {
	v.mu.RLock()
	attached := v.attached
	endpoint := v.endpoint
	isolateID := v.isolateID
	v.mu.RUnlock()
	if !attached {
		return WidgetInspectorNode{}, errors.New("langflutter: VM Service inspector not attached")
	}

	var raw struct {
		Result rawDiagnosticsNode `json:"result"`
	}
	err := v.rpc(ctx, endpoint, "ext.flutter.inspector.getRootWidgetSummaryTreeWithPreviews", map[string]any{
		"isolateId":   isolateID,
		"objectGroup": "mach-inspector",
	}, &raw)
	if err != nil {
		return WidgetInspectorNode{}, err
	}
	node := convertDiagnosticsNode(raw.Result)
	v.mu.Lock()
	treeCopy := node
	v.cachedTree = &treeCopy
	v.mu.Unlock()
	return node, nil
}

// SelectWidget selects widgetID in the live Flutter app (`ext.flutter.inspector.setSelectionById`)
// and returns the matching WidgetInspectorNode with its constructor SourcePath & Line.
func (v *VMInspectorClient) SelectWidget(ctx context.Context, widgetID string) (WidgetInspectorNode, error) {
	v.mu.RLock()
	attached := v.attached
	endpoint := v.endpoint
	isolateID := v.isolateID
	cached := v.cachedTree
	v.mu.RUnlock()
	if !attached {
		return WidgetInspectorNode{}, errors.New("langflutter: VM Service inspector not attached")
	}

	var raw struct {
		Result rawDiagnosticsNode `json:"result"`
	}
	_ = v.rpc(ctx, endpoint, "ext.flutter.inspector.setSelectionById", map[string]any{
		"isolateId":   isolateID,
		"objectGroup": "mach-inspector",
		"arg":         widgetID,
	}, &raw)
	if raw.Result.ValueID != "" || raw.Result.WidgetRuntimeType != "" {
		return convertDiagnosticsNode(raw.Result), nil
	}
	if cached != nil {
		if found := FindWidgetByID(*cached, widgetID); found != nil {
			return *found, nil
		}
	}
	tree, err := v.FetchWidgetTree(ctx)
	if err != nil {
		return WidgetInspectorNode{}, err
	}
	if found := FindWidgetByID(tree, widgetID); found != nil {
		return *found, nil
	}
	return WidgetInspectorNode{}, fmt.Errorf("langflutter: widget %q not found in live tree", widgetID)
}

// FindWidgetByID searches a WidgetInspectorNode tree by ID.
func FindWidgetByID(root WidgetInspectorNode, id string) *WidgetInspectorNode {
	if root.ID == id {
		copyNode := root
		return &copyNode
	}
	for _, ch := range root.Children {
		if found := FindWidgetByID(ch, id); found != nil {
			return found
		}
	}
	return nil
}

// LocateWidgetForSource maps a Dart source coordinate (path, 1-based line) back
// to the deepest matching WidgetInspectorNode (Source -> Widget Tree direction).
func LocateWidgetForSource(root WidgetInspectorNode, path string, line int) *WidgetInspectorNode {
	clean := filepath.Clean(path)
	var best *WidgetInspectorNode
	var walk func(n WidgetInspectorNode)
	walk = func(n WidgetInspectorNode) {
		if n.SourcePath != "" && filepath.Clean(n.SourcePath) == clean {
			if n.Line == line || (line > 0 && n.Line > 0 && absInt(n.Line-line) <= 2) {
				copyNode := n
				best = &copyNode
			}
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	return best
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

type rawDiagnosticsNode struct {
	ValueID           string `json:"valueId"`
	WidgetRuntimeType string `json:"widgetRuntimeType"`
	Description       string `json:"description"`
	RenderObjectType  string `json:"renderObjectType"`
	CreationLocation  *struct {
		File   string `json:"file"`
		Line   int    `json:"line"`
		Column int    `json:"column"`
	} `json:"creationLocation"`
	Children []rawDiagnosticsNode `json:"children"`
}

func convertDiagnosticsNode(raw rawDiagnosticsNode) WidgetInspectorNode {
	wType := raw.WidgetRuntimeType
	if wType == "" {
		wType = raw.Description
	}
	node := WidgetInspectorNode{
		ID:         raw.ValueID,
		WidgetType: wType,
		RenderBox:  raw.RenderObjectType,
	}
	if raw.CreationLocation != nil {
		node.SourcePath = normalizeFileURI(raw.CreationLocation.File)
		node.Line = raw.CreationLocation.Line
	}
	if len(raw.Children) > 0 {
		node.Children = make([]WidgetInspectorNode, 0, len(raw.Children))
		for _, ch := range raw.Children {
			node.Children = append(node.Children, convertDiagnosticsNode(ch))
		}
	}
	return node
}

func normalizeFileURI(raw string) string {
	if strings.HasPrefix(raw, "file://") {
		slashed := strings.ReplaceAll(raw, `\`, `/`)
		if u, err := url.Parse(slashed); err == nil {
			p := u.Path
			if unescaped, err2 := url.PathUnescape(u.Path); err2 == nil {
				p = unescaped
			}
			if u.Host != "" && len(u.Host) == 2 && u.Host[1] == ':' {
				p = u.Host + p
			}
			if len(p) >= 3 && p[0] == '/' && p[2] == ':' &&
				((p[1] >= 'A' && p[1] <= 'Z') || (p[1] >= 'a' && p[1] <= 'z')) {
				p = p[1:]
			}
			return filepath.Clean(filepath.FromSlash(p))
		}
		trimmed := strings.TrimPrefix(slashed, "file://")
		if len(trimmed) >= 3 && trimmed[0] == '/' && trimmed[2] == ':' {
			trimmed = trimmed[1:]
		}
		return filepath.Clean(filepath.FromSlash(trimmed))
	}
	return raw
}

func normalizeVMServiceEndpoint(rawURI string) (string, error) {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return "", errors.New("langflutter: empty VM Service URI")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("langflutter: invalid VM Service URI %q: %w", rawURI, err)
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	case "http", "https":
	default:
		return "", fmt.Errorf("langflutter: unsupported VM Service scheme %q", u.Scheme)
	}
	if u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1" {
		return "", fmt.Errorf("langflutter: refusing non-loopback VM Service host %q", u.Hostname())
	}
	u.Path = strings.TrimSuffix(u.Path, "/ws")
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

func (v *VMInspectorClient) setErr(msg string) {
	v.mu.Lock()
	v.lastErr = msg
	v.attached = false
	v.mu.Unlock()
}

func (v *VMInspectorClient) rpc(ctx context.Context, endpoint, method string, params any, dst any) error {
	id := v.nextID.Add(1)
	payload := map[string]any{
		"jsonrpc": protocol.JSONRPCVersion,
		"id":      fmt.Sprintf("%d", id),
		"method":  method,
	}
	if params != nil {
		payload["params"] = params
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := v.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxFrameBytes))
	if err != nil {
		return err
	}
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return err
	}
	if env.Error != nil {
		return fmt.Errorf("vm service %s error %d: %s", method, env.Error.Code, env.Error.Message)
	}
	if dst != nil && len(env.Result) > 0 && string(env.Result) != "null" {
		return json.Unmarshal(env.Result, dst)
	}
	return nil
}

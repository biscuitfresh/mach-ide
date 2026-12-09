// Package lsp models Mach's L3 supervised Language Server Protocol worker pool.
// Language servers (`gopls`, `dart language-server`) are strictly subordinate
// workers owned by the Engine and synchronized to VFS BufferSnapshot revisions;
// UI frontends never communicate with LSP servers directly.
//
// Layer: L3 (depends only on L0-L2).
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/protocol"
	"mach.dev/engine/text"
)

type ServerState string

const (
	StateStopped  ServerState = "stopped"
	StateStarting ServerState = "starting"
	StateReady    ServerState = "ready"
	StateDegraded ServerState = "degraded"
)

// SupervisorSpec configures a managed language server binary for a workspace root.
type SupervisorSpec struct {
	Name        string         `json:"name"`
	Language    doc.LanguageID `json:"language"`
	Binary      string         `json:"binary"`
	Args        []string       `json:"args"`
	RootDir     string         `json:"rootDir"`
	Env         []string       `json:"env,omitempty"`
	InstallHint string         `json:"installHint,omitempty"`
}

// Status reports the health and synchronized revision of a managed LSP daemon.
type Status struct {
	Name           string         `json:"name"`
	Language       doc.LanguageID `json:"language"`
	Binary         string         `json:"binary,omitempty"`
	State          ServerState    `json:"state"`
	Attached       bool           `json:"attached"`
	SyncedRevision uint64         `json:"syncedRevision"`
	LastError      string         `json:"lastError,omitempty"`
	InstallHint    string         `json:"installHint,omitempty"`
}

// Position is a 0-based LSP line/UTF-16 character coordinate.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range spans [Start, End) in LSP coordinates.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location identifies a symbol target returned by definition/implementation queries.
type Location struct {
	Path   string `json:"path"`
	URI    string `json:"uri,omitempty"`
	Line   int    `json:"line"`   // 0-based
	Col    int    `json:"col"`    // 0-based UTF-16 character
	EndCol int    `json:"endCol"` // 0-based UTF-16 character
	Source string `json:"source,omitempty"`
}

// HoverResult holds markdown/plaintext hover documentation returned by LSP.
type HoverResult struct {
	Contents string `json:"contents"`
	Source   string `json:"source,omitempty"`
}

// CompletionItem represents a semantic completion candidate from LSP.
type CompletionItem struct {
	Label      string `json:"label"`
	Detail     string `json:"detail,omitempty"`
	InsertText string `json:"insertText,omitempty"`
	FilterText string `json:"filterText,omitempty"`
	SortText   string `json:"sortText,omitempty"`
	Kind       int    `json:"kind,omitempty"`
}

// PublishedDiagnostic is one diagnostic pushed by `textDocument/publishDiagnostics`.
type PublishedDiagnostic struct {
	Range    Range        `json:"range"`
	Severity doc.Severity `json:"severity"`
	Source   string       `json:"source,omitempty"`
	Code     string       `json:"code,omitempty"`
	Message  string       `json:"message"`
}

// InlayHint models one LSP `textDocument/inlayHint` item (parameter name or inferred type).
type InlayHint struct {
	Line  int    `json:"line"`  // 0-based
	Col   int    `json:"col"`   // 0-based UTF-16 character
	Label string `json:"label"` // rendered hint text (e.g. ": string" or "ctx:")
	Kind  string `json:"kind"`  // "type" | "parameter"
}

// ParameterInfo describes one parameter inside an LSP SignatureInformation.
type ParameterInfo struct {
	Label         string `json:"label"`
	Documentation string `json:"documentation,omitempty"`
}

// SignatureInfo describes one callable overload returned by `textDocument/signatureHelp`.
type SignatureInfo struct {
	Label         string          `json:"label"`
	Documentation string          `json:"documentation,omitempty"`
	Parameters    []ParameterInfo `json:"parameters,omitempty"`
}

// SignatureHelpResult is the normalized output of `textDocument/signatureHelp`.
type SignatureHelpResult struct {
	Signatures      []SignatureInfo `json:"signatures"`
	ActiveSignature int             `json:"activeSignature"`
	ActiveParameter int             `json:"activeParameter"`
	Source          string          `json:"source,omitempty"`
}

// PathToURI converts a filesystem path into a canonical file:// URI.
func PathToURI(path string) string {
	clean := filepath.ToSlash(filepath.Clean(path))
	if !strings.HasPrefix(clean, "/") {
		clean = "/" + clean
	}
	u := url.URL{Scheme: "file", Path: clean}
	return u.String()
}

// URIToPath converts a file:// URI back into a clean local filesystem path.
func URIToPath(rawURI string) string {
	u, err := url.Parse(rawURI)
	if err != nil || u.Scheme != "file" {
		return filepath.Clean(rawURI)
	}
	p, err := url.PathUnescape(u.Path)
	if err != nil {
		p = u.Path
	}
	// Strip leading slash before Windows drive letters (e.g. "/C:/Users/..." -> "C:/Users/...").
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' &&
		((p[1] >= 'A' && p[1] <= 'Z') || (p[1] >= 'a' && p[1] <= 'z')) {
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p))
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string {
	return fmt.Sprintf("lsp rpc error %d: %s", e.Code, e.Message)
}

// ReadContentLengthFrame reads one LSP/DAP `Content-Length: N\r\n\r\n` payload,
// bounded strictly by protocol.MaxFrameBytes.
func ReadContentLengthFrame(r *bufio.Reader) ([]byte, error) {
	contentLength := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			break
		}
		if colon := strings.IndexByte(trimmed, ':'); colon > 0 {
			name := strings.TrimSpace(trimmed[:colon])
			val := strings.TrimSpace(trimmed[colon+1:])
			if strings.EqualFold(name, "Content-Length") {
				n, convErr := strconv.Atoi(val)
				if convErr != nil || n < 0 {
					return nil, fmt.Errorf("lsp: invalid Content-Length %q", val)
				}
				contentLength = n
			}
		}
	}
	if contentLength < 0 {
		return nil, errors.New("lsp: missing Content-Length header")
	}
	if contentLength > protocol.MaxFrameBytes {
		return nil, protocol.ErrFrameTooLarge
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

// WriteContentLengthFrame encodes payload as JSON framed with `Content-Length`.
func WriteContentLengthFrame(w io.Writer, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if len(raw) > protocol.MaxFrameBytes {
		return protocol.ErrFrameTooLarge
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(raw))
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

// Supervisor owns one supervised LSP subprocess (e.g. `gopls` or `dart language-server`),
// syncing unsaved VFS BufferSnapshots and caching published diagnostics.
type Supervisor struct {
	spec SupervisorSpec

	mu           sync.RWMutex
	state        ServerState
	lastErr      string
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	writeMu      sync.Mutex
	nextID       atomic.Int64
	pending      map[int64]chan rpcEnvelope
	openedDocs   map[string]syncedDoc // uri -> last state the server has
	syncKind     TextDocumentSyncKind // negotiated in initialize
	syncMu       sync.Mutex           // serializes document sync so incremental deltas apply in order
	diagnostics  map[string][]PublishedDiagnostic
	syncedRev    uint64
	onDiagChange func(path string, diags []PublishedDiagnostic)
	doneCh       chan struct{}
	stopped      bool
	startCancel  context.CancelFunc
}

// NewSupervisor creates a stopped Supervisor for spec.
func NewSupervisor(spec SupervisorSpec) *Supervisor {
	return &Supervisor{
		spec:        spec,
		state:       StateStopped,
		pending:     make(map[int64]chan rpcEnvelope),
		openedDocs:  make(map[string]syncedDoc),
		diagnostics: make(map[string][]PublishedDiagnostic),
	}
}

// SetDiagnosticsHandler registers an optional callback fired on `textDocument/publishDiagnostics`.
func (s *Supervisor) SetDiagnosticsHandler(fn func(path string, diags []PublishedDiagnostic)) {
	s.mu.Lock()
	s.onDiagChange = fn
	s.mu.Unlock()
}

// Status returns the current health and attachment state of the managed LSP server.
func (s *Supervisor) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Status{
		Name:           s.spec.Name,
		Language:       s.spec.Language,
		Binary:         s.spec.Binary,
		State:          s.state,
		Attached:       s.state == StateReady,
		SyncedRevision: s.syncedRev,
		LastError:      s.lastErr,
		InstallHint:    s.spec.InstallHint,
	}
}

// Start launches the configured language server binary and completes the LSP
// `initialize` + `initialized` handshake. If the binary is missing, Start marks
// the supervisor as StateDegraded with an honest error instead of panicking.
func (s *Supervisor) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return errors.New("lsp: supervisor stopped")
	}
	if s.state == StateReady {
		s.mu.Unlock()
		return nil
	}
	if strings.TrimSpace(s.spec.Binary) == "" {
		s.state = StateDegraded
		s.lastErr = "language server binary not found"
		s.mu.Unlock()
		return errors.New(s.lastErr)
	}
	binPath, err := exec.LookPath(s.spec.Binary)
	if err != nil {
		s.state = StateDegraded
		s.lastErr = fmt.Sprintf("binary %q not found: %v", s.spec.Binary, err)
		s.mu.Unlock()
		return err
	}
	startCtx, startCancel := context.WithCancel(ctx)
	s.startCancel = startCancel
	s.state = StateStarting
	s.lastErr = ""
	s.mu.Unlock()
	defer startCancel()

	cmd := exec.Command(binPath, s.spec.Args...)
	if s.spec.RootDir != "" {
		cmd.Dir = s.spec.RootDir
	}
	if len(s.spec.Env) > 0 {
		cmd.Env = s.spec.Env
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		s.markDegraded(err)
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		s.markDegraded(err)
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		s.markDegraded(err)
		return err
	}

	doneCh := make(chan struct{})
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		return errors.New("lsp: supervisor stopped during start")
	}
	s.cmd = cmd
	s.stdin = stdin
	s.doneCh = doneCh
	s.openedDocs = make(map[string]syncedDoc)
	s.mu.Unlock()

	go s.readLoop(stdout, cmd, doneCh)

	initParams := map[string]any{
		"processId": nil,
		"rootUri":   PathToURI(s.spec.RootDir),
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"synchronization": map[string]any{"didSave": true},
				"definition":      map[string]any{"linkSupport": false},
				"implementation":  map[string]any{"linkSupport": false},
				"hover":           map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"completion":      map[string]any{"completionItem": map[string]any{"snippetSupport": false}},
			},
		},
	}
	var initResult json.RawMessage
	if err := s.call(startCtx, "initialize", initParams, &initResult); err != nil {
		_ = s.Stop(context.Background())
		s.markDegraded(err)
		return err
	}
	s.mu.Lock()
	s.syncKind = parseTextDocumentSyncKind(initResult)
	s.mu.Unlock()
	if err := s.notify("initialized", map[string]any{}); err != nil {
		_ = s.Stop(context.Background())
		s.markDegraded(err)
		return err
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return errors.New("lsp: supervisor stopped")
	}
	s.state = StateReady
	s.lastErr = ""
	s.mu.Unlock()
	return nil
}

// Stop sends LSP `shutdown` + `exit` and waits cleanly for the child process.
func (s *Supervisor) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.stopped = true
	cancelStart := s.startCancel
	s.startCancel = nil
	cmd := s.cmd
	stdin := s.stdin
	doneCh := s.doneCh
	s.cmd = nil
	s.stdin = nil
	s.state = StateStopped
	s.openedDocs = make(map[string]syncedDoc)
	s.mu.Unlock()

	if cancelStart != nil {
		cancelStart()
	}

	if stdin != nil {
		_ = s.notify("exit", nil)
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		waitCtx := ctx
		var cancel context.CancelFunc
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			waitCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
		}
		select {
		case <-doneCh:
		case <-waitCtx.Done():
			_ = cmd.Process.Kill()
			<-doneCh
		}
	}
	return nil
}

// TextDocumentSyncKind mirrors LSP `TextDocumentSyncKind`.
type TextDocumentSyncKind int

const (
	SyncNone        TextDocumentSyncKind = 0
	SyncFull        TextDocumentSyncKind = 1
	SyncIncremental TextDocumentSyncKind = 2
)

// parseTextDocumentSyncKind reads `capabilities.textDocumentSync` from an
// initialize result. Servers may send either a bare kind number or a
// TextDocumentSyncOptions object with a `change` field. Anything unreadable
// falls back to full-document sync, which every server accepts.
func parseTextDocumentSyncKind(initResult json.RawMessage) TextDocumentSyncKind {
	var res struct {
		Capabilities struct {
			TextDocumentSync json.RawMessage `json:"textDocumentSync"`
		} `json:"capabilities"`
	}
	if len(initResult) == 0 || json.Unmarshal(initResult, &res) != nil {
		return SyncFull
	}
	raw := res.Capabilities.TextDocumentSync
	var kind int
	if json.Unmarshal(raw, &kind) != nil {
		var opts struct {
			Change *int `json:"change"`
		}
		if json.Unmarshal(raw, &opts) != nil || opts.Change == nil {
			return SyncFull
		}
		kind = *opts.Change
	}
	if kind == int(SyncIncremental) {
		return SyncIncremental
	}
	return SyncFull
}

// TextEdit describes the single contiguous byte edit that turned Before into
// the snapshot being synced: Deleted bytes at Start were replaced by Inserted
// bytes. Offsets are UTF-8 byte offsets.
type TextEdit struct {
	Before   text.Rope
	Start    int
	Deleted  int
	Inserted int
}

type syncedDoc struct {
	revision uint64
	version  uint64    // LSP version last sent; strictly increasing per document
	rope     text.Rope // exact content the server holds
}

// SyncDocument pushes an unsaved immutable BufferSnapshot to the supervised LSP server
// via `textDocument/didOpen` or a full-text `textDocument/didChange`.
func (s *Supervisor) SyncDocument(snap doc.BufferSnapshot) error {
	return s.syncDocument(snap, nil)
}

// SyncDocumentEdit is SyncDocument for a snapshot produced by one contiguous
// edit. When the server advertised incremental sync and it already holds
// exactly edit.Before, only the changed range is sent; otherwise it falls back
// to a full-text sync, so callers can always use it safely.
func (s *Supervisor) SyncDocumentEdit(snap doc.BufferSnapshot, edit TextEdit) error {
	return s.syncDocument(snap, &edit)
}

func (s *Supervisor) syncDocument(snap doc.BufferSnapshot, edit *TextEdit) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	s.mu.RLock()
	ready := s.state == StateReady
	uri := PathToURI(snap.Path)
	prev, opened := s.openedDocs[uri]
	kind := s.syncKind
	s.mu.RUnlock()
	if !ready {
		return nil
	}
	if opened && prev.revision == snap.Revision && prev.rope.SameAs(snap.Rope) {
		return nil
	}
	// LSP requires versions to increase; snapshot revisions can repeat or go
	// backwards after undo, so never send a version the server already saw.
	version := snap.Revision
	if opened && version <= prev.version {
		version = prev.version + 1
	}
	var err error
	switch {
	case !opened:
		err = s.notify("textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{
				"uri":        uri,
				"languageId": string(snap.Language),
				"version":    version,
				"text":       snap.Rope.String(),
			},
		})
	default:
		change, ok := map[string]any(nil), false
		if kind == SyncIncremental && edit != nil && prev.rope.SameAs(edit.Before) {
			change, ok = incrementalChange(edit.Before, snap.Rope, *edit)
		}
		if !ok {
			change = map[string]any{"text": snap.Rope.String()}
		}
		err = s.notify("textDocument/didChange", map[string]any{
			"textDocument": map[string]any{
				"uri":     uri,
				"version": version,
			},
			"contentChanges": []map[string]any{change},
		})
	}
	if err == nil {
		s.mu.Lock()
		s.openedDocs[uri] = syncedDoc{revision: snap.Revision, version: version, rope: snap.Rope}
		s.syncedRev = snap.Revision
		s.mu.Unlock()
	}
	return err
}

// incrementalChange builds a ranged TextDocumentContentChangeEvent for edit.
// It returns ok=false when the edit does not line up with the ropes, in which
// case the caller sends the full text instead.
func incrementalChange(before, after text.Rope, edit TextEdit) (map[string]any, bool) {
	if edit.Start < 0 || edit.Deleted < 0 || edit.Inserted < 0 ||
		edit.Start+edit.Deleted > before.ByteLen() ||
		edit.Start+edit.Inserted > after.ByteLen() ||
		before.ByteLen()-edit.Deleted+edit.Inserted != after.ByteLen() {
		return nil, false
	}
	startPos, err := byteOffsetToLSPPos(before, edit.Start)
	if err != nil {
		return nil, false
	}
	endPos, err := byteOffsetToLSPPos(before, edit.Start+edit.Deleted)
	if err != nil {
		return nil, false
	}
	inserted, err := after.Slice(edit.Start, edit.Start+edit.Inserted)
	if err != nil {
		return nil, false
	}
	return map[string]any{
		"range": Range{Start: startPos, End: endPos},
		"text":  inserted,
	}, true
}

// byteOffsetToLSPPos converts a UTF-8 byte offset into a 0-based LSP
// line/UTF-16 character position in O(log N) without materializing text.
func byteOffsetToLSPPos(rp text.Rope, offset int) (Position, error) {
	lc, err := rp.ByteToLineCol(offset)
	if err != nil {
		return Position{}, err
	}
	u16, err := rp.ByteToUTF16(offset)
	if err != nil {
		return Position{}, err
	}
	lineU16, err := rp.ByteToUTF16(offset - lc.Col)
	if err != nil {
		return Position{}, err
	}
	return Position{Line: lc.Line, Character: u16 - lineU16}, nil
}

// Definition queries `textDocument/definition` for (line, utf16Col).
func (s *Supervisor) Definition(ctx context.Context, path string, line, utf16Col int) ([]Location, error) {
	return s.queryLocations(ctx, "textDocument/definition", path, line, utf16Col)
}

// Implementation queries `textDocument/implementation` for (line, utf16Col).
func (s *Supervisor) Implementation(ctx context.Context, path string, line, utf16Col int) ([]Location, error) {
	return s.queryLocations(ctx, "textDocument/implementation", path, line, utf16Col)
}

// References queries `textDocument/references` for (line, utf16Col).
func (s *Supervisor) References(ctx context.Context, path string, line, utf16Col int, includeDeclaration bool) ([]Location, error) {
	if !s.Status().Attached {
		return nil, errors.New("lsp: server not attached")
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(path)},
		"position":     Position{Line: line, Character: utf16Col},
		"context":      map[string]any{"includeDeclaration": includeDeclaration},
	}
	var raw json.RawMessage
	if err := s.call(ctx, "textDocument/references", params, &raw); err != nil {
		return nil, err
	}
	return parseLocations(raw, s.spec.Name)
}

func (s *Supervisor) queryLocations(ctx context.Context, method, path string, line, utf16Col int) ([]Location, error) {
	if !s.Status().Attached {
		return nil, errors.New("lsp: server not attached")
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(path)},
		"position":     Position{Line: line, Character: utf16Col},
	}
	var raw json.RawMessage
	if err := s.call(ctx, method, params, &raw); err != nil {
		return nil, err
	}
	return parseLocations(raw, s.spec.Name)
}

// Hover queries `textDocument/hover` for (line, utf16Col).
func (s *Supervisor) Hover(ctx context.Context, path string, line, utf16Col int) (HoverResult, error) {
	if !s.Status().Attached {
		return HoverResult{}, errors.New("lsp: server not attached")
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(path)},
		"position":     Position{Line: line, Character: utf16Col},
	}
	var raw struct {
		Contents json.RawMessage `json:"contents"`
	}
	if err := s.call(ctx, "textDocument/hover", params, &raw); err != nil {
		return HoverResult{}, err
	}
	if len(raw.Contents) == 0 || string(raw.Contents) == "null" {
		return HoverResult{Source: s.spec.Name}, nil
	}
	var str string
	if err := json.Unmarshal(raw.Contents, &str); err == nil {
		return HoverResult{Contents: str, Source: s.spec.Name}, nil
	}
	var markup struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(raw.Contents, &markup); err == nil {
		return HoverResult{Contents: markup.Value, Source: s.spec.Name}, nil
	}
	return HoverResult{Contents: string(raw.Contents), Source: s.spec.Name}, nil
}

// Completion queries `textDocument/completion` for (line, utf16Col).
func (s *Supervisor) Completion(ctx context.Context, path string, line, utf16Col int) ([]CompletionItem, error) {
	if !s.Status().Attached {
		return nil, errors.New("lsp: server not attached")
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(path)},
		"position":     Position{Line: line, Character: utf16Col},
	}
	var raw json.RawMessage
	if err := s.call(ctx, "textDocument/completion", params, &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var list struct {
		Items []CompletionItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err == nil && list.Items != nil {
		return list.Items, nil
	}
	var direct []CompletionItem
	if err := json.Unmarshal(raw, &direct); err == nil {
		return direct, nil
	}
	return nil, nil
}

// InlayHint queries `textDocument/inlayHint` for [startLine, endLine] (0-based inclusive).
func (s *Supervisor) InlayHint(ctx context.Context, path string, startLine, endLine int) ([]InlayHint, error) {
	if !s.Status().Attached {
		return nil, errors.New("lsp: server not attached")
	}
	if startLine < 0 {
		startLine = 0
	}
	if endLine < startLine {
		endLine = startLine
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(path)},
		"range": Range{
			Start: Position{Line: startLine, Character: 0},
			End:   Position{Line: endLine + 1, Character: 0},
		},
	}
	var raw []struct {
		Position Position        `json:"position"`
		Label    json.RawMessage `json:"label"`
		Kind     int             `json:"kind"`
	}
	if err := s.call(ctx, "textDocument/inlayHint", params, &raw); err != nil {
		return nil, err
	}
	out := make([]InlayHint, 0, len(raw))
	for _, item := range raw {
		var label string
		if err := json.Unmarshal(item.Label, &label); err != nil {
			var parts []struct {
				Value string `json:"value"`
			}
			if err2 := json.Unmarshal(item.Label, &parts); err2 == nil {
				var b strings.Builder
				for _, pt := range parts {
					b.WriteString(pt.Value)
				}
				label = b.String()
			}
		}
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		kind := "type"
		if item.Kind == 2 {
			kind = "parameter"
		}
		out = append(out, InlayHint{
			Line:  item.Position.Line,
			Col:   item.Position.Character,
			Label: label,
			Kind:  kind,
		})
	}
	return out, nil
}

// SignatureHelp queries `textDocument/signatureHelp` at a 0-based (line, utf16Col).
func (s *Supervisor) SignatureHelp(ctx context.Context, path string, line, utf16Col int) (SignatureHelpResult, error) {
	if !s.Status().Attached {
		return SignatureHelpResult{}, errors.New("lsp: server not attached")
	}
	if line < 0 {
		line = 0
	}
	if utf16Col < 0 {
		utf16Col = 0
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(path)},
		"position":     Position{Line: line, Character: utf16Col},
	}
	var raw struct {
		Signatures []struct {
			Label         string          `json:"label"`
			Documentation json.RawMessage `json:"documentation"`
			Parameters    []struct {
				Label         json.RawMessage `json:"label"`
				Documentation json.RawMessage `json:"documentation"`
			} `json:"parameters"`
		} `json:"signatures"`
		ActiveSignature int `json:"activeSignature"`
		ActiveParameter int `json:"activeParameter"`
	}
	if err := s.call(ctx, "textDocument/signatureHelp", params, &raw); err != nil {
		return SignatureHelpResult{}, err
	}
	parseDoc := func(m json.RawMessage) string {
		if len(m) == 0 {
			return ""
		}
		var str string
		if json.Unmarshal(m, &str) == nil {
			return strings.TrimSpace(str)
		}
		var mc struct {
			Value string `json:"value"`
		}
		if json.Unmarshal(m, &mc) == nil {
			return strings.TrimSpace(mc.Value)
		}
		return ""
	}
	out := SignatureHelpResult{
		Signatures:      make([]SignatureInfo, 0, len(raw.Signatures)),
		ActiveSignature: raw.ActiveSignature,
		ActiveParameter: raw.ActiveParameter,
		Source:          "lsp:" + s.spec.Name,
	}
	for _, sig := range raw.Signatures {
		info := SignatureInfo{
			Label:         strings.TrimSpace(sig.Label),
			Documentation: parseDoc(sig.Documentation),
			Parameters:    make([]ParameterInfo, 0, len(sig.Parameters)),
		}
		for _, prm := range sig.Parameters {
			var pLabel string
			if err := json.Unmarshal(prm.Label, &pLabel); err != nil {
				var span [2]int
				if err2 := json.Unmarshal(prm.Label, &span); err2 == nil {
					if span[0] >= 0 && span[1] > span[0] && span[1] <= len(sig.Label) {
						pLabel = sig.Label[span[0]:span[1]]
					}
				}
			}
			info.Parameters = append(info.Parameters, ParameterInfo{
				Label:         strings.TrimSpace(pLabel),
				Documentation: parseDoc(prm.Documentation),
			})
		}
		if info.Label != "" {
			out.Signatures = append(out.Signatures, info)
		}
	}
	if out.ActiveSignature < 0 || out.ActiveSignature >= len(out.Signatures) {
		out.ActiveSignature = 0
	}
	if out.ActiveParameter < 0 {
		out.ActiveParameter = 0
	}
	return out, nil
}

// Diagnostics returns the latest published LSP diagnostics for path.
func (s *Supervisor) Diagnostics(path string) []PublishedDiagnostic {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.diagnostics[filepath.Clean(path)]
	out := make([]PublishedDiagnostic, len(list))
	copy(out, list)
	return out
}

// ConvertDiagnostics projects published LSP diagnostics onto edit-rebasing doc.Diagnostic Anchors.
func ConvertDiagnostics(rp text.Rope, published []PublishedDiagnostic) []doc.Diagnostic {
	out := make([]doc.Diagnostic, 0, len(published))
	for _, d := range published {
		sOff := lspPosToByteOffset(rp, d.Range.Start)
		eOff := lspPosToByteOffset(rp, d.Range.End)
		if eOff < sOff {
			eOff = sOff
		}
		out = append(out, doc.Diagnostic{
			Start:    text.Anchor{Offset: sOff, Bias: text.BiasLeft},
			End:      text.Anchor{Offset: eOff, Bias: text.BiasRight},
			Severity: d.Severity,
			Source:   d.Source,
			Code:     d.Code,
			Message:  d.Message,
		})
	}
	return out
}

func lspPosToByteOffset(rp text.Rope, pos Position) int {
	if rp.LineCount() == 0 {
		return 0
	}
	line := pos.Line
	if line < 0 {
		line = 0
	}
	if line >= rp.LineCount() {
		line = rp.LineCount() - 1
	}
	base, err := rp.LineColToByte(text.LineCol{Line: line, Col: 0})
	if err != nil {
		return 0
	}
	lt, err := rp.LineText(line)
	if err != nil || pos.Character <= 0 {
		return base
	}
	// Walk UTF-8 runes counting UTF-16 code units cleanly.
	u16 := 0
	byteCol := 0
	for i, r := range lt {
		if u16 >= pos.Character {
			byteCol = i
			return base + byteCol
		}
		if r >= 0x10000 {
			u16 += 2
		} else {
			u16++
		}
		byteCol = i + len(string(r))
	}
	return base + byteCol
}

func (s *Supervisor) markDegraded(err error) {
	s.mu.Lock()
	s.state = StateDegraded
	if err != nil {
		s.lastErr = err.Error()
	}
	s.mu.Unlock()
}

func (s *Supervisor) notify(method string, params any) error {
	s.mu.RLock()
	stdin := s.stdin
	s.mu.RUnlock()
	if stdin == nil {
		return errors.New("lsp: transport closed")
	}
	msg := map[string]any{
		"jsonrpc": protocol.JSONRPCVersion,
		"method":  method,
	}
	if params != nil {
		msg["params"] = params
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return WriteContentLengthFrame(stdin, msg)
}

func (s *Supervisor) call(ctx context.Context, method string, params any, dst any) error {
	id := s.nextID.Add(1)
	ch := make(chan rpcEnvelope, 1)

	s.mu.Lock()
	stdin := s.stdin
	if stdin == nil {
		s.mu.Unlock()
		return errors.New("lsp: transport closed")
	}
	s.pending[id] = ch
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()

	req := map[string]any{
		"jsonrpc": protocol.JSONRPCVersion,
		"id":      id,
		"method":  method,
		"params":  params,
	}
	s.writeMu.Lock()
	writeErr := WriteContentLengthFrame(stdin, req)
	s.writeMu.Unlock()
	if writeErr != nil {
		return writeErr
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return errors.New("lsp: server exited before replying")
		}
		if resp.Error != nil {
			return resp.Error
		}
		if dst != nil && len(resp.Result) > 0 && string(resp.Result) != "null" {
			return json.Unmarshal(resp.Result, dst)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Supervisor) readLoop(stdout io.Reader, cmd *exec.Cmd, doneCh chan struct{}) {
	defer close(doneCh)
	reader := bufio.NewReader(stdout)
	for {
		body, err := ReadContentLengthFrame(reader)
		if err != nil {
			break
		}
		var env rpcEnvelope
		if json.Unmarshal(body, &env) != nil {
			continue
		}
		if len(env.ID) > 0 && env.Method == "" {
			var id int64
			if json.Unmarshal(env.ID, &id) == nil {
				s.mu.RLock()
				ch := s.pending[id]
				s.mu.RUnlock()
				if ch != nil {
					select {
					case ch <- env:
					default:
					}
				}
			}
			continue
		}
		if env.Method == "textDocument/publishDiagnostics" {
			s.handlePublishDiagnostics(env.Params)
		}
	}

	_ = cmd.Wait()
	s.mu.Lock()
	for id, ch := range s.pending {
		close(ch)
		delete(s.pending, id)
	}
	if s.state == StateReady || s.state == StateStarting {
		s.state = StateDegraded
		s.lastErr = "language server exited unexpectedly"
	}
	s.mu.Unlock()
}

func (s *Supervisor) handlePublishDiagnostics(raw json.RawMessage) {
	var p struct {
		URI         string `json:"uri"`
		Diagnostics []struct {
			Range    Range           `json:"range"`
			Severity int             `json:"severity"`
			Source   string          `json:"source"`
			Code     json.RawMessage `json:"code"`
			Message  string          `json:"message"`
		} `json:"diagnostics"`
	}
	if json.Unmarshal(raw, &p) != nil || p.URI == "" {
		return
	}
	cleanPath := filepath.Clean(URIToPath(p.URI))
	out := make([]PublishedDiagnostic, 0, len(p.Diagnostics))
	for _, d := range p.Diagnostics {
		sev := doc.SeverityError
		switch d.Severity {
		case 2:
			sev = doc.SeverityWarning
		case 3:
			sev = doc.SeverityWeakWarning
		case 4:
			sev = doc.SeverityHint
		}
		codeStr := strings.Trim(string(d.Code), `"`)
		src := d.Source
		if src == "" {
			src = s.spec.Name
		}
		out = append(out, PublishedDiagnostic{
			Range:    d.Range,
			Severity: sev,
			Source:   src,
			Code:     codeStr,
			Message:  d.Message,
		})
	}
	s.mu.Lock()
	s.diagnostics[cleanPath] = out
	handler := s.onDiagChange
	s.mu.Unlock()

	if handler != nil {
		handler(cleanPath, out)
	}
}

func parseLocations(raw json.RawMessage, source string) ([]Location, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	type rawLoc struct {
		URI   string `json:"uri"`
		Range Range  `json:"range"`
	}
	var list []rawLoc
	if err := json.Unmarshal(raw, &list); err != nil {
		var single rawLoc
		if err2 := json.Unmarshal(raw, &single); err2 != nil || single.URI == "" {
			return nil, nil
		}
		list = []rawLoc{single}
	}
	out := make([]Location, 0, len(list))
	for _, item := range list {
		if item.URI == "" {
			continue
		}
		out = append(out, Location{
			Path:   URIToPath(item.URI),
			URI:    item.URI,
			Line:   item.Range.Start.Line,
			Col:    item.Range.Start.Character,
			EndCol: item.Range.End.Character,
			Source: source,
		})
	}
	return out, nil
}

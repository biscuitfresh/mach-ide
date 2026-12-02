// Package protocol defines Mach's L0 JSON-RPC 2.0 wire messages, bounded
// framing helpers, CancelToken, and cross-platform local daemon socket paths.
//
// Layer: L0 (zero workspace dependencies, CGO_ENABLED=0).
package protocol

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
)

// MaxFrameBytes caps single JSON-RPC payloads at 16 MiB to prevent OOM abuse.
const MaxFrameBytes = 16 << 20

const JSONRPCVersion = "2.0"

const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	CodeUnauthorized   = -32001
	CodeForbiddenPath  = -32002
)

var ErrFrameTooLarge = errors.New("protocol: frame exceeds MaxFrameBytes")

// Request is a JSON-RPC 2.0 request envelope.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	Token   string          `json:"token,omitempty"`
}

// Response is a JSON-RPC 2.0 response envelope.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError is a structured JSON-RPC 2.0 error.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message)
}

// NewResult builds a successful JSON-RPC 2.0 response.
func NewResult(id json.RawMessage, result any) Response {
	return Response{JSONRPC: JSONRPCVersion, ID: id, Result: result}
}

// NewError builds a failed JSON-RPC 2.0 response.
func NewError(id json.RawMessage, code int, msg string) Response {
	return Response{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error:   &RPCError{Code: code, Message: msg},
	}
}

// ReadLineFrame reads a single newline-delimited JSON-RPC frame bounded by MaxFrameBytes.
func ReadLineFrame(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) && len(buf) > 0 {
				return buf, nil
			}
			return nil, err
		}
		if len(buf)+len(chunk) > MaxFrameBytes {
			return nil, ErrFrameTooLarge
		}
		buf = append(buf, chunk...)
		if !isPrefix {
			return buf, nil
		}
	}
}

// WriteLineFrame encodes v as single-line JSON terminated by '\n'.
func WriteLineFrame(w io.Writer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(raw) > MaxFrameBytes {
		return ErrFrameTooLarge
	}
	raw = append(raw, '\n')
	_, err = w.Write(raw)
	return err
}

// CancelToken is a lock-free cooperative cancellation primitive passed to
// engine background jobs, syntax passes, and toolchain tasks.
type CancelToken struct {
	cancelled atomic.Bool
}

func NewCancelToken() *CancelToken         { return &CancelToken{} }
func (c *CancelToken) Cancel()             { c.cancelled.Store(true) }
func (c *CancelToken) IsCancelled() bool   { return c != nil && c.cancelled.Load() }

// DefaultDaemonSocketPath returns the platform-appropriate local Unix domain
// socket path for the Mach Engine Daemon (`mach-cli serve`).
func DefaultDaemonSocketPath() string {
	if runtime.GOOS == "linux" {
		if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
			return filepath.Join(xdg, "mach", "machd.sock")
		}
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("mach-%d", os.Getuid()), "machd.sock")
}

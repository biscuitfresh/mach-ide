package session

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"mach.dev/engine/doc"
	"mach.dev/engine/plugins"
)

func registerM11PluginsAndAgentHubCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "plugin.install",
		Summary:     "Validate and install (or hot-reload) a zero-import WebAssembly (.wasm) plug-in into Mach's wazero sandbox",
		ParamSchema: `{"path": "optional string", "wasmBase64": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Path       string `json:"path"`
				WasmBase64 string `json:"wasmBase64"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.Path) == "" && strings.TrimSpace(p.WasmBase64) == "" {
				return nil, fmt.Errorf("%w: path or wasmBase64 is required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			if strings.TrimSpace(p.WasmBase64) != "" {
				decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(p.WasmBase64))
				if err != nil {
					return nil, fmt.Errorf("%w: invalid wasmBase64: %v", ErrInvalidParams, err)
				}
				info, err := s.pluginHost.InstallBytes(ctx, decoded, strings.TrimSpace(p.Path))
				if err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
				}
				return info, nil
			}

			cleanPath := strings.TrimSpace(p.Path)
			if !filepath.IsAbs(cleanPath) {
				s.mu.RLock()
				root := s.workspace.RootDir
				s.mu.RUnlock()
				if root != "" {
					cleanPath = filepath.Join(root, filepath.FromSlash(cleanPath))
				}
			}
			info, err := s.pluginHost.InstallFile(ctx, cleanPath)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return info, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "plugin.list",
		Summary:     "List installed sandboxed WebAssembly (.wasm) plug-ins and active wazero resource caps",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			list := s.pluginHost.List()
			if list == nil {
				list = []plugins.InstalledPlugin{}
			}
			return map[string]any{
				"plugins": list,
				"count":   len(list),
				"limits":  s.pluginHost.Limits(),
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "plugin.run",
		Summary:     "Invoke an installed WebAssembly (.wasm) plug-in in an isolated ephemeral wazero instance",
		ParamSchema: `{"id": "string", "docId": "optional string", "input": "optional object", "timeoutMs": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ID        string          `json:"id"`
				DocID     string          `json:"docId"`
				Input     json.RawMessage `json:"input"`
				TimeoutMs int             `json:"timeoutMs"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.ID) == "" {
				return nil, fmt.Errorf("%w: id is required", ErrInvalidParams)
			}
			if p.TimeoutMs < 0 || p.TimeoutMs > 30000 {
				return nil, fmt.Errorf("%w: timeoutMs must be in 0..30000", ErrInvalidParams)
			}

			var payload []byte
			if len(p.Input) > 0 {
				payload = p.Input
			} else if strings.TrimSpace(p.DocID) != "" {
				s.mu.RLock()
				snap, ok := s.docs[doc.DocID(p.DocID)]
				s.mu.RUnlock()
				if !ok {
					return nil, ErrUnknownDoc
				}
				payload, _ = json.Marshal(map[string]any{
					"docId":    snap.ID,
					"path":     snap.Path,
					"language": snap.Language,
					"text":     snap.Rope.String(),
				})
			} else {
				payload = []byte(`{}`)
			}

			timeout := 5 * time.Second
			if p.TimeoutMs > 0 {
				timeout = time.Duration(p.TimeoutMs) * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()

			res, err := s.pluginHost.Run(ctx, p.ID, payload)
			if err != nil {
				return res, err
			}
			return res, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "plugin.reload",
		Summary:     "Hot-reload a disk-installed WebAssembly (.wasm) plug-in without restarting Mach",
		ParamSchema: `{"id": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ID string `json:"id"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.ID) == "" {
				return nil, fmt.Errorf("%w: id is required", ErrInvalidParams)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			info, err := s.pluginHost.Reload(ctx, p.ID)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return info, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "plugin.uninstall",
		Summary:     "Uninstall a WebAssembly (.wasm) plug-in and release its compiled wazero module",
		ParamSchema: `{"id": "string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				ID string `json:"id"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if strings.TrimSpace(p.ID) == "" {
				return nil, fmt.Errorf("%w: id is required", ErrInvalidParams)
			}
			if err := s.pluginHost.Uninstall(context.Background(), p.ID); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidParams, err)
			}
			return map[string]any{"id": p.ID, "uninstalled": true}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "ai.mcpConfig",
		Summary:     "Generate 1-click MCP client registration config (Preferences > AI Integrations) with mandatory read/write roots",
		ParamSchema: `{"client": "optional claude-desktop|cursor|vscode|generic", "readRoot": "optional string", "writeRoot": "optional string", "machCliPath": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				Client      string `json:"client"`
				ReadRoot    string `json:"readRoot"`
				WriteRoot   string `json:"writeRoot"`
				MachCLIPath string `json:"machCliPath"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			client := strings.TrimSpace(p.Client)
			if client == "" {
				client = "claude-desktop"
			}
			switch client {
			case "claude-desktop", "cursor", "vscode", "generic":
			default:
				return nil, fmt.Errorf("%w: client must be claude-desktop|cursor|vscode|generic", ErrInvalidParams)
			}

			s.mu.RLock()
			wsRoot := s.workspace.RootDir
			toolCount := len(s.registry.List())
			s.mu.RUnlock()

			readRoot := strings.TrimSpace(p.ReadRoot)
			if readRoot == "" {
				readRoot = wsRoot
			}
			if readRoot == "" {
				readRoot = "/path/to/workspace"
			}
			writeRoot := strings.TrimSpace(p.WriteRoot)
			if writeRoot == "" {
				writeRoot = readRoot
			}
			cliBin := strings.TrimSpace(p.MachCLIPath)
			if cliBin == "" {
				cliBin = "mach-cli"
			}

			args := []string{
				"mcp",
				"--automation-read-root", readRoot,
				"--automation-write-root", writeRoot,
			}
			serverEntry := map[string]any{
				"command": cliBin,
				"args":    args,
			}

			var rootKey string
			var targetConfigPath string
			switch client {
			case "claude-desktop":
				rootKey = "mcpServers"
				targetConfigPath = "claude_desktop_config.json"
			case "cursor":
				rootKey = "mcpServers"
				targetConfigPath = ".cursor/mcp.json"
			case "vscode":
				rootKey = "servers"
				targetConfigPath = ".vscode/mcp.json"
			default:
				rootKey = "mcpServers"
				targetConfigPath = "mcp.json"
			}

			configObj := map[string]any{
				rootKey: map[string]any{
					"mach": serverEntry,
				},
			}
			pretty, _ := json.MarshalIndent(configObj, "", "  ")

			return map[string]any{
				"client":           client,
				"targetConfigPath": targetConfigPath,
				"command":          cliBin,
				"args":             args,
				"readRoot":         readRoot,
				"writeRoot":        writeRoot,
				"toolCount":        toolCount,
				"config":           configObj,
				"configJson":       string(pretty),
			}, nil
		},
	})
}

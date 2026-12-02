# Control & daemon protocol

Mach's desktop frontend (`mach_desktop`), integration tests, and automation scripts communicate with the headless Engine (`mach-cli serve`) over a local newline-delimited **JSON-RPC 2.0** transport (`engine/protocol` and `engine/automation`).

## Transport & security rules

1. **Unix domain socket (`0600`):** By default on Linux, `mach-cli serve` listens on `$XDG_RUNTIME_DIR/mach/machd.sock` (or `/tmp/mach-<uid>/machd.sock`) with file mode `0600`.
2. **Constant-time bearer token (`--token`):** When started with `--token <secret>`, every JSON-RPC request MUST include `"token": "<secret>"` (verified with `crypto/subtle.ConstantTimeCompare`) or fail with `-32001` (`automation: invalid or missing bearer token`).
3. **Bounded frames:** Every frame is capped at `protocol.MaxFrameBytes` (`16 MiB`) to prevent memory exhaustion.
4. **Optional `AuthorizedWorkspace`:** Passing `--automation-read-root` and `--automation-write-root` restricts all file-reading and file-writing commands to canonical paths beneath those directories (evaluating symlinks on existing ancestors).

## Core RPC methods

### `command.list`
Returns every `CommandSpec` registered in `session.CommandRegistry`:

```json
{"jsonrpc":"2.0","id":1,"method":"command.list"}
```

### `command.run`
Executes any registered command ID with strict JSON parameter decoding (`DisallowUnknownFields`):

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "command.run",
  "params": {
    "id": "workspace.inspect",
    "params": { "rootDir": "/path/to/project" }
  }
}
```

### Direct command shorthand
Any registered `CommandId` (such as `session.ping`, `editor.displaySnapshot`, `navigate.searchEverywhere`, `go.discoverTargets`, `flutter.hotReload`, `keymap.get`, `jobs.list`) may also be passed directly as `"method"`.

## Desktop Loopback UI Control Bridge (`apps/mach_desktop`)

When `MACH_UI_BRIDGE_PORT` is set (or constructed programmatically in automated visual/accessibility tests), `UiControlBridge` listens on `127.0.0.1:<port>` with the same newline-delimited JSON-RPC 2.0 framing, `16 MiB` frame cap, and constant-time bearer token authentication (`MACH_UI_BRIDGE_TOKEN`, failing with `-32001` on mismatch):

| Method | Purpose |
|---|---|
| `ui.ping` | Returns active theme ID, open doc path, split mode, logical size, and device pixel ratio |
| `ui.screenshot` | Captures an offscreen PNG from the root `RepaintBoundary` at the requested `pixelRatio` (`width`, `height`, `byteLength`, `pngBase64`) |
| `ui.accessibilityTree` | Walks the live Flutter `SemanticsNode` tree (`nodeCount`, `hasCodeEditor`, `textFieldCount`, serialized `root`) |
| `ui.setTheme` | Switches active `MachTokens` theme (`islands-dark`, `darcula`, `islands-light`, `high-contrast`) |
| `ui.key` | Dispatches synthetic key/shortcut or text input through the active keymap and Engine command seam |
| `ui.click` | Emits synthetic pointer tap at `(x, y)` or triggers tooltip/label action |

# Plug-ins: WebAssembly plug-in API (ABI v1)

Inspired by PhotoCraft's `wasmi` plug-in architecture, Mach does **not** run arbitrary third-party extensions in an unsandboxed Node.js host or shared JVM classpath where a buggy extension can stall typing or read credentials.

Instead, Mach plug-ins are **capability-free WebAssembly (`.wasm`) modules** executed by pure-Go [`wazero`](https://wazero.io/) (`CGO_ENABLED=0`) under strict memory, instruction-fuel, and wall-clock caps (`engine/plugins`).

## Sandbox limits (`plugins.DefaultLimits()`)

| Limit | Default | On violation |
|---|---|---|
| Host imports (`WASI`, FS, network, clock, env) | **None (`AllowHostImport: false`)** | Rejected at validation/install |
| Module size | `32 MiB` | Rejected |
| Linear memory per instance | `256 MiB` | Allocation fails cleanly |
| Instruction fuel | `50,000,000` | Trapped; buffer left untouched |
| Wall clock | `30 s` | Cancelled via `CancelToken` |

## Manifest (`pc_manifest` / `plugin.validateManifest`)

```json
{
  "id": "dev.example.go-context-lint",
  "name": "Missing context.Context Check",
  "version": "0.1.0",
  "kind": "inspection",
  "author": "Example",
  "description": "Flags exported Go RPC methods missing context.Context as first parameter."
}
```

- `id`: `1..64` ASCII characters in `[A-Za-z0-9._-]`.
- `name`: `1..64` printable characters; control characters and Unicode bidi/zero-width format characters (`U+202E`, `U+202D`, `U+200B`) are rejected by `plugins.ValidateManifest`.
- `kind`: `"inspection"` | `"intention"` | `"generator"`.

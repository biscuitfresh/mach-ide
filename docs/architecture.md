# Mach architecture

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** minor (`M2` completed: pure-Go `gotreesitter` incremental CSTs in pointer-free `noscan` arenas, syntactic `Extend`/`Shrink Selection`, persistent CRC32 `.mach/index/mach.idx` StubIndex + trigram grep) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

## Current state (2026-12-02)

What exists on `main` today (`M2`):

- **Go workspace (`mach.dev`):** 24 packages across `L0–L7` (`engine/*`, `cmd/mach-cli`, `cmd/xtask`), verified `CGO_ENABLED=0` and acyclic by `go run ./cmd/xtask layers`.
- **Foundation (`engine/text`, `engine/vfs`, `engine/vcs`):** Height-balanced immutable B-tree `Rope` with `O(log N)` indexing (`100 MiB` open in `32.61 ms` p95), hierarchical `.gitignore`-filtered `fsnotify` workspace watcher, atomic writes capturing baseline + persistent `.mach/history` blobs (`manifest.jsonl`), Myers line diff (`DiffLines`), and atomic `.mach/recovery` crash-recovery journal.
- **Syntax & Persistent Indexing (`engine/syntax`, `engine/index`, `engine/editorview`):** Pure-Go `gotreesitter v0.59.0` incremental CSTs for 8 languages (`Go`, `Dart`, `YAML`, `JSON`, `Protobuf`, `SQL`, `Markdown`, `TOML`) flattened into pointer-free `noscan` `[]Node` arenas (`P6` 1.52 ms p95), CST-driven viewport highlighting, syntactic `Extend`/`Shrink Selection`, and a CRC32-verified persistent binary `StubIndex` (`.mach/index/mach.idx`) with delta-encoded trigram grep (`250k LOC` cold index in `55 ms`, warm load `13.6 ms`, `50k`-stub search `2.23 ms` p95).
- **Flutter Desktop app (`apps/mach_desktop`):** Tokenized shell (`Islands Dark`, `Darcula Classic`, `Islands Light`, `High Contrast`, all verified `≥ 4.5:1` WCAG text contrast), virtualized `CodeCanvasRenderBox` (`LeafRenderObjectWidget` + `ui.ParagraphBuilder`, zero `TextField`), and Unix-socket JSON-RPC 2.0 client (`UnixSocketEngineClient`).
- **Engine (`engine/session`):** 25 live commands in `CommandRegistry` (including `edit.expandSelection`, `edit.shrinkSelection`, `navigate.findInFiles`, `vcs.localHistoryDiff`, `vcs.restoreHistory`, `workspace.recoverUnsaved`) swept by `TestPanicHuntSweepsEveryRegisteredCommand`; `0` dead preferences verified by `go run ./cmd/xtask scorecard --check`.
- **Polyglot discovery & intelligence:** `engine/project` discovers `go.work`, `go.mod`, `pubspec.yaml`, and `.proto` modules and synthesizes Go, Flutter, and Compound Run Configurations (`engine/runengine`); `engine/langgo` uses `go/ast` in-process to discover `main()`, `TestX`, `BenchmarkX`, and `t.Run` subtest gutter targets; `engine/langflutter` extracts Dart Widget and test stubs.
- **Automation (`engine/automation`):** Unix-socket `DaemonServer` (`mach-cli serve`) with constant-time bearer token auth, plus stdio `MCPServer` (`mach-cli mcp`) gated by `AuthorizedWorkspace` (`--automation-read-root` & `--automation-write-root`).
- **Not built yet:** interactive keyboard/IME buffer editing on `CodeCanvas` (`M3`), live `gopls` & Delve `dlv dap` supervisors (`M5`), live `flutter daemon` & Dart VM Service Widget Inspector (`M6`), `wazero` `.wasm` execution (`M11`).

---

## 1. Goals and principles

1. **Engine-first, headless-first.** Every semantic IDE feature works without a window open via `mach-cli` and `mach-cli mcp`. `mach_desktop` is one client of the Engine.
2. **Everything is a command.** Every user-visible action has a stable `CommandId` (such as `workspace.inspect`, `doc.insert`, `flutter.hotReload`) registered in `session.CommandRegistry`. Menus, Search Everywhere, keymaps, macros, CLI, and MCP all invoke the same registry.
3. **Engine plans display data; UI paints it.** `engine/editorview` slices `doc.BufferSnapshot` into a bounded `EditorDisplaySnapshot` (lines, token spans, gutter markers, error underlines). Flutter's `CodeCanvasRenderBox` paints those lines at 120 Hz without holding an AST or full buffer.
4. **Immutable snapshots, edit-rebasing anchors.** Text lives in chunked immutable `text.Rope` values; cursors, diagnostics, and breakpoints attach to `text.Anchor`s that rebase cleanly across edits.
5. **Dual-tier intelligence.** Fast in-engine CSTs and a persistent `StubIndex` serve instant navigation and cross-language Go ↔ Flutter edges, while Engine-supervised `gopls` and `dart language-server` workers provide deep typechecking behind VFS snapshots.
6. **Clean-room, zero-CGo Engine.** All Go packages compile with `CGO_ENABLED=0` under permissive licenses (`MIT OR Apache-2.0`).

### 1.1 Avoiding VS Code's and Atom's holes

VS Code's core knows only text buffers and isolated JSON-RPC pipes (`LSP` / `DAP`). That makes cross-language Go ↔ Flutter understanding, atomic multi-language refactorings, compound run/debug orchestration, and instant cold-start symbol search structurally difficult. Atom and naive Flutter editors made a second mistake: representing large buffers in DOM nodes or `TextField` controllers.

Mach locks in seven invariants from `M0`:

| Property | Rule | Package |
|---|---|---|
| **Buffer storage** | Chunked immutable `Rope` with byte, newline, and UTF-16 summaries. Never raw `string` concatenation on edits. | `engine/text` |
| **Range stability** | `Anchor` (`BiasLeft` / `BiasRight`) rebases diagnostics, selections, and breakpoints across concurrent edits. | `engine/text`, `engine/doc` |
| **Durability & Local History** | Atomic temp-file + `fsync` + `rename` writes preserving permissions, recording SHA-256 content-addressed blobs in `.mach/history`. | `engine/vfs` |
| **Polyglot workspace** | `Workspace -> Module[] -> Facet[]` (`go.module`, `go.workspace`, `flutter.app`, `dart.package`, `proto.schema`) + `SDKRef[]`. | `engine/project` |
| **GC-safe syntax arenas** | Syntax nodes live in flat value slices (`[]Node` indexed by `NodeID uint32`) with zero heap pointers inside `Node`. | `engine/syntax` |
| **Virtualized viewport** | `CodeCanvasRenderBox` paints only `EditorDisplaySnapshot` visible lines via `ui.ParagraphBuilder` — never `TextField`. | `engine/editorview`, `apps/mach_desktop` |
| **Daemon seam** | `mach_desktop` talks to `machd` over a `0600` Unix domain socket (`JSON-RPC 2.0`), surviving UI restarts and enabling SSH Remote Dev. | `engine/protocol`, `engine/automation` |

---

## 2. Enforced dependency layering (`L0–L7`)

Checked on every commit by `go run ./cmd/xtask layers`:

```text
 L7  cmd/mach-cli · cmd/xtask · apps/mach_desktop/lib/main.dart
 L6  engine/automation · apps/mach_desktop/lib/src/*
 L5  engine/session · engine/catalog
 L4  engine/editorview · engine/refactor · engine/runengine · engine/plugins
 L3  engine/lsp · engine/dap · engine/langgo · engine/langflutter · engine/polyglot
 L2  engine/ops · engine/syntax · engine/index · engine/vcs · engine/terminal
 L1  engine/doc · engine/project
 L0  engine/text · engine/vfs · engine/protocol   (zero internal imports)
```

---

## 3. The UI-swap & daemon seam

```text
mach_desktop (Flutter L6)    mach-cli    mach-cli mcp (stdio)
           |                    |                 |
           +---- Unix socket ---+-----------------+
                        |
              automation.DaemonServer (L6)
                        |
          session.Session + CommandRegistry (L5)
                        |
     editorview / runengine / langgo / langflutter (L3–L4)
                        |
           text.Rope + vfs.FS + index.StubIndex (L0–L2)
```

Any frontend needs only four contracts from `Session`:
1. **`command.list` / `command.run`:** Invokes any `CommandId` with strict JSON validation.
2. **`editor.displaySnapshot`:** Fetches the visible window of tokenized lines and gutter targets.
3. **Workspace & Run `ViewModels`:** Returned by `workspace.inspect`, `run.listConfigurations`, and `navigate.searchEverywhere`.
4. **Preferences & Appearance tokens:** Returned by `prefs.get` / `session.ping`.

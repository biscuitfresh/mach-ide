# Roadmap

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** minor (`M8` completed: cross-language Go ↔ Flutter `polyglot.Graph` for Protobuf/gRPC, JSON-RPC, OpenAPI & `dart:ffi`, `Ctrl+Alt+B` Dart → Go handler jump, live Compound Go + Flutter `runengine.Multiplexer`, and Flutter `POLYGLOT` dock + Run/Stop controls) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Forward-looking execution plan, the **Alpha Self-Hosting Gate**, and milestone Definitions of Done (DoD).
Status legend: ✅ done · 🟡 in progress · ⬜ not started.

## Alpha Gate (Self-Hosting Mach Inside Mach)

Mach leaves pre-alpha and enters **alpha** only when a developer can build, navigate, debug, and hot-reload Mach's own Go + Flutter repository *inside Mach* across all six daily workflows without falling back to another editor:

| Core daily workflow | Works end to end? | Current evidence (`M0`) | Target milestone |
|---|---|---|---|
| 1. Open Mach repo, Search Everywhere across Go & Dart symbols, edit & save with Local History | **yes** | Interactive `CodeCanvas` typing/IME/multi-cursor/folding/soft-wrap, B-tree Rope, `gotreesitter` CSTs, persistent `.mach/index/mach.idx` + trigram grep, `.gitignore` watcher, `.mach/history` diff/restore & crash recovery live | `M3` ✅ |
| 2. Navigate Go Engine (`Go to Declaration/Implementation`, live diagnostics on unsaved buffers) | **yes** | Supervised `gopls` (`engine/lsp`) synced to unsaved VFS buffers with `publishDiagnostics` + honest `go/ast` declaration & interface-implementation resolution live | `M5` ✅ |
| 3. Run & debug a table-driven Go `t.Run` subtest with Delve (`dlv dap`), inspecting goroutines & locals | **yes** | Real `go test -v -json` `t.Run` runner (`go.runTarget`), edit-rebasing conditional breakpoints (`debug.setBreakpoint`), and supervised `dlv dap` (`engine/dap`) goroutines/locals/watch/step live | `M5` ✅ |
| 4. Navigate Flutter Desktop app (`apps/mach_desktop`) with Dart Analysis diagnostics & completions | **yes** | Supervised `dart language-server` (`engine/lsp`) synced to unsaved `.dart` VFS buffers with `publishDiagnostics` + honest `dart/scan` fallback live | `M6` ✅ |
| 5. Launch a Flutter app, edit `.dart`, trigger `<50 ms` Stateful Hot Reload on save, and inspect live Widget Tree | **yes** | Supervised `flutter daemon` (`engine/langflutter`) device matrix + `doc.save` Hot Reload (`P7` 0.05 ms p95), bidirectional Dart VM Service Widget Tree ↔ Source inspector & Dart DAP live | `M6` ✅ |
| 6. Drive workspace inspection, symbol search, edits, and test discovery over `mach-cli` and `mach-cli mcp` | **yes** | Verified in `engine/automation` & `engine/session` tests | `M0` ✅ |

---

## Milestones & Definitions of Done

Every milestone MUST keep `go run ./cmd/xtask ci` green across Linux, macOS, and Windows.

| M | Name | Status | Scope (key items) | Definition of Done (DoD) |
|---|---|---|---|---|
| **M0** | Skeleton & Governance | ✅ | `L0–L7` Go packages, `xtask` (`layers`, `parity`, `scorecard`, `ci`), `panic_hunt`, `mach-cli` (`serve`, `mcp`, `inspect`), Flutter `MachShell` + `CodeCanvasRenderBox` + 4 WCAG themes, `.md` suite | `go run ./cmd/xtask ci` green; 24 Go packages verified `CGO_ENABLED=0`; 4 themes ≥ 4.5:1 contrast; `CodeCanvas` uses zero `TextField` widgets |
| **M1** | Rope, VFS Watcher & Local History | ✅ | Balanced B-tree Rope splits, `fsnotify` watcher with `.gitignore` filtering, persistent Local History manifest & diff restore command, crash-recovery journal | Fuzz suite (`100k` random UTF-8/emoji edits + anchor rebases); open `100 MB` log in `<40 ms`; restore deleted buffer content from `.mach/history` |
| **M2** | Incremental CST & Persistent Stubs | ✅ | Pure-Go `gotreesitter` integration (Go, Dart, YAML, JSON, Proto, SQL, Markdown, TOML), syntactic `Extend`/`Shrink Selection` (`Ctrl+W`), persistent binary `StubIndex` (`.mach/index/mach.idx`) + trigram grep | Cold-index `250k LOC` Go+Flutter repo in `<3 s` (measured `55 ms`); warm load `<100 ms` (measured `13.6 ms`); Search Everywhere `<15 ms` p95 (measured `2.23 ms`) |
| **M3** | Interactive 120 Hz Editor & Docking | ✅ | Hardware key + IME `TextInputClient` on `CodeCanvas`, multi-cursor, rectangular selection, soft wrap, code folding, detachable/splittable persistent tool-window docks (`.mach/layout.json`) | Type & scroll in `50,000`-line `.go`/`.dart` buffer at `≤ 8 ms` p99 frame time (`P2` 0.30 ms p95); keyboard traversal has zero focus traps |
| **M4** | Loopback UI Bridge & Keymaps | ✅ | `mach_desktop` authenticated loopback control bridge (`ui.screenshot`, `ui.accessibilityTree`, synthetic `ui.key`/`ui.click`, `ui.setTheme`), customizable IntelliJ/VS Code/macOS keymap editor (`.mach/keymap.json`), cancellable background `JobPool` with `CancelToken` | Automated offscreen screenshot + accessibility tree tests pass across all 4 themes at `1x`/`1.5x`/`2x` scale (12 combinations); `P10` cancel latency `1.11 ms` p95 (`<= 50 ms`) |
| **M5** | Deep Go Intelligence & Delve | ✅ | Supervised `gopls` synced to unsaved VFS revisions (`engine/lsp`), Go toolchain switcher (`go.toolchains`/`go.setToolchain`), gutter Run/Debug execution (`go test -v -json`), integrated Delve (`dlv dap`) debugger (`engine/dap`: goroutines, locals, watches, conditional breakpoints) | Set conditional breakpoint inside a `t.Run` subtest from the gutter, inspect goroutines & locals in Debug dock, step & resume (verified in `engine/lsp`, `engine/dap`, `engine/session`, and Flutter UI tests) |
| **M6** | Deep Flutter/Dart, Hot Reload & Inspector | ✅ | Supervised `dart language-server`, `flutter daemon` device selector (`flutter.devices`/`flutter.startDaemon`), `<50 ms` Stateful Hot Reload on save (`P7` 0.05 ms p95), Dart DAP debugger (`debug.startDart`), bidirectional Dart VM Service Widget Tree ↔ Source inspector (`flutter.widgetTree`/`flutter.selectWidget`) | **Passes Alpha Self-Hosting Gate:** all 6 daily workflows verified end-to-end across Go + Flutter (`engine/langflutter`, `engine/session`, and Flutter desktop UI tests) |
| **M7** | Transactional Refactoring & Intentions | ✅ | Previewable multi-file Rename (`refactor.rename`), Extract Function/Method (`refactor.extractFunction`), Extract Flutter Widget (`refactor.extractFlutterWidget` + `Wrap with Column/Builder/Padding/Center`), Go Implement Interface (`refactor.goImplementInterface`) & struct-tag intentions (`code.contextActions` / `Alt+Enter`), workspace Problems dock (`workspace.problems`) | Multi-file Rename + Extract Widget + Implement Interface undo cleanly in one `Ctrl+Z` step (verified in `engine/refactor`, `engine/session`, and Flutter UI tests) |
| **M8** | Polyglot Go ↔ Flutter Bridge | ✅ | Cross-language `polyglot.Graph` edges for Protobuf/gRPC, JSON-RPC, OpenAPI routes & `dart:ffi` ↔ Go `//export` (`polyglot.graph`/`polyglot.navigate`), live **Compound Go + Flutter** `runengine.Multiplexer` (`run.startCompound`/`run.logs`/`run.stopCompound`) with clickable Go/Dart stack links, and Flutter `POLYGLOT` dock | Go-to-Implementation (`Ctrl+Alt+B`) from a Dart gRPC/JSON-RPC/OpenAPI/FFI client jumps straight to the Go server handler; compound multiplexer launches & logs Go + Flutter processes concurrently (verified in `engine/polyglot`, `engine/runengine`, `engine/session`, and Flutter UI tests) |
| **M9** | Git, 3-Way Merge & PTY Terminal | ⬜ | Commit tool window (hunk/line staging), inline gutter diff/rollback, IntelliJ-style **3-way conflict resolver**, Git log graph, GPU-rendered PTY terminal with clickable Go/Dart stack links | Resolve multi-file merge conflict in 3-way view; click Go panic or `package:` URI in terminal to jump to line/col |
| **M10** | Profilers, Coverage & HTTP/DB Tools | ⬜ | Editor coverage gutters (`go test -coverprofile`, `flutter test --coverage`), Go `pprof` flamegraph + inline alloc hints, Dart frame timeline, `.http` runner & SQLite/Postgres schema browser | Profile Go benchmark and inspect CPU/alloc flamegraph + per-line annotations inside Mach |
| **M11** | Sandboxed `.wasm` Plug-ins & Agent Hub | ⬜ | Pure-Go `wazero` host implementing Plug-in ABI v1 (`docs/plugins.md`), runtime plug-in install/reload, Preferences › AI Integrations 1-click MCP client registration | Hostile infinite-loop & OOM `.wasm` plug-in traps within budget with zero UI frame drops; external AI agent completes 10 refactoring tasks over MCP |
| **M12** | Beta Parity & Distribution | ⬜ | All `perf/budgets.toml` targets met on `500k LOC` corpora, optional Vim modal layer at `L4`, `i18n` catalog, signed Linux (`.deb`/Flatpak/AppImage), macOS (`.dmg`), and Windows installers | Ready-for-real-work `≥ 75%` on `target-app-parity.md`; `<100` open bugs |

## Current focus

1. **`M9` Git Staging, Inline Diff/Rollback, 3-Way Merge Resolver & Integrated PTY Terminal** ([G7](gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal-vcsthreewaymerge))
2. **`M10` Profilers (`pprof` flamegraphs, Dart timeline), Coverage Gutters & HTTP/DB Tools** ([G8](gaps.md#g8-go-pprof-flamegraphs-dart-timeline-and-coverage))
3. **`M11` Sandboxed Pure-Go `wazero` `.wasm` Plug-in Host & Agent Hub** ([G9](gaps.md#g9-pure-go-wazero-webassembly-plug-in-execution-host))

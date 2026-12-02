# Roadmap

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** minor (`M4` completed: authenticated loopback UI control bridge verified across 4 themes × 3 DPI scales, customizable IntelliJ/VS Code/macOS Keymap Editor in `.mach/keymap.json`, and cancellable background `JobPool` (`P10` 1.11 ms p95)) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Forward-looking execution plan, the **Alpha Self-Hosting Gate**, and milestone Definitions of Done (DoD).
Status legend: ✅ done · 🟡 in progress · ⬜ not started.

## Alpha Gate (Self-Hosting Mach Inside Mach)

Mach leaves pre-alpha and enters **alpha** only when a developer can build, navigate, debug, and hot-reload Mach's own Go + Flutter repository *inside Mach* across all six daily workflows without falling back to another editor:

| Core daily workflow | Works end to end? | Current evidence (`M0`) | Target milestone |
|---|---|---|---|
| 1. Open Mach repo, Search Everywhere across Go & Dart symbols, edit & save with Local History | **yes** | Interactive `CodeCanvas` typing/IME/multi-cursor/folding/soft-wrap, B-tree Rope, `gotreesitter` CSTs, persistent `.mach/index/mach.idx` + trigram grep, `.gitignore` watcher, `.mach/history` diff/restore & crash recovery live | `M3` ✅ |
| 2. Navigate Go Engine (`Go to Declaration/Implementation`, live diagnostics on unsaved buffers) | no | `go/ast` stubs & lexical spans live; `gopls` supervisor pending | `M5` |
| 3. Run & debug a table-driven Go `t.Run` subtest with Delve (`dlv dap`), inspecting goroutines & locals | partial | `go/ast` discovers `TestX` & `t.Run` subtests in `engine/langgo`; `dlv dap` execution pending | `M5` |
| 4. Navigate Flutter Desktop app (`apps/mach_desktop`) with Dart Analysis diagnostics & completions | no | `pubspec.yaml` facet & widget stubs live; `dart language-server` supervisor pending | `M6` |
| 5. Launch a Flutter app, edit `.dart`, trigger `<50 ms` Stateful Hot Reload on save, and inspect live Widget Tree | partial | `HotReloadOnSave` preference & command wired; `flutter daemon` & VM Service pending | `M6` |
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
| **M5** | Deep Go Intelligence & Delve | ⬜ | Supervised `gopls` synced to unsaved VFS revisions, Go toolchain switcher, gutter Run/Debug execution (`go test -run`), integrated Delve (`dlv dap`) debugger (goroutines, watches, inline values) | Set conditional breakpoint inside a `t.Run` subtest from the gutter, inspect goroutines & locals in Debug dock, step & resume |
| **M6** | Deep Flutter/Dart, Hot Reload & Inspector | ⬜ | Supervised `dart language-server`, `flutter daemon` device selector, `<50 ms` Stateful Hot Reload on save, Dart DAP debugger, bidirectional Dart VM Service Widget Tree ↔ Source inspector | **Passes Alpha Self-Hosting Gate:** edit, debug, and hot-reload Mach inside Mach |
| **M7** | Transactional Refactoring & Intentions | ⬜ | Previewable multi-file Rename, Extract Function/Method, Extract Flutter Widget (`Wrap with Column/Builder/Padding`), Go Implement Interface & struct-tag intentions (`Alt+Enter`), workspace Problems dock | Multi-file Rename + Extract Widget + Implement Interface undo cleanly in one `Ctrl+Z` step |
| **M8** | Polyglot Go ↔ Flutter Bridge | ⬜ | Cross-language `StubIndex` edges for Protobuf/gRPC/ConnectRPC, OpenAPI routes, and `dart:ffi` ↔ Go `//export` symbols; live **Compound Go + Flutter** process & log multiplexer | Go-to-Implementation from a Dart gRPC client jumps straight to the Go server handler; compound runner launches & debugs both together |
| **M9** | Git, 3-Way Merge & PTY Terminal | ⬜ | Commit tool window (hunk/line staging), inline gutter diff/rollback, IntelliJ-style **3-way conflict resolver**, Git log graph, GPU-rendered PTY terminal with clickable Go/Dart stack links | Resolve multi-file merge conflict in 3-way view; click Go panic or `package:` URI in terminal to jump to line/col |
| **M10** | Profilers, Coverage & HTTP/DB Tools | ⬜ | Editor coverage gutters (`go test -coverprofile`, `flutter test --coverage`), Go `pprof` flamegraph + inline alloc hints, Dart frame timeline, `.http` runner & SQLite/Postgres schema browser | Profile Go benchmark and inspect CPU/alloc flamegraph + per-line annotations inside Mach |
| **M11** | Sandboxed `.wasm` Plug-ins & Agent Hub | ⬜ | Pure-Go `wazero` host implementing Plug-in ABI v1 (`docs/plugins.md`), runtime plug-in install/reload, Preferences › AI Integrations 1-click MCP client registration | Hostile infinite-loop & OOM `.wasm` plug-in traps within budget with zero UI frame drops; external AI agent completes 10 refactoring tasks over MCP |
| **M12** | Beta Parity & Distribution | ⬜ | All `perf/budgets.toml` targets met on `500k LOC` corpora, optional Vim modal layer at `L4`, `i18n` catalog, signed Linux (`.deb`/Flatpak/AppImage), macOS (`.dmg`), and Windows installers | Ready-for-real-work `≥ 75%` on `target-app-parity.md`; `<100` open bugs |

## Current focus

1. **`M5` Supervised `gopls` VFS sync & integrated Delve (`dlv dap`) goroutine/subtest debugger** ([G2](gaps.md#g2-supervised-gopls-and-delve-debugger-go-002-go-003))
2. **`M6` Supervised Dart Analysis Server, `flutter daemon` Stateful Hot Reload & live VM Service Widget Inspector** ([G3](gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector-flut-002-flut-003))
3. **`M7` Transactional Refactorings (Rename, Extract Function/Widget, Implement Go Interface) & `Alt+Enter` Intentions** ([G5](gaps.md#g5-transactional-refactoring-and-intentions-refactor-codecontextactions))

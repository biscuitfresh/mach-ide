# Where Mach falls short of GoLand + IntelliJ Flutter

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** major (initial ranked gap list `G1–G10` created at `M0`) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Every known shortfall between Mach and daily-driver parity, ranked by impact on reaching the **Alpha Self-Hosting Gate (`M6`)** and **Beta (`M12`)**. Checklist IDs (`CORE-…`, `GO-…`, `FLUT-…`, `UI-…`, `AUTO-…`) reference rows in [`scorecard.md`](scorecard.md).

## Summary

| # | Gap | Kind | Gate Impact | Estimate |
|---|---|---|---|---:|
| G1 | Incremental CST (`gotreesitter`) & persistent on-disk `StubIndex` | indexing | **done (`M2`)** | 0 h |
| G2 | Supervised `gopls` VFS sync & integrated Delve (`dlv dap`) debugger | Go | **done (`M5`)** | 0 h |
| G3 | Supervised Dart Analysis, `flutter daemon` Hot Reload & VM Widget Inspector | Flutter | **done (`M6`)** | 0 h |
| G4 | Interactive `CodeCanvas` input (hardware keys, multi-cursor, IME) & split docking | editor / UI | **done (`M3`)** | 0 h |
| G5 | Transactional refactorings (Rename, Extract Function/Widget, Implement Interface) | refactoring | **done (`M7`)** | 0 h |
| G6 | Polyglot Go ↔ Flutter symbol bridge (Protobuf/gRPC, JSON-RPC, OpenAPI, Dart FFI) & Compound multiplexer | polyglot | **done (`M8`)** | 0 h |
| G7 | Git staging, 3-way conflict merge dialog & integrated terminal with stack links | VCS / tools | **done (`M9`)** | 0 h |
| G8 | Go `pprof` flamegraphs, Dart timeline, inline coverage gutters & HTTP/DB tools | profiling | **done (`M10`)** | 0 h |
| G9 | Pure-Go `wazero` WebAssembly plug-in execution host & 1-click MCP Agent Hub | ecosystem | **done (`M11`)** | 0 h |
| G10 | Cross-OS packaging (`.deb`, Flatpak, macOS, Windows), `500k LOC` `P9` RSS, Vim & `i18n` | distribution | **done (`M12`)** | 0 h |

---

## Detailed gaps

### G1. Incremental CST (`gotreesitter`) and persistent StubIndex (`CORE-003`, `CORE-005`) — **DONE (`M2`)**
- **Done 2026-12-02 (`M2`):** Pure-Go `gotreesitter v0.59.0` incremental CSTs (`Go`, `Dart`, `YAML`, `JSON`, `Protobuf`, `SQL`, `Markdown`, `TOML`) in pointer-free `noscan` `[]Node` arenas (`P6` 1.52 ms p95), syntactic `edit.expandSelection`/`edit.shrinkSelection`, and CRC32-verified `.mach/index/mach.idx` persistent `StubIndex` + trigram grep (`250k LOC` cold index in 55 ms, warm load 13.6 ms, `P4` 2.23 ms p95).

### G2. Supervised `gopls` and Delve debugger (`GO-002`, `GO-003`) — **DONE (`M5`)**
- **Done 2026-12-02 (`M5`):** `engine/lsp` runs a supervised `Content-Length` JSON-RPC 2.0 `gopls` client synced to unsaved `BufferSnapshot` revisions with live `publishDiagnostics` (plus honest `go/ast` declaration & interface-implementation fallback when `gopls` is absent); `engine/langgo` provides Go toolchain discovery/switching (`go.toolchains`/`go.setToolchain`) and real `go test -v -json` `t.Run` subtest execution (`go.runTarget`); `engine/dap` runs a supervised `dlv dap` client with edit-rebasing conditional breakpoints, goroutines, stack frames, locals, watches, and stepping (`debug.setBreakpoint`/`debug.startDelve`/`debug.inspect`/`debug.step`), wired into Mach's gutter & `DEBUG (DELVE)` dock.

### G3. `flutter daemon` Hot Reload and VM Widget Inspector (`FLUT-002`, `FLUT-003`) — **DONE (`M6`)**
- **Done 2026-12-02 (`M6`):** `engine/lsp` supervises `dart language-server` synced to unsaved `.dart` VFS revisions (`flutter.lspStatus` + honest `dart/scan` fallback); `engine/langflutter` discovers/switches Flutter/Dart SDKs (`flutter.sdks`/`flutter.setSDK`), supervises `flutter daemon` (`flutter.startDaemon`/`flutter.stopDaemon`/`flutter.devices`/`flutter.hotReload` + live `doc.save` Stateful Hot Reload at `P7` 0.05 ms p95 <= 50 ms), and implements loopback Dart VM Service bidirectional Widget Tree ↔ Source inspection (`flutter.widgetTree`/`flutter.selectWidget`), paired with Dart DAP (`debug.startDart`) and live Widget Inspector dock controls in `apps/mach_desktop`.

### G4. Interactive editor input, IME, and persistent split docking (`UI-003`, `UI-004`) — **DONE (`M3`)**
- **Done 2026-12-02 (`M3`):** `InteractiveCodeEditor` + `CodeCanvasRenderBox` deliver hardware-key & desktop IME `TextInputClient` editing with zero `TextField` widgets and zero focus traps, multi-cursor (`editor.addCursor`/`editor.typeText`/`editor.backspace`/`editor.moveCursor`), rectangular selection (`editor.rectangularSelect`), CST folding (`editor.toggleFold`), UTF-8-safe soft wrap (`SoftWrapColumn`), LRU-cached 120 Hz rendering (`<= 8 ms` p99 on `50,000`-line buffers), and resizable/split/detachable tool windows persisted to `.mach/layout.json` (`workspace.getDockLayout`/`workspace.setDockLayout`).

### G5. Transactional refactoring and intentions (`refactor.*`, `code.contextActions`) — **DONE (`M7`)**
- **Done 2026-12-02 (`M7`):** `engine/refactor` + `engine/session` implement previewable multi-file AST/token Rename (`refactor.rename`), Extract Function (`refactor.extractFunction`), Extract Flutter Widget (`refactor.extractFlutterWidget`), Flutter `Wrap with Padding/Column/Builder/Center`, Go Implement Interface (`refactor.goImplementInterface`), Go JSON struct tags, and `Alt+Enter` Context Actions (`code.contextActions`), all committing as single-step undoable `ops.Transaction`s, paired with `workspace.problems` and Flutter Desktop's lightbulb popup & `PROBLEMS` dock.

### G6. Polyglot Go ↔ Flutter symbol bridge (`POLY-001`) — **DONE (`M8`)**
- **Done 2026-12-02 (`M8`):** `engine/polyglot.BuildGraph` discovers Go ↔ Flutter/Dart cross-language links across Protobuf/gRPC, JSON-RPC (including Mach's own Go `CommandRegistry` ↔ Flutter `dispatchCommand`), OpenAPI/HTTP routes, and `dart:ffi` ↔ Go `//export` (`polyglot.graph`/`polyglot.navigate`), wired into `navigate.goToImplementation` (`Ctrl+Alt+B`) so Dart client calls jump directly to Go handlers; `engine/runengine.Multiplexer` concurrently runs Compound Go + Flutter process groups with tagged stdout/stderr logs and parsed clickable Go/Dart stack links (`run.startCompound`/`run.logs`/`run.stopCompound`), surfaced in Flutter Desktop's `POLYGLOT` tab and header Run/Stop controls.

### G7. Git, 3-way merge, and integrated PTY terminal (`vcs.threeWayMerge`) — **DONE (`M9`)**
- **Done 2026-12-02 (`M9`):** `engine/vcs` + `engine/session` implement Git status (`vcs.status`), inline diff & gutter markers (`vcs.diff`), file & single-hunk staging (`vcs.stage`), inline hunk rollback (`vcs.rollbackHunk`), commit (`vcs.commit`), commit log graph (`vcs.log`), and IntelliJ-style 3-way conflict resolution (`vcs.threeWayMerge` + `ThreeWayMergeDialog`, bringing catalog parity to 100.0% / 105 of 105 actions); `engine/terminal` + `engine/session` implement live interactive shell sessions (`terminal.open`/`write`/`read`/`resize`/`close`/`resolveLink`) with VT ANSI cleaning and clickable Go panic & Dart `package:` stack links surfaced in Flutter Desktop's `GIT` and `TERMINAL` (`Alt+F12`) docks.

### G8. Go `pprof` flamegraphs, Dart timeline, and coverage (`PROF-001`, `PROF-002`) — **DONE (`M10`)**
- **Done 2026-12-03 (`M10`):** `engine/langgo` runs live `go test -bench -cpuprofile -memprofile` + `go tool pprof -lines -top -cum` (`profile.goBenchmark`) and `go test -coverprofile` (`coverage.run`), streaming coverage gutter stripes (`covered`/`uncovered`) and inline `pprof` CPU/alloc hint pills directly into `editorview.DisplayLine` and `CodeCanvasRenderBox`; `engine/langflutter` parses Flutter `lcov.info` and Dart VM frame timelines (`profile.dartTimeline`); `engine/runengine` adds an IntelliJ-style `.http` client runner (`tools.runHttp`) and pure-Go SQLite/Postgres/SQL schema browser (`tools.dbSchema`), surfaced in Flutter Desktop's `PROFILER` and `HTTP / DB` docks.

### G9. Pure-Go `wazero` WebAssembly plug-in execution host (`AUTO-003`) — **DONE (`M11`)**
- **Done 2026-12-03 (`M11`):** `engine/plugins.Host` runs pure-Go `wazero v1.12.0` (`CGO_ENABLED=0`) enforcing zero host imports (`AllowHostImport: false`), linear memory page caps (`WithMemoryLimitPages`), and context-deadline preemption (`WithCloseOnContextDone`) verified against hostile WASI imports, infinite loops, and OOM allocations; `engine/session` registers `plugin.install`, `plugin.list`, `plugin.run`, `plugin.reload`, `plugin.uninstall`, and `ai.mcpConfig` (surfaced in `PluginsAndAIDialog`); `engine/automation/m11_mcp_agent_test.go` verifies an external AI agent completing 10 refactoring tasks over real MCP stdio while path escapes fail closed.

### G10. Cross-OS signed packaging (`DIST-001`, `DIST-002`) — **DONE (`M12`)**
- **Done 2026-12-03 (`M12`):** Verified `500k LOC` Go + Flutter corpus (`P9` `41 MB` idle RSS `<= 250 MB` enforced, `10/10` performance budgets passing), added optional `L4` Vim modal editing (`engine/editorview/vim.go`, `editor.vimToggle`/`editor.vimKey`), 5-locale `i18n` catalog (`en`, `es`, `de`, `ja`, `zh-Hans`, `i18n.getCatalog` + `MachL10n`), and cross-OS `CGO_ENABLED=0` build/packaging pipeline (`xtask crossbuild`, `scripts/package.sh` with Linux `.deb`/Flatpak/AppStream, macOS `Info.plist`, Windows MSIX manifest, `SHA256SUMS.txt`, and `MACH_SIGN_CMD` signing hook).

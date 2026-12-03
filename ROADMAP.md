# Mach roadmap

**Stage: M11 Sandboxed `.wasm` Plug-ins & Agent Hub (Beta Candidate)** · next: **M12 Beta Parity & Cross-OS Distribution**, ~40–70 agent-hours away

> **Last reviewed:** 2026-12-03 · **Last updated:** 2026-12-03 · **Change:** minor (`M11` completed: pure-Go `wazero v1.12.0` (`CGO_ENABLED=0`) zero-import WebAssembly Plug-in ABI v1 host (`plugin.install`/`plugin.list`/`plugin.run`/`plugin.reload`/`plugin.uninstall`) trapping hostile host imports, infinite loops, and OOM memory bombs cleanly, 1-click MCP client registration (`ai.mcpConfig` + `PluginsAndAIDialog`), and 10-task MCP external AI agent refactoring E2E suite -> **116/116 catalog actions = 100.0%, 107 headless commands, 33/33 scorecard checklist items done**) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha Gate), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **100.0%** (116 / 116 catalog actions live; 107 headless Engine commands; 0 engine gaps) | measured (`go run ./cmd/xtask parity`) |
| **Ready for real work** | **~86%** (82–90%, M11 Sandboxed `.wasm` Plug-ins & Agent Hub) | estimated: weighted by dimension below |
| Go backend practitioner | ~89% | estimated: full Go loop + Delve + refactorings + Git 3-way merge + Terminal + `pprof`/coverage + `.http`/DB + sandboxed `.wasm` plug-ins & MCP live |
| Flutter app practitioner | ~86% | estimated: full Flutter loop + Hot Reload + Widget Inspector + Extract/Wrap Widget + Git 3-way merge + Terminal + LCOV/Timeline + `.wasm` plug-ins & MCP live |
| Polyglot Go + Flutter stack dev | ~88% | estimated: Go ↔ Dart bridge (`Ctrl+Alt+B`), Compound runner, Git 3-way merge, Terminal, Profilers/Coverage, HTTP/DB, `.wasm` plug-ins & 10-task MCP agent hub live (`M11`) |
| **Alpha (Self-Hosting Gate)** | **PASSED (`M6` ✅)** | all 6 core daily workflows verified end-to-end |
| Remaining to **Beta** | **~40–70 h** | estimated (`M12` final milestone) |

**Why Beta Candidate (`M11`).** All 33/33 scorecard feature & reliability items are now **done** (0 partial, 0 missing) and Mach holds **100.0% action catalog parity (116/116 actions live, 107 headless Engine commands)**, including a pure-Go `wazero` `.wasm` sandbox verified against hostile WASI imports, infinite loops, and OOM allocations, plus a 10-task external AI agent MCP refactoring suite and 1-click MCP client registration. Only **M12** (`500k LOC` corpus + `P9` idle RSS verification, optional `L4` Vim modal layer, `i18n` catalog, and cross-OS packaging scripts) remains for Beta!

## By dimension

| Dimension | % ready | Hours to Beta | Doc |
|---|---:|---:|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor, soft wrap, scroll, coverage & inline hints) | 94% | 5–10 h | [architecture](docs/architecture.md#1-goals-and-principles) |
| Indexing, CST, Search Everywhere & cancellable JobPool | 90% | 5–10 h | [gaps](docs/gaps.md#g1-incremental-cst-gotreesitter-and-persistent-stubindex-core-003-core-005--done-m2) |
| Go intelligence, `gopls`, Delve, `pprof` & coverage | 92% | 5–10 h | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger-go-002-go-003--done-m5) |
| Flutter/Dart intelligence, Hot Reload, Inspector, LCOV & Timeline | 89% | 5–10 h | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector-flut-002-flut-003--done-m6) |
| Refactoring & `Alt+Enter` intentions | 85% | 5–10 h | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions-refactor-codecontextactions--done-m7) |
| Polyglot Go ↔ Flutter bridge & Compound runner | 85% | 5–10 h | [gaps](docs/gaps.md#g6-polyglot-go--flutter-symbol-bridge-poly-001--done-m8) |
| Docking UI, themes, keymaps, Plug-ins & AI Hub, Profiler, HTTP/DB, Git & Terminal docks | 97% | 5 h | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated terminal | 85% | 5–10 h | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal-vcsthreewaymerge--done-m9) |
| Profilers, coverage gutters & HTTP/DB tools | 85% | 5–10 h | [gaps](docs/gaps.md#g8-go-pprof-flamegraphs-dart-timeline-and-coverage--done-m10) |
| Automation, CLI, loopback UI bridge, MCP & `.wasm` plug-ins | 95% | 5 h | [control-protocol](docs/control-protocol.md), [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance & stability | 90% (9/9 measured budgets met; `P9` `500k LOC` corpus next in `M12`) | ongoing | [scorecard](docs/scorecard.md#performance) |

## Upcoming

| Rank | Milestone | Estimate |
|---|---|---:|
| 1 | **M12:** Beta Parity (`500k LOC` corpus & `P9` RSS), Optional `L4` Vim Modal Layer, `i18n` Catalog & Cross-OS Packaging | 40–70 h |

## Progress log

| Date | Entry |
|---|---|
| 2026-12-03 | `M11` completed (**116/116 catalog actions = 100.0%, 107 headless commands, 33/33 scorecard items done**): pure-Go `wazero v1.12.0` (`CGO_ENABLED=0`) zero-import `.wasm` plug-in host (`plugin.install`/`list`/`run`/`reload`/`uninstall`) trapping hostile WASI imports, infinite loops & OOM allocations cleanly, 1-click MCP client registration (`ai.mcpConfig` + `PluginsAndAIDialog`), and 10-task external AI agent MCP refactoring E2E test. |
| 2026-12-03 | `M10` completed (**110/110 catalog actions live = 100.0%, 101 headless commands**): live Go benchmark `pprof` CPU + alloc flamegraphs & per-line inline editor annotations (`profile.goBenchmark`), Go (`go test -coverprofile`) & Flutter (`lcov.info`) coverage gutters (`coverage.run`), Dart frame timeline jank analyzer (`profile.dartTimeline`), IntelliJ-style `.http` runner (`tools.runHttp`), pure-Go SQLite/Postgres/SQL schema browser (`tools.dbSchema`), `CodeCanvasRenderBox` coverage stripes + inline `pprof` pills, and Flutter `PROFILER` + `HTTP / DB` docks. |
| 2026-12-02 | `M9` completed (**100.0% catalog parity: 105/105 actions live, 96 headless Engine commands, 0 engine gaps**): native Git status/inline diff/hunk staging/hunk rollback/commit/log graph (`vcs.*`), IntelliJ-style 3-way conflict resolver (`vcs.threeWayMerge` + `ThreeWayMergeDialog`), integrated terminal (`terminal.*`) with VT ANSI cleaning & clickable Go/Dart `package:` stack links, and Flutter `GIT` + `TERMINAL` (`Alt+F12`) docks. |
| 2026-12-02 | `M8` completed: cross-language Go ↔ Flutter/Dart `polyglot.Graph` for Protobuf/gRPC, JSON-RPC, OpenAPI/HTTP routes & `dart:ffi` ↔ Go `//export` (`polyglot.graph`/`polyglot.navigate`), Go-to-Implementation (`Ctrl+Alt+B`) jumping straight from Dart call sites to Go server handlers, live Compound Go + Flutter `runengine.Multiplexer` (`run.startCompound`/`run.logs`/`run.stopCompound`) with clickable Go/Dart stack links, and Flutter `POLYGLOT` dock + header Run/Stop controls (92/93 catalog actions live = 98.9%, 83 headless Engine commands). |
| 2026-12-02 | `M7` completed: transactional multi-file AST/token Rename (`refactor.rename`), Extract Function (`refactor.extractFunction`), Extract Flutter Widget (`refactor.extractFlutterWidget`) & Wrap with Padding/Column/Builder/Center, Go Implement Interface (`refactor.goImplementInterface`), Go JSON struct tags & `Alt+Enter` Context Actions (`code.contextActions`), all reverting cleanly in a single `Ctrl+Z` `ops.Transaction` step, plus `workspace.problems` & Flutter `PROBLEMS` dock + lightbulb popup (87/88 catalog actions live = 98.9%). |
| 2026-12-02 | `M6` completed (**Alpha Self-Hosting Gate PASSED**): supervised `dart language-server`, Flutter/Dart SDK switcher, supervised `flutter daemon` device matrix + `<50 ms` Stateful Hot Reload (`P7` 0.05 ms p95), bidirectional Dart VM Service Widget Inspector, Dart DAP, plus i3 GTK tiling fix, wheel/trackpad/scrollbar scrolling, and `Ctrl+Backspace`/`Ctrl+Delete`/`Ctrl+D`/`Ctrl+/`/`Ctrl+A/C/X/V` power editing. |
| 2026-12-02 | `M5` completed: supervised `gopls` synced to unsaved VFS snapshots + honest `go/ast` fallback, Go toolchain switcher, real `go test -v -json` `t.Run` subtest runner, edit-rebasing conditional breakpoints, and supervised Delve `dlv dap` goroutine/locals/watch debugger. |
| 2026-12-02 | `M4` completed: authenticated `127.0.0.1` loopback UI control bridge (`ui.screenshot`, `ui.accessibilityTree`, `ui.key`, `ui.click`) verified across 4 themes × 3 DPI scales, customizable Keymap Editor (`.mach/keymap.json`), and cancellable `JobPool` (`P10` 1.11 ms p95). |
| 2026-12-02 | `M3` completed: interactive hardware-key & desktop IME `TextInputClient` editing on `CodeCanvasRenderBox`, multi-cursor, rectangular selection, CST folding, soft wrap, and persistent split/detachable docks (`.mach/layout.json`), `<= 8 ms` p99 on `50k`-line buffers. |
| 2026-12-02 | `M2` completed: pure-Go `gotreesitter v0.59.0` incremental CSTs (8 languages, `P6` 1.52 ms p95), `Extend`/`Shrink Selection`, and persistent CRC32 `.mach/index/mach.idx` `StubIndex` + trigram `navigate.findInFiles` (`P4` 2.23 ms p95). |
| 2026-12-02 | `M1` completed: height-balanced B-tree Rope (`100 MiB` open `32.61 ms` p95 meeting `P5`), `.gitignore`-filtered `fsnotify` watcher, persistent `.mach/history` diff/restore, and crash-recovery journal. |
| 2026-12-02 | `M0` bootstrapped: 24 `CGO_ENABLED=0` Go packages across `L0–L7`, `xtask`, `panic_hunt`, Unix-socket `machd`, MCP stdio server, and `apps/mach_desktop` Flutter shell with 4 WCAG-verified themes. |

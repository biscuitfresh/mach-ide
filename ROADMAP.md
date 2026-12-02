# Mach roadmap

**Stage: M8 Polyglot Go ↔ Flutter Bridge & Compound Multiplexer (Alpha)** · next: **Beta Parity (`M9–M12`)**, ~520–920 agent-hours away

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** minor (`M8` completed: cross-language Go ↔ Flutter/Dart `polyglot.Graph` for Protobuf/gRPC, JSON-RPC, OpenAPI/HTTP routes & `dart:ffi` ↔ Go `//export` (`polyglot.graph`/`polyglot.navigate`), Go-to-Implementation (`Ctrl+Alt+B`) jumping directly from Dart call sites to Go handlers, live Compound Go + Flutter `runengine.Multiplexer` (`run.startCompound`/`run.logs`/`run.stopCompound`) with clickable Go/Dart stack links, and Flutter `POLYGLOT` dock + header Run/Stop controls) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha Gate), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **~98.9%** (92 / 93 catalog actions live; 83 headless Engine commands) | measured (`go run ./cmd/xtask parity`) |
| **Ready for real work** | **~71%** (67–75%, M8 Polyglot Bridge & Compound Runner) | estimated: weighted by dimension below |
| Go backend practitioner | ~76% | estimated: Rope, CSTs, StubIndex, interactive editor, supervised `gopls`, Go toolchain/subtest runner, Delve `dlv dap`, transactional refactorings, and live Compound runner live |
| Flutter app practitioner | ~74% | estimated: supervised `dart language-server`, Flutter/Dart SDK switcher, `flutter daemon` Hot Reload (`P7` 0.05 ms p95), bidirectional VM Widget Inspector, Dart DAP, Extract/Wrap Widget, and live Compound runner live |
| Polyglot Go + Flutter stack dev | ~75% | estimated: cross-language Protobuf/gRPC, JSON-RPC, OpenAPI & `dart:ffi` Go ↔ Dart navigation (`Ctrl+Alt+B`) + unified Compound Go + Flutter process & log multiplexer live (`M8`) |
| **Alpha (Self-Hosting Gate)** | **PASSED (`M6` ✅)** | all 6 core daily workflows verified end-to-end |
| Remaining to **Beta** | **~520–920 h** | estimated (`M9` through `M12`) |

**Why Alpha (`M8`).** All six Alpha Self-Hosting workflows, Mach's transactional refactoring engine (`M7`), and the cross-language Go ↔ Flutter symbol bridge & Compound process multiplexer (`M8`) are now live and verified in CI (92/93 catalog actions live, 83 headless Engine commands). Remaining work to Beta (`M9–M12`) covers Git staging + 3-way merge & PTY terminal, profilers/coverage, pure-Go `wazero` `.wasm` plug-in runtime, and signed cross-OS packaging.

## By dimension

| Dimension | % ready | Hours to Beta | Doc |
|---|---:|---:|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor, soft wrap, scroll, word editing) | 92% | 10–15 h | [architecture](docs/architecture.md#1-goals-and-principles) |
| Indexing, CST, Search Everywhere & cancellable JobPool | 90% | 10–20 h | [gaps](docs/gaps.md#g1-incremental-cst-gotreesitter-and-persistent-stubindex-core-003-core-005--done-m2) |
| Go intelligence, `gopls` & Delve debugger | 88% | 10–25 h | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger-go-002-go-003--done-m5) |
| Flutter/Dart intelligence, Hot Reload & Widget Inspector | 85% | 15–30 h | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector-flut-002-flut-003--done-m6) |
| Refactoring & `Alt+Enter` intentions | 80% | 20–40 h | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions-refactor-codecontextactions--done-m7) |
| Polyglot Go ↔ Flutter bridge & Compound runner | 85% | 15–25 h | [gaps](docs/gaps.md#g6-polyglot-go--flutter-symbol-bridge-poly-001--done-m8) |
| Docking UI, themes, keymaps, Debug, Inspector, Problems & Polyglot docks | 94% | 10–15 h | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated PTY terminal | 15% | 70–120 h | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal-vcsthreewaymerge) |
| Automation, CLI, loopback UI bridge, MCP & `.wasm` plug-ins | 70% | 40–75 h | [control-protocol](docs/control-protocol.md), [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance & stability | 90% (9/9 measured budgets met; `P7` 0.05 ms p95; `P10` 1.11 ms p95; 120 Hz `<= 8 ms` p99) | ongoing | [scorecard](docs/scorecard.md#performance) |

## Upcoming

| Rank | Milestone | Estimate |
|---|---|---:|
| 1 | **M9:** Git Staging, Inline Diff/Rollback, 3-Way Merge Resolver & Integrated PTY Terminal | 100–160 h |
| 2 | **M10:** Profilers (`pprof` flamegraphs, Dart timeline), Coverage Gutters & HTTP/DB Tools | 80–130 h |
| 3 | **M11:** Sandboxed Pure-Go `wazero` `.wasm` Plug-in Host & Agent Hub | 50–90 h |

## Progress log

| Date | Entry |
|---|---|
| 2026-12-02 | `M8` completed: cross-language Go ↔ Flutter/Dart `polyglot.Graph` for Protobuf/gRPC, JSON-RPC, OpenAPI/HTTP routes & `dart:ffi` ↔ Go `//export` (`polyglot.graph`/`polyglot.navigate`), Go-to-Implementation (`Ctrl+Alt+B`) jumping straight from Dart call sites to Go server handlers, live Compound Go + Flutter `runengine.Multiplexer` (`run.startCompound`/`run.logs`/`run.stopCompound`) with clickable Go/Dart stack links, and Flutter `POLYGLOT` dock + header Run/Stop controls (92/93 catalog actions live = 98.9%, 83 headless Engine commands). |
| 2026-12-02 | `M7` completed: transactional multi-file AST/token Rename (`refactor.rename`), Extract Function (`refactor.extractFunction`), Extract Flutter Widget (`refactor.extractFlutterWidget`) & Wrap with Padding/Column/Builder/Center, Go Implement Interface (`refactor.goImplementInterface`), Go JSON struct tags & `Alt+Enter` Context Actions (`code.contextActions`), all reverting cleanly in a single `Ctrl+Z` `ops.Transaction` step, plus `workspace.problems` & Flutter `PROBLEMS` dock + lightbulb popup (87/88 catalog actions live = 98.9%). |
| 2026-12-02 | `M6` completed (**Alpha Self-Hosting Gate PASSED**): supervised `dart language-server`, Flutter/Dart SDK switcher, supervised `flutter daemon` device matrix + `<50 ms` Stateful Hot Reload (`P7` 0.05 ms p95), bidirectional Dart VM Service Widget Inspector, Dart DAP, plus i3 GTK tiling fix, wheel/trackpad/scrollbar scrolling, and `Ctrl+Backspace`/`Ctrl+Delete`/`Ctrl+D`/`Ctrl+/`/`Ctrl+A/C/X/V` power editing. |
| 2026-12-02 | `M5` completed: supervised `gopls` synced to unsaved VFS snapshots + honest `go/ast` fallback, Go toolchain switcher, real `go test -v -json` `t.Run` subtest runner, edit-rebasing conditional breakpoints, and supervised Delve `dlv dap` goroutine/locals/watch debugger. |
| 2026-12-02 | `M4` completed: authenticated `127.0.0.1` loopback UI control bridge (`ui.screenshot`, `ui.accessibilityTree`, `ui.key`, `ui.click`) verified across 4 themes × 3 DPI scales, customizable Keymap Editor (`.mach/keymap.json`), and cancellable `JobPool` (`P10` 1.11 ms p95). |
| 2026-12-02 | `M3` completed: interactive hardware-key & desktop IME `TextInputClient` editing on `CodeCanvasRenderBox`, multi-cursor, rectangular selection, CST folding, soft wrap, and persistent split/detachable docks (`.mach/layout.json`), `<= 8 ms` p99 on `50k`-line buffers. |
| 2026-12-02 | `M2` completed: pure-Go `gotreesitter v0.59.0` incremental CSTs (8 languages, `P6` 1.52 ms p95), `Extend`/`Shrink Selection`, and persistent CRC32 `.mach/index/mach.idx` `StubIndex` + trigram `navigate.findInFiles` (`P4` 2.23 ms p95). |
| 2026-12-02 | `M1` completed: height-balanced B-tree Rope (`100 MiB` open `32.61 ms` p95 meeting `P5`), `.gitignore`-filtered `fsnotify` watcher, persistent `.mach/history` diff/restore, and crash-recovery journal. |
| 2026-12-02 | `M0` bootstrapped: 24 `CGO_ENABLED=0` Go packages across `L0–L7`, `xtask`, `panic_hunt`, Unix-socket `machd`, MCP stdio server, and `apps/mach_desktop` Flutter shell with 4 WCAG-verified themes. |

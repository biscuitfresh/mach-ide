# Mach roadmap

**Stage: M6 Alpha (Self-Hosting Gate passed!)** · next: **Beta Parity (`M7–M12`)**, ~700–1,200 agent-hours away

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** major (`M6` completed — **Alpha Self-Hosting Gate PASSED**: supervised `dart language-server` VFS sync + diagnostics/navigation, Flutter/Dart SDK discovery & switcher, supervised `flutter daemon` device matrix + `<50 ms` Stateful Hot Reload on `.dart` save (`P7` 0.05 ms p95), bidirectional Dart VM Service Widget Tree ↔ Source inspector, and supervised Dart DAP (`dart debug_adapter`)) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha Gate), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **~92.0%** (69 / 75 catalog actions live; 60 headless Engine commands) | measured (`go run ./cmd/xtask parity`) |
| **Ready for real work** | **~58%** (54–62%, M6 Alpha Self-Hosting) | estimated: weighted by dimension below |
| Go backend practitioner | ~64% | estimated: Rope, CSTs, StubIndex, interactive multi-cursor editor, supervised `gopls` + `go/ast` navigation, Go toolchain switcher, real `go test -json` subtest runner & Delve `dlv dap` goroutine/locals debugger live; multi-file refactorings next (`M7`) |
| Flutter app practitioner | ~60% | estimated: supervised `dart language-server` + `dart/scan`, Flutter/Dart SDK switcher, `flutter daemon` device matrix + Stateful Hot Reload on save (`P7` 0.05 ms p95), bidirectional Dart VM Service Widget Inspector & Dart DAP live; Flutter widget extract/wrap refactorings next (`M7`) |
| Polyglot Go + Flutter stack dev | ~55% | estimated: both Go and Flutter halves + compound run configs self-hosting live; cross-language Protobuf/gRPC/FFI graph pending (`M8`) |
| **Alpha (Self-Hosting Gate)** | **PASSED (`M6` ✅)** | all 6 core daily workflows verified end-to-end |
| Remaining to **Beta** | **~700–1,200 h** | estimated (`M7` through `M12`) |

**Why Alpha (`M6`).** All six Alpha Self-Hosting Gate workflows (`M0–M6`) now work end-to-end and are verified in CI: balanced B-tree `Rope`, 8-language `gotreesitter` incremental CSTs, persistent `.mach/index/mach.idx` + trigram grep, 120 Hz interactive `CodeCanvasRenderBox` (IME, multi-cursor, folding, soft wrap, split/detachable docks, keymap editor, loopback screenshot/a11y bridge), supervised `gopls` + real `go test -json` + Delve `dlv dap`, and supervised `dart language-server` + `flutter daemon` Stateful Hot Reload + bidirectional Dart VM Service Widget Inspector + Dart DAP. Remaining work to Beta (`M7–M12`) covers transactional multi-file refactorings, cross-language Go ↔ Flutter symbol bridges, Git 3-way merge & PTY terminal, profilers, `wazero` `.wasm` plug-ins, and signed cross-OS installers.

## By dimension

| Dimension | % ready | Hours to Beta | Doc |
|---|---:|---:|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor, soft wrap) | 85% | 15–25 h | [architecture](docs/architecture.md#1-goals-and-principles) |
| Indexing, CST, Search Everywhere & cancellable JobPool | 90% | 10–20 h | [gaps](docs/gaps.md#g1-incremental-cst-gotreesitter-and-persistent-stubindex-core-003-core-005--done-m2) |
| Go intelligence, `gopls` & Delve debugger | 85% | 15–30 h | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger-go-002-go-003--done-m5) |
| Flutter/Dart intelligence, Hot Reload & Widget Inspector | 82% | 20–35 h | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector-flut-002-flut-003--done-m6) |
| Refactoring & `Alt+Enter` intentions | 5% | 90–150 h | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions-refactor-codecontextactions) |
| Polyglot Go ↔ Flutter bridge | 5% | 60–100 h | [gaps](docs/gaps.md#g6-polyglot-go--flutter-symbol-bridge-poly-001) |
| Docking UI, themes, keymaps, Debug & Inspector docks | 90% | 15–25 h | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated PTY terminal | 15% | 70–120 h | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal-vcsthreewaymerge) |
| Automation, CLI, loopback UI bridge, MCP & `.wasm` plug-ins | 70% | 40–75 h | [control-protocol](docs/control-protocol.md), [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance & stability | 90% (9/9 measured M6 budgets met; `P7` 0.05 ms p95; `P10` 1.11 ms p95; 120 Hz `<= 8 ms` p99) | ongoing | [scorecard](docs/scorecard.md#performance) |

## Upcoming

| Rank | Milestone | Estimate |
|---|---|---:|
| 1 | **M7:** Transactional Refactorings (Rename, Extract Function/Widget, Implement Go Interface) & `Alt+Enter` Intentions | 90–150 h |
| 2 | **M8:** Polyglot Go ↔ Flutter Symbol Bridge (Protobuf/gRPC, OpenAPI, Dart FFI) & Compound Process Multiplexer | 80–130 h |
| 3 | **M9:** Git Staging, Inline Diff/Rollback, 3-Way Merge Resolver & Integrated PTY Terminal | 100–160 h |

## Progress log

| Date | Entry |
|---|---|
| 2026-12-02 | `M6` completed (**Alpha Self-Hosting Gate PASSED**): supervised `dart language-server` (`engine/lsp`) synced to unsaved `.dart` VFS buffers with `publishDiagnostics` + honest `dart/scan` fallback, Flutter/Dart SDK discovery & switcher (`flutter.sdks`/`flutter.setSDK`), supervised `flutter daemon` JSON-array protocol (`engine/langflutter`: `flutter.startDaemon`/`flutter.stopDaemon`/`flutter.devices`/`flutter.hotReload`, plus live `doc.save` Stateful Hot Reload with `P7` 0.05 ms p95 <= 50 ms), loopback Dart VM Service bidirectional Widget Tree ↔ Source inspector (`flutter.widgetTree`/`flutter.selectWidget`), supervised Dart DAP (`debug.startDart`), and interactive live Flutter Widget Inspector dock in `apps/mach_desktop`. |
| 2026-12-02 | `M5` completed: supervised `Content-Length` JSON-RPC 2.0 `gopls` client (`engine/lsp`) synced to unsaved VFS snapshots with live `publishDiagnostics` + honest `go/ast` fallback (`navigate.goToDeclaration`/`navigate.goToImplementation`), Go toolchain discovery/switcher (`go.toolchains`/`go.setToolchain`), real `go test -v -json` `t.Run` subtest runner (`go.runTarget`), edit-rebasing conditional breakpoints (`debug.setBreakpoint`/`debug.listBreakpoints`), supervised Delve `dlv dap` client (`engine/dap`: goroutines, stack frames, locals, watches, step/resume via `debug.startDelve`/`debug.inspect`/`debug.step`), and Flutter gutter breakpoint/run icons + `DEBUG (DELVE)` dock. |
| 2026-12-02 | `M4` completed: authenticated `127.0.0.1` loopback UI control bridge (`ui.ping`, `ui.screenshot`, `ui.accessibilityTree`, `ui.key`, `ui.click`, `ui.setTheme`) verified across all 4 themes × 3 DPI scales (`1x`/`1.5x`/`2x` = 12 combinations), customizable IntelliJ/VS Code/macOS Keymap Editor with conflict detection (`keymap.get`/`keymap.setPreset`/`keymap.setBinding`, persisted in `.mach/keymap.json`), and bounded background `JobPool` with cooperative `CancelToken` (`jobs.list`/`jobs.startIndex`/`jobs.cancel`, `P10` 1.11 ms p95 <= 50 ms). |
| 2026-12-02 | `M3` completed: interactive hardware-key & desktop IME `TextInputClient` editing on `CodeCanvasRenderBox` (zero `TextField`, zero focus traps), multi-cursor (`editor.addCursor`/`editor.typeText`/`editor.backspace`/`editor.moveCursor`), rectangular selection (`editor.rectangularSelect`), CST code folding (`editor.toggleFold`), UTF-8-safe soft wrap (`SoftWrapColumn`), resizable/splittable/detachable docks persisted in `.mach/layout.json` (`workspace.getDockLayout`/`workspace.setDockLayout`), LRU paragraph cache holding `<= 8 ms` p99 on `50,000`-line buffers (`P2` 0.30 ms p95), and WCAG `>= 4.5:1` verified on `selectionBg` & `foldBadgeBg` across all 4 themes. |
| 2026-12-02 | `M2` completed: pure-Go `gotreesitter v0.59.0` incremental CSTs in pointer-free `noscan` `[]Node` arenas for 8 languages (`Go`, `Dart`, `YAML`, `JSON`, `Protobuf`, `SQL`, `Markdown`, `TOML`), CST-driven `editorview` highlighting, `edit.expandSelection`/`edit.shrinkSelection` (`P6` 1.52 ms p95), and persistent CRC32 `.mach/index/mach.idx` `StubIndex` + trigram `navigate.findInFiles` (`250k LOC` cold index in 55 ms, warm load 13.6 ms, `P4` 2.23 ms p95). |
| 2026-12-02 | `M1` completed: `engine/text` upgraded to height-balanced B-tree Rope (`100k` UTF-8/emoji edit suite + `100 MiB` open `32.61 ms` p95 meeting `P5`), `engine/vfs` added `.gitignore` filtering, `fsnotify` watcher, persistent `.mach/history` manifest + `vcs.localHistoryDiff`/`vcs.restoreHistory`, and `.mach/recovery` crash-recovery journal (`workspace.recoverUnsaved`). |
| 2026-12-02 | `M0` bootstrapped: 24 `CGO_ENABLED=0` Go packages across `L0–L7`, `xtask` (`layers`, `parity`, `scorecard`, `ci`), `panic_hunt` command sweep, Unix-socket `machd` + MCP stdio server with `AuthorizedWorkspace`, and `apps/mach_desktop` Flutter shell with `CodeCanvasRenderBox` and 4 WCAG-verified themes. |

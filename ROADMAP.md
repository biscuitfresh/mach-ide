# Mach roadmap

**Stage: M5 deep Go intelligence & Delve DAP (pre-alpha)** · next: **Alpha Self-Hosting Gate (`M6`)**, ~120–190 agent-hours away

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** minor (`M5` completed: supervised `gopls` Content-Length LSP client synced to unsaved VFS snapshots with honest `go/ast` declaration/implementation fallback, Go toolchain discovery/switcher, real `go test -v -json` `t.Run` subtest runner, edit-rebasing conditional breakpoints, and supervised Delve `dlv dap` goroutine/locals/watch/step debugger + Flutter Debug dock) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha Gate), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **~90.9%** (60 / 66 catalog actions live; 51 headless Engine commands) | measured (`go run ./cmd/xtask parity`) |
| **Ready for real work** | **~46%** (42–50%, M5 Go intelligence & Delve DAP) | estimated: weighted by dimension below |
| Go backend practitioner | ~62% | estimated: Rope, CSTs, StubIndex, interactive multi-cursor editor, supervised `gopls` + `go/ast` navigation, Go toolchain switcher, real `go test -json` subtest runner & Delve `dlv dap` goroutine/locals debugger live; multi-file refactorings pending (`M7`) |
| Flutter app practitioner | ~20% | estimated: interactive `CodeCanvas`, loopback bridge, `pubspec.yaml` discovery, widget stubs, detachable Inspector dock live; `dart language-server`, `flutter daemon` & VM Service next (`M6`) |
| Polyglot Go + Flutter stack dev | ~36% | estimated: Go half of full-stack workflow + compound run configs live; Flutter daemon (`M6`) & cross-language gRPC/FFI graph (`M8`) pending |
| Remaining to **Alpha (Self-Hosting)** | **~120–190 h** | estimated (`M6` only!) |
| Remaining to **Beta** | **~830–1,400 h** | estimated (`M6` through `M12`) |

**Why pre-alpha (`M5`).** Five of six milestones before the Alpha Self-Hosting Gate (`M0–M5`) are now complete and verified in CI: Go backend development — supervised `gopls` synced to unsaved VFS buffers, Go-to-Declaration/Implementation (`Ctrl+B` / `Ctrl+Alt+B`), Go toolchain switching, real `go test -json` `t.Run` subtest execution from the gutter, edit-rebasing conditional breakpoints (`Ctrl+F8`), and Delve `dlv dap` goroutine/locals/watch debugging — is wired end-to-end. Only **`M6`** (supervised `dart language-server`, `flutter daemon` `<50 ms` Stateful Hot Reload, and live Dart VM Service Widget Tree ↔ Source inspector) remains before **Alpha Self-Hosting**.

## By dimension

| Dimension | % ready | Hours to Alpha/Beta | Doc |
|---|---:|---:|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor, soft wrap) | 85% | 15–25 h | [architecture](docs/architecture.md#1-goals-and-principles) |
| Indexing, CST, Search Everywhere & cancellable JobPool | 90% | 10–20 h | [gaps](docs/gaps.md#g1-incremental-cst-gotreesitter-and-persistent-stubindex-core-003-core-005--done-m2) |
| Go intelligence, `gopls` & Delve debugger | 85% | 15–30 h | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger-go-002-go-003--done-m5) |
| Flutter/Dart intelligence, Hot Reload & Widget Inspector | 12% | 120–190 h | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector-flut-002-flut-003) |
| Refactoring & `Alt+Enter` intentions | 5% | 90–150 h | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions-refactor-codecontextactions) |
| Polyglot Go ↔ Flutter bridge | 5% | 60–100 h | [gaps](docs/gaps.md#g6-polyglot-go--flutter-symbol-bridge-poly-001) |
| Docking UI, themes, keymaps, Debug dock & accessibility | 88% | 15–25 h | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated PTY terminal | 15% | 70–120 h | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal-vcsthreewaymerge) |
| Automation, CLI, loopback UI bridge, MCP & `.wasm` plug-ins | 68% | 40–75 h | [control-protocol](docs/control-protocol.md), [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance & stability | 82% (8/8 measured M5 budgets met; `P10` 1.11 ms p95; 120 Hz `50k`-line `<= 8 ms` p99) | ongoing | [scorecard](docs/scorecard.md#performance) |

## Upcoming

| Rank | Milestone | Estimate |
|---|---|---:|
| 1 | **M6:** Supervised Dart Analysis Server + `flutter daemon` Hot Reload + live VM Service Widget Inspector (**Alpha Self-Hosting Gate**) | 120–190 h |
| 2 | **M7:** Transactional Refactorings (Rename, Extract Function/Widget, Implement Go Interface) & `Alt+Enter` Intentions | 90–150 h |
| 3 | **M8:** Polyglot Go ↔ Flutter Symbol Bridge (Protobuf/gRPC, OpenAPI, Dart FFI) & Compound Process Multiplexer | 80–130 h |

## Progress log

| Date | Entry |
|---|---|
| 2026-12-02 | `M5` completed: supervised `Content-Length` JSON-RPC 2.0 `gopls` client (`engine/lsp`) synced to unsaved VFS snapshots with live `publishDiagnostics` + honest `go/ast` fallback (`navigate.goToDeclaration`/`navigate.goToImplementation`), Go toolchain discovery/switcher (`go.toolchains`/`go.setToolchain`), real `go test -v -json` `t.Run` subtest runner (`go.runTarget`), edit-rebasing conditional breakpoints (`debug.setBreakpoint`/`debug.listBreakpoints`), supervised Delve `dlv dap` client (`engine/dap`: goroutines, stack frames, locals, watches, step/resume via `debug.startDelve`/`debug.inspect`/`debug.step`), and Flutter gutter breakpoint/run icons + `DEBUG (DELVE)` dock. |
| 2026-12-02 | `M4` completed: authenticated `127.0.0.1` loopback UI control bridge (`ui.ping`, `ui.screenshot`, `ui.accessibilityTree`, `ui.key`, `ui.click`, `ui.setTheme`) verified across all 4 themes × 3 DPI scales (`1x`/`1.5x`/`2x` = 12 combinations), customizable IntelliJ/VS Code/macOS Keymap Editor with conflict detection (`keymap.get`/`keymap.setPreset`/`keymap.setBinding`, persisted in `.mach/keymap.json`), and bounded background `JobPool` with cooperative `CancelToken` (`jobs.list`/`jobs.startIndex`/`jobs.cancel`, `P10` 1.11 ms p95 <= 50 ms). |
| 2026-12-02 | `M3` completed: interactive hardware-key & desktop IME `TextInputClient` editing on `CodeCanvasRenderBox` (zero `TextField`, zero focus traps), multi-cursor (`editor.addCursor`/`editor.typeText`/`editor.backspace`/`editor.moveCursor`), rectangular selection (`editor.rectangularSelect`), CST code folding (`editor.toggleFold`), UTF-8-safe soft wrap (`SoftWrapColumn`), resizable/splittable/detachable docks persisted in `.mach/layout.json` (`workspace.getDockLayout`/`workspace.setDockLayout`), LRU paragraph cache holding `<= 8 ms` p99 on `50,000`-line buffers (`P2` 0.30 ms p95), and WCAG `>= 4.5:1` verified on `selectionBg` & `foldBadgeBg` across all 4 themes. |
| 2026-12-02 | `M2` completed: pure-Go `gotreesitter v0.59.0` incremental CSTs in pointer-free `noscan` `[]Node` arenas for 8 languages (`Go`, `Dart`, `YAML`, `JSON`, `Protobuf`, `SQL`, `Markdown`, `TOML`), CST-driven `editorview` highlighting, `edit.expandSelection`/`edit.shrinkSelection` (`P6` 1.52 ms p95), and persistent CRC32 `.mach/index/mach.idx` `StubIndex` + trigram `navigate.findInFiles` (`250k LOC` cold index in 55 ms, warm load 13.6 ms, `P4` 2.23 ms p95). |
| 2026-12-02 | `M1` completed: `engine/text` upgraded to height-balanced B-tree Rope (`100k` UTF-8/emoji edit suite + `100 MiB` open `32.61 ms` p95 meeting `P5`), `engine/vfs` added `.gitignore` filtering, `fsnotify` watcher, persistent `.mach/history` manifest + `vcs.localHistoryDiff`/`vcs.restoreHistory`, and `.mach/recovery` crash-recovery journal (`workspace.recoverUnsaved`). |
| 2026-12-02 | `M0` bootstrapped: 24 `CGO_ENABLED=0` Go packages across `L0–L7`, `xtask` (`layers`, `parity`, `scorecard`, `ci`), `panic_hunt` command sweep, Unix-socket `machd` + MCP stdio server with `AuthorizedWorkspace`, and `apps/mach_desktop` Flutter shell with `CodeCanvasRenderBox` and 4 WCAG-verified themes. |

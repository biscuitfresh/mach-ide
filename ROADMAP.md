# Mach roadmap

**Stage: M3 interactive 120 Hz editor & docking (pre-alpha)** · next: **Alpha Self-Hosting Gate (`M6`)**, ~250–410 agent-hours away

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** minor (`M3` completed: hardware-key + IME `TextInputClient` editing on `CodeCanvasRenderBox`, multi-cursor, rectangular selection, CST code folding, soft wrap (`SoftWrapColumn`), resizable/split/detachable tool-window docks persisted in `.mach/layout.json`, `50k`-line paint verified `<= 8 ms` p99, `P2` 0.30 ms p95, zero focus traps) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha Gate), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **~82.4%** (42 / 51 catalog actions live; 34 headless Engine commands) | measured (`go run ./cmd/xtask parity`) |
| **Ready for real work** | **~28%** (24–32%, M3 interactive editor & docking) | estimated: weighted by dimension below |
| Go backend practitioner | ~18% | estimated: interactive multi-cursor editor, Rope, VFS, CSTs, StubIndex, `go.mod` & `go/ast` test/subtest discovery live; `gopls` & Delve pending (`M5`) |
| Flutter app practitioner | ~16% | estimated: interactive `CodeCanvas`, `pubspec.yaml` discovery, widget stubs, detachable Inspector dock live; `flutter daemon` & VM Service pending (`M6`) |
| Polyglot Go + Flutter stack dev | ~17% | estimated: compound Go + Flutter run config synthesis & split editor live; cross-language gRPC/FFI graph pending (`M8`) |
| Remaining to **Alpha (Self-Hosting)** | **~250–410 h** | estimated (`M4` through `M6`) |
| Remaining to **Beta** | **~1,000–1,650 h** | estimated (`M7` through `M12`) |

**Why pre-alpha (`M3`).** The `L0–L7` architecture, height-balanced `Rope` (`100 MiB` open in `32.61 ms` p95), pure-Go `gotreesitter` incremental CSTs for 8 languages (`1.52 ms` p95), syntactic `Extend`/`Shrink Selection`, persistent `.mach/index/mach.idx` + trigram grep (`250k LOC` cold index in `55 ms`, warm load `13.6 ms`), interactive 120 Hz Flutter `CodeCanvasRenderBox` with hardware keys + IME `TextInputClient`, multi-cursor, rectangular selection, folding, soft wrap, and persistent split/detachable tool-window docks (`.mach/layout.json`) are live and verified in CI, while `M4` loopback UI bridge, `M5` `gopls`/`dlv dap`, and `M6` live `flutter daemon` Hot Reload remain ahead of the Alpha Self-Hosting Gate.

## By dimension

| Dimension | % ready | Hours to Alpha/Beta | Doc |
|---|---:|---:|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor, soft wrap) | 85% | 15–25 h | [architecture](docs/architecture.md#1-goals-and-principles) |
| Indexing, CST & Search Everywhere | 85% | 15–30 h | [gaps](docs/gaps.md#g1-incremental-cst-gotreesitter-and-persistent-stubindex-core-003-core-005--done-m2) |
| Go intelligence, `gopls` & Delve debugger | 10% | 110–170 h | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger-go-002-go-003) |
| Flutter/Dart intelligence, Hot Reload & Widget Inspector | 12% | 120–190 h | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector-flut-002-flut-003) |
| Refactoring & `Alt+Enter` intentions | 5% | 90–150 h | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions-refactor-codecontextactions) |
| Polyglot Go ↔ Flutter bridge | 5% | 60–100 h | [gaps](docs/gaps.md#g6-polyglot-go--flutter-symbol-bridge-poly-001) |
| Docking UI, themes & accessibility | 70% | 30–55 h | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated PTY terminal | 15% | 70–120 h | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal-vcsthreewaymerge) |
| Automation, CLI, MCP & `.wasm` plug-ins | 45% | 50–90 h | [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance & stability | 75% (7/7 measured M3 budgets met; 120 Hz `50k`-line `<= 8 ms` p99 verified) | ongoing | [scorecard](docs/scorecard.md#performance) |

## Upcoming

| Rank | Milestone | Estimate |
|---|---|---:|
| 1 | **M4:** Loopback UI control bridge (`ui.screenshot`, `ui.accessibilityTree`, synthetic input), customizable IntelliJ keymaps, background `JobPool` | 35–55 h |
| 2 | **M5:** Supervised `gopls` VFS sync + integrated Delve (`dlv dap`) goroutine & subtest debugger | 110–170 h |
| 3 | **M6:** Supervised Dart Analysis Server + `flutter daemon` Hot Reload + live VM Service Widget Inspector (**Alpha Self-Hosting Gate**) | 120–190 h |

## Progress log

| Date | Entry |
|---|---|
| 2026-12-02 | `M3` completed: interactive hardware-key & desktop IME `TextInputClient` editing on `CodeCanvasRenderBox` (zero `TextField`, zero focus traps), multi-cursor (`editor.addCursor`/`editor.typeText`/`editor.backspace`/`editor.moveCursor`), rectangular selection (`editor.rectangularSelect`), CST code folding (`editor.toggleFold`), UTF-8-safe soft wrap (`SoftWrapColumn`), resizable/splittable/detachable docks persisted in `.mach/layout.json` (`workspace.getDockLayout`/`workspace.setDockLayout`), LRU paragraph cache holding `<= 8 ms` p99 on `50,000`-line buffers (`P2` 0.30 ms p95), and WCAG `>= 4.5:1` verified on `selectionBg` & `foldBadgeBg` across all 4 themes. |
| 2026-12-02 | `M2` completed: pure-Go `gotreesitter v0.59.0` incremental CSTs in pointer-free `noscan` `[]Node` arenas for 8 languages (`Go`, `Dart`, `YAML`, `JSON`, `Protobuf`, `SQL`, `Markdown`, `TOML`), CST-driven `editorview` highlighting, `edit.expandSelection`/`edit.shrinkSelection` (`P6` 1.52 ms p95), and persistent CRC32 `.mach/index/mach.idx` `StubIndex` + trigram `navigate.findInFiles` (`250k LOC` cold index in 55 ms, warm load 13.6 ms, `P4` 2.23 ms p95). |
| 2026-12-02 | `M1` completed: `engine/text` upgraded to height-balanced B-tree Rope (`100k` UTF-8/emoji edit suite + `100 MiB` open `32.61 ms` p95 meeting `P5`), `engine/vfs` added `.gitignore` filtering, `fsnotify` watcher, persistent `.mach/history` manifest + `vcs.localHistoryDiff`/`vcs.restoreHistory`, and `.mach/recovery` crash-recovery journal (`workspace.recoverUnsaved`). |
| 2026-12-02 | `M0` bootstrapped: 24 `CGO_ENABLED=0` Go packages across `L0–L7`, `xtask` (`layers`, `parity`, `scorecard`, `ci`), `panic_hunt` command sweep, Unix-socket `machd` + MCP stdio server with `AuthorizedWorkspace`, and `apps/mach_desktop` Flutter shell with `CodeCanvasRenderBox` and 4 WCAG-verified themes. |

# Mach roadmap

**Stage: M1 foundation (pre-alpha)** · next: **Alpha Self-Hosting Gate (`M6`)**, ~400–640 agent-hours away

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** minor (`M1` completed: height-balanced B-tree Rope opening 100 MiB in 32.61 ms p95, `fsnotify` + `.gitignore` watcher, persistent `.mach/history` diff/restore, and crash-recovery journal) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha Gate), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **~74.4%** (29 / 39 catalog actions live) | measured (`go run ./cmd/xtask parity`) |
| **Ready for real work** | **~11%** (8–14%, M1 foundation) | estimated: weighted by dimension below |
| Go backend practitioner | ~10% | estimated: Rope, VFS, `go.mod` discovery, `go/ast` test/subtest gutter discovery live; `gopls` & Delve pending (`M5`) |
| Flutter app practitioner | ~8% | estimated: `pubspec.yaml` discovery, widget stubs, `CodeCanvas` live; `flutter daemon` & VM Service pending (`M6`) |
| Polyglot Go + Flutter stack dev | ~9% | estimated: compound Go + Flutter run config synthesis live; cross-language gRPC/FFI graph pending (`M8`) |
| Remaining to **Alpha (Self-Hosting)** | **~450–700 h** | estimated (`M1` through `M6`) |
| Remaining to **Beta** | **~1,200–1,900 h** | estimated (`M7` through `M12`) |

**Why pre-alpha (`M1`).** The `L0–L7` architecture, height-balanced `Rope` + `Anchor` foundation (`100 MiB` open in `32.61 ms` p95), `.gitignore`-filtered `fsnotify` watcher, persistent `.mach/history` diff/restore, crash-recovery journal, in-process Go `go/ast` target discovery, Unix-socket `machd` RPC daemon, MCP server, and 120 Hz Flutter `CodeCanvasRenderBox` are live and verified in CI, but `gotreesitter` incremental CSTs (`M2`), interactive keyboard editing (`M3`), `gopls`/`dlv dap` (`M5`), and live `flutter daemon` Hot Reload (`M6`) are not yet wired.

## By dimension

| Dimension | % ready | Hours to Alpha/Beta | Doc |
|---|---:|---:|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor) | 25% | 60–100 h | [architecture](docs/architecture.md#1-goals-and-principles) |
| Indexing, CST & Search Everywhere | 15% | 70–110 h | [gaps](docs/gaps.md#g1-incremental-cst-and-persistent-stub-index) |
| Go intelligence, `gopls` & Delve debugger | 10% | 110–170 h | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger) |
| Flutter/Dart intelligence, Hot Reload & Widget Inspector | 8% | 120–190 h | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector) |
| Refactoring & `Alt+Enter` intentions | 5% | 90–150 h | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions) |
| Polyglot Go ↔ Flutter bridge | 5% | 60–100 h | [gaps](docs/gaps.md#g6-polyglot-go-flutter-symbol-bridge) |
| Docking UI, themes & accessibility | 25% | 80–140 h | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated PTY terminal | 15% | 70–120 h | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal) |
| Automation, CLI, MCP & `.wasm` plug-ins | 40% | 50–90 h | [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance & stability | 60% (6/6 measured M1 budgets met) | ongoing | [scorecard](docs/scorecard.md#performance) |

## Upcoming

| Rank | Milestone | Estimate |
|---|---|---:|
| 1 | **M2:** Pure-Go `gotreesitter` CSTs (Go, Dart, YAML, Proto, SQL), syntactic `Extend Selection`, persistent StubIndex | 70–110 h |
| 2 | **M3–M4:** Interactive multi-cursor editing, IME input client, detachable docking persistence, UI control screenshot bridge | 90–140 h |
| 3 | **M5:** Supervised `gopls` VFS sync + integrated Delve (`dlv dap`) goroutine & subtest debugger | 110–170 h |
| 4 | **M6:** Supervised Dart Analysis Server + `flutter daemon` Hot Reload + live VM Service Widget Inspector (**Alpha Self-Hosting Gate**) | 120–190 h |

## Progress log

| Date | Entry |
|---|---|
| 2026-12-02 | `M1` completed: `engine/text` upgraded to height-balanced B-tree Rope (`100k` UTF-8/emoji edit suite + `100 MiB` open `32.61 ms` p95 meeting `P5`), `engine/vfs` added `.gitignore` filtering, `fsnotify` watcher, persistent `.mach/history` manifest + `vcs.localHistoryDiff`/`vcs.restoreHistory`, and `.mach/recovery` crash-recovery journal (`workspace.recoverUnsaved`). |
| 2026-12-02 | `M0` bootstrapped: 24 `CGO_ENABLED=0` Go packages across `L0–L7`, `xtask` (`layers`, `parity`, `scorecard`, `ci`), `panic_hunt` command sweep, Unix-socket `machd` + MCP stdio server with `AuthorizedWorkspace`, and `apps/mach_desktop` Flutter shell with `CodeCanvasRenderBox` and 4 WCAG-verified themes. |

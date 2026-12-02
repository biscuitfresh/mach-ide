# Mach roadmap

**Stage: M0 skeleton (pre-alpha)** · next: **Alpha Self-Hosting Gate (`M6`)**, ~450–700 agent-hours away

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** major (`M0` workspace initialized: 24 Go packages across `L0–L7`, `mach-cli` + Unix-socket `machd` + MCP server, Flutter Desktop shell with `CodeCanvasRenderBox` and 4 contrast-verified themes, `xtask` governance suite) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha Gate), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **~64%** (23 / 36 initial catalog actions live) | measured (`go run ./cmd/xtask parity`) |
| **Ready for real work** | **~8%** (5–10%, M0 foundation) | estimated: weighted by dimension below |
| Go backend practitioner | ~10% | estimated: Rope, VFS, `go.mod` discovery, `go/ast` test/subtest gutter discovery live; `gopls` & Delve pending (`M5`) |
| Flutter app practitioner | ~8% | estimated: `pubspec.yaml` discovery, widget stubs, `CodeCanvas` live; `flutter daemon` & VM Service pending (`M6`) |
| Polyglot Go + Flutter stack dev | ~9% | estimated: compound Go + Flutter run config synthesis live; cross-language gRPC/FFI graph pending (`M8`) |
| Remaining to **Alpha (Self-Hosting)** | **~450–700 h** | estimated (`M1` through `M6`) |
| Remaining to **Beta** | **~1,200–1,900 h** | estimated (`M7` through `M12`) |

**Why pre-alpha (`M0`).** The `L0–L7` architecture, immutable `Rope` + `Anchor` foundation, atomic VFS + Local History, in-process Go `go/ast` target discovery, Unix-socket `machd` RPC daemon, MCP server, and 120 Hz Flutter `CodeCanvasRenderBox` are live and verified in CI, but interactive keyboard editing, `gotreesitter` incremental CSTs (`M2`), `gopls`/`dlv dap` (`M5`), and live `flutter daemon` Hot Reload (`M6`) are not yet wired.

## By dimension

| Dimension | % ready | Hours to Alpha/Beta | Doc |
|---|---:|---:|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor) | 15% | 80–130 h | [architecture](docs/architecture.md#5-text-vfs-and-document-model) |
| Indexing, CST & Search Everywhere | 15% | 70–110 h | [gaps](docs/gaps.md#g1-incremental-cst-and-persistent-stub-index) |
| Go intelligence, `gopls` & Delve debugger | 10% | 110–170 h | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger) |
| Flutter/Dart intelligence, Hot Reload & Widget Inspector | 8% | 120–190 h | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector) |
| Refactoring & `Alt+Enter` intentions | 5% | 90–150 h | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions) |
| Polyglot Go ↔ Flutter bridge | 5% | 60–100 h | [gaps](docs/gaps.md#g6-polyglot-go-flutter-symbol-bridge) |
| Docking UI, themes & accessibility | 25% | 80–140 h | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated PTY terminal | 5% | 80–130 h | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal) |
| Automation, CLI, MCP & `.wasm` plug-ins | 35% | 50–90 h | [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance & stability | 40% (5/5 measured M0 budgets met) | ongoing | [scorecard](docs/scorecard.md#performance) |

## Upcoming

| Rank | Milestone | Estimate |
|---|---|---:|
| 1 | **M1:** B-tree Rope tuning, fsnotify VFS watcher, persistent `.mach/history` index & crash recovery | 40–70 h |
| 2 | **M2:** Pure-Go `gotreesitter` CSTs (Go, Dart, YAML, Proto, SQL), syntactic `Extend Selection`, persistent StubIndex | 70–110 h |
| 3 | **M3–M4:** Interactive multi-cursor editing, IME input client, detachable docking persistence, UI control screenshot bridge | 90–140 h |
| 4 | **M5:** Supervised `gopls` VFS sync + integrated Delve (`dlv dap`) goroutine & subtest debugger | 110–170 h |
| 5 | **M6:** Supervised Dart Analysis Server + `flutter daemon` Hot Reload + live VM Service Widget Inspector (**Alpha Self-Hosting Gate**) | 120–190 h |

## Progress log

| Date | Entry |
|---|---|
| 2026-12-02 | `M0` bootstrapped: 24 `CGO_ENABLED=0` Go packages across `L0–L7`, `xtask` (`layers`, `parity`, `scorecard`, `ci`), `panic_hunt` command sweep, Unix-socket `machd` + MCP stdio server with `AuthorizedWorkspace`, and `apps/mach_desktop` Flutter shell with `CodeCanvasRenderBox` and 4 WCAG-verified themes. |

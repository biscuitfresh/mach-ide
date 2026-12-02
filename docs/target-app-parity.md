# Mach vs JetBrains GoLand + IntelliJ Flutter: target-app parity

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** major (initial calibration and dimension weights established at `M0`) · **Target:** JetBrains GoLand + IntelliJ IDEA (with Dart & Flutter plugins)

The authoritative answer to *"how close is Mach to replacing GoLand + IntelliJ for daily Go and Flutter engineering, and how much work remains?"*
Summary: [`ROADMAP.md`](../ROADMAP.md) · Ranked work list: [`gaps.md`](gaps.md) · Generated measurements: [`scorecard.md`](scorecard.md) and [`parity-checklist.md`](parity-checklist.md).

## Why two headline numbers?

Following PhotoCraft's parity methodology, Mach separates **Action Catalog Breadth** (*does the menu item / command ID exist?*) from **Ready for Real Work** (*could a professional Go/Flutter engineer use Mach all day without workarounds?*). Breadth rises quickly as commands wire up; readiness rises only as latency budgets, edge cases, debuggers, and refactorings mature.

## Readiness weights by dimension (`M0` baseline: ~8% weighted)

| Dimension | Weight | % Ready (`M0`) | Remaining to Beta (h) | Evidence |
|---|---:|---:|---:|---|
| Core code editor (Rope, cursors, IME, folding, diff gutters) | 15% | 15% | 120–190 | `engine/text.Rope`, `Anchor`, `editorview`, `CodeCanvasRenderBox` live; keyboard/IME input pending (`M3`) |
| Indexing, CST & Search Everywhere | 10% | 15% | 90–140 | In-memory `StubIndex` + CamelHump ranker live; `gotreesitter` & disk persistence pending (`M2`) |
| Go intelligence, `gopls` & Delve (`dlv dap`) | 20% | 10% | 180–280 | `go.mod`/`go.work` discovery & `go/ast` test/subtest/benchmark discovery live (`GO-001`); `gopls` & Delve pending (`M5`) |
| Flutter/Dart intelligence, Hot Reload & Widget Inspector | 20% | 8% | 200–320 | `pubspec.yaml` discovery & widget/test stub scanner live (`FLUT-001`); `flutter daemon` & VM Service pending (`M6`) |
| Semantic refactoring & `Alt+Enter` intentions | 10% | 5% | 140–220 | Multi-buffer `ops.Transaction` undo/redo live; AST/LSP refactoring planners pending (`M7`) |
| Polyglot Go ↔ Flutter bridge (gRPC/Proto, OpenAPI, FFI, Compound Run) | 8% | 10% | 80–130 | Compound `go+flutter` RunConfig synthesis live; cross-language symbol linker pending (`M8`) |
| VCS, 3-way merge & integrated PTY terminal | 7% | 5% | 100–160 | Content-addressed Local History (`.mach/history`) & stack-link parser live; Git & 3-way merge pending (`M9`) |
| Workspace UI, docking, themes & accessibility | 5% | 25% | 90–150 | 4 themes verified `≥ 4.5:1` contrast (`UI-001`), docking shell live; split/detach persistence pending (`M3`) |
| Automation, CLI, MCP & `.wasm` plug-ins | 5% | 35% | 60–110 | Unix-socket `machd`, `AuthorizedWorkspace`, `mach-cli mcp`, and plug-in manifest validator live (`AUTO-001`, `AUTO-002`) |
| **Total / Weighted** | **100%** | **~11% (~8% conservative)** | **~1,200–1,900 h** | |

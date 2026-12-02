# Where Mach falls short of GoLand + IntelliJ Flutter

> **Last reviewed:** 2026-12-02 · **Last updated:** 2026-12-02 · **Change:** major (initial ranked gap list `G1–G10` created at `M0`) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Every known shortfall between Mach and daily-driver parity, ranked by impact on reaching the **Alpha Self-Hosting Gate (`M6`)** and **Beta (`M12`)**. Checklist IDs (`CORE-…`, `GO-…`, `FLUT-…`, `UI-…`, `AUTO-…`) reference rows in [`scorecard.md`](scorecard.md).

## Summary

| # | Gap | Kind | Gate Impact | Estimate |
|---|---|---|---|---:|
| G1 | Incremental CST (`gotreesitter`) & persistent on-disk `StubIndex` | indexing | **done (`M2`)** | 0 h |
| G2 | Supervised `gopls` VFS sync & integrated Delve (`dlv dap`) debugger | Go | blocks alpha | 110–170 h |
| G3 | Supervised Dart Analysis, `flutter daemon` Hot Reload & VM Widget Inspector | Flutter | blocks alpha | 120–190 h |
| G4 | Interactive `CodeCanvas` input (hardware keys, multi-cursor, IME) & split docking | editor / UI | blocks alpha | 90–140 h |
| G5 | Transactional refactorings (Rename, Extract Function/Widget, Implement Interface) | refactoring | blocks beta | 140–220 h |
| G6 | Polyglot Go ↔ Flutter symbol bridge (Protobuf/gRPC, OpenAPI, Dart FFI) | polyglot | blocks beta | 80–130 h |
| G7 | Git staging, 3-way conflict merge dialog & integrated PTY terminal | VCS / tools | blocks beta | 100–160 h |
| G8 | Go `pprof` flamegraphs, Dart timeline & inline test coverage gutters | profiling | medium | 80–130 h |
| G9 | Pure-Go `wazero` WebAssembly plug-in execution host | ecosystem | medium | 50–90 h |
| G10 | Cross-OS signed packaging (`.deb`, Flatpak, AppImage, `.dmg`, MSIX) | distribution | blocks beta | 40–70 h |

---

## Detailed gaps

### G1. Incremental CST (`gotreesitter`) and persistent StubIndex (`CORE-003`, `CORE-005`) — **DONE (`M2`)**
- **Done 2026-12-02 (`M2`):** Pure-Go `gotreesitter v0.59.0` incremental CSTs (`Go`, `Dart`, `YAML`, `JSON`, `Protobuf`, `SQL`, `Markdown`, `TOML`) in pointer-free `noscan` `[]Node` arenas (`P6` 1.52 ms p95), syntactic `edit.expandSelection`/`edit.shrinkSelection`, and CRC32-verified `.mach/index/mach.idx` persistent `StubIndex` + trigram grep (`250k LOC` cold index in 55 ms, warm load 13.6 ms, `P4` 2.23 ms p95).

### G2. Supervised `gopls` and Delve debugger (`GO-002`, `GO-003`)
- **Today (`M0`):** `go/ast` discovers `main()`, `TestX`, `BenchmarkX`, and `t.Run` subtests (`GO-001`).
- **Missing:** Engine-managed `gopls` lifecycle (`engine/lsp`) mirroring unsaved `BufferSnapshot` overlays, plus `dlv dap` goroutine/frame inspection (`debug.startDelve`).

### G3. `flutter daemon` Hot Reload and VM Widget Inspector (`FLUT-002`, `FLUT-003`)
- **Today (`M0`):** `flutter.hotReload` is wired end-to-end and honestly reports `daemonAttached: false` when no session is running.
- **Missing:** Spawning `flutter daemon`, device discovery, `<50 ms` incremental VM reload on `doc.save`, and live bidirectional `WidgetInspectorNode` selection.

### G4. Interactive editor input, IME, and persistent split docking (`UI-003`)
- **Today (`M0`):** `CodeCanvasRenderBox` renders virtualized `EditorDisplaySnapshot` lines, gutter icons, and active-line highlights via `ui.ParagraphBuilder`.
- **Missing:** Pointer hit-testing to byte offsets, multi-caret keyboard editing commands, desktop IME composition (`TextInputClient`), and draggable split/floating tab groups.

### G5. Transactional refactoring and intentions (`refactor.*`, `code.contextActions`)
- **Missing:** Previewable multi-file Rename, Extract Function, Extract Flutter Widget, and Go Implement Interface backed by `ops.Transaction`.

### G6. Polyglot Go ↔ Flutter symbol bridge (`POLY-001`)
- **Missing:** Indexing `.proto` RPCs, OpenAPI operations, and `//export` C symbols so `Go to Implementation` and `Rename` cross the Dart ↔ Go boundary seamlessly.

### G7. Git, 3-way merge, and integrated PTY terminal (`vcs.threeWayMerge`)
- **Missing:** Native Git status/diff/stage commands, 3-way conflict resolution UI, and interactive PTY backing `engine/terminal`.

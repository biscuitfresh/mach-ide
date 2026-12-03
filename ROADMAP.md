# Mach roadmap

**Stage: M14 Deep Live IDE UX (`1.0` GA Track — `M0–M14` COMPLETE ✅)**

> **Last reviewed:** 2026-12-04 · **Last updated:** 2026-12-04 · **Change:** major (`M14` completed — live LSP + StubIndex inline completion popup (`code.complete`, `Ctrl+Space`), Quick Docs / Hover tooltip card (`code.hover`, `Ctrl+Q`/`F1`), live diagnostic squiggles in `EditorDisplaySnapshot` & `CodeCanvas` (backed by LSP + fast `go/parser` fallback), clickable `PROBLEMS` rows jumping straight to `path:line:col`, and interactive Breakpoint Condition editor (`Shift+Click` / right-click on gutter) -> **130/130 catalog actions = 100.0%, 121 headless commands, 0 dead settings of 11, 20/20 Flutter tests passing**) · **Target:** JetBrains GoLand + IntelliJ IDEA (Flutter/Dart)

Mach's one-page summary of readiness against daily professional Go and Flutter development workflows.
Detail: [target-app parity](docs/target-app-parity.md) (methodology & weights), [gaps](docs/gaps.md) (ranked backlog), [roadmap](docs/roadmap.md) (`M0–M12` milestones & Alpha/Beta Gates), [scorecard](docs/scorecard.md) and [parity checklist](docs/parity-checklist.md) (both generated and verified in CI), [architecture](docs/architecture.md).

## Headline numbers

| Metric | Value | Kind |
|---|---|---|
| **Action catalog breadth** | **100.0%** (130 / 130 catalog actions live; 121 headless Engine commands; 0 engine gaps) | measured (`go run ./cmd/xtask parity`) |
| **Performance budgets (`P1–P10`)** | **10 / 10 ENFORCED & PASS** (`P9` idle RSS `41 MB <= 250 MB` on 500k LOC corpus) | measured (`go run ./cmd/xtask scorecard`) |
| **Ready for real work** | **~90%** (Beta Parity Gate `>= 75%` **EXCEEDED**) | estimated: weighted by dimension below |
| Go backend practitioner | ~92% | estimated: full Go loop + `gopls` + Delve + transactional refactorings + Git 3-way merge + Terminal + `pprof`/coverage + `.http`/DB + `.wasm` plug-ins + Vim/i18n live |
| Flutter app practitioner | ~89% | estimated: full Flutter loop + `dart language-server` + Hot Reload (`P7` 0.05 ms) + VM Widget Inspector + Dart DAP + Extract/Wrap Widget + Git 3-way merge + Terminal + LCOV/Timeline + Vim/i18n live |
| Polyglot Go + Flutter stack dev | ~91% | estimated: Go ↔ Dart bridge (`Ctrl+Alt+B`), Compound runner, Git 3-way merge, Terminal, Profilers/Coverage, HTTP/DB, `.wasm` plug-ins, 10-task MCP agent hub & cross-OS packaging live |
| **Alpha (Self-Hosting Gate)** | **PASSED (`M6` ✅)** | all 6 core daily workflows verified end-to-end |
| **Beta Parity Gate (`M12`)** | **PASSED (`M12` ✅)** | `10/10` budgets pass, `35/35` scorecard items done, `0` dead settings, `0` known open bugs |

**Why Beta (`M12`).** Every milestone from `M0` through `M12` is complete and verified in CI: **119/119 catalog actions live (100.0%)**, **110 headless Engine commands**, **10/10 performance budgets enforced and passing** (including `P9` `41 MB` idle RSS on a `500k LOC` Go + Flutter corpus), **35/35 scorecard checklist items done**, **0 of 10 dead settings**, **17/17 Flutter tests passing** across 4 WCAG themes × 3 DPI scales + live global zoom (`135%` default), and `CGO_ENABLED=0` cross-OS packaging verified for Linux (`.deb` + `.tar.gz`), macOS, and Windows.

## By dimension

| Dimension | % ready | Status | Doc |
|---|---:|---|---|
| Editor core (Rope, cursors, IME, folding, multi-cursor, soft wrap, scroll, coverage, inline hints & Vim) | 96% | Beta ✅ | [architecture](docs/architecture.md#1-goals-and-principles) |
| Indexing, CST, Search Everywhere (`500k LOC` verified) & cancellable JobPool | 95% | Beta ✅ | [gaps](docs/gaps.md#g1-incremental-cst-gotreesitter-and-persistent-stubindex-core-003-core-005--done-m2) |
| Go intelligence, `gopls`, Delve, `pprof` & coverage | 93% | Beta ✅ | [gaps](docs/gaps.md#g2-supervised-gopls-and-delve-debugger-go-002-go-003--done-m5) |
| Flutter/Dart intelligence, Hot Reload, Inspector, LCOV & Timeline | 90% | Beta ✅ | [gaps](docs/gaps.md#g3-flutter-daemon-hot-reload-and-vm-widget-inspector-flut-002-flut-003--done-m6) |
| Refactoring & `Alt+Enter` intentions | 88% | Beta ✅ | [gaps](docs/gaps.md#g5-transactional-refactoring-and-intentions-refactor-codecontextactions--done-m7) |
| Polyglot Go ↔ Flutter bridge & Compound runner | 88% | Beta ✅ | [gaps](docs/gaps.md#g6-polyglot-go--flutter-symbol-bridge-poly-001--done-m8) |
| Docking UI, themes, keymaps, i18n (5 locales), Plug-ins & AI Hub, Profiler, HTTP/DB, Git & Terminal docks | 97% | Beta ✅ | [ui-design](docs/ui-design.md) |
| VCS, 3-way merge & integrated terminal | 88% | Beta ✅ | [gaps](docs/gaps.md#g7-git-3-way-merge-and-integrated-pty-terminal-vcsthreewaymerge--done-m9) |
| Profilers, coverage gutters & HTTP/DB tools | 88% | Beta ✅ | [gaps](docs/gaps.md#g8-go-pprof-flamegraphs-dart-timeline-and-coverage--done-m10) |
| Automation, CLI, loopback UI bridge, MCP & `.wasm` plug-ins | 96% | Beta ✅ | [control-protocol](docs/control-protocol.md), [mcp](docs/mcp.md), [plugins](docs/plugins.md) |
| Performance, reliability & cross-OS distribution | 96% (`10/10` budgets pass; `P9` 41 MB RSS on `500k LOC`) | Beta ✅ | [scorecard](docs/scorecard.md#performance) |

## Upcoming

All `M0–M12` Beta milestones are complete. Next phase: `1.0` GA hardening (code signing with release certificates, store publishing, and user-reported polish).

## Progress log

| Date | Entry |
|---|---|
| 2026-12-04 | `M14` completed (**130/130 catalog actions = 100.0%, 121 headless commands, 0 dead settings of 11, 20/20 Flutter tests**): live LSP + StubIndex inline completion popup (`code.complete`, `Ctrl+Space`), Quick Docs / Hover card (`code.hover`, `Ctrl+Q`/`F1`), live wavy diagnostic squiggles in `EditorDisplaySnapshot` & `CodeCanvas` (LSP + `go/parser` fallback), clickable `PROBLEMS` jump-to-location rows, interactive Breakpoint Condition dialog (`Shift+Click`/right-click gutter), plus Linux trackpad two-finger scroll isolation fix (`ca0a4ec`). |
| 2026-12-03 | `M13` completed (**128/128 catalog actions = 100.0%, 119 headless commands, 0 dead settings of 11, 18/18 Flutter tests**): multi-open reorderable editor tabs (`doc.list`/`doc.close`, `Ctrl+Tab`/`Ctrl+F4`), `.gitignore`-filtered recursive collapsible Project file tree with workspace-contained create/rename/delete (`workspace.listTree`/`createFile`/`renameFile`/`deleteFile`), inline Find/Replace bar (`Ctrl+F`/`Ctrl+H`, `editor.findInDoc`/`editor.replaceInDoc` with single-step undo, case/whole-word/regex), `Shift+Click` selection extend, and persisted `Preferences.UIZoom` (`prefs.setZoom` -> `.mach/prefs.json`). |
| 2026-12-03 | `M12` completed (**Beta Parity Gate PASSED — ALL `M0–M12` MILESTONES DONE**): `500k LOC` Go + Flutter corpus verified (`P9` `41 MB` idle RSS `<= 250 MB`, `10/10` budgets enforced & passing), optional `L4` Vim modal layer (`editor.vimToggle`/`editor.vimKey`), 5-locale `i18n` catalog (`en`, `es`, `de`, `ja`, `zh-Hans` via `i18n.getCatalog` + `MachL10n`), and cross-OS `CGO_ENABLED=0` packaging (`xtask crossbuild`, `scripts/package.sh` producing Linux `.deb`/`.tar.gz`, macOS & Windows archives + `SHA256SUMS.txt`). |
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

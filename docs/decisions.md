# Implementation decisions

Append-only Architectural Decision Records (ADRs) capturing why Mach chose specific designs and why alternatives were rejected.

## 2026-12-02: ADR-0001 — Go Engine (`L0–L5`) + Flutter Desktop UI (`L6`)

**Context:** Mach targets Go and Flutter developers with an IntelliJ-class semantic architecture inspired by PhotoCraft's layered engine design. We evaluated Pure Rust (`gpui`/`egui`), Hybrid Rust + Flutter (`flutter_rust_bridge`), and Hybrid Go + Flutter.

**Decision:** Write the headless IDE Engine, CLI, `xtask` verifier, and MCP server (`L0–L7`) in **Go (`CGO_ENABLED=0`)**, and write the desktop workspace shell and 120 Hz custom code canvas (`L6/L7`) in **Flutter Desktop**.

**Why:**
1. **100% Self-Hosting Dogfooding:** Because Mach *is* a polyglot Go + Flutter repository, developing Mach inside Mach starting at `M6` tests every flagship workflow (multi-module workspace discovery, Go subtests & Delve debugging, Flutter Hot Reload, Widget Inspector, and compound Go+Flutter run configurations) on real production code every day.
2. **In-Process Go Toolchain Packages:** Go's standard `go/parser`, `go/ast`, and `go/types` run natively inside `engine/langgo` with zero external process warm-up, giving instant subtest/benchmark gutter discovery and AST intentions.
3. **UI Velocity on Impeller:** Building complex virtualized trees, split docks, diff viewers, and inspector panels in Flutter is dramatically faster than building custom immediate-mode GUI widgets from scratch, while PhotoCraft's UI-Swap Seam keeps semantic state 100% out of UI widgets.

## 2026-12-02: ADR-0002 — Separate local daemon (`machd`) over Unix socket / Named Pipe RPC

**Context:** Flutter Desktop can talk to the Go Engine either in-process via C-shared FFI (`go build -buildmode=c-shared`) or out-of-process over a local Unix domain socket / Named Pipe (`mach-cli serve`).

**Decision:** Use a separate local Engine Daemon (`machd` via `mach-cli serve`) over a `0600` Unix domain socket (with constant-time bearer token auth and bounded JSON-RPC 2.0 frames), keeping CGo disabled (`CGO_ENABLED=0`).

**Why:**
- C-shared Go FFI requires `CGO_ENABLED=1`, complicates cross-OS builds, and tears down open workspaces, warm `gopls`/`flutter daemon` child processes, and in-memory indexes whenever the UI restarts or hot-reloads during development.
- With a Unix-socket daemon, **you can Stateful Hot Reload Mach's own Flutter UI while `machd` keeps your open workspace and sessions alive** — and SSH port/socket forwarding unlocks JetBrains Gateway-style Remote Development without changing a single UI widget.

## 2026-12-02: ADR-0003 — `CGO_ENABLED=0` and flat slice arenas for CSTs

**Context:** Go is garbage-collected. Deep pointer-linked ASTs/CSTs across hundreds of thousands of lines of code cause GC mark-phase stalls, and CGo bindings to C Tree-sitter slow compilation and cross-OS packaging.

**Decision:** Enforce `CGO_ENABLED=0` in `xtask layers`, represent syntax trees (`engine/syntax.Tree`) as contiguous `[]Node` value slices indexed by `NodeID uint32` (zero heap pointers inside `Node`), and adopt pure-Go `gotreesitter` (`M2`) and pure-Go `wazero` (`M11`).

**Why:** A `[]Node` slice containing no pointers is treated as a `noscan` allocation by the Go garbage collector, reducing GC scan cost on syntax arenas to `O(1)` regardless of tree size.

## 2026-12-02: ADR-0004 — Virtualized `LeafRenderObjectWidget` (`CodeCanvas`) instead of `TextField`

**Context:** Flutter's built-in `TextField` / `EditableText` builds a full text layout and editing model for the entire string, dropping frames and consuming megabytes on multi-thousand-line source files.

**Decision:** Prohibit `TextField` for source editing (`test/widget_test.dart` asserts `find.byType(TextField)` is empty on the editor shell). Implement `CodeCanvas` as a `LeafRenderObjectWidget` backed by `CodeCanvasRenderBox` + `ui.ParagraphBuilder`, consuming only virtualized 40–80 line `EditorDisplaySnapshot` windows produced by `engine/editorview`.

## 2026-12-02: ADR-0005 — Dual-tier language intelligence

**Context:** Writing custom Go and Dart typecheckers from scratch takes years, while relying solely on raw LSP (VS Code's model) leaves the editor blind during server startup and incapable of cross-language Go ↔ Dart navigation.

**Decision:** Combine **Tier 1 (In-Engine CST + Persistent Stub Index)** for `<5 ms` Search Everywhere, structural selection, gutter run markers, and cross-language Protobuf/OpenAPI/FFI edges with **Tier 2 (Engine-Supervised `gopls` & `dart language-server`)** synchronized against engine VFS snapshots. The UI talks only to `session.CommandRegistry`, never to LSP.

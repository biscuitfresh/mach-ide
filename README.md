<p align="center">
  <img src="assets/readme-banner.png" alt="Mach IDE v1.3.0" width="760" />
</p>

<p align="center">
  <strong>An IntelliJ-class IDE built for Go, Flutter, and Java — powered by a pure-Go headless IDE Engine and a 120 Hz Flutter Impeller desktop shell.</strong>
</p>

<p align="center">
  <code>100% CGO_ENABLED=0 Go Engine</code> · <code>Flutter Desktop (Linux · macOS · Windows)</code> · <code>MIT OR Apache-2.0</code> · <code>v1.3.0</code>
</p>

---

## Why Mach?

Most modern editors copy VS Code: a text-buffer shell forwarding JSON-RPC to isolated language servers that know nothing about your project structure, run targets, or cross-language contracts.

**Mach** follows the opposite philosophy — combining **JetBrains GoLand / IntelliJ** project semantics with **[PhotoCraft](https://github.com/storytold/photocraft)**'s strict engine-first, command-driven architecture:

| Pillar | How Mach Works |
|---|---|
| **Project Semantic Engine** | Multi-language `Workspace -> Module -> Facet` discovery (`go.work`/`go.mod`, `pubspec.yaml`, `build.gradle(.kts)`, `pom.xml`, `.proto`), immutable chunked `Rope` buffers, edit-rebasing `Anchor`s, content-addressed Local History, and a CamelHump `StubIndex`. |
| **Go, Flutter & Java First** | In-process Go `go/ast` test/subtest/benchmark discovery (`t.Run`) + supervised `gopls` & Delve; `flutter daemon` Stateful Hot Reload + Dart VM Service Widget Inspector; full Java CST parsing, supervised `jdtls`, Gradle & Maven projects, Organize Imports (`Ctrl+Alt+O`), Java formatter, `Alt+Enter` quick fixes, and Java refactorings (multi-file Rename, Extract Method/Variable, Generate Getters/Setters/Constructor/`toString()`). |
| **Cross-Workspace Refactoring & File Ops** | Moving, renaming, or copying files/classes/folders automatically updates Java `package` declarations, class/constructor names, imports, sibling imports, `pom.xml`, `build.gradle(.kts)`, Dart imports, and Go package imports across both open buffers and closed files on disk. |
| **Context-Aware Right Dock** | Automatically adapts to the code you're editing — **Gradle / Maven** tasks & dependencies for Java, **Structure & Go Tools** for Go, **Flutter Widget Inspector** (shown only for Dart/Flutter), and a live cursor-synced **Structure** outline across Go, Java, Dart, and Markdown. |
| **SDKs, Build Tools & LSP Manager** | Dedicated **Settings → SDKs & Build Tools** panel for `JAVA_HOME`, Gradle, Maven, Go, Flutter, plus one-click managed installs for **Gradle 8.12.1**, **Eclipse Temurin JDK 21**, **Maven 3.9.9**, **`jdtls`** (Java LSP), **`gopls`** (Go LSP), and **`dlv`** (Delve) into `~/.mach/tools`. |
| **Real Multi-Tab PTY Terminal (Linux · macOS · Windows)** | Pure-Go OS PTY (`CGO_ENABLED=0`) — Unix PTYs on Linux/macOS and native **Windows ConPTY** (`CreatePseudoConsole`) on Windows — paired with an `xterm` VT100/256-color/truecolor emulator supporting multiple independent tabs (`+` / `Ctrl+Shift+T`), interactive TUIs (`claude`, `vim`, `htop`, `fzf`, `lazygit`), bracketed paste, resizing, and clickable Go/Dart/Java stack links. |
| **120 Hz Custom Canvas & Intelligence** | Zero Electron, zero webviews, and zero Flutter `TextField` lag: `CodeCanvas` is a virtualized `LeafRenderObjectWidget` / `RenderBox` painting `EditorDisplaySnapshot` slices directly through `ui.ParagraphBuilder` with JetBrains Mono, **independent split editor panes**, **LSP Inlay Hints**, **Live Templates** (`iferr`, `psvm`, `sout`, `fori`, `stless`, `stful`), **`Ctrl+Click` Go-to-Definition**, and 4 WCAG-verified themes. |
| **Built for Humans & Agents** | Every IDE operation is a registered `CommandId` in `session.CommandRegistry`. The desktop UI, `mach-cli`, the Unix-socket daemon (`machd`), and the built-in **MCP server** (`mach-cli mcp`) invoke the exact same commands. |

---

## Highlights in v1.3.0

- **Interactive Debugger Tool Window & Java DAP:** 3-pane docked Debugger (`Call Stack / Threads`, `Variables` tree, `Watches` + `Evaluate Expression`), inline active execution-line highlight and live variable values inside `CodeCanvas`, plus Java JDWP/DAP launch support (`debug.startJava`) alongside Delve (Go) and Dart/Flutter.
- **Live Git Gutter Bars & Inline Hunk Popover:** Line-level Added / Modified / Deleted bars in the `CodeCanvas` gutter with click-to-inspect inline hunk diff popovers supporting one-click **Stage Hunk**, **Revert Hunk**, and **Copy Old Lines**.
- **Navigation History, Recent Files (`Ctrl+E`) & Bookmarks (`F11`):** IntelliJ-style Back/Forward cursor trail, fuzzy **Recent Files** switcher, and persistent **Bookmarks** (`F11` toggle, `Shift+F11` popup) with gutter icons.
- **Editor Canvas Intelligence:** Live **Parameter Info / Signature Help** popup (`textDocument/signatureHelp`) with active-parameter bolding, **Sticky Scope Headers** pinned at the top of scrolled functions/classes, **active-block indent guide** highlight, an **Error & Change Overview Scrollbar** with click-to-jump markers, interactive **Quick-Fix Lightbulb (`Alt+Enter`)**, and **Multi-Cursor `Alt+J`** (*Select Next Occurrence*).
- **Workspace Tools & Polish:**
  - **Editor Tab Power-Ups:** Tab pinning (left-pinned, protected from bulk close), drag-to-reorder, and an expanded right-click context menu (*Close Others / Unmodified / All*, *Copy Path*, *Reveal in Project Tree*, *Split Right*).
  - **Terminal Find-in-Buffer & Split Terminal:** Inline search across PTY scrollback & pipe buffers with match navigation, plus side-by-side **Split Terminal**.
  - **Live Markdown Split Preview:** Pure-Flutter GFM Markdown preview pane toggled from the breadcrumb bar, updating live on unsaved buffer edits.
  - **Visual HTTP / DB & Profiler Panels:** Mode-switched HTTP response viewer & DB table/column schema browser, plus clickable Go `pprof` flame bars and 120 Hz Dart jank timeline.
  - **Optional Startup Update Notifier:** Non-blocking GitHub release check governed by **Settings → Check for Mach IDE Updates on Startup**, showing a clickable status bar pill when a newer release is available.

---

## Changelog

### v1.3.0 — 9 December 2026

#### Debug tool window & Java debugging ([#19](https://github.com/biscuitfresh/mach-ide/pull/19))
Interactive Debug tool window with Go, Flutter and Java launchers, stepping controls, Threads & Call Stack, an expandable Variables tree, and Watches with expression evaluation. Java debugging is supported through JDWP/DAP alongside Delve (Go) and Dart/Flutter.

![Debug tool window with Go, Flutter and Java launchers, Threads & Call Stack, Variables and Watches](docs/images/changelog/debug-window.png)

#### Live Git gutter bars & hunk popover ([#19](https://github.com/biscuitfresh/mach-ide/pull/19))
Line-level Added / Modified / Deleted bars in the editor gutter, including for unsaved buffers. Clicking a gutter marker opens an inline hunk popover with one-click **Stage**, **Rollback** and **Copy Old**.

![Git hunk popover opened from a gutter change bar, with Stage, Rollback and Copy Old](docs/images/changelog/git-gutter-popover.png)

#### Navigation History, Recent Files & Bookmarks ([#19](https://github.com/biscuitfresh/mach-ide/pull/19))
IntelliJ-style Back/Forward navigation, a fuzzy Recent Files switcher (`Ctrl+E`) and persistent Bookmarks (`F11` toggle, `Shift+F11` list) with gutter ribbons.

#### Parameter Info / Signature Help ([#20](https://github.com/biscuitfresh/mach-ide/pull/20))
Floating signature popup (`Ctrl+P`, or automatically on `(` / `,`) backed by LSP `textDocument/signatureHelp` with an in-process fallback, highlighting the active parameter.

![Signature help popup for the Go builtin make, with the active parameter bolded](docs/images/changelog/signature-help.png)

#### Sticky Scope Headers & Overview Scrollbar ([#20](https://github.com/biscuitfresh/mach-ide/pull/20))
Sticky Scroll pins the enclosing function/class headers at the top of the editor while you scroll through their bodies, and highlights the active-block indent guide. The vertical scrollbar doubles as an IntelliJ-style overview ruler with click-to-jump ticks for errors, warnings, Git changes, breakpoints and bookmarks.

![Sticky scope header pinned at the top of a scrolled function, and overview ruler ticks on the right-edge scrollbar (callouts added)](docs/images/changelog/sticky-scope-headers-overview-scrollbar.png)

#### Quick-Fix Lightbulb ([#20](https://github.com/biscuitfresh/mach-ide/pull/20))
Clickable Quick-Fix Lightbulb (`Alt+Enter`) on the active diagnostic line in the editor canvas.

![Quick-fix lightbulb in the gutter beside a line with an error squiggle — illustrative mockup](docs/images/changelog/quick-fix-lightbulb-mockup.png)

> *Illustrative mockup: the lightbulb glyph and the orange label are drawn onto a real screenshot of the editor showing an error squiggle; the lightbulb itself was not captured rendering.*

#### Multi-Cursor `Alt+J` ([#20](https://github.com/biscuitfresh/mach-ide/pull/20))
*Select Next Occurrence* (`Alt+J`) adds a selection at each following occurrence of the selected text; `Esc` collapses back to a single caret.

![Three occurrences of CommandRegistry selected with Alt+J multi-cursor](docs/images/changelog/alt-j-multicursor.png)

#### Tab pinning & tab context menu ([#21](https://github.com/biscuitfresh/mach-ide/pull/21))
Editor tabs can be pinned (kept to the left and protected from bulk closes) and drag-reordered. The right-click tab menu adds Pin/Unpin, Open to the Side, Close Others / Unmodified / All, Copy Path and Reveal in Project Tree.

![Tab right-click context menu with Pin Tab, Open to the Side and bulk close actions](docs/images/changelog/tab-pinning-context-menu.png)

#### Split & Find in Terminal ([#21](https://github.com/biscuitfresh/mach-ide/pull/21))
Inline search across terminal scrollback with match navigation, plus a side-by-side Split Terminal with independent scrolling.

#### Live Markdown preview ([#21](https://github.com/biscuitfresh/mach-ide/pull/21))
Pure-Flutter GFM Markdown preview pane toggled from the breadcrumb bar, updating live as the buffer is edited.

![Live Markdown preview of README.md beside its source](docs/images/changelog/markdown-live-preview.png)

#### Visual HTTP, Database & Profiler panels ([#21](https://github.com/biscuitfresh/mach-ide/pull/21))
Mode-switched HTTP response viewer and DB table/column schema browser, plus a Profiler panel with clickable Go `pprof` flame bars and a 120 Hz Dart jank timeline.

![HTTP Client panel showing an HTTP 200 OK JSON response](docs/images/changelog/http-client-panel.png)

![DB Schema browser listing tables and columns from a schema.sql file](docs/images/changelog/database-schema-panel.png)

![Profiler panel with Go pprof flame bars and a Dart frame timeline — illustrative mockup](docs/images/changelog/profiler-panel-mockup.png)

> *Illustrative mockup: the flame bars and frame timeline are drawn onto a real screenshot of the Profiler panel, which could not load profile data from the repository root.*

#### Update Notifier ([#21](https://github.com/biscuitfresh/mach-ide/pull/21))
Optional, non-blocking GitHub release check (Settings → *Check for Mach IDE Updates on Startup*) that shows a clickable status bar pill when a newer release is available.

### v1.2.1 — 9 December 2026

#### Windows CI fixes ([#18](https://github.com/biscuitfresh/mach-ide/pull/18))
- Path separators normalised with `filepath.ToSlash` in Java unit tests.
- Windows process-tree cancellation uses `taskkill /T /F /PID` so child processes release stdout/stderr when a streaming run is stopped.
- ConPTY CSI cursor-position row moves are normalised to newlines when extracting stack links.
- ConPTY tests use PowerShell-native `Write-Output` and `\r\n` on Windows, and the interactive PTY test is enabled there too.

### v1.2.0 — 9 December 2026

#### Live file watcher ([#15](https://github.com/biscuitfresh/mach-ide/pull/15))
External writes (e.g. from `git` or other tools) auto-reload clean open buffers, show a **Reload from Disk / Keep My Edits** banner for dirty-buffer conflicts, and refresh the Project tree and Git state.

#### Independent split editor panes ([#15](https://github.com/biscuitfresh/mach-ide/pull/15))
Two editor panes with independent tabs, focus highlight and scroll state, **Open to the Side** from the Project tree and tab menus, and cross-pane edit sync.

![Independent split editor panes with session.go on the left and README.md on the right](docs/images/changelog/split-panes.png)

#### Streaming run output & test results tree ([#15](https://github.com/biscuitfresh/mach-ide/pull/15))
Streaming run / Gradle output with process-group cancellation, a live `go test -json` test tree with nested subtests and Java/Gradle test parsing, clickable stack links, and Stop / Re-run / Re-run Failed controls.

![Streaming test results tree showing a passing Go test](docs/images/changelog/streaming-test-tree.png)

#### Replace in Files & Find Usages ([#16](https://github.com/biscuitfresh/mach-ide/pull/16))
Workspace-wide search and replace (`Ctrl+Shift+R`) with regex capture groups, per-file checkboxes, inline before/after preview and transactional undo, plus a docked **USAGES** panel (`Alt+F7`) backed by LSP references with a StubIndex fallback.

![Replace in Files dialog with 75 matches in 47 files and before/after previews](docs/images/changelog/replace-in-files.png)

![Find Usages results for CommandRegistry grouped by file in the USAGES panel](docs/images/changelog/find-usages.png)

#### Language server & debugger installers ([#16](https://github.com/biscuitfresh/mach-ide/pull/16))
One-click detection and install of `jdtls`, `gopls` and `dlv` into `~/.mach/tools` from Settings → SDKs & Build Tools, with live LSP re-attachment.

#### Side-by-side Git diff, Git Stash & Inline Blame ([#16](https://github.com/biscuitfresh/mach-ide/pull/16))
Synchronised left/right diff dialog with per-hunk Stage/Revert, a Git Stash manager (save/list/pop/drop), and active-line Inline Git Blame in the editor breadcrumb bar.

![Side-by-side diff of session.go showing a changed comment hunk with Stage Hunk and Revert Hunk](docs/images/changelog/side-by-side-diff.png)

#### Windows ConPTY, Live Templates, Inlay Hints & Ctrl+Click ([#17](https://github.com/biscuitfresh/mach-ide/pull/17))
Pure-Go Windows ConPTY terminal, Live Templates / snippets for Go, Java and Dart expanded on `Tab`, LSP Inlay Hints rendered in the editor canvas, and `Ctrl+Click` Go-to-Definition with `Ctrl+Hover` underline.

---

## Quick Start

### Prebuilt Releases (Linux · macOS · Windows)

Download installers and archives directly from [GitHub Releases](https://github.com/biscuitfresh/mach-ide/releases):
- **Linux:** `.deb` package (`amd64` / `arm64`) or `.tar.gz`
- **Windows:** Inno Setup `.exe` installer or portable `.zip`
- **macOS:** `.dmg` disk image or `.zip` (`arm64` / `x64`)

### Build & Run from Source

```sh
# 1. Start everything (Go Engine Daemon + Flutter Desktop shell) in one command
./scripts/run.sh

# 2. Build & install the Linux Debian/Ubuntu system package (`mach .` CLI + desktop launcher)
./scripts/build-deb.sh 1.3.0
sudo apt install ./dist/mach-ide_1.3.0_amd64.deb

# 3. Verify all L0..L7 layer boundaries, Go engine tests, parity/scorecard docs, and Flutter tests
go run ./cmd/xtask ci

# 4. Inspect a Go, Flutter, or Java workspace from the headless CLI
go run ./cmd/mach-cli inspect --workspace .

# 5. List all registered Engine commands
go run ./cmd/mach-cli commands
```

To expose Mach's semantic engine over MCP to an AI agent (read/write roots are mandatory and fail closed):

```sh
go run ./cmd/mach-cli mcp \
  --automation-read-root "$PWD" \
  --automation-write-root "$PWD"
```

---

## Repository Map & Documentation

Contributors and AI agents: read [`AGENTS.md`](AGENTS.md) first, then explore [`docs/`](docs/):

- [`AGENTS.md`](AGENTS.md) — RFC-2119 rules, enforced `L0–L7` layer table, and verification commands
- [`ROADMAP.md`](ROADMAP.md) — Executive 1-page status, persona readiness, and progress log
- [`docs/architecture.md`](docs/architecture.md) — Full engine blueprint, Day-1 invariants, and UI-Swap Seam
- [`docs/roadmap.md`](docs/roadmap.md) — Alpha Self-Hosting Gate and `M0–M12` milestone Definitions of Done
- [`docs/decisions.md`](docs/decisions.md) — Architectural Decision Records (ADRs)
- [`docs/scorecard.md`](docs/scorecard.md) — Generated performance budget & 0-dead-settings audit (`xtask scorecard`)
- [`docs/parity-checklist.md`](docs/parity-checklist.md) — Generated menu & headless command parity (`xtask parity`)
- [`docs/target-app-parity.md`](docs/target-app-parity.md) — Weighted parity methodology vs. GoLand + IntelliJ Flutter
- [`docs/gaps.md`](docs/gaps.md) — Ranked shortfall backlog (`G1–G12`)
- [`docs/ui-design.md`](docs/ui-design.md) — Tokenized themes, ≥ 4.5:1 contrast rules, and docking grammar
- [`docs/control-protocol.md`](docs/control-protocol.md) & [`docs/mcp.md`](docs/mcp.md) — Daemon RPC & MCP security contracts
- [`docs/plugins.md`](docs/plugins.md) — Capability-free WebAssembly (`wazero`) plug-in ABI v1

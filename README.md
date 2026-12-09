<p align="center">
  <img src="assets/readme-banner.png" alt="Mach IDE v1.2.1" width="760" />
</p>

<p align="center">
  <strong>An IntelliJ-class IDE built for Go, Flutter, and Java — powered by a pure-Go headless IDE Engine and a 120 Hz Flutter Impeller desktop shell.</strong>
</p>

<p align="center">
  <code>100% CGO_ENABLED=0 Go Engine</code> · <code>Flutter Desktop (Linux · macOS · Windows)</code> · <code>MIT OR Apache-2.0</code> · <code>v1.2.1</code>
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

## Highlights in v1.2.1

- **Windows ConPTY & Process-Tree Reliability:** Fixed Windows ConPTY `CreateProcess` stdio binding (`STARTF_USESTDHANDLES`) so interactive shells launched by `machd` bind cleanly to ConPTY, added Windows process-tree cancellation (`taskkill /T /F`), and achieved 100% green CI across Linux, macOS, and Windows.
- **Live External File Watcher Sync (`fsnotify`):** Clean open buffers auto-reload in place when edited externally (e.g. by Claude Code or `git`), dirty open buffers surface a non-intrusive **Reload from Disk / Keep My Edits** banner, and the Project tree, `StubIndex`, and Git gutters stay synced live.
- **Independent Split Editor Panes:** Open different files side-by-side (**Open to the Side** from the Project tree or editor tabs) with independent tab strips, focus highlights, cross-pane sync for shared buffers, and clean collapse when closing the secondary pane's last tab.
- **Streaming Run / Gradle Output + Interactive Test Results Tree:** Live line-by-line streaming runner (`run.start` / `run.poll` / `run.stop`) with instant process-group cancellation, real-time `go test -v -json` nested `t.Run` subtests & Java/Gradle test parsing, clickable `↗ file:line` stack links, and **Stop / Re-run / Re-run Failed / Setup SDKs…** actions.
- **Replace in Files (`Ctrl+Shift+R`) + Find Usages (`Alt+F7`):** Workspace-wide regex & literal search/replace with capture groups (`$1`, `$2`), per-file checkboxes, inline before/after diff preview, single-step transactional undo, and a docked **USAGES** panel backed by LSP `textDocument/references` + `StubIndex`.
- **One-Click Language Server & Debugger Setup:** Install **`jdtls`**, **`gopls`**, and **`dlv`** alongside **Gradle**, **JDK 21**, and **Maven** straight from **Settings → SDKs & Build Tools** with automatic live LSP re-attachment.
- **Side-by-Side Git Diff Viewer, Git Stash & Inline Blame:** Synchronized left/right diff dialog with per-hunk **Stage / Revert**, full **Stash / Pop / Drop** manager in the Git toolbar, and active-line **Inline Git Blame** in the editor breadcrumb bar.
- **Windows ConPTY & Editor Intelligence Polish:** Pure-Go Windows ConPTY (`CreatePseudoConsole`, `CGO_ENABLED=0`), language-aware **Live Templates** (`iferr`, `psvm`, `sout`, `fori`, `stless`, `stful` on `Tab` & completion), **LSP Inlay Hints** rendered inside `CodeCanvas`, and **`Ctrl+Click` Go-to-Definition** with `Ctrl+Hover` symbol underlining.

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
./scripts/build-deb.sh 1.2.1
sudo apt install ./dist/mach-ide_1.2.1_amd64.deb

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

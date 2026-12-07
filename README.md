<p align="center">
  <img src="assets/readme-banner.png" alt="Mach IDE v1.1.0" width="760" />
</p>

<p align="center">
  <strong>An IntelliJ-class polyglot IDE built for Go, Flutter, and Java — powered by a pure-Go headless IDE Engine and a 120 Hz Flutter Impeller desktop shell.</strong>
</p>

<p align="center">
  <code>100% CGO_ENABLED=0 Go Engine</code> · <code>Flutter Desktop (Linux · macOS · Windows)</code> · <code>MIT OR Apache-2.0</code> · <code>v1.1.0</code>
</p>

---

## Why Mach?

Most modern editors copy VS Code: a text-buffer shell forwarding JSON-RPC to isolated language servers that know nothing about your project structure, run targets, or cross-language contracts.

**Mach** follows the opposite philosophy — combining **JetBrains GoLand / IntelliJ** project semantics with **[PhotoCraft](https://github.com/storytold/photocraft)**'s strict engine-first, command-driven architecture:

| Pillar | How Mach Works |
|---|---|
| **Project Semantic Engine** | Polyglot `Workspace -> Module -> Facet` discovery (`go.work`/`go.mod`, `pubspec.yaml`, `build.gradle(.kts)`, `pom.xml`, `.proto`), immutable chunked `Rope` buffers, edit-rebasing `Anchor`s, content-addressed Local History, and a CamelHump `StubIndex`. |
| **Go, Flutter & Java First** | In-process Go `go/ast` test/subtest/benchmark discovery (`t.Run`) + supervised `gopls` & Delve; `flutter daemon` Stateful Hot Reload + Dart VM Service Widget Inspector; full Java CST parsing, supervised `jdtls`, Gradle & Maven projects, Organize Imports (`Ctrl+Alt+O`), Java formatter, `Alt+Enter` quick fixes, and Java refactorings (multi-file Rename, Extract Method/Variable, Generate Getters/Setters/Constructor/`toString()`). |
| **Cross-Workspace Refactoring & File Ops** | Moving, renaming, or copying files/classes/folders automatically updates Java `package` declarations, class/constructor names, imports, sibling imports, `pom.xml`, `build.gradle(.kts)`, Dart imports, and Go package imports across both open buffers and closed files on disk. |
| **Context-Aware Right Dock** | Automatically adapts to the code you're editing — **Gradle / Maven** tasks & dependencies for Java, **Structure & Go Tools** for Go, **Flutter Widget Inspector** (shown only for Dart/Flutter), and a live cursor-synced **Structure** outline across Go, Java, Dart, and Markdown. |
| **SDKs & Build Tools Manager** | Dedicated **Settings → SDKs & Build Tools** panel for `JAVA_HOME`, Gradle, Maven, Go, and Flutter — point to existing system installs or one-click download Mach-managed **Gradle 8.12.1**, **Eclipse Temurin JDK 21**, or **Maven 3.9.9** into `~/.mach/tools`. |
| **Real Multi-Tab PTY Terminal** | Pure-Go OS PTY (`CGO_ENABLED=0`) paired with an `xterm` VT100/256-color/truecolor emulator supporting multiple independent tabs (`+` / `Ctrl+Shift+T`), interactive TUIs (`claude`, `vim`, `htop`, `fzf`, `lazygit`), bracketed paste, `SIGWINCH` resizing, and clickable Go/Dart/Java stack links. |
| **120 Hz Custom Canvas** | Zero Electron, zero webviews, and zero Flutter `TextField` lag: `CodeCanvas` is a virtualized `LeafRenderObjectWidget` / `RenderBox` painting `EditorDisplaySnapshot` slices directly through `ui.ParagraphBuilder` with JetBrains Mono and 4 WCAG-verified themes (Islands Dark, Darcula, Islands Light, High Contrast). |
| **Built for Humans & Agents** | Every IDE operation is a registered `CommandId` in `session.CommandRegistry`. The desktop UI, `mach-cli`, the Unix-socket daemon (`machd`), and the built-in **MCP server** (`mach-cli mcp`) invoke the exact same commands. |

---

## Highlights in v1.1.0

- **First-Class Java Support:** Pure-Go `gotreesitter` Java CST parsing, syntax highlighting, folding, `main()` & `@Test` gutter run icons, Gradle (Kotlin DSL & Groovy) and Maven discovery/templates, Organize Imports (`Ctrl+Alt+O`), formatting, `Alt+Enter` quick fixes, and Java refactorings.
- **Automatic Move/Rename & Class-Aware Copy/Paste:** Full keyboard navigation in the Project tree (`↑`/`↓`/`←`/`→`, `Enter`, `F2`, `Delete`) plus `Ctrl+C`/`Ctrl+X`/`Ctrl+V` that rewrites copied/moved Java packages, class names, and cross-workspace references automatically.
- **Settings → SDKs & Build Tools:** Inspect, browse, persist globally (`~/.mach/toolchains.json`), or one-click download managed Gradle, JDK 21, and Maven without leaving the IDE.
- **Context-Aware Right Inspector Dock:** Hides the Flutter Widget Inspector on non-Flutter code and surfaces **Gradle**, **Maven**, **Go**, and **Structure** panels automatically.
- **Real Multi-Tab PTY Terminal:** Full interactive `xterm` terminal with multiple tabs, 24-bit color, modern SGR normalization, and native TUI support (Claude Code, Neovim, htop, etc.).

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
./scripts/build-deb.sh 1.1.0
sudo apt install ./dist/mach-ide_1.1.0_amd64.deb

# 3. Verify all L0..L7 layer boundaries, Go engine tests, parity/scorecard docs, and Flutter tests
go run ./cmd/xtask ci

# 4. Inspect a polyglot Go + Flutter + Java workspace from the headless CLI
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

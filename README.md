<p align="center">
  <img src="assets/readme-banner.png" alt="Mach IDE v1.10.0 — Native IDE for Go, Flutter & Java" width="760" />
</p>

<p align="center">
  <strong>An IntelliJ-class native IDE for Go, Flutter, and Java — powered by a pure-Go semantic engine and a 120 Hz Flutter Impeller desktop shell.</strong>
</p>

<p align="center">
  <code>100% CGO_ENABLED=0 Go Engine</code> · <code>Linux · macOS · Windows</code> · <code>Zero Electron</code> · <code>MIT OR Apache-2.0</code> · <code>v1.10.0</code>
</p>

<p align="center">
  <strong><a href="https://github.com/biscuitfresh/mach-ide/releases">Download Prebuilt Installers</a></strong>
  &nbsp;·&nbsp;
  <a href="#quick-start">Quick Start</a>
  &nbsp;·&nbsp;
  <a href="#why-mach">Why Mach?</a>
  &nbsp;·&nbsp;
  <a href="#highlights-in-v1100">What's New</a>
  &nbsp;·&nbsp;
  <a href="docs/architecture.md">Architecture</a>
</p>

<p align="center">
  <a href="assets/mach-hero.png">
    <img src="assets/mach-hero.png" alt="Mach IDE v1.10.0 in Islands Dark editing Go and Flutter code with sticky scopes, live Structure outline, inline Git blame, and multi-branch Git log graph" width="100%" />
  </a>
</p>

<p align="center">
  <sub><em>Mach IDE in Islands Dark — editing its own Go engine alongside Flutter (<code>main.dart</code>), with sticky scopes, live Structure outline, inline Git blame, multi-branch Git log graph, and built-in Agent Workspace (<code>Alt+2</code>).</em></sub>
</p>

<table>
  <tr>
    <td width="33%" valign="top">
      <strong>⚡ 120 Hz Native Canvas</strong><br />
      Zero Electron and zero <code>TextField</code> lag. A virtualized <code>RenderBox</code> + <code>ui.ParagraphBuilder</code> canvas backed by an immutable B-tree <code>Rope</code> and JetBrains Mono.
    </td>
    <td width="33%" valign="top">
      <strong>🧠 Go, Flutter &amp; Java Semantics</strong><br />
      First-class <code>gopls</code>, Delve, Dart VM Hot Reload, <code>jdtls</code>, Gradle/Maven, cross-workspace refactoring, multi-tab PTY terminal, and inline Git diffs.
    </td>
    <td width="33%" valign="top">
      <strong>✦ Built-in Agent Workspace</strong><br />
      Switch seamlessly between <code>Code</code> and <code>Agent</code> (<code>Alt+2</code>) for Claude Code, Codex, Antigravity (<code>agy</code>), and Gemini CLI — plus a headless CLI &amp; MCP server.
    </td>
  </tr>
</table>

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

## Highlights in v1.10.0

- **IntelliJ-Style Workspace UX (Open Project Prompt, Double-Shift Search & Clean Top Bar):** Selecting a recent project from the project switcher dropdown now prompts **This Window** vs **New Window** (or **Cancel**); pressing **Shift** twice anywhere opens **Search Everywhere**; the centered search bar and mode pill are removed from the top bar in favor of a subtle top-right search icon and a compact vertical **Code / Agent** toggle on the left activity rail.

- **Antigravity Interactive Permissions (`agy acp`) & Run Output Auto-Follow:** In **Default** and **Auto-edit** modes, Mach uses `agy acp` to surface live tool permission requests directly in Agent chat (**Allow once** / **Deny**), exposes `agent.respondPermission` for headless clients, and improves Run Output log auto-following when scrolling.

- **Faster Rope Line Lookups for Folding & Scrolling:** `ByteToLineCol`, `LineColToByte` (column 0), and `nthNewlineOffset` now avoid redundant B-tree walks and binary-search dense leaves with SIMD newline counting — delivering ~7x faster cached viewport snapshots and ~25x faster fold-range discovery with zero allocations.

- **Live Agent Model Catalogs & Reasoning Effort Picker:** Mach now discovers up-to-date models directly from local Claude Code (`~/.claude/cache/model-catalog`) and Codex (`~/.codex/models_cache.json`) caches plus `agy models` and `grok models`, displays human-readable model names (`Opus 5.5`, `Sonnet 5.5`, `GPT-6.3-Astra`) with a **More models…** toggle for overflow models, and adds an **Effort** selector (`Low` / `Medium` / `High` / `Extra` / `Max`) wired to each CLI's native reasoning-effort flag.

- **Click-to-Update with SHA-256 Verification:** Clicking the status-bar **Update vX.Y.Z** pill (or **Settings → Check for Updates Now…**) opens an approval dialog with release notes, matched OS installer details, live download progress, SHA-256 verification against `SHA256SUMS.txt`, and native installer handoff on Linux (`.deb` via `pkexec`), macOS (`Mach.app` swap & relaunch), and Windows (Inno Setup).
- **Agent cancellation** now saves the stopped state before closing a workspace. A process that exits later can no longer overwrite chat history or recreate a removed workspace directory.
- **Editor scrolling** reuses line measurements and gutter digits on large files. Updating syntax highlights now refreshes the affected lines even when their text stays the same.
- **Agent workspace** opens in the editor area with **Alt+2**. Attach the current file, send a prompt, and switch back to code while the reply streams. Reopen previous chats from the project's history.
- **Local agent discovery** finds Claude Code, Codex, Gemini CLI, Antigravity (`agy`), Grok, GitHub Copilot CLI, OpenCode, and Aider. Open **Agent → Agents** to rescan or add a custom CLI.
- **Antigravity support** shows tool calls and resumes the same conversation on follow-up prompts. In **Default** and **Auto-edit**, Mach uses `agy acp` to show permission requests in chat. Review the action and choose **Allow once** or **Deny**. **Stop reply** cancels the turn. Leave the model set to **Default model** to use your CLI settings. Headless clients can opt in with `interactivePermissions: true` in `agent.send`, read `permission` from `agent.poll`, and dispatch `agent.respondPermission` with the thread, run and request IDs and an `allow-once` or `deny` decision.

## Previous highlights

- **Fullscreen TUI Rendering & Mouse Wheel Fixes:** Stripped private-prefix `CSI > ... m` sequences (such as `XTMODKEYS` sent by Claude Code) so they no longer trigger stray `xterm` underlines, and added `MachTerminalMouseHandler` with standard mouse wheel codes (`64`/`65`) and X10 row coordinates so scrolling works smoothly inside fullscreen TUIs like Claude Code and Neovim.
- **Resizable Bottom Dock Past 50%:** Lifted the artificial `45%` / `460–500 px` height cap on the bottom tool-window dock so Terminal, Run, Problems, Git, and Debug panes can expand freely while keeping a `140 px` minimum editor viewport.
- **Workspace Navigation Refresh & Indexed Search Everywhere:** Refreshed the Welcome screen and workspace navigation chrome with keyboard shortcut hints, compact toolbars, and a dedicated **Search Everywhere** dialog wired directly to the Go Engine index with stale-response cancellation and keyboard navigation.
- **Batched EditorView Viewport & Sticky-Scope Reads:** Batched viewport and sticky-scope line reads in `engine/editorview` and skipped redundant inlay-hint work for lower frame latency while scrolling and typing.
- **Problems Jump Viewport Preservation:** Jumping to a diagnostic from the **Problems** panel now preserves the target viewport scroll position instead of snapping back.
- **Readable Terminal Selection & Cursor Overlays:** Fixed terminal text selection covering up selected characters by using translucent `xterm` selection, block-cursor, and search-hit overlay colors so highlighted text remains crisp and legible across all themes.
- **Clean Project-Switch Isolation:** Switching to a different project folder now resets all previous project state in both the Go Engine and Flutter UI — clearing old open documents, Problems diagnostics, `StubIndex` symbols, LSP supervisors (`gopls` / Dart / `jdtls`), git gutters/blame, usages, and navigation history so stale issues never carry over.

- **IntelliJ Islands UI Overhaul:** Warm-neutral **Islands Dark** charcoal palette (`#191A1C` canvas / `#1E1F22` editor island / `#23252A` tool panels, `10 px` floating cards, ≥ 4.5:1 WCAG contrast), dynamic `uiFontSize` scaling (`14 pt` default) across the Project tree (`28 px` rows), tabs, toolbars, terminal (`13.5 px`), and status bar, full-width Bottom Dock spanning under Project + Editor, collapsed-by-default Right Inspector with an always-visible Right Tool Rail, muted neutral folders with color-coded file icons, a single clean `38 px` tab bar + bottom breadcrumb/git-blame footer, and rich **Markdown syntax highlighting** (`#` headings, `**bold**`, `` `code` ``, `[links](url)`, and `|` table pipes).
- **Editor Polish & Reliability:** Fixed false *"changed on disk while you have unsaved edits"* notifications during normal typing via per-document on-disk SHA-256 baselines, and disabled JetBrains Mono programming ligatures (`!=`, `->`, `<=`) by default with an optional **Enable Font Ligatures** toggle in **Settings → Editor**.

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

See [CHANGELOG.md](CHANGELOG.md) for release notes, v1.2.0 through v1.3.0.

## Quick Start

### Prebuilt Releases (Linux · macOS · Windows)

Download installers and archives directly from [GitHub Releases](https://github.com/biscuitfresh/mach-ide/releases):
- **Linux:** The desktop `.deb` is available for x86-64 (`amd64`). The x86-64 and ARM64 `.tar.gz` archives contain the headless `mach-cli`, not the desktop IDE.
- **Windows:** Inno Setup `.exe` installer or portable `.zip`
- **macOS:** `.dmg` disk image or `.zip` (`arm64` / `x64`)

### Build & Run from Source

```sh
# 1. Start everything (Go Engine Daemon + Flutter Desktop shell) in one command
./scripts/run.sh

# 2. Build & install the Linux Debian/Ubuntu system package (`mach .` CLI + desktop launcher)
./scripts/build-deb.sh 1.10.0
sudo apt install ./dist/mach-ide_1.10.0_amd64.deb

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

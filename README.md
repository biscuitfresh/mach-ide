<p align="center">
  <img src="assets/logo.png" alt="Mach IDE Logo" height="96" />
</p>

<h1 align="center">Mach <sub>v0.2.0</sub></h1>

<p align="center">
  <strong>An IntelliJ-class polyglot IDE built for Go and Flutter — powered by a headless Go IDE Engine and a 120 Hz Flutter Impeller desktop shell.</strong>
</p>

<p align="center">
  <code>100% CGO_ENABLED=0 Go Engine</code> · <code>Flutter Desktop (Linux · macOS · Windows)</code> · <code>MIT OR Apache-2.0</code> · <code>v0.2.0</code>
</p>

---

## Why Mach?

Most modern editors copy VS Code: a text-buffer shell forwarding JSON-RPC to isolated language servers that know nothing about your project structure, run targets, or cross-language contracts.

**Mach** follows the opposite philosophy — combining **JetBrains GoLand / IntelliJ** project semantics with **[PhotoCraft](https://github.com/storytold/photocraft)**'s strict engine-first, command-driven architecture:

| Pillar | How Mach Works |
|---|---|
| **Project Semantic Engine** | Polyglot `Workspace -> Module -> Facet` model (`go.work`/`go.mod`, `pubspec.yaml`, `.proto`), immutable chunked `Rope` buffers, edit-rebasing `Anchor`s, content-addressed Local History, and a CamelHump `StubIndex`. |
| **Go + Flutter First** | Native in-process Go `go/ast` test/subtest/benchmark discovery (`t.Run`), supervised `gopls` + Delve (`dlv dap`), paired with `flutter daemon` Stateful Hot Reload, Dart VM Service Widget Inspector, and 1-click **Compound Go + Flutter** run configurations. |
| **120 Hz Custom Canvas** | Zero Electron, zero webviews, and zero Flutter `TextField` lag: `CodeCanvas` is a virtualized `LeafRenderObjectWidget` / `RenderBox` painting `EditorDisplaySnapshot` slices directly through `ui.ParagraphBuilder`. |
| **Built for Humans & Agents** | Every IDE operation is a registered `CommandId` in `session.CommandRegistry`. The desktop UI, `mach-cli`, the Unix-socket daemon (`machd`), and the built-in **MCP server** (`mach-cli mcp`) invoke the exact same commands. |

---

## Quick Start

```sh
# 1. Start everything (Go Engine Daemon + Flutter Desktop shell) in one command
./scripts/run.sh

# 2. Build & install the Linux Debian/Ubuntu system package (`mach .` CLI + desktop launcher)
./scripts/build-deb.sh 0.2.0
sudo apt install ./dist/mach-ide_0.2.0_amd64.deb

# 3. Verify all L0..L7 layer boundaries, Go engine tests, parity/scorecard docs, and Flutter tests
go run ./cmd/xtask ci

# 4. Inspect Mach's own polyglot Go + Flutter workspace from the headless CLI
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

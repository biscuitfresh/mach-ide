# MCP server (`mach-cli mcp`)

Mach exposes its entire headless IDE Engine over the **Model Context Protocol (MCP)** on `stdio` so AI coding agents can use IntelliJ-grade project discovery, symbol stubs, Go subtest discovery, transactional edits, and Local History instead of blind text grepping.

## Starting the MCP server

Per `AGENTS.md` Rule #13, **`mach-cli mcp` refuses to start unless both `--automation-read-root` and `--automation-write-root` are explicitly supplied**:

```sh
mach-cli mcp \
  --automation-read-root /path/to/workspace \
  --automation-write-root /path/to/workspace
```

Any attempt by an agent to open, inspect, or save a path (or symlink target) outside the granted roots fails closed with `automation: path outside authorized workspace root`.

## Exposed MCP tools

`tools/list` automatically projects every command in `session.CommandRegistry` using underscore-separated tool names (mapping `workspace.inspect` → `workspace_inspect`, `go.discoverTargets` → `go_discoverTargets`, etc.):

- `session_ping` — Engine health and active appearance settings
- `workspace_open` / `workspace_inspect` — Discover Go & Flutter modules, SDKs, symbol stub count, and synthesized Run Configurations
- `navigate_searchEverywhere` — Query indexed Go & Dart symbol stubs with CamelHump / fuzzy ranking
- `go_discoverTargets` — Parse Go source via `go/ast` to list `main()`, `TestX`, `BenchmarkX`, and `t.Run` subtests with exact line numbers
- `doc_open`, `doc_newScratch`, `doc_insert`, `doc_delete`, `doc_save` — Transactional Rope buffer editing with atomic save & `.mach/history` snapshots
- `edit_undo` / `edit_redo` — Multi-buffer transaction undo/redo
- `editor_displaySnapshot` — Fetch tokenized lines and gutter targets for a line window
- `flutter_hotReload` — Trigger Stateful Hot Reload / Hot Restart when attached to a Flutter session
- `vcs_localHistory` — Inspect content-addressed Local History snapshots for a file

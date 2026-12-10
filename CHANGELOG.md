# Changelog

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

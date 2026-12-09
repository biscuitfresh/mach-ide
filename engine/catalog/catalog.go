// Package catalog defines Mach's canonical IntelliJ/GoLand + Flutter Action
// Catalog (analogous to PhotoCraft's `menu_catalog.rs` and `menus/parity.rs`).
// `go run ./cmd/xtask parity` audits this catalog against `session.CommandRegistry`
// to generate `docs/parity-checklist.md`.
//
// Layer: L5.
package catalog

// Reach classifies headless reachability for actions not yet in the headless Engine.
type Reach string

const (
	ReachEngine    Reach = "engine"     // Must be backed by a live Engine command
	ReachWindow    Reach = "window"     // Pure desktop window/dock/focus action
	ReachEngineGap Reach = "engine-gap" // Planned semantic action not yet implemented
)

// Item is one entry in Mach's canonical menu and shortcut catalog.
type Item struct {
	ID              string   `json:"id"`
	Menu            string   `json:"menu"`
	MenuPath        []string `json:"menuPath"`
	Label           string   `json:"label"`
	DefaultShortcut string   `json:"defaultShortcut,omitempty"`
	ExpectedReach   Reach    `json:"expectedReach"`
}

// Items returns the canonical Mach IDE menu tree modeled on IntelliJ IDEA /
// GoLand + Flutter workflows, using clean-room descriptive action names.
func Items() []Item {
	return []Item{
		// File
		{ID: "workspace.listTemplates", Menu: "File", MenuPath: []string{"File", "New", "Project Templates"}, Label: "List Project Templates", ExpectedReach: ReachEngine},
		{ID: "workspace.createProject", Menu: "File", MenuPath: []string{"File", "New", "Project…"}, Label: "New Project…", DefaultShortcut: "Ctrl+Shift+N", ExpectedReach: ReachEngine},
		{ID: "workspace.open", Menu: "File", MenuPath: []string{"File", "Open Workspace…"}, Label: "Open Workspace…", DefaultShortcut: "Ctrl+O", ExpectedReach: ReachEngine},
		{ID: "workspace.recentProjects", Menu: "File", MenuPath: []string{"File", "Recent Projects"}, Label: "Recent Projects…", ExpectedReach: ReachEngine},
		{ID: "workspace.getState", Menu: "File", MenuPath: []string{"File", "Restore Open Tabs"}, Label: "Restore Open Tabs", ExpectedReach: ReachEngine},
		{ID: "workspace.saveState", Menu: "File", MenuPath: []string{"File", "Save Open Tabs"}, Label: "Save Open Tabs", ExpectedReach: ReachEngine},
		{ID: "workspace.browseDirs", Menu: "File", MenuPath: []string{"File", "Browse Folders…"}, Label: "Browse Folders…", ExpectedReach: ReachEngine},
		{ID: "doc.newScratch", Menu: "File", MenuPath: []string{"File", "New Scratch Buffer"}, Label: "New Scratch Buffer", DefaultShortcut: "Ctrl+Alt+Shift+Insert", ExpectedReach: ReachEngine},
		{ID: "doc.open", Menu: "File", MenuPath: []string{"File", "Open File…"}, Label: "Open File…", ExpectedReach: ReachEngine},
		{ID: "doc.list", Menu: "File", MenuPath: []string{"File", "List Open Tabs"}, Label: "List Open Tabs", ExpectedReach: ReachEngine},
		{ID: "doc.close", Menu: "File", MenuPath: []string{"File", "Close Editor Tab"}, Label: "Close Editor Tab", DefaultShortcut: "Ctrl+F4", ExpectedReach: ReachEngine},
		{ID: "doc.save", Menu: "File", MenuPath: []string{"File", "Save File"}, Label: "Save File", DefaultShortcut: "Ctrl+S", ExpectedReach: ReachEngine},
		{ID: "doc.saveAll", Menu: "File", MenuPath: []string{"File", "Save All Files"}, Label: "Save All Files", ExpectedReach: ReachEngine},
		{ID: "doc.reload", Menu: "File", MenuPath: []string{"File", "Reload from Disk"}, Label: "Reload File from Disk", ExpectedReach: ReachEngine},
		{ID: "workspace.pollChanges", Menu: "File", MenuPath: []string{"File", "Sync External File Changes"}, Label: "Sync External File Changes", ExpectedReach: ReachEngine},
		{ID: "workspace.listTree", Menu: "File", MenuPath: []string{"File", "Project Tree", "List Workspace Tree"}, Label: "List Workspace Tree", ExpectedReach: ReachEngine},
		{ID: "workspace.createFile", Menu: "File", MenuPath: []string{"File", "Project Tree", "New File or Directory…"}, Label: "New File or Directory…", ExpectedReach: ReachEngine},
		{ID: "workspace.renameFile", Menu: "File", MenuPath: []string{"File", "Project Tree", "Rename File or Directory…"}, Label: "Rename File or Directory…", ExpectedReach: ReachEngine},
		{ID: "workspace.copyFile", Menu: "File", MenuPath: []string{"File", "Project Tree", "Copy / Paste File or Class…"}, Label: "Copy / Paste File or Class…", ExpectedReach: ReachEngine},
		{ID: "workspace.deleteFile", Menu: "File", MenuPath: []string{"File", "Project Tree", "Delete File or Directory…"}, Label: "Delete File or Directory…", ExpectedReach: ReachEngine},
		{ID: "workspace.recoverUnsaved", Menu: "File", MenuPath: []string{"File", "Recover Unsaved Buffers…"}, Label: "Recover Unsaved Buffers…", ExpectedReach: ReachEngine},
		{ID: "prefs.get", Menu: "File", MenuPath: []string{"File", "Inspect Settings"}, Label: "Inspect Settings", ExpectedReach: ReachEngine},
		{ID: "prefs.set", Menu: "File", MenuPath: []string{"File", "Settings…"}, Label: "Settings…", DefaultShortcut: "Ctrl+Alt+S", ExpectedReach: ReachEngine},
		{ID: "prefs.setZoom", Menu: "View", MenuPath: []string{"View", "Appearance", "Set UI Zoom"}, Label: "Set UI Zoom", DefaultShortcut: "Ctrl+=", ExpectedReach: ReachEngine},
		{ID: "keymap.get", Menu: "File", MenuPath: []string{"File", "Keymap", "Inspect Keymap"}, Label: "Inspect Keymap", ExpectedReach: ReachEngine},
		{ID: "keymap.setPreset", Menu: "File", MenuPath: []string{"File", "Keymap", "Switch Keymap Preset…"}, Label: "Switch Keymap Preset…", ExpectedReach: ReachEngine},
		{ID: "keymap.setBinding", Menu: "File", MenuPath: []string{"File", "Keymap", "Customize Shortcut…"}, Label: "Customize Shortcut…", DefaultShortcut: "Ctrl+Alt+K", ExpectedReach: ReachEngine},
		{ID: "window.openKeymap", Menu: "File", MenuPath: []string{"File", "Keymap…"}, Label: "Keymap Editor…", DefaultShortcut: "Ctrl+Alt+K", ExpectedReach: ReachWindow},
		{ID: "window.exit", Menu: "File", MenuPath: []string{"File", "Exit"}, Label: "Exit", DefaultShortcut: "Ctrl+Q", ExpectedReach: ReachWindow},

		// Edit
		{ID: "edit.undo", Menu: "Edit", MenuPath: []string{"Edit", "Undo"}, Label: "Undo", DefaultShortcut: "Ctrl+Z", ExpectedReach: ReachEngine},
		{ID: "edit.redo", Menu: "Edit", MenuPath: []string{"Edit", "Redo"}, Label: "Redo", DefaultShortcut: "Ctrl+Shift+Z", ExpectedReach: ReachEngine},
		{ID: "doc.insert", Menu: "Edit", MenuPath: []string{"Edit", "Insert Text"}, Label: "Insert Text", ExpectedReach: ReachEngine},
		{ID: "doc.delete", Menu: "Edit", MenuPath: []string{"Edit", "Delete Range"}, Label: "Delete Range", ExpectedReach: ReachEngine},
		{ID: "edit.expandSelection", Menu: "Edit", MenuPath: []string{"Edit", "Extend Selection"}, Label: "Extend Selection", DefaultShortcut: "Ctrl+W", ExpectedReach: ReachEngine},
		{ID: "edit.shrinkSelection", Menu: "Edit", MenuPath: []string{"Edit", "Shrink Selection"}, Label: "Shrink Selection", DefaultShortcut: "Ctrl+Shift+W", ExpectedReach: ReachEngine},
		{ID: "editor.typeText", Menu: "Edit", MenuPath: []string{"Edit", "Type Text (Multi-Cursor)"}, Label: "Type Text (Multi-Cursor)", ExpectedReach: ReachEngine},
		{ID: "editor.backspace", Menu: "Edit", MenuPath: []string{"Edit", "Backspace (Multi-Cursor)"}, Label: "Backspace (Multi-Cursor)", DefaultShortcut: "Backspace", ExpectedReach: ReachEngine},
		{ID: "editor.deleteForward", Menu: "Edit", MenuPath: []string{"Edit", "Delete Forward"}, Label: "Delete Forward", DefaultShortcut: "Delete", ExpectedReach: ReachEngine},
		{ID: "editor.deleteWordBackward", Menu: "Edit", MenuPath: []string{"Edit", "Delete to Word Start"}, Label: "Delete to Word Start", DefaultShortcut: "Ctrl+Backspace", ExpectedReach: ReachEngine},
		{ID: "editor.deleteWordForward", Menu: "Edit", MenuPath: []string{"Edit", "Delete to Word End"}, Label: "Delete to Word End", DefaultShortcut: "Ctrl+Delete", ExpectedReach: ReachEngine},
		{ID: "editor.selectAll", Menu: "Edit", MenuPath: []string{"Edit", "Select All"}, Label: "Select All", DefaultShortcut: "Ctrl+A", ExpectedReach: ReachEngine},
		{ID: "editor.selectWord", Menu: "Edit", MenuPath: []string{"Edit", "Select Word at Caret"}, Label: "Select Word at Caret", ExpectedReach: ReachEngine},
		{ID: "editor.selectLine", Menu: "Edit", MenuPath: []string{"Edit", "Select Line at Caret"}, Label: "Select Line at Caret", ExpectedReach: ReachEngine},
		{ID: "editor.getSelectedText", Menu: "Edit", MenuPath: []string{"Edit", "Copy Selected Text"}, Label: "Copy Selected Text", DefaultShortcut: "Ctrl+C", ExpectedReach: ReachEngine},
		{ID: "editor.duplicateLine", Menu: "Edit", MenuPath: []string{"Edit", "Duplicate Line or Selection"}, Label: "Duplicate Line or Selection", DefaultShortcut: "Ctrl+D", ExpectedReach: ReachEngine},
		{ID: "editor.deleteLine", Menu: "Edit", MenuPath: []string{"Edit", "Delete Line"}, Label: "Delete Line", DefaultShortcut: "Ctrl+Y", ExpectedReach: ReachEngine},
		{ID: "editor.toggleComment", Menu: "Edit", MenuPath: []string{"Edit", "Comment with Line Comment"}, Label: "Comment with Line Comment", DefaultShortcut: "Ctrl+/", ExpectedReach: ReachEngine},
		{ID: "editor.moveLine", Menu: "Edit", MenuPath: []string{"Edit", "Move Line Up/Down"}, Label: "Move Line Up/Down", DefaultShortcut: "Alt+Shift+Up", ExpectedReach: ReachEngine},
		{ID: "editor.newlineIndent", Menu: "Edit", MenuPath: []string{"Edit", "Smart Newline & Auto-Indent"}, Label: "Smart Newline & Auto-Indent", DefaultShortcut: "Enter", ExpectedReach: ReachEngine},
		{ID: "editor.indent", Menu: "Edit", MenuPath: []string{"Edit", "Indent / Unindent Selection"}, Label: "Indent / Unindent Selection", DefaultShortcut: "Tab", ExpectedReach: ReachEngine},
		{ID: "editor.expandTemplate", Menu: "Edit", MenuPath: []string{"Edit", "Expand Live Template"}, Label: "Expand Live Template (Snippet)", DefaultShortcut: "Tab", ExpectedReach: ReachEngine},
		{ID: "editor.format", Menu: "Code", MenuPath: []string{"Code", "Reformat Code"}, Label: "Reformat Code", DefaultShortcut: "Ctrl+Alt+L", ExpectedReach: ReachEngine},
		{ID: "editor.moveCursor", Menu: "Edit", MenuPath: []string{"Edit", "Move Caret(s)"}, Label: "Move Caret(s)", ExpectedReach: ReachEngine},
		{ID: "editor.setSelections", Menu: "Edit", MenuPath: []string{"Edit", "Set Selections"}, Label: "Set Selections", ExpectedReach: ReachEngine},
		{ID: "editor.addCursor", Menu: "Edit", MenuPath: []string{"Edit", "Add Caret"}, Label: "Add Caret", DefaultShortcut: "Alt+Click", ExpectedReach: ReachEngine},
		{ID: "editor.rectangularSelect", Menu: "Edit", MenuPath: []string{"Edit", "Column / Rectangular Selection"}, Label: "Column / Rectangular Selection", DefaultShortcut: "Alt+Shift+Drag", ExpectedReach: ReachEngine},
		{ID: "editor.toggleFold", Menu: "Edit", MenuPath: []string{"Edit", "Folding", "Toggle Fold"}, Label: "Toggle Fold", DefaultShortcut: "Ctrl+.", ExpectedReach: ReachEngine},
		{ID: "editor.vimToggle", Menu: "Edit", MenuPath: []string{"Edit", "Vim Modal Mode"}, Label: "Toggle Vim Modal Mode", ExpectedReach: ReachEngine},
		{ID: "editor.vimKey", Menu: "Edit", MenuPath: []string{"Edit", "Dispatch Vim Keystroke"}, Label: "Dispatch Vim Keystroke", ExpectedReach: ReachEngine},
		{ID: "editor.findInDoc", Menu: "Edit", MenuPath: []string{"Edit", "Find", "Find…"}, Label: "Find in File…", DefaultShortcut: "Ctrl+F", ExpectedReach: ReachEngine},
		{ID: "editor.replaceInDoc", Menu: "Edit", MenuPath: []string{"Edit", "Find", "Replace…"}, Label: "Replace in File…", DefaultShortcut: "Ctrl+H", ExpectedReach: ReachEngine},

		// View
		{ID: "editor.displaySnapshot", Menu: "View", MenuPath: []string{"View", "Refresh Editor Viewport"}, Label: "Refresh Editor Viewport", ExpectedReach: ReachEngine},
		{ID: "editor.applyAndSnapshot", Menu: "View", MenuPath: []string{"View", "Apply Command and Refresh Viewport"}, Label: "Apply Command and Refresh Viewport", ExpectedReach: ReachEngine},
		{ID: "workspace.getDockLayout", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Inspect Dock Layout"}, Label: "Inspect Dock Layout", ExpectedReach: ReachEngine},
		{ID: "workspace.setDockLayout", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Save Dock Layout"}, Label: "Save Dock Layout", ExpectedReach: ReachEngine},
		{ID: "window.splitEditorVertical", Menu: "View", MenuPath: []string{"View", "Editor Tabs", "Split Right"}, Label: "Split Editor Vertically", DefaultShortcut: "Ctrl+Shift+\\", ExpectedReach: ReachWindow},
		{ID: "window.toggleProjectDock", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Project"}, Label: "Project Tool Window", DefaultShortcut: "Alt+1", ExpectedReach: ReachWindow},
		{ID: "window.toggleRunDock", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Run"}, Label: "Run Tool Window", DefaultShortcut: "Alt+4", ExpectedReach: ReachWindow},
		{ID: "window.toggleProblemsDock", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Problems"}, Label: "Problems Tool Window", DefaultShortcut: "Alt+6", ExpectedReach: ReachWindow},
		{ID: "window.toggleTerminalDock", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Terminal"}, Label: "Terminal Tool Window", DefaultShortcut: "Alt+F12", ExpectedReach: ReachWindow},
		{ID: "window.toggleFlutterInspector", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Flutter Inspector"}, Label: "Flutter Inspector", ExpectedReach: ReachWindow},
		{ID: "window.toggleAllToolWindows", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Hide / Restore All Islands"}, Label: "Hide / Restore All Tool Windows", DefaultShortcut: "Ctrl+Shift+F12", ExpectedReach: ReachWindow},
		{ID: "window.cycleTheme", Menu: "View", MenuPath: []string{"View", "Appearance", "Switch Theme"}, Label: "Switch Theme", DefaultShortcut: "Ctrl+`", ExpectedReach: ReachWindow},

		// Navigate
		{ID: "navigate.searchEverywhere", Menu: "Navigate", MenuPath: []string{"Navigate", "Search Everywhere…"}, Label: "Search Everywhere…", DefaultShortcut: "Double Shift", ExpectedReach: ReachEngine},
		{ID: "navigate.findInFiles", Menu: "Navigate", MenuPath: []string{"Navigate", "Find in Files…"}, Label: "Find in Files…", DefaultShortcut: "Ctrl+Shift+F", ExpectedReach: ReachEngine},
		{ID: "navigate.replaceInFiles", Menu: "Navigate", MenuPath: []string{"Navigate", "Replace in Files…"}, Label: "Replace in Files…", DefaultShortcut: "Ctrl+Shift+R", ExpectedReach: ReachEngine},
		{ID: "navigate.findUsages", Menu: "Navigate", MenuPath: []string{"Navigate", "Find Usages"}, Label: "Find Usages", DefaultShortcut: "Alt+F7", ExpectedReach: ReachEngine},
		{ID: "navigate.goToDeclaration", Menu: "Navigate", MenuPath: []string{"Navigate", "Go to Declaration or Usages"}, Label: "Go to Declaration or Usages", DefaultShortcut: "Ctrl+B", ExpectedReach: ReachEngine},
		{ID: "navigate.goToImplementation", Menu: "Navigate", MenuPath: []string{"Navigate", "Go to Implementation(s)"}, Label: "Go to Implementation(s)", DefaultShortcut: "Ctrl+Alt+B", ExpectedReach: ReachEngine},
		{ID: "polyglot.graph", Menu: "Navigate", MenuPath: []string{"Navigate", "Go <-> Flutter API Graph"}, Label: "Go <-> Flutter API Graph", ExpectedReach: ReachEngine},
		{ID: "polyglot.navigate", Menu: "Navigate", MenuPath: []string{"Navigate", "Jump Across Go <-> Flutter Bridge"}, Label: "Jump Across Go <-> Flutter Bridge", ExpectedReach: ReachEngine},

		// Code & Refactor
		{ID: "code.complete", Menu: "Code", MenuPath: []string{"Code", "Code Completion", "Basic"}, Label: "Basic Code Completion", DefaultShortcut: "Ctrl+Space", ExpectedReach: ReachEngine},
		{ID: "code.inlayHints", Menu: "Code", MenuPath: []string{"Code", "Inlay Hints"}, Label: "Query LSP Inlay Hints", ExpectedReach: ReachEngine},
		{ID: "code.hover", Menu: "Code", MenuPath: []string{"Code", "Quick Documentation"}, Label: "Quick Documentation / Hover", DefaultShortcut: "Ctrl+Q", ExpectedReach: ReachEngine},
		{ID: "code.contextActions", Menu: "Code", MenuPath: []string{"Code", "Show Context Actions"}, Label: "Show Context Actions", DefaultShortcut: "Alt+Enter", ExpectedReach: ReachEngine},
		{ID: "workspace.problems", Menu: "View", MenuPath: []string{"View", "Tool Windows", "Inspect Problems"}, Label: "Inspect Workspace Problems", ExpectedReach: ReachEngine},
		{ID: "refactor.rename", Menu: "Refactor", MenuPath: []string{"Refactor", "Rename…"}, Label: "Rename…", DefaultShortcut: "Shift+F6", ExpectedReach: ReachEngine},
		{ID: "refactor.extractFunction", Menu: "Refactor", MenuPath: []string{"Refactor", "Extract Method / Function…"}, Label: "Extract Method / Function…", DefaultShortcut: "Ctrl+Alt+M", ExpectedReach: ReachEngine},
		{ID: "refactor.javaExtractVariable", Menu: "Refactor", MenuPath: []string{"Refactor", "Extract Java Local Variable…"}, Label: "Extract Java Local Variable…", DefaultShortcut: "Ctrl+Alt+V", ExpectedReach: ReachEngine},
		{ID: "refactor.extractFlutterWidget", Menu: "Refactor", MenuPath: []string{"Refactor", "Extract Flutter Widget…"}, Label: "Extract Flutter Widget…", DefaultShortcut: "Ctrl+Alt+W", ExpectedReach: ReachEngine},
		{ID: "refactor.goImplementInterface", Menu: "Refactor", MenuPath: []string{"Refactor", "Implement Go Interface…"}, Label: "Implement Go Interface…", DefaultShortcut: "Ctrl+I", ExpectedReach: ReachEngine},

		// Run (Go & Flutter)
		{ID: "run.listConfigurations", Menu: "Run", MenuPath: []string{"Run", "Run Configurations…"}, Label: "Run Configurations…", ExpectedReach: ReachEngine},
		{ID: "run.saveConfiguration", Menu: "Run", MenuPath: []string{"Run", "Edit Configurations…", "Save Configuration"}, Label: "Save Run Configuration", ExpectedReach: ReachEngine},
		{ID: "run.deleteConfiguration", Menu: "Run", MenuPath: []string{"Run", "Edit Configurations…", "Delete Configuration"}, Label: "Delete Run Configuration", ExpectedReach: ReachEngine},
		{ID: "run.reorderConfigurations", Menu: "Run", MenuPath: []string{"Run", "Edit Configurations…", "Reorder Configurations"}, Label: "Reorder Run Configurations", ExpectedReach: ReachEngine},
		{ID: "run.start", Menu: "Run", MenuPath: []string{"Run", "Start Live Run / Test"}, Label: "Start Live Run / Test", ExpectedReach: ReachEngine},
		{ID: "run.poll", Menu: "Run", MenuPath: []string{"Run", "Poll Live Run Output"}, Label: "Poll Live Run Output", ExpectedReach: ReachEngine},
		{ID: "run.stop", Menu: "Run", MenuPath: []string{"Run", "Stop Live Run"}, Label: "Stop Live Run", DefaultShortcut: "Ctrl+F2", ExpectedReach: ReachEngine},
		{ID: "run.startCompound", Menu: "Run", MenuPath: []string{"Run", "Run Compound Stack (Go + Flutter)"}, Label: "Run Compound Stack (Go + Flutter)", DefaultShortcut: "Shift+F10", ExpectedReach: ReachEngine},
		{ID: "run.logs", Menu: "Run", MenuPath: []string{"Run", "Inspect Multiplexed Run Logs"}, Label: "Inspect Multiplexed Run Logs", ExpectedReach: ReachEngine},
		{ID: "run.stopCompound", Menu: "Run", MenuPath: []string{"Run", "Stop Active Compound Run"}, Label: "Stop Active Compound Run", DefaultShortcut: "Ctrl+F2", ExpectedReach: ReachEngine},
		{ID: "go.toolchains", Menu: "Run", MenuPath: []string{"Run", "Go", "List Go Toolchains"}, Label: "List Go Toolchains", ExpectedReach: ReachEngine},
		{ID: "go.setToolchain", Menu: "Run", MenuPath: []string{"Run", "Go", "Switch Go Toolchain…"}, Label: "Switch Go Toolchain…", ExpectedReach: ReachEngine},
		{ID: "go.lspStatus", Menu: "Run", MenuPath: []string{"Run", "Go", "Inspect gopls Status"}, Label: "Inspect gopls Status", ExpectedReach: ReachEngine},
		{ID: "go.discoverTargets", Menu: "Run", MenuPath: []string{"Run", "Discover Go Tests & Benchmarks"}, Label: "Discover Go Tests & Benchmarks", ExpectedReach: ReachEngine},
		{ID: "go.runTarget", Menu: "Run", MenuPath: []string{"Run", "Run Go Test / Target"}, Label: "Run Go Test / Target", DefaultShortcut: "Ctrl+Shift+F10", ExpectedReach: ReachEngine},
		{ID: "flutter.sdks", Menu: "Run", MenuPath: []string{"Run", "Flutter", "List Flutter/Dart SDKs"}, Label: "List Flutter/Dart SDKs", ExpectedReach: ReachEngine},
		{ID: "flutter.setSDK", Menu: "Run", MenuPath: []string{"Run", "Flutter", "Switch Flutter SDK…"}, Label: "Switch Flutter SDK…", ExpectedReach: ReachEngine},
		{ID: "flutter.lspStatus", Menu: "Run", MenuPath: []string{"Run", "Flutter", "Inspect Dart Language Server"}, Label: "Inspect Dart Language Server", ExpectedReach: ReachEngine},
		{ID: "flutter.devices", Menu: "Run", MenuPath: []string{"Run", "Flutter", "List Target Devices"}, Label: "List Target Devices", ExpectedReach: ReachEngine},
		{ID: "flutter.startDaemon", Menu: "Run", MenuPath: []string{"Run", "Flutter", "Start Flutter Daemon / Launch App"}, Label: "Start Flutter Daemon / Launch App", ExpectedReach: ReachEngine},
		{ID: "flutter.stopDaemon", Menu: "Run", MenuPath: []string{"Run", "Flutter", "Stop Flutter Daemon"}, Label: "Stop Flutter Daemon", ExpectedReach: ReachEngine},
		{ID: "flutter.hotReload", Menu: "Run", MenuPath: []string{"Run", "Flutter Stateful Hot Reload"}, Label: "Flutter Stateful Hot Reload", DefaultShortcut: "Ctrl+\\", ExpectedReach: ReachEngine},
		{ID: "flutter.widgetTree", Menu: "Run", MenuPath: []string{"Run", "Flutter", "Inspect Live Widget Tree"}, Label: "Inspect Live Widget Tree", ExpectedReach: ReachEngine},
		{ID: "flutter.selectWidget", Menu: "Run", MenuPath: []string{"Run", "Flutter", "Select Widget <-> Source"}, Label: "Select Widget <-> Source", ExpectedReach: ReachEngine},
		{ID: "java.toolchains", Menu: "Run", MenuPath: []string{"Run", "Java", "List JDK Toolchains"}, Label: "List JDK Toolchains", ExpectedReach: ReachEngine},
		{ID: "java.setToolchain", Menu: "Run", MenuPath: []string{"Run", "Java", "Switch JDK Toolchain…"}, Label: "Switch JDK Toolchain…", ExpectedReach: ReachEngine},
		{ID: "java.lspStatus", Menu: "Run", MenuPath: []string{"Run", "Java", "Inspect Java Language Server (jdtls)"}, Label: "Inspect Java Language Server (jdtls)", ExpectedReach: ReachEngine},
		{ID: "java.discoverTargets", Menu: "Run", MenuPath: []string{"Run", "Java", "Discover Java Main & JUnit Targets"}, Label: "Discover Java Main & JUnit Targets", ExpectedReach: ReachEngine},
		{ID: "java.runTarget", Menu: "Run", MenuPath: []string{"Run", "Java", "Run Java Main / JUnit Test"}, Label: "Run Java Main / JUnit Test", ExpectedReach: ReachEngine},
		{ID: "java.organizeImports", Menu: "Code", MenuPath: []string{"Code", "Optimize Java Imports"}, Label: "Optimize Java Imports", DefaultShortcut: "Ctrl+Alt+O", ExpectedReach: ReachEngine},
		{ID: "java.gradleTasks", Menu: "Run", MenuPath: []string{"Run", "Java", "Inspect Gradle Tasks & Subprojects"}, Label: "Inspect Gradle Tasks & Subprojects", ExpectedReach: ReachEngine},
		{ID: "java.runGradleTask", Menu: "Run", MenuPath: []string{"Run", "Java", "Run Gradle Task…"}, Label: "Run Gradle Task…", ExpectedReach: ReachEngine},
		{ID: "toolchains.inspect", Menu: "File", MenuPath: []string{"File", "Settings", "SDKs & Build Tools"}, Label: "Inspect SDKs & Build Tools", ExpectedReach: ReachEngine},
		{ID: "toolchains.install", Menu: "File", MenuPath: []string{"File", "Settings", "Download Managed SDK / Build Tool…"}, Label: "Download Managed SDK / Build Tool…", ExpectedReach: ReachEngine},
		{ID: "debug.startDart", Menu: "Run", MenuPath: []string{"Run", "Debug Flutter / Dart Target"}, Label: "Debug Flutter / Dart Target", ExpectedReach: ReachEngine},
		{ID: "debug.setBreakpoint", Menu: "Run", MenuPath: []string{"Run", "Toggle Line Breakpoint"}, Label: "Toggle Line Breakpoint", DefaultShortcut: "Ctrl+F8", ExpectedReach: ReachEngine},
		{ID: "debug.listBreakpoints", Menu: "Run", MenuPath: []string{"Run", "View Breakpoints…"}, Label: "View Breakpoints…", DefaultShortcut: "Ctrl+Shift+F8", ExpectedReach: ReachEngine},
		{ID: "debug.startDelve", Menu: "Run", MenuPath: []string{"Run", "Debug Go Target (Delve)"}, Label: "Debug Go Target (Delve)", DefaultShortcut: "Shift+F9", ExpectedReach: ReachEngine},
		{ID: "debug.inspect", Menu: "Run", MenuPath: []string{"Run", "Inspect Goroutines & Locals"}, Label: "Inspect Goroutines & Locals", ExpectedReach: ReachEngine},
		{ID: "debug.step", Menu: "Run", MenuPath: []string{"Run", "Step / Resume Debugger"}, Label: "Step / Resume Debugger", DefaultShortcut: "F8", ExpectedReach: ReachEngine},

		// VCS & Tools & Help
		{ID: "vcs.status", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Status"}, Label: "Git Status", ExpectedReach: ReachEngine},
		{ID: "vcs.diff", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Show Diff"}, Label: "Show Inline Diff", DefaultShortcut: "Ctrl+D", ExpectedReach: ReachEngine},
		{ID: "vcs.sideBySideDiff", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Side-by-Side Diff"}, Label: "Show Side-by-Side Diff", ExpectedReach: ReachEngine},
		{ID: "vcs.blame", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Annotate with Git Blame"}, Label: "Annotate with Git Blame", ExpectedReach: ReachEngine},
		{ID: "vcs.stashList", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Stashes…"}, Label: "List Git Stashes", ExpectedReach: ReachEngine},
		{ID: "vcs.stashSave", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Stash Changes…"}, Label: "Stash Working Changes…", ExpectedReach: ReachEngine},
		{ID: "vcs.stashPop", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Pop Stash"}, Label: "Pop Latest Git Stash", ExpectedReach: ReachEngine},
		{ID: "vcs.stashDrop", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Drop Stash"}, Label: "Drop Git Stash", ExpectedReach: ReachEngine},
		{ID: "vcs.stage", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Stage / Unstage"}, Label: "Stage File or Hunk", ExpectedReach: ReachEngine},
		{ID: "vcs.rollbackHunk", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Rollback Hunk"}, Label: "Rollback Git Hunk", DefaultShortcut: "Ctrl+Alt+Z", ExpectedReach: ReachEngine},
		{ID: "vcs.commit", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Commit…"}, Label: "Commit Staged Changes…", DefaultShortcut: "Ctrl+K", ExpectedReach: ReachEngine},
		{ID: "vcs.log", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Show Log Graph"}, Label: "Show Git Log Graph", ExpectedReach: ReachEngine},
		{ID: "vcs.branches", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Branches…"}, Label: "List Git Branches…", ExpectedReach: ReachEngine},
		{ID: "vcs.init", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Initialize Git Repository"}, Label: "Initialize Git Repository", ExpectedReach: ReachEngine},
		{ID: "vcs.checkout", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Checkout Branch…"}, Label: "Checkout or Create Branch…", ExpectedReach: ReachEngine},
		{ID: "vcs.merge", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Merge Branch…"}, Label: "Merge Branch into Current…", ExpectedReach: ReachEngine},
		{ID: "vcs.remotes", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Manage Remotes…"}, Label: "Manage Git Remotes…", ExpectedReach: ReachEngine},
		{ID: "vcs.push", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Push…"}, Label: "Push Commits…", DefaultShortcut: "Ctrl+Shift+K", ExpectedReach: ReachEngine},
		{ID: "vcs.pull", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Pull…"}, Label: "Pull from Remote…", DefaultShortcut: "Ctrl+T", ExpectedReach: ReachEngine},
		{ID: "vcs.fetch", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Fetch"}, Label: "Fetch from Remotes", ExpectedReach: ReachEngine},
		{ID: "vcs.clone", Menu: "VCS", MenuPath: []string{"VCS", "Git", "Clone Repository…"}, Label: "Clone Git Repository…", ExpectedReach: ReachEngine},
		{ID: "vcs.localHistory", Menu: "VCS", MenuPath: []string{"VCS", "Local History", "Show History…"}, Label: "Show Local History…", ExpectedReach: ReachEngine},
		{ID: "vcs.localHistoryDiff", Menu: "VCS", MenuPath: []string{"VCS", "Local History", "Compare with Snapshot…"}, Label: "Compare with Snapshot…", ExpectedReach: ReachEngine},
		{ID: "vcs.restoreHistory", Menu: "VCS", MenuPath: []string{"VCS", "Local History", "Restore Snapshot…"}, Label: "Restore Snapshot…", ExpectedReach: ReachEngine},
		{ID: "vcs.threeWayMerge", Menu: "VCS", MenuPath: []string{"VCS", "Resolve Conflicts…"}, Label: "Resolve Conflicts…", ExpectedReach: ReachEngine},
		{ID: "terminal.open", Menu: "Tools", MenuPath: []string{"Tools", "Terminal", "Open Terminal Session"}, Label: "Open Terminal Session", DefaultShortcut: "Alt+F12", ExpectedReach: ReachEngine},
		{ID: "terminal.write", Menu: "Tools", MenuPath: []string{"Tools", "Terminal", "Write Terminal Input"}, Label: "Write Terminal Input", ExpectedReach: ReachEngine},
		{ID: "terminal.read", Menu: "Tools", MenuPath: []string{"Tools", "Terminal", "Read Terminal Output"}, Label: "Read Terminal Output", ExpectedReach: ReachEngine},
		{ID: "terminal.resize", Menu: "Tools", MenuPath: []string{"Tools", "Terminal", "Resize Terminal"}, Label: "Resize Terminal", ExpectedReach: ReachEngine},
		{ID: "terminal.close", Menu: "Tools", MenuPath: []string{"Tools", "Terminal", "Close Terminal Session"}, Label: "Close Terminal Session", ExpectedReach: ReachEngine},
		{ID: "terminal.resolveLink", Menu: "Tools", MenuPath: []string{"Tools", "Terminal", "Jump to Stack Link"}, Label: "Jump to Stack Link", ExpectedReach: ReachEngine},
		{ID: "profile.goBenchmark", Menu: "Run", MenuPath: []string{"Run", "Profile Go Benchmark (pprof)"}, Label: "Profile Go Benchmark (pprof)", ExpectedReach: ReachEngine},
		{ID: "coverage.run", Menu: "Run", MenuPath: []string{"Run", "Run with Coverage"}, Label: "Run with Coverage", ExpectedReach: ReachEngine},
		{ID: "profile.dartTimeline", Menu: "Run", MenuPath: []string{"Run", "Flutter", "Inspect Dart Frame Timeline"}, Label: "Inspect Dart Frame Timeline", ExpectedReach: ReachEngine},
		{ID: "tools.runHttp", Menu: "Tools", MenuPath: []string{"Tools", "HTTP Client", "Run .http Request"}, Label: "Run .http Request", ExpectedReach: ReachEngine},
		{ID: "tools.dbSchema", Menu: "Tools", MenuPath: []string{"Tools", "Database", "Inspect SQLite / Postgres Schema"}, Label: "Inspect SQLite / Postgres Schema", ExpectedReach: ReachEngine},
		{ID: "plugin.validateManifest", Menu: "Tools", MenuPath: []string{"Tools", "Plug-ins", "Validate WebAssembly Plug-in…"}, Label: "Validate WebAssembly Plug-in…", ExpectedReach: ReachEngine},
		{ID: "plugin.install", Menu: "Tools", MenuPath: []string{"Tools", "Plug-ins", "Install WebAssembly Plug-in…"}, Label: "Install WebAssembly Plug-in…", ExpectedReach: ReachEngine},
		{ID: "plugin.list", Menu: "Tools", MenuPath: []string{"Tools", "Plug-ins", "List Installed Plug-ins"}, Label: "List Installed Plug-ins", ExpectedReach: ReachEngine},
		{ID: "plugin.run", Menu: "Tools", MenuPath: []string{"Tools", "Plug-ins", "Run Sandboxed Plug-in"}, Label: "Run Sandboxed Plug-in", ExpectedReach: ReachEngine},
		{ID: "plugin.reload", Menu: "Tools", MenuPath: []string{"Tools", "Plug-ins", "Hot-Reload Plug-in"}, Label: "Hot-Reload Plug-in", ExpectedReach: ReachEngine},
		{ID: "plugin.uninstall", Menu: "Tools", MenuPath: []string{"Tools", "Plug-ins", "Uninstall Plug-in"}, Label: "Uninstall Plug-in", ExpectedReach: ReachEngine},
		{ID: "ai.mcpConfig", Menu: "Tools", MenuPath: []string{"Tools", "AI Integrations", "Register MCP Client…"}, Label: "Register MCP Client…", ExpectedReach: ReachEngine},
		{ID: "i18n.getCatalog", Menu: "View", MenuPath: []string{"View", "Appearance", "Language / Locale…"}, Label: "Language / Locale…", ExpectedReach: ReachEngine},
		{ID: "jobs.list", Menu: "Tools", MenuPath: []string{"Tools", "Background Tasks", "List Background Jobs"}, Label: "List Background Jobs", ExpectedReach: ReachEngine},
		{ID: "jobs.startIndex", Menu: "Tools", MenuPath: []string{"Tools", "Background Tasks", "Reindex Workspace"}, Label: "Reindex Workspace", ExpectedReach: ReachEngine},
		{ID: "jobs.cancel", Menu: "Tools", MenuPath: []string{"Tools", "Background Tasks", "Cancel Background Job"}, Label: "Cancel Background Job", ExpectedReach: ReachEngine},
		{ID: "workspace.inspect", Menu: "Help", MenuPath: []string{"Help", "Inspect Workspace"}, Label: "Inspect Workspace", ExpectedReach: ReachEngine},
		{ID: "session.ping", Menu: "Help", MenuPath: []string{"Help", "Engine Health Ping"}, Label: "Engine Health Ping", ExpectedReach: ReachEngine},
	}
}

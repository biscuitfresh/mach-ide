import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../editor/code_canvas.dart';
import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Mach's IntelliJ-inspired Docking Desktop Shell (`L6`).
///
/// Every user-visible action dispatches through a canonical `CommandId` so the
/// GUI, `mach-cli`, loopback tests, and MCP server stay 100% aligned.
class MachShell extends StatefulWidget {
  const MachShell({
    super.key,
    required this.client,
    required this.initialSnapshot,
    required this.onCycleTheme,
    this.workspaceDir,
  });

  final MachEngineClient client;
  final EditorDisplaySnapshotDto initialSnapshot;
  final VoidCallback onCycleTheme;
  final String? workspaceDir;

  @override
  State<MachShell> createState() => _MachShellState();
}

class _MachShellState extends State<MachShell> {
  bool _showProjectDock = true;
  bool _showBottomDock = true;
  bool _showFlutterInspector = true;
  String _selectedRunConfig = 'Full Stack: Go Engine + Flutter Desktop';
  String _statusMessage = 'Ready · Polyglot Go 1.26 + Flutter 3.44 Workspace';
  late EditorDisplaySnapshotDto _activeSnapshot;

  static const List<String> _runConfigs = <String>[
    'Full Stack: Go Engine + Flutter Desktop',
    'Go Tests (mach.dev) · dlv-dap',
    'Flutter Run (mach_desktop) · dart-dap',
  ];

  @override
  void initState() {
    super.initState();
    _activeSnapshot = widget.initialSnapshot;
    if (widget.client is UnixSocketEngineClient) {
      Future<void>.microtask(_bootstrapFromDaemon);
    }
  }

  Future<void> _bootstrapFromDaemon() async {
    try {
      await widget.client.dispatchCommand('session.ping', const <String, dynamic>{});
      final String? wsDir = widget.workspaceDir;
      if (wsDir != null && wsDir.isNotEmpty) {
        final dynamic opened = await widget.client.dispatchCommand(
          'workspace.open',
          <String, dynamic>{'rootDir': wsDir},
        );
        int symbols = 0;
        if (opened is Map<String, dynamic>) {
          symbols = (opened['indexedSymbols'] as num?)?.toInt() ?? 0;
        }
        final String candidateFile = '$wsDir/engine/session/session.go';
        if (File(candidateFile).existsSync()) {
          await widget.client.dispatchCommand(
            'doc.open',
            <String, dynamic>{'path': candidateFile},
          );
          final dynamic snapRaw = await widget.client.dispatchCommand(
            'editor.displaySnapshot',
            <String, dynamic>{'docId': candidateFile, 'startLine': 0, 'maxLines': 60},
          );
          if (snapRaw is Map<String, dynamic> && mounted) {
            setState(() {
              _activeSnapshot = EditorDisplaySnapshotDto.fromJson(snapRaw);
              _statusMessage = 'Connected to machd · opened $wsDir ($symbols indexed symbols)';
            });
            return;
          }
        }
        if (mounted) {
          setState(() {
            _statusMessage = 'Connected to machd · opened $wsDir ($symbols indexed symbols)';
          });
        }
      } else if (mounted) {
        setState(() {
          _statusMessage = 'Connected to machd over Unix domain socket';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusMessage = 'machd bootstrap failed: $err';
        });
      }
    }
  }

  Future<void> _invokeCommand(String commandId, [Map<String, dynamic>? params]) async {
    switch (commandId) {
      case 'window.toggleProjectDock':
        setState(() => _showProjectDock = !_showProjectDock);
        return;
      case 'window.toggleRunDock':
        setState(() => _showBottomDock = !_showBottomDock);
        return;
      case 'window.toggleFlutterInspector':
        setState(() => _showFlutterInspector = !_showFlutterInspector);
        return;
      case 'window.cycleTheme':
        widget.onCycleTheme();
        return;
      case 'navigate.searchEverywhere':
        await _openSearchEverywhereDialog();
        return;
    }

    try {
      final dynamic result = await widget.client.dispatchCommand(
        commandId,
        params ?? const <String, dynamic>{},
      );
      if (!mounted) return;
      setState(() {
        _statusMessage = 'Executed $commandId → $result';
      });
    } catch (err) {
      if (!mounted) return;
      setState(() {
        _statusMessage = '$commandId failed: $err';
      });
    }
  }

  Future<void> _openSearchEverywhereDialog() async {
    final MachTokens tokens = MachTokens.of(context);
    final List<(String, String, String)> catalogActions = <(String, String, String)>[
      ('workspace.inspect', 'Inspect Polyglot Workspace', 'Engine'),
      ('go.discoverTargets', 'Discover Go Tests & Subtests', 'Go'),
      ('flutter.hotReload', 'Flutter Stateful Hot Reload', 'Flutter'),
      ('window.cycleTheme', 'Switch Appearance Theme', 'Ctrl+`'),
      ('window.toggleProjectDock', 'Toggle Project Tool Window', 'Alt+1'),
      ('window.toggleFlutterInspector', 'Toggle Flutter Inspector', 'Inspector'),
    ];

    final String? chosen = await showDialog<String>(
      context: context,
      builder: (BuildContext dialogCtx) {
        return Dialog(
          backgroundColor: tokens.panelBg,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            side: BorderSide(color: tokens.borderSubtle),
          ),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 560, maxHeight: 360),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Text(
                    'Search Everywhere — Classes · Symbols · Actions',
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontWeight: FontWeight.w600,
                      fontSize: 13,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Divider(color: tokens.borderSubtle, height: 1),
                  Expanded(
                    child: ListView.builder(
                      itemCount: catalogActions.length,
                      itemBuilder: (BuildContext ctx, int index) {
                        final (String id, String label, String badge) =
                            catalogActions[index];
                        return ListTile(
                          dense: true,
                          title: Text(label, style: TextStyle(color: tokens.textPrimary)),
                          subtitle: Text(id, style: TextStyle(color: tokens.textSecondary, fontSize: 11)),
                          trailing: Text(badge, style: TextStyle(color: tokens.accent, fontSize: 11)),
                          onTap: () => Navigator.of(dialogCtx).pop(id),
                        );
                      },
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );

    if (chosen != null && mounted) {
      await _invokeCommand(chosen);
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return CallbackShortcuts(
      bindings: <ShortcutActivator, VoidCallback>{
        const SingleActivator(LogicalKeyboardKey.keyA, control: true, shift: true): () =>
            _invokeCommand('navigate.searchEverywhere'),
        const SingleActivator(LogicalKeyboardKey.digit1, alt: true): () =>
            _invokeCommand('window.toggleProjectDock'),
        const SingleActivator(LogicalKeyboardKey.digit4, alt: true): () =>
            _invokeCommand('window.toggleRunDock'),
      },
      child: Focus(
        autofocus: true,
        child: Scaffold(
          backgroundColor: tokens.headerBg,
          body: Column(
            children: <Widget>[
              _buildTopHeaderBar(tokens),
              Expanded(
                child: Row(
                  children: <Widget>[
                    _buildLeftStripe(tokens),
                    if (_showProjectDock) _buildProjectToolWindow(tokens),
                    Expanded(
                      child: Column(
                        children: <Widget>[
                          _buildEditorTabs(tokens),
                          Expanded(
                            child: Padding(
                              padding: const EdgeInsets.symmetric(horizontal: 4),
                              child: ClipRRect(
                                borderRadius: BorderRadius.circular(tokens.cornerRadius),
                                child: CodeCanvas(
                                  snapshot: _activeSnapshot,
                                  tokens: tokens,
                                ),
                              ),
                            ),
                          ),
                          if (_showBottomDock) _buildBottomRunDock(tokens),
                        ],
                      ),
                    ),
                    if (_showFlutterInspector) _buildFlutterInspectorDock(tokens),
                  ],
                ),
              ),
              _buildStatusBar(tokens),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildTopHeaderBar(MachTokens tokens) {
    return Container(
      height: 42,
      padding: const EdgeInsets.symmetric(horizontal: 10),
      decoration: BoxDecoration(
        color: tokens.headerBg,
        border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
      ),
      child: Row(
        children: <Widget>[
          Icon(Icons.bolt, size: 18, color: tokens.accent),
          const SizedBox(width: 6),
          Text(
            'Mach',
            style: TextStyle(
              color: tokens.textPrimary,
              fontWeight: FontWeight.w700,
              fontSize: 13,
            ),
          ),
          const SizedBox(width: 12),
          Text(
            'ide  [mach.dev · Go 1.26 + Flutter 3.44]',
            style: TextStyle(color: tokens.textSecondary, fontSize: 12),
          ),
          const Spacer(),
          DropdownButtonHideUnderline(
            child: DropdownButton<String>(
              value: _selectedRunConfig,
              dropdownColor: tokens.panelBg,
              style: TextStyle(color: tokens.textPrimary, fontSize: 12),
              items: _runConfigs
                  .map(
                    (String cfg) => DropdownMenuItem<String>(
                      value: cfg,
                      child: Text(cfg),
                    ),
                  )
                  .toList(growable: false),
              onChanged: (String? next) {
                if (next != null) {
                  setState(() => _selectedRunConfig = next);
                }
              },
            ),
          ),
          const SizedBox(width: 6),
          IconButton(
            tooltip: 'Run Selected Configuration',
            icon: Icon(Icons.play_arrow, size: 18, color: tokens.runGreen),
            onPressed: () => _invokeCommand('run.listConfigurations'),
          ),
          IconButton(
            tooltip: 'Flutter Stateful Hot Reload (Ctrl+\\)',
            icon: Icon(Icons.electric_bolt, size: 17, color: tokens.accent),
            onPressed: () => _invokeCommand('flutter.hotReload'),
          ),
          IconButton(
            tooltip: 'Search Everywhere (Ctrl+Shift+A)',
            icon: Icon(Icons.search, size: 18, color: tokens.textPrimary),
            onPressed: () => _invokeCommand('navigate.searchEverywhere'),
          ),
          IconButton(
            tooltip: 'Switch Theme (${tokens.displayName})',
            icon: Icon(Icons.palette_outlined, size: 17, color: tokens.textSecondary),
            onPressed: () => _invokeCommand('window.cycleTheme'),
          ),
        ],
      ),
    );
  }

  Widget _buildLeftStripe(MachTokens tokens) {
    return Container(
      width: 36,
      decoration: BoxDecoration(
        color: tokens.headerBg,
        border: Border(right: BorderSide(color: tokens.borderSubtle)),
      ),
      child: Column(
        children: <Widget>[
          IconButton(
            tooltip: 'Project (Alt+1)',
            icon: Icon(
              Icons.folder_outlined,
              size: 17,
              color: _showProjectDock ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _invokeCommand('window.toggleProjectDock'),
          ),
          IconButton(
            tooltip: 'Run & Problems (Alt+4)',
            icon: Icon(
              Icons.terminal,
              size: 17,
              color: _showBottomDock ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _invokeCommand('window.toggleRunDock'),
          ),
          IconButton(
            tooltip: 'Flutter Widget Inspector',
            icon: Icon(
              Icons.widgets_outlined,
              size: 17,
              color: _showFlutterInspector ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _invokeCommand('window.toggleFlutterInspector'),
          ),
        ],
      ),
    );
  }

  Widget _buildProjectToolWindow(MachTokens tokens) {
    const List<(String, String)> entries = <(String, String)>[
      ('mach.dev  [go.module · Go 1.26.5]', 'engine/'),
      ('  L0 text · vfs · protocol', 'zero deps'),
      ('  L1 doc · project', 'snapshots'),
      ('  L2 ops · syntax · index · vcs', 'stubs'),
      ('  L3 langgo · langflutter · dap', 'toolchains'),
      ('  L4 editorview · runengine · plugins', 'planner'),
      ('  L5 session · catalog', 'commands'),
      ('  L6 automation (machd + MCP)', 'rpc'),
      ('mach_desktop  [flutter.app · Impeller]', 'apps/mach_desktop/'),
    ];
    return Container(
      width: 250,
      margin: const EdgeInsets.all(4),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            'PROJECT — POLYGLOT MODULES',
            style: TextStyle(
              color: tokens.textSecondary,
              fontSize: 11,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 8),
          Expanded(
            child: ListView.builder(
              itemCount: entries.length,
              itemBuilder: (BuildContext ctx, int i) {
                final (String title, String badge) = entries[i];
                return Padding(
                  padding: const EdgeInsets.symmetric(vertical: 3),
                  child: Row(
                    children: <Widget>[
                      Expanded(
                        child: Text(
                          title,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                        ),
                      ),
                      Text(
                        badge,
                        style: TextStyle(color: tokens.textSecondary, fontSize: 10),
                      ),
                    ],
                  ),
                );
              },
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildEditorTabs(MachTokens tokens) {
    return Container(
      height: 34,
      padding: const EdgeInsets.symmetric(horizontal: 8),
      alignment: Alignment.centerLeft,
      child: Row(
        children: <Widget>[
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
            decoration: BoxDecoration(
              color: tokens.panelBg,
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
              border: Border.all(color: tokens.borderSubtle),
            ),
            child: Text(
              _activeSnapshot.path,
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 12,
                fontWeight: FontWeight.w500,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildBottomRunDock(MachTokens tokens) {
    return Container(
      height: 110,
      margin: const EdgeInsets.all(4),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            'RUN · PROBLEMS · LOCAL HISTORY',
            style: TextStyle(
              color: tokens.textSecondary,
              fontSize: 11,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 6),
          Expanded(
            child: SingleChildScrollView(
              child: Text(
                _statusMessage,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontFamily: 'monospace',
                  fontSize: 12,
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildFlutterInspectorDock(MachTokens tokens) {
    return Container(
      width: 230,
      margin: const EdgeInsets.all(4),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            'FLUTTER WIDGET INSPECTOR',
            style: TextStyle(
              color: tokens.textSecondary,
              fontSize: 11,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 8),
          Text(
            'MachApp\n └─ MachShell\n     └─ CodeCanvas (LeafRenderBox)\n         └─ ParagraphBuilder @ 120Hz',
            style: TextStyle(
              color: tokens.textPrimary,
              fontFamily: 'monospace',
              fontSize: 11.5,
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildStatusBar(MachTokens tokens) {
    final String connLabel = widget.client.isConnectedToDaemon
        ? 'machd: connected (unix-rpc)'
        : 'machd: standalone preview';
    return Container(
      height: 24,
      padding: const EdgeInsets.symmetric(horizontal: 10),
      decoration: BoxDecoration(
        color: tokens.statusBarBg,
        border: Border(top: BorderSide(color: tokens.borderSubtle)),
      ),
      child: Row(
        children: <Widget>[
          Text(connLabel, style: TextStyle(color: tokens.textSecondary, fontSize: 11)),
          const Spacer(),
          Text(
            'Theme: ${tokens.displayName}  ·  Ln ${_activeSnapshot.activeLine + 1}  ·  UTF-8  ·  Go / Flutter',
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
        ],
      ),
    );
  }
}

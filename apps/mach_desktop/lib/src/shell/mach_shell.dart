import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../editor/interactive_editor.dart';
import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'dock_splitter.dart';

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
  DockLayoutDto _layout = const DockLayoutDto();
  String _selectedRunConfig = 'Full Stack: Go Engine + Flutter Desktop';
  String _statusMessage = 'Ready · Polyglot Go 1.26 + Flutter 3.44 Workspace';
  late EditorDisplaySnapshotDto _activeSnapshot;
  bool _softWrapEnabled = false;

  static const List<String> _runConfigs = <String>[
    'Full Stack: Go Engine + Flutter Desktop',
    'Go Tests (mach.dev) · dlv-dap',
    'Flutter Run (mach_desktop) · dart-dap',
  ];

  static const List<(String, String, String)> _projectEntries = <(String, String, String)>[
    ('engine/session/session.go', 'L5 session · commands', 'engine/session/session.go'),
    ('engine/editorview/editorview.go', 'L4 display planner', 'engine/editorview/editorview.go'),
    ('engine/text/rope.go', 'L0 chunked B-tree rope', 'engine/text/rope.go'),
    ('engine/syntax/parser.go', 'L2 gotreesitter CST', 'engine/syntax/parser.go'),
    ('engine/index/trigram.go', 'L2 stub + trigram index', 'engine/index/trigram.go'),
    ('apps/mach_desktop/lib/src/editor/code_canvas.dart', 'L6 120Hz CodeCanvas', 'apps/mach_desktop/lib/src/editor/code_canvas.dart'),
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
        final dynamic layoutRaw = await widget.client.dispatchCommand(
          'workspace.getDockLayout',
          const <String, dynamic>{},
        );
        if (layoutRaw is Map<String, dynamic> && mounted) {
          setState(() {
            _layout = DockLayoutDto.fromJson(layoutRaw);
          });
        }
        final String candidateFile = '$wsDir/engine/session/session.go';
        if (File(candidateFile).existsSync()) {
          await _openWorkspaceFile(candidateFile);
          if (mounted) {
            setState(() {
              _statusMessage = 'Connected to machd · opened $wsDir ($symbols indexed symbols)';
            });
          }
          return;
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

  Future<void> _openWorkspaceFile(String path) async {
    try {
      await widget.client.dispatchCommand('doc.open', <String, dynamic>{'path': path});
      final dynamic snapRaw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{'docId': path, 'startLine': 0, 'maxLines': 80},
      );
      if (snapRaw is Map<String, dynamic> && mounted) {
        setState(() {
          _activeSnapshot = EditorDisplaySnapshotDto.fromJson(snapRaw);
          _statusMessage = 'Opened $path';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusMessage = 'Failed to open $path: $err';
        });
      }
    }
  }

  Future<void> _updateLayout(DockLayoutDto next, {bool persist = true}) async {
    setState(() => _layout = next);
    if (!persist) return;
    try {
      await widget.client.dispatchCommand('workspace.setDockLayout', next.toJson());
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'workspace.setDockLayout failed: $err');
      }
    }
  }

  void _toggleDetachPanel(String panelId) {
    final List<String> detached = List<String>.from(_layout.detachedPanels);
    if (detached.contains(panelId)) {
      detached.remove(panelId);
    } else {
      detached.add(panelId);
    }
    _updateLayout(_layout.copyWith(detachedPanels: detached));
  }

  Future<void> _toggleSoftWrap() async {
    final bool nextWrap = !_softWrapEnabled;
    final int wrapCol = nextWrap ? 80 : 0;
    try {
      // Fetch existing preferences first when talking to machd so we preserve all fields.
      if (widget.client.isConnectedToDaemon) {
        final dynamic cur = await widget.client.dispatchCommand('prefs.get', const <String, dynamic>{});
        if (cur is Map<String, dynamic>) {
          final Map<String, dynamic> updated = Map<String, dynamic>.from(cur);
          updated['softWrapColumn'] = wrapCol;
          await widget.client.dispatchCommand('prefs.set', updated);
        }
      } else {
        await widget.client.dispatchCommand('prefs.set', <String, dynamic>{'softWrapColumn': wrapCol});
      }
      final dynamic snapRaw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'startLine': _activeSnapshot.startLine,
          'maxLines': 80,
        },
      );
      if (mounted) {
        setState(() {
          _softWrapEnabled = nextWrap;
          if (snapRaw is Map<String, dynamic>) {
            _activeSnapshot = EditorDisplaySnapshotDto.fromJson(snapRaw);
          }
          _statusMessage = nextWrap ? 'Soft wrap enabled (80 cols)' : 'Soft wrap disabled';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Toggle soft wrap failed: $err');
      }
    }
  }

  Future<void> _invokeCommand(String commandId, [Map<String, dynamic>? params]) async {
    switch (commandId) {
      case 'window.toggleProjectDock':
        await _updateLayout(_layout.copyWith(showProject: !_layout.showProject));
        return;
      case 'window.toggleRunDock':
        await _updateLayout(_layout.copyWith(showBottom: !_layout.showBottom));
        return;
      case 'window.toggleFlutterInspector':
        await _updateLayout(
          _layout.copyWith(showFlutterInspector: !_layout.showFlutterInspector),
        );
        return;
      case 'window.splitEditorVertical':
        final String nextMode =
            _layout.editorSplitMode == 'vertical' ? 'single' : 'vertical';
        await _updateLayout(_layout.copyWith(editorSplitMode: nextMode));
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
      ('window.splitEditorVertical', 'Split Editor Vertically', 'Ctrl+Shift+\\'),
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
                          subtitle: Text(
                            id,
                            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                          ),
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
    final bool inspectorDetached = _layout.isDetached('flutterInspector');
    final bool runDetached = _layout.isDetached('run');

    return CallbackShortcuts(
      bindings: <ShortcutActivator, VoidCallback>{
        const SingleActivator(LogicalKeyboardKey.keyA, control: true, shift: true): () =>
            _invokeCommand('navigate.searchEverywhere'),
        const SingleActivator(LogicalKeyboardKey.digit1, alt: true): () =>
            _invokeCommand('window.toggleProjectDock'),
        const SingleActivator(LogicalKeyboardKey.digit4, alt: true): () =>
            _invokeCommand('window.toggleRunDock'),
        const SingleActivator(LogicalKeyboardKey.backslash, control: true, shift: true): () =>
            _invokeCommand('window.splitEditorVertical'),
      },
      child: FocusScope(
        child: Scaffold(
          backgroundColor: tokens.headerBg,
          body: Stack(
            children: <Widget>[
              Column(
                children: <Widget>[
                  _buildTopHeaderBar(tokens),
                  Expanded(
                    child: Row(
                      children: <Widget>[
                        _buildLeftStripe(tokens),
                        if (_layout.showProject) ...<Widget>[
                          _buildProjectToolWindow(tokens),
                          DockSplitter(
                            axis: Axis.vertical,
                            onDelta: (double dx) => _updateLayout(
                              _layout.copyWith(leftWidth: _layout.leftWidth + dx),
                              persist: false,
                            ),
                            onDragEnd: () => _updateLayout(_layout),
                          ),
                        ],
                        Expanded(
                          child: Column(
                            children: <Widget>[
                              _buildEditorTabs(tokens),
                              Expanded(
                                child: _buildEditorArea(tokens),
                              ),
                              if (_layout.showBottom && !runDetached) ...<Widget>[
                                DockSplitter(
                                  axis: Axis.horizontal,
                                  onDelta: (double dy) => _updateLayout(
                                    _layout.copyWith(bottomHeight: _layout.bottomHeight - dy),
                                    persist: false,
                                  ),
                                  onDragEnd: () => _updateLayout(_layout),
                                ),
                                _buildBottomRunDock(tokens),
                              ],
                            ],
                          ),
                        ),
                        if (_layout.showFlutterInspector && !inspectorDetached) ...<Widget>[
                          DockSplitter(
                            axis: Axis.vertical,
                            onDelta: (double dx) => _updateLayout(
                              _layout.copyWith(rightWidth: _layout.rightWidth - dx),
                              persist: false,
                            ),
                            onDragEnd: () => _updateLayout(_layout),
                          ),
                          _buildFlutterInspectorDock(tokens),
                        ],
                      ],
                    ),
                  ),
                  _buildStatusBar(tokens),
                ],
              ),
              if (_layout.showFlutterInspector && inspectorDetached)
                FloatingToolWindow(
                  title: 'Flutter Widget Inspector',
                  initialOffset: const Offset(960, 72),
                  width: _layout.rightWidth,
                  height: 260,
                  onRedock: () => _toggleDetachPanel('flutterInspector'),
                  child: _buildFlutterInspectorBody(tokens),
                ),
              if (_layout.showBottom && runDetached)
                FloatingToolWindow(
                  title: 'Run · Problems · Local History',
                  initialOffset: const Offset(340, 540),
                  width: 520,
                  height: _layout.bottomHeight + 40,
                  onRedock: () => _toggleDetachPanel('run'),
                  child: _buildBottomRunBody(tokens),
                ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildEditorArea(MachTokens tokens) {
    Widget buildPane(String paneKey) {
      return Padding(
        padding: const EdgeInsets.symmetric(horizontal: 4),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          child: InteractiveCodeEditor(
            key: ValueKey<String>(paneKey),
            client: widget.client,
            snapshot: _activeSnapshot,
            onSnapshotUpdated: (EditorDisplaySnapshotDto next) {
              setState(() => _activeSnapshot = next);
            },
            onStatusMessage: (String msg) {
              setState(() => _statusMessage = msg);
            },
          ),
        ),
      );
    }

    if (_layout.editorSplitMode == 'vertical') {
      return Row(
        children: <Widget>[
          Expanded(child: buildPane('editor-primary')),
          Container(width: 1, color: tokens.borderSubtle),
          Expanded(child: buildPane('editor-secondary')),
        ],
      );
    }
    return buildPane('editor-primary');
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
            tooltip: 'Split Editor Vertically (Ctrl+Shift+\\)',
            icon: Icon(
              Icons.vertical_split_outlined,
              size: 17,
              color: _layout.editorSplitMode == 'vertical'
                  ? tokens.accent
                  : tokens.textSecondary,
            ),
            onPressed: () => _invokeCommand('window.splitEditorVertical'),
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
              color: _layout.showProject ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _invokeCommand('window.toggleProjectDock'),
          ),
          IconButton(
            tooltip: 'Run & Problems (Alt+4)',
            icon: Icon(
              Icons.terminal,
              size: 17,
              color: _layout.showBottom ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _invokeCommand('window.toggleRunDock'),
          ),
          IconButton(
            tooltip: 'Flutter Widget Inspector',
            icon: Icon(
              Icons.widgets_outlined,
              size: 17,
              color: _layout.showFlutterInspector ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _invokeCommand('window.toggleFlutterInspector'),
          ),
        ],
      ),
    );
  }

  Widget _buildProjectToolWindow(MachTokens tokens) {
    return Container(
      width: _layout.leftWidth,
      margin: const EdgeInsets.fromLTRB(4, 4, 0, 4),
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
              itemCount: _projectEntries.length,
              itemBuilder: (BuildContext ctx, int i) {
                final (String title, String badge, String relPath) = _projectEntries[i];
                final bool isOpen = _activeSnapshot.path.endsWith(relPath);
                return InkWell(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  onTap: () {
                    final String? wsDir = widget.workspaceDir;
                    if (wsDir != null && wsDir.isNotEmpty) {
                      _openWorkspaceFile('$wsDir/$relPath');
                    } else {
                      setState(() => _statusMessage = 'Preview file selected: $relPath');
                    }
                  },
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
                    decoration: BoxDecoration(
                      color: isOpen ? tokens.activeLineBg : Colors.transparent,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text(
                          title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontSize: 11.5,
                            fontWeight: isOpen ? FontWeight.w600 : FontWeight.w400,
                          ),
                        ),
                        Text(
                          badge,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(color: tokens.textSecondary, fontSize: 10),
                        ),
                      ],
                    ),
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
    final String dirtyDot = _activeSnapshot.dirty ? ' ●' : '';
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
              '${_activeSnapshot.path}$dirtyDot',
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 12,
                fontWeight: FontWeight.w500,
              ),
            ),
          ),
          const Spacer(),
          TextButton.icon(
            onPressed: _toggleSoftWrap,
            style: TextButton.styleFrom(
              foregroundColor: _softWrapEnabled ? tokens.accent : tokens.textSecondary,
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              minimumSize: Size.zero,
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            ),
            icon: const Icon(Icons.wrap_text, size: 14),
            label: Text(
              _softWrapEnabled ? 'Wrap: 80' : 'Wrap: Off',
              style: const TextStyle(fontSize: 11),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildBottomRunDock(MachTokens tokens) {
    return Container(
      height: _layout.bottomHeight,
      margin: const EdgeInsets.fromLTRB(4, 0, 4, 4),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Text(
                'RUN · PROBLEMS · LOCAL HISTORY',
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontSize: 11,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const Spacer(),
              IconButton(
                tooltip: 'Detach Run Dock',
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 22, minHeight: 22),
                icon: Icon(Icons.open_in_new, size: 14, color: tokens.textSecondary),
                onPressed: () => _toggleDetachPanel('run'),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Expanded(child: _buildBottomRunBody(tokens)),
        ],
      ),
    );
  }

  Widget _buildBottomRunBody(MachTokens tokens) {
    return SingleChildScrollView(
      child: Text(
        _statusMessage,
        style: TextStyle(
          color: tokens.textPrimary,
          fontFamily: 'monospace',
          fontSize: 12,
        ),
      ),
    );
  }

  Widget _buildFlutterInspectorDock(MachTokens tokens) {
    return Container(
      width: _layout.rightWidth,
      margin: const EdgeInsets.fromLTRB(0, 4, 4, 4),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(
                child: Text(
                  'FLUTTER WIDGET INSPECTOR',
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: tokens.textSecondary,
                    fontSize: 11,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              IconButton(
                tooltip: 'Detach Flutter Inspector',
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 22, minHeight: 22),
                icon: Icon(Icons.open_in_new, size: 14, color: tokens.textSecondary),
                onPressed: () => _toggleDetachPanel('flutterInspector'),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Expanded(child: _buildFlutterInspectorBody(tokens)),
        ],
      ),
    );
  }

  Widget _buildFlutterInspectorBody(MachTokens tokens) {
    return Text(
      'MachApp\n'
      ' └─ MachShell (Split: ${_layout.editorSplitMode})\n'
      '     └─ InteractiveCodeEditor (IME)\n'
      '         └─ CodeCanvas (LeafRenderBox)\n'
      '             └─ ParagraphBuilder @ 120Hz',
      style: TextStyle(
        color: tokens.textPrimary,
        fontFamily: 'monospace',
        fontSize: 11.5,
      ),
    );
  }

  Widget _buildStatusBar(MachTokens tokens) {
    final String connLabel = widget.client.isConnectedToDaemon
        ? 'machd: connected (unix-rpc)'
        : 'machd: standalone preview';
    final int carets =
        _activeSnapshot.selections.isEmpty ? 1 : _activeSnapshot.selections.length;
    final int activeCol = _activeSnapshot.selections.isNotEmpty
        ? _activeSnapshot.selections.first.headCol + 1
        : 1;
    final String caretLabel = carets > 1 ? '$carets carets' : 'Ln ${_activeSnapshot.activeLine + 1}, Col $activeCol';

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
            'Theme: ${tokens.displayName}  ·  $caretLabel  ·  UTF-8  ·  Go / Flutter',
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
        ],
      ),
    );
  }
}

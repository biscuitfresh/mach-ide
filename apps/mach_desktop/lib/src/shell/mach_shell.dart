import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../editor/interactive_editor.dart';
import '../i18n/mach_l10n.dart';
import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'dock_splitter.dart';
import 'keymap_dialog.dart';
import 'plugins_ai_dialog.dart';
import 'three_way_merge_dialog.dart';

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
    this.zoom = 1.0,
    this.defaultZoom = 1.0,
    this.onZoomChanged,
  });

  final MachEngineClient client;
  final EditorDisplaySnapshotDto initialSnapshot;
  final VoidCallback onCycleTheme;
  final String? workspaceDir;
  final double zoom;
  final double defaultZoom;
  final ValueChanged<double>? onZoomChanged;

  @override
  State<MachShell> createState() => MachShellState();
}

class MachShellState extends State<MachShell> {
  DockLayoutDto _layout = const DockLayoutDto();
  KeymapProfileDto? _keymapProfile;
  List<JobInfoDto> _jobs = const <JobInfoDto>[];
  String _bottomTab = 'run'; // 'run' | 'problems' | 'debug' | 'polyglot' | 'git' | 'terminal' | 'profiler' | 'tools'
  String _problemsSummary = 'Problems: 0 errors, 0 warnings across open buffers';
  String _debugSummary = 'Delve / Dart DAP: idle (click Debug to launch adapter)';
  String _polyglotSummary = 'Polyglot Bridge: click POLYGLOT to inspect Go <-> Flutter links';
  List<Map<String, dynamic>> _polyglotEdges = const <Map<String, dynamic>>[];
  String _gitBranch = '';
  int _gitConflicts = 0;
  List<Map<String, dynamic>> _gitFiles = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _gitCommits = const <Map<String, dynamic>>[];
  String _gitSummary = 'Git: click GIT to inspect branch, changed files, and 3-way conflicts';
  String _terminalSessionId = '';
  List<Map<String, dynamic>> _terminalLines = const <Map<String, dynamic>>[];
  Timer? _terminalPollTimer;
  final TextEditingController _terminalInputController = TextEditingController();
  final FocusNode _terminalInputFocus = FocusNode();
  String _profilerSummary = 'Profiler: run Go pprof flamegraph, Go/Flutter coverage gutters, or Dart frame timeline';
  List<Map<String, dynamic>> _flameFrames = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _timelineFrames = const <Map<String, dynamic>>[];
  String _toolsSummary = 'HTTP & DB Tools: execute .http requests or browse SQLite / Postgres schemas';
  List<Map<String, dynamic>> _dbTables = const <Map<String, dynamic>>[];
  bool _vimEnabled = false;
  String _vimMode = 'normal';
  MachL10n _l10n = const MachL10n();
  bool _compoundRunning = false;
  Timer? _logPollTimer;
  bool _vmInspectorAttached = false;
  WidgetInspectorNodeDto? _liveWidgetRoot;
  List<FlutterDeviceDto> _flutterDevices = const <FlutterDeviceDto>[];
  String _selectedRunConfig = 'Full Stack: Go Engine + Flutter Desktop';
  String _statusMessage = 'Ready · Polyglot Go 1.26 + Flutter 3.44 Workspace';
  late EditorDisplaySnapshotDto _activeSnapshot;
  bool _softWrapEnabled = false;

  String get activeDocPath => _activeSnapshot.path;
  String get editorSplitMode => _layout.editorSplitMode;

  List<String> _runConfigs = <String>[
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
    } else {
      Future<void>.microtask(_loadKeymapAndJobs);
    }
  }

  @override
  void dispose() {
    _logPollTimer?.cancel();
    _terminalPollTimer?.cancel();
    _terminalInputController.dispose();
    _terminalInputFocus.dispose();
    super.dispose();
  }

  Future<void> _loadKeymapAndJobs() async {
    try {
      final dynamic kmRaw =
          await widget.client.dispatchCommand('keymap.get', const <String, dynamic>{});
      final dynamic jobsRaw =
          await widget.client.dispatchCommand('jobs.list', const <String, dynamic>{});
      if (!mounted) return;
      setState(() {
        if (kmRaw is Map<String, dynamic>) {
          _keymapProfile = KeymapProfileDto.fromJson(kmRaw);
        }
        if (jobsRaw is Map<String, dynamic>) {
          final List<dynamic> list = jobsRaw['jobs'] as List<dynamic>? ?? const <dynamic>[];
          _jobs = list
              .whereType<Map<String, dynamic>>()
              .map(JobInfoDto.fromJson)
              .toList(growable: false);
        }
      });
    } catch (_) {}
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
          final List<dynamic> rawCfgs =
              opened['runConfigurations'] as List<dynamic>? ?? const <dynamic>[];
          final List<String> names = rawCfgs
              .whereType<Map<String, dynamic>>()
              .map((Map<String, dynamic> c) => (c['name'] as String?) ?? '')
              .where((String n) => n.isNotEmpty)
              .toList(growable: false);
          if (names.isNotEmpty && mounted) {
            setState(() {
              _runConfigs = names;
              if (!_runConfigs.contains(_selectedRunConfig)) {
                _selectedRunConfig = _runConfigs.last;
              }
            });
          }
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
        await _loadKeymapAndJobs();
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
        await _loadKeymapAndJobs();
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

  /// Synthetic keyboard entry point used by [UiControlBridge] (`ui.key`).
  Future<Map<String, dynamic>> dispatchSyntheticKey({
    required String key,
    bool ctrl = false,
    bool shift = false,
    bool alt = false,
    bool meta = false,
    String? text,
  }) async {
    if (text != null && text.isNotEmpty) {
      await widget.client.dispatchCommand(
        'editor.typeText',
        <String, dynamic>{'docId': _activeSnapshot.docId, 'text': text},
      );
      await _refreshActiveSnapshot();
      return <String, dynamic>{
        'handled': true,
        'action': 'editor.typeText',
        'revision': _activeSnapshot.revision,
      };
    }

    final String shortcut = _formatShortcut(
      key: key,
      ctrl: ctrl,
      shift: shift,
      alt: alt,
      meta: meta,
    );
    final String? matchedAction = _resolveShortcutAction(shortcut);
    if (matchedAction != null) {
      await _invokeCommand(matchedAction);
      return <String, dynamic>{
        'handled': true,
        'shortcut': shortcut,
        'action': matchedAction,
      };
    }

    final String lowerKey = key.toLowerCase();
    if (lowerKey == 'backspace') {
      await widget.client.dispatchCommand(
        'editor.backspace',
        <String, dynamic>{'docId': _activeSnapshot.docId},
      );
      await _refreshActiveSnapshot();
      return <String, dynamic>{'handled': true, 'action': 'editor.backspace'};
    }
    if (lowerKey == 'enter') {
      await widget.client.dispatchCommand(
        'editor.typeText',
        <String, dynamic>{'docId': _activeSnapshot.docId, 'text': '\n'},
      );
      await _refreshActiveSnapshot();
      return <String, dynamic>{'handled': true, 'action': 'editor.typeText'};
    }
    if (!ctrl && !alt && !meta && key.length == 1) {
      await widget.client.dispatchCommand(
        'editor.typeText',
        <String, dynamic>{'docId': _activeSnapshot.docId, 'text': key},
      );
      await _refreshActiveSnapshot();
      return <String, dynamic>{
        'handled': true,
        'action': 'editor.typeText',
        'revision': _activeSnapshot.revision,
      };
    }
    return <String, dynamic>{'handled': false, 'shortcut': shortcut};
  }

  /// Synthetic click/action entry point used by [UiControlBridge] (`ui.click`).
  Future<Map<String, dynamic>> dispatchSyntheticClick({
    double? x,
    double? y,
    String? tooltip,
    String? label,
  }) async {
    final String target = (tooltip ?? label ?? '').toLowerCase();
    if (target.contains('split editor')) {
      await _invokeCommand('window.splitEditorVertical');
      return <String, dynamic>{'clicked': true, 'action': 'window.splitEditorVertical'};
    }
    if (target.contains('keymap')) {
      await _invokeCommand('window.openKeymap');
      return <String, dynamic>{'clicked': true, 'action': 'window.openKeymap'};
    }
    if (target.contains('hot reload')) {
      await _invokeCommand('flutter.hotReload');
      return <String, dynamic>{'clicked': true, 'action': 'flutter.hotReload'};
    }
    if (target.contains('project')) {
      await _invokeCommand('window.toggleProjectDock');
      return <String, dynamic>{'clicked': true, 'action': 'window.toggleProjectDock'};
    }
    return <String, dynamic>{'clicked': false, 'target': target};
  }

  String _formatShortcut({
    required String key,
    required bool ctrl,
    required bool shift,
    required bool alt,
    required bool meta,
  }) {
    final List<String> parts = <String>[];
    if (ctrl) parts.add('Ctrl');
    if (meta) parts.add('Meta');
    if (alt) parts.add('Alt');
    if (shift) parts.add('Shift');
    parts.add(key.length == 1 ? key.toUpperCase() : key);
    return parts.join('+');
  }

  String? _resolveShortcutAction(String shortcut) {
    final KeymapProfileDto? profile = _keymapProfile;
    if (profile == null) return null;
    final String norm = shortcut.toLowerCase();
    for (final KeyBindingDto b in profile.bindings) {
      if (b.shortcut.toLowerCase() == norm) {
        return b.actionId;
      }
    }
    return null;
  }

  Future<void> _refreshActiveSnapshot() async {
    final dynamic snapRaw = await widget.client.dispatchCommand(
      'editor.displaySnapshot',
      <String, dynamic>{
        'docId': _activeSnapshot.docId,
        'startLine': _activeSnapshot.startLine,
        'maxLines': 120,
      },
    );
    if (snapRaw is Map<String, dynamic> && mounted) {
      setState(() => _activeSnapshot = EditorDisplaySnapshotDto.fromJson(snapRaw));
    }
  }

  Future<void> _openWorkspaceFile(String path) async {
    try {
      await widget.client.dispatchCommand('doc.open', <String, dynamic>{'path': path});
      final dynamic snapRaw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{'docId': path, 'startLine': 0, 'maxLines': 120},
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
      if (widget.client.isConnectedToDaemon) {
        final dynamic cur =
            await widget.client.dispatchCommand('prefs.get', const <String, dynamic>{});
        if (cur is Map<String, dynamic>) {
          final Map<String, dynamic> updated = Map<String, dynamic>.from(cur);
          updated['softWrapColumn'] = wrapCol;
          await widget.client.dispatchCommand('prefs.set', updated);
        }
      } else {
        await widget.client.dispatchCommand('prefs.set', <String, dynamic>{'softWrapColumn': wrapCol});
      }
      await _refreshActiveSnapshot();
      if (mounted) {
        setState(() {
          _softWrapEnabled = nextWrap;
          _statusMessage = nextWrap ? 'Soft wrap enabled (80 cols)' : 'Soft wrap disabled';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Toggle soft wrap failed: $err');
      }
    }
  }

  Future<void> _startOrCancelBackgroundIndex() async {
    final JobInfoDto? active = _jobs.cast<JobInfoDto?>().firstWhere(
          (JobInfoDto? j) => j != null && j.isActive,
          orElse: () => null,
        );
    if (active != null) {
      await widget.client.dispatchCommand('jobs.cancel', <String, dynamic>{'jobId': active.id});
      await _loadKeymapAndJobs();
      if (mounted) {
        setState(() => _statusMessage = 'Cancelled background job ${active.id}');
      }
      return;
    }
    final Map<String, dynamic> params = widget.workspaceDir != null
        ? <String, dynamic>{'rootDir': widget.workspaceDir}
        : const <String, dynamic>{};
    await widget.client.dispatchCommand('jobs.startIndex', params);
    await _loadKeymapAndJobs();
    if (mounted) {
      setState(() => _statusMessage = 'Started background workspace index job');
    }
  }

  void _adjustZoom(double delta) {
    final double next = ((widget.zoom + delta) * 100).round() / 100.0;
    widget.onZoomChanged?.call(next);
  }

  void _resetZoom() {
    widget.onZoomChanged?.call(widget.defaultZoom);
  }

  Future<void> _toggleVimMode() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'editor.vimToggle',
        <String, dynamic>{'enabled': !_vimEnabled},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        setState(() {
          _vimEnabled = (raw['enabled'] as bool?) ?? !_vimEnabled;
          _vimMode = (raw['mode'] as String?) ?? 'normal';
          _statusMessage = _vimEnabled
              ? 'Vim modal layer enabled (-- ${_vimMode.toUpperCase()} --)'
              : 'Vim modal layer disabled';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'editor.vimToggle failed: $err');
      }
    }
  }

  Future<void> _cycleLocale() async {
    final int idx = MachL10n.cycleOrder.indexOf(_l10n.locale);
    final String nextLocale =
        MachL10n.cycleOrder[(idx + 1) % MachL10n.cycleOrder.length];
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'i18n.getCatalog',
        <String, dynamic>{'locale': nextLocale, 'setActive': true},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        setState(() {
          _l10n = MachL10n.fromCatalogResponse(raw);
          _statusMessage = 'Locale switched to ${_l10n.locale}';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'i18n.getCatalog failed: $err');
      }
    }
  }

  Future<void> _openPluginsAndAIDialog() async {
    await showDialog<void>(
      context: context,
      builder: (BuildContext ctx) => PluginsAndAIDialog(
        client: widget.client,
        activeDocId: _activeSnapshot.docId,
        workspaceDir: widget.workspaceDir,
      ),
    );
  }

  Future<void> _openKeymapDialog() async {
    KeymapProfileDto? profile = _keymapProfile;
    if (profile == null) {
      final dynamic raw =
          await widget.client.dispatchCommand('keymap.get', const <String, dynamic>{});
      if (raw is Map<String, dynamic>) {
        profile = KeymapProfileDto.fromJson(raw);
      }
    }
    if (profile == null || !mounted) return;
    await showDialog<void>(
      context: context,
      builder: (BuildContext ctx) => KeymapEditorDialog(
        client: widget.client,
        initialProfile: profile!,
        onProfileChanged: (KeymapProfileDto next) {
          if (mounted) {
            setState(() {
              _keymapProfile = next;
              _statusMessage =
                  'Keymap updated (preset: ${next.preset}, ${next.overrides.length} custom overrides)';
            });
          }
        },
      ),
    );
  }

  Future<void> _invokeCommand(String commandId, [Map<String, dynamic>? params]) async {
    switch (commandId) {
      case 'window.toggleProjectDock':
        await _updateLayout(_layout.copyWith(showProject: !_layout.showProject));
        return;
      case 'window.toggleRunDock':
        await _updateLayout(_layout.copyWith(showBottom: !_layout.showBottom));
        return;
      case 'window.toggleTerminalDock':
        if (!_layout.showBottom) {
          await _updateLayout(_layout.copyWith(showBottom: true));
        }
        await _openOrRefreshTerminal();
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
      case 'window.openKeymap':
        await _openKeymapDialog();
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
      ('polyglot.graph', 'Polyglot Go <-> Flutter Symbol Graph', 'Polyglot'),
      ('run.startCompound', 'Run Compound Stack (Go + Flutter)', 'Shift+F10'),
      ('go.discoverTargets', 'Discover Go Tests & Subtests', 'Go'),
      ('flutter.hotReload', 'Flutter Stateful Hot Reload', 'Flutter'),
      ('window.splitEditorVertical', 'Split Editor Vertically', 'Ctrl+Shift+\\'),
      ('window.openKeymap', 'Keymap Editor…', 'Ctrl+Alt+K'),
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
        const SingleActivator(LogicalKeyboardKey.f12, alt: true): () =>
            _invokeCommand('window.toggleTerminalDock'),
        const SingleActivator(LogicalKeyboardKey.backslash, control: true, shift: true): () =>
            _invokeCommand('window.splitEditorVertical'),
        const SingleActivator(LogicalKeyboardKey.keyK, control: true, alt: true): () =>
            _invokeCommand('window.openKeymap'),
        const SingleActivator(LogicalKeyboardKey.equal, control: true): () =>
            _adjustZoom(0.10),
        const SingleActivator(LogicalKeyboardKey.add, control: true): () =>
            _adjustZoom(0.10),
        const SingleActivator(LogicalKeyboardKey.numpadAdd, control: true): () =>
            _adjustZoom(0.10),
        const SingleActivator(LogicalKeyboardKey.minus, control: true): () =>
            _adjustZoom(-0.10),
        const SingleActivator(LogicalKeyboardKey.numpadSubtract, control: true): () =>
            _adjustZoom(-0.10),
        const SingleActivator(LogicalKeyboardKey.digit0, control: true): _resetZoom,
        const SingleActivator(LogicalKeyboardKey.numpad0, control: true): _resetZoom,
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
                    child: LayoutBuilder(
                      builder: (BuildContext bodyCtx, BoxConstraints bodyConstraints) {
                        final bool showLeft = _layout.showProject;
                        final bool showRight = _layout.showFlutterInspector && !inspectorDetached;
                        final bool showBottom = _layout.showBottom && !runDetached;
                        const double stripeWidth = 36.0;
                        final double splittersW = (showLeft ? 10.0 : 0.0) + (showRight ? 10.0 : 0.0);
                        final double minCenterW =
                            bodyConstraints.maxWidth >= 420.0 ? 300.0 : (bodyConstraints.maxWidth * 0.55);
                        final double sideBudget = (bodyConstraints.maxWidth - stripeWidth - splittersW - minCenterW)
                            .clamp(0.0, double.infinity);

                        double effectiveLeftW = showLeft ? _layout.leftWidth : 0.0;
                        double effectiveRightW = showRight ? _layout.rightWidth : 0.0;
                        final double desiredSide = effectiveLeftW + effectiveRightW;
                        if (desiredSide > sideBudget && desiredSide > 0) {
                          final double scale = sideBudget / desiredSide;
                          effectiveLeftW *= scale;
                          effectiveRightW *= scale;
                        }
                        final double effectiveBottomH = showBottom
                            ? _layout.bottomHeight.clamp(
                                96.0,
                                (bodyConstraints.maxHeight * 0.42).clamp(96.0, 420.0),
                              )
                            : 0.0;

                        return Row(
                          children: <Widget>[
                            _buildLeftStripe(tokens),
                            if (showLeft && effectiveLeftW >= 140.0) ...<Widget>[
                              _buildProjectToolWindow(tokens, width: effectiveLeftW),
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
                                  if (showBottom) ...<Widget>[
                                    DockSplitter(
                                      axis: Axis.horizontal,
                                      onDelta: (double dy) => _updateLayout(
                                        _layout.copyWith(bottomHeight: _layout.bottomHeight - dy),
                                        persist: false,
                                      ),
                                      onDragEnd: () => _updateLayout(_layout),
                                    ),
                                    _buildBottomRunDock(tokens, height: effectiveBottomH),
                                  ],
                                ],
                              ),
                            ),
                            if (showRight && effectiveRightW >= 140.0) ...<Widget>[
                              DockSplitter(
                                axis: Axis.vertical,
                                onDelta: (double dx) => _updateLayout(
                                  _layout.copyWith(rightWidth: _layout.rightWidth - dx),
                                  persist: false,
                                ),
                                onDragEnd: () => _updateLayout(_layout),
                              ),
                              _buildFlutterInspectorDock(tokens, width: effectiveRightW),
                            ],
                          ],
                        );
                      },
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
            onRunGutterTarget: _runGutterTarget,
            onContextActions: _openContextActionsDialog,
            onZoomDelta: _adjustZoom,
            onZoomReset: _resetZoom,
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
    final ButtonStyle compactIconStyle = IconButton.styleFrom(
      minimumSize: const Size(30, 30),
      padding: EdgeInsets.zero,
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    );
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
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              'ide  [mach.dev · Go 1.26 + Flutter 3.44]',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: tokens.textSecondary, fontSize: 12),
            ),
          ),
          const SizedBox(width: 6),
          Flexible(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 210),
              child: DropdownButtonHideUnderline(
                child: DropdownButton<String>(
                  isDense: true,
                  isExpanded: true,
                  value: _selectedRunConfig,
                  dropdownColor: tokens.panelBg,
                  style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                  items: _runConfigs
                      .map(
                        (String cfg) => DropdownMenuItem<String>(
                          value: cfg,
                          child: Text(cfg, maxLines: 1, overflow: TextOverflow.ellipsis),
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
            ),
          ),
          const SizedBox(width: 4),
          IconButton(
            style: compactIconStyle,
            tooltip: 'Run Selected Configuration',
            icon: Icon(Icons.play_arrow, size: 18, color: tokens.runGreen),
            onPressed: _startSelectedRunConfig,
          ),
          if (_compoundRunning)
            IconButton(
              style: compactIconStyle,
              tooltip: 'Stop Active Compound Run (Ctrl+F2)',
              icon: Icon(Icons.stop, size: 18, color: tokens.errorRed),
              onPressed: _stopCompoundRun,
            ),
          IconButton(
            style: compactIconStyle,
            tooltip: 'Flutter Stateful Hot Reload (Ctrl+\\)',
            icon: Icon(Icons.electric_bolt, size: 17, color: tokens.accent),
            onPressed: () => _invokeCommand('flutter.hotReload'),
          ),
          IconButton(
            style: compactIconStyle,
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
            style: compactIconStyle,
            tooltip: 'Keymap Editor (Ctrl+Alt+K)',
            icon: Icon(Icons.keyboard_outlined, size: 17, color: tokens.textSecondary),
            onPressed: () => _invokeCommand('window.openKeymap'),
          ),
          IconButton(
            style: compactIconStyle,
            tooltip: 'Plug-ins & AI Integrations (Wasm · MCP)',
            icon: Icon(Icons.extension_outlined, size: 17, color: tokens.textSecondary),
            onPressed: _openPluginsAndAIDialog,
          ),
          IconButton(
            style: compactIconStyle,
            tooltip: 'Search Everywhere (Ctrl+Shift+A)',
            icon: Icon(Icons.search, size: 18, color: tokens.textPrimary),
            onPressed: () => _invokeCommand('navigate.searchEverywhere'),
          ),
          IconButton(
            style: compactIconStyle,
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

  Widget _buildProjectToolWindow(MachTokens tokens, {double? width}) {
    return Container(
      width: width ?? _layout.leftWidth,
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
            _l10n.t('dock.project', 'PROJECT — POLYGLOT MODULES'),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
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
          Flexible(
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
              decoration: BoxDecoration(
                color: tokens.panelBg,
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                border: Border.all(color: tokens.borderSubtle),
              ),
              child: Text(
                '${_activeSnapshot.path}$dirtyDot',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 12,
                  fontWeight: FontWeight.w500,
                ),
              ),
            ),
          ),
          const SizedBox(width: 8),
          IconButton(
            tooltip: 'Show Context Actions (Alt+Enter)',
            padding: EdgeInsets.zero,
            constraints: const BoxConstraints(minWidth: 26, minHeight: 26),
            icon: Icon(Icons.lightbulb_outline, size: 15, color: tokens.accent),
            onPressed: _openContextActionsDialog,
          ),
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

  Future<void> _runGutterTarget(String iconKind, String targetName) async {
    final String kind = iconKind == 'run.main'
        ? 'go.main'
        : (iconKind == 'run.benchmark'
            ? 'go.benchmark'
            : (targetName.contains('/') ? 'go.subtest' : 'go.test'));
    final Map<String, dynamic> params = <String, dynamic>{
      'target': targetName,
      'kind': kind,
      'package': '.',
      if (widget.workspaceDir != null && widget.workspaceDir!.isNotEmpty)
        'workingDir': widget.workspaceDir,
    };
    setState(() {
      _bottomTab = 'run';
      _statusMessage = 'Running $kind "$targetName"…';
    });
    try {
      final dynamic res = await widget.client.dispatchCommand('go.runTarget', params);
      if (!mounted) return;
      if (res is Map<String, dynamic>) {
        final bool passed = (res['passed'] as bool?) ?? false;
        final List<dynamic> lines = res['outputLines'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _statusMessage = '${passed ? 'PASS' : 'FAIL'}: ${res['command'] ?? targetName}\n'
              '${lines.take(8).join('\n')}';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'go.runTarget failed: $err');
      }
    }
  }

  Future<void> _startDelveAndInspect() async {
    setState(() => _bottomTab = 'debug');
    try {
      final dynamic startRes = await widget.client.dispatchCommand(
        'debug.startDelve',
        <String, dynamic>{
          'mode': 'test',
          if (widget.workspaceDir != null && widget.workspaceDir!.isNotEmpty)
            'workingDir': widget.workspaceDir,
        },
      );
      final dynamic inspRes = await widget.client.dispatchCommand(
        'debug.inspect',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      final bool attached =
          startRes is Map<String, dynamic> && (startRes['attached'] as bool? ?? false);
      final String status =
          startRes is Map<String, dynamic> ? (startRes['status'] as String? ?? 'idle') : 'idle';
      final String hint =
          startRes is Map<String, dynamic> ? (startRes['installHint'] as String? ?? '') : '';
      final List<dynamic> goroutines = inspRes is Map<String, dynamic>
          ? (inspRes['goroutines'] as List<dynamic>? ?? const <dynamic>[])
          : const <dynamic>[];
      final List<dynamic> locals = inspRes is Map<String, dynamic>
          ? (inspRes['locals'] as List<dynamic>? ?? const <dynamic>[])
          : const <dynamic>[];
      setState(() {
        _debugSummary = attached
            ? 'Delve DAP: $status · ${goroutines.length} goroutines · ${locals.length} locals'
            : 'Delve DAP: $status (attached: false)${hint.isNotEmpty ? ' · install: $hint' : ''}';
      });
    } catch (err) {
      if (mounted) {
        setState(() => _debugSummary = 'debug.startDelve failed: $err');
      }
    }
  }

  Future<void> _startSelectedRunConfig() async {
    setState(() {
      _bottomTab = 'run';
      _statusMessage = 'Launching "$_selectedRunConfig"…';
    });
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'run.startCompound',
        <String, dynamic>{'configName': _selectedRunConfig},
      );
      if (!mounted) return;
      final bool active = res is Map<String, dynamic> && (res['active'] as bool? ?? false);
      setState(() {
        _compoundRunning = active;
      });
      await _pollCompoundLogs();
      _logPollTimer?.cancel();
      if (active) {
        _logPollTimer = Timer.periodic(
          const Duration(milliseconds: 500),
          (_) => _pollCompoundLogs(),
        );
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _compoundRunning = false;
          _statusMessage = 'run.startCompound failed: $err';
        });
      }
    }
  }

  Future<void> _pollCompoundLogs() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'run.logs',
        const <String, dynamic>{'since': 0},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final Map<String, dynamic>? st = raw['status'] as Map<String, dynamic>?;
      final bool active = (st?['active'] as bool?) ?? false;
      final List<dynamic> logs = raw['logs'] as List<dynamic>? ?? const <dynamic>[];
      final String formatted = logs
          .whereType<Map<String, dynamic>>()
          .map((Map<String, dynamic> e) =>
              '[${e['name'] ?? e['processId'] ?? 'proc'}] ${e['line'] ?? ''}')
          .join('\n');
      if (!active) {
        _logPollTimer?.cancel();
      }
      setState(() {
        _compoundRunning = active;
        if (formatted.isNotEmpty) {
          _statusMessage = formatted;
        }
      });
    } catch (_) {}
  }

  Future<void> _stopCompoundRun() async {
    _logPollTimer?.cancel();
    try {
      await widget.client.dispatchCommand('run.stopCompound', const <String, dynamic>{});
      if (!mounted) return;
      setState(() {
        _compoundRunning = false;
        _statusMessage = 'Stopped compound run "$_selectedRunConfig"';
      });
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'run.stopCompound failed: $err');
      }
    }
  }

  Future<void> _refreshPolyglotGraph() async {
    setState(() => _bottomTab = 'polyglot');
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'polyglot.graph',
        const <String, dynamic>{'refresh': true},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<dynamic> list = raw['edges'] as List<dynamic>? ?? const <dynamic>[];
        final List<Map<String, dynamic>> edges =
            list.whereType<Map<String, dynamic>>().toList(growable: false);
        setState(() {
          _polyglotEdges = edges;
          _polyglotSummary = edges.isEmpty
              ? 'Polyglot Bridge: 0 Go <-> Flutter edges found in workspace'
              : 'Polyglot Bridge: ${edges.length} Go <-> Flutter edges';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _polyglotSummary = 'polyglot.graph failed: $err');
      }
    }
  }

  Future<void> _refreshGit() async {
    setState(() => _bottomTab = 'git');
    try {
      final dynamic stRaw =
          await widget.client.dispatchCommand('vcs.status', const <String, dynamic>{});
      final dynamic logRaw =
          await widget.client.dispatchCommand('vcs.log', const <String, dynamic>{'limit': 8});
      if (!mounted) return;
      setState(() {
        if (stRaw is Map<String, dynamic>) {
          _gitBranch = (stRaw['branch'] as String?) ?? '';
          _gitConflicts = (stRaw['conflicts'] as num?)?.toInt() ?? 0;
          final List<dynamic> list = stRaw['files'] as List<dynamic>? ?? const <dynamic>[];
          _gitFiles = list.whereType<Map<String, dynamic>>().toList(growable: false);
          final bool isRepo = (stRaw['isRepo'] as bool?) ?? false;
          _gitSummary = isRepo
              ? 'Git branch: $_gitBranch · ${_gitFiles.length} change(s) · $_gitConflicts conflict(s)'
              : 'Git: ${(stRaw['error'] as String?) ?? 'not a Git repository'}';
        }
        if (logRaw is Map<String, dynamic>) {
          final List<dynamic> commits = logRaw['commits'] as List<dynamic>? ?? const <dynamic>[];
          _gitCommits = commits.whereType<Map<String, dynamic>>().toList(growable: false);
        }
      });
    } catch (err) {
      if (mounted) {
        setState(() => _gitSummary = 'vcs.status failed: $err');
      }
    }
  }

  Future<void> _toggleStageFile(String path, bool currentlyStaged) async {
    try {
      await widget.client.dispatchCommand(
        'vcs.stage',
        <String, dynamic>{'path': path, 'unstage': currentlyStaged},
      );
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _gitSummary = 'vcs.stage failed: $err');
      }
    }
  }

  Future<void> _openThreeWayMergeDialog() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.threeWayMerge',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      final List<dynamic> list = raw is Map<String, dynamic>
          ? (raw['conflicts'] as List<dynamic>? ?? const <dynamic>[])
          : const <dynamic>[];
      final List<Map<String, dynamic>> conflicts =
          list.whereType<Map<String, dynamic>>().toList(growable: false);
      if (conflicts.isEmpty) {
        setState(() => _statusMessage = '3-Way Merge: no active merge conflicts in workspace');
        return;
      }
      await showDialog<void>(
        context: context,
        builder: (BuildContext ctx) => ThreeWayMergeDialog(
          client: widget.client,
          conflictDoc: conflicts.first,
          onResolved: (String resolvedPath) {
            if (mounted) {
              setState(() => _statusMessage = 'Resolved 3-way merge conflicts in $resolvedPath');
            }
          },
        ),
      );
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.threeWayMerge failed: $err');
      }
    }
  }

  Future<void> _openCommitDialog() async {
    final MachTokens tokens = MachTokens.of(context);
    final TextEditingController msgCtrl = TextEditingController();
    final FocusNode msgFocus = FocusNode();
    final String? message = await showDialog<String>(
      context: context,
      builder: (BuildContext dialogCtx) {
        return Dialog(
          backgroundColor: tokens.panelBg,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            side: BorderSide(color: tokens.borderSubtle),
          ),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 440),
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Text(
                    'Commit Staged Changes (Ctrl+K)',
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontWeight: FontWeight.w600,
                      fontSize: 13,
                    ),
                  ),
                  const SizedBox(height: 10),
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                    decoration: BoxDecoration(
                      color: tokens.canvasBg,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      border: Border.all(color: tokens.borderSubtle),
                    ),
                    child: EditableText(
                      controller: msgCtrl,
                      focusNode: msgFocus,
                      autofocus: true,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontFamily: 'monospace',
                        fontSize: 12,
                      ),
                      cursorColor: tokens.accent,
                      backgroundCursorColor: tokens.selectionBg,
                      onSubmitted: (String v) => Navigator.of(dialogCtx).pop(v),
                    ),
                  ),
                  const SizedBox(height: 12),
                  Row(
                    mainAxisAlignment: MainAxisAlignment.end,
                    children: <Widget>[
                      TextButton(
                        onPressed: () => Navigator.of(dialogCtx).pop(),
                        child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
                      ),
                      const SizedBox(width: 8),
                      ElevatedButton(
                        style: ElevatedButton.styleFrom(
                          backgroundColor: tokens.accent,
                          foregroundColor: tokens.canvasBg,
                        ),
                        onPressed: () => Navigator.of(dialogCtx).pop(msgCtrl.text),
                        child: const Text('Commit'),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
    msgCtrl.dispose();
    msgFocus.dispose();

    if (message != null && message.trim().isNotEmpty && mounted) {
      await _invokeCommand('vcs.commit', <String, dynamic>{'message': message.trim()});
      await _refreshGit();
    }
  }

  Future<void> _openOrRefreshTerminal() async {
    setState(() => _bottomTab = 'terminal');
    try {
      if (_terminalSessionId.isEmpty) {
        final dynamic opened = await widget.client.dispatchCommand(
          'terminal.open',
          <String, dynamic>{
            if (widget.workspaceDir != null && widget.workspaceDir!.isNotEmpty)
              'workingDir': widget.workspaceDir,
            'cols': 120,
            'rows': 24,
          },
        );
        if (!mounted) return;
        if (opened is Map<String, dynamic>) {
          _terminalSessionId = (opened['sessionId'] as String?) ?? '';
        }
      }
      await _pollTerminalOutput();
      _terminalPollTimer?.cancel();
      if (_terminalSessionId.isNotEmpty && widget.client.isConnectedToDaemon) {
        _terminalPollTimer = Timer.periodic(
          const Duration(milliseconds: 500),
          (_) => _pollTerminalOutput(),
        );
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'terminal.open failed: $err');
      }
    }
  }

  Future<void> _pollTerminalOutput() async {
    if (_terminalSessionId.isEmpty) return;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'terminal.read',
        <String, dynamic>{'sessionId': _terminalSessionId, 'since': 0},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final List<dynamic> lines = raw['lines'] as List<dynamic>? ?? const <dynamic>[];
      setState(() {
        _terminalLines = lines.whereType<Map<String, dynamic>>().toList(growable: false);
      });
    } catch (_) {}
  }

  Future<void> _submitTerminalCommand() async {
    final String cmd = _terminalInputController.text.trim();
    if (cmd.isEmpty || _terminalSessionId.isEmpty) return;
    _terminalInputController.clear();
    try {
      await widget.client.dispatchCommand(
        'terminal.write',
        <String, dynamic>{'sessionId': _terminalSessionId, 'input': '$cmd\n'},
      );
      await _pollTerminalOutput();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'terminal.write failed: $err');
      }
    }
  }

  Future<void> _openTerminalStackLink(Map<String, dynamic> link) async {
    final String path = (link['path'] as String?) ?? '';
    final int line = (link['line'] as num?)?.toInt() ?? 1;
    final int col = (link['col'] as num?)?.toInt() ?? 1;
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'terminal.resolveLink',
        <String, dynamic>{'path': path, 'line': line, 'col': col, 'open': true},
      );
      if (!mounted) return;
      if (res is Map<String, dynamic>) {
        final String resolved = (res['resolvedPath'] as String?) ?? path;
        if (resolved.isNotEmpty && File(resolved).existsSync()) {
          await _openWorkspaceFile(resolved);
        }
        if (mounted) {
          setState(() => _statusMessage = 'Jumped to stack link $resolved:$line:$col');
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'terminal.resolveLink failed: $err');
      }
    }
  }

  Future<void> _runGoBenchmarkProfiler() async {
    setState(() {
      _bottomTab = 'profiler';
      _profilerSummary = 'Profiling Go benchmark (CPU + alloc pprof)…';
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'profile.goBenchmark',
        <String, dynamic>{
          'benchmark': '.',
          'package': '.',
          'mode': 'both',
          if (widget.workspaceDir != null && widget.workspaceDir!.isNotEmpty)
            'workingDir': widget.workspaceDir,
        },
      );
      await _refreshActiveSnapshot();
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final Map<String, dynamic>? cpuFlame = raw['cpuFlame'] as Map<String, dynamic>?;
        final List<dynamic> children =
            cpuFlame?['children'] as List<dynamic>? ?? const <dynamic>[];
        final List<dynamic> anns = raw['annotations'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _flameFrames = children.whereType<Map<String, dynamic>>().toList(growable: false);
          _timelineFrames = const <Map<String, dynamic>>[];
          _profilerSummary =
              'pprof (${raw['benchmark'] ?? '.'}): ${_flameFrames.length} flame frames · ${anns.length} inline editor annotations';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _profilerSummary = 'profile.goBenchmark failed: $err');
      }
    }
  }

  Future<void> _runCoverageGutters() async {
    setState(() {
      _bottomTab = 'profiler';
      _profilerSummary = 'Running Go test coverage gutters…';
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'coverage.run',
        <String, dynamic>{
          'kind': 'go',
          'package': './...',
          if (widget.workspaceDir != null && widget.workspaceDir!.isNotEmpty)
            'workingDir': widget.workspaceDir,
        },
      );
      await _refreshActiveSnapshot();
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final double pct = (raw['coveragePct'] as num?)?.toDouble() ?? 0.0;
        final List<dynamic> files = raw['files'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _profilerSummary =
              'Coverage: ${pct.toStringAsFixed(1)}% across ${files.length} file(s) · editor gutters updated';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _profilerSummary = 'coverage.run failed: $err');
      }
    }
  }

  Future<void> _inspectDartTimeline() async {
    setState(() => _bottomTab = 'profiler');
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'profile.dartTimeline',
        const <String, dynamic>{'budgetMs': 8.33},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<dynamic> frames = raw['frames'] as List<dynamic>? ?? const <dynamic>[];
        final int jank = (raw['jankFrames'] as num?)?.toInt() ?? 0;
        final double p95 = (raw['p95Ms'] as num?)?.toDouble() ?? 0.0;
        setState(() {
          _timelineFrames = frames.whereType<Map<String, dynamic>>().toList(growable: false);
          _flameFrames = const <Map<String, dynamic>>[];
          _profilerSummary =
              'Dart Frame Timeline: ${_timelineFrames.length} frames · $jank jank (>8.33ms) · p95 ${p95.toStringAsFixed(2)} ms';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _profilerSummary = 'profile.dartTimeline failed: $err');
      }
    }
  }

  Future<void> _runSampleHTTPRequest() async {
    setState(() {
      _bottomTab = 'tools';
      _toolsSummary = 'Executing .http request…';
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'tools.runHttp',
        const <String, dynamic>{
          'source': '### Local Health\nGET http://127.0.0.1:8080/health\n',
          'requestIndex': 0,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final Map<String, dynamic> resp =
            raw['response'] as Map<String, dynamic>? ?? const <String, dynamic>{};
        setState(() {
          _dbTables = const <Map<String, dynamic>>[];
          _toolsSummary =
              'HTTP ${resp['status'] ?? ''} (${resp['durationMs'] ?? 0} ms) · ${resp['body'] ?? ''}';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _toolsSummary = 'tools.runHttp failed: $err');
      }
    }
  }

  Future<void> _inspectDBSchema() async {
    setState(() => _bottomTab = 'tools');
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'tools.dbSchema',
        const <String, dynamic>{'path': 'schema.sql'},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<dynamic> tables = raw['tables'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _dbTables = tables.whereType<Map<String, dynamic>>().toList(growable: false);
          _toolsSummary =
              'DB Schema (${raw['driver'] ?? 'sql'}): ${_dbTables.length} table(s) in ${raw['source'] ?? ''}';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _toolsSummary = 'tools.dbSchema failed: $err');
      }
    }
  }

  Future<void> _refreshProblems() async {
    setState(() => _bottomTab = 'problems');
    try {
      final dynamic raw =
          await widget.client.dispatchCommand('workspace.problems', const <String, dynamic>{});
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final int errs = (raw['errors'] as num?)?.toInt() ?? 0;
        final int warns = (raw['warnings'] as num?)?.toInt() ?? 0;
        final List<dynamic> list = raw['problems'] as List<dynamic>? ?? const <dynamic>[];
        final String details = list
            .whereType<Map<String, dynamic>>()
            .take(12)
            .map((Map<String, dynamic> p) =>
                '${p['severity']}: ${p['path']}:${p['line']}:${p['col']} — ${p['message']}')
            .join('\n');
        setState(() {
          _problemsSummary = details.isEmpty
              ? 'Problems: $errs errors, $warns warnings across open buffers'
              : 'Problems: $errs errors, $warns warnings\n$details';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _problemsSummary = 'workspace.problems failed: $err');
      }
    }
  }

  Future<void> _openContextActionsDialog() async {
    final MachTokens tokens = MachTokens.of(context);
    final int col = _activeSnapshot.selections.isNotEmpty
        ? _activeSnapshot.selections.first.headCol
        : 0;
    List<Map<String, dynamic>> actions = const <Map<String, dynamic>>[];
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'code.contextActions',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'line': _activeSnapshot.activeLine,
          'col': col,
        },
      );
      if (raw is Map<String, dynamic>) {
        final List<dynamic> list = raw['actions'] as List<dynamic>? ?? const <dynamic>[];
        actions = list.whereType<Map<String, dynamic>>().toList(growable: false);
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'code.contextActions failed: $err');
      }
      return;
    }
    if (!mounted) return;

    final Map<String, dynamic>? chosen = await showDialog<Map<String, dynamic>>(
      context: context,
      builder: (BuildContext dialogCtx) {
        return Dialog(
          backgroundColor: tokens.panelBg,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            side: BorderSide(color: tokens.borderSubtle),
          ),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 480, maxHeight: 320),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Row(
                    children: <Widget>[
                      Icon(Icons.lightbulb_outline, size: 16, color: tokens.accent),
                      const SizedBox(width: 6),
                      Expanded(
                        child: Text(
                          'Context Actions (Alt+Enter)',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontWeight: FontWeight.w600,
                            fontSize: 13,
                          ),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Divider(color: tokens.borderSubtle, height: 1),
                  Expanded(
                    child: actions.isEmpty
                        ? Center(
                            child: Text(
                              'No context actions at current caret position',
                              style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                            ),
                          )
                        : ListView.builder(
                            itemCount: actions.length,
                            itemBuilder: (BuildContext ctx, int idx) {
                              final Map<String, dynamic> act = actions[idx];
                              return ListTile(
                                dense: true,
                                title: Text(
                                  (act['title'] as String?) ?? '',
                                  style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                                ),
                                subtitle: Text(
                                  (act['commandId'] as String?) ?? '',
                                  style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                                ),
                                onTap: () => Navigator.of(dialogCtx).pop(act),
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
      final String cmdId = (chosen['commandId'] as String?) ?? 'code.contextActions';
      final Map<String, dynamic> cmdParams = chosen['params'] is Map<String, dynamic>
          ? Map<String, dynamic>.from(chosen['params'] as Map<String, dynamic>)
          : const <String, dynamic>{};
      await _invokeCommand(cmdId, cmdParams);
      await _refreshActiveSnapshot();
    }
  }

  Widget _buildBottomRunDock(MachTokens tokens, {double? height}) {
    return Container(
      height: height ?? _layout.bottomHeight,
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
              Expanded(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      InkWell(
                        onTap: () => setState(() => _bottomTab = 'run'),
                        child: Text(
                          'RUN · OUTPUT',
                          style: TextStyle(
                            color: _bottomTab == 'run' ? tokens.accent : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      InkWell(
                        onTap: _refreshProblems,
                        child: Text(
                          'PROBLEMS',
                          style: TextStyle(
                            color: _bottomTab == 'problems' ? tokens.accent : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      InkWell(
                        onTap: () => setState(() => _bottomTab = 'debug'),
                        child: Text(
                          'DEBUG (DELVE)',
                          style: TextStyle(
                            color: _bottomTab == 'debug' ? tokens.accent : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      InkWell(
                        onTap: _refreshPolyglotGraph,
                        child: Text(
                          'POLYGLOT',
                          style: TextStyle(
                            color: _bottomTab == 'polyglot' ? tokens.accent : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      InkWell(
                        onTap: _refreshGit,
                        child: Text(
                          _gitConflicts > 0 ? 'GIT ($_gitConflicts!)' : 'GIT',
                          style: TextStyle(
                            color: _bottomTab == 'git'
                                ? tokens.accent
                                : (_gitConflicts > 0 ? tokens.errorRed : tokens.textSecondary),
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      InkWell(
                        onTap: _openOrRefreshTerminal,
                        child: Text(
                          'TERMINAL',
                          style: TextStyle(
                            color: _bottomTab == 'terminal' ? tokens.accent : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      InkWell(
                        onTap: () => setState(() => _bottomTab = 'profiler'),
                        child: Text(
                          'PROFILER',
                          style: TextStyle(
                            color: _bottomTab == 'profiler' ? tokens.accent : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      InkWell(
                        onTap: () => setState(() => _bottomTab = 'tools'),
                        child: Text(
                          'HTTP / DB',
                          style: TextStyle(
                            color: _bottomTab == 'tools' ? tokens.accent : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
              if (_bottomTab == 'profiler') ...<Widget>[
                IconButton(
                  tooltip: 'Profile Go Benchmark (pprof)',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.local_fire_department_outlined, size: 15, color: tokens.accent),
                  onPressed: _runGoBenchmarkProfiler,
                ),
                IconButton(
                  tooltip: 'Run Test Coverage Gutters',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.verified_outlined, size: 15, color: tokens.runGreen),
                  onPressed: _runCoverageGutters,
                ),
                IconButton(
                  tooltip: 'Inspect Dart Frame Timeline',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.timeline, size: 15, color: tokens.textSecondary),
                  onPressed: _inspectDartTimeline,
                ),
              ],
              if (_bottomTab == 'tools') ...<Widget>[
                IconButton(
                  tooltip: 'Run .http Request',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.http, size: 16, color: tokens.accent),
                  onPressed: _runSampleHTTPRequest,
                ),
                IconButton(
                  tooltip: 'Inspect SQLite / Postgres Schema',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.storage_outlined, size: 15, color: tokens.runGreen),
                  onPressed: _inspectDBSchema,
                ),
              ],
              if (_bottomTab == 'git') ...<Widget>[
                IconButton(
                  tooltip: 'Resolve Conflicts (3-Way)',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.merge_type, size: 15, color: tokens.accent),
                  onPressed: _openThreeWayMergeDialog,
                ),
                IconButton(
                  tooltip: 'Commit Staged Changes (Ctrl+K)',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.check_circle_outline, size: 15, color: tokens.runGreen),
                  onPressed: _openCommitDialog,
                ),
              ],
              if (_bottomTab == 'debug') ...<Widget>[
                IconButton(
                  tooltip: 'Debug Go Target (Delve)',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.bug_report_outlined, size: 15, color: tokens.runGreen),
                  onPressed: _startDelveAndInspect,
                ),
                IconButton(
                  tooltip: 'Step Over (F8)',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.redo, size: 14, color: tokens.textSecondary),
                  onPressed: () => _invokeCommand(
                    'debug.step',
                    const <String, dynamic>{'action': 'next'},
                  ),
                ),
              ],
              IconButton(
                tooltip: 'Detach Run Dock',
                padding: EdgeInsets.zero,
                style: IconButton.styleFrom(
                  minimumSize: const Size(24, 24),
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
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
    if (_bottomTab == 'profiler') {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            _profilerSummary,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
          const SizedBox(height: 4),
          Expanded(
            child: _flameFrames.isNotEmpty
                ? ListView.builder(
                    itemCount: _flameFrames.length,
                    itemBuilder: (BuildContext ctx, int idx) {
                      final Map<String, dynamic> f = _flameFrames[idx];
                      final double pct = ((f['totalPct'] as num?)?.toDouble() ?? 0.0).clamp(0.0, 100.0);
                      return Padding(
                        padding: const EdgeInsets.symmetric(vertical: 1.5),
                        child: Row(
                          children: <Widget>[
                            SizedBox(
                              width: 90,
                              child: Container(
                                height: 10,
                                alignment: Alignment.centerLeft,
                                color: tokens.canvasBg,
                                child: FractionallySizedBox(
                                  widthFactor: pct / 100.0,
                                  child: Container(color: tokens.accent),
                                ),
                              ),
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: Text(
                                '${pct.toStringAsFixed(1)}%  ${f['name'] ?? ''} (${f['totalValue'] ?? ''})',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontFamily: 'monospace',
                                  fontSize: 11,
                                ),
                              ),
                            ),
                          ],
                        ),
                      );
                    },
                  )
                : (_timelineFrames.isNotEmpty
                    ? ListView.builder(
                        itemCount: _timelineFrames.length,
                        itemBuilder: (BuildContext ctx, int idx) {
                          final Map<String, dynamic> f = _timelineFrames[idx];
                          final bool jank = (f['jank'] as bool?) ?? false;
                          return Text(
                            'Frame #${f['frameNumber']}: ${f['totalMs']} ms '
                            '(build ${f['buildMs']} ms · raster ${f['rasterMs']} ms)${jank ? ' [JANK]' : ''}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: jank ? tokens.errorRed : tokens.textPrimary,
                              fontFamily: 'monospace',
                              fontSize: 11,
                            ),
                          );
                        },
                      )
                    : Text(
                        'Click flame, coverage, or timeline icons above to inspect live profiles.',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                      )),
          ),
        ],
      );
    }
    if (_bottomTab == 'tools') {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            _toolsSummary,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: tokens.textPrimary, fontFamily: 'monospace', fontSize: 11.5),
          ),
          const SizedBox(height: 4),
          Expanded(
            child: _dbTables.isEmpty
                ? Text(
                    'Click HTTP or DB icon above to execute .http requests or browse table schemas.',
                    style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                  )
                : ListView.builder(
                    itemCount: _dbTables.length,
                    itemBuilder: (BuildContext ctx, int idx) {
                      final Map<String, dynamic> tbl = _dbTables[idx];
                      final List<dynamic> cols =
                          tbl['columns'] as List<dynamic>? ?? const <dynamic>[];
                      final String colStr = cols
                          .whereType<Map<String, dynamic>>()
                          .map((Map<String, dynamic> c) =>
                              '${c['name']}:${c['type']}${c['primaryKey'] == true ? ' PK' : ''}')
                          .join(', ');
                      return Text(
                        'TABLE ${tbl['name']} ($colStr)',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontFamily: 'monospace',
                          fontSize: 11,
                        ),
                      );
                    },
                  ),
          ),
        ],
      );
    }
    if (_bottomTab == 'git') {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            _gitSummary,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
          const SizedBox(height: 4),
          Expanded(
            child: ListView(
              children: <Widget>[
                for (final Map<String, dynamic> f in _gitFiles)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 1.5),
                    child: Row(
                      children: <Widget>[
                        Text(
                          '[${f['status']}${f['staged'] == true ? ':staged' : ''}] ',
                          style: TextStyle(
                            color: f['status'] == 'conflict'
                                ? tokens.errorRed
                                : (f['staged'] == true ? tokens.runGreen : tokens.accent),
                            fontFamily: 'monospace',
                            fontSize: 11,
                          ),
                        ),
                        Expanded(
                          child: Text(
                            (f['path'] as String?) ?? '',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontFamily: 'monospace',
                              fontSize: 11.5,
                            ),
                          ),
                        ),
                        if (f['status'] == 'conflict')
                          InkWell(
                            onTap: _openThreeWayMergeDialog,
                            child: Padding(
                              padding: const EdgeInsets.symmetric(horizontal: 6),
                              child: Text(
                                'Resolve 3-Way',
                                style: TextStyle(
                                  color: tokens.accent,
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                          )
                        else
                          InkWell(
                            onTap: () => _toggleStageFile(
                              (f['path'] as String?) ?? '',
                              f['staged'] == true,
                            ),
                            child: Padding(
                              padding: const EdgeInsets.symmetric(horizontal: 6),
                              child: Text(
                                f['staged'] == true ? 'Unstage' : 'Stage',
                                style: TextStyle(color: tokens.accent, fontSize: 11),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                if (_gitCommits.isNotEmpty) ...<Widget>[
                  const SizedBox(height: 4),
                  for (final Map<String, dynamic> c in _gitCommits.take(4))
                    Text(
                      '* ${c['shortHash']}  ${c['subject']}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textSecondary,
                        fontFamily: 'monospace',
                        fontSize: 11,
                      ),
                    ),
                ],
              ],
            ),
          ),
        ],
      );
    }
    if (_bottomTab == 'terminal') {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Expanded(
            child: ListView.builder(
              reverse: true,
              itemCount: _terminalLines.length,
              itemBuilder: (BuildContext ctx, int idx) {
                final Map<String, dynamic> ln =
                    _terminalLines[_terminalLines.length - 1 - idx];
                final String txt = (ln['text'] as String?) ?? '';
                final List<Map<String, dynamic>> links =
                    (ln['stackLinks'] as List<dynamic>? ?? const <dynamic>[])
                        .whereType<Map<String, dynamic>>()
                        .toList(growable: false);
                return Padding(
                  padding: const EdgeInsets.symmetric(vertical: 1),
                  child: Row(
                    children: <Widget>[
                      Flexible(
                        child: Text(
                          txt,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: ln['stream'] == 'stderr' ? tokens.errorRed : tokens.textPrimary,
                            fontFamily: 'monospace',
                            fontSize: 11.5,
                          ),
                        ),
                      ),
                      for (final Map<String, dynamic> lk in links) ...<Widget>[
                        const SizedBox(width: 8),
                        InkWell(
                          onTap: () => _openTerminalStackLink(lk),
                          child: Text(
                            '↗ ${lk['path']}:${lk['line']}',
                            style: TextStyle(
                              color: tokens.accent,
                              fontFamily: 'monospace',
                              fontSize: 11,
                              decoration: TextDecoration.underline,
                            ),
                          ),
                        ),
                      ],
                    ],
                  ),
                );
              },
            ),
          ),
          const SizedBox(height: 4),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 3),
            decoration: BoxDecoration(
              color: tokens.canvasBg,
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              border: Border.all(color: tokens.borderSubtle),
            ),
            child: Row(
              children: <Widget>[
                Text(
                  '\$ ',
                  style: TextStyle(
                    color: tokens.runGreen,
                    fontFamily: 'monospace',
                    fontSize: 11.5,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                Expanded(
                  child: EditableText(
                    controller: _terminalInputController,
                    focusNode: _terminalInputFocus,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontFamily: 'monospace',
                      fontSize: 11.5,
                    ),
                    cursorColor: tokens.accent,
                    backgroundCursorColor: tokens.selectionBg,
                    onSubmitted: (_) => _submitTerminalCommand(),
                  ),
                ),
                InkWell(
                  onTap: _submitTerminalCommand,
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 6),
                    child: Text(
                      'Run',
                      style: TextStyle(
                        color: tokens.accent,
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      );
    }
    if (_bottomTab == 'polyglot') {
      if (_polyglotEdges.isEmpty) {
        return SingleChildScrollView(
          child: Text(
            _polyglotSummary,
            style: TextStyle(
              color: tokens.textPrimary,
              fontFamily: 'monospace',
              fontSize: 12,
            ),
          ),
        );
      }
      return ListView.builder(
        itemCount: _polyglotEdges.length,
        itemBuilder: (BuildContext ctx, int idx) {
          final Map<String, dynamic> e = _polyglotEdges[idx];
          final String kind = (e['kind'] as String?) ?? '';
          final String contract = (e['contract'] as String?) ?? '';
          final Map<String, dynamic> goSide =
              e['goSide'] as Map<String, dynamic>? ?? const <String, dynamic>{};
          final Map<String, dynamic> dartSide =
              e['dartSide'] as Map<String, dynamic>? ?? const <String, dynamic>{};
          final String goPath = (goSide['path'] as String?) ?? '';
          final int goLine = (goSide['line'] as num?)?.toInt() ?? 1;
          final String dartPath = (dartSide['path'] as String?) ?? '';
          final int dartLine = (dartSide['line'] as num?)?.toInt() ?? 1;
          return InkWell(
            onTap: () {
              if (goPath.isNotEmpty && File(goPath).existsSync()) {
                _openWorkspaceFile(goPath);
              } else {
                setState(() => _statusMessage = 'Polyglot edge [$kind] $contract -> $goPath:$goLine');
              }
            },
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 2),
              child: Text(
                '[$kind] $contract   Go: $goPath:$goLine  ↔  Dart: $dartPath:$dartLine',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontFamily: 'monospace',
                  fontSize: 11.5,
                ),
              ),
            ),
          );
        },
      );
    }
    final String bodyText = _bottomTab == 'debug'
        ? _debugSummary
        : (_bottomTab == 'problems' ? _problemsSummary : _statusMessage);
    return SingleChildScrollView(
      child: Text(
        bodyText,
        style: TextStyle(
          color: tokens.textPrimary,
          fontFamily: 'monospace',
          fontSize: 12,
        ),
      ),
    );
  }

  Future<void> _refreshFlutterInspector() async {
    try {
      final dynamic devRaw =
          await widget.client.dispatchCommand('flutter.devices', const <String, dynamic>{});
      final dynamic treeRaw =
          await widget.client.dispatchCommand('flutter.widgetTree', const <String, dynamic>{});
      if (!mounted) return;
      setState(() {
        if (devRaw is Map<String, dynamic>) {
          final List<dynamic> list = devRaw['devices'] as List<dynamic>? ?? const <dynamic>[];
          _flutterDevices = list
              .whereType<Map<String, dynamic>>()
              .map(FlutterDeviceDto.fromJson)
              .toList(growable: false);
        }
        if (treeRaw is Map<String, dynamic>) {
          _vmInspectorAttached = (treeRaw['attached'] as bool?) ?? false;
          final dynamic root = treeRaw['root'];
          _liveWidgetRoot =
              root is Map<String, dynamic> ? WidgetInspectorNodeDto.fromJson(root) : null;
        }
        _statusMessage = _vmInspectorAttached
            ? 'Flutter Widget Inspector synced from live Dart VM Service'
            : 'Flutter Widget Inspector: VM Service unattached (launch Flutter app to inspect)';
      });
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'flutter.widgetTree failed: $err');
      }
    }
  }

  Future<void> _selectInspectorNode(WidgetInspectorNodeDto node) async {
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'flutter.selectWidget',
        <String, dynamic>{'widgetId': node.id},
      );
      if (node.sourcePath.isNotEmpty && File(node.sourcePath).existsSync()) {
        await _openWorkspaceFile(node.sourcePath);
      }
      if (mounted) {
        setState(() {
          _statusMessage = 'Selected widget ${node.widgetType} (${node.sourcePath}:${node.line}) → $res';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'flutter.selectWidget failed: $err');
      }
    }
  }

  Widget _buildFlutterInspectorDock(MachTokens tokens, {double? width}) {
    return Container(
      width: width ?? _layout.rightWidth,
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
                style: IconButton.styleFrom(
                  minimumSize: const Size(24, 24),
                  padding: EdgeInsets.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                tooltip: 'Refresh Live Widget Tree',
                icon: Icon(Icons.refresh, size: 14, color: tokens.accent),
                onPressed: _refreshFlutterInspector,
              ),
              IconButton(
                style: IconButton.styleFrom(
                  minimumSize: const Size(24, 24),
                  padding: EdgeInsets.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                tooltip: 'Debug Flutter / Dart Target',
                icon: Icon(Icons.bug_report_outlined, size: 14, color: tokens.runGreen),
                onPressed: () => _invokeCommand(
                  'debug.startDart',
                  <String, dynamic>{
                    'mode': 'debug',
                    if (widget.workspaceDir != null && widget.workspaceDir!.isNotEmpty)
                      'workingDir': widget.workspaceDir,
                  },
                ),
              ),
              IconButton(
                style: IconButton.styleFrom(
                  minimumSize: const Size(24, 24),
                  padding: EdgeInsets.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                tooltip: 'Detach Flutter Inspector',
                icon: Icon(Icons.open_in_new, size: 14, color: tokens.textSecondary),
                onPressed: () => _toggleDetachPanel('flutterInspector'),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            _vmInspectorAttached
                ? 'VM Service: attached · ${_flutterDevices.length} device(s)'
                : 'VM Service: unattached · ${_flutterDevices.length} device(s)',
            style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
          ),
          const SizedBox(height: 6),
          Expanded(child: _buildFlutterInspectorBody(tokens)),
        ],
      ),
    );
  }

  Widget _buildFlutterInspectorBody(MachTokens tokens) {
    final WidgetInspectorNodeDto? liveRoot = _liveWidgetRoot;
    if (_vmInspectorAttached && liveRoot != null) {
      final List<(WidgetInspectorNodeDto, int)> flattened = <(WidgetInspectorNodeDto, int)>[];
      void visit(WidgetInspectorNodeDto n, int depth) {
        flattened.add((n, depth));
        for (final WidgetInspectorNodeDto ch in n.children) {
          visit(ch, depth + 1);
        }
      }
      visit(liveRoot, 0);
      return ListView.builder(
        itemCount: flattened.length,
        itemBuilder: (BuildContext ctx, int idx) {
          final (WidgetInspectorNodeDto node, int depth) = flattened[idx];
          return InkWell(
            onTap: () => _selectInspectorNode(node),
            child: Padding(
              padding: EdgeInsets.only(left: depth * 12.0, top: 2, bottom: 2),
              child: Text(
                '${node.widgetType}${node.line > 0 ? ' :${node.line}' : ''}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontFamily: 'monospace',
                  fontSize: 11.5,
                ),
              ),
            ),
          );
        },
      );
    }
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
    final String caretLabel =
        carets > 1 ? '$carets carets' : 'Ln ${_activeSnapshot.activeLine + 1}, Col $activeCol';
    final int activeJobs = _jobs.where((JobInfoDto j) => j.isActive).length;
    final String jobsLabel = activeJobs > 0 ? 'Jobs: $activeJobs running (Cancel)' : 'Jobs: Idle (Reindex)';

    return Container(
      height: 24,
      padding: const EdgeInsets.symmetric(horizontal: 10),
      decoration: BoxDecoration(
        color: tokens.statusBarBg,
        border: Border(top: BorderSide(color: tokens.borderSubtle)),
      ),
      child: Row(
        children: <Widget>[
          Expanded(
            flex: 3,
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  Text(connLabel, style: TextStyle(color: tokens.textSecondary, fontSize: 11)),
                  const SizedBox(width: 10),
                  InkWell(
                    onTap: _startOrCancelBackgroundIndex,
                    child: Text(
                      jobsLabel,
                      style: TextStyle(
                        color: activeJobs > 0 ? tokens.accent : tokens.textSecondary,
                        fontSize: 11,
                      ),
                    ),
                  ),
                  const SizedBox(width: 10),
                  InkWell(
                    onTap: _toggleVimMode,
                    child: Text(
                      _vimEnabled ? 'VIM: ${_vimMode.toUpperCase()}' : 'Vim: Off',
                      style: TextStyle(
                        color: _vimEnabled ? tokens.accent : tokens.textSecondary,
                        fontSize: 11,
                        fontWeight: _vimEnabled ? FontWeight.w600 : FontWeight.w400,
                      ),
                    ),
                  ),
                  const SizedBox(width: 10),
                  InkWell(
                    onTap: _cycleLocale,
                    child: Text(
                      'Locale: ${_l10n.locale}',
                      style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                    ),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(width: 8),
          InkWell(
            onTap: () => _adjustZoom(-0.10),
            child: Tooltip(
              message: 'Zoom Out (Ctrl+-)',
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 3),
                child: Text('−', style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
              ),
            ),
          ),
          InkWell(
            onTap: _resetZoom,
            child: Tooltip(
              message: 'Reset Zoom (Ctrl+0)',
              child: Text(
                '${(widget.zoom * 100).round()}%',
                style: TextStyle(color: tokens.textSecondary, fontSize: 11),
              ),
            ),
          ),
          InkWell(
            onTap: () => _adjustZoom(0.10),
            child: Tooltip(
              message: 'Zoom In (Ctrl+=)',
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 3),
                child: Text('+', style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
              ),
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            flex: 2,
            child: Text(
              'Theme: ${tokens.displayName}  ·  $caretLabel  ·  UTF-8  ·  Go / Flutter',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.right,
              style: TextStyle(color: tokens.textSecondary, fontSize: 11),
            ),
          ),
        ],
      ),
    );
  }
}

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart' show setEquals;
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:xterm/xterm.dart';

import '../editor/completion_popup.dart';
import '../editor/find_replace_bar.dart';
import '../editor/interactive_editor.dart';
import '../editor/signature_help_popup.dart';
import '../i18n/mach_l10n.dart';
import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'agent_workspace_pane.dart';
import 'debug_panel.dart';
import 'dock_splitter.dart';
import 'find_in_files_dialog.dart';
import 'folder_picker_dialog.dart';
import 'ide_navigation_dialogs.dart';
import 'keymap_dialog.dart';
import 'local_history_dialog.dart';
import 'markdown_preview_pane.dart';
import 'new_project_dialog.dart';
import 'plugins_ai_dialog.dart';
import 'recent_files_dialog.dart';
import 'right_inspector_dock.dart';
import 'run_configs_dialog.dart';
import 'run_output_panel.dart';
import 'search_everywhere_dialog.dart';
import 'settings_dialog.dart';
import 'shortcut_hint.dart';
import 'side_by_side_diff_dialog.dart';
import 'terminal_panel.dart';
import 'three_way_merge_dialog.dart';
import 'tools_profiler_panels.dart';
import 'update_dialog.dart';
import 'vcs_panel.dart';
import 'welcome_screen.dart';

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
    this.onSetTheme,
    this.workspaceDir,
    this.fallbackWorkspaceDir,
    this.showWelcomeIfEmpty = false,
    this.showStartupSplash,
    this.autoBootstrap = false,
    this.zoom = 1.0,
    this.defaultZoom = 1.0,
    this.onZoomChanged,
    this.onOpenInNewWindow,
  });

  final MachEngineClient client;
  final EditorDisplaySnapshotDto initialSnapshot;
  final VoidCallback onCycleTheme;
  final Future<void> Function(String themeId)? onSetTheme;
  final String? workspaceDir;
  final String? fallbackWorkspaceDir;
  final bool showWelcomeIfEmpty;
  final bool? showStartupSplash;
  final bool autoBootstrap;
  final double zoom;
  final double defaultZoom;
  final ValueChanged<double>? onZoomChanged;
  final Future<bool> Function(String targetDir)? onOpenInNewWindow;

  @override
  State<MachShell> createState() => MachShellState();
}

class MachShellState extends State<MachShell> with WidgetsBindingObserver {
  DockLayoutDto _layout = const DockLayoutDto();
  (bool, bool, bool)? _savedIslandsBeforeCollapseAll;
  bool _showWelcomeScreen = false;
  bool _splashMounted = false;
  bool _splashVisible = false;
  bool _splashMinElapsed = false;
  bool _bootstrapFinished = false;
  Timer? _splashMinTimer;
  Timer? _splashMaxTimer;
  Timer? _splashUnmountTimer;
  KeymapProfileDto? _keymapProfile;
  List<JobInfoDto> _jobs = const <JobInfoDto>[];
  String _bottomTab = 'run'; // 'run' | 'problems' | 'debug' | 'polyglot' | 'git' | 'terminal' | 'profiler' | 'tools'
  bool _agentViewOpen = false;
  bool _agentViewMounted = false;
  bool _agentRunning = false;
  bool _searchEverywhereOpen = false;
  bool _shiftPressedAlone = false;
  DateTime? _lastSoloShiftTapAt;
  final GlobalKey<MachAgentWorkspacePaneState> _agentWorkspaceKey =
      GlobalKey<MachAgentWorkspacePaneState>();
  Map<String, dynamic>? _pendingAgentAttachment;
  String? _pendingAgentPrompt;
  String _problemsSummary = 'Problems: 0 errors, 0 warnings across open buffers';
  String _debugSummary = 'Debugger: idle (click Go, Flutter, or Java to launch adapter)';
  bool _debugAttached = false;
  String _debugAdapter = '';
  String _debugStatusLabel = 'idle';
  String _debugInstallHint = '';
  List<Map<String, dynamic>> _debugGoroutines = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _debugFrames = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _debugLocals = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _debugWatches = const <Map<String, dynamic>>[];
  int _debugActiveThreadId = 0;
  int _debugActiveFrameId = 0;
  final FocusNode _debugEvalFocusNode = FocusNode();
  bool _gitHunkPopoverOpen = false;
  Map<String, dynamic>? _gitHunkPopoverData;
  Offset _gitHunkPopoverAnchor = const Offset(96, 32);
  Timer? _gitGutterDebounceTimer;
  bool _sigHelpOpen = false;
  List<Map<String, dynamic>> _sigHelpSignatures = const <Map<String, dynamic>>[];
  int _sigHelpActiveSignature = 0;
  int _sigHelpActiveParameter = 0;
  String _sigHelpSource = 'stub-index';
  bool _sigHelpLspAttached = false;
  Offset _sigHelpAnchor = const Offset(96, 32);
  String _polyglotSummary = 'API Bridge: click BRIDGE to inspect Go <-> Flutter links';
  List<Map<String, dynamic>> _polyglotEdges = const <Map<String, dynamic>>[];
  String _gitBranch = '';
  int _gitAhead = 0;
  int _gitBehind = 0;
  bool _gitIsRepo = false;
  bool _gitMerging = false;
  int _gitConflicts = 0;
  List<Map<String, dynamic>> _gitFiles = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _gitCommits = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _gitBranches = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _gitRemotes = const <Map<String, dynamic>>[];
  String? _gitSelectedFilePath;
  bool _gitSelectedFileStaged = false;
  List<Map<String, dynamic>> _gitSelectedDiffHunks = const <Map<String, dynamic>>[];
  bool _gitDiffLoading = false;
  String _gitSummary = 'Git: click GIT to inspect branch, changed files, and 3-way conflicts';
  final List<TerminalTabSession> _terminalTabs = <TerminalTabSession>[];
  int _activeTerminalIndex = 0;
  int? _splitTerminalIndex;
  int _terminalTabSeq = 0;
  Timer? _terminalPollTimer;
  final Set<String> _pinnedTabPaths = <String>{};
  bool _markdownPreviewOpen = false;
  String _markdownPreviewText = '';
  Map<String, dynamic>? _lastHttpResponse;
  String _updateAvailableVersion = '';
  Map<String, dynamic>? _updateInfo;

  TerminalTabSession? get _activeTerminalTab {
    if (_terminalTabs.isEmpty) return null;
    final int idx = _activeTerminalIndex.clamp(0, _terminalTabs.length - 1);
    return _terminalTabs[idx];
  }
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
  // Context-aware Right Inspector Dock (Gradle / Maven / Go / Structure / Flutter).
  final Set<String> _workspaceFacets = <String>{};
  RightDockTab? _rightDockTab;
  Map<String, dynamic>? _gradleProject;
  bool _loadingGradle = false;
  String? _gradleLoadedDir;
  Map<String, dynamic>? _javaToolchain;
  List<Map<String, dynamic>> _javaTargets = const <Map<String, dynamic>>[];
  Map<String, dynamic>? _goToolchain;
  bool _goLspAttached = false;
  List<Map<String, dynamic>> _goTargets = const <Map<String, dynamic>>[];
  String? _goLoadedDir;

  bool _vmInspectorAttached = false;
  WidgetInspectorNodeDto? _liveWidgetRoot;
  List<FlutterDeviceDto> _flutterDevices = const <FlutterDeviceDto>[];
  String _selectedRunConfig = 'Full Stack: Go Engine + Flutter Desktop';
  String _statusMessage = 'Ready';
  bool _outputCopied = false;
  Timer? _outputCopiedTimer;
  late final ValueNotifier<EditorDisplaySnapshotDto> _snapshotNotifier;
  EditorDisplaySnapshotDto get _activeSnapshot => _snapshotNotifier.value;
  set _activeSnapshot(EditorDisplaySnapshotDto value) => _snapshotNotifier.value = value;

  // Tier 1 Pillar 1: Live external file watcher sync & dirty-buffer conflict tracking.
  Timer? _workspaceWatchTimer;
  int _workspaceWatchVersion = 0;
  bool _workspaceWatchInFlight = false;
  final Set<String> _diskConflictDocIds = <String>{};

  // Tier 1 Pillar 2: Independent split editor pane state (different files side-by-side).
  late final ValueNotifier<EditorDisplaySnapshotDto?> _secondarySnapshotNotifier;
  final List<Map<String, dynamic>> _secondaryTabs = <Map<String, dynamic>>[];
  int _focusedEditorPane = 0; // 0 = primary, 1 = secondary

  // Tier 1 Pillar 3: Live streaming Run / Gradle output + interactive Test Results Tree.
  StreamRunState? _activeStreamRun;
  Timer? _streamRunPollTimer;
  bool _streamRunPollInFlight = false;

  // Tier 2: Docked Find Usages (Alt+F7), Git Stashes, and Inline Git Blame.
  String _usagesSymbol = '';
  String _usagesSource = 'stub-index';
  int _usagesCount = 0;
  List<Map<String, dynamic>> _usageFileGroups = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _gitStashes = const <Map<String, dynamic>>[];
  String _blameLoadedPath = '';
  String? _blameLoadingPath;
  Map<int, Map<String, dynamic>> _activeBlameByLine = const <int, Map<String, dynamic>>{};
  bool _softWrapEnabled = false;
  bool _autoSaveEnabled = true;
  Timer? _autoSaveTimer;
  double _uiFontSize = 14.0;
  double _editorFontSize = 14.0;
  bool _fontLigatures = false;
  int _tabSize = 4;
  bool _restoringTabs = false;
  String? _activeWorkspaceDir;
  final List<String> _closedTabPaths = <String>[];
  final List<(String, int, int)> _navBackStack = <(String, int, int)>[];
  final List<(String, int, int)> _navForwardStack = <(String, int, int)>[];
  bool _navigatingHistory = false;
  Map<int, String> _gitLineChanges = const <int, String>{};

  // M13: Multi-tab editor strip, recursive collapsible Project file tree, and inline Find/Replace.
  final List<Map<String, dynamic>> _openTabs = <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _treeEntries = const <Map<String, dynamic>>[];
  final Set<String> _expandedDirs = <String>{'engine', 'engine/session', 'apps'};
  String _selectedTreePath = '';
  String? _treeDropTargetDir;
  Timer? _treeHoverExpandTimer;
  final FocusNode _projectTreeFocusNode = FocusNode(debugLabel: 'MachProjectTreeFocus');
  final ScrollController _projectTreeScrollController = ScrollController();
  bool _projectTreeFocused = false;
  String? _treeClipboardPath;
  bool _treeClipboardCut = false;
  bool _showFindBar = false;
  bool _showReplaceRow = false;
  bool _findCaseSensitive = false;
  bool _findWholeWord = false;
  bool _findRegex = false;
  List<Map<String, dynamic>> _findMatches = const <Map<String, dynamic>>[];
  int _activeFindMatchIndex = 0;
  String _findError = '';
  final TextEditingController _findController = TextEditingController();
  final TextEditingController _replaceController = TextEditingController();
  final FocusNode _findFocusNode = FocusNode(debugLabel: 'MachFindInputFocus');

  // M14: Inline Completion Popup, Quick Docs / Hover Card, and clickable PROBLEMS rows.
  bool _completionOpen = false;
  List<Map<String, dynamic>> _completionItems = const <Map<String, dynamic>>[];
  int _completionSelectedIndex = 0;
  String _completionSource = 'stub-index';
  String _completionPrefix = '';
  bool _completionLspAttached = false;
  int _completionReplaceStart = 0;
  int _completionReplaceEnd = 0;
  int _completionRequestSeq = 0;
  Offset _completionAnchor = const Offset(96, 32);

  bool _hoverOpen = false;
  String _hoverSymbol = '';
  String _hoverSignature = '';
  String _hoverDoc = '';
  String _hoverSource = 'stub-index';
  bool _hoverLspAttached = false;
  List<Map<String, dynamic>> _hoverDiagnostics = const <Map<String, dynamic>>[];
  Offset _hoverAnchor = const Offset(96, 32);

  List<Map<String, dynamic>> _problemItems = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _recentProjects = const <Map<String, dynamic>>[];

  String get activeDocPath => _activeSnapshot.path;
  String get editorSplitMode => _layout.editorSplitMode;
  String? get _currentWorkspaceDir => _activeWorkspaceDir ?? widget.workspaceDir;

  static const String _editRunConfigsSentinel = '__mach_edit_run_configs__';

  List<Map<String, dynamic>> _runConfigItems = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': 'compound:go+flutter',
      'name': 'Full Stack: Go Engine + Flutter Desktop',
      'kind': 'compound.fullstack',
      'workingDir': '',
      'target': '',
      'compoundIds': <String>['go-test:mach.dev', 'flutter-run:mach_desktop'],
    },
    <String, dynamic>{
      'id': 'go-test:mach.dev',
      'name': 'Go Tests (mach.dev) · dlv-dap',
      'kind': 'go.test',
      'workingDir': '',
      'target': './...',
    },
    <String, dynamic>{
      'id': 'flutter-run:mach_desktop',
      'name': 'Flutter Run (mach_desktop) · dart-dap',
      'kind': 'flutter.app',
      'workingDir': 'apps/mach_desktop',
      'target': 'lib/main.dart',
    },
  ];

  void _applyRunConfigurationsList(
    List<dynamic> rawCfgs, {
    String? selectName,
    String? selectId,
    bool preferLast = false,
  }) {
    final List<Map<String, dynamic>> parsed = <Map<String, dynamic>>[];
    final Set<String> seenIds = <String>{};
    for (int i = 0; i < rawCfgs.length; i++) {
      final dynamic item = rawCfgs[i];
      if (item is! Map<String, dynamic>) continue;
      final String name = ((item['name'] as String?) ?? '').trim();
      if (name.isEmpty) continue;
      String id = ((item['id'] as String?) ?? '').trim();
      if (id.isEmpty) id = 'cfg-$i-$name';
      if (!seenIds.add(id)) continue;
      final Map<String, dynamic> copy = Map<String, dynamic>.from(item);
      copy['id'] = id;
      parsed.add(copy);
    }

    _runConfigItems = parsed;
    if (parsed.isEmpty) {
      _selectedRunConfig = '';
      return;
    }
    if (selectId != null && selectId.isNotEmpty) {
      final Map<String, dynamic>? byId = parsed.cast<Map<String, dynamic>?>().firstWhere(
        (Map<String, dynamic>? c) => c?['id'] == selectId,
        orElse: () => null,
      );
      if (byId != null) {
        _selectedRunConfig = (byId['name'] as String?) ?? _selectedRunConfig;
        return;
      }
    }
    if (selectName != null && selectName.isNotEmpty) {
      if (parsed.any((Map<String, dynamic> c) => c['name'] == selectName)) {
        _selectedRunConfig = selectName;
        return;
      }
    }
    if (!parsed.any((Map<String, dynamic> c) => c['name'] == _selectedRunConfig)) {
      _selectedRunConfig = ((preferLast ? parsed.last : parsed.first)['name'] as String?) ?? '';
    }
  }

  Map<String, dynamic>? _selectedRunConfigItem() {
    for (final Map<String, dynamic> c in _runConfigItems) {
      if (c['name'] == _selectedRunConfig) return c;
    }
    return _runConfigItems.isNotEmpty ? _runConfigItems.first : null;
  }

  Future<void> _refreshRunConfigurations({
    String? selectName,
    String? selectId,
    Set<String>? previousIds,
    bool preferLast = false,
  }) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'run.listConfigurations',
        const <String, dynamic>{},
      );
      if (!mounted || raw is! List<dynamic>) return;
      String? newlyAddedId = selectId;
      if (newlyAddedId == null && previousIds != null) {
        for (final dynamic item in raw) {
          if (item is Map<String, dynamic>) {
            final String id = (item['id'] as String?) ?? '';
            if (id.isNotEmpty && !previousIds.contains(id)) {
              newlyAddedId = id;
            }
          }
        }
      }
      setState(() {
        _applyRunConfigurationsList(
          raw,
          selectName: selectName,
          selectId: newlyAddedId,
          preferLast: preferLast,
        );
      });
    } catch (_) {}
  }

  Future<void> _openEditRunConfigurationsDialog() async {
    await _refreshRunConfigurations();
    if (!mounted) return;
    final RunConfigsDialogResult? result = await showDialog<RunConfigsDialogResult>(
      context: context,
      builder: (BuildContext ctx) => RunConfigurationsDialog(
        client: widget.client,
        initialConfigurations: _runConfigItems,
        initialSelectedName: _selectedRunConfig,
        defaultWorkingDir: _currentWorkspaceDir ?? '',
      ),
    );
    if (result == null || !mounted) return;
    setState(() {
      _applyRunConfigurationsList(
        result.configurations,
        selectName: result.selectedName,
      );
    });
    if (result.runImmediately && _selectedRunConfig.isNotEmpty) {
      await _startSelectedRunConfig();
    }
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    HardwareKeyboard.instance.addHandler(_handleGlobalDoubleShift);
    _snapshotNotifier = ValueNotifier<EditorDisplaySnapshotDto>(widget.initialSnapshot);
    _secondarySnapshotNotifier = ValueNotifier<EditorDisplaySnapshotDto?>(null);
    _activeWorkspaceDir = widget.workspaceDir;
    _ensureTabForSnapshot(_activeSnapshot);
    if (widget.client.supportsLiveFileWatch) {
      _startWorkspaceWatchTimer();
    }
    final bool useSplash = widget.showStartupSplash ?? (widget.client is UnixSocketEngineClient);
    if (useSplash) {
      _splashMounted = true;
      _splashVisible = true;
      _splashMinTimer = Timer(const Duration(milliseconds: 450), () {
        _splashMinElapsed = true;
        _tryDismissStartupSplash();
      });
      _splashMaxTimer = Timer(const Duration(milliseconds: 1600), _dismissStartupSplash);
    }
    if (widget.client is UnixSocketEngineClient || widget.autoBootstrap) {
      Future<void>.microtask(_bootstrapFromDaemon);
      Future<void>.microtask(_checkForUpdatesOnStartup);
    } else {
      Future<void>.microtask(_checkForUpdatesOnStartup);
      Future<void>.microtask(() async {
        try {
          await _loadKeymapAndJobs();
          if (widget.showWelcomeIfEmpty) {
            final String? wsDir = await _resolveStartupWorkspaceDir();
            if (wsDir == null || wsDir.isEmpty) {
              if (mounted) {
                setState(() => _showWelcomeScreen = true);
              }
              return;
            }
          }
          await _refreshWorkspaceTree();
          await _refreshGitBranchHeader();
          await _refreshGitGutterForActiveDoc();
        } finally {
          _bootstrapFinished = true;
          _tryDismissStartupSplash();
        }
      });
    }
  }

  void _tryDismissStartupSplash() {
    if (!_splashMounted || !_splashVisible) return;
    if (_splashMinElapsed && _bootstrapFinished) {
      _dismissStartupSplash();
    }
  }

  void _dismissStartupSplash() {
    _splashMinTimer?.cancel();
    _splashMaxTimer?.cancel();
    if (!_splashMounted || !_splashVisible) return;
    if (mounted) {
      setState(() => _splashVisible = false);
    } else {
      _splashVisible = false;
    }
    _splashUnmountTimer?.cancel();
    _splashUnmountTimer = Timer(const Duration(milliseconds: 280), () {
      if (mounted) {
        setState(() => _splashMounted = false);
      } else {
        _splashMounted = false;
      }
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.inactive ||
        state == AppLifecycleState.paused ||
        state == AppLifecycleState.detached ||
        state == AppLifecycleState.hidden) {
      if (_autoSaveEnabled) {
        _autoSaveAll(skipFormat: true, reason: 'autosave');
      }
      _persistWorkspaceTabs();
    }
  }

  @override
  void dispose() {
    HardwareKeyboard.instance.removeHandler(_handleGlobalDoubleShift);
    WidgetsBinding.instance.removeObserver(this);
    _splashMinTimer?.cancel();
    _splashMaxTimer?.cancel();
    _splashUnmountTimer?.cancel();
    _autoSaveTimer?.cancel();
    _gitGutterDebounceTimer?.cancel();
    _debugEvalFocusNode.dispose();
    _outputCopiedTimer?.cancel();
    _treeHoverExpandTimer?.cancel();
    _logPollTimer?.cancel();
    _terminalPollTimer?.cancel();
    _workspaceWatchTimer?.cancel();
    _streamRunPollTimer?.cancel();
    for (final TerminalTabSession tab in _terminalTabs) {
      tab.dispose();
    }
    _terminalTabs.clear();
    _findController.dispose();
    _replaceController.dispose();
    _findFocusNode.dispose();
    _projectTreeFocusNode.dispose();
    _projectTreeScrollController.dispose();
    _snapshotNotifier.dispose();
    _secondarySnapshotNotifier.dispose();
    super.dispose();
  }

  /// Updates the active editor snapshot on the fast path via [_snapshotNotifier]
  /// so typing, cursor movement, and scrolling only rebuild the editor viewport,
  /// breadcrumbs, and status-bar cursor indicator instead of the entire shell.
  void _applySnapshotFast(EditorDisplaySnapshotDto next) {
    final EditorDisplaySnapshotDto prev = _snapshotNotifier.value;
    final bool chromeChanged = prev.docId != next.docId ||
        prev.path != next.path ||
        prev.dirty != next.dirty ||
        !_openTabs.any((Map<String, dynamic> t) => t['docId'] == next.docId);
    _snapshotNotifier.value = next;
    final EditorDisplaySnapshotDto? sec = _secondarySnapshotNotifier.value;
    if (sec != null && sec.docId == next.docId) {
      _secondarySnapshotNotifier.value = next;
    }
    if (chromeChanged && mounted) {
      setState(() {
        _ensureTabForSnapshot(next);
        if (!next.dirty) {
          _diskConflictDocIds.remove(next.docId);
        }
      });
    }
  }

  void _applySecondarySnapshotFast(EditorDisplaySnapshotDto next) {
    final EditorDisplaySnapshotDto? prev = _secondarySnapshotNotifier.value;
    final bool chromeChanged = prev == null ||
        prev.docId != next.docId ||
        prev.path != next.path ||
        prev.dirty != next.dirty ||
        !_secondaryTabs.any((Map<String, dynamic> t) => t['docId'] == next.docId);
    _secondarySnapshotNotifier.value = next;
    if (_activeSnapshot.docId == next.docId) {
      _snapshotNotifier.value = next;
    }
    if (chromeChanged && mounted) {
      setState(() {
        _ensureSecondaryTabForSnapshot(next);
        if (!next.dirty) {
          _diskConflictDocIds.remove(next.docId);
        }
      });
    }
  }

  void _ensureSecondaryTabForSnapshot(EditorDisplaySnapshotDto snap) {
    if (snap.docId.isEmpty) return;
    final int idx = _secondaryTabs.indexWhere((Map<String, dynamic> t) => t['docId'] == snap.docId);
    final String label = snap.path.isNotEmpty ? snap.path.split('/').last : snap.docId;
    final Map<String, dynamic> entry = <String, dynamic>{
      'docId': snap.docId,
      'path': snap.path,
      'label': label,
      'dirty': snap.dirty,
    };
    if (idx >= 0) {
      _secondaryTabs[idx] = entry;
    } else {
      _secondaryTabs.add(entry);
    }
  }

  void _startWorkspaceWatchTimer() {
    _workspaceWatchTimer?.cancel();
    _workspaceWatchTimer = Timer.periodic(
      const Duration(milliseconds: 600),
      (_) => unawaited(_pollWorkspaceChanges()),
    );
  }

  Future<void> _pollWorkspaceChanges() async {
    if (!mounted || _workspaceWatchInFlight || !widget.client.supportsLiveFileWatch) {
      return;
    }
    _workspaceWatchInFlight = true;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.pollChanges',
        <String, dynamic>{'since': _workspaceWatchVersion},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final int nextVersion = (raw['version'] as num?)?.toInt() ?? _workspaceWatchVersion;
      if (nextVersion > _workspaceWatchVersion) {
        _workspaceWatchVersion = nextVersion;
      }
      if (raw['hasChanges'] != true) return;

      final bool treeChanged = raw['treeChanged'] == true;
      final bool gitChanged = raw['gitChanged'] == true;
      final List<String> reloadedDocs = (raw['reloadedDocs'] as List<dynamic>? ?? const <dynamic>[])
          .whereType<String>()
          .toList(growable: false);
      final List<String> conflictDocs = (raw['conflictDocs'] as List<dynamic>? ?? const <dynamic>[])
          .whereType<String>()
          .toList(growable: false);

      if (reloadedDocs.isNotEmpty || conflictDocs.isNotEmpty) {
        setState(() {
          for (final String id in reloadedDocs) {
            _diskConflictDocIds.remove(id);
          }
          _diskConflictDocIds.addAll(conflictDocs);
        });
      }

      for (final String docId in reloadedDocs) {
        if (docId == _activeSnapshot.docId) {
          await _refreshActiveSnapshot();
        }
        final EditorDisplaySnapshotDto? sec = _secondarySnapshotNotifier.value;
        if (sec != null && sec.docId == docId) {
          final dynamic secRaw = await widget.client.dispatchCommand(
            'editor.displaySnapshot',
            <String, dynamic>{'docId': docId, 'startLine': sec.startLine, 'maxLines': 120},
          );
          if (mounted && secRaw is Map<String, dynamic>) {
            _applySecondarySnapshotFast(EditorDisplaySnapshotDto.fromJson(secRaw));
          }
        }
      }

      if (treeChanged) {
        unawaited(_refreshWorkspaceTree());
      }
      if (gitChanged) {
        unawaited(_refreshGitBranchHeader());
        unawaited(_refreshGitGutterForActiveDoc());
      }
    } catch (_) {
      // Transient watcher poll errors should never disrupt editing.
    } finally {
      _workspaceWatchInFlight = false;
    }
  }

  Future<void> _reloadConflictedDoc(String docId) async {
    try {
      await widget.client.dispatchCommand('doc.reload', <String, dynamic>{'docId': docId});
      if (!mounted) return;
      setState(() {
        _diskConflictDocIds.remove(docId);
        _statusMessage = 'Reloaded $docId from disk';
      });
      if (_activeSnapshot.docId == docId) {
        await _refreshActiveSnapshot();
      }
      final EditorDisplaySnapshotDto? sec = _secondarySnapshotNotifier.value;
      if (sec != null && sec.docId == docId) {
        final dynamic secRaw = await widget.client.dispatchCommand(
          'editor.displaySnapshot',
          <String, dynamic>{'docId': docId, 'startLine': sec.startLine, 'maxLines': 120},
        );
        if (mounted && secRaw is Map<String, dynamic>) {
          _applySecondarySnapshotFast(EditorDisplaySnapshotDto.fromJson(secRaw));
        }
      }
      unawaited(_refreshGitGutterForActiveDoc());
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'doc.reload failed: $err');
      }
    }
  }

  Widget? _buildDiskConflictBanner(MachTokens tokens) {
    final EditorDisplaySnapshotDto focusedSnap =
        (_layout.editorSplitMode == 'vertical' &&
                _focusedEditorPane == 1 &&
                _secondarySnapshotNotifier.value != null)
            ? _secondarySnapshotNotifier.value!
            : _activeSnapshot;
    if (!_diskConflictDocIds.contains(focusedSnap.docId)) {
      return null;
    }
    final String fileName = focusedSnap.path.isNotEmpty
        ? focusedSnap.path.split('/').last
        : focusedSnap.docId;
    return Container(
      key: const Key('mach_disk_conflict_banner'),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      decoration: BoxDecoration(
        color: tokens.headerBg,
        border: Border(bottom: BorderSide(color: tokens.errorRed)),
      ),
      child: Row(
        children: <Widget>[
          Icon(Icons.sync_problem_outlined, size: 15, color: tokens.errorRed),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              '"$fileName" changed on disk while you have unsaved edits.',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 11.5,
                fontWeight: FontWeight.w500,
              ),
            ),
          ),
          const SizedBox(width: 8),
          InkWell(
            key: const Key('mach_conflict_reload_btn'),
            onTap: () => unawaited(_reloadConflictedDoc(focusedSnap.docId)),
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
              decoration: BoxDecoration(
                color: tokens.panelBg,
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                border: Border.all(color: tokens.accent),
              ),
              child: Text(
                'Reload from Disk',
                style: TextStyle(
                  color: tokens.accent,
                  fontSize: 11,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
          ),
          const SizedBox(width: 6),
          InkWell(
            key: const Key('mach_conflict_keep_btn'),
            onTap: () => setState(() => _diskConflictDocIds.remove(focusedSnap.docId)),
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
              decoration: BoxDecoration(
                color: tokens.panelBg,
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                border: Border.all(color: tokens.borderSubtle),
              ),
              child: Text(
                'Keep My Edits',
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontSize: 11,
                  fontWeight: FontWeight.w500,
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  void _scheduleIdleAutoSave() {
    if (_markdownPreviewOpen && _isMarkdownPath(_activeSnapshot.path)) {
      unawaited(_refreshMarkdownPreview());
    }
    _gitGutterDebounceTimer?.cancel();
    _gitGutterDebounceTimer = Timer(const Duration(milliseconds: 450), () {
      if (!mounted) return;
      unawaited(_refreshGitGutterForActiveDoc());
    });
    if (!_autoSaveEnabled) return;
    _autoSaveTimer?.cancel();
    _autoSaveTimer = Timer(const Duration(milliseconds: 1500), () {
      if (!mounted || !_autoSaveEnabled || !_activeSnapshot.dirty) return;
      _autoSaveActiveDoc(skipFormat: true, reason: 'autosave');
    });
  }

  Future<void> _autoSaveActiveDoc({bool skipFormat = true, String reason = 'autosave'}) async {
    if (!_autoSaveEnabled || !_activeSnapshot.dirty) return;
    final String docId = _activeSnapshot.docId;
    if (docId.isEmpty || docId.startsWith('scratch')) return;
    if (_diskConflictDocIds.contains(docId)) return;
    try {
      await widget.client.dispatchCommand(
        'doc.save',
        <String, dynamic>{
          'docId': docId,
          'skipFormat': skipFormat,
          'reason': reason,
        },
      );
      if (mounted && _activeSnapshot.docId == docId) {
        await _refreshActiveSnapshot();
        await _refreshGitGutterForActiveDoc();
      }
    } catch (_) {}
  }

  Future<void> _autoSaveAll({bool skipFormat = true, String reason = 'autosave'}) async {
    if (!_autoSaveEnabled) return;
    try {
      await widget.client.dispatchCommand(
        'doc.saveAll',
        <String, dynamic>{'skipFormat': skipFormat, 'reason': reason},
      );
    } catch (_) {}
  }

  bool _isMarkdownPath(String path) {
    final String lower = path.toLowerCase();
    return lower.endsWith('.md') || lower.endsWith('.markdown');
  }

  Future<void> _refreshMarkdownPreview() async {
    final String docId = _activeSnapshot.docId;
    if (docId.isEmpty) return;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'doc.getText',
        <String, dynamic>{'docId': docId},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      setState(() {
        _markdownPreviewText = (raw['text'] as String?) ?? '';
      });
    } catch (_) {}
  }

  Future<void> _toggleMarkdownPreview() async {
    final bool next = !_markdownPreviewOpen;
    setState(() => _markdownPreviewOpen = next);
    if (next) {
      await _refreshMarkdownPreview();
    }
  }

  Future<void> _checkForUpdatesOnStartup() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'session.checkUpdate',
        const <String, dynamic>{'currentVersion': kMachVersion},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      if (raw['updateAvailable'] == true) {
        final String latest = (raw['latestVersion'] as String?) ?? '';
        if (latest.isNotEmpty) {
          setState(() {
            _updateAvailableVersion = latest;
            _updateInfo = Map<String, dynamic>.from(raw);
          });
        }
      }
    } catch (_) {}
  }

  Future<void> _openUpdateDialog({bool forceRefresh = false}) async {
    if (!mounted) return;
    await showDialog<void>(
      context: context,
      barrierDismissible: false,
      builder: (BuildContext ctx) => MachUpdateDialog(
        client: widget.client,
        currentVersion: kMachVersion,
        initialCheckResult: forceRefresh ? null : _updateInfo,
        onQuitToFinishUpdate: () async {
          try {
            await widget.client.dispatchCommand('doc.saveAll', const <String, dynamic>{'reason': 'update'});
          } catch (_) {}
          if (widget.client is UnixSocketEngineClient) {
            exit(0);
          } else if (mounted) {
            setState(() => _statusMessage = 'Ready to restart Mach IDE to finish update.');
          }
        },
      ),
    );
  }

  Future<void> _splitTerminalSession() async {
    if (_terminalTabs.isEmpty) {
      await _openNewTerminalTab();
    }
    final int leftIdx = _activeTerminalIndex;
    await _openNewTerminalTab();
    if (!mounted) return;
    if (_terminalTabs.length >= 2) {
      setState(() {
        _activeTerminalIndex = leftIdx.clamp(0, _terminalTabs.length - 1);
        _splitTerminalIndex = _terminalTabs.length - 1;
      });
    }
  }

  void _closeSplitTerminal() {
    if (_splitTerminalIndex == null) return;
    setState(() => _splitTerminalIndex = null);
  }

  void _togglePinTab(String docId) {
    setState(() {
      if (_pinnedTabPaths.contains(docId)) {
        _pinnedTabPaths.remove(docId);
      } else {
        _pinnedTabPaths.add(docId);
        // Move newly pinned tab right after existing pinned tabs.
        final int idx = _openTabs.indexWhere((Map<String, dynamic> t) => t['docId'] == docId);
        if (idx > 0) {
          final Map<String, dynamic> item = _openTabs.removeAt(idx);
          int insertAt = 0;
          while (insertAt < _openTabs.length &&
              _pinnedTabPaths.contains((_openTabs[insertAt]['docId'] as String?) ?? '')) {
            insertAt++;
          }
          _openTabs.insert(insertAt, item);
        }
      }
    });
  }

  Future<void> _closeOtherTabs(String keepDocId) async {
    final List<String> toClose = _openTabs
        .map((Map<String, dynamic> t) => (t['docId'] as String?) ?? '')
        .where((String id) =>
            id.isNotEmpty && id != keepDocId && !_pinnedTabPaths.contains(id))
        .toList(growable: false);
    for (final String id in toClose) {
      await _closeTab(id);
    }
  }

  Future<void> _closeAllTabs() async {
    final List<String> toClose = _openTabs
        .map((Map<String, dynamic> t) => (t['docId'] as String?) ?? '')
        .where((String id) => id.isNotEmpty && !_pinnedTabPaths.contains(id))
        .toList(growable: false);
    for (final String id in toClose) {
      if (_openTabs.length <= 1) break;
      await _closeTab(id);
    }
  }

  Future<void> _closeUnmodifiedTabs() async {
    final List<String> toClose = _openTabs
        .where((Map<String, dynamic> t) {
          final String id = (t['docId'] as String?) ?? '';
          if (id.isEmpty || _pinnedTabPaths.contains(id)) return false;
          final bool dirty = id == _activeSnapshot.docId
              ? _activeSnapshot.dirty
              : ((t['dirty'] as bool?) ?? false);
          return !dirty;
        })
        .map((Map<String, dynamic> t) => (t['docId'] as String?) ?? '')
        .toList(growable: false);
    for (final String id in toClose) {
      if (_openTabs.length <= 1) break;
      await _closeTab(id);
    }
  }

  void _revealFileInProjectTree(String absOrRelPath) {
    if (absOrRelPath.isEmpty) return;
    String rel = absOrRelPath;
    final String root = _currentWorkspaceDir ?? '';
    if (root.isNotEmpty && rel.startsWith('$root/')) {
      rel = rel.substring(root.length + 1);
    }
    final List<String> parts = rel.split('/');
    setState(() {
      String acc = '';
      for (int i = 0; i < parts.length - 1; i++) {
        acc = acc.isEmpty ? parts[i] : '$acc/${parts[i]}';
        _expandedDirs.add(acc);
      }
      _selectedTreePath = rel;
    });
    if (!_layout.showProject) {
      unawaited(_updateLayout(_layout.copyWith(showProject: true)));
    }
  }

  Future<void> _refreshGitGutterForActiveDoc() async {
    final String path = _activeSnapshot.path;
    final String docId = _activeSnapshot.docId;
    if (path.isEmpty) return;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.gutterDiff',
        <String, dynamic>{
          if (docId.isNotEmpty) 'docId': docId,
          'path': path,
        },
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final Map<int, String> next = <int, String>{};
      final List<dynamic> gutterRaw = raw['gutter'] as List<dynamic>? ?? const <dynamic>[];
      if (gutterRaw.isNotEmpty) {
        for (final dynamic g in gutterRaw) {
          if (g is! Map<String, dynamic>) continue;
          final int ln = (g['line'] as num?)?.toInt() ?? 0;
          final String kind = (g['kind'] as String?) ?? '';
          if (ln > 0 && kind.isNotEmpty) {
            next[ln] = kind;
          }
        }
      } else {
        final List<dynamic> hunks = raw['hunks'] as List<dynamic>? ?? const <dynamic>[];
        final RegExp hdrRe = RegExp(r'^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@');
        for (final dynamic h in hunks) {
          if (h is! Map<String, dynamic>) continue;
          final String patch = (h['patchText'] as String?) ?? '';
          int curNew = 0;
          bool sawMinusInBlock = false;
          for (final String ln in patch.split('\n')) {
            final RegExpMatch? m = hdrRe.firstMatch(ln);
            if (m != null) {
              curNew = int.tryParse(m.group(3) ?? '1') ?? 1;
              sawMinusInBlock = false;
              continue;
            }
            if (curNew <= 0) continue;
            if (ln.startsWith('-') && !ln.startsWith('---')) {
              sawMinusInBlock = true;
              next.putIfAbsent(curNew, () => 'deleted');
            } else if (ln.startsWith('+') && !ln.startsWith('+++')) {
              next[curNew] = sawMinusInBlock ? 'modified' : 'added';
              curNew++;
            } else if (ln.startsWith(' ')) {
              sawMinusInBlock = false;
              curNew++;
            }
          }
        }
      }
      if (mounted && _activeSnapshot.path == path) {
        setState(() => _gitLineChanges = next);
      }
    } catch (_) {}
  }

  void _recordNavLocation() {
    if (_navigatingHistory) return;
    final String p = _activeSnapshot.path;
    if (p.isEmpty) return;
    final int line1 = _activeSnapshot.activeLine + 1;
    final int col0 = _activeSnapshot.selections.isNotEmpty
        ? _activeSnapshot.selections.first.headCol
        : 0;
    final int col1 = col0 + 1;
    final (String, int, int) cur = (p, line1, col1);
    if (_navBackStack.isNotEmpty && _navBackStack.last == cur) return;
    _navBackStack.add(cur);
    if (_navBackStack.length > 60) {
      _navBackStack.removeAt(0);
    }
    _navForwardStack.clear();
    unawaited(
      widget.client.dispatchCommand(
        'navigate.record',
        <String, dynamic>{
          'path': p,
          if (_activeSnapshot.docId.isNotEmpty) 'docId': _activeSnapshot.docId,
          'line': line1,
          'col': col0,
        },
      ).catchError((_) => null),
    );
  }

  Future<void> _openRecentFilesDialog() async {
    final List<MachToolWindowEntry> toolWindows = <MachToolWindowEntry>[
      const MachToolWindowEntry(id: 'project', label: 'Project', icon: Icons.folder_outlined, shortcut: 'Alt+1'),
      const MachToolWindowEntry(id: 'run', label: 'Run', icon: Icons.play_circle_outline, shortcut: 'Alt+4'),
      const MachToolWindowEntry(id: 'debug', label: 'Debug', icon: Icons.bug_report_outlined, shortcut: 'Shift+F9'),
      const MachToolWindowEntry(id: 'problems', label: 'Problems', icon: Icons.error_outline, shortcut: 'Alt+6'),
      const MachToolWindowEntry(id: 'git', label: 'Git', icon: Icons.account_tree_outlined),
      const MachToolWindowEntry(id: 'terminal', label: 'Terminal', icon: Icons.terminal, shortcut: 'Alt+F12'),
      const MachToolWindowEntry(id: 'usages', label: 'Usages', icon: Icons.manage_search, shortcut: 'Alt+F7'),
      const MachToolWindowEntry(id: 'profiler', label: 'Profiler', icon: Icons.speed),
      const MachToolWindowEntry(id: 'tools', label: 'HTTP / DB', icon: Icons.storage),
    ];
    final MachRecentSwitcherResult? res = await showDialog<MachRecentSwitcherResult>(
      context: context,
      builder: (BuildContext _) => MachRecentFilesDialog(
        client: widget.client,
        toolWindows: toolWindows,
      ),
    );
    if (!mounted || res == null) return;
    if (res.toolWindowId != null) {
      final String id = res.toolWindowId!;
      if (id == 'project') {
        await _updateLayout(_layout.copyWith(showProject: true));
      } else {
        setState(() => _bottomTab = id);
        await _updateLayout(_layout.copyWith(showBottom: true));
      }
      return;
    }
    if (res.filePath != null && res.filePath!.isNotEmpty) {
      _recordNavLocation();
      await _jumpToProblem(<String, dynamic>{
        'path': res.filePath!,
        'line': res.line,
        'col': 1,
      });
    }
  }

  Future<void> _toggleBookmarkOnActiveLine({String mnemonic = ''}) async {
    final EditorDisplaySnapshotDto focusedSnap =
        (_layout.editorSplitMode == 'vertical' &&
                _focusedEditorPane == 1 &&
                _secondarySnapshotNotifier.value != null)
            ? _secondarySnapshotNotifier.value!
            : _activeSnapshot;
    if (focusedSnap.docId.isEmpty && focusedSnap.path.isEmpty) return;
    final int line1 = focusedSnap.activeLine + 1;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'navigate.toggleBookmark',
        <String, dynamic>{
          if (focusedSnap.docId.isNotEmpty) 'docId': focusedSnap.docId,
          if (focusedSnap.path.isNotEmpty) 'path': focusedSnap.path,
          'line': line1,
          if (mnemonic.isNotEmpty) 'mnemonic': mnemonic,
        },
      );
      await _refreshActiveSnapshot();
      if (!mounted) return;
      final String act = raw is Map<String, dynamic>
          ? ((raw['action'] as String?) ?? 'toggled')
          : 'toggled';
      setState(() {
        _statusMessage = 'Bookmark $act at line $line1${mnemonic.isNotEmpty ? ' [$mnemonic]' : ''}';
      });
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'navigate.toggleBookmark failed: $err');
      }
    }
  }

  Future<void> _openBookmarksDialog() async {
    final Map<String, dynamic>? chosen = await showDialog<Map<String, dynamic>>(
      context: context,
      builder: (BuildContext _) => MachBookmarksDialog(
        client: widget.client,
        onBookmarksChanged: () => unawaited(_refreshActiveSnapshot()),
      ),
    );
    if (!mounted || chosen == null) return;
    final String path = (chosen['path'] as String?) ?? '';
    final int line = (chosen['line'] as num?)?.toInt() ?? 1;
    if (path.isNotEmpty) {
      _recordNavLocation();
      await _jumpToProblem(<String, dynamic>{'path': path, 'line': line, 'col': 1});
    }
  }

  Future<void> _openGitHunkPopover(
    String docId,
    String path,
    int lineNumber,
    Offset localAnchor,
  ) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.hunkAtLine',
        <String, dynamic>{
          if (docId.isNotEmpty) 'docId': docId,
          if (path.isNotEmpty) 'path': path,
          'line': lineNumber,
        },
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      if ((raw['found'] as bool?) != true) {
        setState(() => _gitHunkPopoverOpen = false);
        return;
      }
      setState(() {
        _completionOpen = false;
        _hoverOpen = false;
        _gitHunkPopoverOpen = true;
        _gitHunkPopoverData = raw;
        _gitHunkPopoverAnchor = Offset(localAnchor.dx + 12.0, localAnchor.dy + 4.0);
      });
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.hunkAtLine failed: $err');
      }
    }
  }

  Future<void> _stageGitPopoverHunk() async {
    final Map<String, dynamic>? hunk = _gitHunkPopoverData;
    if (hunk == null) return;
    final String path = (hunk['path'] as String?) ?? _activeSnapshot.path;
    final int idx = (hunk['hunkIndex'] as num?)?.toInt() ?? 0;
    try {
      await widget.client.dispatchCommand(
        'vcs.stage',
        <String, dynamic>{'path': path, 'hunkIndex': idx},
      );
      if (!mounted) return;
      setState(() {
        _gitHunkPopoverOpen = false;
        _statusMessage = 'Staged hunk #${idx + 1} in $path';
      });
      await _refreshGitGutterForActiveDoc();
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.stage hunk failed: $err');
      }
    }
  }

  Future<void> _rollbackGitPopoverHunk() async {
    final Map<String, dynamic>? hunk = _gitHunkPopoverData;
    if (hunk == null) return;
    final String path = (hunk['path'] as String?) ?? _activeSnapshot.path;
    final int idx = (hunk['hunkIndex'] as num?)?.toInt() ?? 0;
    try {
      await widget.client.dispatchCommand(
        'vcs.rollbackHunk',
        <String, dynamic>{'path': path, 'hunkIndex': idx},
      );
      if (!mounted) return;
      setState(() {
        _gitHunkPopoverOpen = false;
        _statusMessage = 'Rolled back hunk #${idx + 1} in $path';
      });
      await _refreshGitGutterForActiveDoc();
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.rollbackHunk failed: $err');
      }
    }
  }

  Future<void> _copyGitPopoverOldLines() async {
    final String oldText = (_gitHunkPopoverData?['oldText'] as String?) ?? '';
    if (oldText.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: oldText));
    if (mounted) {
      setState(() {
        _gitHunkPopoverOpen = false;
        _statusMessage = 'Copied previous hunk lines to clipboard';
      });
    }
  }

  Future<void> _navigateBack() async {
    if (_navBackStack.isEmpty) return;
    final (String, int, int) target = _navBackStack.removeLast();
    final String curPath = _activeSnapshot.path;
    if (curPath.isNotEmpty) {
      _navForwardStack.add((
        curPath,
        _activeSnapshot.activeLine + 1,
        (_activeSnapshot.selections.isNotEmpty ? _activeSnapshot.selections.first.headCol : 0) + 1,
      ));
    }
    _navigatingHistory = true;
    try {
      await _jumpToProblem(<String, dynamic>{
        'path': target.$1,
        'line': target.$2,
        'col': target.$3,
      });
    } finally {
      _navigatingHistory = false;
    }
  }

  Future<void> _navigateForward() async {
    if (_navForwardStack.isEmpty) return;
    final (String, int, int) target = _navForwardStack.removeLast();
    final String curPath = _activeSnapshot.path;
    if (curPath.isNotEmpty) {
      _navBackStack.add((
        curPath,
        _activeSnapshot.activeLine + 1,
        (_activeSnapshot.selections.isNotEmpty ? _activeSnapshot.selections.first.headCol : 0) + 1,
      ));
    }
    _navigatingHistory = true;
    try {
      await _jumpToProblem(<String, dynamic>{
        'path': target.$1,
        'line': target.$2,
        'col': target.$3,
      });
    } finally {
      _navigatingHistory = false;
    }
  }

  Future<void> _reopenClosedTab() async {
    if (_closedTabPaths.isEmpty) return;
    final String path = _closedTabPaths.removeLast();
    await _openWorkspaceFile(path);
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

  Future<String?> _resolveStartupWorkspaceDir() async {
    final String? explicit = widget.workspaceDir?.trim();
    if (explicit != null && explicit.isNotEmpty) {
      return explicit;
    }
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.recentProjects',
        const <String, dynamic>{'action': 'list'},
      );
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> projects =
            (raw['projects'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        if (mounted) {
          setState(() => _recentProjects = projects);
        }
        for (final Map<String, dynamic> p in projects) {
          final String path = ((p['path'] as String?) ?? '').trim();
          if (path.isNotEmpty && Directory(path).existsSync()) {
            return path;
          }
        }
      }
    } catch (_) {}
    final String? fallback = widget.fallbackWorkspaceDir?.trim();
    if (fallback != null && fallback.isNotEmpty) {
      return fallback;
    }
    return null;
  }

  String? _pickInitialEntryFile(String wsDir) {
    final List<String> preferred = <String>[
      '$wsDir/engine/session/session.go',
      '$wsDir/main.go',
      '$wsDir/lib/main.dart',
    ];
    for (final String path in preferred) {
      if (File(path).existsSync()) return path;
    }
    // Check workspace tree for a cmd/*/main.go, any .go/.dart file, or first file.
    Map<String, dynamic>? firstSource;
    Map<String, dynamic>? firstAny;
    for (final Map<String, dynamic> e in _treeEntries) {
      if (e['isDir'] == true) continue;
      final String name = (e['name'] as String?) ?? '';
      final String fullPath = (e['path'] as String?) ?? '';
      if (fullPath.isEmpty) continue;
      if (name == 'main.go' || name == 'main.dart' || name == 'Main.java' || name == 'App.java') {
        return fullPath;
      }
      firstSource ??= (name.endsWith('.go') || name.endsWith('.dart') || name.endsWith('.java')) ? e : null;
      firstAny ??= e;
    }
    final Map<String, dynamic>? chosen = firstSource ?? firstAny;
    return (chosen?['path'] as String?) ?? '';
  }

  Future<void> _applyPreferencesMap(Map<String, dynamic> prefs, {bool applyZoomOverride = true}) async {
    final String? theme = prefs['theme'] as String?;
    if (theme != null && theme.isNotEmpty && widget.onSetTheme != null) {
      try {
        await widget.onSetTheme!(theme);
      } catch (_) {}
    }
    final double? savedZoom = (prefs['uiZoom'] as num?)?.toDouble();
    if (applyZoomOverride && savedZoom != null && savedZoom >= 0.8 && savedZoom <= 2.2) {
      widget.onZoomChanged?.call(savedZoom);
    }
    final int? uiFont = (prefs['uiFontSize'] as num?)?.toInt();
    final int? edFont = (prefs['editorFontSize'] as num?)?.toInt();
    final bool? ligatures = prefs['fontLigatures'] as bool?;
    final int? tabSz = (prefs['tabSize'] as num?)?.toInt();
    final int? sw = (prefs['softWrapColumn'] as num?)?.toInt();
    final bool? autoSave = prefs['autoSave'] as bool?;
    final bool? vim = prefs['vimMode'] as bool?;
    final String? locale = prefs['locale'] as String?;

    if (mounted) {
      setState(() {
        if (uiFont != null && uiFont >= 10 && uiFont <= 24) {
          _uiFontSize = uiFont.toDouble();
        }
        if (edFont != null && edFont >= 10 && edFont <= 32) {
          _editorFontSize = edFont.toDouble();
        }
        if (ligatures != null) {
          _fontLigatures = ligatures;
        }
        if (tabSz != null && tabSz >= 1 && tabSz <= 8) {
          _tabSize = tabSz;
        }
        if (sw != null) {
          _softWrapEnabled = sw > 0;
        }
        if (autoSave != null) {
          _autoSaveEnabled = autoSave;
        }
        if (vim != null) {
          _vimEnabled = vim;
        }
      });
    }
    if (locale != null && locale.isNotEmpty && locale != _l10n.locale) {
      try {
        final dynamic catRaw = await widget.client.dispatchCommand(
          'i18n.getCatalog',
          <String, dynamic>{'locale': locale, 'setActive': true},
        );
        if (mounted && catRaw is Map<String, dynamic>) {
          setState(() => _l10n = MachL10n.fromCatalogResponse(catRaw));
        }
      } catch (_) {}
    }
  }

  Future<void> _persistWorkspaceTabs() async {
    if (_restoringTabs || _openTabs.isEmpty) return;
    final List<Map<String, dynamic>> files = <Map<String, dynamic>>[];
    for (final Map<String, dynamic> tab in _openTabs) {
      final String path = ((tab['path'] as String?) ?? '').trim();
      if (path.isEmpty) continue;
      int line = 0;
      int col = 0;
      if (tab['docId'] == _activeSnapshot.docId) {
        line = _activeSnapshot.activeLine;
        col = _activeSnapshot.selections.isNotEmpty
            ? _activeSnapshot.selections.first.headCol
            : 0;
      }
      files.add(<String, dynamic>{'path': path, 'line': line, 'col': col});
    }
    if (files.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'workspace.saveState',
        <String, dynamic>{
          'openFiles': files,
          'activePath': _activeSnapshot.path,
        },
      );
    } catch (_) {}
  }

  Future<bool> _restoreWorkspaceTabs() async {
    _restoringTabs = true;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.getState',
        const <String, dynamic>{},
      );
      if (!mounted || raw is! Map<String, dynamic>) return false;
      final List<Map<String, dynamic>> savedFiles =
          (raw['openFiles'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
      final String activePath = ((raw['activePath'] as String?) ?? '').trim();
      final List<Map<String, dynamic>> existing = savedFiles
          .where((Map<String, dynamic> f) {
            final String p = ((f['path'] as String?) ?? '').trim();
            return p.isNotEmpty && File(p).existsSync();
          })
          .toList(growable: false);
      if (existing.isEmpty) return false;

      if (mounted) {
        setState(() => _openTabs.clear());
      }
      Map<String, dynamic>? activeEntry;
      for (final Map<String, dynamic> entry in existing) {
        final String p = (entry['path'] as String?) ?? '';
        await _openWorkspaceFile(p, persistTabs: false);
        if (p == activePath) {
          activeEntry = entry;
        }
      }
      activeEntry ??= existing.last;
      final String targetPath = (activeEntry['path'] as String?) ?? '';
      final int line0 = (activeEntry['line'] as num?)?.toInt() ?? 0;
      final int col0 = (activeEntry['col'] as num?)?.toInt() ?? 0;
      if (targetPath.isNotEmpty) {
        await _jumpToProblem(<String, dynamic>{
          'path': targetPath,
          'line': line0 + 1,
          'col': col0 + 1,
        });
      }
      return true;
    } catch (_) {
      return false;
    } finally {
      _restoringTabs = false;
    }
  }

  Future<void> _bootstrapFromDaemon() async {
    try {
      await widget.client.dispatchCommand('session.ping', const <String, dynamic>{});
      final String? wsDir = await _resolveStartupWorkspaceDir();
      if (wsDir != null && wsDir.isNotEmpty) {
        if (mounted) {
          setState(() {
            _activeWorkspaceDir = wsDir;
          });
        }
        final dynamic opened = await widget.client.dispatchCommand(
          'workspace.open',
          <String, dynamic>{'rootDir': wsDir},
        );
        int symbols = 0;
        if (opened is Map<String, dynamic>) {
          symbols = (opened['indexedSymbols'] as num?)?.toInt() ?? 0;
          _extractFacetsFromWorkspacePayload(opened);
          final List<dynamic> rawCfgs =
              opened['runConfigurations'] as List<dynamic>? ?? const <dynamic>[];
          if (rawCfgs.isNotEmpty && mounted) {
            setState(() {
              _applyRunConfigurationsList(rawCfgs, preferLast: true);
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
        await _refreshWorkspaceTree();
        await _refreshRecentProjects();
        await _refreshGitBranchHeader();
        try {
          final dynamic prefsRaw =
              await widget.client.dispatchCommand('prefs.get', const <String, dynamic>{});
          if (prefsRaw is Map<String, dynamic> && mounted) {
            await _applyPreferencesMap(
              prefsRaw,
              applyZoomOverride: (Platform.environment['MACH_ZOOM'] ?? '').isEmpty,
            );
          }
        } catch (_) {}
        final bool restoredTabs = await _restoreWorkspaceTabs();
        if (!restoredTabs) {
          final String? entryFile = _pickInitialEntryFile(wsDir);
          if (entryFile != null && entryFile.isNotEmpty) {
            if (mounted) {
              setState(() => _openTabs.clear());
            }
            await _openWorkspaceFile(entryFile, persistTabs: false);
          }
        }
        if (mounted) {
          setState(() {
            _statusMessage = 'Connected to machd · opened $wsDir ($symbols indexed symbols)';
          });
        }
      } else if (mounted) {
        await _loadKeymapAndJobs();
        setState(() {
          _showWelcomeScreen = widget.showWelcomeIfEmpty;
          _statusMessage = 'Connected to machd over Unix domain socket';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusMessage = 'machd bootstrap failed: $err';
        });
      }
    } finally {
      _bootstrapFinished = true;
      if (widget.client.supportsLiveFileWatch) {
        _startWorkspaceWatchTimer();
      }
      _tryDismissStartupSplash();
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

  void _ensureTabForSnapshot(EditorDisplaySnapshotDto snap) {
    final String id = snap.docId;
    if (id.isEmpty) return;
    final String label = snap.path.split('/').last;
    final int idx = _openTabs.indexWhere((Map<String, dynamic> t) => t['docId'] == id);
    final Map<String, dynamic> tab = <String, dynamic>{
      'docId': id,
      'path': snap.path,
      'label': label.isEmpty ? id : label,
      'dirty': snap.dirty,
    };
    if (idx >= 0) {
      _openTabs[idx] = tab;
    } else {
      _openTabs.add(tab);
    }
  }

  Future<void> _refreshWorkspaceTree() async {
    try {
      final String? wsDir = _activeWorkspaceDir ?? widget.workspaceDir;
      final Map<String, dynamic> params = <String, dynamic>{
        if (wsDir != null && wsDir.isNotEmpty) 'rootDir': wsDir,
      };
      final dynamic raw = await widget.client.dispatchCommand('workspace.listTree', params);
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<dynamic> list = raw['entries'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _treeEntries = list.whereType<Map<String, dynamic>>().toList(growable: false);
        });
      }
    } catch (_) {}
  }

  Future<void> _applyOpenedWorkspaceResult(String rootDir, dynamic openedPayload, {String? entryFile}) async {
    int symbols = 0;
    if (openedPayload is Map<String, dynamic>) {
      symbols = (openedPayload['indexedSymbols'] as num?)?.toInt() ?? 0;
      _extractFacetsFromWorkspacePayload(openedPayload);
      final List<dynamic> rawCfgs =
          openedPayload['runConfigurations'] as List<dynamic>? ?? const <dynamic>[];
      if (mounted) {
        setState(() {
          _applyRunConfigurationsList(rawCfgs);
        });
      }
    }
    setState(() {
      _showWelcomeScreen = false;
      _activeWorkspaceDir = rootDir;
      _gradleProject = null;
      _gradleLoadedDir = null;
      _javaTargets = const <Map<String, dynamic>>[];
      _goTargets = const <Map<String, dynamic>>[];
      _goLoadedDir = null;
      _rightDockTab = null;
      _problemItems = const <Map<String, dynamic>>[];
      _problemsSummary = 'Problems: 0 errors, 0 warnings across open buffers';
      _usagesSymbol = '';
      _usagesCount = 0;
      _usageFileGroups = const <Map<String, dynamic>>[];
      _gitLineChanges = const <int, String>{};
      _gitStashes = const <Map<String, dynamic>>[];
      _blameLoadedPath = '';
      _blameLoadingPath = null;
      _activeBlameByLine = const <int, Map<String, dynamic>>{};
      _diskConflictDocIds.clear();
      _pinnedTabPaths.clear();
      _secondaryTabs.clear();
      _secondarySnapshotNotifier.value = null;
      _focusedEditorPane = 0;
      _closedTabPaths.clear();
      _navBackStack.clear();
      _navForwardStack.clear();
      _splitTerminalIndex = null;
      _markdownPreviewOpen = false;
      _markdownPreviewText = '';
      _completionOpen = false;
      _hoverOpen = false;
      _gitHunkPopoverOpen = false;
      _sigHelpOpen = false;
      _showFindBar = false;
      _terminalPollTimer?.cancel();
      for (final TerminalTabSession tab in _terminalTabs) {
        if (tab.sessionId.isNotEmpty) {
          unawaited(
            widget.client.dispatchCommand(
              'terminal.close',
              <String, dynamic>{'sessionId': tab.sessionId},
            ).catchError((_) => null),
          );
        }
        tab.dispose();
      }
      _terminalTabs.clear();
      _activeTerminalIndex = 0;
      _openTabs.clear();
      _treeEntries = const [];
      _selectedTreePath = '';
      _expandedDirs
        ..clear()
        ..addAll(<String>{'backend', 'frontend', 'lib', 'cmd', 'pkg', 'engine', 'apps'});
    });
    await _refreshWorkspaceTree();
    if (entryFile != null && entryFile.isNotEmpty) {
      await _openWorkspaceFile(entryFile);
    } else {
      final bool restored = await _restoreWorkspaceTabs();
      if (!restored) {
        final String? preferred = _pickInitialEntryFile(rootDir);
        if (preferred != null && preferred.isNotEmpty) {
          await _openWorkspaceFile(preferred);
        }
      }
    }
    if (mounted) {
      setState(() {
        _statusMessage = 'Workspace opened: $rootDir ($symbols indexed symbols)';
      });
      unawaited(_refreshGitGutterForActiveDoc());
      if (_bottomTab == 'problems') {
        unawaited(_refreshProblems());
      } else if (_bottomTab == 'git') {
        unawaited(_refreshGit());
      }
    }
  }

  Future<void> _openNewProjectDialog() async {
    final Map<String, dynamic>? created = await showDialog<Map<String, dynamic>>(
      context: context,
      builder: (BuildContext ctx) => NewProjectDialog(
        client: widget.client,
        initialParentDir: _activeWorkspaceDir ?? widget.workspaceDir,
      ),
    );
    if (created == null || !mounted) return;
    final String rootDir = (created['rootDir'] as String?) ?? '';
    final String entryFile = (created['entryFile'] as String?) ?? '';
    if (rootDir.isNotEmpty) {
      await _applyOpenedWorkspaceResult(
        rootDir,
        created['workspace'],
        entryFile: entryFile,
      );
      if (mounted) {
        setState(() {
          _statusMessage =
              'Created ${created['template'] ?? ''} project "${created['name'] ?? ''}" at $rootDir';
        });
      }
    }
  }

  Future<void> _refreshRecentProjects() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.recentProjects',
        const <String, dynamic>{'action': 'list'},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        setState(() {
          _recentProjects = (raw['projects'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
        });
      }
    } catch (_) {}
  }

  Future<void> _switchToWorkspace(String targetDir) async {
    if (targetDir.trim().isEmpty) return;
    try {
      final dynamic opened = await widget.client.dispatchCommand(
        'workspace.open',
        <String, dynamic>{'rootDir': targetDir.trim()},
      );
      if (!mounted) return;
      await _applyOpenedWorkspaceResult(targetDir.trim(), opened);
      await _refreshRecentProjects();
      await _refreshGitBranchHeader();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'workspace.open failed: $err');
      }
    }
  }

  Future<void> _openProjectInNewWindow(String targetDir) async {
    final String clean = targetDir.trim();
    if (clean.isEmpty) return;
    if (widget.onOpenInNewWindow != null) {
      final bool ok = await widget.onOpenInNewWindow!(clean);
      if (mounted) {
        setState(() => _statusMessage = ok
            ? 'Opened $clean in a new Mach window'
            : 'Failed to open $clean in a new window');
      }
      return;
    }

    try {
      final String desktopExe = Platform.resolvedExecutable;
      final String exeBase = desktopExe.split(Platform.pathSeparator).last;
      if (exeBase == 'dart' || exeBase == 'flutter_tester') {
        setState(() => _statusMessage = 'Open in New Window requires desktop executable ($clean)');
        return;
      }

      String? machCli = Platform.environment['MACH_CLI_BIN'];
      if (machCli == null || machCli.isEmpty || !File(machCli).existsSync()) {
        final String sibling = '${File(desktopExe).parent.path}${Platform.pathSeparator}mach-cli';
        if (File(sibling).existsSync()) {
          machCli = sibling;
        } else {
          final ProcessResult which = await Process.run('which', const <String>['mach-cli']);
          if (which.exitCode == 0) {
            machCli = which.stdout.toString().trim();
          }
        }
      }

      final Map<String, String> env = Map<String, String>.from(Platform.environment)
        ..['MACH_WORKSPACE'] = clean
        ..['MACH_ZOOM'] = widget.zoom.toStringAsFixed(2);

      if (machCli != null && machCli.isNotEmpty && File(machCli).existsSync()) {
        final String runtimeBase =
            '${Platform.environment['XDG_RUNTIME_DIR'] ?? Directory.systemTemp.path}/mach';
        Directory(runtimeBase).createSync(recursive: true);
        final int stamp = DateTime.now().microsecondsSinceEpoch;
        final String sockPath = '$runtimeBase/machd-win-$stamp.sock';
        final String token = 'mach-win-$stamp';
        await Process.start(
          machCli,
          <String>['serve', '--socket', sockPath, '--token', token],
          mode: ProcessStartMode.detached,
        );
        for (int i = 0; i < 30; i++) {
          if (FileSystemEntity.typeSync(sockPath) != FileSystemEntityType.notFound) {
            break;
          }
          await Future<void>.delayed(const Duration(milliseconds: 50));
        }
        env['MACH_SOCKET'] = sockPath;
        env['MACH_TOKEN'] = token;
        env['MACH_CLI_BIN'] = machCli;
      }

      await Process.start(
        desktopExe,
        const <String>[],
        environment: env,
        mode: ProcessStartMode.detached,
      );
      if (mounted) {
        setState(() => _statusMessage = 'Opened $clean in a new Mach window');
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Open in new window failed: $err');
      }
    }
  }

  Future<void> _refreshGitBranchHeader() async {
    try {
      final dynamic stRaw =
          await widget.client.dispatchCommand('vcs.status', const <String, dynamic>{});
      dynamic branchesRaw;
      try {
        branchesRaw = await widget.client.dispatchCommand('vcs.branches', const <String, dynamic>{});
      } catch (_) {}
      dynamic remotesRaw;
      try {
        remotesRaw = await widget.client.dispatchCommand(
          'vcs.remotes',
          const <String, dynamic>{'action': 'list'},
        );
      } catch (_) {}
      if (!mounted) return;
      setState(() {
        if (stRaw is Map<String, dynamic>) {
          _gitBranch = (stRaw['branch'] as String?) ?? '';
          _gitAhead = (stRaw['ahead'] as num?)?.toInt() ?? 0;
          _gitBehind = (stRaw['behind'] as num?)?.toInt() ?? 0;
          _gitIsRepo = (stRaw['isRepo'] as bool?) ?? false;
          _gitConflicts = (stRaw['conflicts'] as num?)?.toInt() ?? 0;
        }
        if (branchesRaw is Map<String, dynamic>) {
          _gitMerging = (branchesRaw['merging'] as bool?) ?? false;
          final List<dynamic> blist = branchesRaw['branches'] as List<dynamic>? ?? const <dynamic>[];
          _gitBranches = blist.whereType<Map<String, dynamic>>().toList(growable: false);
        }
        if (remotesRaw is Map<String, dynamic>) {
          final List<dynamic> rlist = remotesRaw['remotes'] as List<dynamic>? ?? const <dynamic>[];
          _gitRemotes = rlist.whereType<Map<String, dynamic>>().toList(growable: false);
        } else if (!_gitIsRepo) {
          _gitRemotes = const <Map<String, dynamic>>[];
        }
      });
    } catch (_) {}
  }

  // Both project and Git popovers are 390 logical pixels wide.
  EdgeInsets _menuInsets(BuildContext context, double anchorX) {
    final rightLimit = (MediaQuery.sizeOf(context).width - 390 - 8).clamp(0.0, double.infinity);
    return EdgeInsets.only(top: 44, left: anchorX.clamp(0.0, rightLimit));
  }

  Future<void> _openGitBranchMenu(double anchorX) async {
    await _refreshGitBranchHeader();
    if (!mounted) return;
    final MachTokens tokens = MachTokens.of(context);
    final TextEditingController newBranchCtrl = TextEditingController();
    final FocusNode newBranchFocus = FocusNode();

    await showDialog<void>(
      context: context,
      barrierColor: Colors.transparent,
      builder: (BuildContext dialogCtx) {
        final List<Map<String, dynamic>> localBranches = _gitBranches
            .where((Map<String, dynamic> b) => b['remote'] != true)
            .toList(growable: false);
        final List<Map<String, dynamic>> remoteBranches = _gitBranches
            .where((Map<String, dynamic> b) => b['remote'] == true)
            .toList(growable: false);

        return Align(
          alignment: Alignment.topLeft,
          child: Padding(
            padding: _menuInsets(dialogCtx, anchorX),
            child: Material(
              color: Colors.transparent,
              child: Container(
                key: const Key('mach_git_branch_menu'),
                width: 390,
                constraints: const BoxConstraints(maxHeight: 440),
                decoration: BoxDecoration(
                  color: tokens.panelBg,
                  borderRadius: BorderRadius.circular(tokens.cornerRadius),
                  border: Border.all(color: tokens.borderSubtle),
                ),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    // Create new branch (or initialize Git repo) inline bar
                    Padding(
                      padding: const EdgeInsets.all(8),
                      child: Row(
                        children: <Widget>[
                          Expanded(
                            child: Container(
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                              decoration: BoxDecoration(
                                color: tokens.canvasBg,
                                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                border: Border.all(color: tokens.borderSubtle),
                              ),
                              child: Stack(
                                alignment: Alignment.centerLeft,
                                children: <Widget>[
                                  ValueListenableBuilder<TextEditingValue>(
                                    valueListenable: newBranchCtrl,
                                    builder: (_, TextEditingValue val, _) => val.text.isEmpty
                                        ? Text(
                                            _gitIsRepo
                                                ? 'New branch name…'
                                                : 'Initial branch (default: main)…',
                                            style: TextStyle(
                                              color: tokens.textSecondary,
                                              fontFamily: kMachCodeFontFamily,
                                              fontSize: 11.5,
                                            ),
                                          )
                                        : const SizedBox.shrink(),
                                  ),
                                  EditableText(
                                    controller: newBranchCtrl,
                                    focusNode: newBranchFocus,
                                    style: TextStyle(
                                      color: tokens.textPrimary,
                                      fontFamily: kMachCodeFontFamily,
                                      fontSize: 11.5,
                                    ),
                                    cursorColor: tokens.accent,
                                    backgroundCursorColor: tokens.selectionBg,
                                    onSubmitted: (String val) async {
                                      final String name = val.trim();
                                      if (!_gitIsRepo) {
                                        Navigator.of(dialogCtx).pop();
                                        await _initGitRepository(
                                          initialBranch: name.isEmpty ? 'main' : name,
                                        );
                                        return;
                                      }
                                      if (name.isEmpty) return;
                                      Navigator.of(dialogCtx).pop();
                                      await _checkoutGitBranch(name, create: true);
                                    },
                                  ),
                                ],
                              ),
                            ),
                          ),
                          const SizedBox(width: 6),
                          InkWell(
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            onTap: () async {
                              final String name = newBranchCtrl.text.trim();
                              if (!_gitIsRepo) {
                                Navigator.of(dialogCtx).pop();
                                await _initGitRepository(
                                  initialBranch: name.isEmpty ? 'main' : name,
                                );
                                return;
                              }
                              if (name.isEmpty) return;
                              Navigator.of(dialogCtx).pop();
                              await _checkoutGitBranch(name, create: true);
                            },
                            child: Container(
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                              decoration: BoxDecoration(
                                color: tokens.accent,
                                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                              ),
                              child: Text(
                                _gitIsRepo ? '+ New' : '+ Init',
                                style: TextStyle(
                                  color: tokens.canvasBg,
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                    Divider(color: tokens.borderSubtle, height: 1),
                    if (!_gitIsRepo)
                      Padding(
                        padding: const EdgeInsets.all(12),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          mainAxisSize: MainAxisSize.min,
                          children: <Widget>[
                            Text(
                              'Current workspace is not a Git repository.',
                              style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                            ),
                            const SizedBox(height: 8),
                            SizedBox(
                              width: double.infinity,
                              child: ElevatedButton.icon(
                                key: const Key('mach_git_menu_init_repo_btn'),
                                style: ElevatedButton.styleFrom(
                                  backgroundColor: tokens.accent,
                                  foregroundColor: tokens.canvasBg,
                                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                                  minimumSize: Size.zero,
                                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                ),
                                onPressed: () async {
                                  final String name = newBranchCtrl.text.trim();
                                  Navigator.of(dialogCtx).pop();
                                  await _initGitRepository(
                                    initialBranch: name.isEmpty ? 'main' : name,
                                  );
                                },
                                icon: const Icon(Icons.call_split, size: 14),
                                label: const Text(
                                  'Initialize Git Repository',
                                  style: TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600),
                                ),
                              ),
                            ),
                          ],
                        ),
                      )
                    else
                      Flexible(
                        child: ListView(
                          shrinkWrap: true,
                          padding: const EdgeInsets.all(6),
                          children: <Widget>[
                            Padding(
                              padding: const EdgeInsets.fromLTRB(4, 2, 4, 4),
                              child: Text(
                                'LOCAL BRANCHES (${localBranches.length})',
                                style: TextStyle(
                                  color: tokens.textSecondary,
                                  fontSize: 10,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                            for (final Map<String, dynamic> b in localBranches)
                              _buildTopBranchMenuRow(tokens, dialogCtx, b),
                            if (remoteBranches.isNotEmpty) ...<Widget>[
                              Padding(
                                padding: const EdgeInsets.fromLTRB(4, 8, 4, 4),
                                child: Text(
                                  'REMOTE BRANCHES (${remoteBranches.length})',
                                  style: TextStyle(
                                    color: tokens.textSecondary,
                                    fontSize: 10,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                              ),
                              for (final Map<String, dynamic> b in remoteBranches)
                                _buildTopBranchMenuRow(tokens, dialogCtx, b),
                            ],
                          ],
                        ),
                      ),
                    Divider(color: tokens.borderSubtle, height: 1),
                    if (_gitIsRepo)
                      Padding(
                        padding: const EdgeInsets.fromLTRB(6, 6, 6, 2),
                        child: Row(
                          children: <Widget>[
                            Expanded(
                              child: TextButton.icon(
                                key: const Key('mach_git_menu_push_btn'),
                                onPressed: () {
                                  Navigator.of(dialogCtx).pop();
                                  _openPushDialog();
                                },
                                style: TextButton.styleFrom(
                                  foregroundColor: _gitAhead > 0 ? tokens.runGreen : tokens.accent,
                                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 4),
                                  minimumSize: Size.zero,
                                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                ),
                                icon: const Icon(Icons.north, size: 13),
                                label: Text(
                                  _gitAhead > 0 ? 'Push ↑$_gitAhead' : 'Push…',
                                  style: const TextStyle(fontSize: 11),
                                ),
                              ),
                            ),
                            Expanded(
                              child: TextButton.icon(
                                key: const Key('mach_git_menu_pull_btn'),
                                onPressed: () {
                                  Navigator.of(dialogCtx).pop();
                                  _pullGitChanges();
                                },
                                style: TextButton.styleFrom(
                                  foregroundColor: tokens.textPrimary,
                                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 4),
                                  minimumSize: Size.zero,
                                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                ),
                                icon: const Icon(Icons.south, size: 13),
                                label: Text(
                                  _gitBehind > 0 ? 'Pull ↓$_gitBehind' : 'Pull',
                                  style: const TextStyle(fontSize: 11),
                                ),
                              ),
                            ),
                            Expanded(
                              child: TextButton.icon(
                                key: const Key('mach_git_menu_fetch_btn'),
                                onPressed: () {
                                  Navigator.of(dialogCtx).pop();
                                  _fetchGitRemotes();
                                },
                                style: TextButton.styleFrom(
                                  foregroundColor: tokens.textSecondary,
                                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 4),
                                  minimumSize: Size.zero,
                                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                ),
                                icon: const Icon(Icons.cloud_sync_outlined, size: 13),
                                label: const Text('Fetch', style: TextStyle(fontSize: 11)),
                              ),
                            ),
                            Expanded(
                              child: TextButton.icon(
                                key: const Key('mach_git_menu_remotes_btn'),
                                onPressed: () {
                                  Navigator.of(dialogCtx).pop();
                                  _openRemotesDialog();
                                },
                                style: TextButton.styleFrom(
                                  foregroundColor: _gitRemotes.isEmpty
                                      ? tokens.accent
                                      : tokens.textSecondary,
                                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 4),
                                  minimumSize: Size.zero,
                                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                ),
                                icon: const Icon(Icons.link, size: 13),
                                label: Text(
                                  _gitRemotes.isEmpty ? 'Add Remote' : 'Remotes',
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(fontSize: 11),
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    Padding(
                      padding: const EdgeInsets.all(6),
                      child: Row(
                        children: <Widget>[
                          Expanded(
                            child: TextButton.icon(
                              onPressed: () {
                                Navigator.of(dialogCtx).pop();
                                _openCommitDialog();
                              },
                              style: TextButton.styleFrom(
                                foregroundColor: tokens.runGreen,
                                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 5),
                                minimumSize: Size.zero,
                                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                              ),
                              icon: const Icon(Icons.check_circle_outline, size: 14),
                              label: const Text('Commit…', style: TextStyle(fontSize: 11.5)),
                            ),
                          ),
                          if (_gitConflicts > 0)
                            Expanded(
                              child: TextButton.icon(
                                onPressed: () {
                                  Navigator.of(dialogCtx).pop();
                                  _openThreeWayMergeDialog();
                                },
                                style: TextButton.styleFrom(
                                  foregroundColor: tokens.errorRed,
                                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 5),
                                  minimumSize: Size.zero,
                                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                ),
                                icon: const Icon(Icons.merge_type, size: 14),
                                label: const Text('Resolve…', style: TextStyle(fontSize: 11.5)),
                              ),
                            ),
                          Expanded(
                            child: TextButton.icon(
                              onPressed: () async {
                                Navigator.of(dialogCtx).pop();
                                if (!_layout.showBottom) {
                                  await _updateLayout(_layout.copyWith(showBottom: true));
                                }
                                await _refreshGit();
                              },
                              style: TextButton.styleFrom(
                                foregroundColor: tokens.accent,
                                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 5),
                                minimumSize: Size.zero,
                                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                              ),
                              icon: const Icon(Icons.difference_outlined, size: 14),
                              label: const Text('Git Panel', style: TextStyle(fontSize: 11.5)),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );

    newBranchCtrl.dispose();
    newBranchFocus.dispose();
  }

  Widget _buildTopBranchMenuRow(
    MachTokens tokens,
    BuildContext dialogCtx,
    Map<String, dynamic> b,
  ) {
    final String name = (b['name'] as String?) ?? '';
    final bool current = b['current'] == true;
    final String shortHash = (b['shortHash'] as String?) ?? '';
    return Container(
      margin: const EdgeInsets.only(bottom: 3),
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 5),
      decoration: BoxDecoration(
        color: current ? tokens.selectionBg : Colors.transparent,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      ),
      child: Row(
        children: <Widget>[
          Icon(
            current ? Icons.check : Icons.call_split,
            size: 13,
            color: current ? tokens.runGreen : tokens.textSecondary,
          ),
          const SizedBox(width: 6),
          Expanded(
            child: Text(
              name,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 11.5,
                fontWeight: current ? FontWeight.w600 : FontWeight.w500,
              ),
            ),
          ),
          if (shortHash.isNotEmpty) ...<Widget>[
            const SizedBox(width: 5),
            Text(
              shortHash,
              style: TextStyle(
                color: tokens.textSecondary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 10,
              ),
            ),
          ],
          if (!current) ...<Widget>[
            const SizedBox(width: 6),
            InkWell(
              onTap: () async {
                Navigator.of(dialogCtx).pop();
                await _checkoutGitBranch(name, create: false);
              },
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
                child: Text(
                  'Checkout',
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ),
            InkWell(
              onTap: () async {
                Navigator.of(dialogCtx).pop();
                await _mergeGitBranch(name);
              },
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
                child: Text(
                  'Merge',
                  style: TextStyle(
                    color: tokens.accent,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }

  Future<void> _openCloneRepositoryDialog() async {
    final MachTokens tokens = MachTokens.of(context);
    final TextEditingController urlCtrl = TextEditingController();
    final TextEditingController dirCtrl = TextEditingController(
      text: '${Platform.environment['HOME'] ?? '/tmp'}/projects/',
    );
    final FocusNode urlFocus = FocusNode();
    final FocusNode dirFocus = FocusNode();
    String? errorMsg;
    bool cloning = false;

    final String? clonedPath = await showDialog<String>(
      context: context,
      builder: (BuildContext dialogCtx) {
        return StatefulBuilder(
          builder: (BuildContext ctx, StateSetter setDlgState) {
            Future<void> runClone() async {
              final String url = urlCtrl.text.trim();
              final String target = dirCtrl.text.trim();
              if (url.isEmpty || target.isEmpty) {
                setDlgState(() => errorMsg = 'Repository URL and target directory are required');
                return;
              }
              setDlgState(() {
                cloning = true;
                errorMsg = null;
              });
              try {
                final dynamic res = await widget.client.dispatchCommand(
                  'vcs.clone',
                  <String, dynamic>{'url': url, 'targetDir': target},
                );
                if (!dialogCtx.mounted) return;
                final String finalDir = (res is Map<String, dynamic>
                        ? (res['targetDir'] as String?)
                        : null) ??
                    target;
                Navigator.of(dialogCtx).pop(finalDir);
              } catch (err) {
                if (dialogCtx.mounted) {
                  setDlgState(() {
                    cloning = false;
                    errorMsg = '$err';
                  });
                }
              }
            }

            return Dialog(
              backgroundColor: tokens.panelBg,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(tokens.cornerRadius),
                side: BorderSide(color: tokens.borderSubtle),
              ),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 480),
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      Row(
                        children: <Widget>[
                          Icon(Icons.cloud_download_outlined, size: 18, color: tokens.accent),
                          const SizedBox(width: 8),
                          Text(
                            'Clone Git Repository',
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontSize: 14,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 12),
                      Text(
                        'Repository URL',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                      ),
                      const SizedBox(height: 4),
                      Container(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                        decoration: BoxDecoration(
                          color: tokens.canvasBg,
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          border: Border.all(color: tokens.borderSubtle),
                        ),
                        child: EditableText(
                          controller: urlCtrl,
                          focusNode: urlFocus,
                          autofocus: true,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 12,
                          ),
                          cursorColor: tokens.accent,
                          backgroundCursorColor: tokens.selectionBg,
                          onSubmitted: (_) => runClone(),
                        ),
                      ),
                      const SizedBox(height: 10),
                      Text(
                        'Target Directory',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                      ),
                      const SizedBox(height: 4),
                      Container(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                        decoration: BoxDecoration(
                          color: tokens.canvasBg,
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          border: Border.all(color: tokens.borderSubtle),
                        ),
                        child: EditableText(
                          controller: dirCtrl,
                          focusNode: dirFocus,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 12,
                          ),
                          cursorColor: tokens.accent,
                          backgroundCursorColor: tokens.selectionBg,
                          onSubmitted: (_) => runClone(),
                        ),
                      ),
                      if (errorMsg != null) ...<Widget>[
                        const SizedBox(height: 8),
                        Text(errorMsg!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
                      ],
                      const SizedBox(height: 14),
                      Row(
                        mainAxisAlignment: MainAxisAlignment.end,
                        children: <Widget>[
                          TextButton(
                            onPressed: cloning ? null : () => Navigator.of(dialogCtx).pop(),
                            child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
                          ),
                          const SizedBox(width: 8),
                          ElevatedButton(
                            style: ElevatedButton.styleFrom(
                              backgroundColor: tokens.accent,
                              foregroundColor: tokens.canvasBg,
                            ),
                            onPressed: cloning ? null : runClone,
                            child: Text(cloning ? 'Cloning…' : 'Clone & Open'),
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
      },
    );

    urlCtrl.dispose();
    dirCtrl.dispose();
    urlFocus.dispose();
    dirFocus.dispose();

    if (clonedPath != null && clonedPath.isNotEmpty && mounted) {
      await _switchToWorkspace(clonedPath);
    }
  }

  Future<void> _openWorkspaceFolderDialog() async {
    final FolderPickerResult? picked = await showDialog<FolderPickerResult>(
      context: context,
      builder: (BuildContext ctx) => FolderPickerDialog(
        client: widget.client,
        initialDir: _currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty
            ? Directory(_currentWorkspaceDir!).parent.path
            : null,
        title: 'Open Project Folder',
        confirmLabel: 'Open Project',
        allowNewWindow: true,
      ),
    );
    if (picked == null || picked.path.isEmpty || !mounted) return;
    if (picked.openInNewWindow) {
      await _openProjectInNewWindow(picked.path);
    } else {
      await _switchToWorkspace(picked.path);
    }
  }

  Future<void> _promptOpenProjectWindowMode(String projectName, String targetDir) async {
    final String clean = targetDir.trim();
    if (clean.isEmpty) return;
    final String activePath = (_currentWorkspaceDir ?? '').trim();
    if (activePath.isEmpty) {
      await _switchToWorkspace(clean);
      return;
    }
    if (clean == activePath || !mounted) return;

    final MachTokens tokens = MachTokens.of(context);
    final String displayName = projectName.trim().isNotEmpty
        ? projectName.trim()
        : clean.split(RegExp(r'[/\\]')).where((String s) => s.isNotEmpty).lastOrNull ?? clean;

    final String? choice = await showDialog<String>(
      context: context,
      builder: (BuildContext dialogCtx) {
        return AlertDialog(
          key: const Key('mach_open_project_window_dialog'),
          backgroundColor: tokens.panelBg,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            side: BorderSide(color: tokens.borderSubtle),
          ),
          titlePadding: const EdgeInsets.fromLTRB(18, 16, 18, 8),
          contentPadding: const EdgeInsets.fromLTRB(18, 0, 18, 14),
          actionsPadding: const EdgeInsets.fromLTRB(14, 0, 14, 12),
          title: Row(
            children: <Widget>[
              Icon(Icons.folder_open_outlined, size: 18, color: tokens.accent),
              const SizedBox(width: 8),
              Text(
                'Open Project',
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 15,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ],
          ),
          content: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 440),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Text(
                  'Projects can either be opened in a new window or replace the project in the existing window. How would you like to open "$displayName"?',
                  style: TextStyle(color: tokens.textPrimary, fontSize: 12.5, height: 1.4),
                ),
                const SizedBox(height: 10),
                Container(
                  width: double.infinity,
                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                    border: Border.all(color: tokens.borderSubtle),
                  ),
                  child: Text(
                    clean,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.textSecondary,
                      fontSize: 11,
                      fontFamily: kMachCodeFontFamily,
                    ),
                  ),
                ),
              ],
            ),
          ),
          actions: <Widget>[
            TextButton(
              key: const Key('mach_open_project_cancel_btn'),
              onPressed: () => Navigator.of(dialogCtx).pop(),
              child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
            ),
            OutlinedButton.icon(
              key: const Key('mach_open_project_new_window_btn'),
              style: OutlinedButton.styleFrom(
                foregroundColor: tokens.textPrimary,
                side: BorderSide(color: tokens.borderSubtle),
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              ),
              onPressed: () => Navigator.of(dialogCtx).pop('new'),
              icon: Icon(Icons.open_in_new, size: 14, color: tokens.accent),
              label: const Text('New Window', style: TextStyle(fontSize: 12)),
            ),
            ElevatedButton.icon(
              key: const Key('mach_open_project_this_window_btn'),
              style: ElevatedButton.styleFrom(
                backgroundColor: tokens.accent,
                foregroundColor: tokens.canvasBg,
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              ),
              onPressed: () => Navigator.of(dialogCtx).pop('this'),
              icon: const Icon(Icons.tab, size: 14),
              label: const Text('This Window', style: TextStyle(fontSize: 12)),
            ),
          ],
        );
      },
    );

    if (!mounted || choice == null) return;
    if (choice == 'new') {
      await _openProjectInNewWindow(clean);
    } else if (choice == 'this') {
      await _switchToWorkspace(clean);
    }
  }

  Future<void> _openProjectSwitcherMenu(double anchorX) async {
    await _refreshRecentProjects();
    if (!mounted) return;
    final MachTokens tokens = MachTokens.of(context);
    final String activePath = _currentWorkspaceDir ?? '';

    await showDialog<void>(
      context: context,
      barrierColor: Colors.transparent,
      builder: (BuildContext dialogCtx) {
        List<Map<String, dynamic>> items = List<Map<String, dynamic>>.from(_recentProjects);
        return StatefulBuilder(
          builder: (BuildContext ctx, StateSetter setMenuState) {
            return Align(
              alignment: Alignment.topLeft,
              child: Padding(
                padding: _menuInsets(dialogCtx, anchorX),
                child: Material(
                  color: Colors.transparent,
                  child: Container(
                    key: const Key('mach_project_switcher_menu'),
                    width: 390,
                    constraints: const BoxConstraints(maxHeight: 420),
                    decoration: BoxDecoration(
                      color: tokens.panelBg,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius),
                      border: Border.all(color: tokens.borderSubtle),
                    ),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: <Widget>[
                        Padding(
                          padding: const EdgeInsets.fromLTRB(10, 8, 10, 4),
                          child: Text(
                            'RECENT PROJECTS',
                            style: TextStyle(
                              color: tokens.textSecondary,
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        if (items.isEmpty)
                          Padding(
                            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                            child: Text(
                              'No recent projects yet — create or open a folder below.',
                              style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                            ),
                          )
                        else
                          Flexible(
                            child: ListView.builder(
                              shrinkWrap: true,
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                              itemCount: items.length,
                              itemBuilder: (BuildContext _, int idx) {
                                final Map<String, dynamic> proj = items[idx];
                                final String pPath = (proj['path'] as String?) ?? '';
                                final String pName = (proj['name'] as String?) ?? pPath.split('/').last;
                                final bool isCurrent = pPath.isNotEmpty && pPath == activePath;
                                return InkWell(
                                  borderRadius: BorderRadius.circular(4),
                                  onTap: () {
                                    Navigator.of(dialogCtx).pop();
                                    if (isCurrent) return;
                                    _promptOpenProjectWindowMode(pName, pPath);
                                  },
                                  child: Container(
                                    padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 5),
                                    decoration: BoxDecoration(
                                      color: isCurrent ? tokens.activeLineBg : Colors.transparent,
                                      borderRadius: BorderRadius.circular(4),
                                    ),
                                    child: Row(
                                      children: <Widget>[
                                        Container(
                                          width: 24,
                                          height: 24,
                                          alignment: Alignment.center,
                                          decoration: BoxDecoration(
                                            color: isCurrent ? tokens.accent : tokens.foldBadgeBg,
                                            borderRadius: BorderRadius.circular(5),
                                            border: Border.all(color: tokens.borderSubtle),
                                          ),
                                          child: Text(
                                            projectMonogram(pName),
                                            style: TextStyle(
                                              color: isCurrent ? tokens.canvasBg : tokens.textPrimary,
                                              fontSize: 10,
                                              fontWeight: FontWeight.w700,
                                            ),
                                          ),
                                        ),
                                        const SizedBox(width: 8),
                                        Expanded(
                                          child: Column(
                                            crossAxisAlignment: CrossAxisAlignment.start,
                                            children: <Widget>[
                                              Text(
                                                pName,
                                                maxLines: 1,
                                                overflow: TextOverflow.ellipsis,
                                                style: TextStyle(
                                                  color: tokens.textPrimary,
                                                  fontSize: 12,
                                                  fontWeight: isCurrent ? FontWeight.w600 : FontWeight.w500,
                                                ),
                                              ),
                                              Text(
                                                pPath,
                                                maxLines: 1,
                                                overflow: TextOverflow.ellipsis,
                                                style: TextStyle(
                                                  color: tokens.textSecondary,
                                                  fontSize: 10,
                                                  fontFamily: kMachCodeFontFamily,
                                                ),
                                              ),
                                            ],
                                          ),
                                        ),
                                        IconButton(
                                          style: IconButton.styleFrom(
                                            minimumSize: const Size(24, 24),
                                            padding: EdgeInsets.zero,
                                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                          ),
                                          tooltip: 'Open $pName in New Window',
                                          icon: Icon(Icons.open_in_new, size: 14, color: tokens.accent),
                                          onPressed: () {
                                            Navigator.of(dialogCtx).pop();
                                            _openProjectInNewWindow(pPath);
                                          },
                                        ),
                                        IconButton(
                                          style: IconButton.styleFrom(
                                            minimumSize: const Size(24, 24),
                                            padding: EdgeInsets.zero,
                                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                          ),
                                          tooltip: 'Remove $pName from Recent',
                                          icon: Icon(Icons.close, size: 13, color: tokens.textSecondary),
                                          onPressed: () async {
                                            await widget.client.dispatchCommand(
                                              'workspace.recentProjects',
                                              <String, dynamic>{'action': 'remove', 'path': pPath},
                                            );
                                            setMenuState(() {
                                              items.removeWhere((Map<String, dynamic> it) => it['path'] == pPath);
                                            });
                                            await _refreshRecentProjects();
                                          },
                                        ),
                                      ],
                                    ),
                                  ),
                                );
                              },
                            ),
                          ),
                        const SizedBox(height: 4),
                        Divider(color: tokens.borderSubtle, height: 1),
                        Padding(
                          padding: const EdgeInsets.all(6),
                          child: Row(
                            children: <Widget>[
                              Expanded(
                                child: TextButton.icon(
                                  onPressed: () {
                                    Navigator.of(dialogCtx).pop();
                                    _openNewProjectDialog();
                                  },
                                  style: TextButton.styleFrom(
                                    foregroundColor: tokens.accent,
                                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                                    minimumSize: Size.zero,
                                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                  ),
                                  icon: const Icon(Icons.add_box_outlined, size: 15),
                                  label: const Text('New Project…', style: TextStyle(fontSize: 12)),
                                ),
                              ),
                              const SizedBox(width: 6),
                              Expanded(
                                child: TextButton.icon(
                                  onPressed: () {
                                    Navigator.of(dialogCtx).pop();
                                    _openWorkspaceFolderDialog();
                                  },
                                  style: TextButton.styleFrom(
                                    foregroundColor: tokens.textPrimary,
                                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                                    minimumSize: Size.zero,
                                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                  ),
                                  icon: const Icon(Icons.folder_open_outlined, size: 15),
                                  label: const Text('Open Folder…', style: TextStyle(fontSize: 12)),
                                ),
                              ),
                            ],
                          ),
                        ),
                        Divider(color: tokens.borderSubtle, height: 1),
                        InkWell(
                          onTap: () {
                            Navigator.of(dialogCtx).pop();
                            setState(() => _showWelcomeScreen = true);
                          },
                          child: Padding(
                            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                            child: Row(
                              children: <Widget>[
                                Icon(Icons.home_outlined, size: 14, color: tokens.textSecondary),
                                const SizedBox(width: 8),
                                Text(
                                  'Welcome Screen',
                                  style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            );
          },
        );
      },
    );
  }

  Future<void> _switchToTab(String docId) async {
    if (_openTabs.isNotEmpty && docId == _activeSnapshot.docId) return;
    _recordNavLocation();
    if (_autoSaveEnabled && _activeSnapshot.dirty) {
      await _autoSaveActiveDoc(skipFormat: true, reason: 'autosave');
    }
    try {
      final dynamic snapRaw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{'docId': docId, 'startLine': 0, 'maxLines': 120},
      );
      if (snapRaw is Map<String, dynamic> && mounted) {
        final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto.fromJson(snapRaw);
        setState(() {
          _activeSnapshot = snap;
          _ensureTabForSnapshot(snap);
          _statusMessage = 'Switched tab to ${snap.path}';
        });
        if (_showFindBar && _findController.text.isNotEmpty) {
          await _runFindInDoc(jumpToMatch: false);
        }
        await _persistWorkspaceTabs();
        await _refreshGitGutterForActiveDoc();
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Switch tab failed: $err');
      }
    }
  }

  Future<void> _closeTab(String docId) async {
    try {
      // Auto-save dirty document before closing the tab (records Local History snapshot!).
      if (_autoSaveEnabled && _activeSnapshot.docId == docId && _activeSnapshot.dirty) {
        await _autoSaveActiveDoc(skipFormat: true, reason: 'tab.close');
      }
      final int idx = _openTabs.indexWhere((Map<String, dynamic> t) => t['docId'] == docId);
      final String closedPath = idx >= 0
          ? ((_openTabs[idx]['path'] as String?) ?? docId)
          : docId;
      await widget.client.dispatchCommand('doc.close', <String, dynamic>{'docId': docId});
      if (!mounted) return;
      if (closedPath.isNotEmpty) {
        _closedTabPaths.remove(closedPath);
        _closedTabPaths.add(closedPath);
        if (_closedTabPaths.length > 25) {
          _closedTabPaths.removeAt(0);
        }
      }
      setState(() {
        if (idx >= 0) {
          _openTabs.removeAt(idx);
        }
        if (_openTabs.isEmpty) {
          _showFindBar = false;
          _showReplaceRow = false;
        }
        _statusMessage = 'Closed tab $docId';
      });
      if (_activeSnapshot.docId == docId && _openTabs.isNotEmpty) {
        final int nextIdx = (idx - 1).clamp(0, _openTabs.length - 1);
        final String nextId = (_openTabs[nextIdx]['docId'] as String?) ?? '';
        if (nextId.isNotEmpty) {
          await _switchToTab(nextId);
        }
      } else {
        await _persistWorkspaceTabs();
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'doc.close failed: $err');
      }
    }
  }

  void _cycleNextTab() {
    if (_openTabs.length < 2) return;
    final int cur = _openTabs.indexWhere((Map<String, dynamic> t) => t['docId'] == _activeSnapshot.docId);
    final int next = (cur + 1) % _openTabs.length;
    final String nextId = (_openTabs[next]['docId'] as String?) ?? '';
    if (nextId.isNotEmpty) {
      _switchToTab(nextId);
    }
  }

  void _reorderTab(int fromIndex, int toIndex) {
    if (fromIndex == toIndex || fromIndex < 0 || toIndex < 0) return;
    if (fromIndex >= _openTabs.length || toIndex >= _openTabs.length) return;
    setState(() {
      final Map<String, dynamic> moved = _openTabs.removeAt(fromIndex);
      _openTabs.insert(toIndex, moved);
    });
  }

  Future<void> _promptCreateFile({required bool isDir}) async {
    final String initialText = _selectedTreePath.isNotEmpty &&
            _treeEntries.any((Map<String, dynamic> e) =>
                e['relPath'] == _selectedTreePath && e['isDir'] == true)
        ? '$_selectedTreePath/'
        : '';
    final String? entered = await showDialog<String>(
      context: context,
      builder: (BuildContext ctx) => _NamePromptDialog(
        title: isDir ? 'New Folder' : 'New File',
        confirmLabel: 'Create',
        fieldKey: const Key('mach_tree_name_input'),
        initialText: initialText,
        hintText: isDir ? 'pkg/feature' : 'pkg/feature/service.go',
      ),
    );
    if (entered == null || entered.isEmpty || !mounted) return;
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'workspace.createFile',
        <String, dynamic>{'path': entered, 'isDir': isDir, 'content': ''},
      );
      await _refreshWorkspaceTree();
      final List<String> parts = entered.split('/');
      if (parts.length > 1) {
        String cur = '';
        for (int i = 0; i < parts.length - 1; i++) {
          cur = cur.isEmpty ? parts[i] : '$cur/${parts[i]}';
          _expandedDirs.add(cur);
        }
      }
      if (!isDir && res is Map<String, dynamic>) {
        final String createdPath = (res['path'] as String?) ?? entered;
        await _openWorkspaceFile(createdPath);
      } else if (mounted) {
        setState(() => _statusMessage = 'Created ${isDir ? 'folder' : 'file'} $entered');
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'workspace.createFile failed: $err');
      }
    }
  }

  String _parentRelDir(String relPath) {
    final String normalized = relPath.replaceAll('\\', '/');
    final int slash = normalized.lastIndexOf('/');
    return slash > 0 ? normalized.substring(0, slash) : '';
  }

  String _baseRelName(String relPath) {
    final String normalized = relPath.replaceAll('\\', '/');
    final int slash = normalized.lastIndexOf('/');
    return slash >= 0 ? normalized.substring(slash + 1) : normalized;
  }

  bool _canDropTreeItem(String draggedRel, String targetDirRel) {
    if (draggedRel.isEmpty) return false;
    if (draggedRel == targetDirRel) return false;
    if (targetDirRel.isNotEmpty && targetDirRel.startsWith('$draggedRel/')) {
      return false;
    }
    if (_parentRelDir(draggedRel) == targetDirRel) {
      return false;
    }
    return true;
  }

  void _scheduleHoverExpandDir(String dirRel, bool alreadyExpanded) {
    _treeHoverExpandTimer?.cancel();
    if (dirRel.isEmpty || alreadyExpanded) return;
    _treeHoverExpandTimer = Timer(const Duration(milliseconds: 650), () {
      if (!mounted) return;
      if (_treeDropTargetDir == dirRel && !_expandedDirs.contains(dirRel)) {
        setState(() => _expandedDirs.add(dirRel));
      }
    });
  }

  Future<void> _moveTreeEntry(String oldRel, String targetDirRel) async {
    if (!_canDropTreeItem(oldRel, targetDirRel)) return;
    final String baseName = _baseRelName(oldRel);
    final String newRel = targetDirRel.isEmpty ? baseName : '$targetDirRel/$baseName';
    await _renameOrMoveTreeEntry(oldRel, newRel, verb: 'Moved');
  }

  Future<void> _renameOrMoveTreeEntry(
    String oldRel,
    String newRel, {
    required String verb,
  }) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.renameFile',
        <String, dynamic>{'oldPath': oldRel, 'newPath': newRel},
      );
      final Map<String, dynamic> res =
          raw is Map<String, dynamic> ? raw : const <String, dynamic>{};
      final String oldAbs = (res['oldPath'] as String?) ?? oldRel;
      final String newAbs = (res['newPath'] as String?) ?? newRel;

      final String oldAbsSlash = oldAbs.replaceAll('\\', '/');
      final String oldAbsPrefix = '$oldAbsSlash/';
      final String oldRelPrefix = '$oldRel/';

      String? movedActiveDocId;
      if (mounted) {
        setState(() {
          // Keep destination folder expanded and rewrite expanded subpaths if a directory moved.
          final String destParent = _parentRelDir(newRel);
          if (destParent.isNotEmpty) {
            _expandedDirs.add(destParent);
          }
          final List<String> rewriteExpanded = _expandedDirs
              .where((String d) => d == oldRel || d.startsWith(oldRelPrefix))
              .toList(growable: false);
          for (final String d in rewriteExpanded) {
            _expandedDirs.remove(d);
            _expandedDirs.add(
              d == oldRel ? newRel : '$newRel/${d.substring(oldRelPrefix.length)}',
            );
          }

          // Update open tab docId/path/label when a moved file or folder contains open tabs.
          for (int i = 0; i < _openTabs.length; i++) {
            final Map<String, dynamic> tab = _openTabs[i];
            final String tabPath = ((tab['path'] as String?) ?? '').replaceAll('\\', '/');
            final String tabDocId = ((tab['docId'] as String?) ?? '').replaceAll('\\', '/');
            String? nextPath;
            if (tabPath == oldAbsSlash || tabPath == oldRel) {
              nextPath = newAbs;
            } else if (tabPath.startsWith(oldAbsPrefix)) {
              nextPath = '$newAbs/${tabPath.substring(oldAbsPrefix.length)}';
            } else if (tabPath.startsWith(oldRelPrefix)) {
              nextPath = '$newRel/${tabPath.substring(oldRelPrefix.length)}';
            }
            if (nextPath != null) {
              final String nextLabel = _baseRelName(nextPath);
              final bool wasActive = tabDocId == _activeSnapshot.docId.replaceAll('\\', '/') ||
                  tabPath == _activeSnapshot.path.replaceAll('\\', '/');
              _openTabs[i] = <String, dynamic>{
                ...tab,
                'docId': nextPath,
                'path': nextPath,
                'label': nextLabel.isEmpty ? nextPath : nextLabel,
              };
              if (wasActive) {
                movedActiveDocId = nextPath;
              }
            }
          }

          _selectedTreePath = newRel;
          final List<dynamic> updatedRefs =
              res['updatedReferences'] as List<dynamic>? ?? const <dynamic>[];
          final int refEdits = (res['referenceEditCount'] as num?)?.toInt() ?? 0;
          _statusMessage = updatedRefs.isNotEmpty
              ? '$verb $oldRel → $newRel (updated $refEdits references in ${updatedRefs.length} file${updatedRefs.length == 1 ? '' : 's'})'
              : '$verb $oldRel → $newRel';
        });
      }

      if (movedActiveDocId != null && movedActiveDocId!.isNotEmpty) {
        await _switchToTab(movedActiveDocId!);
      } else if ((res['updatedReferences'] as List<dynamic>? ?? const <dynamic>[]).isNotEmpty &&
          _activeSnapshot.docId.isNotEmpty) {
        // Refresh the active open buffer in case its imports/references were rewritten by the move.
        final dynamic snapRaw = await widget.client.dispatchCommand(
          'editor.displaySnapshot',
          <String, dynamic>{
            'docId': _activeSnapshot.docId,
            'startLine': _activeSnapshot.startLine,
            'maxLines': 120,
          },
        );
        if (mounted && snapRaw is Map<String, dynamic>) {
          _applySnapshotFast(EditorDisplaySnapshotDto.fromJson(snapRaw));
        }
      }
      await _refreshWorkspaceTree();
      unawaited(_refreshGitBranchHeader());
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'workspace.renameFile failed: $err');
      }
    }
  }

  Future<void> _promptRenameSelectedTreeEntry() async {
    if (_selectedTreePath.isEmpty) {
      setState(() => _statusMessage = 'Select a file or folder in the Project tree first');
      return;
    }
    final String? nextRel = await showDialog<String>(
      context: context,
      builder: (BuildContext ctx) => _NamePromptDialog(
        title: 'Rename / Move',
        confirmLabel: 'Rename',
        fieldKey: const Key('mach_tree_rename_input'),
        initialText: _selectedTreePath,
        hintText: _selectedTreePath,
      ),
    );
    if (nextRel == null || nextRel.isEmpty || nextRel == _selectedTreePath || !mounted) return;
    await _renameOrMoveTreeEntry(_selectedTreePath, nextRel, verb: 'Renamed');
  }

  Map<String, dynamic>? _findTreeEntryByRel(String relPath) {
    if (relPath.isEmpty) return null;
    for (final Map<String, dynamic> e in _treeEntries) {
      if ((e['relPath'] as String?) == relPath) {
        return e;
      }
    }
    return null;
  }

  void _scrollTreeIndexIntoView(int index) {
    if (!_projectTreeScrollController.hasClients || index < 0) return;
    const double rowHeight = 25.0;
    final double itemTop = index * rowHeight;
    final double itemBottom = itemTop + rowHeight;
    final ScrollPosition pos = _projectTreeScrollController.position;
    final double cur = pos.pixels;
    final double viewHeight = pos.viewportDimension;
    if (itemTop < cur) {
      _projectTreeScrollController.jumpTo(itemTop.clamp(0.0, pos.maxScrollExtent));
    } else if (itemBottom > cur + viewHeight) {
      _projectTreeScrollController
          .jumpTo((itemBottom - viewHeight).clamp(0.0, pos.maxScrollExtent));
    }
  }

  void _copyTreeEntry(String relPath, {required bool cut}) {
    if (relPath.isEmpty) return;
    final String base = _baseRelName(relPath);
    setState(() {
      _selectedTreePath = relPath;
      _treeClipboardPath = relPath;
      _treeClipboardCut = cut;
      _statusMessage = cut
          ? 'Cut $base — press Ctrl+V on a folder to move'
          : 'Copied $base — press Ctrl+V on a folder to paste';
    });
  }

  String _suggestCopyName(String baseName, String targetDirRel) {
    final Set<String> existing = _treeEntries
        .map((Map<String, dynamic> e) => (e['relPath'] as String?) ?? '')
        .toSet();
    final int dot = baseName.lastIndexOf('.');
    final bool hasExt = dot > 0 && dot < baseName.length - 1;
    final String stem = hasExt ? baseName.substring(0, dot) : baseName;
    final String ext = hasExt ? baseName.substring(dot) : '';

    for (int n = 1; n <= 999; n++) {
      final String suffix = n == 1 ? 'Copy' : 'Copy$n';
      final String candName = '$stem$suffix$ext';
      final String candRel = targetDirRel.isEmpty ? candName : '$targetDirRel/$candName';
      if (!existing.contains(candRel)) {
        return candName;
      }
    }
    return '${stem}Copy$ext';
  }

  Future<void> _pasteIntoTreeTarget({String? targetRel}) async {
    final String? srcRel = _treeClipboardPath;
    if (srcRel == null || srcRel.isEmpty) {
      if (mounted) {
        setState(() => _statusMessage = 'Nothing copied in Project tree');
      }
      return;
    }

    final String anchorRel = targetRel ?? _selectedTreePath;
    final Map<String, dynamic>? anchorEntry = _findTreeEntryByRel(anchorRel);
    String targetDirRel = '';
    if (anchorEntry != null) {
      final bool anchorIsDir = (anchorEntry['isDir'] as bool?) ?? false;
      targetDirRel = anchorIsDir ? anchorRel : _parentRelDir(anchorRel);
    }

    if (_treeClipboardCut) {
      if (!_canDropTreeItem(srcRel, targetDirRel)) {
        if (mounted) {
          setState(() => _statusMessage = 'Cannot move $srcRel into ${targetDirRel.isEmpty ? 'workspace root' : targetDirRel}');
        }
        return;
      }
      setState(() {
        _treeClipboardPath = null;
        _treeClipboardCut = false;
      });
      await _moveTreeEntry(srcRel, targetDirRel);
      return;
    }

    final Map<String, dynamic>? srcEntry = _findTreeEntryByRel(srcRel);
    final bool srcIsDir = (srcEntry?['isDir'] as bool?) ?? false;
    final String srcBase = _baseRelName(srcRel);
    final String srcParent = _parentRelDir(srcRel);
    final String defaultDestRel = targetDirRel.isEmpty ? srcBase : '$targetDirRel/$srcBase';
    final bool destExists = _treeEntries.any(
      (Map<String, dynamic> e) => (e['relPath'] as String?) == defaultDestRel,
    );

    String destRel = defaultDestRel;
    if (srcParent == targetDirRel || destExists) {
      final String suggested = _suggestCopyName(srcBase, targetDirRel);
      final bool isJava = srcBase.toLowerCase().endsWith('.java');
      final String? entered = await showDialog<String>(
        context: context,
        builder: (BuildContext ctx) => _NamePromptDialog(
          title: 'Copy ${isJava ? 'Class' : (srcIsDir ? 'Folder' : 'File')}',
          confirmLabel: 'Copy',
          fieldKey: const Key('mach_tree_copy_input'),
          initialText: suggested,
          hintText: suggested,
        ),
      );
      if (entered == null || entered.trim().isEmpty || !mounted) return;
      final String clean = entered.trim();
      destRel = clean.contains('/')
          ? clean
          : (targetDirRel.isEmpty ? clean : '$targetDirRel/$clean');
    }

    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.copyFile',
        <String, dynamic>{'sourcePath': srcRel, 'destPath': destRel},
      );
      final Map<String, dynamic> res =
          raw is Map<String, dynamic> ? raw : const <String, dynamic>{};
      final String destAbs = (res['destPath'] as String?) ?? destRel;
      final int adaptedJava = (res['adaptedJavaFiles'] as num?)?.toInt() ?? 0;
      final bool copiedIsDir = (res['isDir'] as bool?) ?? srcIsDir;

      if (mounted) {
        setState(() {
          if (targetDirRel.isNotEmpty) {
            String cur = '';
            for (final String seg in targetDirRel.split('/')) {
              if (seg.isEmpty) continue;
              cur = cur.isEmpty ? seg : '$cur/$seg';
              _expandedDirs.add(cur);
            }
          }
          _selectedTreePath = destRel;
          _statusMessage = adaptedJava > 0
              ? 'Copied $srcRel → $destRel (updated Java package/class in $adaptedJava file${adaptedJava == 1 ? '' : 's'})'
              : 'Copied $srcRel → $destRel';
        });
      }
      await _refreshWorkspaceTree();
      if (!copiedIsDir && destAbs.isNotEmpty && mounted) {
        await _openWorkspaceFile(destAbs);
      }
      unawaited(_refreshGitBranchHeader());
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'workspace.copyFile failed: $err');
      }
    }
  }

  KeyEventResult _handleProjectTreeKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final LogicalKeyboardKey key = event.logicalKey;
    final bool isCtrlOrMeta =
        HardwareKeyboard.instance.isControlPressed || HardwareKeyboard.instance.isMetaPressed;
    final bool isAlt = HardwareKeyboard.instance.isAltPressed;

    if (key == LogicalKeyboardKey.escape) {
      _projectTreeFocusNode.unfocus();
      return KeyEventResult.handled;
    }

    if (isCtrlOrMeta && !isAlt) {
      if (key == LogicalKeyboardKey.keyC && event is KeyDownEvent) {
        if (_selectedTreePath.isNotEmpty) {
          _copyTreeEntry(_selectedTreePath, cut: false);
          return KeyEventResult.handled;
        }
      } else if (key == LogicalKeyboardKey.keyX && event is KeyDownEvent) {
        if (_selectedTreePath.isNotEmpty) {
          _copyTreeEntry(_selectedTreePath, cut: true);
          return KeyEventResult.handled;
        }
      } else if (key == LogicalKeyboardKey.keyV && event is KeyDownEvent) {
        if (_treeClipboardPath != null && _treeClipboardPath!.isNotEmpty) {
          unawaited(_pasteIntoTreeTarget());
          return KeyEventResult.handled;
        }
      }
      return KeyEventResult.ignored;
    }

    if (isAlt) {
      return KeyEventResult.ignored;
    }

    final List<Map<String, dynamic>> visible = _visibleTreeEntries();
    if (visible.isEmpty) {
      return KeyEventResult.ignored;
    }
    int curIdx = visible.indexWhere(
      (Map<String, dynamic> e) => (e['relPath'] as String?) == _selectedTreePath,
    );

    if (key == LogicalKeyboardKey.arrowDown) {
      final int nextIdx = curIdx < 0 ? 0 : (curIdx + 1).clamp(0, visible.length - 1);
      final String nextRel = (visible[nextIdx]['relPath'] as String?) ?? '';
      setState(() => _selectedTreePath = nextRel);
      _scrollTreeIndexIntoView(nextIdx);
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.arrowUp) {
      final int nextIdx =
          curIdx < 0 ? visible.length - 1 : (curIdx - 1).clamp(0, visible.length - 1);
      final String nextRel = (visible[nextIdx]['relPath'] as String?) ?? '';
      setState(() => _selectedTreePath = nextRel);
      _scrollTreeIndexIntoView(nextIdx);
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.home) {
      final String nextRel = (visible.first['relPath'] as String?) ?? '';
      setState(() => _selectedTreePath = nextRel);
      _scrollTreeIndexIntoView(0);
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.end) {
      final String nextRel = (visible.last['relPath'] as String?) ?? '';
      setState(() => _selectedTreePath = nextRel);
      _scrollTreeIndexIntoView(visible.length - 1);
      return KeyEventResult.handled;
    }

    if (curIdx < 0) {
      return KeyEventResult.ignored;
    }
    final Map<String, dynamic> cur = visible[curIdx];
    final String curRel = (cur['relPath'] as String?) ?? '';
    final String curFull = (cur['path'] as String?) ?? curRel;
    final bool curIsDir = (cur['isDir'] as bool?) ?? false;

    if (key == LogicalKeyboardKey.arrowRight) {
      if (curIsDir) {
        if (!_expandedDirs.contains(curRel)) {
          setState(() => _expandedDirs.add(curRel));
        } else if (curIdx + 1 < visible.length) {
          final String nextRel = (visible[curIdx + 1]['relPath'] as String?) ?? '';
          if (nextRel.startsWith('$curRel/')) {
            setState(() => _selectedTreePath = nextRel);
            _scrollTreeIndexIntoView(curIdx + 1);
          }
        }
      }
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.arrowLeft) {
      if (curIsDir && _expandedDirs.contains(curRel)) {
        setState(() => _expandedDirs.remove(curRel));
      } else {
        final String parentRel = _parentRelDir(curRel);
        if (parentRel.isNotEmpty) {
          final int parentIdx = visible.indexWhere(
            (Map<String, dynamic> e) => (e['relPath'] as String?) == parentRel,
          );
          if (parentIdx >= 0) {
            setState(() => _selectedTreePath = parentRel);
            _scrollTreeIndexIntoView(parentIdx);
          }
        }
      }
      return KeyEventResult.handled;
    }
    if ((key == LogicalKeyboardKey.enter ||
            key == LogicalKeyboardKey.numpadEnter ||
            key == LogicalKeyboardKey.space) &&
        event is KeyDownEvent) {
      if (curIsDir) {
        setState(() {
          if (_expandedDirs.contains(curRel)) {
            _expandedDirs.remove(curRel);
          } else {
            _expandedDirs.add(curRel);
          }
        });
      } else {
        unawaited(_openWorkspaceFile(curFull));
      }
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.f2 && event is KeyDownEvent) {
      unawaited(_promptRenameSelectedTreeEntry());
      return KeyEventResult.handled;
    }
    if ((key == LogicalKeyboardKey.delete || key == LogicalKeyboardKey.backspace) &&
        event is KeyDownEvent) {
      unawaited(_deleteSelectedTreeEntry());
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _deleteSelectedTreeEntry() async {
    if (_selectedTreePath.isEmpty) {
      setState(() => _statusMessage = 'Select a file or folder in the Project tree first');
      return;
    }
    final String target = _selectedTreePath;
    try {
      await widget.client.dispatchCommand(
        'workspace.deleteFile',
        <String, dynamic>{'path': target},
      );
      await _refreshWorkspaceTree();
      if (mounted) {
        setState(() {
          _openTabs.removeWhere((Map<String, dynamic> t) =>
              (t['path'] as String? ?? '').endsWith(target));
          _selectedTreePath = '';
          _statusMessage = 'Deleted $target';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'workspace.deleteFile failed: $err');
      }
    }
  }

  void _openFindBar({required bool replace}) {
    if (_openTabs.isEmpty) return;
    setState(() {
      _showFindBar = true;
      _showReplaceRow = replace || _showReplaceRow;
    });
    _findFocusNode.requestFocus();
    if (_findController.text.isNotEmpty) {
      _runFindInDoc(jumpToMatch: false);
    }
  }

  void _closeFindBar() {
    setState(() {
      _showFindBar = false;
      _showReplaceRow = false;
      _findError = '';
    });
  }

  Future<void> _runFindInDoc({bool jumpToMatch = true}) async {
    final String q = _findController.text;
    if (q.isEmpty) {
      setState(() {
        _findMatches = const <Map<String, dynamic>>[];
        _activeFindMatchIndex = 0;
        _findError = '';
      });
      return;
    }
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'editor.findInDoc',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'query': q,
          'caseSensitive': _findCaseSensitive,
          'wholeWord': _findWholeWord,
          'regex': _findRegex,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> matches = (raw['matches'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
        setState(() {
          _findMatches = matches;
          _activeFindMatchIndex = matches.isEmpty ? 0 : _activeFindMatchIndex.clamp(0, matches.length - 1);
          _findError = '';
        });
        if (jumpToMatch && matches.isNotEmpty) {
          await _jumpToFindMatch(_activeFindMatchIndex);
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _findMatches = const <Map<String, dynamic>>[];
          _findError = 'Invalid pattern';
          _statusMessage = 'editor.findInDoc failed: $err';
        });
      }
    }
  }

  Future<void> _jumpToFindMatch(int index) async {
    if (_findMatches.isEmpty) return;
    final int idx = ((index % _findMatches.length) + _findMatches.length) % _findMatches.length;
    final Map<String, dynamic> m = _findMatches[idx];
    final int startOff = (m['startOffset'] as num?)?.toInt() ?? 0;
    final int endOff = (m['endOffset'] as num?)?.toInt() ?? startOff;
    final int line = (m['line'] as num?)?.toInt() ?? 0;
    setState(() => _activeFindMatchIndex = idx);
    try {
      await widget.client.dispatchCommand(
        'editor.setSelections',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'selections': <Map<String, int>>[
            <String, int>{'anchorOffset': startOff, 'headOffset': endOff},
          ],
        },
      );
      final dynamic snapRaw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'startLine': (line - 4).clamp(0, 1000000),
          'maxLines': 120,
        },
      );
      if (snapRaw is Map<String, dynamic> && mounted) {
        setState(() => _activeSnapshot = EditorDisplaySnapshotDto.fromJson(snapRaw));
      }
    } catch (_) {}
  }

  Future<void> _replaceInDoc({required bool replaceAll}) async {
    final String q = _findController.text;
    if (q.isEmpty) return;
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'editor.replaceInDoc',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'query': q,
          'replacement': _replaceController.text,
          'caseSensitive': _findCaseSensitive,
          'wholeWord': _findWholeWord,
          'regex': _findRegex,
          'replaceAll': replaceAll,
          'matchIndex': _activeFindMatchIndex,
        },
      );
      await _refreshActiveSnapshot();
      await _runFindInDoc(jumpToMatch: !replaceAll);
      if (mounted && res is Map<String, dynamic>) {
        final int n = (res['replacedCount'] as num?)?.toInt() ?? 0;
        setState(() => _statusMessage = 'Replaced $n occurrence(s) (Ctrl+Z to undo)');
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'editor.replaceInDoc failed: $err');
      }
    }
  }

  Future<void> _refreshActiveSnapshot() async {
    final requested = _activeSnapshot;
    final dynamic snapRaw = await widget.client.dispatchCommand(
      'editor.displaySnapshot',
      <String, dynamic>{
        'docId': requested.docId,
        'startLine': requested.startLine,
        'maxLines': 120,
      },
    );
    // A navigation or edit may have replaced this view while the read was pending.
    if (mounted && identical(requested, _activeSnapshot) && snapRaw is Map<String, dynamic>) {
      final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto.fromJson(snapRaw);
      setState(() {
        _activeSnapshot = snap;
        _ensureTabForSnapshot(snap);
      });
    }
  }

  Future<void> _openWorkspaceFile(
    String path, {
    bool persistTabs = true,
    int? targetPane,
  }) async {
    final int pane = targetPane ?? (_layout.editorSplitMode == 'vertical' ? _focusedEditorPane : 0);
    if (pane == 0 && path != _activeSnapshot.path) {
      _recordNavLocation();
      if (_autoSaveEnabled && _activeSnapshot.dirty && persistTabs) {
        await _autoSaveActiveDoc(skipFormat: true, reason: 'autosave');
      }
    }
    try {
      final dynamic combined = await widget.client.dispatchCommand(
        'editor.applyAndSnapshot',
        <String, dynamic>{
          'command': 'doc.open',
          'params': <String, dynamic>{'path': path},
          'docId': path,
          'startLine': 0,
          'maxLines': 120,
          'ensureCaretVisible': false,
          'allowStaleGutter': false,
        },
      );
      dynamic snapRaw =
          combined is Map<String, dynamic> ? combined['snapshot'] : null;
      snapRaw ??= await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{'docId': path, 'startLine': 0, 'maxLines': 120},
      );
      if (snapRaw is Map<String, dynamic> && mounted) {
        final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto.fromJson(snapRaw);
        if (pane == 1) {
          if (_layout.editorSplitMode != 'vertical') {
            await _updateLayout(_layout.copyWith(editorSplitMode: 'vertical'));
          }
          if (!mounted) return;
          setState(() {
            _focusedEditorPane = 1;
            _secondarySnapshotNotifier.value = snap;
            _ensureSecondaryTabForSnapshot(snap);
            _statusMessage = 'Opened $path in split pane';
          });
        } else {
          setState(() {
            _focusedEditorPane = 0;
            _activeSnapshot = snap;
            _ensureTabForSnapshot(snap);
            _statusMessage = 'Opened $path';
          });
          if (persistTabs) {
            unawaited(_persistWorkspaceTabs());
          }
          unawaited(_refreshGitGutterForActiveDoc());
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusMessage = 'Failed to open $path: $err';
        });
      }
    }
  }

  Future<void> _openFileToSide(String pathOrDocId) async {
    if (pathOrDocId.isEmpty) return;
    await _openWorkspaceFile(pathOrDocId, persistTabs: false, targetPane: 1);
  }

  Future<void> _switchSecondaryTab(String docId) async {
    if (docId.isEmpty) return;
    setState(() => _focusedEditorPane = 1);
    if (_secondarySnapshotNotifier.value?.docId == docId) return;
    try {
      final dynamic snapRaw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{'docId': docId, 'startLine': 0, 'maxLines': 120},
      );
      if (snapRaw is Map<String, dynamic> && mounted) {
        final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto.fromJson(snapRaw);
        setState(() {
          _secondarySnapshotNotifier.value = snap;
          _ensureSecondaryTabForSnapshot(snap);
          _statusMessage = 'Split pane switched to ${snap.path}';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Switch split tab failed: $err');
      }
    }
  }

  Future<void> _closeSecondaryTab(String docId) async {
    final int idx = _secondaryTabs.indexWhere((Map<String, dynamic> t) => t['docId'] == docId);
    if (idx < 0) return;
    setState(() {
      _secondaryTabs.removeAt(idx);
    });
    if (_secondaryTabs.isEmpty) {
      setState(() {
        _secondarySnapshotNotifier.value = null;
        _focusedEditorPane = 0;
      });
      await _updateLayout(_layout.copyWith(editorSplitMode: 'single'));
      return;
    }
    if (_secondarySnapshotNotifier.value?.docId == docId) {
      final int nextIdx = (idx - 1).clamp(0, _secondaryTabs.length - 1);
      final String nextId = (_secondaryTabs[nextIdx]['docId'] as String?) ?? '';
      if (nextId.isNotEmpty) {
        await _switchSecondaryTab(nextId);
      }
    }
  }

  Future<void> _toggleVerticalSplit() async {
    final String nextMode =
        _layout.editorSplitMode == 'vertical' ? 'single' : 'vertical';
    if (nextMode == 'vertical') {
      if (_secondarySnapshotNotifier.value == null) {
        // Seed pane 2 with another open tab if available, otherwise mirror current doc.
        final Map<String, dynamic>? otherTab = _openTabs.cast<Map<String, dynamic>?>().firstWhere(
              (Map<String, dynamic>? t) =>
                  t != null && (t['docId'] as String?) != _activeSnapshot.docId,
              orElse: () => null,
            );
        if (otherTab != null) {
          final String otherId = (otherTab['docId'] as String?) ?? '';
          final dynamic raw = await widget.client.dispatchCommand(
            'editor.displaySnapshot',
            <String, dynamic>{'docId': otherId, 'startLine': 0, 'maxLines': 120},
          );
          if (mounted && raw is Map<String, dynamic>) {
            final EditorDisplaySnapshotDto secSnap = EditorDisplaySnapshotDto.fromJson(raw);
            _secondarySnapshotNotifier.value = secSnap;
            _ensureSecondaryTabForSnapshot(secSnap);
          }
        }
        if (_secondarySnapshotNotifier.value == null) {
          _secondarySnapshotNotifier.value = _activeSnapshot;
          _ensureSecondaryTabForSnapshot(_activeSnapshot);
        }
      }
    } else {
      _focusedEditorPane = 0;
    }
    await _updateLayout(_layout.copyWith(editorSplitMode: nextMode));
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
    final Map<String, dynamic> params = _currentWorkspaceDir != null
        ? <String, dynamic>{'rootDir': _currentWorkspaceDir}
        : const <String, dynamic>{};
    await widget.client.dispatchCommand('jobs.startIndex', params);
    await _loadKeymapAndJobs();
    if (mounted) {
      setState(() => _statusMessage = 'Started background workspace index job');
    }
  }

  void _adjustZoom(double delta) {
    final double next = (((widget.zoom + delta) * 100).round() / 100.0).clamp(0.8, 2.2);
    widget.onZoomChanged?.call(next);
    unawaited(widget.client.dispatchCommand('prefs.setZoom', <String, dynamic>{'zoom': next}).catchError((_) {}));
  }

  void _resetZoom() {
    final double next = widget.defaultZoom.clamp(0.8, 2.2);
    widget.onZoomChanged?.call(next);
    unawaited(widget.client.dispatchCommand('prefs.setZoom', <String, dynamic>{'zoom': next}).catchError((_) {}));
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
        workspaceDir: _currentWorkspaceDir,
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

  Future<void> _openFindInFilesDialog({bool replaceMode = false}) async {
    final FindInFilesJumpTarget? target = await showDialog<FindInFilesJumpTarget>(
      context: context,
      builder: (BuildContext ctx) => FindInFilesDialog(
        client: widget.client,
        workspaceRoot: _currentWorkspaceDir ?? '',
        initialReplaceMode: replaceMode,
      ),
    );
    if (target == null || !mounted) return;
    if (target.didReplace) {
      await _refreshActiveSnapshot();
      unawaited(_refreshWorkspaceTree());
      unawaited(_refreshGitBranchHeader());
      if (mounted) {
        setState(() => _statusMessage = 'Workspace Replace in Files applied (Ctrl+Z to undo open buffers)');
      }
      return;
    }
    await _jumpToProblem(<String, dynamic>{
      'path': target.path,
      'line': target.line,
      'col': target.col,
    });
  }

  Future<void> _findUsagesAtCaret({String? symbol}) async {
    final EditorDisplaySnapshotDto focusedSnap =
        (_layout.editorSplitMode == 'vertical' &&
                _focusedEditorPane == 1 &&
                _secondarySnapshotNotifier.value != null)
            ? _secondarySnapshotNotifier.value!
            : _activeSnapshot;
    final int col =
        focusedSnap.selections.isNotEmpty ? focusedSnap.selections.first.headCol : 0;
    if (!_layout.showBottom) {
      await _updateLayout(_layout.copyWith(showBottom: true));
    }
    if (mounted) {
      setState(() {
        _bottomTab = 'usages';
        _statusMessage = 'Finding usages…';
      });
    }
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'navigate.findUsages',
        <String, dynamic>{
          if (symbol != null && symbol.trim().isNotEmpty) 'symbol': symbol.trim(),
          if (focusedSnap.docId.isNotEmpty) 'docId': focusedSnap.docId,
          if (focusedSnap.path.isNotEmpty) 'path': focusedSnap.path,
          'line': focusedSnap.activeLine,
          'col': col,
        },
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final List<Map<String, dynamic>> groups =
          (raw['fileGroups'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
      setState(() {
        _usagesSymbol = (raw['symbol'] as String?) ?? (symbol ?? '');
        _usagesSource = (raw['source'] as String?) ?? 'stub-index';
        _usagesCount = (raw['count'] as num?)?.toInt() ?? 0;
        _usageFileGroups = groups;
        _bottomTab = 'usages';
        _statusMessage =
            'Found $_usagesCount usage${_usagesCount == 1 ? '' : 's'} of "$_usagesSymbol" across ${groups.length} file${groups.length == 1 ? '' : 's'}';
      });
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Find Usages failed: $err');
      }
    }
  }

  void _maybeLoadBlameForPath(String path) {
    if (path.isEmpty || path == _blameLoadedPath || path == _blameLoadingPath) return;
    _blameLoadingPath = path;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_refreshBlameForPath(path));
    });
  }

  Future<void> _refreshBlameForPath(String path) async {
    if (path.isEmpty) return;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.blame',
        <String, dynamic>{'path': path},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<dynamic> list = raw['lines'] as List<dynamic>? ?? const <dynamic>[];
        final Map<int, Map<String, dynamic>> map = <int, Map<String, dynamic>>{};
        for (final dynamic item in list) {
          if (item is Map<String, dynamic>) {
            final int ln = (item['line'] as num?)?.toInt() ?? 0;
            if (ln > 0) map[ln] = item;
          }
        }
        setState(() {
          _blameLoadedPath = path;
          _blameLoadingPath = null;
          _activeBlameByLine = map;
        });
      }
    } catch (_) {
      if (mounted) {
        _blameLoadingPath = null;
        _blameLoadedPath = path;
      }
    }
  }

  Future<void> _stashGitSave(String message) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.stashSave',
        <String, dynamic>{'message': message, 'includeUntracked': false},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> stashes =
            (raw['stashes'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        setState(() {
          _gitStashes = stashes;
          _statusMessage = 'Git stash saved (${stashes.length} total)';
        });
      }
      await _refreshGit();
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Git stash failed: $err');
      }
    }
  }

  Future<void> _stashGitPop(String ref) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.stashPop',
        <String, dynamic>{'ref': ref},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> stashes =
            (raw['stashes'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        setState(() {
          _gitStashes = stashes;
          _statusMessage = 'Popped $ref';
        });
      }
      await _refreshGit();
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Git stash pop failed: $err');
      }
    }
  }

  Future<void> _stashGitDrop(String ref) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.stashDrop',
        <String, dynamic>{'ref': ref},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> stashes =
            (raw['stashes'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        setState(() {
          _gitStashes = stashes;
          _statusMessage = 'Dropped $ref';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Git stash drop failed: $err');
      }
    }
  }

  Future<void> _openSideBySideDiff(String relPath, bool staged) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.sideBySideDiff',
        <String, dynamic>{'path': relPath, 'staged': staged},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final List<Map<String, dynamic>> rows =
          (raw['rows'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
      final List<Map<String, dynamic>> hunks =
          (raw['hunks'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
      await showDialog<void>(
        context: context,
        builder: (BuildContext ctx) => SideBySideDiffDialog(
          path: (raw['path'] as String?) ?? relPath,
          staged: raw['staged'] == true,
          leftLabel: (raw['leftLabel'] as String?) ?? 'HEAD',
          rightLabel: (raw['rightLabel'] as String?) ?? 'Working Tree',
          rows: rows,
          hunks: hunks,
          onStageHunk: (int idx) => unawaited(_stageGitHunk(relPath, idx)),
          onRollbackHunk: (int idx) => unawaited(_rollbackGitHunk(relPath, idx)),
          onOpenFile: () {
            final String target = (_currentWorkspaceDir != null &&
                    _currentWorkspaceDir!.isNotEmpty &&
                    !relPath.startsWith('/'))
                ? '$_currentWorkspaceDir/$relPath'
                : relPath;
            unawaited(_openWorkspaceFile(target));
          },
        ),
      );
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Side-by-Side Diff failed: $err');
      }
    }
  }

  Future<void> _openSettingsDialog({String initialSection = 'general'}) async {
    Map<String, dynamic> initialPrefs = <String, dynamic>{};
    try {
      final dynamic raw =
          await widget.client.dispatchCommand('prefs.get', const <String, dynamic>{});
      if (raw is Map<String, dynamic>) {
        initialPrefs = raw;
      }
    } catch (_) {}
    if (!mounted) return;

    final Map<String, dynamic>? updated = await showDialog<Map<String, dynamic>>(
      context: context,
      builder: (BuildContext ctx) => MachSettingsDialog(
        client: widget.client,
        initialPrefs: initialPrefs,
        initialSection: initialSection,
        onCheckForUpdates: () => unawaited(_openUpdateDialog(forceRefresh: true)),
      ),
    );
    if (updated == null || !mounted) return;
    await _applyPreferencesMap(updated, applyZoomOverride: true);
    await _refreshActiveSnapshot();
    if (mounted) {
      setState(() {
        _statusMessage =
            'Settings saved (theme: ${updated['theme']}, font: ${updated['editorFontSize']}pt, tab: ${updated['tabSize']})';
      });
    }
  }

  Future<void> _openLocalHistoryDialog([String? explicitPath]) async {
    final String targetPath =
        (explicitPath != null && explicitPath.isNotEmpty) ? explicitPath : _activeSnapshot.path;
    if (targetPath.isEmpty) return;
    final bool? restored = await showDialog<bool>(
      context: context,
      builder: (BuildContext ctx) => LocalHistoryDialog(
        client: widget.client,
        filePath: targetPath,
      ),
    );
    if (restored == true && mounted) {
      await _refreshActiveSnapshot();
      await _refreshGitGutterForActiveDoc();
      setState(() => _statusMessage = 'Restored Local History snapshot for $targetPath');
    }
  }

  Future<void> _openGoToLineDialog() async {
    final (int, int)? target = await showDialog<(int, int)>(
      context: context,
      builder: (BuildContext ctx) => GoToLineDialog(
        currentLine1: _activeSnapshot.activeLine + 1,
        totalLines: _activeSnapshot.totalLines < 1 ? 1 : _activeSnapshot.totalLines,
      ),
    );
    if (target == null || !mounted) return;
    _recordNavLocation();
    await _jumpToProblem(<String, dynamic>{
      'path': _activeSnapshot.path,
      'line': target.$1,
      'col': target.$2,
    });
  }

  List<FileSymbolEntry> _activeFileOutlineSymbols() {
    final List<String> lines = _activeSnapshot.lines
        .where((DisplayLineDto row) => row.wrapSegment == 0)
        .map((DisplayLineDto row) => row.text)
        .toList(growable: false);
    final int baseOffset =
        _activeSnapshot.lines.isNotEmpty ? _activeSnapshot.lines.first.lineNumber - 1 : 0;
    final List<FileSymbolEntry> raw = extractOutlineSymbols(lines);
    if (baseOffset <= 0) return raw;
    return raw
        .map(
          (FileSymbolEntry s) => FileSymbolEntry(
            name: s.name,
            kind: s.kind,
            line1: s.line1 + baseOffset,
            signature: s.signature,
          ),
        )
        .toList(growable: false);
  }

  Future<void> _openFileStructureDialog() async {
    final List<FileSymbolEntry> symbols = _activeFileOutlineSymbols();
    final String fileName = _activeSnapshot.path.split('/').last;
    final FileSymbolEntry? chosen = await showDialog<FileSymbolEntry>(
      context: context,
      builder: (BuildContext ctx) => FileStructureDialog(
        fileName: fileName,
        symbols: symbols,
      ),
    );
    if (chosen == null || !mounted) return;
    _recordNavLocation();
    await _jumpToProblem(<String, dynamic>{
      'path': _activeSnapshot.path,
      'line': chosen.line1,
      'col': 1,
    });
  }

  String _wordUnderPrimaryCaret() {
    if (_activeSnapshot.selections.isEmpty) return '';
    final SelectionViewDto sel = _activeSnapshot.selections.first;
    for (final DisplayLineDto row in _activeSnapshot.lines) {
      if (row.lineNumber - 1 != sel.headLine) continue;
      final int rel = (sel.headOffset - row.byteOffsetStart).clamp(0, row.text.length);
      int idx = rel == row.text.length && rel > 0 ? rel - 1 : rel;
      if (idx < 0 || idx >= row.text.length) return '';
      bool isW(int c) =>
          (c >= 0x30 && c <= 0x39) ||
          (c >= 0x41 && c <= 0x5A) ||
          (c >= 0x61 && c <= 0x7A) ||
          c == 0x5F;
      if (!isW(row.text.codeUnitAt(idx))) {
        if (idx > 0 && isW(row.text.codeUnitAt(idx - 1))) {
          idx--;
        } else {
          return '';
        }
      }
      int lo = idx;
      int hi = idx + 1;
      while (lo > 0 && isW(row.text.codeUnitAt(lo - 1))) {
        lo--;
      }
      while (hi < row.text.length && isW(row.text.codeUnitAt(hi))) {
        hi++;
      }
      return row.text.substring(lo, hi);
    }
    return '';
  }

  Future<void> _openRenameSymbolDialog() async {
    final int line0 = _activeSnapshot.activeLine;
    final int col0 =
        _activeSnapshot.selections.isNotEmpty ? _activeSnapshot.selections.first.headCol : 0;
    final dynamic res = await showDialog<dynamic>(
      context: context,
      builder: (BuildContext ctx) => RenameSymbolDialog(
        client: widget.client,
        docId: _activeSnapshot.docId,
        line: line0,
        col: col0,
        initialName: _wordUnderPrimaryCaret(),
      ),
    );
    if (res != null && mounted) {
      await _refreshActiveSnapshot();
      setState(() => _statusMessage = 'Renamed symbol across workspace (Ctrl+Z to undo)');
    }
  }

  Future<void> _ctrlClickJumpToDeclaration(String docId, int logicalLine, int col) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'navigate.goToDeclaration',
        <String, dynamic>{
          'docId': docId,
          'line': logicalLine,
          'col': col,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<dynamic> locs = raw['locations'] as List<dynamic>? ?? const <dynamic>[];
        if (locs.isNotEmpty && locs.first is Map<String, dynamic>) {
          final Map<String, dynamic> target = locs.first as Map<String, dynamic>;
          final String path = (target['path'] as String?) ?? '';
          final int targetLine = ((target['line'] as num?)?.toInt() ?? 0) + 1;
          final int targetCol = ((target['col'] as num?)?.toInt() ?? 0) + 1;
          if (path.isNotEmpty) {
            await _jumpToProblem(<String, dynamic>{
              'path': path,
              'line': targetLine,
              'col': targetCol,
            });
            return;
          }
        }
        setState(() => _statusMessage = 'Go to Declaration: $raw');
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Go to Declaration failed: $err');
      }
    }
  }

  Future<void> _showEditorContextMenu(Offset globalPos) async {
    final MachTokens tokens = MachTokens.of(context);
    final RenderBox? overlay = Overlay.of(context).context.findRenderObject() as RenderBox?;
    if (overlay == null) return;
    final String? action = await showMenu<String>(
      context: context,
      color: tokens.panelBg,
      position: RelativeRect.fromRect(
        Rect.fromLTWH(globalPos.dx, globalPos.dy, 1, 1),
        Offset.zero & overlay.size,
      ),
      items: <PopupMenuEntry<String>>[
        PopupMenuItem<String>(
          value: 'declaration',
          child: Text('Go to Declaration (Ctrl+B)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'findUsages',
          child: Text('Find Usages (Alt+F7)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'rename',
          child: Text('Rename Symbol… (Shift+F6)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'contextActions',
          child: Text('Quick Fixes & Intentions (Alt+Enter)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'format',
          child: Text('Format & Organize Imports (Ctrl+Alt+L)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        const PopupMenuDivider(height: 6),
        PopupMenuItem<String>(
          value: 'structure',
          child: Text('File Structure… (Ctrl+F12)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'gotoLine',
          child: Text('Go to Line… (Ctrl+G)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'localHistory',
          child: Text('Show Local History…', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        const PopupMenuDivider(height: 6),
        PopupMenuItem<String>(
          value: 'askAgent',
          child: Text('Ask AI Agent about This File… (Alt+2)', style: TextStyle(color: tokens.accent, fontSize: 12, fontWeight: FontWeight.w600)),
        ),
      ],
    );
    if (!mounted || action == null) return;
    switch (action) {
      case 'declaration':
        final int col =
            _activeSnapshot.selections.isNotEmpty ? _activeSnapshot.selections.first.headCol : 0;
        await _ctrlClickJumpToDeclaration(_activeSnapshot.docId, _activeSnapshot.activeLine, col);
      case 'findUsages':
        await _findUsagesAtCaret();
      case 'rename':
        await _openRenameSymbolDialog();
      case 'contextActions':
        await _openContextActionsDialog();
      case 'format':
        await widget.client.dispatchCommand(
          'editor.format',
          <String, dynamic>{'docId': _activeSnapshot.docId},
        );
        await _refreshActiveSnapshot();
      case 'structure':
        await _openFileStructureDialog();
      case 'gotoLine':
        await _openGoToLineDialog();
      case 'localHistory':
        await _openLocalHistoryDialog();
      case 'askAgent':
        _openAgentWithActiveFile();
    }
  }

  Future<void> _showTreeEntryContextMenu(Offset globalPos, Map<String, dynamic> entry) async {
    final MachTokens tokens = MachTokens.of(context);
    final RenderBox? overlay = Overlay.of(context).context.findRenderObject() as RenderBox?;
    if (overlay == null) return;
    final String name = (entry['name'] as String?) ?? '';
    final String relPath = (entry['relPath'] as String?) ?? '';
    final String fullPath = (entry['path'] as String?) ?? relPath;
    final bool isDir = (entry['isDir'] as bool?) ?? false;
    _projectTreeFocusNode.requestFocus();
    setState(() => _selectedTreePath = relPath);

    final String? action = await showMenu<String>(
      context: context,
      color: tokens.panelBg,
      position: RelativeRect.fromRect(
        Rect.fromLTWH(globalPos.dx, globalPos.dy, 1, 1),
        Offset.zero & overlay.size,
      ),
      items: <PopupMenuEntry<String>>[
        if (!isDir)
          PopupMenuItem<String>(
            value: 'open',
            child: Text('Open $name', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
          ),
        if (!isDir)
          PopupMenuItem<String>(
            value: 'openSide',
            child: Text('Open to the Side', style: TextStyle(color: tokens.accent, fontSize: 12)),
          ),
        if (!isDir && _isRunnableSidebarFile(name))
          PopupMenuItem<String>(
            value: 'run',
            child: Text('Run $name', style: TextStyle(color: tokens.runGreen, fontSize: 12)),
          ),
        PopupMenuItem<String>(
          value: 'newFile',
          child: Text('New File…', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'newDir',
          child: Text('New Folder…', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        const PopupMenuDivider(height: 6),
        PopupMenuItem<String>(
          value: 'copy',
          child: Text('Copy  (Ctrl+C)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'cut',
          child: Text('Cut  (Ctrl+X)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        if (_treeClipboardPath != null && _treeClipboardPath!.isNotEmpty)
          PopupMenuItem<String>(
            value: 'paste',
            child: Text(
              'Paste ${_baseRelName(_treeClipboardPath!)}  (Ctrl+V)',
              style: TextStyle(color: tokens.accent, fontSize: 12, fontWeight: FontWeight.w600),
            ),
          ),
        const PopupMenuDivider(height: 6),
        PopupMenuItem<String>(
          value: 'rename',
          child: Text('Rename…  (F2)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'delete',
          child: Text('Delete', style: TextStyle(color: tokens.errorRed, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'copyPath',
          child: Text('Copy Path', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        if (!isDir)
          PopupMenuItem<String>(
            value: 'history',
            child: Text('Show Local History…', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
          ),
      ],
    );
    if (!mounted || action == null) return;
    switch (action) {
      case 'open':
        await _openWorkspaceFile(fullPath);
      case 'openSide':
        await _openFileToSide(fullPath);
      case 'run':
        await _runProjectSidebarFile(fullPath, name);
      case 'newFile':
        await _promptCreateFile(isDir: false);
      case 'newDir':
        await _promptCreateFile(isDir: true);
      case 'copy':
        _copyTreeEntry(relPath, cut: false);
      case 'cut':
        _copyTreeEntry(relPath, cut: true);
      case 'paste':
        await _pasteIntoTreeTarget(targetRel: relPath);
      case 'rename':
        await _promptRenameSelectedTreeEntry();
      case 'delete':
        await _deleteSelectedTreeEntry();
      case 'copyPath':
        await Clipboard.setData(ClipboardData(text: fullPath));
        if (mounted) {
          setState(() => _statusMessage = 'Copied path: $fullPath');
        }
      case 'history':
        await _openLocalHistoryDialog(fullPath);
    }
  }

  Future<void> _invokeCommand(String commandId, [Map<String, dynamic>? params]) async {
    switch (commandId) {
      case 'workspace.createProject':
        await _openNewProjectDialog();
        return;
      case 'workspace.open':
        if (params == null) {
          await _openWorkspaceFolderDialog();
          return;
        }
        break;
      case 'run.listConfigurations':
        await _openEditRunConfigurationsDialog();
        return;
      case 'navigate.findInFiles':
        if (params == null) {
          await _openFindInFilesDialog(replaceMode: false);
          return;
        }
        break;
      case 'navigate.replaceInFiles':
        if (params == null) {
          await _openFindInFilesDialog(replaceMode: true);
          return;
        }
        break;
      case 'navigate.findUsages':
        if (params == null) {
          await _findUsagesAtCaret();
          return;
        }
        break;
      case 'navigate.back':
        if (params == null) {
          await _navigateBack();
          return;
        }
        break;
      case 'navigate.forward':
        if (params == null) {
          await _navigateForward();
          return;
        }
        break;
      case 'navigate.recentFiles':
        if (params == null) {
          await _openRecentFilesDialog();
          return;
        }
        break;
      case 'navigate.toggleBookmark':
        if (params == null) {
          await _toggleBookmarkOnActiveLine();
          return;
        }
        break;
      case 'navigate.listBookmarks':
        if (params == null) {
          await _openBookmarksDialog();
          return;
        }
        break;
      case 'debug.startJava':
        if (params == null) {
          await _startJavaDebugAndInspect();
          return;
        }
        break;
      case 'debug.eval':
        if (params == null) {
          setState(() => _bottomTab = 'debug');
          await _updateLayout(_layout.copyWith(showBottom: true));
          _debugEvalFocusNode.requestFocus();
          return;
        }
        break;
      case 'code.signatureHelp':
        if (params == null) {
          await _triggerSignatureHelp(const Offset(110, 44));
          return;
        }
        break;
      case 'prefs.set':
        if (params == null) {
          await _openSettingsDialog();
          return;
        }
        break;
      case 'vcs.localHistory':
        if (params == null) {
          await _openLocalHistoryDialog();
          return;
        }
        break;
      case 'vcs.status':
      case 'vcs.log':
      case 'vcs.branches':
      case 'vcs.checkout':
      case 'vcs.merge':
        if (params == null) {
          if (!_layout.showBottom) {
            await _updateLayout(_layout.copyWith(showBottom: true));
          }
          await _refreshGit();
          return;
        }
        break;
      case 'vcs.commit':
        if (params == null) {
          await _openCommitDialog();
          return;
        }
        break;
      case 'vcs.remotes':
        if (params == null) {
          await _openRemotesDialog();
          return;
        }
        break;
      case 'vcs.push':
        if (params == null) {
          await _openPushDialog();
          return;
        }
        break;
      case 'vcs.pull':
        if (params == null) {
          await _pullGitChanges();
          return;
        }
        break;
      case 'vcs.fetch':
        if (params == null) {
          await _fetchGitRemotes();
          return;
        }
        break;
      case 'vcs.threeWayMerge':
        if (params == null) {
          await _openThreeWayMergeDialog();
          return;
        }
        break;
      case 'refactor.rename':
        if (params == null) {
          await _openRenameSymbolDialog();
          return;
        }
        break;
      case 'window.toggleProjectDock':
        await _updateLayout(_layout.copyWith(showProject: !_layout.showProject));
        return;
      case 'window.toggleAgentView':
        _setAgentViewOpen(!_agentViewOpen);
        return;
      case 'window.toggleRunDock':
        await _updateLayout(_layout.copyWith(showBottom: !_layout.showBottom));
        return;
      case 'window.toggleProblemsDock':
        if (_layout.showBottom && _bottomTab == 'problems') {
          await _updateLayout(_layout.copyWith(showBottom: false));
          return;
        }
        if (!_layout.showBottom) {
          await _updateLayout(_layout.copyWith(showBottom: true));
        }
        await _refreshProblems();
        return;
      case 'window.toggleTerminalDock':
        if (_layout.showBottom && _bottomTab == 'terminal') {
          await _updateLayout(_layout.copyWith(showBottom: false));
          return;
        }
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
      case 'window.toggleAllToolWindows':
        final bool anyOpen =
            _layout.showProject || _layout.showBottom || _layout.showFlutterInspector;
        if (anyOpen) {
          _savedIslandsBeforeCollapseAll = (
            _layout.showProject,
            _layout.showBottom,
            _layout.showFlutterInspector,
          );
          await _updateLayout(
            _layout.copyWith(
              showProject: false,
              showBottom: false,
              showFlutterInspector: false,
            ),
          );
        } else {
          final (bool p, bool b, bool r) =
              _savedIslandsBeforeCollapseAll ?? (true, true, false);
          await _updateLayout(
            _layout.copyWith(
              showProject: p,
              showBottom: b,
              showFlutterInspector: r,
            ),
          );
        }
        return;
      case 'window.splitEditorVertical':
        await _toggleVerticalSplit();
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

  bool _handleGlobalDoubleShift(KeyEvent event) {
    final LogicalKeyboardKey key = event.logicalKey;
    final bool isShift =
        key == LogicalKeyboardKey.shiftLeft || key == LogicalKeyboardKey.shiftRight;
    if (event is KeyDownEvent) {
      if (!isShift) {
        _shiftPressedAlone = false;
        _lastSoloShiftTapAt = null;
        return false;
      }
      final HardwareKeyboard kb = HardwareKeyboard.instance;
      if (kb.isControlPressed || kb.isAltPressed || kb.isMetaPressed) {
        _shiftPressedAlone = false;
        _lastSoloShiftTapAt = null;
      } else {
        _shiftPressedAlone = true;
      }
      return false;
    }
    if (event is KeyUpEvent && isShift) {
      if (!_shiftPressedAlone) return false;
      _shiftPressedAlone = false;
      final DateTime now = DateTime.now();
      final DateTime? prev = _lastSoloShiftTapAt;
      if (prev != null && now.difference(prev) <= const Duration(milliseconds: 420)) {
        _lastSoloShiftTapAt = null;
        if (mounted && !_searchEverywhereOpen && !_showWelcomeScreen) {
          unawaited(_invokeCommand('navigate.searchEverywhere'));
        }
      } else {
        _lastSoloShiftTapAt = now;
      }
    }
    return false;
  }

  Future<void> _openSearchEverywhereDialog() async {
    if (_searchEverywhereOpen) return;
    _searchEverywhereOpen = true;
    final SearchChoice? chosen;
    try {
      chosen = await showDialog<SearchChoice>(
        context: context,
        builder: (_) => SearchEverywhereDialog(client: widget.client, root: _currentWorkspaceDir),
      );
    } finally {
      _searchEverywhereOpen = false;
    }
    if (!mounted) return;
    switch (chosen) {
      case final SearchAction act:
        await _invokeCommand(act.id);
      case final SearchLocation loc:
        // doc.open reads from disk. Reuse an existing buffer in either pane
        // so jumping to a search result never reloads its unsaved edits.
        final tab = _openTabs
            .followedBy(_secondaryTabs)
            .where((t) => t['path'] == loc.path)
            .firstOrNull;
        if (tab == null) {
          await _openWorkspaceFile(loc.path, targetPane: 0);
        } else if (_activeSnapshot.path != loc.path || _openTabs.isEmpty) {
          await _switchToTab(tab['docId'] as String);
        } else if (loc.kind != 'file') {
          _recordNavLocation();
        }
        if (!mounted || _openTabs.isEmpty || _activeSnapshot.path != loc.path) return;
        _focusedEditorPane = 0;
        if (loc.kind != 'file') {
          await _jumpToProblem({'path': loc.path, 'line': loc.line});
        }
      case null:
        return;
    }
  }

  Widget _wrapWithStartupSplash(MachTokens tokens, Widget child) {
    if (!_splashMounted) return child;
    return Stack(
      children: <Widget>[
        Positioned.fill(child: child),
        Positioned.fill(
          child: IgnorePointer(
            ignoring: !_splashVisible,
            child: AnimatedOpacity(
              opacity: _splashVisible ? 1.0 : 0.0,
              duration: const Duration(milliseconds: 260),
              curve: Curves.easeOut,
              child: Material(
                type: MaterialType.transparency,
                child: BackdropFilter(
                  filter: ui.ImageFilter.blur(sigmaX: 5.0, sigmaY: 5.0),
                  child: ColoredBox(
                    color: tokens.brandTileBg.withValues(alpha: 0.90),
                    child: Center(
                      child: Padding(
                        padding: const EdgeInsets.all(24),
                        child: IntrinsicWidth(
                          child: Column(
                            key: const Key('mach_startup_splash'),
                            mainAxisSize: MainAxisSize.min,
                            crossAxisAlignment: CrossAxisAlignment.stretch,
                            children: <Widget>[
                              const MachBrandBanner(
                                title: 'Mach',
                                version: kMachVersion,
                                subtitle: 'Native IDE for Go & Flutter',
                                logoSize: 64,
                                fontSize: 30,
                                padding: EdgeInsets.symmetric(horizontal: 34, vertical: 26),
                              ),
                              const SizedBox(height: 16),
                              ClipRRect(
                                borderRadius: BorderRadius.circular(2),
                                child: TweenAnimationBuilder<double>(
                                  tween: Tween<double>(begin: 0.12, end: 0.94),
                                  duration: const Duration(milliseconds: 500),
                                  curve: Curves.easeOutCubic,
                                  builder: (BuildContext _, double value, Widget? _) {
                                    return LinearProgressIndicator(
                                      value: value,
                                      minHeight: 2.5,
                                      backgroundColor: tokens.brandTileBorder,
                                      valueColor: AlwaysStoppedAnimation<Color>(tokens.brandTileAccent),
                                    );
                                  },
                                ),
                              ),
                              const SizedBox(height: 9),
                              Text(
                                'Starting Mach Engine…',
                                textAlign: TextAlign.center,
                                style: TextStyle(
                                  color: tokens.brandTileMuted,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 11,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    if (_showWelcomeScreen) {
      return _wrapWithStartupSplash(
        tokens,
        MachWelcomeScreen(
          recentProjects: _recentProjects,
          zoom: widget.zoom,
          hasOpenWorkspace: _currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty,
          onNewProject: _openNewProjectDialog,
          onOpenFolder: _openWorkspaceFolderDialog,
          onCloneRepository: _openCloneRepositoryDialog,
          onOpenProject: (String path) => _switchToWorkspace(path),
          onRemoveRecentProject: (String path) async {
            await widget.client.dispatchCommand(
              'workspace.recentProjects',
              <String, dynamic>{'action': 'remove', 'path': path},
            );
            await _refreshRecentProjects();
          },
          onSelectTheme: (String themeId) async {
            await widget.onSetTheme?.call(themeId);
            try {
              await widget.client.dispatchCommand(
                'prefs.set',
                <String, dynamic>{'theme': themeId},
              );
            } catch (_) {}
          },
          onAdjustZoom: _adjustZoom,
          onResetZoom: _resetZoom,
          onOpenSettings: _openSettingsDialog,
          onReturnToEditor: () => setState(() => _showWelcomeScreen = false),
        ),
      );
    }
    final bool inspectorDetached = _layout.isDetached('flutterInspector');
    final bool runDetached = _layout.isDetached('run');

    return _wrapWithStartupSplash(
      tokens,
      CallbackShortcuts(
      bindings: <ShortcutActivator, VoidCallback>{
        const SingleActivator(LogicalKeyboardKey.keyA, control: true, shift: true): () =>
            _invokeCommand('navigate.searchEverywhere'),
        const SingleActivator(LogicalKeyboardKey.keyN, control: true, shift: true):
            _openNewProjectDialog,
        const SingleActivator(LogicalKeyboardKey.keyO, control: true):
            _openWorkspaceFolderDialog,
        const SingleActivator(LogicalKeyboardKey.digit1, alt: true): () =>
            _invokeCommand('window.toggleProjectDock'),
        const SingleActivator(LogicalKeyboardKey.digit2, alt: true): () =>
            _invokeCommand('window.toggleAgentView'),
        const SingleActivator(LogicalKeyboardKey.keyG, control: true, shift: true): () =>
            _invokeCommand('window.toggleAgentView'),
        const SingleActivator(LogicalKeyboardKey.digit4, alt: true): () =>
            _invokeCommand('window.toggleRunDock'),
        const SingleActivator(LogicalKeyboardKey.digit6, alt: true): () =>
            _invokeCommand('window.toggleProblemsDock'),
        const SingleActivator(LogicalKeyboardKey.f12, alt: true): () =>
            _invokeCommand('window.toggleTerminalDock'),
        const SingleActivator(LogicalKeyboardKey.f12, control: true, shift: true): () =>
            _invokeCommand('window.toggleAllToolWindows'),
        const SingleActivator(LogicalKeyboardKey.backslash, control: true, shift: true): () =>
            _invokeCommand('window.splitEditorVertical'),
        const SingleActivator(LogicalKeyboardKey.keyK, control: true, alt: true): () =>
            _invokeCommand('window.openKeymap'),
        const SingleActivator(LogicalKeyboardKey.keyS, control: true, alt: true):
            _openSettingsDialog,
        const SingleActivator(LogicalKeyboardKey.keyO, control: true, alt: true):
            _organizeActiveImports,
        if (_keymapProfile?.preset != 'eclipse')
          const SingleActivator(LogicalKeyboardKey.keyF, control: true, shift: true):
              _openFindInFilesDialog,
        const SingleActivator(LogicalKeyboardKey.keyR, control: true, shift: true): () =>
            _openFindInFilesDialog(replaceMode: true),
        const SingleActivator(LogicalKeyboardKey.f7, alt: true): () =>
            unawaited(_findUsagesAtCaret()),
        if (_keymapProfile?.preset == 'eclipse') ...<ShortcutActivator, VoidCallback>{
          const SingleActivator(LogicalKeyboardKey.digit3, control: true): () =>
              _invokeCommand('navigate.searchEverywhere'),
          const SingleActivator(LogicalKeyboardKey.keyL, control: true, shift: true): () =>
              _invokeCommand('window.openKeymap'),
          const SingleActivator(LogicalKeyboardKey.keyW, control: true): () =>
              _closeTab(_activeSnapshot.docId),
        },
        if (_keymapProfile?.preset == 'vscode') ...<ShortcutActivator, VoidCallback>{
          const SingleActivator(LogicalKeyboardKey.keyP, control: true, shift: true): () =>
              _invokeCommand('navigate.searchEverywhere'),
          const SingleActivator(LogicalKeyboardKey.comma, control: true):
              _openSettingsDialog,
          const SingleActivator(LogicalKeyboardKey.keyW, control: true): () =>
              _closeTab(_activeSnapshot.docId),
        },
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
        const SingleActivator(LogicalKeyboardKey.keyF, control: true): () =>
            _openFindBar(replace: false),
        const SingleActivator(LogicalKeyboardKey.keyH, control: true): () =>
            _openFindBar(replace: true),
        const SingleActivator(LogicalKeyboardKey.f4, control: true): () =>
            _closeTab(_activeSnapshot.docId),
        const SingleActivator(LogicalKeyboardKey.keyT, control: true, shift: true):
            _reopenClosedTab,
        const SingleActivator(LogicalKeyboardKey.keyG, control: true): _openGoToLineDialog,
        const SingleActivator(LogicalKeyboardKey.keyE, control: true): _openRecentFilesDialog,
        const SingleActivator(LogicalKeyboardKey.f11): () =>
            unawaited(_toggleBookmarkOnActiveLine()),
        const SingleActivator(LogicalKeyboardKey.f11, shift: true): _openBookmarksDialog,
        const SingleActivator(LogicalKeyboardKey.f12, control: true): _openFileStructureDialog,
        const SingleActivator(LogicalKeyboardKey.arrowLeft, alt: true): _navigateBack,
        const SingleActivator(LogicalKeyboardKey.arrowRight, alt: true): _navigateForward,
        const SingleActivator(LogicalKeyboardKey.arrowLeft, control: true, alt: true): _navigateBack,
        const SingleActivator(LogicalKeyboardKey.arrowRight, control: true, alt: true): _navigateForward,
        const SingleActivator(LogicalKeyboardKey.f9): () {
          if (_debugAttached) unawaited(_stepDebugger('continue'));
        },
        const SingleActivator(LogicalKeyboardKey.f8): () {
          if (_debugAttached) unawaited(_stepDebugger('next'));
        },
        const SingleActivator(LogicalKeyboardKey.f7): () {
          if (_debugAttached) unawaited(_stepDebugger('stepIn'));
        },
        const SingleActivator(LogicalKeyboardKey.f8, shift: true): () {
          if (_debugAttached) unawaited(_stepDebugger('stepOut'));
        },
        const SingleActivator(LogicalKeyboardKey.f8, alt: true): () {
          setState(() => _bottomTab = 'debug');
          unawaited(_updateLayout(_layout.copyWith(showBottom: true)));
          _debugEvalFocusNode.requestFocus();
        },
        const SingleActivator(LogicalKeyboardKey.f6, shift: true): _openRenameSymbolDialog,
        const SingleActivator(LogicalKeyboardKey.tab, control: true): _cycleNextTab,
        const SingleActivator(LogicalKeyboardKey.space, control: true): () =>
            _triggerCompletion(const Offset(110, 44)),
        const SingleActivator(LogicalKeyboardKey.keyQ, control: true): () =>
            _triggerHover(const Offset(110, 44)),
        const SingleActivator(LogicalKeyboardKey.keyP, control: true): () =>
            _triggerSignatureHelp(const Offset(110, 44)),
        const SingleActivator(LogicalKeyboardKey.f1): () =>
            _triggerHover(const Offset(110, 44)),
      },
      child: FocusScope(
        autofocus: true,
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
                        final bool showCollapsedBottom = !showBottom && !runDetached;
                        const double leftStripeWidth = 40.0;
                        const double rightStripeWidth = 38.0;
                        final double splittersW = (showLeft ? 8.0 : 0.0) + (showRight ? 8.0 : 0.0);
                        final double minCenterW =
                            bodyConstraints.maxWidth >= 420.0 ? 300.0 : (bodyConstraints.maxWidth * 0.55);
                        final double sideBudget =
                            (bodyConstraints.maxWidth - leftStripeWidth - rightStripeWidth - splittersW - minCenterW)
                                .clamp(0.0, double.infinity);

                        double effectiveLeftW = showLeft ? _layout.leftWidth : 0.0;
                        double effectiveRightW = showRight ? _layout.rightWidth : 0.0;
                        final double desiredSide = effectiveLeftW + effectiveRightW;
                        if (desiredSide > sideBudget && desiredSide > 0) {
                          final double scale = sideBudget / desiredSide;
                          effectiveLeftW *= scale;
                          effectiveRightW *= scale;
                        }
                        // The bottom dock may grow until the editor above it
                        // keeps a minimum usable height (tabs + a few lines).
                        const double minEditorH = 140.0;
                        const double bottomSplitterH = 6.0;
                        final double maxBottomH =
                            (bodyConstraints.maxHeight - minEditorH - bottomSplitterH).clamp(104.0, 4000.0);
                        final double effectiveBottomH =
                            showBottom ? _layout.bottomHeight.clamp(104.0, maxBottomH) : 0.0;

                        return Row(
                          children: <Widget>[
                            _buildLeftStripe(tokens),
                            Expanded(
                              child: Column(
                                children: <Widget>[
                                  Expanded(
                                    child: Row(
                                      children: <Widget>[
                                        if (showLeft && effectiveLeftW >= 140.0) ...<Widget>[
                                          _buildProjectToolWindow(tokens, width: effectiveLeftW),
                                          DockSplitter(
                                            axis: Axis.vertical,
                                            onDelta: (double dx) => _updateLayout(
                                              _layout.copyWith(leftWidth: _layout.leftWidth + dx),
                                              persist: false,
                                            ),
                                            onDragEnd: () {
                                              if (_layout.leftWidth < 115.0) {
                                                _updateLayout(
                                                  _layout.copyWith(showProject: false, leftWidth: 265.0),
                                                );
                                              } else {
                                                _updateLayout(_layout);
                                              }
                                            },
                                          ),
                                        ],
                                        Expanded(
                                          child: Container(
                                            margin: EdgeInsets.fromLTRB(
                                              showLeft && effectiveLeftW >= 140.0 ? 0 : 6,
                                              6,
                                              showRight && effectiveRightW >= 140.0 ? 0 : 6,
                                              showBottom ? 0 : 6,
                                            ),
                                            decoration: BoxDecoration(
                                              color: tokens.canvasBg,
                                              borderRadius: BorderRadius.circular(tokens.cornerRadius),
                                              border: Border.all(color: tokens.borderSubtle),
                                            ),
                                            clipBehavior: Clip.antiAlias,
                                            child: _buildCenterIsland(
                                              tokens,
                                              Column(
                                                children: <Widget>[
                                                  if (_openTabs.isNotEmpty) _buildEditorTabs(tokens),
                                                  if (_openTabs.isNotEmpty && _showFindBar)
                                                    FindReplaceBar(
                                                      findController: _findController,
                                                      replaceController: _replaceController,
                                                      findFocusNode: _findFocusNode,
                                                      showReplace: _showReplaceRow,
                                                      caseSensitive: _findCaseSensitive,
                                                      wholeWord: _findWholeWord,
                                                      useRegex: _findRegex,
                                                      matchCount: _findMatches.length,
                                                      activeMatchIndex: _activeFindMatchIndex,
                                                      errorText: _findError,
                                                      onQueryChanged: (_) => _runFindInDoc(),
                                                      onToggleReplace: () => setState(() => _showReplaceRow = !_showReplaceRow),
                                                      onToggleCase: () {
                                                        setState(() => _findCaseSensitive = !_findCaseSensitive);
                                                        _runFindInDoc();
                                                      },
                                                      onToggleWholeWord: () {
                                                        setState(() => _findWholeWord = !_findWholeWord);
                                                        _runFindInDoc();
                                                      },
                                                      onToggleRegex: () {
                                                        setState(() => _findRegex = !_findRegex);
                                                        _runFindInDoc();
                                                      },
                                                      onNextMatch: () => _jumpToFindMatch(_activeFindMatchIndex + 1),
                                                      onPrevMatch: () => _jumpToFindMatch(_activeFindMatchIndex - 1),
                                                      onReplaceOne: () => _replaceInDoc(replaceAll: false),
                                                      onReplaceAll: () => _replaceInDoc(replaceAll: true),
                                                      onClose: _closeFindBar,
                                                    ),
                                                  if (_buildDiskConflictBanner(tokens) case final Widget conflictBanner)
                                                    conflictBanner,
                                                  Expanded(
                                                    child: _buildEditorArea(tokens),
                                                  ),
                                                  ValueListenableBuilder<EditorDisplaySnapshotDto>(
                                                    valueListenable: _snapshotNotifier,
                                                    builder: (_, _, _) => _buildBreadcrumbBar(tokens),
                                                  ),
                                                ],
                                              ),
                                            ),
                                          ),
                                        ),
                                        if (showRight && effectiveRightW >= 140.0) ...<Widget>[
                                          DockSplitter(
                                            axis: Axis.vertical,
                                            onDelta: (double dx) => _updateLayout(
                                              _layout.copyWith(rightWidth: _layout.rightWidth - dx),
                                              persist: false,
                                            ),
                                            onDragEnd: () {
                                              if (_layout.rightWidth < 115.0) {
                                                _updateLayout(
                                                  _layout.copyWith(
                                                    showFlutterInspector: false,
                                                    rightWidth: 260.0,
                                                  ),
                                                );
                                              } else {
                                                _updateLayout(_layout);
                                              }
                                            },
                                          ),
                                          ValueListenableBuilder<EditorDisplaySnapshotDto>(
                                            valueListenable: _snapshotNotifier,
                                            builder: (BuildContext _, EditorDisplaySnapshotDto _, Widget? _) =>
                                                _buildRightInspectorDock(tokens, width: effectiveRightW),
                                          ),
                                        ],
                                      ],
                                    ),
                                  ),
                                  if (showBottom) ...<Widget>[
                                    DockSplitter(
                                      axis: Axis.horizontal,
                                      onDelta: (double dy) => _updateLayout(
                                        // Clamp to the rendered max so dragging back down
                                        // responds immediately instead of first unwinding
                                        // overshoot accumulated past the cap.
                                        _layout.copyWith(
                                          bottomHeight: (_layout.bottomHeight - dy).clamp(80.0, maxBottomH),
                                        ),
                                        persist: false,
                                      ),
                                      onDragEnd: () {
                                        if (_layout.bottomHeight < 72.0) {
                                          _updateLayout(
                                            _layout.copyWith(showBottom: false, bottomHeight: 230.0),
                                          );
                                        } else {
                                          _updateLayout(_layout);
                                        }
                                      },
                                    ),
                                    _buildBottomRunDock(tokens, height: effectiveBottomH),
                                  ] else if (showCollapsedBottom)
                                    _buildCollapsedBottomBar(tokens),
                                ],
                              ),
                            ),
                            _buildRightStripe(tokens, inspectorDetached: inspectorDetached),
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
                  title: rightDockFullTitle(_effectiveRightDockTab()),
                  initialOffset: const Offset(960, 72),
                  width: _layout.rightWidth,
                  height: 300,
                  onRedock: () => _toggleDetachPanel('flutterInspector'),
                  child: _buildRightInspectorDock(
                    tokens,
                    width: _layout.rightWidth - 16,
                  ),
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
    ),
    );
  }

  Future<void> _triggerCompletion(Offset anchor, {bool auto = false}) async {
    final int reqSeq = ++_completionRequestSeq;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'code.complete',
        <String, dynamic>{'docId': _activeSnapshot.docId, 'limit': 20},
      );
      if (!mounted || reqSeq != _completionRequestSeq) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> items = (raw['items'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
        if (auto && items.isEmpty) {
          if (_completionOpen) {
            setState(() => _completionOpen = false);
          }
          return;
        }
        setState(() {
          _hoverOpen = false;
          _completionOpen = true;
          _completionItems = items;
          _completionSelectedIndex = 0;
          _completionSource = (raw['source'] as String?) ?? 'stub-index';
          _completionPrefix = (raw['prefix'] as String?) ?? '';
          _completionLspAttached = (raw['lspAttached'] as bool?) ?? false;
          _completionReplaceStart = (raw['replaceStartOffset'] as num?)?.toInt() ?? 0;
          _completionReplaceEnd = (raw['replaceEndOffset'] as num?)?.toInt() ?? _completionReplaceStart;
          _completionAnchor = anchor;
        });
      }
    } catch (err) {
      if (mounted && !auto) {
        setState(() => _statusMessage = 'code.complete failed: $err');
      }
    }
  }

  void _moveCompletionSelection(int delta) {
    if (!_completionOpen || _completionItems.isEmpty) return;
    setState(() {
      _completionSelectedIndex =
          (_completionSelectedIndex + delta + _completionItems.length) % _completionItems.length;
    });
  }

  Future<void> _acceptCompletion([int? explicitIndex]) async {
    if (!_completionOpen || _completionItems.isEmpty) return;
    final int idx = (explicitIndex ?? _completionSelectedIndex).clamp(0, _completionItems.length - 1);
    final Map<String, dynamic> item = _completionItems[idx];
    final String insertText =
        (item['insertText'] as String?) ?? (item['label'] as String?) ?? '';
    setState(() => _completionOpen = false);
    if (insertText.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'editor.setSelections',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'selections': <Map<String, int>>[
            <String, int>{
              'anchorOffset': _completionReplaceStart,
              'headOffset': _completionReplaceEnd,
            },
          ],
        },
      );
      await widget.client.dispatchCommand(
        'editor.typeText',
        <String, dynamic>{'docId': _activeSnapshot.docId, 'text': insertText},
      );
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Accept completion failed: $err');
      }
    }
  }

  Future<void> _triggerHover(Offset anchor) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'code.hover',
        <String, dynamic>{'docId': _activeSnapshot.docId},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> diags =
            (raw['diagnostics'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        setState(() {
          _completionOpen = false;
          _hoverOpen = true;
          _hoverSymbol = (raw['symbol'] as String?) ?? '';
          _hoverSignature = (raw['signature'] as String?) ?? '';
          _hoverDoc = (raw['documentation'] as String?) ?? '';
          _hoverSource = (raw['source'] as String?) ?? 'stub-index';
          _hoverLspAttached = (raw['lspAttached'] as bool?) ?? false;
          _hoverDiagnostics = diags;
          _hoverAnchor = anchor;
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'code.hover failed: $err');
      }
    }
  }

  Future<void> _triggerSignatureHelp(Offset anchor) async {
    final EditorDisplaySnapshotDto focusedSnap =
        (_layout.editorSplitMode == 'vertical' &&
                _focusedEditorPane == 1 &&
                _secondarySnapshotNotifier.value != null)
            ? _secondarySnapshotNotifier.value!
            : _activeSnapshot;
    if (focusedSnap.docId.isEmpty) return;
    final int col = focusedSnap.selections.isNotEmpty
        ? focusedSnap.selections.first.headCol
        : 0;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'code.signatureHelp',
        <String, dynamic>{
          'docId': focusedSnap.docId,
          'line': focusedSnap.activeLine,
          'col': col,
        },
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final List<Map<String, dynamic>> sigs =
          (raw['signatures'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
      if (sigs.isEmpty) {
        if (_sigHelpOpen) setState(() => _sigHelpOpen = false);
        return;
      }
      setState(() {
        _sigHelpOpen = true;
        _sigHelpSignatures = sigs;
        _sigHelpActiveSignature = (raw['activeSignature'] as num?)?.toInt() ?? 0;
        _sigHelpActiveParameter = (raw['activeParameter'] as num?)?.toInt() ?? 0;
        _sigHelpSource = (raw['source'] as String?) ?? 'stub-index';
        _sigHelpLspAttached = (raw['lspAttached'] as bool?) ?? false;
        _sigHelpAnchor = anchor;
      });
    } catch (_) {}
  }

  void _dismissEditorOverlays() {
    if (_completionOpen || _hoverOpen || _gitHunkPopoverOpen || _sigHelpOpen) {
      setState(() {
        _completionOpen = false;
        _hoverOpen = false;
        _gitHunkPopoverOpen = false;
        _sigHelpOpen = false;
      });
    }
  }

  Future<void> _editBreakpointCondition(int line, String existingCondition) async {
    final String? cond = await showDialog<String>(
      context: context,
      builder: (BuildContext ctx) => _NamePromptDialog(
        title: 'Breakpoint Condition (line $line)',
        confirmLabel: 'Save Breakpoint',
        fieldKey: const Key('mach_bp_condition_input'),
        initialText: existingCondition,
        hintText: 'e.g. count > 10 (leave empty for unconditional)',
      ),
    );
    if (cond == null || !mounted) return;
    try {
      await widget.client.dispatchCommand(
        'debug.setBreakpoint',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'line': line,
          'condition': cond,
        },
      );
      await _refreshActiveSnapshot();
      if (mounted) {
        setState(() {
          _statusMessage = cond.isEmpty
              ? 'Updated breakpoint at line $line'
              : 'Conditional breakpoint at line $line: $cond';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'debug.setBreakpoint failed: $err');
      }
    }
  }

  Future<void> _jumpToProblem(Map<String, dynamic> problem) async {
    final String path = (problem['path'] as String?) ?? '';
    final int line1 = ((problem['line'] as num?)?.toInt() ?? 1).clamp(1, 1000000);
    final int col1 = ((problem['col'] as num?)?.toInt() ?? 1).clamp(1, 1000000);
    if (path.isNotEmpty && path != _activeSnapshot.path) {
      await _openWorkspaceFile(path);
    }
    try {
      final dynamic snapRaw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{
          'docId': _activeSnapshot.docId,
          'startLine': (line1 - 5).clamp(0, 1000000),
          'maxLines': 120,
        },
      );
      if (snapRaw is Map<String, dynamic> && mounted) {
        final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto.fromJson(snapRaw);
        int targetOffset = 0;
        for (final DisplayLineDto row in snap.lines) {
          if (row.lineNumber == line1 && row.wrapSegment == 0) {
            targetOffset = row.byteOffsetStart + (col1 - 1).clamp(0, row.text.length);
            break;
          }
        }
        await widget.client.dispatchCommand(
          'editor.setSelections',
          <String, dynamic>{
            'docId': snap.docId,
            'selections': <Map<String, int>>[
              <String, int>{'anchorOffset': targetOffset, 'headOffset': targetOffset},
            ],
          },
        );
        final dynamic focusedRaw = await widget.client.dispatchCommand(
          'editor.displaySnapshot',
          <String, dynamic>{
            'docId': snap.docId,
            'startLine': (line1 - 5).clamp(0, 1000000),
            'maxLines': 120,
          },
        );
        if (focusedRaw is Map<String, dynamic> && mounted) {
          setState(() {
            _activeSnapshot = EditorDisplaySnapshotDto.fromJson(focusedRaw);
            _statusMessage = 'Jumped to ${path.isEmpty ? snap.path : path}:$line1:$col1';
          });
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Jump to problem failed: $err');
      }
    }
  }

  Widget _buildEmptyEditorCanvas(MachTokens tokens) {
    Widget action(IconData icon, String label, String keys, VoidCallback onTap) {
      return InkWell(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
          child: Row(
            children: [
              Icon(icon, size: 17, color: tokens.textSecondary),
              const SizedBox(width: 12),
              Expanded(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: tokens.textPrimary, fontSize: _uiFontSize - 1),
                ),
              ),
              if (keys.isNotEmpty) ShortcutHint(keys),
            ],
          ),
        ),
      );
    }

    return Material(
      key: const Key('mach_empty_editor_brand'),
      color: tokens.canvasBg,
      child: Center(
        child: SingleChildScrollView(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 16),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 336),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const MachBrandLockup(logoSize: 44, fontSize: 25),
                const SizedBox(height: 16),
                if (_closedTabPaths.isNotEmpty)
                  action(Icons.restore, 'Reopen Closed Tab', 'Ctrl+Shift+T', _reopenClosedTab),
                action(
                  Icons.search,
                  'Search Everywhere',
                  'Double Shift',
                  () => _invokeCommand('navigate.searchEverywhere'),
                ),
                action(Icons.history, 'Recent Files', 'Ctrl+E', _openRecentFilesDialog),
                action(
                  Icons.manage_search,
                  'Find in Files',
                  _keymapProfile?.preset == 'eclipse' ? '' : 'Ctrl+Shift+F',
                  _openFindInFilesDialog,
                ),
                Divider(height: 14, color: tokens.borderSubtle),
                action(Icons.folder_open_outlined, 'Open Folder', 'Ctrl+O', _openWorkspaceFolderDialog),
                action(Icons.add_box_outlined, 'New Project', 'Ctrl+Shift+N', _openNewProjectDialog),
                action(Icons.settings_outlined, 'Settings', 'Ctrl+Alt+S', _openSettingsDialog),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildSecondaryTabStrip(MachTokens tokens) {
    final EditorDisplaySnapshotDto? secSnap = _secondarySnapshotNotifier.value;
    final String activeSecId = secSnap?.docId ?? '';
    return Container(
      key: const Key('mach_secondary_tab_strip'),
      height: 30,
      padding: const EdgeInsets.symmetric(horizontal: 6),
      decoration: BoxDecoration(
        color: tokens.headerBg,
        border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
      ),
      child: Row(
        children: <Widget>[
          Expanded(
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: _secondaryTabs.length,
              separatorBuilder: (_, _) => const SizedBox(width: 4),
              itemBuilder: (BuildContext ctx, int idx) {
                final Map<String, dynamic> tab = _secondaryTabs[idx];
                final String docId = (tab['docId'] as String?) ?? '';
                final String path = (tab['path'] as String?) ?? docId;
                final bool active = docId == activeSecId;
                final bool dirty =
                    active ? (secSnap?.dirty ?? false) : ((tab['dirty'] as bool?) ?? false);
                final String label = (tab['label'] as String?) ?? path.split('/').last;
                final String displayLabel = dirty ? '$label ●' : label;
                return Center(
                  child: InkWell(
                    key: Key('mach_secondary_tab_$docId'),
                    onTap: () => unawaited(_switchSecondaryTab(docId)),
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                    child: Container(
                      padding: const EdgeInsets.fromLTRB(8, 3, 4, 3),
                      decoration: BoxDecoration(
                        color: active ? tokens.panelBg : tokens.headerBg,
                        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                        border: Border.all(
                          color: active && _focusedEditorPane == 1
                              ? tokens.accent
                              : tokens.borderSubtle,
                        ),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: <Widget>[
                          ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 180),
                            child: Text(
                              displayLabel,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                color: active ? tokens.textPrimary : tokens.textSecondary,
                                fontSize: 11,
                                fontWeight: active ? FontWeight.w600 : FontWeight.w400,
                              ),
                            ),
                          ),
                          const SizedBox(width: 4),
                          InkWell(
                            key: Key('mach_close_secondary_tab_$docId'),
                            onTap: () => unawaited(_closeSecondaryTab(docId)),
                            borderRadius: BorderRadius.circular(3),
                            child: Padding(
                              padding: const EdgeInsets.all(2),
                              child: Icon(Icons.close, size: 11, color: tokens.textSecondary),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                );
              },
            ),
          ),
          Tooltip(
            message: 'Close Split Pane',
            child: InkWell(
              key: const Key('mach_close_split_pane_btn'),
              onTap: () => unawaited(_toggleVerticalSplit()),
              borderRadius: BorderRadius.circular(4),
              child: Padding(
                padding: const EdgeInsets.all(4),
                child: Icon(Icons.close_fullscreen, size: 13, color: tokens.textSecondary),
              ),
            ),
          ),
        ],
      ),
    );
  }

  void _setAgentViewOpen(bool open) {
    setState(() {
      _agentViewOpen = open;
      if (open) _agentViewMounted = true;
      _statusMessage = open ? 'Agent Workspace (Alt+2 to return to Code)' : 'Code Editor';
    });
  }

  void _openAgentWithActiveFile() {
    final String path = _activeSnapshot.path;
    final Map<String, dynamic>? att = path.isNotEmpty
        ? <String, dynamic>{
            'path': path,
            if (_activeSnapshot.activeLine > 0) 'startLine': _activeSnapshot.activeLine,
          }
        : null;
    if (_agentViewMounted && _agentWorkspaceKey.currentState != null) {
      setState(() => _agentViewOpen = true);
      if (att != null) {
        _agentWorkspaceKey.currentState!.attachContextAndFocus(att);
      }
      return;
    }
    setState(() {
      _pendingAgentAttachment = att;
      _pendingAgentPrompt = null;
      _agentViewMounted = true;
      _agentViewOpen = true;
    });
  }

  Future<void> _openFileFromAgent(String path, {int? line}) async {
    final String clean = path.trim();
    if (clean.isEmpty) return;
    setState(() => _agentViewOpen = false);
    await _openWorkspaceFile(clean);
    if (line != null && line > 0 && mounted) {
      await _jumpToProblem(<String, dynamic>{
        'path': clean,
        'line': line,
        'col': 1,
      });
    }
  }

  List<String> _workspaceRelativeFiles() {
    final List<String> files = <String>[];
    for (final Map<String, dynamic> entry in _treeEntries) {
      if (entry['isDir'] == true) continue;
      final String rel = (entry['relPath'] as String?) ?? (entry['path'] as String?) ?? '';
      if (rel.isNotEmpty) files.add(rel);
    }
    return files;
  }

  Widget _buildCenterIsland(MachTokens tokens, Widget codeIsland) {
    if (!_agentViewMounted) {
      return codeIsland;
    }
    return IndexedStack(
      index: _agentViewOpen ? 1 : 0,
      children: <Widget>[
        ExcludeFocus(
          excluding: _agentViewOpen,
          child: codeIsland,
        ),
        ExcludeFocus(
          excluding: !_agentViewOpen,
          child: MachAgentWorkspacePane(
            key: _agentWorkspaceKey,
            client: widget.client,
            workspaceDir: _currentWorkspaceDir,
            activeFilePath: _activeSnapshot.path,
            workspaceFiles: _workspaceRelativeFiles(),
            uiFontSize: _uiFontSize,
            initialAttachment: _pendingAgentAttachment,
            initialPrompt: _pendingAgentPrompt,
            onSwitchToCode: () => _setAgentViewOpen(false),
            onOpenFileInCode: _openFileFromAgent,
            onRunningChanged: (bool running) {
              if (mounted && _agentRunning != running) {
                setState(() => _agentRunning = running);
              }
            },
            onTurnCompleted: () {
              unawaited(_pollWorkspaceChanges());
            },
          ),
        ),
      ],
    );
  }

  Widget _buildLeftRailModeSwitcher(MachTokens tokens) {
    final BorderRadius outerRadius = BorderRadius.circular(tokens.cornerRadius * 0.65);
    final BorderRadius innerRadius = BorderRadius.circular(tokens.cornerRadius * 0.45);

    Widget segment({
      required Key key,
      required bool active,
      required IconData icon,
      required String tooltip,
      required VoidCallback onTap,
      bool showLiveDot = false,
    }) {
      return Tooltip(
        message: tooltip,
        child: InkWell(
          key: key,
          onTap: onTap,
          borderRadius: innerRadius,
          child: Stack(
            alignment: Alignment.center,
            children: <Widget>[
              Container(
                width: 26,
                height: 26,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: active ? tokens.selectionBg : Colors.transparent,
                  borderRadius: innerRadius,
                  border: active ? Border.all(color: tokens.accent) : null,
                ),
                child: Icon(
                  icon,
                  size: 16,
                  color: active ? tokens.accent : tokens.textSecondary,
                ),
              ),
              if (showLiveDot)
                Positioned(
                  right: 3,
                  top: 3,
                  child: Container(
                    width: 6,
                    height: 6,
                    decoration: BoxDecoration(
                      color: tokens.runGreen,
                      shape: BoxShape.circle,
                    ),
                  ),
                ),
            ],
          ),
        ),
      );
    }

    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Container(
        key: const Key('mach_code_agent_mode_switcher'),
        width: 32,
        padding: const EdgeInsets.all(2),
        decoration: BoxDecoration(
          color: tokens.panelBg,
          borderRadius: outerRadius,
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            segment(
              key: const Key('mach_mode_code_btn'),
              active: !_agentViewOpen,
              icon: Icons.code,
              tooltip: 'Code Viewer (Alt+2)',
              onTap: () => _setAgentViewOpen(false),
            ),
            const SizedBox(height: 2),
            segment(
              key: const Key('mach_mode_agent_btn'),
              active: _agentViewOpen,
              icon: Icons.auto_awesome,
              tooltip: 'AI Agent Workspace (Alt+2)',
              showLiveDot: _agentRunning,
              onTap: () => _setAgentViewOpen(true),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildEditorArea(MachTokens tokens) {
    if (_openTabs.isEmpty) {
      return _buildEmptyEditorCanvas(tokens);
    }
    final bool isSplit = _layout.editorSplitMode == 'vertical';

    Widget buildEditorCanvas({
      required String paneKey,
      required int paneIndex,
      required EditorDisplaySnapshotDto snap,
      required ValueChanged<EditorDisplaySnapshotDto> onSnapUpdated,
    }) {
      final bool paneFocused = !isSplit || _focusedEditorPane == paneIndex;
      return Listener(
        onPointerDown: (_) {
          if (isSplit && _focusedEditorPane != paneIndex && mounted) {
            setState(() => _focusedEditorPane = paneIndex);
          }
        },
        child: Padding(
          padding: isSplit ? const EdgeInsets.symmetric(horizontal: 3) : EdgeInsets.zero,
          child: Container(
            decoration: isSplit
                ? BoxDecoration(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                    border: Border.all(
                      color: paneFocused ? tokens.accent : tokens.borderSubtle,
                      width: 1,
                    ),
                  )
                : null,
            child: ClipRRect(
              borderRadius: isSplit
                  ? BorderRadius.circular(tokens.cornerRadius / 1.5)
                  : BorderRadius.zero,
              child: InteractiveCodeEditor(
                key: ValueKey<String>(paneKey),
                client: widget.client,
                snapshot: snap,
                onSnapshotUpdated: onSnapUpdated,
                onStatusMessage: (String msg) {
                  setState(() => _statusMessage = msg);
                },
                onRunGutterTarget: _runGutterTarget,
                onContextActions: _openContextActionsDialog,
                onZoomDelta: _adjustZoom,
                onZoomReset: _resetZoom,
                onTriggerCompletion: _triggerCompletion,
                onAutoCompletionRefresh: (Offset anchor) => _triggerCompletion(anchor, auto: true),
                onTriggerHover: _triggerHover,
                onTriggerSignatureHelp: _triggerSignatureHelp,
                onDismissSignatureHelp: () {
                  if (_sigHelpOpen) setState(() => _sigHelpOpen = false);
                },
                onEditBreakpointCondition: _editBreakpointCondition,
                onBufferEdited: _scheduleIdleAutoSave,
                onRenameSymbol: _openRenameSymbolDialog,
                onGoToLine: _openGoToLineDialog,
                onFileStructure: _openFileStructureDialog,
                onContextMenu: _showEditorContextMenu,
                onCtrlClickSymbol: (int logicalLine, int col) =>
                    unawaited(_ctrlClickJumpToDeclaration(snap.docId, logicalLine, col)),
                onClickGitGutter: (int lineNumber, Offset localAnchor) =>
                    unawaited(_openGitHunkPopover(snap.docId, snap.path, lineNumber, localAnchor)),
                onNavigateBack: () => unawaited(_navigateBack()),
                onNavigateForward: () => unawaited(_navigateForward()),
                completionOpen: _completionOpen && paneIndex == _focusedEditorPane,
                onCompletionMove: _moveCompletionSelection,
                onCompletionAccept: _acceptCompletion,
                onDismissOverlays: _dismissEditorOverlays,
                keymapPreset: _keymapProfile?.preset ?? 'intellij',
                fontSize: _editorFontSize,
                fontLigatures: _fontLigatures,
                tabSize: _tabSize,
                gitLineChanges: paneIndex == 0 ? _gitLineChanges : const <int, String>{},
              ),
            ),
          ),
        ),
      );
    }

    final Widget primaryPane = ValueListenableBuilder<EditorDisplaySnapshotDto>(
      valueListenable: _snapshotNotifier,
      builder: (BuildContext _, EditorDisplaySnapshotDto snap, Widget? _) {
        return buildEditorCanvas(
          paneKey: 'editor-primary',
          paneIndex: 0,
          snap: snap,
          onSnapUpdated: _applySnapshotFast,
        );
      },
    );

    final Widget secondaryPane = ValueListenableBuilder<EditorDisplaySnapshotDto?>(
      valueListenable: _secondarySnapshotNotifier,
      builder: (BuildContext _, EditorDisplaySnapshotDto? secSnap, Widget? _) {
        final EditorDisplaySnapshotDto effectiveSnap = secSnap ?? _activeSnapshot;
        return Column(
          children: <Widget>[
            _buildSecondaryTabStrip(tokens),
            Expanded(
              child: buildEditorCanvas(
                paneKey: 'editor-secondary',
                paneIndex: 1,
                snap: effectiveSnap,
                onSnapUpdated: _applySecondarySnapshotFast,
              ),
            ),
          ],
        );
      },
    );

    final bool showMdPreview =
        _markdownPreviewOpen && _isMarkdownPath(_activeSnapshot.path);
    final Widget editorBody = showMdPreview
        ? Row(
            children: <Widget>[
              Expanded(child: primaryPane),
              Container(width: 1, color: tokens.borderSubtle),
              Expanded(
                child: MachMarkdownPreviewPane(
                  markdown: _markdownPreviewText,
                  fileName: _activeSnapshot.path.split(RegExp(r'[/\\]')).last,
                  onClose: () => setState(() => _markdownPreviewOpen = false),
                ),
              ),
            ],
          )
        : (isSplit
            ? Row(
                children: <Widget>[
                  Expanded(child: primaryPane),
                  Container(width: 1, color: tokens.borderSubtle),
                  Expanded(child: secondaryPane),
                ],
              )
            : primaryPane);

    // Always keep editorBody inside the same LayoutBuilder/Stack slot so toggling
    // CompletionPopup or HoverTooltipCard NEVER remounts InteractiveCodeEditor or drops focus!
    return LayoutBuilder(
      builder: (BuildContext ctx, BoxConstraints constraints) {
        final double maxW = constraints.maxWidth;
        final double maxH = constraints.maxHeight;
        final double compLeft = _completionAnchor.dx.clamp(12.0, (maxW - 372.0).clamp(12.0, double.infinity));
        final double compTop = _completionAnchor.dy.clamp(8.0, (maxH - 238.0).clamp(8.0, double.infinity));
        final double hoverLeft = _hoverAnchor.dx.clamp(12.0, (maxW - 392.0).clamp(12.0, double.infinity));
        final double hoverTop = _hoverAnchor.dy.clamp(8.0, (maxH - 180.0).clamp(8.0, double.infinity));
        final double gitPopLeft = _gitHunkPopoverAnchor.dx.clamp(12.0, (maxW - 452.0).clamp(12.0, double.infinity));
        final double gitPopTop = _gitHunkPopoverAnchor.dy.clamp(8.0, (maxH - 270.0).clamp(8.0, double.infinity));
        final double sigLeft = _sigHelpAnchor.dx.clamp(12.0, (maxW - 532.0).clamp(12.0, double.infinity));
        final double sigTop = (_sigHelpAnchor.dy - 58.0).clamp(8.0, (maxH - 110.0).clamp(8.0, double.infinity));

        return Stack(
          children: <Widget>[
            Positioned.fill(child: editorBody),
            if (_sigHelpOpen && _sigHelpSignatures.isNotEmpty)
              Positioned(
                left: sigLeft,
                top: sigTop,
                child: SignatureHelpPopup(
                  signatures: _sigHelpSignatures,
                  activeSignature: _sigHelpActiveSignature,
                  activeParameter: _sigHelpActiveParameter,
                  source: _sigHelpSource,
                  lspAttached: _sigHelpLspAttached,
                  onDismiss: () => setState(() => _sigHelpOpen = false),
                ),
              ),
            if (_gitHunkPopoverOpen && _gitHunkPopoverData != null)
              Positioned(
                left: gitPopLeft,
                top: gitPopTop,
                child: MachGitHunkPopover(
                  hunk: _gitHunkPopoverData!,
                  onStageHunk: () => unawaited(_stageGitPopoverHunk()),
                  onRollbackHunk: () => unawaited(_rollbackGitPopoverHunk()),
                  onCopyOldLines: () => unawaited(_copyGitPopoverOldLines()),
                  onClose: () => setState(() => _gitHunkPopoverOpen = false),
                ),
              ),
            if (_completionOpen)
              Positioned(
                left: compLeft,
                top: compTop,
                child: CompletionPopup(
                  items: _completionItems,
                  selectedIndex: _completionSelectedIndex,
                  source: _completionSource,
                  prefix: _completionPrefix,
                  lspAttached: _completionLspAttached,
                  onSelect: _acceptCompletion,
                  onDismiss: _dismissEditorOverlays,
                ),
              ),
            if (_hoverOpen)
              Positioned(
                left: hoverLeft,
                top: hoverTop,
                child: ExcludeFocus(
                  child: HoverTooltipCard(
                    symbol: _hoverSymbol,
                    signature: _hoverSignature,
                    documentation: _hoverDoc,
                    source: _hoverSource,
                    lspAttached: _hoverLspAttached,
                    diagnostics: _hoverDiagnostics,
                    onDismiss: _dismissEditorOverlays,
                  ),
                ),
              ),
          ],
        );
      },
    );
  }

  Widget _buildTopHeaderBar(MachTokens tokens) {
    final barFont = (_uiFontSize - 1).clamp(11.5, 19.0);
    final radius = BorderRadius.circular(tokens.cornerRadius * 0.7);
    final workspace = _currentWorkspaceDir;
    final project = workspace == null || workspace.isEmpty
        ? 'ide'
        : workspace.replaceAll('\\', '/').split('/').where((s) => s.isNotEmpty).lastOrNull ?? workspace;

    Widget button(String tooltip, IconData icon, VoidCallback onPressed, {Color? color, Key? key}) {
      return IconButton(
        key: key,
        tooltip: tooltip,
        style: IconButton.styleFrom(
          minimumSize: const Size.square(30),
          padding: EdgeInsets.zero,
          shape: RoundedRectangleBorder(borderRadius: radius),
          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        ),
        icon: Icon(icon, size: 18, color: color ?? tokens.textSecondary),
        onPressed: onPressed,
      );
    }

    Widget selector({
      required Key key,
      required String tooltip,
      required Widget leading,
      required String label,
      required ValueChanged<double> onTap,
      required bool iconOnly,
      bool conflict = false,
    }) {
      return Flexible(
        child: Builder(
          builder: (buttonContext) => Tooltip(
            message: tooltip,
            child: InkWell(
              key: key,
              onTap: () {
                final box = buttonContext.findRenderObject() as RenderBox;
                final overlay = Overlay.of(buttonContext).context.findRenderObject();
                onTap(box.localToGlobal(Offset.zero, ancestor: overlay).dx);
              },
              borderRadius: radius,
              child: Container(
                height: 32,
                padding: const EdgeInsets.symmetric(horizontal: 6),
                constraints: const BoxConstraints(maxWidth: 210),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    leading,
                    if (!iconOnly) ...[
                      const SizedBox(width: 7),
                      Flexible(
                        child: Text(
                          label,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            fontSize: barFont,
                            color: tokens.textPrimary,
                            fontWeight: FontWeight.w500,
                          ),
                        ),
                      ),
                      if (conflict) ...[
                        const SizedBox(width: 4),
                        Icon(Icons.error, size: 13, color: tokens.errorRed),
                      ],
                      const SizedBox(width: 3),
                      Icon(Icons.keyboard_arrow_down, size: 16, color: tokens.textSecondary),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ),
      );
    }

    final utilities = [
      (
        'Split Editor Vertically (Ctrl+Shift+\\)',
        Icons.vertical_split_outlined,
        () => _invokeCommand('window.splitEditorVertical'),
      ),
      ('Keymap Editor (Ctrl+Alt+K)', Icons.keyboard_outlined, () => _invokeCommand('window.openKeymap')),
      ('Plug-ins & AI Integrations (Wasm · MCP)', Icons.extension_outlined, _openPluginsAndAIDialog),
      (
        'Switch Theme (${tokens.displayName})',
        Icons.palette_outlined,
        () => _invokeCommand('window.cycleTheme'),
      ),
    ];

    return Material(
      color: tokens.headerBg,
      child: SizedBox(
        height: 44,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 10),
          child: LayoutBuilder(
            builder: (context, constraints) {
              final width = constraints.maxWidth;
              final compact = width < 750;
              final sync = [
                if (_gitAhead > 0) '↑$_gitAhead',
                if (_gitBehind > 0) '↓$_gitBehind',
              ].join(' ');

              return Row(
                children: [
                  Expanded(
                    child: Row(
                      children: [
                        if (width >= 560) ...[
                          Tooltip(
                            message: 'Mach v$kMachVersion',
                            child: buildMachLogo(tokens, height: 27),
                          ),
                          const SizedBox(width: 6),
                        ],
                        if (width >= 950) ...[
                          Text(
                            'Mach',
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontWeight: FontWeight.w700,
                              fontSize: _uiFontSize.clamp(12.5, 20.0),
                              letterSpacing: -0.25,
                            ),
                          ),
                          const SizedBox(width: 10),
                        ],
                        if (width >= 1130) ...[
                          button(
                            'New Project… (Ctrl+Shift+N)',
                            Icons.add_box_outlined,
                            _openNewProjectDialog,
                          ),
                          button(
                            'Open Workspace Folder… (Ctrl+O)',
                            Icons.folder_open_outlined,
                            _openWorkspaceFolderDialog,
                          ),
                          const SizedBox(width: 6),
                        ],
                        selector(
                          key: const Key('mach_project_switcher_btn'),
                          tooltip: 'Switch Project · Recent Projects',
                          label: project,
                          iconOnly: width < 580,
                          onTap: _openProjectSwitcherMenu,
                          leading: Container(
                            width: 22,
                            height: 22,
                            alignment: Alignment.center,
                            decoration: BoxDecoration(
                              color: tokens.selectionBg,
                              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            ),
                            child: FittedBox(
                              fit: BoxFit.scaleDown,
                              child: Text(
                                projectMonogram(project),
                                maxLines: 1,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontSize: 10,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: 4),
                        selector(
                          key: const Key('mach_git_branch_dropdown'),
                          tooltip: _gitIsRepo && _gitBranch.isNotEmpty
                              ? 'Git Branch: $_gitBranch${sync.isEmpty ? '' : '  $sync'} (click to switch, create, or merge)'
                              : 'Git Branches & Merge',
                          label: [
                            _gitBranch.isNotEmpty ? _gitBranch : 'Git',
                            if (sync.isNotEmpty) sync,
                          ].join('  '),
                          iconOnly: width < 500,
                          onTap: _openGitBranchMenu,
                          conflict: _gitConflicts > 0,
                          leading: Icon(
                            Icons.account_tree_outlined,
                            size: 16,
                            color: _gitConflicts > 0 ? tokens.errorRed : tokens.textSecondary,
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: [
                        Flexible(
                          child: Container(
                            constraints: const BoxConstraints(maxWidth: 225),
                            height: 32,
                            padding: const EdgeInsets.only(left: 8),
                            decoration: BoxDecoration(
                              color: tokens.panelBg,
                              border: Border.all(color: tokens.borderSubtle),
                              borderRadius: radius,
                            ),
                            child: Row(
                              children: [
                                Expanded(child: _runConfigurationPicker(tokens, barFont)),
                                VerticalDivider(
                                  width: 1,
                                  indent: 6,
                                  endIndent: 6,
                                  color: tokens.borderSubtle,
                                ),
                                button(
                                  'Run Selected Configuration',
                                  Icons.play_arrow_rounded,
                                  _startSelectedRunConfig,
                                  color: tokens.runGreen,
                                ),
                              ],
                            ),
                          ),
                        ),
                        if (_compoundRunning)
                          button(
                            'Stop Active Compound Run (Ctrl+F2)',
                            Icons.stop,
                            _stopCompoundRun,
                            color: tokens.errorRed,
                          ),
                        button(
                          'Flutter Stateful Hot Reload (Ctrl+\\)',
                          Icons.electric_bolt,
                          () => _invokeCommand('flutter.hotReload'),
                          color: tokens.accent,
                        ),
                        if (compact)
                          PopupMenuButton<int>(
                            tooltip: 'More tools',
                            padding: EdgeInsets.zero,
                            style: IconButton.styleFrom(
                              minimumSize: const Size.square(30),
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            ),
                            icon: Icon(Icons.more_horiz, color: tokens.textSecondary, size: 18),
                            onSelected: (i) => utilities[i].$3(),
                            itemBuilder: (_) => [
                              for (final (i, item) in utilities.indexed)
                                PopupMenuItem(
                                  value: i,
                                  child: Text(item.$1, style: TextStyle(color: tokens.textPrimary)),
                                ),
                            ],
                          )
                        else ...[
                          VerticalDivider(
                            width: 12,
                            indent: 13,
                            endIndent: 13,
                            color: tokens.borderSubtle,
                          ),
                          for (final (label, icon, action) in utilities)
                            button(
                              label,
                              icon,
                              action,
                              color:
                                  icon == Icons.vertical_split_outlined &&
                                      _layout.editorSplitMode == 'vertical'
                                  ? tokens.accent
                                  : null,
                            ),
                        ],
                        button(
                          'Search Everywhere (Double Shift · Ctrl+Shift+A)',
                          Icons.search,
                          () => _invokeCommand('navigate.searchEverywhere'),
                          key: const Key('mach_topbar_search_btn'),
                        ),
                        button(
                          'Settings (Ctrl+Alt+S)',
                          Icons.settings_outlined,
                          _openSettingsDialog,
                          key: const Key('mach_topbar_settings_btn'),
                        ),
                      ],
                    ),
                  ),
                ],
              );
            },
          ),
        ),
      ),
    );
  }

  Widget _runConfigurationPicker(MachTokens tokens, double barFont) {
    final Map<String, dynamic>? activeCfg = _selectedRunConfigItem();
    final String? activeId = activeCfg?['id'] as String?;
    return DropdownButtonHideUnderline(
      child: DropdownButton<String>(
        key: const Key('mach_run_config_dropdown'),
        isDense: true,
        icon: Icon(Icons.keyboard_arrow_down, size: 16, color: tokens.textSecondary),
        menuWidth: 260,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        isExpanded: true,
        value: activeId,
        hint: Text(
          'Edit Configurations…',
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(color: tokens.textSecondary, fontSize: barFont),
        ),
        dropdownColor: tokens.panelBg,
        style: Theme.of(context).textTheme.bodyMedium
            ?.copyWith(color: tokens.textPrimary, fontSize: barFont),
        items: <DropdownMenuItem<String>>[
          for (final Map<String, dynamic> cfg in _runConfigItems)
            DropdownMenuItem<String>(
              value: (cfg['id'] as String?) ?? '',
              child: Row(
                children: <Widget>[
                  Icon(
                    RunConfigurationsDialog.iconForKind((cfg['kind'] as String?) ?? ''),
                    size: 13,
                    color: tokens.textSecondary,
                  ),
                  const SizedBox(width: 5),
                  Expanded(
                    child: Text(
                      (cfg['name'] as String?) ?? '',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
          DropdownMenuItem<String>(
            value: _editRunConfigsSentinel,
            child: Row(
              children: <Widget>[
                Icon(Icons.tune, size: 13, color: tokens.accent),
                const SizedBox(width: 5),
                Expanded(
                  child: Text(
                    'Edit Configurations…',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: tokens.textPrimary, fontWeight: FontWeight.w600),
                  ),
                ),
              ],
            ),
          ),
        ],
        onChanged: (String? nextId) {
          if (nextId == null) return;
          if (nextId == _editRunConfigsSentinel) {
            _openEditRunConfigurationsDialog();
            return;
          }
          final Map<String, dynamic>? picked = _runConfigItems.cast<Map<String, dynamic>?>().firstWhere(
            (Map<String, dynamic>? c) => c?['id'] == nextId,
            orElse: () => null,
          );
          if (picked != null) {
            setState(() => _selectedRunConfig = (picked['name'] as String?) ?? '');
          }
        },
      ),
    );
  }

  Widget _buildLeftStripe(MachTokens tokens) {
    final bool anyOpen =
        _layout.showProject || _layout.showBottom || _layout.showFlutterInspector;

    Widget stripeButton({
      required String tooltip,
      required IconData icon,
      required bool active,
      required VoidCallback onPressed,
      bool showAlertDot = false,
    }) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 3),
        child: Stack(
          alignment: Alignment.center,
          children: <Widget>[
            if (active)
              Positioned(
                left: 0,
                top: 6,
                bottom: 6,
                child: Container(
                  width: 3.0,
                  decoration: BoxDecoration(
                    color: tokens.accent,
                    borderRadius: const BorderRadius.horizontal(right: Radius.circular(2)),
                  ),
                ),
              ),
            Container(
              width: 30,
              height: 30,
              decoration: active
                  ? BoxDecoration(
                      color: tokens.selectionBg,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
                    )
                  : null,
              child: IconButton(
                tooltip: tooltip,
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 30, minHeight: 30),
                icon: Icon(
                  icon,
                  size: 18,
                  color: active ? tokens.accent : tokens.textSecondary,
                ),
                onPressed: onPressed,
              ),
            ),
            if (showAlertDot)
              Positioned(
                right: 4,
                top: 4,
                child: Container(
                  width: 6,
                  height: 6,
                  decoration: BoxDecoration(
                    color: tokens.errorRed,
                    shape: BoxShape.circle,
                  ),
                ),
              ),
          ],
        ),
      );
    }

    return Container(
      width: 40,
      color: tokens.headerBg,
      // At high IDE zoom on short viewports the rail can be shorter than its
      // buttons; let it scroll instead of overflowing, while keeping the
      // bottom group pinned to the bottom whenever everything fits.
      child: LayoutBuilder(
        builder: (BuildContext context, BoxConstraints constraints) {
          return SingleChildScrollView(
            child: ConstrainedBox(
              constraints: BoxConstraints(minHeight: constraints.maxHeight),
              child: IntrinsicHeight(
                child: Column(
                  children: <Widget>[
                    const SizedBox(height: 6),
                    _buildLeftRailModeSwitcher(tokens),
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                      child: Divider(height: 1, color: tokens.borderSubtle),
                    ),
                    stripeButton(
                      tooltip: 'Project (Alt+1)',
                      icon: Icons.folder_outlined,
                      active: _layout.showProject,
                      onPressed: () => _invokeCommand('window.toggleProjectDock'),
                    ),
                    stripeButton(
                      tooltip: 'Git Version Control',
                      icon: Icons.account_tree_outlined,
                      active: _layout.showBottom && _bottomTab == 'git',
                      showAlertDot: _gitConflicts > 0,
                      onPressed: () async {
                        if (_layout.showBottom && _bottomTab == 'git') {
                          await _updateLayout(_layout.copyWith(showBottom: false));
                          return;
                        }
                        if (!_layout.showBottom) {
                          await _updateLayout(_layout.copyWith(showBottom: true));
                        }
                        await _refreshGit();
                      },
                    ),
                    stripeButton(
                      tooltip: 'Run & Output (Alt+4)',
                      icon: Icons.play_circle_outline,
                      active: _layout.showBottom && _bottomTab == 'run',
                      onPressed: () => _invokeCommand('window.toggleRunDock'),
                    ),
                    stripeButton(
                      tooltip: 'Debug',
                      icon: Icons.bug_report_outlined,
                      active: _layout.showBottom && _bottomTab == 'debug',
                      onPressed: () async {
                        if (_layout.showBottom && _bottomTab == 'debug') {
                          await _updateLayout(_layout.copyWith(showBottom: false));
                          return;
                        }
                        setState(() => _bottomTab = 'debug');
                        if (!_layout.showBottom) {
                          await _updateLayout(_layout.copyWith(showBottom: true));
                        }
                      },
                    ),
                    const Spacer(),
                    stripeButton(
                      tooltip: 'Terminal (Alt+F12)',
                      icon: Icons.terminal,
                      active: _layout.showBottom && _bottomTab == 'terminal',
                      onPressed: () => _invokeCommand('window.toggleTerminalDock'),
                    ),
                    stripeButton(
                      tooltip: 'Problems (Alt+6)',
                      icon: Icons.error_outline,
                      active: _layout.showBottom && _bottomTab == 'problems',
                      showAlertDot: _problemItems.isNotEmpty,
                      onPressed: () async {
                        if (_layout.showBottom && _bottomTab == 'problems') {
                          await _updateLayout(_layout.copyWith(showBottom: false));
                          return;
                        }
                        if (!_layout.showBottom) {
                          await _updateLayout(_layout.copyWith(showBottom: true));
                        }
                        await _refreshProblems();
                      },
                    ),
                    stripeButton(
                      tooltip: anyOpen
                          ? 'Collapse All Islands (Ctrl+Shift+F12)'
                          : 'Restore Islands (Ctrl+Shift+F12)',
                      icon: anyOpen ? Icons.unfold_less : Icons.unfold_more,
                      active: !anyOpen,
                      onPressed: () => _invokeCommand('window.toggleAllToolWindows'),
                    ),
                    const SizedBox(height: 6),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  Widget _buildRightStripe(MachTokens tokens, {required bool inspectorDetached}) {
    final RightDockTab activeTab = _effectiveRightDockTab();
    final bool inspectorOpen = _layout.showFlutterInspector && !inspectorDetached;

    Widget rightBtn({
      required String tooltip,
      required IconData icon,
      required bool active,
      required VoidCallback onPressed,
    }) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 3),
        child: Stack(
          alignment: Alignment.center,
          children: <Widget>[
            if (active)
              Positioned(
                right: 0,
                top: 6,
                bottom: 6,
                child: Container(
                  width: 3.0,
                  decoration: BoxDecoration(
                    color: tokens.accent,
                    borderRadius: const BorderRadius.horizontal(left: Radius.circular(2)),
                  ),
                ),
              ),
            Container(
              width: 30,
              height: 30,
              decoration: active
                  ? BoxDecoration(
                      color: tokens.selectionBg,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
                    )
                  : null,
              child: IconButton(
                tooltip: tooltip,
                padding: EdgeInsets.zero,
                constraints: const BoxConstraints(minWidth: 30, minHeight: 30),
                icon: Icon(
                  icon,
                  size: 18,
                  color: active ? tokens.accent : tokens.textSecondary,
                ),
                onPressed: onPressed,
              ),
            ),
          ],
        ),
      );
    }

    return Container(
      width: 38,
      color: tokens.headerBg,
      child: Column(
        children: <Widget>[
          const SizedBox(height: 6),
          rightBtn(
            tooltip: inspectorOpen
                ? 'Hide ${rightDockFullTitle(activeTab)}'
                : 'Expand Inspector Island',
            icon: rightDockTabIcon(activeTab),
            active: inspectorOpen,
            onPressed: () => _invokeCommand('window.toggleFlutterInspector'),
          ),
          rightBtn(
            tooltip: 'Profiler',
            icon: Icons.speed_outlined,
            active: _layout.showBottom && _bottomTab == 'profiler',
            onPressed: () async {
              if (_layout.showBottom && _bottomTab == 'profiler') {
                await _updateLayout(_layout.copyWith(showBottom: false));
                return;
              }
              setState(() => _bottomTab = 'profiler');
              if (!_layout.showBottom) {
                await _updateLayout(_layout.copyWith(showBottom: true));
              }
            },
          ),
          rightBtn(
            tooltip: 'HTTP / DB Tools',
            icon: Icons.storage_outlined,
            active: _layout.showBottom && _bottomTab == 'tools',
            onPressed: () async {
              if (_layout.showBottom && _bottomTab == 'tools') {
                await _updateLayout(_layout.copyWith(showBottom: false));
                return;
              }
              setState(() => _bottomTab = 'tools');
              if (!_layout.showBottom) {
                await _updateLayout(_layout.copyWith(showBottom: true));
              }
            },
          ),
        ],
      ),
    );
  }

  Widget _buildCollapsedBottomBar(MachTokens tokens) {
    Future<void> expandToTab(String tab) async {
      await _updateLayout(_layout.copyWith(showBottom: true));
      if (!mounted) return;
      switch (tab) {
        case 'problems':
          await _refreshProblems();
          break;
        case 'polyglot':
          await _refreshPolyglotGraph();
          break;
        case 'git':
          await _refreshGit();
          break;
        case 'terminal':
          await _openOrRefreshTerminal();
          break;
        default:
          setState(() => _bottomTab = tab);
      }
    }

    Widget tabPill(String id, String label, {Color? color}) {
      final bool isLastActive = _bottomTab == id;
      return InkWell(
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        onTap: () => expandToTab(id),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
          child: Text(
            label,
            style: TextStyle(
              color: color ?? (isLastActive ? tokens.textPrimary : tokens.textSecondary),
              fontSize: 10.5,
              fontWeight: isLastActive ? FontWeight.w600 : FontWeight.w500,
            ),
          ),
        ),
      );
    }

    return Container(
      height: 24,
      margin: const EdgeInsets.fromLTRB(4, 2, 4, 4),
      padding: const EdgeInsets.symmetric(horizontal: 6),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Row(
        children: <Widget>[
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  tabPill('run', 'RUN'),
                  tabPill('problems', 'PROBLEMS'),
                  tabPill('debug', 'DEBUG'),
                  tabPill('polyglot', 'BRIDGE'),
                  tabPill(
                    'git',
                    'GIT',
                    color: _gitConflicts > 0 ? tokens.errorRed : null,
                  ),
                  tabPill('terminal', 'TERMINAL'),
                  tabPill('profiler', 'PROFILER'),
                ],
              ),
            ),
          ),
          IconButton(
            tooltip: 'Expand Bottom Island (Alt+4)',
            padding: EdgeInsets.zero,
            constraints: const BoxConstraints(minWidth: 22, minHeight: 20),
            icon: Icon(Icons.keyboard_arrow_up, size: 15, color: tokens.textSecondary),
            onPressed: () => _invokeCommand('window.toggleRunDock'),
          ),
        ],
      ),
    );
  }

  // Tree refreshes replace the list. Expansion changes mutate the set in
  // place, so keep a copy of that small set alongside the filtered rows.
  List<Map<String, dynamic>>? _lastTree;
  Set<String>? _lastExpandedDirs;
  List<Map<String, dynamic>> _visibleRows = const [];

  List<Map<String, dynamic>> _visibleTreeEntries() {
    if (identical(_lastTree, _treeEntries) && setEquals(_lastExpandedDirs, _expandedDirs)) {
      return _visibleRows;
    }
    final List<Map<String, dynamic>> visible = <Map<String, dynamic>>[];
    for (final Map<String, dynamic> entry in _treeEntries) {
      final String rel = (entry['relPath'] as String?) ?? '';
      if (rel.isEmpty) continue;
      final List<String> parts = rel.split('/');
      bool hidden = false;
      String cur = '';
      for (int i = 0; i < parts.length - 1; i++) {
        cur = cur.isEmpty ? parts[i] : '$cur/${parts[i]}';
        if (!_expandedDirs.contains(cur)) {
          hidden = true;
          break;
        }
      }
      if (!hidden) {
        visible.add(entry);
      }
    }
    _lastTree = _treeEntries;
    _lastExpandedDirs = Set.of(_expandedDirs);
    _visibleRows = visible;
    return visible;
  }

  IconData _treeEntryIcon(String name, bool isDir, bool expanded) {
    if (isDir) {
      return expanded ? Icons.folder_open_rounded : Icons.folder_rounded;
    }
    final String lower = name.toLowerCase();
    if (lower.endsWith('.go') || lower == 'go.mod' || lower == 'go.sum') return Icons.code;
    if (lower.endsWith('.java') || lower.endsWith('.kt')) return Icons.coffee_outlined;
    if (lower.endsWith('.dart')) return Icons.flutter_dash;
    if (lower.endsWith('.md') || lower.endsWith('.markdown')) return Icons.article_outlined;
    if (lower.endsWith('.gradle') || lower.endsWith('.kts') || lower == 'pom.xml') {
      return Icons.build_circle_outlined;
    }
    if (lower.endsWith('.sh') || lower.endsWith('.ps1') || lower.endsWith('.bat')) {
      return Icons.terminal;
    }
    if (lower.endsWith('.json') || lower.endsWith('.toml') || lower.endsWith('.yaml') || lower.endsWith('.yml')) {
      return Icons.data_object;
    }
    return Icons.insert_drive_file_outlined;
  }

  /// IntelliJ-inspired icon coloring: folders stay calm muted neutral gray so
  /// color-coded file types (Markdown, Go, Dart, Java, Gradle) pop cleanly.
  Color _treeEntryIconColor(String name, bool isDir, bool isOpen, MachTokens tokens) {
    if (isDir) {
      return tokens.textSecondary;
    }
    final String lower = name.toLowerCase();
    if (lower.endsWith('.md') || lower.endsWith('.markdown')) return tokens.syntaxFunction;
    if (lower.endsWith('.go') || lower == 'go.mod' || lower == 'go.sum') return tokens.syntaxNumber;
    if (lower.endsWith('.dart')) return tokens.accent;
    if (lower.endsWith('.java') || lower.endsWith('.kt')) return tokens.syntaxKeyword;
    if (lower.endsWith('.gradle') || lower.endsWith('.kts') || lower == 'pom.xml') return tokens.runGreen;
    if (lower.endsWith('.sh') || lower.endsWith('.ps1')) return tokens.runGreen;
    if (lower.endsWith('.json') || lower.endsWith('.toml') || lower.endsWith('.yaml') || lower.endsWith('.yml')) {
      return tokens.syntaxType;
    }
    return isOpen ? tokens.textPrimary : tokens.textSecondary;
  }

  Widget _buildProjectToolWindow(MachTokens tokens, {double? width}) {
    final List<Map<String, dynamic>> visible = _visibleTreeEntries();
    final double treeFontSize = (_uiFontSize - 0.5).clamp(11.5, 22.0);
    final double treeRowHeight = (_uiFontSize * 2.0).clamp(26.0, 36.0);
    final ButtonStyle miniIcon = IconButton.styleFrom(
      minimumSize: const Size(20, 22),
      padding: EdgeInsets.zero,
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    );
    return Container(
      width: width ?? _layout.leftWidth,
      margin: const EdgeInsets.fromLTRB(6, 6, 0, 6),
      padding: const EdgeInsets.fromLTRB(10, 10, 10, 8),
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
                  _l10n.t('dock.project', 'Project'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontSize: (_uiFontSize - 0.5).clamp(12.0, 20.0),
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              IconButton(
                style: miniIcon,
                tooltip: 'New File',
                icon: Icon(Icons.note_add_outlined, size: 14, color: tokens.textSecondary),
                onPressed: () => _promptCreateFile(isDir: false),
              ),
              IconButton(
                style: miniIcon,
                tooltip: 'New Folder',
                icon: Icon(Icons.create_new_folder_outlined, size: 14, color: tokens.textSecondary),
                onPressed: () => _promptCreateFile(isDir: true),
              ),
              IconButton(
                style: miniIcon,
                tooltip: 'Rename Selected',
                icon: Icon(Icons.drive_file_rename_outline, size: 14, color: tokens.textSecondary),
                onPressed: _promptRenameSelectedTreeEntry,
              ),
              IconButton(
                style: miniIcon,
                tooltip: 'Delete Selected',
                icon: Icon(Icons.delete_outline, size: 14, color: tokens.textSecondary),
                onPressed: _deleteSelectedTreeEntry,
              ),
              IconButton(
                style: miniIcon,
                tooltip: 'Refresh Project Tree',
                icon: Icon(Icons.refresh, size: 14, color: tokens.textSecondary),
                onPressed: _refreshWorkspaceTree,
              ),
              IconButton(
                style: miniIcon,
                tooltip: 'Collapse Project Island (Alt+1)',
                icon: Icon(Icons.chevron_left, size: 15, color: tokens.textSecondary),
                onPressed: () => _invokeCommand('window.toggleProjectDock'),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Expanded(
            child: DragTarget<String>(
              key: const Key('mach_project_tree_root_drop'),
              onWillAcceptWithDetails: (DragTargetDetails<String> details) {
                final bool ok = _canDropTreeItem(details.data, '');
                if (ok && _treeDropTargetDir != '') {
                  setState(() => _treeDropTargetDir = '');
                }
                return ok;
              },
              onLeave: (_) {
                if (_treeDropTargetDir == '') {
                  setState(() => _treeDropTargetDir = null);
                }
              },
              onAcceptWithDetails: (DragTargetDetails<String> details) {
                _treeHoverExpandTimer?.cancel();
                setState(() => _treeDropTargetDir = null);
                unawaited(_moveTreeEntry(details.data, ''));
              },
              builder: (BuildContext _, List<String?> rootCandidates, List<dynamic> _) {
                final bool rootHover = rootCandidates.isNotEmpty || _treeDropTargetDir == '';
                return Container(
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: rootHover
                        ? Border.all(color: tokens.accent.withValues(alpha: 0.7), width: 1.2)
                        : null,
                    color: rootHover ? tokens.accent.withValues(alpha: 0.06) : Colors.transparent,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      if (rootHover)
                        Padding(
                          padding: const EdgeInsets.fromLTRB(6, 2, 6, 4),
                          child: Text(
                            'Drop to move to workspace root',
                            style: TextStyle(
                              color: tokens.accent,
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                      Expanded(
                        child: Focus(
                          key: const Key('mach_project_tree_focus'),
                          focusNode: _projectTreeFocusNode,
                          onFocusChange: (bool focused) {
                            if (mounted && _projectTreeFocused != focused) {
                              setState(() => _projectTreeFocused = focused);
                            }
                          },
                          onKeyEvent: _handleProjectTreeKeyEvent,
                          child: ListView.builder(
                            controller: _projectTreeScrollController,
                            itemExtent: treeRowHeight,
                            itemCount: visible.length,
                            itemBuilder: (BuildContext ctx, int i) {
                              final Map<String, dynamic> entry = visible[i];
                              final String name = (entry['name'] as String?) ?? '';
                              final String relPath = (entry['relPath'] as String?) ?? '';
                              final String fullPath = (entry['path'] as String?) ?? relPath;
                              final bool isDir = (entry['isDir'] as bool?) ?? false;
                              final int depth = (entry['depth'] as num?)?.toInt() ?? 0;
                              final bool expanded = isDir && _expandedDirs.contains(relPath);
                              final bool isOpen = !isDir && _openTabs.isNotEmpty &&
                                  (_activeSnapshot.path == fullPath ||
                                      _activeSnapshot.path.endsWith('/$relPath') ||
                                      _activeSnapshot.path == relPath);
                              final bool isSelected = _selectedTreePath == relPath;
                              final bool isCutItem =
                                  _treeClipboardCut && _treeClipboardPath == relPath;
                              final String dropTargetDir = isDir ? relPath : _parentRelDir(relPath);
                              final bool isDropHighlighted =
                                  isDir && _treeDropTargetDir == relPath;

                              final Widget rowContent = Opacity(
                                opacity: isCutItem ? 0.55 : 1.0,
                                child: Container(
                                  padding: EdgeInsets.fromLTRB(6.0 + depth * 14.0, 3, 6, 3),
                                  decoration: BoxDecoration(
                                    color: isDropHighlighted
                                        ? tokens.accent.withValues(alpha: 0.18)
                                        : (isSelected
                                            ? tokens.selectionBg
                                            : (isOpen
                                                ? tokens.foldBadgeBg
                                                : Colors.transparent)),
                                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
                                    border: isDropHighlighted
                                        ? Border.all(color: tokens.accent, width: 1.0)
                                        : (isSelected && _projectTreeFocused
                                            ? Border.all(
                                                color: tokens.accent.withValues(alpha: 0.65),
                                                width: 1.0,
                                              )
                                            : null),
                                  ),
                                  child: Row(
                                    children: <Widget>[
                                      if (isDir)
                                        Icon(
                                          expanded
                                              ? Icons.keyboard_arrow_down
                                              : Icons.keyboard_arrow_right,
                                          size: 16,
                                          color: tokens.textSecondary,
                                        )
                                      else
                                        const SizedBox(width: 16),
                                      const SizedBox(width: 2),
                                      Icon(
                                        _treeEntryIcon(name, isDir, expanded),
                                        size: 16,
                                        color: _treeEntryIconColor(name, isDir, isOpen, tokens),
                                      ),
                                      const SizedBox(width: 7),
                                      Expanded(
                                        child: Text(
                                          name,
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: TextStyle(
                                            color: tokens.textPrimary,
                                            fontSize: treeFontSize,
                                            fontWeight:
                                                isOpen ? FontWeight.w600 : FontWeight.w400,
                                          ),
                                        ),
                                      ),
                                      if (!isDir && _isRunnableSidebarFile(name))
                                        Tooltip(
                                          message: 'Run $name',
                                          child: InkWell(
                                            key: Key('mach_sidebar_run_$relPath'),
                                            borderRadius: BorderRadius.circular(3),
                                            onTap: () => _runProjectSidebarFile(fullPath, name),
                                            child: Padding(
                                              padding: const EdgeInsets.symmetric(
                                                  horizontal: 3, vertical: 1),
                                              child: Icon(
                                                Icons.play_arrow,
                                                size: 14,
                                                color: tokens.runGreen,
                                              ),
                                            ),
                                          ),
                                        ),
                                    ],
                                  ),
                                ),
                              );

                            return DragTarget<String>(
                              key: Key('mach_tree_drop_$relPath'),
                              onWillAcceptWithDetails: (DragTargetDetails<String> details) {
                                final bool ok = _canDropTreeItem(details.data, dropTargetDir);
                                if (ok) {
                                  if (_treeDropTargetDir != dropTargetDir) {
                                    setState(() => _treeDropTargetDir = dropTargetDir);
                                  }
                                  if (isDir) {
                                    _scheduleHoverExpandDir(relPath, expanded);
                                  }
                                }
                                return ok;
                              },
                              onLeave: (_) {
                                _treeHoverExpandTimer?.cancel();
                                if (_treeDropTargetDir == dropTargetDir) {
                                  setState(() => _treeDropTargetDir = null);
                                }
                              },
                              onAcceptWithDetails: (DragTargetDetails<String> details) {
                                _treeHoverExpandTimer?.cancel();
                                setState(() => _treeDropTargetDir = null);
                                unawaited(_moveTreeEntry(details.data, dropTargetDir));
                              },
                              builder: (BuildContext _, List<String?> _, List<dynamic> _) {
                                return Draggable<String>(
                                  key: Key('mach_tree_item_$relPath'),
                                  data: relPath,
                                  maxSimultaneousDrags: 1,
                                  dragAnchorStrategy: pointerDragAnchorStrategy,
                                  onDragEnd: (_) {
                                    _treeHoverExpandTimer?.cancel();
                                    if (_treeDropTargetDir != null && mounted) {
                                      setState(() => _treeDropTargetDir = null);
                                    }
                                  },
                                  feedback: Material(
                                    color: Colors.transparent,
                                    child: Container(
                                      padding: const EdgeInsets.symmetric(
                                          horizontal: 10, vertical: 5),
                                      decoration: BoxDecoration(
                                        color: tokens.panelBg.withValues(alpha: 0.94),
                                        borderRadius:
                                            BorderRadius.circular(tokens.cornerRadius / 2),
                                        border: Border.all(color: tokens.accent),
                                      ),
                                      child: Row(
                                        mainAxisSize: MainAxisSize.min,
                                        children: <Widget>[
                                          Icon(
                                            _treeEntryIcon(name, isDir, expanded),
                                            size: 14,
                                            color: isDir ? tokens.accent : tokens.textPrimary,
                                          ),
                                          const SizedBox(width: 6),
                                          Text(
                                            name,
                                            style: TextStyle(
                                              color: tokens.textPrimary,
                                              fontSize: 11.5,
                                              fontWeight: FontWeight.w600,
                                            ),
                                          ),
                                        ],
                                      ),
                                    ),
                                  ),
                                  childWhenDragging: Opacity(
                                    opacity: 0.35,
                                    child: rowContent,
                                  ),
                                  child: GestureDetector(
                                    behavior: HitTestBehavior.translucent,
                                    onSecondaryTapDown: (TapDownDetails details) =>
                                        _showTreeEntryContextMenu(
                                            details.globalPosition, entry),
                                    child: InkWell(
                                      borderRadius: BorderRadius.circular(
                                          tokens.cornerRadius / 2),
                                      onTap: () {
                                        _projectTreeFocusNode.requestFocus();
                                        setState(() => _selectedTreePath = relPath);
                                        if (isDir) {
                                          setState(() {
                                            if (expanded) {
                                              _expandedDirs.remove(relPath);
                                            } else {
                                              _expandedDirs.add(relPath);
                                            }
                                          });
                                        } else {
                                          if (_agentViewOpen) {
                                            setState(() => _agentViewOpen = false);
                                          }
                                          _openWorkspaceFile(fullPath);
                                        }
                                      },
                                      child: rowContent,
                                    ),
                                  ),
                                );
                              },
                            );
                          },
                        ),
                      ),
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

  Widget _buildBreadcrumbBar(MachTokens tokens) {
    if (_openTabs.isEmpty) {
      return const SizedBox.shrink();
    }
    final String fullPath = _activeSnapshot.path;
    final String root = _currentWorkspaceDir ?? '';
    String rel = fullPath;
    if (root.isNotEmpty && fullPath.startsWith(root)) {
      rel = fullPath.substring(root.length);
      if (rel.startsWith('/') || rel.startsWith('\\')) {
        rel = rel.substring(1);
      }
    }
    final List<String> segments =
        rel.split(RegExp(r'[/\\]')).where((String s) => s.isNotEmpty).toList(growable: false);

    // Find enclosing symbol at or above active line.
    final int activeLine1 = _activeSnapshot.activeLine + 1;
    _maybeLoadBlameForPath(fullPath);
    final Map<String, dynamic>? activeBlame = _activeBlameByLine[activeLine1];
    final String blameAuthor = (activeBlame?['author'] as String?) ?? '';
    final String blameDate = (activeBlame?['date'] as String?) ?? '';
    final String blameSummary = (activeBlame?['summary'] as String?) ?? '';
    final bool blameCommitted = activeBlame?['committed'] == true;
    FileSymbolEntry? enclosing;
    for (final FileSymbolEntry sym in _activeFileOutlineSymbols()) {
      if (sym.line1 <= activeLine1) {
        enclosing = sym;
      } else {
        break;
      }
    }

    final double bcFont = (_uiFontSize - 2.0).clamp(11.0, 17.0);
    return Container(
      key: const Key('mach_breadcrumb_bar'),
      height: 26,
      padding: const EdgeInsets.symmetric(horizontal: 10),
      decoration: BoxDecoration(
        color: tokens.canvasBg,
        border: Border(top: BorderSide(color: tokens.borderSubtle.withValues(alpha: 0.7))),
      ),
      child: Row(
        children: <Widget>[
          Tooltip(
            message: 'Navigate Back (Ctrl+Alt+Left)',
            child: InkWell(
              key: const Key('mach_nav_back_btn'),
              borderRadius: BorderRadius.circular(3),
              onTap: _navBackStack.isNotEmpty ? () => unawaited(_navigateBack()) : null,
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 2, vertical: 2),
                child: Icon(
                  Icons.arrow_back,
                  size: 14,
                  color: _navBackStack.isNotEmpty
                      ? tokens.textPrimary
                      : tokens.textSecondary.withValues(alpha: 0.35),
                ),
              ),
            ),
          ),
          Tooltip(
            message: 'Navigate Forward (Ctrl+Alt+Right)',
            child: InkWell(
              key: const Key('mach_nav_forward_btn'),
              borderRadius: BorderRadius.circular(3),
              onTap: _navForwardStack.isNotEmpty ? () => unawaited(_navigateForward()) : null,
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 2, vertical: 2),
                child: Icon(
                  Icons.arrow_forward,
                  size: 14,
                  color: _navForwardStack.isNotEmpty
                      ? tokens.textPrimary
                      : tokens.textSecondary.withValues(alpha: 0.35),
                ),
              ),
            ),
          ),
          const SizedBox(width: 6),
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  Text.rich(
                    TextSpan(
                      children: <InlineSpan>[
                        for (int i = 0; i < segments.length; i++) ...<InlineSpan>[
                          if (i > 0)
                            TextSpan(
                              text: ' › ',
                              style: TextStyle(color: tokens.textSecondary, fontSize: bcFont),
                            ),
                          TextSpan(
                            text: segments[i],
                            style: TextStyle(
                              color: i == segments.length - 1
                                  ? tokens.textPrimary
                                  : tokens.textSecondary,
                              fontSize: bcFont,
                              fontWeight: i == segments.length - 1
                                  ? FontWeight.w500
                                  : FontWeight.w400,
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                  if (enclosing != null) ...<Widget>[
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 4),
                      child: Text(
                        '›',
                        style: TextStyle(color: tokens.textSecondary, fontSize: bcFont),
                      ),
                    ),
                    InkWell(
                      onTap: _openFileStructureDialog,
                      borderRadius: BorderRadius.circular(3),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 3, vertical: 1),
                        child: Text(
                          enclosing.name,
                          style: TextStyle(
                            color: tokens.accent,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: bcFont,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
          if (blameAuthor.isNotEmpty) ...<Widget>[
            const SizedBox(width: 8),
            Flexible(
              child: Tooltip(
                message: blameCommitted
                    ? '$blameAuthor · $blameDate — $blameSummary'
                    : 'Uncommitted local change',
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 260),
                  child: Row(
                    key: const Key('mach_inline_blame_chip'),
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(Icons.commit, size: 13, color: tokens.textSecondary),
                      const SizedBox(width: 4),
                      Flexible(
                        child: Text(
                          blameCommitted
                              ? '$blameAuthor · $blameDate · $blameSummary'
                              : 'Not Committed Yet',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: tokens.textSecondary,
                            fontSize: (bcFont - 0.5).clamp(10.5, 16.0),
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
            const SizedBox(width: 6),
          ],
          Tooltip(
            message: 'Recent Files (Ctrl+E)',
            child: InkWell(
              key: const Key('mach_breadcrumb_recent_btn'),
              onTap: _openRecentFilesDialog,
              borderRadius: BorderRadius.circular(3),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                child: Icon(Icons.schedule, size: 14, color: tokens.textSecondary),
              ),
            ),
          ),
          Tooltip(
            message: 'Bookmarks (Shift+F11 · F11 to toggle)',
            child: InkWell(
              key: const Key('mach_breadcrumb_bookmarks_btn'),
              onTap: _openBookmarksDialog,
              borderRadius: BorderRadius.circular(3),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                child: Icon(Icons.bookmark_border, size: 14, color: tokens.textSecondary),
              ),
            ),
          ),
          Tooltip(
            message: 'File Structure (Ctrl+F12)',
            child: InkWell(
              key: const Key('mach_breadcrumb_structure_btn'),
              onTap: _openFileStructureDialog,
              borderRadius: BorderRadius.circular(3),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                child: Icon(Icons.account_tree_outlined, size: 14, color: tokens.textSecondary),
              ),
            ),
          ),
          Tooltip(
            message: 'Local History',
            child: InkWell(
              key: const Key('mach_breadcrumb_history_btn'),
              onTap: _openLocalHistoryDialog,
              borderRadius: BorderRadius.circular(3),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                child: Icon(Icons.history, size: 14, color: tokens.textSecondary),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Future<void> _showTabContextMenu(Offset globalPos, String docId, String path) async {
    final MachTokens tokens = MachTokens.of(context);
    final RenderBox? overlay = Overlay.of(context).context.findRenderObject() as RenderBox?;
    if (overlay == null) return;
    final bool isPinned = _pinnedTabPaths.contains(docId);
    final String? action = await showMenu<String>(
      context: context,
      color: tokens.panelBg,
      position: RelativeRect.fromRect(
        Rect.fromLTWH(globalPos.dx, globalPos.dy, 1, 1),
        Offset.zero & overlay.size,
      ),
      items: <PopupMenuEntry<String>>[
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_pin'),
          value: 'pin',
          child: Text(
            isPinned ? 'Unpin Tab' : 'Pin Tab',
            style: TextStyle(color: tokens.textPrimary, fontSize: 12),
          ),
        ),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_split'),
          value: 'openSide',
          child: Text('Open to the Side', style: TextStyle(color: tokens.accent, fontSize: 12)),
        ),
        const PopupMenuDivider(height: 6),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_close'),
          value: 'close',
          child: Text('Close Tab', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_close_others'),
          value: 'closeOthers',
          child: Text('Close Others', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_close_unmodified'),
          value: 'closeUnmodified',
          child: Text('Close Unmodified', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_close_all'),
          value: 'closeAll',
          child: Text('Close All', style: TextStyle(color: tokens.errorRed, fontSize: 12)),
        ),
        const PopupMenuDivider(height: 6),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_copy_rel'),
          value: 'copyRel',
          child: Text('Copy Relative Path', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_copy_abs'),
          value: 'copyAbs',
          child: Text('Copy Absolute Path', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          key: const Key('mach_tab_menu_reveal'),
          value: 'reveal',
          child: Text('Reveal in Project Tree', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
      ],
    );
    if (!mounted || action == null) return;
    switch (action) {
      case 'pin':
        _togglePinTab(docId);
      case 'openSide':
        await _openFileToSide(path.isNotEmpty ? path : docId);
      case 'close':
        await _closeTab(docId);
      case 'closeOthers':
        await _closeOtherTabs(docId);
      case 'closeUnmodified':
        await _closeUnmodifiedTabs();
      case 'closeAll':
        await _closeAllTabs();
      case 'copyRel':
        String rel = path.isNotEmpty ? path : docId;
        final String root = _currentWorkspaceDir ?? '';
        if (root.isNotEmpty && rel.startsWith('$root/')) {
          rel = rel.substring(root.length + 1);
        }
        await Clipboard.setData(ClipboardData(text: rel));
        if (mounted) setState(() => _statusMessage = 'Copied relative path: $rel');
      case 'copyAbs':
        final String abs = path.isNotEmpty ? path : docId;
        await Clipboard.setData(ClipboardData(text: abs));
        if (mounted) setState(() => _statusMessage = 'Copied path: $abs');
      case 'reveal':
        _revealFileInProjectTree(path.isNotEmpty ? path : docId);
    }
  }

  Widget _buildEditorTabs(MachTokens tokens) {
    final double tabFont = (_uiFontSize - 1.0).clamp(11.5, 19.0);
    final ButtonStyle compactTabAction = IconButton.styleFrom(
      minimumSize: const Size(26, 26),
      padding: EdgeInsets.zero,
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    );
    return Container(
      height: 38,
      padding: const EdgeInsets.symmetric(horizontal: 8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
      ),
      alignment: Alignment.centerLeft,
      child: Row(
        children: <Widget>[
          Expanded(
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: _openTabs.length,
              separatorBuilder: (_, _) => const SizedBox(width: 2),
              itemBuilder: (BuildContext ctx, int idx) {
                final Map<String, dynamic> tab = _openTabs[idx];
                final String docId = (tab['docId'] as String?) ?? '';
                final String path = (tab['path'] as String?) ?? docId;
                final bool active = docId == _activeSnapshot.docId;
                final bool pinned = _pinnedTabPaths.contains(docId);
                final bool dirty = active ? _activeSnapshot.dirty : ((tab['dirty'] as bool?) ?? false);
                final String fileName = path.replaceAll('\\', '/').split('/').last;
                final String label = fileName.isEmpty ? docId : fileName;

                final Widget tabChip = InkWell(
                  key: Key('mach_editor_tab_$docId'),
                  onTap: () => _switchToTab(docId),
                  child: Container(
                    padding: const EdgeInsets.fromLTRB(10, 0, 6, 0),
                    decoration: BoxDecoration(
                      color: active ? tokens.canvasBg : Colors.transparent,
                      border: Border(
                        bottom: BorderSide(
                          color: active ? tokens.accent : Colors.transparent,
                          width: 2.5,
                        ),
                      ),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        if (pinned) ...<Widget>[
                          Icon(
                            Icons.push_pin,
                            key: Key('mach_pinned_tab_icon_$docId'),
                            size: 12,
                            color: tokens.accent,
                          ),
                          const SizedBox(width: 5),
                        ] else ...<Widget>[
                          Icon(
                            _treeEntryIcon(fileName, false, false),
                            size: 15,
                            color: _treeEntryIconColor(fileName, false, active, tokens),
                          ),
                          const SizedBox(width: 6),
                        ],
                        ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 260),
                          child: Tooltip(
                            message: path,
                            child: Text(
                              label,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                color: active ? tokens.textPrimary : tokens.textSecondary,
                                fontSize: tabFont,
                                fontWeight: active ? FontWeight.w600 : FontWeight.w400,
                              ),
                            ),
                          ),
                        ),
                        if (dirty) ...[
                          const SizedBox(width: 6),
                          Icon(Icons.circle, size: 7, color: tokens.accent, semanticLabel: 'Unsaved changes'),
                        ],
                        const SizedBox(width: 6),
                        Tooltip(
                          message: 'Close Tab ($label)',
                          child: InkWell(
                            key: Key('mach_close_tab_$docId'),
                            onTap: () => _closeTab(docId),
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            child: Padding(
                              padding: const EdgeInsets.all(4),
                              child: Icon(
                                Icons.close,
                                size: 13.5,
                                color: tokens.textSecondary,
                              ),
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                );

                return Listener(
                  onPointerDown: (PointerDownEvent ev) {
                    if (ev.buttons == kMiddleMouseButton && _openTabs.length > 1) {
                      _closeTab(docId);
                    } else if (ev.buttons == kSecondaryMouseButton) {
                      unawaited(_showTabContextMenu(ev.position, docId, path));
                    }
                  },
                  child: DragTarget<int>(
                    onAcceptWithDetails: (DragTargetDetails<int> d) => _reorderTab(d.data, idx),
                    builder: (BuildContext _, List<int?> candidateData, List<dynamic> _) {
                      return Draggable<int>(
                        data: idx,
                        feedback: Material(
                          color: Colors.transparent,
                          child: Opacity(opacity: 0.85, child: tabChip),
                        ),
                        child: tabChip,
                      );
                    },
                  ),
                );
              },
            ),
          ),
          const SizedBox(width: 6),
          if (_isMarkdownPath(_activeSnapshot.path)) ...<Widget>[
            Tooltip(
              message: _markdownPreviewOpen
                  ? 'Hide Markdown Live Preview'
                  : 'Open Side-by-Side Markdown Preview',
              child: InkWell(
                key: const Key('mach_markdown_preview_btn'),
                onTap: () => unawaited(_toggleMarkdownPreview()),
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                  decoration: BoxDecoration(
                    color: _markdownPreviewOpen ? tokens.selectionBg : tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: Border.all(
                      color: _markdownPreviewOpen ? tokens.accent : tokens.borderSubtle,
                    ),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(
                        Icons.chrome_reader_mode_outlined,
                        size: 14,
                        color: _markdownPreviewOpen
                            ? tokens.accent
                            : tokens.textSecondary,
                      ),
                      const SizedBox(width: 4),
                      Text(
                        'Preview',
                        style: TextStyle(
                          color: _markdownPreviewOpen
                              ? tokens.accent
                              : tokens.textPrimary,
                          fontSize: (_uiFontSize - 2.0).clamp(11.0, 16.0),
                          fontWeight: FontWeight.w500,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
            const SizedBox(width: 4),
          ],
          IconButton(
            style: compactTabAction,
            tooltip: 'Code Completion (Ctrl+Space)',
            icon: Icon(
              Icons.auto_awesome_outlined,
              size: 16,
              color: _completionOpen ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _triggerCompletion(const Offset(110, 44)),
          ),
          IconButton(
            style: compactTabAction,
            tooltip: 'Quick Documentation / Hover (Ctrl+Q)',
            icon: Icon(
              Icons.info_outline,
              size: 16,
              color: _hoverOpen ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _triggerHover(const Offset(110, 44)),
          ),
          IconButton(
            style: compactTabAction,
            tooltip: 'Find / Replace in File (Ctrl+F)',
            icon: Icon(
              Icons.find_in_page_outlined,
              size: 16,
              color: _showFindBar ? tokens.accent : tokens.textSecondary,
            ),
            onPressed: () => _openFindBar(replace: false),
          ),
          IconButton(
            style: compactTabAction,
            tooltip: 'Show Context Actions (Alt+Enter)',
            icon: Icon(Icons.lightbulb_outline, size: 16, color: tokens.textSecondary),
            onPressed: _openContextActionsDialog,
          ),
          TextButton.icon(
            onPressed: _toggleSoftWrap,
            style: TextButton.styleFrom(
              foregroundColor: _softWrapEnabled ? tokens.accent : tokens.textSecondary,
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
              minimumSize: Size.zero,
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            ),
            icon: const Icon(Icons.wrap_text, size: 15),
            label: Text(
              _softWrapEnabled ? 'Wrap: 80' : 'Wrap: Off',
              style: TextStyle(fontSize: (_uiFontSize - 2.0).clamp(11.0, 16.0)),
            ),
          ),
        ],
      ),
    );
  }

  bool _isRunnableSidebarFile(String name) {
    return name == 'main.go' ||
        name.endsWith('_test.go') ||
        name == 'main.dart' ||
        name.endsWith('_test.dart');
  }

  Future<void> _runProjectSidebarFile(String fullPath, String fileName) async {
    final String parentDir = File(fullPath).parent.path;
    final String workDir =
        parentDir.isNotEmpty && parentDir != '.' ? parentDir : (_currentWorkspaceDir ?? '');

    if (fileName.endsWith('.dart')) {
      final bool isTest = fileName.endsWith('_test.dart');
      final String cfgName = isTest ? 'Flutter Test ($fileName)' : 'Flutter Run ($fileName)';
      final String cfgId = 'sidebar:dart:${fullPath.replaceAll('\\', '/')}';
      try {
        final dynamic saved = await widget.client.dispatchCommand(
          'run.saveConfiguration',
          <String, dynamic>{
            'id': cfgId,
            'name': cfgName,
            'kind': isTest ? 'flutter.test' : 'flutter.app',
            'workingDir': _currentWorkspaceDir ?? workDir,
            'target': fullPath,
            'temporary': true,
          },
        );
        if (mounted && saved is Map<String, dynamic>) {
          final List<dynamic> list =
              saved['configurations'] as List<dynamic>? ?? const <dynamic>[];
          setState(() {
            _applyRunConfigurationsList(list, selectId: cfgId, selectName: cfgName);
          });
        }
        await _startSelectedRunConfig();
      } catch (err) {
        if (mounted) {
          setState(() => _statusMessage = 'Run $fileName failed: $err');
        }
      }
      return;
    }

    final bool isMain = fileName == 'main.go';
    final Set<String> prevIds = _runConfigItems
        .map((Map<String, dynamic> c) => (c['id'] as String?) ?? '')
        .where((String id) => id.isNotEmpty)
        .toSet();
    final Map<String, dynamic> params = <String, dynamic>{
      'target': isMain ? 'main' : '',
      'kind': isMain ? 'go.main' : 'go.test',
      'package': '.',
      if (workDir.isNotEmpty) 'workingDir': workDir,
    };
    if (!_layout.showBottom) {
      await _updateLayout(_layout.copyWith(showBottom: true));
    }
    if (widget.client.supportsStreamingRun) {
      await _startStreamingRun(<String, dynamic>{
        'kind': isMain ? 'go.main' : 'go.test',
        'target': isMain ? 'main' : '',
        'package': '.',
        if (workDir.isNotEmpty) 'dir': workDir,
      });
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      return;
    }
    setState(() {
      _bottomTab = 'run';
      _statusMessage = 'Running $fileName…';
    });
    try {
      final dynamic res = await widget.client.dispatchCommand('go.runTarget', params);
      if (!mounted) return;
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      if (res is Map<String, dynamic> && mounted) {
        final bool passed = (res['passed'] as bool?) ?? false;
        final List<dynamic> lines = res['outputLines'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _statusMessage = '${passed ? 'PASS' : 'FAIL'}: ${res['command'] ?? fileName}\n'
              '${lines.take(40).join('\n')}';
        });
      }
    } catch (err) {
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      if (mounted) {
        setState(() => _statusMessage = 'go.runTarget failed: $err');
      }
    }
  }

  Future<void> _organizeActiveImports() async {
    if (_openTabs.isEmpty || _activeSnapshot.docId.isEmpty) return;
    final String docId = _activeSnapshot.docId;
    try {
      if (_activeSnapshot.language == 'java' || _activeSnapshot.path.endsWith('.java')) {
        final dynamic res = await widget.client.dispatchCommand(
          'java.organizeImports',
          <String, dynamic>{'docId': docId, 'addMissing': true},
        );
        final dynamic snapRaw = await widget.client.dispatchCommand(
          'editor.displaySnapshot',
          <String, dynamic>{'docId': docId, 'startLine': _activeSnapshot.startLine, 'maxLines': 120},
        );
        if (!mounted) return;
        if (snapRaw is Map<String, dynamic>) {
          _applySnapshotFast(EditorDisplaySnapshotDto.fromJson(snapRaw));
        }
        final bool changed = res is Map<String, dynamic> && res['changed'] == true;
        setState(() {
          _statusMessage = changed
              ? 'Organized Java imports (Ctrl+Alt+O)'
              : 'Java imports already organized';
        });
      } else if (_activeSnapshot.language == 'go' || _activeSnapshot.path.endsWith('.go')) {
        await widget.client.dispatchCommand(
          'code.contextActions',
          <String, dynamic>{'docId': docId, 'applyActionId': 'go.organizeImports'},
        );
        final dynamic snapRaw = await widget.client.dispatchCommand(
          'editor.displaySnapshot',
          <String, dynamic>{'docId': docId, 'startLine': _activeSnapshot.startLine, 'maxLines': 120},
        );
        if (!mounted) return;
        if (snapRaw is Map<String, dynamic>) {
          _applySnapshotFast(EditorDisplaySnapshotDto.fromJson(snapRaw));
        }
        setState(() => _statusMessage = 'Organized Go imports (Ctrl+Alt+O)');
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Organize imports failed: $err');
      }
    }
  }

  Future<void> _runGutterTarget(String iconKind, String targetName) async {
    if (iconKind == 'flutter.widget') {
      final String targetPath = _activeSnapshot.path.isNotEmpty ? _activeSnapshot.path : 'lib/main.dart';
      final String cfgName = 'Flutter Run ($targetName)';
      final String cfgId = 'gutter:flutter:$targetName';
      try {
        final dynamic saved = await widget.client.dispatchCommand(
          'run.saveConfiguration',
          <String, dynamic>{
            'id': cfgId,
            'name': cfgName,
            'kind': 'flutter.app',
            'workingDir': _currentWorkspaceDir ?? '',
            'target': targetPath,
            'temporary': true,
          },
        );
        if (mounted && saved is Map<String, dynamic>) {
          final List<dynamic> list =
              saved['configurations'] as List<dynamic>? ?? const <dynamic>[];
          setState(() {
            _applyRunConfigurationsList(list, selectId: cfgId, selectName: cfgName);
          });
        }
        await _startSelectedRunConfig();
      } catch (err) {
        if (mounted) {
          setState(() => _statusMessage = 'Flutter run failed: $err');
        }
      }
      return;
    }

    if (_activeSnapshot.language == 'java' || _activeSnapshot.path.endsWith('.java')) {
      final String javaKind = iconKind == 'run.main' ? 'main' : 'test';
      final String workDir = _currentWorkspaceDir ??
          (_activeSnapshot.path.isNotEmpty ? File(_activeSnapshot.path).parent.path : '');
      final Set<String> prevIds = _runConfigItems
          .map((Map<String, dynamic> c) => (c['id'] as String?) ?? '')
          .where((String id) => id.isNotEmpty)
          .toSet();
      if (!_layout.showBottom) {
        await _updateLayout(_layout.copyWith(showBottom: true));
      }
      if (widget.client.supportsStreamingRun) {
        await _startStreamingRun(<String, dynamic>{
          'kind': javaKind == 'test' ? 'java.test' : 'java.main',
          'dir': workDir,
          'path': _activeSnapshot.path,
          'target': targetName,
        });
        await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
        return;
      }
      setState(() {
        _bottomTab = 'run';
        _statusMessage = 'Running Java $javaKind "$targetName"…';
      });
      try {
        final dynamic res = await widget.client.dispatchCommand(
          'java.runTarget',
          <String, dynamic>{
            'dir': workDir,
            'path': _activeSnapshot.path,
            'target': targetName,
            'kind': javaKind,
          },
        );
        if (!mounted) return;
        await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
        if (mounted && res is Map<String, dynamic>) {
          final Map<String, dynamic>? r = res['result'] as Map<String, dynamic>?;
          final bool passed = r?['passed'] == true;
          final String out = (r?['output'] as String?) ?? '';
          final String errMsg = (r?['error'] as String?) ?? '';
          final List<String> lines = <String>[
            if (out.isNotEmpty) ...out.split('\n').take(40),
            if (errMsg.isNotEmpty) 'ERROR: $errMsg',
          ];
          setState(() {
            _statusMessage = '${passed ? 'PASS' : 'FAIL'}: Java $javaKind $targetName'
                '${lines.isNotEmpty ? '\n${lines.join('\n')}' : ''}';
          });
        }
      } catch (err) {
        await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
        if (mounted) {
          setState(() => _statusMessage = 'java.runTarget failed: $err');
        }
      }
      return;
    }

    final String kind = iconKind == 'run.main'
        ? 'go.main'
        : (iconKind == 'run.benchmark'
            ? 'go.benchmark'
            : (targetName.contains('/') ? 'go.subtest' : 'go.test'));
    String? workDir = _currentWorkspaceDir;
    final String activePath = _activeSnapshot.path;
    if (activePath.isNotEmpty) {
      final File f = File(activePath);
      if (f.existsSync()) {
        workDir = f.parent.path;
      }
    }
    final Set<String> prevIds = _runConfigItems
        .map((Map<String, dynamic> c) => (c['id'] as String?) ?? '')
        .where((String id) => id.isNotEmpty)
        .toSet();
    final Map<String, dynamic> params = <String, dynamic>{
      'target': targetName,
      'kind': kind,
      'package': '.',
      if (workDir != null && workDir.isNotEmpty) 'workingDir': workDir,
    };
    if (!_layout.showBottom) {
      await _updateLayout(_layout.copyWith(showBottom: true));
    }
    if (widget.client.supportsStreamingRun) {
      await _startStreamingRun(<String, dynamic>{
        'kind': kind,
        'target': targetName,
        'package': '.',
        if (workDir != null && workDir.isNotEmpty) 'dir': workDir,
      });
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      return;
    }
    setState(() {
      _bottomTab = 'run';
      _statusMessage = 'Running $kind "$targetName"…';
    });
    try {
      final dynamic res = await widget.client.dispatchCommand('go.runTarget', params);
      if (!mounted) return;
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      if (res is Map<String, dynamic> && mounted) {
        final bool passed = (res['passed'] as bool?) ?? false;
        final List<dynamic> lines = res['outputLines'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _statusMessage = '${passed ? 'PASS' : 'FAIL'}: ${res['command'] ?? targetName}\n'
              '${lines.take(40).join('\n')}';
        });
      }
    } catch (err) {
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      if (mounted) {
        setState(() => _statusMessage = 'go.runTarget failed: $err');
      }
    }
  }

  void _applyDebugInspectResult(dynamic inspRes, {dynamic startRes}) {
    final Map<String, dynamic>? startMap =
        startRes is Map<String, dynamic> ? startRes : null;
    final Map<String, dynamic>? inspMap =
        inspRes is Map<String, dynamic> ? inspRes : null;
    final Map<String, dynamic>? statusMap =
        (inspMap?['status'] is Map<String, dynamic>)
            ? inspMap!['status'] as Map<String, dynamic>
            : startMap;

    final bool attached = (inspMap?['attached'] as bool?) ??
        (startMap?['attached'] as bool?) ??
        (statusMap?['attached'] as bool?) ??
        false;
    final String adapter = (startMap?['adapter'] as String?) ??
        (statusMap?['adapter'] as String?) ??
        _debugAdapter;
    final String status = (startMap?['status'] as String?) ??
        (statusMap?['status'] as String?) ??
        (attached ? 'running' : 'idle');
    final String hint = (startMap?['installHint'] as String?) ??
        (statusMap?['installHint'] as String?) ??
        (startMap?['lastError'] as String?) ??
        '';
    final List<Map<String, dynamic>> goroutines =
        (inspMap?['goroutines'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
    final List<Map<String, dynamic>> frames =
        (inspMap?['frames'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
    final List<Map<String, dynamic>> locals =
        (inspMap?['locals'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
    final List<Map<String, dynamic>> watches =
        (inspMap?['watches'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
    final int activeTid = (inspMap?['activeThreadId'] as num?)?.toInt() ?? 0;
    final int activeFid = (inspMap?['activeFrameId'] as num?)?.toInt() ?? 0;

    setState(() {
      _debugAttached = attached;
      _debugAdapter = adapter;
      _debugStatusLabel = status;
      _debugInstallHint = hint;
      _debugGoroutines = goroutines;
      _debugFrames = frames;
      _debugLocals = locals;
      if (inspMap != null && inspMap.containsKey('watches')) {
        _debugWatches = watches;
      }
      _debugActiveThreadId = activeTid;
      _debugActiveFrameId = activeFid;
      _debugSummary = attached
          ? '$adapter: $status · ${goroutines.length} threads · ${frames.length} frames · ${locals.length} locals'
          : '$adapter: $status (attached: false)${hint.isNotEmpty ? ' · $hint' : ''}';
    });
  }

  Future<void> _refreshDebugState({int? threadId, int? frameId}) async {
    try {
      final dynamic inspRes = await widget.client.dispatchCommand(
        'debug.inspect',
        <String, dynamic>{
          if (threadId != null && threadId > 0) 'threadId': threadId,
          if (frameId != null && frameId > 0) 'frameId': frameId,
        },
      );
      if (!mounted) return;
      _applyDebugInspectResult(inspRes);
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _debugSummary = 'debug.inspect failed: $err');
      }
    }
  }

  Future<void> _stepDebugger(String action) async {
    try {
      final dynamic stepRes = await widget.client.dispatchCommand(
        'debug.step',
        <String, dynamic>{
          'action': action,
          if (_debugActiveThreadId > 0) 'threadId': _debugActiveThreadId,
        },
      );
      if (!mounted) return;
      final dynamic inspRes = await widget.client.dispatchCommand(
        'debug.inspect',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      _applyDebugInspectResult(inspRes, startRes: stepRes);
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'debug.step($action) failed: $err');
      }
    }
  }

  Future<void> _startDelveAndInspect() async {
    setState(() => _bottomTab = 'debug');
    await _updateLayout(_layout.copyWith(showBottom: true));
    try {
      final dynamic startRes = await widget.client.dispatchCommand(
        'debug.startDelve',
        <String, dynamic>{
          'mode': 'test',
          if (_currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty)
            'workingDir': _currentWorkspaceDir,
        },
      );
      final dynamic inspRes = await widget.client.dispatchCommand(
        'debug.inspect',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      _applyDebugInspectResult(inspRes, startRes: startRes);
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _debugSummary = 'debug.startDelve failed: $err');
      }
    }
  }

  Future<void> _startFlutterDebugAndInspect() async {
    setState(() => _bottomTab = 'debug');
    await _updateLayout(_layout.copyWith(showBottom: true));
    try {
      final dynamic startRes = await widget.client.dispatchCommand(
        'debug.startDart',
        <String, dynamic>{
          if (_currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty)
            'workingDir': _currentWorkspaceDir,
        },
      );
      final dynamic inspRes = await widget.client.dispatchCommand(
        'debug.inspect',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      _applyDebugInspectResult(inspRes, startRes: startRes);
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _debugSummary = 'debug.startDart failed: $err');
      }
    }
  }

  Future<void> _startJavaDebugAndInspect() async {
    setState(() => _bottomTab = 'debug');
    await _updateLayout(_layout.copyWith(showBottom: true));
    try {
      final dynamic startRes = await widget.client.dispatchCommand(
        'debug.startJava',
        <String, dynamic>{
          'mode': 'debug',
          if (_currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty)
            'workingDir': _currentWorkspaceDir,
        },
      );
      final dynamic inspRes = await widget.client.dispatchCommand(
        'debug.inspect',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      _applyDebugInspectResult(inspRes, startRes: startRes);
      await _refreshActiveSnapshot();
    } catch (err) {
      if (mounted) {
        setState(() => _debugSummary = 'debug.startJava failed: $err');
      }
    }
  }

  Future<void> _startSelectedRunConfig() async {
    final Map<String, dynamic>? activeCfg = _selectedRunConfigItem();
    if (activeCfg == null) {
      await _openEditRunConfigurationsDialog();
      return;
    }
    final String cfgId = (activeCfg['id'] as String?) ?? '';
    final String cfgName = (activeCfg['name'] as String?) ?? _selectedRunConfig;
    final String cfgKind = ((activeCfg['kind'] as String?) ?? '').toLowerCase();
    final String cfgDir = (activeCfg['workingDir'] as String?) ?? (_currentWorkspaceDir ?? '');
    final String cfgTarget = (activeCfg['target'] as String?) ?? '';
    final List<String> cfgArgs = (activeCfg['args'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<String>()
        .toList(growable: false);
    if (!_layout.showBottom) {
      await _updateLayout(_layout.copyWith(showBottom: true));
    }
    if (widget.client.supportsStreamingRun &&
        (cfgKind == 'go.test' ||
            cfgKind == 'go.binary' ||
            cfgKind == 'java.app' ||
            cfgKind == 'java.test' ||
            cfgKind == 'java.gradle')) {
      final String streamKind = cfgKind == 'go.binary'
          ? 'go.main'
          : (cfgKind == 'java.app' ? 'java.main' : cfgKind);
      await _startStreamingRun(<String, dynamic>{
        'kind': streamKind,
        if (cfgDir.isNotEmpty) 'dir': cfgDir,
        if (streamKind == 'java.gradle')
          'task': cfgTarget.isNotEmpty ? cfgTarget : 'build'
        else if (streamKind == 'go.test' && (cfgTarget.startsWith('./') || cfgTarget == '.'))
          'package': cfgTarget
        else if (cfgTarget.isNotEmpty)
          'target': cfgTarget,
        if (cfgArgs.isNotEmpty) 'args': cfgArgs,
      });
      return;
    }
    setState(() {
      _bottomTab = 'run';
      _statusMessage = 'Launching "$cfgName"…';
    });
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'run.startCompound',
        <String, dynamic>{
          if (cfgId.isNotEmpty) 'configId': cfgId,
          'configName': cfgName,
        },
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
              ? 'API Bridge: 0 Go <-> Flutter edges found in workspace'
              : 'API Bridge: ${edges.length} Go <-> Flutter edges';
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
      dynamic logRaw;
      try {
        logRaw =
            await widget.client.dispatchCommand('vcs.log', const <String, dynamic>{'limit': 40});
      } catch (_) {}
      dynamic branchesRaw;
      try {
        branchesRaw = await widget.client.dispatchCommand('vcs.branches', const <String, dynamic>{});
      } catch (_) {}
      dynamic remotesRaw;
      try {
        remotesRaw = await widget.client.dispatchCommand(
          'vcs.remotes',
          const <String, dynamic>{'action': 'list'},
        );
      } catch (_) {}
      dynamic stashesRaw;
      try {
        stashesRaw = await widget.client.dispatchCommand(
          'vcs.stashList',
          const <String, dynamic>{},
        );
      } catch (_) {}
      if (!mounted) return;
      String? nextSelectedPath = _gitSelectedFilePath;
      bool nextSelectedStaged = _gitSelectedFileStaged;
      setState(() {
        if (stashesRaw is Map<String, dynamic>) {
          final List<dynamic> sList = stashesRaw['stashes'] as List<dynamic>? ?? const <dynamic>[];
          _gitStashes = sList.whereType<Map<String, dynamic>>().toList(growable: false);
        }
        if (stRaw is Map<String, dynamic>) {
          _gitBranch = (stRaw['branch'] as String?) ?? '';
          _gitAhead = (stRaw['ahead'] as num?)?.toInt() ?? 0;
          _gitBehind = (stRaw['behind'] as num?)?.toInt() ?? 0;
          _gitIsRepo = (stRaw['isRepo'] as bool?) ?? false;
          _gitConflicts = (stRaw['conflicts'] as num?)?.toInt() ?? 0;
          final List<dynamic> list = stRaw['files'] as List<dynamic>? ?? const <dynamic>[];
          _gitFiles = list.whereType<Map<String, dynamic>>().toList(growable: false);
          _gitSummary = _gitIsRepo
              ? 'Git branch: $_gitBranch · ${_gitFiles.length} change(s) · $_gitConflicts conflict(s)'
              : 'Git: ${(stRaw['error'] as String?) ?? 'not a Git repository'}';
        }
        if (logRaw is Map<String, dynamic>) {
          final List<dynamic> commits = logRaw['commits'] as List<dynamic>? ?? const <dynamic>[];
          _gitCommits = commits.whereType<Map<String, dynamic>>().toList(growable: false);
        }
        if (branchesRaw is Map<String, dynamic>) {
          _gitMerging = (branchesRaw['merging'] as bool?) ?? false;
          final List<dynamic> blist = branchesRaw['branches'] as List<dynamic>? ?? const <dynamic>[];
          _gitBranches = blist.whereType<Map<String, dynamic>>().toList(growable: false);
        }
        if (remotesRaw is Map<String, dynamic>) {
          final List<dynamic> rlist = remotesRaw['remotes'] as List<dynamic>? ?? const <dynamic>[];
          _gitRemotes = rlist.whereType<Map<String, dynamic>>().toList(growable: false);
        } else if (!_gitIsRepo) {
          _gitRemotes = const <Map<String, dynamic>>[];
        }
        final bool stillPresent = nextSelectedPath != null &&
            _gitFiles.any(
              (Map<String, dynamic> f) =>
                  f['path'] == nextSelectedPath && (f['staged'] == true) == nextSelectedStaged,
            );
        if (!stillPresent) {
          if (_gitFiles.isNotEmpty) {
            final Map<String, dynamic> preferred = _gitFiles.firstWhere(
              (Map<String, dynamic> f) => f['status'] != 'conflict',
              orElse: () => _gitFiles.first,
            );
            nextSelectedPath = (preferred['path'] as String?) ?? '';
            nextSelectedStaged = preferred['staged'] == true;
          } else {
            nextSelectedPath = null;
            nextSelectedStaged = false;
            _gitSelectedDiffHunks = const <Map<String, dynamic>>[];
          }
        }
        _gitSelectedFilePath = nextSelectedPath;
        _gitSelectedFileStaged = nextSelectedStaged;
      });
      final String? loadPath = nextSelectedPath;
      if (loadPath != null && loadPath.isNotEmpty) {
        await _loadGitFileDiff(loadPath, nextSelectedStaged);
      }
      unawaited(_refreshGitGutterForActiveDoc());
    } catch (err) {
      if (mounted) {
        setState(() => _gitSummary = 'vcs.status failed: $err');
      }
    }
  }

  Future<void> _loadGitFileDiff(String path, bool staged) async {
    setState(() {
      _gitSelectedFilePath = path;
      _gitSelectedFileStaged = staged;
      _gitDiffLoading = true;
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.diff',
        <String, dynamic>{'path': path, 'staged': staged},
      );
      if (!mounted) return;
      if (_gitSelectedFilePath != path || _gitSelectedFileStaged != staged) return;
      final List<dynamic> hunks = raw is Map<String, dynamic>
          ? (raw['hunks'] as List<dynamic>? ?? const <dynamic>[])
          : const <dynamic>[];
      setState(() {
        _gitSelectedDiffHunks = hunks.whereType<Map<String, dynamic>>().toList(growable: false);
        _gitDiffLoading = false;
      });
    } catch (_) {
      if (mounted) {
        setState(() {
          _gitSelectedDiffHunks = const <Map<String, dynamic>>[];
          _gitDiffLoading = false;
        });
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

  Future<void> _stageAllGitFiles() async {
    final List<String> paths = _gitFiles
        .where((Map<String, dynamic> f) => f['status'] != 'conflict' && f['staged'] != true)
        .map((Map<String, dynamic> f) => (f['path'] as String?) ?? '')
        .where((String p) => p.isNotEmpty)
        .toList(growable: false);
    if (paths.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'vcs.stage',
        <String, dynamic>{'paths': paths, 'unstage': false},
      );
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Stage all failed: $err');
      }
    }
  }

  Future<void> _unstageAllGitFiles() async {
    final List<String> paths = _gitFiles
        .where((Map<String, dynamic> f) => f['status'] != 'conflict' && f['staged'] == true)
        .map((Map<String, dynamic> f) => (f['path'] as String?) ?? '')
        .where((String p) => p.isNotEmpty)
        .toList(growable: false);
    if (paths.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'vcs.stage',
        <String, dynamic>{'paths': paths, 'unstage': true},
      );
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Unstage all failed: $err');
      }
    }
  }

  Future<void> _stageGitHunk(String path, int hunkIndex) async {
    try {
      await widget.client.dispatchCommand(
        'vcs.stage',
        <String, dynamic>{'path': path, 'hunkIndex': hunkIndex},
      );
      if (mounted) {
        setState(() => _statusMessage = 'Staged hunk #${hunkIndex + 1} in $path');
      }
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Stage hunk failed: $err');
      }
    }
  }

  Future<void> _rollbackGitHunk(String path, int hunkIndex) async {
    try {
      await widget.client.dispatchCommand(
        'vcs.rollbackHunk',
        <String, dynamic>{'path': path, 'hunkIndex': hunkIndex},
      );
      if (mounted) {
        setState(() => _statusMessage = 'Rolled back hunk #${hunkIndex + 1} in $path');
      }
      await _refreshActiveSnapshot();
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Rollback hunk failed: $err');
      }
    }
  }

  Future<bool> _commitGitInline(String message) async {
    try {
      await _invokeCommand('vcs.commit', <String, dynamic>{'message': message});
      await _refreshGit();
      return true;
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Commit failed: $err');
      }
      return false;
    }
  }

  Future<void> _initGitRepository({String? initialBranch}) async {
    final String branch = (initialBranch ?? '').trim();
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.init',
        <String, dynamic>{if (branch.isNotEmpty) 'branch': branch},
      );
      final String createdBranch = (raw is Map<String, dynamic>
              ? (raw['branch'] as String?)
              : null) ??
          (branch.isNotEmpty ? branch : 'main');
      if (mounted) {
        setState(() {
          _gitIsRepo = true;
          _gitBranch = createdBranch;
          _statusMessage = 'Initialized Git repository on branch $createdBranch';
        });
      }
      await _refreshGitBranchHeader();
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.init failed: $err');
      }
    }
  }

  Future<void> _copyCurrentBottomOutput() async {
    final String text = _bottomTab == 'debug'
        ? _debugSummary
        : (_bottomTab == 'problems'
            ? _problemsSummary
            : (_bottomTab == 'polyglot'
                ? _polyglotSummary
                : (_activeStreamRun != null
                    ? _activeStreamRun!.toPlainText()
                    : _statusMessage)));
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    if (!mounted) return;
    _outputCopiedTimer?.cancel();
    setState(() => _outputCopied = true);
    _outputCopiedTimer = Timer(const Duration(milliseconds: 1600), () {
      if (mounted) {
        setState(() => _outputCopied = false);
      }
    });
  }

  Future<void> _openRemotesDialog({String? hintMessage}) async {
    await _refreshGitBranchHeader();
    if (!mounted) return;
    final MachTokens tokens = MachTokens.of(context);
    final bool hasOrigin = _gitRemotes.any((Map<String, dynamic> r) => r['name'] == 'origin');
    final TextEditingController nameCtrl =
        TextEditingController(text: hasOrigin ? '' : 'origin');
    final TextEditingController urlCtrl = TextEditingController();
    final FocusNode nameFocus = FocusNode();
    final FocusNode urlFocus = FocusNode();
    List<Map<String, dynamic>> remotes = List<Map<String, dynamic>>.from(_gitRemotes);
    String? editingName;
    String? errorMsg;
    bool busy = false;
    bool pushAfterClose = false;

    await showDialog<void>(
      context: context,
      builder: (BuildContext dialogCtx) {
        return StatefulBuilder(
          builder: (BuildContext ctx, StateSetter setDlgState) {
            Future<bool> saveRemote({bool andPush = false}) async {
              final String name = nameCtrl.text.trim();
              final String url = urlCtrl.text.trim();
              if (name.isEmpty || url.isEmpty) {
                setDlgState(() => errorMsg = 'Remote name and URL are required.');
                return false;
              }
              setDlgState(() {
                busy = true;
                errorMsg = null;
              });
              try {
                final bool exists = remotes.any((Map<String, dynamic> r) => r['name'] == name);
                final String action = (editingName == name || exists) ? 'set-url' : 'add';
                final dynamic raw = await widget.client.dispatchCommand(
                  'vcs.remotes',
                  <String, dynamic>{'action': action, 'name': name, 'url': url},
                );
                if (!dialogCtx.mounted) return false;
                final List<dynamic> next =
                    raw is Map<String, dynamic> ? (raw['remotes'] as List<dynamic>? ?? const <dynamic>[]) : const <dynamic>[];
                final List<Map<String, dynamic>> parsed =
                    next.whereType<Map<String, dynamic>>().toList(growable: false);
                if (mounted) {
                  setState(() {
                    _gitRemotes = parsed;
                    _statusMessage = action == 'add'
                        ? 'Added Git remote $name ($url)'
                        : 'Updated Git remote $name ($url)';
                  });
                }
                if (andPush) {
                  pushAfterClose = true;
                  Navigator.of(dialogCtx).pop();
                  return true;
                }
                setDlgState(() {
                  remotes = List<Map<String, dynamic>>.from(parsed);
                  editingName = null;
                  nameCtrl.clear();
                  urlCtrl.clear();
                  busy = false;
                });
                return true;
              } catch (err) {
                if (dialogCtx.mounted) {
                  setDlgState(() {
                    busy = false;
                    errorMsg = '$err';
                  });
                }
                return false;
              }
            }

            Future<void> removeRemote(String name) async {
              setDlgState(() {
                busy = true;
                errorMsg = null;
              });
              try {
                final dynamic raw = await widget.client.dispatchCommand(
                  'vcs.remotes',
                  <String, dynamic>{'action': 'remove', 'name': name},
                );
                if (!dialogCtx.mounted) return;
                final List<dynamic> next =
                    raw is Map<String, dynamic> ? (raw['remotes'] as List<dynamic>? ?? const <dynamic>[]) : const <dynamic>[];
                final List<Map<String, dynamic>> parsed =
                    next.whereType<Map<String, dynamic>>().toList(growable: false);
                if (mounted) {
                  setState(() {
                    _gitRemotes = parsed;
                    _statusMessage = 'Removed Git remote $name';
                  });
                }
                setDlgState(() {
                  remotes = List<Map<String, dynamic>>.from(parsed);
                  if (editingName == name) {
                    editingName = null;
                    nameCtrl.text = remotes.any((Map<String, dynamic> r) => r['name'] == 'origin')
                        ? ''
                        : 'origin';
                    urlCtrl.clear();
                  }
                  busy = false;
                });
              } catch (err) {
                if (dialogCtx.mounted) {
                  setDlgState(() {
                    busy = false;
                    errorMsg = '$err';
                  });
                }
              }
            }

            return Dialog(
              backgroundColor: tokens.panelBg,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(tokens.cornerRadius),
                side: BorderSide(color: tokens.borderSubtle),
              ),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 520),
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      Row(
                        children: <Widget>[
                          Icon(Icons.link, size: 17, color: tokens.accent),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Text(
                              'Manage Git Remotes',
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontSize: 14,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                          IconButton(
                            onPressed: busy ? null : () => Navigator.of(dialogCtx).pop(),
                            icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                            padding: EdgeInsets.zero,
                            constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                          ),
                        ],
                      ),
                      if (hintMessage != null && hintMessage.isNotEmpty) ...<Widget>[
                        const SizedBox(height: 8),
                        Text(
                          hintMessage,
                          style: TextStyle(color: tokens.accent, fontSize: 11.5),
                        ),
                      ],
                      const SizedBox(height: 10),
                      if (remotes.isEmpty)
                        Container(
                          padding: const EdgeInsets.all(10),
                          decoration: BoxDecoration(
                            color: tokens.canvasBg,
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            border: Border.all(color: tokens.borderSubtle),
                          ),
                          child: Text(
                            'No remotes configured yet. Add one below (for example: origin → git@github.com:user/repo.git).',
                            style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                          ),
                        )
                      else
                        ConstrainedBox(
                          constraints: const BoxConstraints(maxHeight: 160),
                          child: ListView.separated(
                            shrinkWrap: true,
                            itemCount: remotes.length,
                            separatorBuilder: (_, _) => const SizedBox(height: 4),
                            itemBuilder: (_, int idx) {
                              final Map<String, dynamic> r = remotes[idx];
                              final String rName = (r['name'] as String?) ?? '';
                              final String rUrl = (r['pushUrl'] as String?) ??
                                  (r['fetchUrl'] as String?) ??
                                  '';
                              return Container(
                                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                                decoration: BoxDecoration(
                                  color: tokens.canvasBg,
                                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                  border: Border.all(color: tokens.borderSubtle),
                                ),
                                child: Row(
                                  children: <Widget>[
                                    Container(
                                      padding: const EdgeInsets.symmetric(
                                          horizontal: 6, vertical: 2),
                                      decoration: BoxDecoration(
                                        color: tokens.accent.withValues(alpha: 0.14),
                                        borderRadius: BorderRadius.circular(4),
                                      ),
                                      child: Text(
                                        rName,
                                        style: TextStyle(
                                          color: tokens.accent,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 11,
                                          fontWeight: FontWeight.w600,
                                        ),
                                      ),
                                    ),
                                    const SizedBox(width: 8),
                                    Expanded(
                                      child: Text(
                                        rUrl,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: tokens.textPrimary,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 11,
                                        ),
                                      ),
                                    ),
                                    IconButton(
                                      tooltip: 'Edit $rName URL',
                                      padding: EdgeInsets.zero,
                                      constraints:
                                          const BoxConstraints(minWidth: 24, minHeight: 24),
                                      icon: Icon(Icons.edit_outlined,
                                          size: 14, color: tokens.textSecondary),
                                      onPressed: busy
                                          ? null
                                          : () => setDlgState(() {
                                                editingName = rName;
                                                nameCtrl.text = rName;
                                                urlCtrl.text = rUrl;
                                                urlFocus.requestFocus();
                                              }),
                                    ),
                                    IconButton(
                                      tooltip: 'Remove $rName',
                                      padding: EdgeInsets.zero,
                                      constraints:
                                          const BoxConstraints(minWidth: 24, minHeight: 24),
                                      icon: Icon(Icons.delete_outline,
                                          size: 14, color: tokens.errorRed),
                                      onPressed: busy ? null : () => removeRemote(rName),
                                    ),
                                  ],
                                ),
                              );
                            },
                          ),
                        ),
                      const SizedBox(height: 12),
                      Text(
                        editingName != null
                            ? 'Update Remote URL ($editingName)'
                            : 'Add Remote',
                        style: TextStyle(
                          color: tokens.textSecondary,
                          fontSize: 11,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 6),
                      Row(
                        children: <Widget>[
                          SizedBox(
                            width: 110,
                            child: Container(
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                              decoration: BoxDecoration(
                                color: tokens.canvasBg,
                                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                border: Border.all(color: tokens.borderSubtle),
                              ),
                              child: EditableText(
                                key: const Key('mach_remote_name_input'),
                                controller: nameCtrl,
                                focusNode: nameFocus,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 12,
                                ),
                                cursorColor: tokens.accent,
                                backgroundCursorColor: tokens.selectionBg,
                                onSubmitted: (_) => urlFocus.requestFocus(),
                              ),
                            ),
                          ),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Container(
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                              decoration: BoxDecoration(
                                color: tokens.canvasBg,
                                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                border: Border.all(color: tokens.borderSubtle),
                              ),
                              child: Stack(
                                alignment: Alignment.centerLeft,
                                children: <Widget>[
                                  ValueListenableBuilder<TextEditingValue>(
                                    valueListenable: urlCtrl,
                                    builder: (_, TextEditingValue v, _) => v.text.isEmpty
                                        ? Text(
                                            'git@github.com:user/repo.git or https://…',
                                            maxLines: 1,
                                            overflow: TextOverflow.ellipsis,
                                            style: TextStyle(
                                              color: tokens.textSecondary,
                                              fontFamily: kMachCodeFontFamily,
                                              fontSize: 11.5,
                                            ),
                                          )
                                        : const SizedBox.shrink(),
                                  ),
                                  EditableText(
                                    key: const Key('mach_remote_url_input'),
                                    controller: urlCtrl,
                                    focusNode: urlFocus,
                                    autofocus: !hasOrigin,
                                    style: TextStyle(
                                      color: tokens.textPrimary,
                                      fontFamily: kMachCodeFontFamily,
                                      fontSize: 12,
                                    ),
                                    cursorColor: tokens.accent,
                                    backgroundCursorColor: tokens.selectionBg,
                                    onSubmitted: (_) => saveRemote(),
                                  ),
                                ],
                              ),
                            ),
                          ),
                        ],
                      ),
                      if (errorMsg != null) ...<Widget>[
                        const SizedBox(height: 8),
                        Text(errorMsg!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
                      ],
                      const SizedBox(height: 14),
                      Wrap(
                        alignment: WrapAlignment.end,
                        spacing: 8,
                        runSpacing: 6,
                        children: <Widget>[
                          TextButton(
                            onPressed: busy ? null : () => Navigator.of(dialogCtx).pop(),
                            child: Text('Close', style: TextStyle(color: tokens.textSecondary)),
                          ),
                          OutlinedButton(
                            key: const Key('mach_remote_save_btn'),
                            style: OutlinedButton.styleFrom(
                              foregroundColor: tokens.textPrimary,
                              side: BorderSide(color: tokens.borderSubtle),
                            ),
                            onPressed: busy ? null : () => saveRemote(),
                            child: Text(editingName != null ? 'Update URL' : 'Add Remote'),
                          ),
                          ElevatedButton.icon(
                            key: const Key('mach_remote_save_and_push_btn'),
                            style: ElevatedButton.styleFrom(
                              backgroundColor: tokens.accent,
                              foregroundColor: tokens.canvasBg,
                            ),
                            onPressed: busy ? null : () => saveRemote(andPush: true),
                            icon: const Icon(Icons.north, size: 14),
                            label: Text(busy ? 'Saving…' : 'Save & Push…'),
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
      },
    );

    nameCtrl.dispose();
    urlCtrl.dispose();
    nameFocus.dispose();
    urlFocus.dispose();

    if (pushAfterClose && mounted) {
      await _openPushDialog();
    }
  }

  Future<void> _openPushDialog() async {
    await _refreshGitBranchHeader();
    if (!mounted) return;
    if (!_gitIsRepo) {
      setState(() => _statusMessage = 'Initialize a Git repository first before pushing.');
      return;
    }
    if (_gitRemotes.isEmpty) {
      await _openRemotesDialog(hintMessage: 'Add a Git remote (such as origin) before pushing.');
      return;
    }

    final MachTokens tokens = MachTokens.of(context);
    final String activeBranch = _gitBranch.isEmpty ? 'main' : _gitBranch;
    String selectedRemote = (_gitRemotes.first['name'] as String?) ?? 'origin';
    bool hasUpstream = false;
    for (final Map<String, dynamic> b in _gitBranches) {
      if (b['current'] == true && ((b['upstream'] as String?) ?? '').isNotEmpty) {
        hasUpstream = true;
        break;
      }
    }
    bool setUpstream = !hasUpstream;
    bool pushing = false;
    String? errorMsg;

    await showDialog<void>(
      context: context,
      builder: (BuildContext dialogCtx) {
        return StatefulBuilder(
          builder: (BuildContext ctx, StateSetter setDlgState) {
            Future<void> runPush() async {
              setDlgState(() {
                pushing = true;
                errorMsg = null;
              });
              try {
                final dynamic raw = await widget.client.dispatchCommand(
                  'vcs.push',
                  <String, dynamic>{
                    'remote': selectedRemote,
                    'branch': activeBranch,
                    'setUpstream': setUpstream,
                  },
                );
                if (!dialogCtx.mounted) return;
                final Map<String, dynamic>? res = raw is Map<String, dynamic>
                    ? raw['result'] as Map<String, dynamic>?
                    : null;
                final String summary = (res?['summary'] as String?) ??
                    'Pushed $activeBranch → $selectedRemote/$activeBranch';
                final String output = (res?['output'] as String?) ?? '';
                if (mounted) {
                  setState(() {
                    _statusMessage =
                        output.isNotEmpty ? '$summary\n$output' : summary;
                  });
                }
                Navigator.of(dialogCtx).pop();
                await _refreshGitBranchHeader();
                if (_bottomTab == 'git') {
                  await _refreshGit();
                }
              } catch (err) {
                if (dialogCtx.mounted) {
                  setDlgState(() {
                    pushing = false;
                    errorMsg = '$err';
                  });
                }
              }
            }

            return Dialog(
              backgroundColor: tokens.panelBg,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(tokens.cornerRadius),
                side: BorderSide(color: tokens.borderSubtle),
              ),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 460),
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      Row(
                        children: <Widget>[
                          Icon(Icons.north, size: 17, color: tokens.runGreen),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Text(
                              'Push Commits',
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontSize: 14,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                          TextButton.icon(
                            onPressed: pushing
                                ? null
                                : () {
                                    Navigator.of(dialogCtx).pop();
                                    _openRemotesDialog();
                                  },
                            style: TextButton.styleFrom(
                              foregroundColor: tokens.accent,
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 3),
                              minimumSize: Size.zero,
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            ),
                            icon: const Icon(Icons.link, size: 13),
                            label: const Text('Remotes…', style: TextStyle(fontSize: 11)),
                          ),
                        ],
                      ),
                      const SizedBox(height: 12),
                      Container(
                        padding: const EdgeInsets.all(10),
                        decoration: BoxDecoration(
                          color: tokens.canvasBg,
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          border: Border.all(color: tokens.borderSubtle),
                        ),
                        child: Row(
                          children: <Widget>[
                            Icon(Icons.account_tree_outlined, size: 14, color: tokens.accent),
                            const SizedBox(width: 6),
                            Expanded(
                              child: Text(
                                '$activeBranch  →  $selectedRemote/$activeBranch',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 12,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                      if (_gitRemotes.length > 1) ...<Widget>[
                        const SizedBox(height: 10),
                        Text(
                          'Target Remote',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                        ),
                        const SizedBox(height: 4),
                        Wrap(
                          spacing: 6,
                          runSpacing: 6,
                          children: <Widget>[
                            for (final Map<String, dynamic> r in _gitRemotes)
                              ChoiceChip(
                                label: Text(
                                  (r['name'] as String?) ?? '',
                                  style: TextStyle(
                                    color: selectedRemote == r['name']
                                        ? tokens.canvasBg
                                        : tokens.textPrimary,
                                    fontFamily: kMachCodeFontFamily,
                                    fontSize: 11,
                                  ),
                                ),
                                selected: selectedRemote == r['name'],
                                selectedColor: tokens.accent,
                                backgroundColor: tokens.canvasBg,
                                side: BorderSide(color: tokens.borderSubtle),
                                onSelected: pushing
                                    ? null
                                    : (_) => setDlgState(
                                          () => selectedRemote = (r['name'] as String?) ?? 'origin',
                                        ),
                              ),
                          ],
                        ),
                      ],
                      const SizedBox(height: 10),
                      InkWell(
                        borderRadius: BorderRadius.circular(4),
                        onTap: pushing
                            ? null
                            : () => setDlgState(() => setUpstream = !setUpstream),
                        child: Padding(
                          padding: const EdgeInsets.symmetric(vertical: 2),
                          child: Row(
                            children: <Widget>[
                              SizedBox(
                                width: 18,
                                height: 18,
                                child: Checkbox(
                                  value: setUpstream,
                                  activeColor: tokens.accent,
                                  checkColor: tokens.canvasBg,
                                  side: BorderSide(color: tokens.borderSubtle),
                                  onChanged: pushing
                                      ? null
                                      : (bool? v) =>
                                          setDlgState(() => setUpstream = v ?? false),
                                ),
                              ),
                              const SizedBox(width: 8),
                              Flexible(
                                child: Text(
                                  'Set upstream tracking (-u $selectedRemote/$activeBranch)',
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(color: tokens.textPrimary, fontSize: 11.5),
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                      if (errorMsg != null) ...<Widget>[
                        const SizedBox(height: 8),
                        SelectionArea(
                          child: Text(
                            errorMsg!,
                            style: TextStyle(
                              color: tokens.errorRed,
                              fontFamily: kMachCodeFontFamily,
                              fontSize: 11,
                            ),
                          ),
                        ),
                      ],
                      const SizedBox(height: 14),
                      Wrap(
                        alignment: WrapAlignment.end,
                        spacing: 8,
                        runSpacing: 6,
                        children: <Widget>[
                          TextButton(
                            onPressed: pushing ? null : () => Navigator.of(dialogCtx).pop(),
                            child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
                          ),
                          ElevatedButton.icon(
                            key: const Key('mach_push_confirm_btn'),
                            style: ElevatedButton.styleFrom(
                              backgroundColor: tokens.runGreen,
                              foregroundColor: tokens.canvasBg,
                            ),
                            onPressed: pushing ? null : runPush,
                            icon: const Icon(Icons.north, size: 14),
                            label: Text(pushing ? 'Pushing…' : 'Push'),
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
      },
    );
  }

  Future<void> _pullGitChanges() async {
    await _refreshGitBranchHeader();
    if (!mounted) return;
    if (_gitRemotes.isEmpty) {
      await _openRemotesDialog(hintMessage: 'Add a Git remote before pulling.');
      return;
    }
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.pull',
        const <String, dynamic>{},
      );
      final Map<String, dynamic>? res =
          raw is Map<String, dynamic> ? raw['result'] as Map<String, dynamic>? : null;
      final String summary = (res?['summary'] as String?) ?? 'Pulled from remote';
      final String output = (res?['output'] as String?) ?? '';
      if (mounted) {
        setState(() => _statusMessage = output.isNotEmpty ? '$summary\n$output' : summary);
      }
      await _refreshActiveSnapshot();
      await _refreshGitBranchHeader();
      if (_bottomTab == 'git') {
        await _refreshGit();
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.pull failed: $err');
      }
    }
  }

  Future<void> _fetchGitRemotes() async {
    await _refreshGitBranchHeader();
    if (!mounted) return;
    if (_gitRemotes.isEmpty) {
      await _openRemotesDialog(hintMessage: 'Add a Git remote before fetching.');
      return;
    }
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.fetch',
        const <String, dynamic>{'prune': true},
      );
      final Map<String, dynamic>? res =
          raw is Map<String, dynamic> ? raw['result'] as Map<String, dynamic>? : null;
      final String summary = (res?['summary'] as String?) ?? 'Fetched from remotes';
      final String output = (res?['output'] as String?) ?? '';
      if (mounted) {
        setState(() => _statusMessage = output.isNotEmpty ? '$summary\n$output' : summary);
      }
      await _refreshGitBranchHeader();
      if (_bottomTab == 'git') {
        await _refreshGit();
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.fetch failed: $err');
      }
    }
  }

  Future<void> _checkoutGitBranch(String branch, {required bool create}) async {
    try {
      await widget.client.dispatchCommand(
        'vcs.checkout',
        <String, dynamic>{'branch': branch, 'create': create},
      );
      if (mounted) {
        setState(
          () => _statusMessage =
              create ? 'Created and switched to branch $branch' : 'Switched to branch $branch',
        );
      }
      await _refreshActiveSnapshot();
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.checkout failed: $err');
      }
    }
  }

  Future<void> _mergeGitBranch(String sourceBranch) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.merge',
        <String, dynamic>{'branch': sourceBranch},
      );
      if (!mounted) return;
      final Map<String, dynamic>? res =
          raw is Map<String, dynamic> ? raw['result'] as Map<String, dynamic>? : null;
      final bool hasConflicts = res?['hasConflicts'] == true;
      final String summary = (res?['summary'] as String?) ?? 'Merged $sourceBranch';
      setState(() => _statusMessage = summary);
      await _refreshActiveSnapshot();
      await _refreshGit();
      if (hasConflicts && mounted) {
        await _openThreeWayMergeDialog();
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'vcs.merge failed: $err');
      }
    }
  }

  Future<void> _abortGitMerge() async {
    try {
      await widget.client.dispatchCommand(
        'vcs.merge',
        const <String, dynamic>{'abort': true},
      );
      if (mounted) {
        setState(() => _statusMessage = 'Aborted active Git merge');
      }
      await _refreshActiveSnapshot();
      await _refreshGit();
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'Abort merge failed: $err');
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
                        fontFamily: kMachCodeFontFamily,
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

  Terminal _createPtyTerminal(TerminalTabSession tab) {
    return Terminal(
      maxLines: 5000,
      mouseHandler: const MachTerminalMouseHandler(),
      onOutput: (String data) {
        unawaited(_writeTerminalRaw(tab, data));
      },
      onResize: (int width, int height, int pixelWidth, int pixelHeight) {
        unawaited(_resizeTerminalPty(tab, width, height));
      },
    );
  }

  void _ensureTerminalPollTimer() {
    _terminalPollTimer?.cancel();
    final TerminalTabSession? tab = _activeTerminalTab;
    if (tab == null || tab.sessionId.isEmpty || !widget.client.isConnectedToDaemon) {
      return;
    }
    _terminalPollTimer = Timer.periodic(
      Duration(milliseconds: tab.isPty ? 25 : 250),
      (_) {
        final TerminalTabSession? active = _activeTerminalTab;
        if (_bottomTab == 'terminal' && _layout.showBottom && active != null) {
          unawaited(_pollTerminalTab(active));
        }
      },
    );
  }

  Future<void> _writeTerminalRaw(TerminalTabSession tab, String data) async {
    if (data.isEmpty) return;
    if (tab.sessionId.isEmpty || !tab.running) {
      await _restartTerminalTab(tab);
    }
    if (tab.sessionId.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'terminal.write',
        <String, dynamic>{'sessionId': tab.sessionId, 'input': data},
      );
      unawaited(_pollTerminalTab(tab));
    } catch (_) {}
  }

  Future<void> _resizeTerminalPty(TerminalTabSession tab, int cols, int rows) async {
    final int clampedCols = cols.clamp(10, 500);
    final int clampedRows = rows.clamp(4, 200);
    if (clampedCols == tab.lastCols && clampedRows == tab.lastRows) return;
    tab.lastCols = clampedCols;
    tab.lastRows = clampedRows;
    if (tab.sessionId.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'terminal.resize',
        <String, dynamic>{
          'sessionId': tab.sessionId,
          'cols': clampedCols,
          'rows': clampedRows,
        },
      );
    } catch (_) {}
  }

  String _nextTerminalTabTitle(String shellName) {
    final String base = shellName.isEmpty ? 'sh' : shellName;
    final Set<String> used = _terminalTabs.map((TerminalTabSession t) => t.title).toSet();
    if (!used.contains(base)) return base;
    for (int n = 2; n <= 99; n++) {
      final String cand = '$base ($n)';
      if (!used.contains(cand)) return cand;
    }
    return '$base (${_terminalTabs.length + 1})';
  }

  Future<void> _openNewTerminalTab({String? workingDir}) async {
    if (!_layout.showBottom) {
      await _updateLayout(_layout.copyWith(showBottom: true));
    }
    if (mounted) {
      setState(() => _bottomTab = 'terminal');
    }
    final String dir = (workingDir != null && workingDir.isNotEmpty)
        ? workingDir
        : (_currentWorkspaceDir ?? '');
    try {
      final dynamic opened = await widget.client.dispatchCommand(
        'terminal.open',
        <String, dynamic>{
          if (dir.isNotEmpty) 'workingDir': dir,
          'cols': 120,
          'rows': 24,
        },
      );
      if (!mounted) return;
      if (opened is Map<String, dynamic>) {
        final bool isPty = opened['pty'] == true;
        final String shell = (opened['shell'] as String?) ?? 'sh';
        _terminalTabSeq++;
        final TerminalTabSession tab = TerminalTabSession(
          localId: 'term-tab-$_terminalTabSeq',
          title: _nextTerminalTabTitle(shell),
          sessionId: (opened['sessionId'] as String?) ?? '',
          shell: shell,
          workingDir: (opened['workingDir'] as String?) ?? dir,
          running: (opened['running'] as bool?) ?? true,
          isPty: isPty,
        );
        if (isPty) {
          tab.ptyTerminal = _createPtyTerminal(tab);
        }
        setState(() {
          _terminalTabs.add(tab);
          _activeTerminalIndex = _terminalTabs.length - 1;
        });
        await _pollTerminalTab(tab);
        _ensureTerminalPollTimer();
        if (mounted) {
          tab.focusNode.requestFocus();
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'terminal.open failed: $err');
      }
    }
  }

  void _selectTerminalTab(int index) {
    if (index < 0 || index >= _terminalTabs.length) return;
    setState(() => _activeTerminalIndex = index);
    final TerminalTabSession tab = _terminalTabs[index];
    unawaited(_pollTerminalTab(tab));
    _ensureTerminalPollTimer();
    tab.focusNode.requestFocus();
  }

  Future<void> _closeTerminalTab(int index) async {
    if (index < 0 || index >= _terminalTabs.length) return;
    final TerminalTabSession removed = _terminalTabs[index];
    final String prevId = removed.sessionId;
    setState(() {
      _terminalTabs.removeAt(index);
      if (_terminalTabs.isEmpty) {
        _activeTerminalIndex = 0;
      } else if (_activeTerminalIndex >= _terminalTabs.length) {
        _activeTerminalIndex = _terminalTabs.length - 1;
      }
    });
    removed.dispose();
    if (prevId.isNotEmpty) {
      try {
        await widget.client.dispatchCommand(
          'terminal.close',
          <String, dynamic>{'sessionId': prevId},
        );
      } catch (_) {}
    }
    _ensureTerminalPollTimer();
    final TerminalTabSession? next = _activeTerminalTab;
    if (next != null && mounted) {
      unawaited(_pollTerminalTab(next));
      next.focusNode.requestFocus();
    }
  }

  Future<void> _openOrRefreshTerminal() async {
    setState(() => _bottomTab = 'terminal');
    if (_terminalTabs.isEmpty) {
      await _openNewTerminalTab();
      return;
    }
    final TerminalTabSession? tab = _activeTerminalTab;
    if (tab != null) {
      await _pollTerminalTab(tab);
      _ensureTerminalPollTimer();
      if (mounted) {
        tab.focusNode.requestFocus();
      }
    }
  }

  Future<void> _restartTerminalTab(TerminalTabSession tab) async {
    final String prevId = tab.sessionId;
    final String dir = tab.workingDir.isNotEmpty ? tab.workingDir : (_currentWorkspaceDir ?? '');
    if (prevId.isNotEmpty) {
      try {
        await widget.client.dispatchCommand(
          'terminal.close',
          <String, dynamic>{'sessionId': prevId},
        );
      } catch (_) {}
    }
    try {
      final dynamic opened = await widget.client.dispatchCommand(
        'terminal.open',
        <String, dynamic>{
          if (dir.isNotEmpty) 'workingDir': dir,
          'cols': tab.lastCols,
          'rows': tab.lastRows,
        },
      );
      if (!mounted || opened is! Map<String, dynamic>) return;
      final bool isPty = opened['pty'] == true;
      setState(() {
        tab.sessionId = (opened['sessionId'] as String?) ?? '';
        tab.shell = (opened['shell'] as String?) ?? tab.shell;
        tab.workingDir = (opened['workingDir'] as String?) ?? dir;
        tab.running = (opened['running'] as bool?) ?? true;
        tab.isPty = isPty;
        tab.clearSince = 0;
        tab.rawOffset = 0;
        tab.sgrCarry = '';
        tab.lines = const <Map<String, dynamic>>[];
        tab.ptyTerminal = isPty ? _createPtyTerminal(tab) : null;
      });
      await _pollTerminalTab(tab);
      _ensureTerminalPollTimer();
      if (mounted) {
        tab.focusNode.requestFocus();
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'terminal.open failed: $err');
      }
    }
  }

  Future<void> _restartTerminalSession() async {
    final TerminalTabSession? tab = _activeTerminalTab;
    if (tab == null) {
      await _openNewTerminalTab();
      return;
    }
    await _restartTerminalTab(tab);
  }

  void _clearTerminalScreen() {
    final TerminalTabSession? tab = _activeTerminalTab;
    if (tab == null) return;
    int nextSince = tab.clearSince;
    for (final Map<String, dynamic> ln in tab.lines) {
      final int idx = (ln['index'] as num?)?.toInt() ?? 0;
      if (idx + 1 > nextSince) {
        nextSince = idx + 1;
      }
    }
    if (tab.isPty && tab.ptyTerminal != null) {
      tab.ptyTerminal!.eraseDisplay();
      tab.ptyTerminal!.setCursor(0, 0);
      unawaited(_writeTerminalRaw(tab, '\x0c'));
    }
    setState(() {
      tab.clearSince = nextSince;
      tab.lines = const <Map<String, dynamic>>[];
    });
  }

  Future<void> _interruptTerminal() async {
    final TerminalTabSession? tab = _activeTerminalTab;
    if (tab == null) return;
    tab.inputController.clear();
    if (tab.sessionId.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'terminal.write',
        <String, dynamic>{'sessionId': tab.sessionId, 'input': '\x03'},
      );
      await _pollTerminalTab(tab);
    } catch (_) {}
  }

  Future<void> _pollTerminalTab(TerminalTabSession tab) async {
    if (tab.sessionId.isEmpty || tab.pollInFlight) return;
    tab.pollInFlight = true;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'terminal.read',
        <String, dynamic>{
          'sessionId': tab.sessionId,
          'since': tab.clearSince,
          if (tab.isPty) 'rawSince': tab.rawOffset,
        },
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final Map<String, dynamic>? info = raw['info'] as Map<String, dynamic>?;
      final List<dynamic> lines = raw['lines'] as List<dynamic>? ?? const <dynamic>[];
      final String rawB64 = (raw['rawBase64'] as String?) ?? '';
      final int? nextRawOffset = (raw['rawOffset'] as num?)?.toInt();

      if (tab.isPty && tab.ptyTerminal != null && rawB64.isNotEmpty) {
        try {
          final List<int> bytes = base64Decode(rawB64);
          final String decoded = utf8.decode(bytes, allowMalformed: true);
          if (decoded.isNotEmpty) {
            final (String cleaned, String carry) =
                normalizePtyEscapeSequences(decoded, carry: tab.sgrCarry);
            tab.sgrCarry = carry;
            if (cleaned.isNotEmpty) {
              tab.ptyTerminal!.write(cleaned);
            }
          }
        } catch (_) {}
      }
      if (nextRawOffset != null && nextRawOffset > tab.rawOffset) {
        tab.rawOffset = nextRawOffset;
      }

      final List<Map<String, dynamic>> nextLines =
          lines.whereType<Map<String, dynamic>>().toList(growable: false);
      final String nextShell = (info?['shell'] as String?) ?? tab.shell;
      final String nextWd = (info?['workingDir'] as String?) ?? '';
      final bool nextRunning = (info?['running'] as bool?) ?? tab.running;

      final bool metaChanged = nextShell != tab.shell ||
          (nextWd.isNotEmpty && nextWd != tab.workingDir) ||
          nextRunning != tab.running ||
          nextLines.length != tab.lines.length;
      if (!tab.isPty || metaChanged) {
        setState(() {
          tab.shell = nextShell;
          if (nextWd.isNotEmpty) tab.workingDir = nextWd;
          tab.running = nextRunning;
          tab.lines = nextLines;
        });
      }
    } catch (_) {
    } finally {
      tab.pollInFlight = false;
    }
  }

  Future<void> _submitTerminalCommand() async {
    final TerminalTabSession? tab = _activeTerminalTab;
    if (tab == null) {
      await _openNewTerminalTab();
      return;
    }
    final String cmd = tab.inputController.text.trim();
    if (cmd.isEmpty) return;
    tab.inputController.clear();
    if (tab.history.isEmpty || tab.history.last != cmd) {
      tab.history.add(cmd);
      if (tab.history.length > 200) {
        tab.history.removeAt(0);
      }
    }
    if (cmd == 'clear' || cmd == 'cls') {
      _clearTerminalScreen();
      return;
    }
    if (tab.sessionId.isEmpty || !tab.running) {
      await _restartTerminalTab(tab);
    }
    if (tab.sessionId.isEmpty) return;
    try {
      await widget.client.dispatchCommand(
        'terminal.write',
        <String, dynamic>{'sessionId': tab.sessionId, 'input': '$cmd\n'},
      );
      await _pollTerminalTab(tab);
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
          if (_currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty)
            'workingDir': _currentWorkspaceDir,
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
          if (_currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty)
            'workingDir': _currentWorkspaceDir,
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
          _lastHttpResponse = resp;
          _dbTables = const <Map<String, dynamic>>[];
          _toolsSummary =
              'HTTP ${resp['status'] ?? resp['statusCode'] ?? ''} (${resp['durationMs'] ?? 0} ms) · ${resp['body'] ?? ''}';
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
          _lastHttpResponse = null;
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
        final List<Map<String, dynamic>> typed =
            list.whereType<Map<String, dynamic>>().toList(growable: false);
        final String details = typed
            .take(12)
            .map((Map<String, dynamic> p) =>
                '${p['severity']}: ${p['path']}:${p['line']}:${p['col']} — ${p['message']}')
            .join('\n');
        setState(() {
          _problemItems = typed;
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
    final double tabFont = (_uiFontSize - 1.5).clamp(11.5, 17.0);
    Widget bottomTabButton({
      Key? key,
      required String label,
      required bool active,
      required VoidCallback onTap,
      bool alertDot = false,
    }) {
      return InkWell(
        key: key,
        onTap: onTap,
        borderRadius: BorderRadius.circular(4),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 4),
          decoration: BoxDecoration(
            border: Border(
              bottom: BorderSide(
                color: active ? tokens.accent : Colors.transparent,
                width: 2.0,
              ),
            ),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Text(
                label,
                style: TextStyle(
                  color: active
                      ? tokens.textPrimary
                      : (alertDot ? tokens.errorRed : tokens.textSecondary),
                  fontSize: tabFont,
                  fontWeight: active ? FontWeight.w600 : FontWeight.w500,
                ),
              ),
              if (alertDot) ...<Widget>[
                const SizedBox(width: 4),
                Container(
                  width: 6,
                  height: 6,
                  decoration: BoxDecoration(
                    color: tokens.errorRed,
                    shape: BoxShape.circle,
                  ),
                ),
              ],
            ],
          ),
        ),
      );
    }

    return Container(
      height: height ?? _layout.bottomHeight,
      margin: const EdgeInsets.fromLTRB(6, 0, 6, 6),
      padding: const EdgeInsets.fromLTRB(10, 6, 10, 8),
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
                      bottomTabButton(
                        label: 'RUN · OUTPUT',
                        active: _bottomTab == 'run',
                        onTap: () => setState(() => _bottomTab = 'run'),
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        label: 'PROBLEMS',
                        active: _bottomTab == 'problems',
                        onTap: _refreshProblems,
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        key: const Key('mach_bottom_tab_usages'),
                        label: _usagesCount > 0 ? 'USAGES ($_usagesCount)' : 'USAGES',
                        active: _bottomTab == 'usages',
                        onTap: () => setState(() => _bottomTab = 'usages'),
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        label: 'DEBUG',
                        active: _bottomTab == 'debug',
                        onTap: () => setState(() => _bottomTab = 'debug'),
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        label: 'BRIDGE',
                        active: _bottomTab == 'polyglot',
                        onTap: _refreshPolyglotGraph,
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        label: 'GIT',
                        active: _bottomTab == 'git',
                        alertDot: _gitConflicts > 0,
                        onTap: _refreshGit,
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        label: 'TERMINAL',
                        active: _bottomTab == 'terminal',
                        onTap: _openOrRefreshTerminal,
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        label: 'PROFILER',
                        active: _bottomTab == 'profiler',
                        onTap: () => setState(() => _bottomTab = 'profiler'),
                      ),
                      const SizedBox(width: 4),
                      bottomTabButton(
                        label: 'HTTP / DB',
                        active: _bottomTab == 'tools',
                        onTap: () => setState(() => _bottomTab = 'tools'),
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
              if (_bottomTab == 'terminal') ...<Widget>[
                if (!(_activeTerminalTab?.isPty ?? false))
                  InkWell(
                    onTap: _submitTerminalCommand,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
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
                IconButton(
                  tooltip: 'New Terminal Tab (Ctrl+Shift+T)',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.add, size: 15, color: tokens.accent),
                  onPressed: _openNewTerminalTab,
                ),
                IconButton(
                  tooltip: 'Clear Terminal (Ctrl+L)',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.delete_sweep_outlined, size: 15, color: tokens.textSecondary),
                  onPressed: _clearTerminalScreen,
                ),
                IconButton(
                  tooltip: 'Restart Shell Session',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(Icons.refresh, size: 14, color: tokens.textSecondary),
                  onPressed: _restartTerminalSession,
                ),
              ],
              if (_bottomTab == 'run' &&
                  (_statusMessage.contains('not found') ||
                      _statusMessage.contains('SDKs & Build Tools') ||
                      _statusMessage.contains('required Java tool')))
                Padding(
                  padding: const EdgeInsets.only(right: 6),
                  child: TextButton.icon(
                    key: const Key('mach_output_setup_sdks_btn'),
                    style: TextButton.styleFrom(
                      backgroundColor: tokens.accent.withValues(alpha: 0.16),
                      foregroundColor: tokens.accent,
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                      minimumSize: const Size(0, 22),
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    ),
                    onPressed: () => _openSettingsDialog(initialSection: 'sdks'),
                    icon: const Icon(Icons.build_circle_outlined, size: 13),
                    label: const Text(
                      'Setup SDKs…',
                      style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
                    ),
                  ),
                ),
              if (_bottomTab == 'run' ||
                  _bottomTab == 'debug' ||
                  _bottomTab == 'problems' ||
                  _bottomTab == 'polyglot')
                IconButton(
                  key: const Key('mach_copy_output_btn'),
                  tooltip: _outputCopied ? 'Copied to Clipboard' : 'Copy Output',
                  padding: EdgeInsets.zero,
                  style: IconButton.styleFrom(
                    minimumSize: const Size(24, 24),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                  icon: Icon(
                    _outputCopied ? Icons.check : Icons.copy_outlined,
                    size: 14,
                    color: _outputCopied ? tokens.runGreen : tokens.textSecondary,
                  ),
                  onPressed: _copyCurrentBottomOutput,
                ),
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
              IconButton(
                tooltip: 'Collapse Bottom Island (Alt+4)',
                padding: EdgeInsets.zero,
                style: IconButton.styleFrom(
                  minimumSize: const Size(24, 24),
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                icon: Icon(Icons.keyboard_arrow_down, size: 16, color: tokens.textSecondary),
                onPressed: () => _invokeCommand('window.toggleRunDock'),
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
      return MachProfilerPanel(
        summary: _profilerSummary,
        flameFrames: _flameFrames,
        timelineFrames: _timelineFrames,
        onJumpToLocation: (String path, int line) {
          _recordNavLocation();
          unawaited(_jumpToProblem(<String, dynamic>{'path': path, 'line': line, 'col': 1}));
        },
      );
    }
    if (_bottomTab == 'tools') {
      return MachToolsPanel(
        summary: _toolsSummary,
        httpResponse: _lastHttpResponse,
        dbTables: _dbTables,
        onRunHttp: () => unawaited(_runSampleHTTPRequest()),
        onInspectDb: () => unawaited(_inspectDBSchema()),
      );
    }
    if (_bottomTab == 'git') {
      return MachVcsPanel(
        branch: _gitBranch,
        ahead: _gitAhead,
        behind: _gitBehind,
        isRepo: _gitIsRepo,
        isMerging: _gitMerging,
        summary: _gitSummary,
        files: _gitFiles,
        commits: _gitCommits,
        branches: _gitBranches,
        selectedFilePath: _gitSelectedFilePath,
        selectedFileStaged: _gitSelectedFileStaged,
        selectedDiffHunks: _gitSelectedDiffHunks,
        diffLoading: _gitDiffLoading,
        onRefresh: _refreshGit,
        onSelectFile: _loadGitFileDiff,
        onOpenFile: (String relPath) {
          final String target = (_currentWorkspaceDir != null &&
                  _currentWorkspaceDir!.isNotEmpty &&
                  !relPath.startsWith('/'))
              ? '$_currentWorkspaceDir/$relPath'
              : relPath;
          unawaited(_openWorkspaceFile(target));
        },
        onToggleStageFile: _toggleStageFile,
        onStageAll: _stageAllGitFiles,
        onUnstageAll: _unstageAllGitFiles,
        onStageHunk: _stageGitHunk,
        onRollbackHunk: _rollbackGitHunk,
        onCommitInline: _commitGitInline,
        onOpenThreeWayMerge: _openThreeWayMergeDialog,
        onCheckoutBranch: _checkoutGitBranch,
        onMergeBranch: _mergeGitBranch,
        onAbortMerge: _abortGitMerge,
        onInitRepo: () => _initGitRepository(initialBranch: 'main'),
        remotes: _gitRemotes,
        onManageRemotes: _openRemotesDialog,
        onPush: _openPushDialog,
        onPull: _pullGitChanges,
        onFetch: _fetchGitRemotes,
        stashes: _gitStashes,
        onStashSave: _stashGitSave,
        onStashPop: _stashGitPop,
        onStashDrop: _stashGitDrop,
        onOpenSideBySideDiff: (String p, bool st) => unawaited(_openSideBySideDiff(p, st)),
      );
    }
    if (_bottomTab == 'usages') {
      return _buildUsagesBottomPanel(tokens);
    }
    if (_bottomTab == 'terminal') {
      return MachTerminalPanel(
        tabs: _terminalTabs,
        activeIndex: _activeTerminalIndex,
        splitIndex: _splitTerminalIndex,
        fontLigatures: _fontLigatures,
        fontSize: (_editorFontSize - 0.5).clamp(11.5, 26.0),
        uiFontSize: _uiFontSize,
        onSelectTab: _selectTerminalTab,
        onNewTab: () => unawaited(_openNewTerminalTab()),
        onCloseTab: (int i) => unawaited(_closeTerminalTab(i)),
        onSplitTerminal: () => unawaited(_splitTerminalSession()),
        onCloseSplitTerminal: _closeSplitTerminal,
        onSubmitCommand: _submitTerminalCommand,
        onOpenStackLink: _openTerminalStackLink,
        onClear: _clearTerminalScreen,
        onInterrupt: _interruptTerminal,
        onRestart: _restartTerminalSession,
      );
    }
    if (_bottomTab == 'polyglot') {
      if (_polyglotEdges.isEmpty) {
        return SelectionArea(
          child: SingleChildScrollView(
            child: SizedBox(
              width: double.infinity,
              child: Text(
                _polyglotSummary,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 12,
                ),
              ),
            ),
          ),
        );
      }
      return SelectionArea(
        child: ListView.builder(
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
                  setState(() => _statusMessage = 'Bridge edge [$kind] $contract -> $goPath:$goLine');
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
                    fontFamily: kMachCodeFontFamily,
                    fontSize: 11.5,
                  ),
                ),
              ),
            );
          },
        ),
      );
    }
    if (_bottomTab == 'problems') {
      if (_problemItems.isEmpty) {
        return SelectionArea(
          child: SingleChildScrollView(
            child: SizedBox(
              width: double.infinity,
              child: Text(
                _problemsSummary,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 12,
                ),
              ),
            ),
          ),
        );
      }
      return SelectionArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Text(
              _problemsSummary.split('\n').first,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: tokens.textSecondary, fontSize: 11),
            ),
            const SizedBox(height: 4),
            Expanded(
              child: ListView.builder(
                itemCount: _problemItems.length,
                itemBuilder: (BuildContext ctx, int idx) {
                  final Map<String, dynamic> p = _problemItems[idx];
                  final String sev = (p['severity'] as String?) ?? 'error';
                  final String path = (p['path'] as String?) ?? '';
                  final int line = (p['line'] as num?)?.toInt() ?? 1;
                  final int col = (p['col'] as num?)?.toInt() ?? 1;
                  final String msg = (p['message'] as String?) ?? '';
                  return InkWell(
                    onTap: () => _jumpToProblem(p),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(vertical: 2),
                      child: Row(
                        children: <Widget>[
                          Icon(
                            sev == 'error' ? Icons.error_outline : Icons.warning_amber_outlined,
                            size: 13,
                            color: sev == 'error' ? tokens.errorRed : tokens.syntaxFunction,
                          ),
                          const SizedBox(width: 6),
                          Expanded(
                            child: Text(
                              '$path:$line:$col — $msg',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontFamily: kMachCodeFontFamily,
                                fontSize: 11.5,
                              ),
                            ),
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
    if (_bottomTab == 'run') {
      return MachRunOutputPanel(
        streamRun: _activeStreamRun,
        fallbackText: _statusMessage,
        onStop: () => unawaited(_stopStreamingRun()),
        onRerun: () => unawaited(_rerunLastStreamingRun()),
        onRerunFailed: (List<TestNodeDto> failed) =>
            unawaited(_rerunFailedStreamingTests(failed)),
        onJumpToStackLink: (String path, int line, int col) =>
            unawaited(_jumpToRunStackLink(path, line, col)),
        onOpenSdkSettings: () => unawaited(_openSettingsDialog(initialSection: 'sdks')),
      );
    }
    if (_bottomTab == 'debug') {
      return MachDebugPanel(
        client: widget.client,
        attached: _debugAttached,
        adapter: _debugAdapter,
        statusLabel: _debugStatusLabel,
        installHint: _debugInstallHint,
        goroutines: _debugGoroutines,
        frames: _debugFrames,
        locals: _debugLocals,
        watches: _debugWatches,
        activeThreadId: _debugActiveThreadId,
        activeFrameId: _debugActiveFrameId,
        evalFocusNode: _debugEvalFocusNode,
        onStartGo: () => unawaited(_startDelveAndInspect()),
        onStartFlutter: () => unawaited(_startFlutterDebugAndInspect()),
        onStartJava: () => unawaited(_startJavaDebugAndInspect()),
        onStep: (String action) => unawaited(_stepDebugger(action)),
        onRefresh: () => unawaited(_refreshDebugState()),
        onSelectThread: (int tid) => unawaited(_refreshDebugState(threadId: tid)),
        onSelectFrame: (int fid) => unawaited(
          _refreshDebugState(threadId: _debugActiveThreadId, frameId: fid),
        ),
        onJumpToLocation: (String path, int line) {
          _recordNavLocation();
          unawaited(_jumpToProblem(<String, dynamic>{'path': path, 'line': line, 'col': 1}));
        },
        onWatchesChanged: (List<Map<String, dynamic>> next) {
          setState(() => _debugWatches = next);
        },
      );
    }
    final String bodyText = _debugSummary;
    return SelectionArea(
      key: const Key('mach_output_selectable_text'),
      child: SingleChildScrollView(
        child: SizedBox(
          width: double.infinity,
          child: Text(
            bodyText,
            style: TextStyle(
              color: tokens.textPrimary,
              fontFamily: kMachCodeFontFamily,
              fontSize: 12,
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildUsagesBottomPanel(MachTokens tokens) {
    if (_usageFileGroups.isEmpty) {
      return Center(
        key: const Key('mach_usages_panel'),
        child: Text(
          _usagesSymbol.isEmpty
              ? 'Place caret on a symbol and press Alt+F7 (or right-click → Find Usages).'
              : 'No usages found for "$_usagesSymbol".',
          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
        ),
      );
    }
    return Column(
      key: const Key('mach_usages_panel'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
          decoration: BoxDecoration(
            color: tokens.headerBg,
            border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
          ),
          child: Row(
            children: <Widget>[
              Icon(Icons.travel_explore, size: 13, color: tokens.accent),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  'Usages of "$_usagesSymbol" — $_usagesCount hit${_usagesCount == 1 ? '' : 's'} in ${_usageFileGroups.length} file${_usageFileGroups.length == 1 ? '' : 's'} ($_usagesSource)',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontSize: 11.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              InkWell(
                onTap: () => unawaited(_findUsagesAtCaret(symbol: _usagesSymbol)),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                  child: Icon(Icons.refresh, size: 13, color: tokens.textSecondary),
                ),
              ),
            ],
          ),
        ),
        Expanded(
          child: ListView.builder(
            itemCount: _usageFileGroups.length,
            itemBuilder: (BuildContext ctx, int gIdx) {
              final Map<String, dynamic> grp = _usageFileGroups[gIdx];
              final String path = (grp['path'] as String?) ?? '';
              final String relPath = (grp['relPath'] as String?) ?? path;
              final List<Map<String, dynamic>> items =
                  (grp['usages'] as List<dynamic>? ?? const <dynamic>[])
                      .whereType<Map<String, dynamic>>()
                      .toList(growable: false);
              return Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                    color: tokens.headerBg.withValues(alpha: 0.65),
                    child: Row(
                      children: <Widget>[
                        Icon(Icons.description_outlined, size: 12, color: tokens.accent),
                        const SizedBox(width: 5),
                        Expanded(
                          child: Text(
                            relPath,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: tokens.accent,
                              fontFamily: kMachCodeFontFamily,
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        Text(
                          '${items.length}',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                        ),
                      ],
                    ),
                  ),
                  for (final Map<String, dynamic> u in items)
                    InkWell(
                      key: Key('mach_usage_row_${relPath}_${u['line']}'),
                      onTap: () => unawaited(
                        _jumpToProblem(<String, dynamic>{
                          'path': path,
                          'line': u['line'] ?? 1,
                          'col': u['column'] ?? 1,
                        }),
                      ),
                      child: Padding(
                        padding: const EdgeInsets.fromLTRB(22, 3, 8, 3),
                        child: Row(
                          children: <Widget>[
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                              decoration: BoxDecoration(
                                color: (u['kind'] == 'definition'
                                        ? tokens.runGreen
                                        : tokens.accent)
                                    .withValues(alpha: 0.14),
                                borderRadius: BorderRadius.circular(3),
                              ),
                              child: Text(
                                u['kind'] == 'definition' ? 'DEF' : 'USE',
                                style: TextStyle(
                                  color: u['kind'] == 'definition'
                                      ? tokens.runGreen
                                      : tokens.accent,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 9.5,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                            ),
                            const SizedBox(width: 6),
                            Text(
                              'L${u['line']}:${u['column']}',
                              style: TextStyle(
                                color: tokens.textSecondary,
                                fontFamily: kMachCodeFontFamily,
                                fontSize: 10.5,
                              ),
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: Text(
                                (u['preview'] as String?) ?? '',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 11.5,
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                ],
              );
            },
          ),
        ),
      ],
    );
  }

  Future<void> _startStreamingRun(Map<String, dynamic> params) async {
    _streamRunPollTimer?.cancel();
    if (!_layout.showBottom) {
      await _updateLayout(_layout.copyWith(showBottom: true));
    }
    if (mounted) {
      setState(() {
        _bottomTab = 'run';
        _statusMessage = 'Starting live run…';
      });
    }
    try {
      final dynamic raw = await widget.client.dispatchCommand('run.start', params);
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final StreamRunState next = StreamRunState.fromStart(raw, launchParams: params);
        setState(() {
          _activeStreamRun = next;
          _statusMessage = next.toPlainText();
        });
        if (next.running) {
          _streamRunPollTimer = Timer.periodic(
            const Duration(milliseconds: 60),
            (_) => unawaited(_pollStreamingRun()),
          );
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'run.start failed: $err');
      }
    }
  }

  Future<void> _pollStreamingRun() async {
    final StreamRunState? cur = _activeStreamRun;
    if (!mounted || cur == null || !cur.running || _streamRunPollInFlight) {
      if (cur == null || !cur.running) {
        _streamRunPollTimer?.cancel();
      }
      return;
    }
    _streamRunPollInFlight = true;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'run.poll',
        <String, dynamic>{'runId': cur.runId, 'since': cur.lineCount},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      final StreamRunState? latest = _activeStreamRun;
      if (latest == null || latest.runId != cur.runId) return;
      final StreamRunState merged = latest.mergePoll(raw);
      if (!merged.running) {
        _streamRunPollTimer?.cancel();
      }
      setState(() {
        _activeStreamRun = merged;
        _statusMessage = merged.toPlainText();
      });
    } catch (_) {
      _streamRunPollTimer?.cancel();
    } finally {
      _streamRunPollInFlight = false;
    }
  }

  Future<void> _stopStreamingRun() async {
    final StreamRunState? cur = _activeStreamRun;
    if (cur == null || cur.runId.isEmpty) return;
    _streamRunPollTimer?.cancel();
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'run.stop',
        <String, dynamic>{'runId': cur.runId},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final StreamRunState merged = cur.mergePoll(raw);
        setState(() {
          _activeStreamRun = merged;
          _statusMessage = merged.toPlainText();
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'run.stop failed: $err');
      }
    }
  }

  Future<void> _rerunLastStreamingRun() async {
    final StreamRunState? cur = _activeStreamRun;
    if (cur == null || cur.launchParams.isEmpty) return;
    await _startStreamingRun(cur.launchParams);
  }

  Future<void> _rerunFailedStreamingTests(List<TestNodeDto> failedTests) async {
    final StreamRunState? cur = _activeStreamRun;
    if (cur == null || failedTests.isEmpty) return;
    // Prefer leaf failed test nodes (exclude parents whose children also failed).
    final Set<String> parentIds = failedTests
        .map((TestNodeDto t) => t.parentId)
        .where((String p) => p.isNotEmpty)
        .toSet();
    final List<TestNodeDto> leaves = failedTests
        .where((TestNodeDto t) => !parentIds.contains(t.id))
        .toList(growable: false);
    final List<TestNodeDto> chosen = leaves.isNotEmpty ? leaves : failedTests;
    final Map<String, dynamic> nextParams = Map<String, dynamic>.from(cur.launchParams);
    if (cur.kind.startsWith('go')) {
      final String pattern = chosen.map((TestNodeDto t) => t.fullTestName).join('|');
      nextParams['kind'] = 'go.test';
      nextParams['target'] = chosen.length == 1 ? chosen.first.fullTestName : '($pattern)';
    } else {
      nextParams['kind'] = 'java.test';
      nextParams['target'] = chosen.first.fullTestName;
    }
    await _startStreamingRun(nextParams);
  }

  Future<void> _jumpToRunStackLink(String path, int line, int col) async {
    if (path.isEmpty) return;
    String resolved = path;
    final String? wsDir = _currentWorkspaceDir;
    if (!File(resolved).existsSync() && wsDir != null && wsDir.isNotEmpty) {
      final String candidate = '$wsDir/$path';
      if (File(candidate).existsSync()) {
        resolved = candidate;
      }
    }
    await _openWorkspaceFile(resolved);
    if (line > 1 && mounted) {
      try {
        await widget.client.dispatchCommand(
          'editor.goToLine',
          <String, dynamic>{'docId': _activeSnapshot.docId, 'line': line},
        );
        await _refreshActiveSnapshot();
      } catch (_) {}
    }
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

  void _extractFacetsFromWorkspacePayload(Map<String, dynamic> payload) {
    final Set<String> found = <String>{};
    final dynamic ws = payload['workspace'];
    final List<dynamic> modules =
        (ws is Map<String, dynamic> ? ws['modules'] : payload['modules']) as List<dynamic>? ??
            const <dynamic>[];
    for (final dynamic mod in modules) {
      if (mod is! Map<String, dynamic>) continue;
      final List<dynamic> facets = mod['facets'] as List<dynamic>? ?? const <dynamic>[];
      for (final dynamic f in facets) {
        if (f is Map<String, dynamic> && f['kind'] is String) {
          found.add((f['kind'] as String).toLowerCase());
        } else if (f is String) {
          found.add(f.toLowerCase());
        }
      }
    }
    _workspaceFacets
      ..clear()
      ..addAll(found);
  }

  List<RightDockTab> _effectiveRightDockTabs() {
    return computeRightDockTabs(
      activePath: _activeSnapshot.path,
      workspaceFacets: _workspaceFacets,
      treeEntries: _treeEntries,
    );
  }

  RightDockTab _effectiveRightDockTab() {
    final List<RightDockTab> tabs = _effectiveRightDockTabs();
    if (_rightDockTab != null && tabs.contains(_rightDockTab)) {
      return _rightDockTab!;
    }
    return tabs.first;
  }

  void _maybeAutoLoadRightDockData(RightDockTab tab) {
    final String wsDir = _currentWorkspaceDir ?? '';
    if (tab == RightDockTab.gradle && !_loadingGradle && _gradleLoadedDir != wsDir) {
      _gradleLoadedDir = wsDir;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) unawaited(_refreshGradleProject());
      });
    } else if (tab == RightDockTab.goTools && _goLoadedDir != wsDir) {
      _goLoadedDir = wsDir;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) unawaited(_refreshGoInspector());
      });
    } else if (tab == RightDockTab.maven && _javaToolchain == null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) unawaited(_refreshJavaInspector());
      });
    }
  }

  Future<void> _refreshGradleProject() async {
    if (_loadingGradle) return;
    if (mounted) {
      setState(() => _loadingGradle = true);
    }
    try {
      final String? workDir = _currentWorkspaceDir;
      final dynamic raw = await widget.client.dispatchCommand(
        'java.gradleTasks',
        <String, dynamic>{
          if (workDir != null && workDir.isNotEmpty) 'dir': workDir,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final dynamic proj = raw['project'];
        setState(() {
          _gradleProject = proj is Map<String, dynamic> ? proj : null;
          _loadingGradle = false;
        });
      } else {
        setState(() => _loadingGradle = false);
      }
    } catch (_) {
      if (mounted) {
        setState(() => _loadingGradle = false);
      }
    }
  }

  Future<void> _runGradleTaskFromDock(String task) async {
    final String cleanTask = task.trim().isEmpty ? 'build' : task.trim();
    final String? workDir = _currentWorkspaceDir;
    final Set<String> prevIds = _runConfigItems
        .map((Map<String, dynamic> c) => (c['id'] as String?) ?? '')
        .where((String id) => id.isNotEmpty)
        .toSet();
    if (!_layout.showBottom) {
      await _updateLayout(_layout.copyWith(showBottom: true));
    }
    if (widget.client.supportsStreamingRun) {
      await _startStreamingRun(<String, dynamic>{
        'kind': 'java.gradle',
        if (workDir != null && workDir.isNotEmpty) 'dir': workDir,
        'task': cleanTask,
      });
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      return;
    }
    if (mounted) {
      setState(() {
        _bottomTab = 'run';
        _statusMessage = 'Running Gradle task "$cleanTask"…';
      });
    }
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'java.runGradleTask',
        <String, dynamic>{
          if (workDir != null && workDir.isNotEmpty) 'dir': workDir,
          'task': cleanTask,
        },
      );
      if (!mounted) return;
      await _refreshRunConfigurations(previousIds: prevIds, preferLast: true);
      if (mounted && res is Map<String, dynamic>) {
        final Map<String, dynamic>? r = res['result'] as Map<String, dynamic>?;
        final bool passed = r?['passed'] == true;
        final String out = (r?['output'] as String?) ?? '';
        final String errMsg = (r?['error'] as String?) ?? '';
        final List<String> lines = <String>[
          if (out.isNotEmpty) ...out.split('\n').take(40),
          if (errMsg.isNotEmpty) 'ERROR: $errMsg',
        ];
        setState(() {
          _statusMessage = '${passed ? 'PASS' : 'FAIL'}: Gradle :$cleanTask'
              '${lines.isNotEmpty ? '\n${lines.join('\n')}' : ''}';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusMessage = 'java.runGradleTask failed: $err');
      }
    }
  }

  Future<void> _refreshJavaInspector() async {
    try {
      final dynamic tcRaw =
          await widget.client.dispatchCommand('java.toolchains', const <String, dynamic>{});
      final dynamic targetsRaw = await widget.client.dispatchCommand(
        'java.discoverTargets',
        <String, dynamic>{
          if (_activeSnapshot.path.endsWith('.java')) 'docId': _activeSnapshot.docId,
        },
      );
      if (!mounted) return;
      setState(() {
        if (tcRaw is Map<String, dynamic>) _javaToolchain = tcRaw;
        if (targetsRaw is Map<String, dynamic>) {
          _javaTargets = (targetsRaw['targets'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
        }
      });
    } catch (_) {}
  }

  Future<void> _refreshGoInspector() async {
    try {
      final dynamic tcRaw =
          await widget.client.dispatchCommand('go.toolchains', const <String, dynamic>{});
      final dynamic lspRaw =
          await widget.client.dispatchCommand('go.lspStatus', const <String, dynamic>{});
      final dynamic targetsRaw = await widget.client.dispatchCommand(
        'go.discoverTargets',
        <String, dynamic>{
          if (_activeSnapshot.path.endsWith('.go')) 'docId': _activeSnapshot.docId,
        },
      );
      if (!mounted) return;
      setState(() {
        if (tcRaw is Map<String, dynamic>) {
          final dynamic active = tcRaw['active'];
          _goToolchain = active is Map<String, dynamic> ? active : tcRaw;
        }
        if (lspRaw is Map<String, dynamic>) {
          _goLspAttached = lspRaw['attached'] == true || lspRaw['running'] == true;
        }
        if (targetsRaw is Map<String, dynamic>) {
          _goTargets = (targetsRaw['targets'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
        }
      });
    } catch (_) {}
  }

  Widget _buildRightInspectorDock(MachTokens tokens, {double? width}) {
    final List<RightDockTab> available = _effectiveRightDockTabs();
    final RightDockTab activeTab = _effectiveRightDockTab();
    _maybeAutoLoadRightDockData(activeTab);

    final String activePath = _activeSnapshot.path;
    final String activeFileName = activePath.isEmpty
        ? ''
        : activePath.replaceAll('\\', '/').split('/').last;
    final List<FileSymbolEntry> outline = _activeFileOutlineSymbols();
    final bool isRunnableLang =
        activePath.endsWith('.go') || activePath.endsWith('.java');

    return MachRightInspectorDock(
      width: width ?? _layout.rightWidth,
      availableTabs: available,
      activeTab: activeTab,
      onSelectTab: (RightDockTab tab) {
        setState(() => _rightDockTab = tab);
        _maybeAutoLoadRightDockData(tab);
      },
      onDetach: () => _toggleDetachPanel('flutterInspector'),
      onCollapse: () => _invokeCommand('window.toggleFlutterInspector'),
      activeFileName: activeFileName,
      activeLine1: _activeSnapshot.activeLine + 1,
      outlineSymbols: outline,
      onJumpToSymbol: (FileSymbolEntry sym) {
        _recordNavLocation();
        unawaited(
          _jumpToProblem(<String, dynamic>{
            'path': activePath,
            'line': sym.line1,
            'col': 1,
          }),
        );
      },
      onRunOutlineSymbol: isRunnableLang
          ? (FileSymbolEntry sym) {
              if (activePath.endsWith('.java')) {
                final String iconKind =
                    sym.kind == 'test' ? 'run.java.test' : 'run.java.main';
                unawaited(_runGutterTarget(iconKind, sym.name));
              } else {
                final String iconKind = sym.name == 'main'
                    ? 'run.main'
                    : (sym.name.startsWith('Benchmark') ? 'run.benchmark' : 'run.test');
                unawaited(_runGutterTarget(iconKind, sym.name));
              }
            }
          : null,
      gradleProject: _gradleProject,
      loadingGradle: _loadingGradle,
      onRefreshGradle: () => unawaited(_refreshGradleProject()),
      onRunGradleTask: (String task) => unawaited(_runGradleTaskFromDock(task)),
      javaToolchain: _javaToolchain,
      javaTargets: _javaTargets,
      onRefreshJavaInspector: () => unawaited(_refreshJavaInspector()),
      onRunJavaTarget: (String target, String kind) {
        final String iconKind = kind == 'test' ? 'run.java.test' : 'run.java.main';
        unawaited(_runGutterTarget(iconKind, target));
      },
      onOpenSdkSettings: () => unawaited(_openSettingsDialog(initialSection: 'sdks')),
      goToolchain: _goToolchain,
      goLspAttached: _goLspAttached,
      goTargets: _goTargets,
      onRefreshGoInspector: () => unawaited(_refreshGoInspector()),
      onRunGoTarget: (String target, String kind) {
        final String iconKind = kind.contains('main')
            ? 'run.main'
            : (kind.contains('bench') ? 'run.benchmark' : 'run.test');
        unawaited(_runGutterTarget(iconKind, target));
      },
      onRunGoAllTests: () => unawaited(_runGutterTarget('run.test', '')),
      vmInspectorAttached: _vmInspectorAttached,
      flutterDevices: _flutterDevices,
      liveWidgetRoot: _liveWidgetRoot,
      onRefreshFlutterInspector: () => unawaited(_refreshFlutterInspector()),
      onDebugFlutter: () => unawaited(
        _invokeCommand(
          'debug.startDart',
          <String, dynamic>{
            'mode': 'debug',
            if (_currentWorkspaceDir != null && _currentWorkspaceDir!.isNotEmpty)
              'workingDir': _currentWorkspaceDir,
          },
        ),
      ),
      onSelectWidgetNode: (WidgetInspectorNodeDto node) =>
          unawaited(_selectInspectorNode(node)),
    );
  }

  Widget _buildStatusBar(MachTokens tokens) {
    final double statusFont = (_uiFontSize - 2.0).clamp(11.0, 16.0);
    final String connLabel = widget.client.isConnectedToDaemon
        ? 'machd: connected'
        : 'machd: preview';
    final int activeJobs = _jobs.where((JobInfoDto j) => j.isActive).length;
    final String jobsLabel = activeJobs > 0 ? 'Jobs: $activeJobs running (Cancel)' : 'Jobs: Idle (Reindex)';

    return Container(
      height: 28,
      padding: const EdgeInsets.symmetric(horizontal: 12),
      decoration: BoxDecoration(
        color: tokens.statusBarBg,
        border: Border(top: BorderSide(color: tokens.borderSubtle.withValues(alpha: 0.7))),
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
                  Container(
                    width: 7,
                    height: 7,
                    decoration: BoxDecoration(
                      color: widget.client.isConnectedToDaemon
                          ? tokens.runGreen
                          : tokens.textSecondary,
                      shape: BoxShape.circle,
                    ),
                  ),
                  const SizedBox(width: 6),
                  Text(connLabel, style: TextStyle(color: tokens.textSecondary, fontSize: statusFont)),
                  const SizedBox(width: 12),
                  InkWell(
                    onTap: _startOrCancelBackgroundIndex,
                    child: Text(
                      jobsLabel,
                      style: TextStyle(
                        color: activeJobs > 0 ? tokens.accent : tokens.textSecondary,
                        fontSize: statusFont,
                      ),
                    ),
                  ),
                  const SizedBox(width: 12),
                  InkWell(
                    onTap: _toggleVimMode,
                    child: Text(
                      _vimEnabled ? 'VIM: ${_vimMode.toUpperCase()}' : 'Vim: Off',
                      style: TextStyle(
                        color: _vimEnabled ? tokens.accent : tokens.textSecondary,
                        fontSize: statusFont,
                        fontWeight: _vimEnabled ? FontWeight.w600 : FontWeight.w400,
                      ),
                    ),
                  ),
                  const SizedBox(width: 12),
                  InkWell(
                    onTap: _cycleLocale,
                    child: Text(
                      'Locale: ${_l10n.locale}',
                      style: TextStyle(color: tokens.textSecondary, fontSize: statusFont),
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (_updateAvailableVersion.isNotEmpty) ...<Widget>[
            const SizedBox(width: 10),
            Tooltip(
              message: 'Mach IDE v$_updateAvailableVersion is available — click to review & install',
              child: InkWell(
                key: const Key('mach_update_available_pill'),
                borderRadius: BorderRadius.circular(4),
                onTap: () => unawaited(_openUpdateDialog()),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                  decoration: BoxDecoration(
                    color: tokens.accent.withValues(alpha: 0.18),
                    borderRadius: BorderRadius.circular(4),
                    border: Border.all(color: tokens.accent),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(Icons.system_update_alt, size: (statusFont - 0.5).clamp(11.0, 15.0), color: tokens.accent),
                      const SizedBox(width: 4),
                      Text(
                        'Update v$_updateAvailableVersion',
                        style: TextStyle(
                          color: tokens.accent,
                          fontSize: (statusFont - 0.5).clamp(10.5, 15.0),
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
          const SizedBox(width: 10),
          InkWell(
            onTap: () => _adjustZoom(-0.10),
            child: Tooltip(
              message: 'Zoom Out (Ctrl+-)',
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 4),
                child: Icon(Icons.remove, color: tokens.textSecondary, size: statusFont + 1),
              ),
            ),
          ),
          InkWell(
            onTap: _resetZoom,
            child: Tooltip(
              message: 'Reset Zoom (Ctrl+0)',
              child: Text(
                '${(widget.zoom * 100).round()}%',
                style: TextStyle(color: tokens.textSecondary, fontSize: statusFont),
              ),
            ),
          ),
          InkWell(
            onTap: () => _adjustZoom(0.10),
            child: Tooltip(
              message: 'Zoom In (Ctrl+=)',
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 4),
                child: Icon(Icons.add, color: tokens.textSecondary, size: statusFont + 1),
              ),
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            flex: 2,
            child: ValueListenableBuilder<EditorDisplaySnapshotDto>(
              valueListenable: _snapshotNotifier,
              builder: (BuildContext _, EditorDisplaySnapshotDto snap, Widget? _) {
                final int carets = snap.selections.isEmpty ? 1 : snap.selections.length;
                final int activeCol = snap.selections.isNotEmpty
                    ? snap.selections.first.headCol + 1
                    : 1;
                final String caretLabel =
                    carets > 1 ? '$carets carets' : 'Ln ${snap.activeLine + 1}, Col $activeCol';
                return Text(
                  _openTabs.isEmpty
                      ? tokens.displayName
                      : '$caretLabel  ·  UTF-8  ·  LF  ·  $_tabSize spaces  ·  ${tokens.displayName}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  textAlign: TextAlign.right,
                  style: TextStyle(color: tokens.textSecondary, fontSize: statusFont),
                );
              },
            ),
          ),
        ],
      ),
    );
  }
}

class _NamePromptDialog extends StatefulWidget {
  const _NamePromptDialog({
    required this.title,
    required this.confirmLabel,
    required this.fieldKey,
    required this.initialText,
    required this.hintText,
  });

  final String title;
  final String confirmLabel;
  final Key fieldKey;
  final String initialText;
  final String hintText;

  @override
  State<_NamePromptDialog> createState() => _NamePromptDialogState();
}

class _NamePromptDialogState extends State<_NamePromptDialog> {
  late final TextEditingController _controller;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(text: widget.initialText);
    if (widget.initialText.isNotEmpty) {
      final int slash = widget.initialText.lastIndexOf('/');
      final int dot = widget.initialText.lastIndexOf('.');
      final int start = slash >= 0 ? slash + 1 : 0;
      final int end = (dot > start) ? dot : widget.initialText.length;
      _controller.selection = TextSelection(baseOffset: start, extentOffset: end);
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return AlertDialog(
      backgroundColor: tokens.panelBg,
      title: Text(widget.title, style: TextStyle(color: tokens.textPrimary, fontSize: 14)),
      content: TextField(
        key: widget.fieldKey,
        controller: _controller,
        autofocus: true,
        style: TextStyle(color: tokens.textPrimary, fontSize: 13),
        decoration: InputDecoration(
          hintText: widget.hintText,
          hintStyle: TextStyle(color: tokens.textSecondary),
        ),
        onSubmitted: (String v) => Navigator.of(context).pop(v.trim()),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('Cancel'),
        ),
        TextButton(
          onPressed: () => Navigator.of(context).pop(_controller.text.trim()),
          child: Text(widget.confirmLabel),
        ),
      ],
    );
  }
}

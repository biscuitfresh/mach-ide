import 'dart:io';

import 'package:flutter/material.dart';

import 'src/automation/ui_control_bridge.dart';
import 'src/rpc/daemon_client.dart';
import 'src/shell/mach_shell.dart';
import 'src/theme/mach_tokens.dart';

void main() {
  final String socketPath = Platform.environment['MACH_SOCKET'] ??
      '${Platform.environment['XDG_RUNTIME_DIR'] ?? Directory.systemTemp.path}/mach/machd.sock';
  final String token = Platform.environment['MACH_TOKEN'] ?? '';
  final String? workspaceDir = Platform.environment['MACH_WORKSPACE'];
  final int? bridgePort = int.tryParse(Platform.environment['MACH_UI_BRIDGE_PORT'] ?? '');
  final String bridgeToken = Platform.environment['MACH_UI_BRIDGE_TOKEN'] ?? token;

  final bool socketExists =
      FileSystemEntity.typeSync(socketPath) != FileSystemEntityType.notFound;
  final MachEngineClient client = socketExists
      ? UnixSocketEngineClient(socketPath: socketPath, token: token)
      : FallbackPreviewEngineClient();

  UiControlBridge? bridge;
  if (bridgePort != null && bridgePort >= 0) {
    bridge = UiControlBridge(token: bridgeToken);
    bridge.startLoopback(port: bridgePort);
  }

  runApp(
    MachApp(
      client: client,
      workspaceDir: workspaceDir,
      uiBridge: bridge,
    ),
  );
}

class MachApp extends StatefulWidget {
  const MachApp({
    super.key,
    required this.client,
    this.initialThemeId = 'islands-dark',
    this.workspaceDir,
    this.uiBridge,
  });

  final MachEngineClient client;
  final String initialThemeId;
  final String? workspaceDir;
  final UiControlBridge? uiBridge;

  @override
  State<MachApp> createState() => _MachAppState();
}

class _MachAppState extends State<MachApp> implements UiControlBridgeDelegate {
  final GlobalKey _repaintBoundaryKey = GlobalKey();
  final GlobalKey<MachShellState> _shellKey = GlobalKey<MachShellState>();
  late int _themeIndex;

  @override
  void initState() {
    super.initState();
    _themeIndex = MachTokens.all.indexWhere((MachTokens t) => t.id == widget.initialThemeId);
    if (_themeIndex < 0) _themeIndex = 0;
    widget.uiBridge?.attachDelegate(this);
  }

  @override
  void dispose() {
    widget.uiBridge?.detachDelegate(this);
    super.dispose();
  }

  void _cycleTheme() {
    setState(() {
      _themeIndex = (_themeIndex + 1) % MachTokens.all.length;
    });
  }

  // ---- UiControlBridgeDelegate ----

  @override
  GlobalKey get repaintBoundaryKey => _repaintBoundaryKey;

  @override
  String get activeThemeId => MachTokens.all[_themeIndex].id;

  @override
  String get activeDocPath => _shellKey.currentState?.activeDocPath ?? '';

  @override
  String get editorSplitMode => _shellKey.currentState?.editorSplitMode ?? 'single';

  @override
  Future<void> setTheme(String themeId) async {
    final int idx = MachTokens.all.indexWhere((MachTokens t) => t.id == themeId);
    if (idx < 0) {
      throw ArgumentError('unsupported themeId "$themeId"');
    }
    if (mounted) {
      setState(() => _themeIndex = idx);
    }
  }

  @override
  Future<Map<String, dynamic>> dispatchSyntheticKey({
    required String key,
    bool ctrl = false,
    bool shift = false,
    bool alt = false,
    bool meta = false,
    String? text,
  }) async {
    final MachShellState? shell = _shellKey.currentState;
    if (shell == null) {
      throw StateError('MachShell is not mounted');
    }
    return shell.dispatchSyntheticKey(
      key: key,
      ctrl: ctrl,
      shift: shift,
      alt: alt,
      meta: meta,
      text: text,
    );
  }

  @override
  Future<Map<String, dynamic>> dispatchSyntheticClick({
    double? x,
    double? y,
    String? tooltip,
    String? label,
  }) async {
    final MachShellState? shell = _shellKey.currentState;
    if (shell == null) {
      throw StateError('MachShell is not mounted');
    }
    return shell.dispatchSyntheticClick(x: x, y: y, tooltip: tooltip, label: label);
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens activeTokens = MachTokens.all[_themeIndex];
    return MaterialApp(
      title: 'Mach IDE',
      debugShowCheckedModeBanner: false,
      theme: activeTokens.toThemeData(),
      home: RepaintBoundary(
        key: _repaintBoundaryKey,
        child: MachShell(
          key: _shellKey,
          client: widget.client,
          initialSnapshot: FallbackPreviewEngineClient.sampleSnapshot(),
          workspaceDir: widget.workspaceDir,
          onCycleTheme: _cycleTheme,
        ),
      ),
    );
  }
}

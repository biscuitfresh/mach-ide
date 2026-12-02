import 'dart:io';

import 'package:flutter/material.dart';

import 'src/rpc/daemon_client.dart';
import 'src/shell/mach_shell.dart';
import 'src/theme/mach_tokens.dart';

void main() {
  final String socketPath = Platform.environment['MACH_SOCKET'] ??
      '${Platform.environment['XDG_RUNTIME_DIR'] ?? Directory.systemTemp.path}/mach/machd.sock';
  final String token = Platform.environment['MACH_TOKEN'] ?? '';
  final String? workspaceDir = Platform.environment['MACH_WORKSPACE'];

  final bool socketExists =
      FileSystemEntity.typeSync(socketPath) != FileSystemEntityType.notFound;
  final MachEngineClient client = socketExists
      ? UnixSocketEngineClient(socketPath: socketPath, token: token)
      : FallbackPreviewEngineClient();

  runApp(MachApp(client: client, workspaceDir: workspaceDir));
}

class MachApp extends StatefulWidget {
  const MachApp({
    super.key,
    required this.client,
    this.initialThemeId = 'islands-dark',
    this.workspaceDir,
  });

  final MachEngineClient client;
  final String initialThemeId;
  final String? workspaceDir;

  @override
  State<MachApp> createState() => _MachAppState();
}

class _MachAppState extends State<MachApp> {
  late int _themeIndex;

  @override
  void initState() {
    super.initState();
    _themeIndex = MachTokens.all.indexWhere((MachTokens t) => t.id == widget.initialThemeId);
    if (_themeIndex < 0) _themeIndex = 0;
  }

  void _cycleTheme() {
    setState(() {
      _themeIndex = (_themeIndex + 1) % MachTokens.all.length;
    });
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens activeTokens = MachTokens.all[_themeIndex];
    return MaterialApp(
      title: 'Mach IDE',
      debugShowCheckedModeBanner: false,
      theme: activeTokens.toThemeData(),
      home: MachShell(
        client: widget.client,
        initialSnapshot: FallbackPreviewEngineClient.sampleSnapshot(),
        workspaceDir: widget.workspaceDir,
        onCycleTheme: _cycleTheme,
      ),
    );
  }
}

import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/shell/mach_shell.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

class _TabRestoreTestClient extends FallbackPreviewEngineClient {
  _TabRestoreTestClient(this.wsDir, this.savedTabs, this.activePath);

  final String wsDir;
  final List<Map<String, dynamic>> savedTabs;
  final String activePath;
  final List<String> openedFiles = <String>[];

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    if (id == 'workspace.open') {
      dispatchedCommands.add(id);
      return <String, dynamic>{'indexedSymbols': 4, 'runConfigurations': <dynamic>[]};
    }
    if (id == 'workspace.getState') {
      dispatchedCommands.add(id);
      return <String, dynamic>{
        'openFiles': savedTabs,
        'activePath': activePath,
      };
    }
    if (id == 'doc.open') {
      final String p = (params['path'] as String?) ?? '';
      if (p.isNotEmpty) openedFiles.add(p);
    }
    return super.dispatchCommand(id, params);
  }
}

void main() {
  testWidgets(
      'M15: Find in Files (Ctrl+Shift+F) searches workspace and jumps; Settings dialog updates live preferences',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Focus inside MachShell's FocusScope so global shortcuts fire.
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();

    // 1. Trigger Find in Files via Ctrl+Shift+F.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyF);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    expect(find.text('Find in Files'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('mach_find_in_files_input')), 'Rope');
    await tester.pump(const Duration(milliseconds: 200));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('navigate.findInFiles'));
    expect(find.textContaining('engine/text/rope.go'), findsWidgets);

    // Click the first result to jump directly to engine/text/rope.go.
    await tester.tap(find.textContaining('engine/text/rope.go:').first);
    await tester.pumpAndSettle();
    expect(find.text('Find in Files'), findsNothing);
    expect(client.dispatchedCommands, contains('doc.open'));
    expect(client.dispatchedCommands, contains('workspace.saveState'));

    // 2. Open Settings dialog via top toolbar Settings icon.
    await tester.tap(find.byTooltip('Settings (Ctrl+Alt+S)'));
    await tester.pumpAndSettle();
    expect(find.text('Settings'), findsOneWidget);

    // Increment Editor Font Size (14 -> 15) and Tab Size (4 -> 5), then Apply & Save.
    await tester.tap(find.byKey(const Key('mach_settings_editor_font_inc')));
    await tester.tap(find.byKey(const Key('mach_settings_tab_size_inc')));
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_settings_save_btn')));
    await tester.pumpAndSettle();

    expect(find.text('Settings'), findsNothing);
    expect(client.dispatchedCommands, contains('prefs.set'));
    expect(client.lastCommandParams['prefs.set']?['editorFontSize'], 15);
    expect(client.lastCommandParams['prefs.set']?['tabSize'], 5);

    // Verify CodeCanvas picked up the updated fontSize and tabSize live!
    final CodeCanvas canvas = tester.widget<CodeCanvas>(find.byType(CodeCanvas).first);
    expect(canvas.fontSize, 15.0);
    expect(canvas.tabSize, 5);
  });

  testWidgets('M15: Startup bootstrap restores persisted open tabs and active file', (
    WidgetTester tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final Directory tmpDir = Directory.systemTemp.createTempSync('mach_m15_tabs_');
    addTearDown(() => tmpDir.deleteSync(recursive: true));

    final File f1 = File('${tmpDir.path}/alpha.go')..writeAsStringSync('package main\nfunc alpha() {}\n');
    final File f2 = File('${tmpDir.path}/beta.go')..writeAsStringSync('package main\nfunc beta() {}\n');

    final _TabRestoreTestClient client = _TabRestoreTestClient(
      tmpDir.path,
      <Map<String, dynamic>>[
        <String, dynamic>{'path': f1.path, 'line': 0, 'col': 0},
        <String, dynamic>{'path': f2.path, 'line': 1, 'col': 2},
      ],
      f2.path,
    );

    await tester.pumpWidget(
      MaterialApp(
        theme: MachTokens.islandsDark.toThemeData(),
        home: MachShell(
          client: client,
          initialSnapshot: FallbackPreviewEngineClient.sampleSnapshot(),
          workspaceDir: tmpDir.path,
          autoBootstrap: true,
          onCycleTheme: () {},
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('workspace.getState'));
    expect(client.openedFiles, containsAll(<String>[f1.path, f2.path]));
    expect(find.text('alpha.go'), findsWidgets);
    expect(find.text('beta.go'), findsWidgets);
  });
}

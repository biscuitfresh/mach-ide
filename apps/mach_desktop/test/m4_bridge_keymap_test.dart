import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/automation/ui_control_bridge.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/shell/keymap_dialog.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets(
      'M4 DoD: offscreen ui.screenshot + ui.accessibilityTree pass across all 4 themes at 1x/1.5x/2x scale',
      (WidgetTester tester) async {
    const Size logicalSize = Size(1280, 720);
    await tester.binding.setSurfaceSize(logicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    final UiControlBridge bridge = UiControlBridge(token: 'mach-m4-test-secret');
    final SemanticsHandle semHandle = tester.ensureSemantics();

    await tester.pumpWidget(MachApp(client: client, uiBridge: bridge));
    await tester.pumpAndSettle();

    const List<double> scales = <double>[1.0, 1.5, 2.0];
    int verifiedCombos = 0;

    for (final MachTokens theme in MachTokens.all) {
      // Switch theme via loopback control bridge method `ui.setTheme`.
      final Map<String, dynamic> themeResp = await bridge.handleRequest(<String, dynamic>{
        'jsonrpc': '2.0',
        'id': 'theme-${theme.id}',
        'token': 'mach-m4-test-secret',
        'method': 'ui.setTheme',
        'params': <String, dynamic>{'themeId': theme.id},
      });
      expect(themeResp['error'], isNull);
      expect((themeResp['result'] as Map<String, dynamic>)['themeId'], equals(theme.id));
      await tester.pumpAndSettle();

      for (final double scale in scales) {
        tester.view.devicePixelRatio = scale;
        await tester.pump();

        // 1. Capture real offscreen PNG via `ui.screenshot`.
        final Map<String, dynamic>? shotResp = await tester.runAsync<Map<String, dynamic>>(
          () => bridge.handleRequest(<String, dynamic>{
            'jsonrpc': '2.0',
            'id': 'shot-${theme.id}-$scale',
            'token': 'mach-m4-test-secret',
            'method': 'ui.screenshot',
            'params': <String, dynamic>{'pixelRatio': scale},
          }),
        );
        expect(shotResp, isNotNull);
        expect(shotResp!['error'], isNull, reason: 'screenshot failed for ${theme.id}@${scale}x');
        final Map<String, dynamic> shot = shotResp['result'] as Map<String, dynamic>;
        expect(shot['width'], equals((logicalSize.width * scale).round()));
        expect(shot['height'], equals((logicalSize.height * scale).round()));
        final List<int> pngBytes = base64Decode(shot['pngBase64'] as String);
        expect(pngBytes.length, greaterThan(1000));
        // Verify PNG magic signature: 89 50 4E 47 0D 0A 1A 0A.
        expect(pngBytes.sublist(0, 8), equals(<int>[0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]));

        // 2. Inspect live Flutter accessibility tree via `ui.accessibilityTree`.
        final Map<String, dynamic> a11yResp = await bridge.handleRequest(<String, dynamic>{
          'jsonrpc': '2.0',
          'id': 'a11y-${theme.id}-$scale',
          'token': 'mach-m4-test-secret',
          'method': 'ui.accessibilityTree',
        });
        expect(a11yResp['error'], isNull);
        final Map<String, dynamic> a11y = a11yResp['result'] as Map<String, dynamic>;
        expect(a11y['nodeCount'], greaterThan(5));
        expect(a11y['hasCodeEditor'], isTrue, reason: 'Code editor semantics missing on ${theme.id}@${scale}x');
        expect(a11y['textFieldCount'], equals(0), reason: 'Source editor MUST never mount TextField');
        verifiedCombos++;
      }
    }

    expect(verifiedCombos, equals(12));
    tester.view.resetDevicePixelRatio();
    semHandle.dispose();
    await tester.runAsync(() => bridge.close());
  });

  testWidgets('M4: authenticated loopback socket enforces bearer token and runs ui.ping, ui.key & ui.click',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1280, 720));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    final UiControlBridge bridge = UiControlBridge(token: 'loopback-secret-42');

    await tester.pumpWidget(MachApp(client: client, uiBridge: bridge));
    await tester.pumpAndSettle();

    final int? port = await tester.runAsync<int>(() => bridge.startLoopback(port: 0));
    expect(port, isNotNull);
    expect(port!, greaterThan(0));

    Future<Map<String, dynamic>> sendRpc(Map<String, dynamic> payload) async {
      final Socket sock = await Socket.connect(InternetAddress.loopbackIPv4, port);
      try {
        sock.add(utf8.encode('${jsonEncode(payload)}\n'));
        await sock.flush();
        final String line =
            await utf8.decoder.bind(sock).transform(const LineSplitter()).first;
        return jsonDecode(line) as Map<String, dynamic>;
      } finally {
        await sock.close();
      }
    }

    // 1. Reject missing/wrong bearer token with -32001.
    final Map<String, dynamic>? unauth = await tester.runAsync<Map<String, dynamic>>(
      () => sendRpc(<String, dynamic>{
        'jsonrpc': '2.0',
        'id': 1,
        'token': 'wrong-token',
        'method': 'ui.ping',
      }),
    );
    expect((unauth!['error'] as Map<String, dynamic>)['code'], equals(-32001));

    // 2. Accept valid token for `ui.ping`.
    final Map<String, dynamic>? ping = await tester.runAsync<Map<String, dynamic>>(
      () => sendRpc(<String, dynamic>{
        'jsonrpc': '2.0',
        'id': 2,
        'token': 'loopback-secret-42',
        'method': 'ui.ping',
      }),
    );
    expect(ping!['error'], isNull);
    expect((ping['result'] as Map<String, dynamic>)['bridge'], equals('mach_desktop'));

    // 3. Synthetic `ui.key` inserts text through the real Engine command seam.
    final Map<String, dynamic>? keyResp = await tester.runAsync<Map<String, dynamic>>(
      () => sendRpc(<String, dynamic>{
        'jsonrpc': '2.0',
        'id': 3,
        'token': 'loopback-secret-42',
        'method': 'ui.key',
        'params': <String, dynamic>{'key': 'T', 'text': '// M4-LOOPBACK '},
      }),
    );
    expect(keyResp!['error'], isNull);
    expect(client.currentBufferText.contains('// M4-LOOPBACK '), isTrue);

    // 4. Synthetic `ui.click` toggles vertical split editor via tooltip.
    final Map<String, dynamic>? clickResp = await tester.runAsync<Map<String, dynamic>>(
      () => sendRpc(<String, dynamic>{
        'jsonrpc': '2.0',
        'id': 4,
        'token': 'loopback-secret-42',
        'method': 'ui.click',
        'params': <String, dynamic>{'tooltip': 'Split Editor Vertically'},
      }),
    );
    expect(clickResp!['error'], isNull);
    expect((clickResp['result'] as Map<String, dynamic>)['action'], equals('window.splitEditorVertical'));

    await tester.runAsync(() => bridge.close());
  });

  testWidgets('M4: customizable Keymap Editor switches presets, detects conflicts, and status bar controls JobPool',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Open Keymap Editor via header button.
    await tester.tap(find.byTooltip('Keymap Editor (Ctrl+Alt+K)'));
    await tester.pumpAndSettle();
    expect(find.byType(KeymapEditorDialog), findsOneWidget);

    // 2. Switch preset to Eclipse, verify Eclipse bindings (`Ctrl+3` Search Everywhere, 0 conflicts), then VS Code.
    await tester.tap(find.text('Eclipse'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('keymap.setPreset'));
    expect(find.text('Ctrl+3'), findsOneWidget);
    expect(find.textContaining('Shortcut conflict:'), findsNothing);

    await tester.tap(find.text('VS Code'));
    await tester.pumpAndSettle();

    // 3. Rebind first binding ("Search Everywhere") to "Ctrl+Z" -> triggers conflict warning.
    await tester.tap(find.text('Rebind').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Ctrl+Z').last);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('keymap.setBinding'));
    expect(find.textContaining('Shortcut conflict:'), findsOneWidget);

    // 4. Reset default clears the conflict.
    await tester.tap(find.text('Rebind').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Reset Default'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Shortcut conflict:'), findsNothing);

    await tester.tap(find.byTooltip('Close Keymap Editor'));
    await tester.pumpAndSettle();

    // 5. Status bar JobPool controls: start background index job, then cancel via CancelToken.
    await tester.tap(find.text('Jobs: Idle (Reindex)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('jobs.startIndex'));
    expect(find.text('Jobs: 1 running (Cancel)'), findsOneWidget);

    await tester.tap(find.text('Jobs: 1 running (Cancel)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('jobs.cancel'));
    expect(find.text('Jobs: Idle (Reindex)'), findsOneWidget);
  });
}

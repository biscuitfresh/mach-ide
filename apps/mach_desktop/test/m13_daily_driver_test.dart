import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/editor/interactive_editor.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets(
      'M13: Collapsible file tree, multi-open tabs, inline Find/Replace & persisted zoom',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.35));
    await tester.pumpAndSettle();

    // 1. Default idle shell mounts zero TextField widgets (source buffer is CodeCanvas).
    expect(find.byType(TextField), findsNothing);
    expect(client.dispatchedCommands, contains('workspace.listTree'));

    // 2. Recursive collapsible Project tree shows folders & files; tap go.mod to open a second tab.
    expect(find.text('engine'), findsOneWidget);
    expect(find.text('go.mod'), findsOneWidget);
    await tester.tap(find.text('go.mod'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('doc.open'));

    // Multi-tab bar now shows both session.go and go.mod tabs with close icons.
    expect(find.byTooltip('Close Tab (go.mod)'), findsOneWidget);
    expect(find.byTooltip('Close Tab (session.go)'), findsOneWidget);

    // Switch back to session.go tab, then close go.mod tab -> dispatches doc.close.
    await tester.tap(find.text('session.go').last);
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Close Tab (go.mod)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('doc.close'));

    // Collapse & expand `engine` folder in Project tree.
    expect(find.text('session'), findsOneWidget);
    await tester.tap(find.text('engine'));
    await tester.pumpAndSettle();
    expect(find.text('session'), findsNothing);
    await tester.tap(find.text('engine'));
    await tester.pumpAndSettle();
    expect(find.text('session'), findsOneWidget);

    // 3. Create new file via Project tree toolbar -> dispatches workspace.createFile.
    await tester.tap(find.byTooltip('New File'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('mach_tree_name_input')), 'notes.md');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.createFile'));
    expect(find.text('notes.md'), findsWidgets);

    // Switch back to session.go for Find/Replace check.
    await tester.tap(find.text('session.go').last);
    await tester.pumpAndSettle();

    // 4. Open inline Find/Replace bar, search `Session`, expand Replace, Replace All, then close.
    await tester.tap(find.byTooltip('Find / Replace in File (Ctrl+F)'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('mach_find_input')), 'Session');
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.findInDoc'));
    // Case-insensitive "Session" matches comment, package session, and type Session (3 hits).
    expect(find.text('1 / 3'), findsOneWidget);
    // Toggle Match Case (`Aa`) -> narrows to 2 exact-case hits.
    await tester.tap(find.text('Aa'));
    await tester.pumpAndSettle();
    expect(find.text('1 / 2'), findsOneWidget);

    await tester.tap(find.byTooltip('Show Replace (Ctrl+H)'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('mach_replace_input')), 'EngineSession');
    await tester.tap(find.text('Replace All'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.replaceInDoc'));
    expect(client.currentBufferText, contains('type EngineSession struct'));

    // Close Find bar -> back to zero TextField widgets in the shell.
    await tester.tap(find.byTooltip('Close Find Bar (Esc)'));
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsNothing);

    // 5. Zoom In persists via prefs.setZoom.
    await tester.tap(find.byTooltip('Zoom In (Ctrl+=)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('prefs.setZoom'));
    expect(find.text('145%'), findsOneWidget);
  });

  testWidgets(
      'M13: Two-finger trackpad pan/zoom scrolls smoothly without selecting text, while mouse drag selects text',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(900, 420));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    // Grow buffer to 120 lines so trackpad scroll advances startLine.
    final StringBuffer big = StringBuffer('package main\n');
    for (int i = 0; i < 120; i++) {
      big.writeln('func line$i() int { return $i }');
    }
    await client.dispatchCommand(
      'editor.selectAll',
      const <String, dynamic>{'docId': 'engine/session/session.go'},
    );
    await client.dispatchCommand(
      'editor.typeText',
      <String, dynamic>{'docId': 'engine/session/session.go', 'text': big.toString()},
    );
    EditorDisplaySnapshotDto snap = client.buildSnapshot(startLine: 0, maxLines: 80);
    client.dispatchedCommands.clear();

    await tester.pumpWidget(
      MaterialApp(
        theme: MachTokens.islandsDark.toThemeData(),
        home: Scaffold(
          body: StatefulBuilder(
            builder: (BuildContext ctx, StateSetter setState) => InteractiveCodeEditor(
              client: client,
              snapshot: snap,
              onSnapshotUpdated: (EditorDisplaySnapshotDto next) => setState(() => snap = next),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final Offset canvasCenter = tester.getCenter(find.byType(CodeCanvas));

    // Simulate a two-finger laptop touchpad scroll (PointerPanZoomStart -> Update -> End).
    final TestGesture trackpad = await tester.createGesture(
      kind: PointerDeviceKind.trackpad,
      pointer: 42,
    );
    await trackpad.panZoomStart(canvasCenter);
    await tester.pump();
    await trackpad.panZoomUpdate(canvasCenter, pan: const Offset(0, -120));
    await tester.pumpAndSettle();
    await trackpad.panZoomUpdate(canvasCenter, pan: const Offset(0, -240));
    await tester.pumpAndSettle();
    await trackpad.panZoomEnd();
    await tester.pumpAndSettle();

    // Must have scrolled down with ZERO selection commands dispatched!
    expect(snap.startLine, greaterThan(0));
    expect(client.dispatchedCommands, isNot(contains('editor.setSelections')));
    expect(client.dispatchedCommands, isNot(contains('editor.rectangularSelect')));

    // Normal mouse click-and-drag MUST still select text cleanly.
    final TestGesture mouse = await tester.startGesture(
      canvasCenter,
      kind: PointerDeviceKind.mouse,
      buttons: kPrimaryMouseButton,
    );
    await mouse.moveBy(const Offset(40, 12));
    await tester.pump();
    await mouse.moveBy(const Offset(40, 12));
    await tester.pumpAndSettle();
    await mouse.up();
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('editor.setSelections'));
  });
}

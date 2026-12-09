import 'dart:ui' show PointerDeviceKind;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets('Tier 3: Tab expands Live Template (iferr) inside CodeCanvas', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Focus editor at offset 0, insert `iferr`, and press Tab!
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();

    await client.dispatchCommand('editor.typeText', <String, dynamic>{
      'docId': 'engine/session/session.go',
      'text': 'iferr',
    });
    await tester.sendKeyEvent(LogicalKeyboardKey.tab);
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('editor.expandTemplate'));
    expect(client.currentBufferText, contains('if err != nil {'));
  });

  testWidgets('Tier 3: Ctrl+Hover underlines symbol and Ctrl+Click dispatches navigate.goToDeclaration', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    final Finder canvasFinder = find.byType(CodeCanvas).first;
    final CodeCanvasRenderBox box = tester.renderObject<CodeCanvasRenderBox>(canvasFinder);
    final Offset topLeft = tester.getTopLeft(canvasFinder);

    // Line 4 (index 3) is `type Session struct {` -> col 6 is inside `Session`.
    final Offset sessionPos = topLeft +
        Offset(
          CodeCanvasRenderBox.gutterWidth + CodeCanvasRenderBox.horizontalPadding + 6 * box.charWidth,
          CodeCanvasRenderBox.topPadding + 3 * box.lineHeight + box.lineHeight / 2,
        );

    // Hold Ctrl and hover over `Session`.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    final TestGesture mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await mouse.addPointer(location: Offset.zero);
    await mouse.moveTo(sessionPos);
    await tester.pump();

    final CodeCanvas hoveredCanvas = tester.widget<CodeCanvas>(canvasFinder);
    expect(hoveredCanvas.ctrlHoveredSymbol?.symbol, equals('Session'));
    expect(hoveredCanvas.ctrlHoveredSymbol?.lineNumber, equals(4));

    // Ctrl+Click jumps to declaration.
    await tester.tapAt(sessionPos);
    await tester.pumpAndSettle();
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await mouse.removePointer();

    expect(client.dispatchedCommands, contains('navigate.goToDeclaration'));
  });

  testWidgets('Tier 3: CodeCanvas paints LSP Inlay Hints cleanly without layout or paint errors', (
    WidgetTester tester,
  ) async {
    const EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto(
      docId: 'hints.go',
      path: 'hints.go',
      language: 'go',
      revision: 1,
      dirty: false,
      totalLines: 2,
      startLine: 0,
      activeLine: 0,
      lines: <DisplayLineDto>[
        DisplayLineDto(
          lineNumber: 1,
          text: 'name := "mach"',
          inlayHints: <InlayHintSpanDto>[
            InlayHintSpanDto(col: 4, label: ': string', kind: 'type'),
          ],
        ),
        DisplayLineDto(
          lineNumber: 2,
          text: 'count := 42',
          inlayHints: <InlayHintSpanDto>[
            InlayHintSpanDto(col: 5, label: ': int', kind: 'type'),
          ],
        ),
      ],
    );

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SizedBox(
            width: 800,
            height: 200,
            child: CodeCanvas(
              snapshot: snap,
              tokens: MachTokens.islandsDark,
              ctrlHoveredSymbol: const CtrlHoverSymbol(
                lineNumber: 1,
                startCol: 0,
                endCol: 4,
                symbol: 'name',
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.byType(CodeCanvas), findsOneWidget);
  });
}

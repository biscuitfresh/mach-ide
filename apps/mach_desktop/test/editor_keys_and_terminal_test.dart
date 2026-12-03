import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets(
      'Tab/Shift+Tab indent, Ctrl+S format-on-save, Ctrl+Alt+L format, Shift+Enter, and Esc unfocus',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Focus the CodeCanvas editor.
    final Finder canvasFinder = find.byType(CodeCanvas).first;
    await tester.tap(canvasFinder);
    await tester.pumpAndSettle();

    // 1. Tab indents code instead of jumping focus away.
    await tester.sendKeyEvent(LogicalKeyboardKey.tab);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.indent'));
    expect(client.lastCommandParams['editor.indent']?['direction'], 'indent');

    // 2. Shift+Tab unindents cleanly.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.tab);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pumpAndSettle();
    expect(client.lastCommandParams['editor.indent']?['direction'], 'unindent');

    // 3. Shift+Enter starts a new line below without splitting current line.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.newlineIndent'));
    expect(client.lastCommandParams['editor.newlineIndent']?['mode'], 'below');

    // 4. Ctrl+Alt+L triggers explicit editor.format.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.altLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyL);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.altLeft);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.format'));

    // 5. Ctrl+S saves and refreshes formatted Go buffer.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyS);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('doc.save'));

    // 6. Escape cleanly exits editor focus (zero focus traps).
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(FocusManager.instance.primaryFocus?.debugLabel, isNot('MachCodeEditorFocus'));
  });

  testWidgets('CodeCanvas expands Go tabs to 4-column visual stops for carets and hit-testing', (
    WidgetTester tester,
  ) async {
    const EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto(
      docId: 'main.go',
      path: 'main.go',
      language: 'go',
      revision: 1,
      dirty: false,
      totalLines: 1,
      startLine: 0,
      activeLine: 0,
      lines: <DisplayLineDto>[
        DisplayLineDto(
          lineNumber: 1,
          text: '\tfmt.Println()',
          byteOffsetStart: 0,
          colOffsetStart: 0,
          wrapSegment: 0,
          tokens: <TokenSpanDto>[],
          diagnostics: <DiagnosticSpanDto>[],
        ),
      ],
      selections: <SelectionViewDto>[
        SelectionViewDto(
          anchorOffset: 1,
          headOffset: 1,
          anchorLine: 0,
          anchorCol: 1,
          headLine: 0,
          headCol: 1,
        ),
      ],
    );

    await tester.pumpWidget(
      Directionality(
        textDirection: TextDirection.ltr,
        child: SizedBox(
          width: 600,
          height: 200,
          child: CodeCanvas(
            snapshot: snap,
            tokens: MachTokens.islandsDark,
            tabSize: 4,
            hasFocus: true,
          ),
        ),
      ),
    );
    await tester.pump();

    final CodeCanvasRenderBox box = tester.renderObject(find.byType(CodeCanvas));
    final double expectedCaretX =
        CodeCanvasRenderBox.gutterWidth + CodeCanvasRenderBox.horizontalPadding + 4 * box.charWidth;
    expect(box.caretLocalOffset().dx, closeTo(expectedCaretX, 0.5));

    // Clicking visually at column 4 (just after the 4-space tab expansion) hits byte offset 1 (`f`).
    final CanvasHitPosition? hit = box.hitTestPosition(Offset(expectedCaretX + 0.1, 12.0));
    expect(hit, isNotNull);
    expect(hit!.byteOffset, 1);
  });

  testWidgets('Full-height integrated terminal supports inline prompt, command history, and clear', (
    WidgetTester tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Open TERMINAL tab.
    await tester.tap(find.text('TERMINAL'));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_terminal_screen')), findsOneWidget);
    // Full terminal surface occupies real vertical height (not a 1-line strip).
    final Size screenSize = tester.getSize(find.byKey(const Key('mach_terminal_screen')));
    expect(screenSize.height, greaterThan(100.0));

    // Run a command via inline EditableText + Run button.
    await tester.enterText(find.byType(EditableText), 'go version');
    await tester.tap(find.text('Run'));
    await tester.pumpAndSettle();
    expect(find.text('\$ go version'), findsOneWidget);

    // ArrowUp recalls previous command into the inline prompt.
    await tester.tap(find.byKey(const Key('mach_terminal_screen')));
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pump();
    final EditableText prompt = tester.widget<EditableText>(find.byType(EditableText));
    expect(prompt.controller.text, 'go version');

    // Clear command wipes visible terminal scrollback cleanly.
    await tester.enterText(find.byType(EditableText), 'clear');
    await tester.tap(find.text('Run'));
    await tester.pumpAndSettle();
    expect(find.text('\$ go version'), findsNothing);
  });
}

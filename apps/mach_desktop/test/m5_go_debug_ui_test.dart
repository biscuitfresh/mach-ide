import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M5: gutter breakpoint toggle, Go t.Run gutter execution, Ctrl+B declaration & Delve Debug dock',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    final Finder canvasFinder = find.byType(CodeCanvas);
    final Offset topLeft = tester.getTopLeft(canvasFinder);
    final CodeCanvasRenderBox box = tester.renderObject<CodeCanvasRenderBox>(canvasFinder);

    // 1. Click left breakpoint gutter margin on line 10 (`t.Run(...)`, index 9).
    final double line10Y =
        CodeCanvasRenderBox.topPadding + 9 * box.lineHeight + box.lineHeight / 2;
    await tester.tapAt(topLeft + Offset(10.0, line10Y));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('debug.setBreakpoint'));

    // 2. Click Go gutter play icon on line 10 -> runs `go.runTarget` for the `t.Run` subtest.
    await tester.tapAt(topLeft + Offset(CodeCanvasRenderBox.gutterWidth - 8.0, line10Y));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('go.runTarget'));
    expect(find.textContaining('PASS:'), findsOneWidget);

    // 3. Press Ctrl+B inside focused editor -> dispatches `navigate.goToDeclaration`.
    await tester.tapAt(topLeft + const Offset(CodeCanvasRenderBox.gutterWidth + 20, 14));
    await tester.pumpAndSettle();
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyB);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('navigate.goToDeclaration'));

    // 4. Switch bottom dock to `DEBUG (DELVE)` and launch Delve -> honest unattached status.
    await tester.tap(find.text('DEBUG (DELVE)'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Debug Go Target (Delve)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('debug.startDelve'));
    expect(client.dispatchedCommands, contains('debug.inspect'));
    expect(find.textContaining('attached: false'), findsOneWidget);
  });
}

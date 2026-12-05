import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/editor/interactive_editor.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets('Diagnostic squiggles wait during active typing and appear after idle pause or save',
      (WidgetTester tester) async {
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    EditorDisplaySnapshotDto snap = client.buildSnapshot();

    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark().copyWith(
          extensions: const <ThemeExtension<dynamic>>[MachTokens.islandsDark],
        ),
        home: StatefulBuilder(
          builder: (BuildContext ctx, StateSetter setState) {
            return Scaffold(
              body: InteractiveCodeEditor(
                client: client,
                snapshot: snap,
                onSnapshotUpdated: (EditorDisplaySnapshotDto next) =>
                    setState(() => snap = next),
              ),
            );
          },
        ),
      ),
    );
    await tester.pumpAndSettle();

    // Focus the editor canvas.
    await tester.tap(find.byType(CodeCanvas));
    await tester.pumpAndSettle();

    final CodeCanvasRenderBox box =
        tester.renderObject<CodeCanvasRenderBox>(find.byType(CodeCanvas));
    expect(box.suppressedDiagnosticLine, isNull);

    // Type a character -> diagnostic squiggles on the active line are suppressed during typing.
    await tester.sendKeyEvent(LogicalKeyboardKey.keyX);
    await tester.pump(const Duration(milliseconds: 50));
    expect(box.suppressedDiagnosticLine, equals(snap.activeLine + 1));

    // Keep typing at 400ms -> resets the 650ms grace timer so squiggles stay suppressed.
    await tester.pump(const Duration(milliseconds: 400));
    await tester.sendKeyEvent(LogicalKeyboardKey.keyY);
    await tester.pump(const Duration(milliseconds: 400));
    expect(box.suppressedDiagnosticLine, equals(snap.activeLine + 1));

    // Pause > 650ms -> grace period expires and squiggles are allowed to paint.
    await tester.pump(const Duration(milliseconds: 350));
    expect(box.suppressedDiagnosticLine, isNull);

    // Type again, then immediately hit Ctrl+S -> save reveals diagnostics immediately.
    await tester.sendKeyEvent(LogicalKeyboardKey.keyZ);
    await tester.pump(const Duration(milliseconds: 50));
    expect(box.suppressedDiagnosticLine, equals(snap.activeLine + 1));

    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyS);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pump(const Duration(milliseconds: 50));
    expect(box.suppressedDiagnosticLine, isNull);
  });
}

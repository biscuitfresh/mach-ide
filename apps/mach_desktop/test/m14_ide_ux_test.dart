import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M14: Inline Completion popup, Quick Docs hover card, clickable PROBLEMS jump & conditional breakpoint dialog',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    client.previewProblems.add(<String, dynamic>{
      'path': 'engine/session/session.go',
      'line': 6,
      'col': 5,
      'severity': 'error',
      'source': 'go/parser',
      'message': 'expected operand, found }',
    });

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.0));
    await tester.pumpAndSettle();

    // 1. Open inline Completion Popup (`code.complete`) and accept `CommandRegistry`.
    await tester.tap(find.byTooltip('Code Completion (Ctrl+Space)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('code.complete'));
    expect(find.byKey(const Key('mach_completion_popup')), findsOneWidget);
    expect(find.text('CommandRegistry'), findsOneWidget);

    await tester.tap(find.text('CommandRegistry'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_completion_popup')), findsNothing);
    expect(client.currentBufferText, contains('CommandRegistry'));

    // 2. Open Quick Documentation / Hover Card (`code.hover`), then dismiss.
    await tester.tap(find.byTooltip('Quick Documentation / Hover (Ctrl+Q)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('code.hover'));
    expect(find.byKey(const Key('mach_hover_card')), findsOneWidget);
    await tester.tap(find.byTooltip('Close Quick Docs (Esc)'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_hover_card')), findsNothing);

    // 3. Clickable PROBLEMS dock jumps directly to diagnostic line & col.
    await tester.tap(find.text('PROBLEMS'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.problems'));
    final Finder probRow = find.textContaining('expected operand, found }');
    expect(probRow, findsOneWidget);
    await tester.tap(probRow);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.setSelections'));
    expect(find.textContaining('Ln 6, Col 5'), findsOneWidget);

    // 4. Right-click on line 4 breakpoint gutter opens interactive Breakpoint Condition dialog.
    final Offset canvasTopLeft = tester.getTopLeft(find.byType(CodeCanvas));
    final Offset line4Gutter = canvasTopLeft + const Offset(10.0, 6.0 + 3 * 21.0 + 10.0);
    await tester.tapAt(line4Gutter, buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_bp_condition_input')), findsOneWidget);
    await tester.enterText(find.byKey(const Key('mach_bp_condition_input')), 'count > 5');
    await tester.tap(find.text('Save Breakpoint'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('debug.setBreakpoint'));
  });
}

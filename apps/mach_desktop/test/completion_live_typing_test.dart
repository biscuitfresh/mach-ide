import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/editor/completion_popup.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'Editor keeps focus and lets you keep typing + live-filters most probable option while completion popup is open',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Focus CodeCanvas and open completion popup with Ctrl+Space.
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();
    expect(FocusManager.instance.primaryFocus?.debugLabel, 'MachCodeEditorFocus');

    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.space);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    // Popup is visible AND editor STILL holds keyboard focus!
    expect(find.byKey(const Key('mach_completion_popup')), findsOneWidget);
    expect(FocusManager.instance.primaryFocus?.debugLabel, 'MachCodeEditorFocus');

    // 2. Keep typing 'S', 't', 'u' directly while popup is open -> live filters so StubIndex is #1!
    await tester.sendKeyEvent(LogicalKeyboardKey.keyS);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.keyT);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.keyU);
    await tester.pumpAndSettle();

    expect(FocusManager.instance.primaryFocus?.debugLabel, 'MachCodeEditorFocus');
    expect(client.dispatchedCommands, contains('editor.typeText'));

    final CompletionPopup popup =
        tester.widget<CompletionPopup>(find.byType(CompletionPopup));
    expect(popup.items, isNotEmpty);
    expect(popup.items.first['label'], 'StubIndex');
    expect(popup.selectedIndex, 0);

    // 3. Pressing Tab accepts the top most probable candidate and closes the popup.
    await tester.sendKeyEvent(LogicalKeyboardKey.tab);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_completion_popup')), findsNothing);
    expect(FocusManager.instance.primaryFocus?.debugLabel, 'MachCodeEditorFocus');
  });
}

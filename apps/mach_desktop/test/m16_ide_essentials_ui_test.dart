import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M16: Smart quotes + pair-backspace, idle auto-save, Local History viewer, Go to Line, File Structure, Rename Symbol, and Breadcrumbs',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Breadcrumb bar shows workspace path segments & action buttons.
    expect(find.byKey(const Key('mach_breadcrumb_bar')), findsOneWidget);
    expect(find.text('session.go'), findsWidgets);

    // Focus CodeCanvas and move to end of line 0.
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.end);
    await tester.pumpAndSettle();

    // 2. Typing `"` auto-closes to `""` and moves caret between them.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.quote);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pumpAndSettle();
    expect(client.lastCommandParams['editor.typeText']?['text'], '""');

    // Pair-backspace between `""` deletes both quotes (deleteForward + backspace).
    await tester.sendKeyEvent(LogicalKeyboardKey.backspace);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.deleteForward'));
    expect(client.dispatchedCommands, contains('editor.backspace'));

    // 3. Idle Auto-Save fires after 1.5s pause and records a Local History snapshot.
    await tester.pump(const Duration(milliseconds: 1650));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('doc.save'));
    expect(client.lastCommandParams['doc.save']?['reason'], 'autosave');
    expect(client.lastCommandParams['doc.save']?['skipFormat'], isTrue);

    // 4. Local History viewer dialog opens, shows diff, and restores snapshot.
    await tester.tap(find.byKey(const Key('mach_breadcrumb_history_btn')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Local History'), findsOneWidget);
    expect(client.dispatchedCommands, contains('vcs.localHistory'));
    expect(client.dispatchedCommands, contains('vcs.localHistoryDiff'));
    await tester.tap(find.byKey(const Key('mach_local_history_restore_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.restoreHistory'));

    // 5. File Structure (Ctrl+F12) lists symbols in session.go and jumps cleanly.
    await tester.tap(find.byKey(const Key('mach_breadcrumb_structure_btn')));
    await tester.pumpAndSettle();
    expect(find.textContaining('File Structure'), findsOneWidget);
    expect(find.textContaining('type Session struct'), findsOneWidget);
    await tester.tap(find.textContaining('type Session struct'));
    await tester.pumpAndSettle();
    expect(find.textContaining('File Structure'), findsNothing);

    // 6. Go to Line (Ctrl+G) jumps to line 9.
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyG);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(find.text('Go to Line / Column'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('mach_goto_line_input')), '9');
    await tester.tap(find.byKey(const Key('mach_goto_line_submit')));
    await tester.pumpAndSettle();
    expect(find.text('Go to Line / Column'), findsNothing);

    // 7. Rename Symbol (Shift+F6) dispatches multi-file refactor.rename.
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.f6);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pumpAndSettle();
    expect(find.text('Rename Symbol'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('mach_rename_symbol_input')), 'EngineSession');
    await tester.tap(find.byKey(const Key('mach_rename_symbol_apply_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('refactor.rename'));
  });
}

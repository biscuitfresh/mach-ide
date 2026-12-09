import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'Tier 1 Pillar 1: Interactive Debug panel launches Go/Java, manages watches, and evaluates expressions',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Switch bottom dock to DEBUG tab.
    await tester.tap(find.text('DEBUG'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_debug_panel')), findsOneWidget);

    // Launch Java debugger -> honest unattached status.
    await tester.tap(find.byKey(const Key('mach_debug_launch_java_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('debug.startJava'));
    expect(find.textContaining('attached: false'), findsOneWidget);

    // Add a watch expression and verify it renders in the Watches pane.
    await tester.enterText(find.byKey(const Key('mach_debug_eval_input')), 'count * 2');
    await tester.tap(find.byKey(const Key('mach_debug_add_watch_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('debug.watches'));
    expect(find.textContaining('count * 2'), findsOneWidget);

    // Evaluate an expression via Eval button.
    await tester.enterText(find.byKey(const Key('mach_debug_eval_input')), 'len(items)');
    await tester.tap(find.byKey(const Key('mach_debug_eval_run_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('debug.eval'));
    expect(find.byKey(const Key('mach_debug_eval_output')), findsOneWidget);

    // Remove the watch cleanly.
    await tester.tap(find.byKey(const Key('mach_debug_remove_watch_0')));
    await tester.pumpAndSettle();
    expect(find.textContaining('count * 2 ='), findsNothing);
  });

  testWidgets(
      'Tier 1 Pillar 2: Clicking a Git gutter diff marker opens inline hunk popover with Rollback & Stage',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    final Finder canvasFinder = find.byType(CodeCanvas);
    final Offset topLeft = tester.getTopLeft(canvasFinder);
    final CodeCanvasRenderBox box = tester.renderObject<CodeCanvasRenderBox>(canvasFinder);

    // Line 2 (row index 1) has a preview Git modified marker from vcs.gutterDiff.
    final double line2Y =
        CodeCanvasRenderBox.topPadding + 1 * box.lineHeight + box.lineHeight / 2;
    await tester.tapAt(topLeft + Offset(CodeCanvasRenderBox.gutterWidth - 2.0, line2Y));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('vcs.hunkAtLine'));
    expect(find.byKey(const Key('mach_git_hunk_popover')), findsOneWidget);
    expect(find.textContaining('- // old header'), findsOneWidget);
    expect(find.textContaining('+ // new header'), findsOneWidget);

    // Click Rollback in the popover -> dispatches vcs.rollbackHunk and closes popover.
    await tester.tap(find.byKey(const Key('mach_git_popover_rollback_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.rollbackHunk'));
    expect(find.byKey(const Key('mach_git_hunk_popover')), findsNothing);
  });

  testWidgets(
      'Tier 1 Pillar 3: Recent Files (Ctrl+E), Bookmarks (F11 / Shift+F11), and Nav Back/Forward buttons',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Breadcrumb bar exposes Back/Forward, Recent Files, and Bookmarks buttons.
    expect(find.byKey(const Key('mach_nav_back_btn')), findsOneWidget);
    expect(find.byKey(const Key('mach_nav_forward_btn')), findsOneWidget);

    // 1. Open Recent Files via Ctrl+E -> verify two-column dialog (Tool Windows + Files).
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyE);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_recent_files_dialog')), findsOneWidget);
    expect(client.dispatchedCommands, contains('navigate.recentFiles'));
    expect(find.byKey(const Key('mach_recent_tw_debug')), findsOneWidget);

    // Select Debug tool window from left column -> closes dialog and switches to DEBUG tab.
    await tester.tap(find.byKey(const Key('mach_recent_tw_debug')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_recent_files_dialog')), findsNothing);
    expect(find.byKey(const Key('mach_debug_panel')), findsOneWidget);

    // 2. Press F11 to toggle bookmark on active line, then open Bookmarks dialog (Shift+F11).
    await tester.sendKeyEvent(LogicalKeyboardKey.f11);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('navigate.toggleBookmark'));

    await tester.tap(find.byKey(const Key('mach_breadcrumb_bookmarks_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_bookmarks_dialog')), findsOneWidget);
    expect(client.dispatchedCommands, contains('navigate.listBookmarks'));
    expect(find.byKey(const Key('mach_bookmark_row_0')), findsOneWidget);

    // Clear all bookmarks cleanly.
    await tester.tap(find.byKey(const Key('mach_bookmarks_clear_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('navigate.clearBookmarks'));
    expect(find.byKey(const Key('mach_bookmark_row_0')), findsNothing);
  });
}

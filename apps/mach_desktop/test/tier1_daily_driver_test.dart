import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

Widget _wrapShell(FallbackPreviewEngineClient client) {
  return MachApp(client: client, showStartupSplash: false);
}

void main() {
  testWidgets('Tier 1 Pillar 1: external file watch auto-reloads clean doc and surfaces conflict banner for dirty doc', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient(
      enableLiveFileWatch: true,
    );
    await tester.pumpWidget(_wrapShell(client));
    await tester.pump(const Duration(milliseconds: 50));

    // 1. External edit to clean open buffer -> auto-reloaded on next poll tick.
    client.simulateExternalFileChange(
      reloadedDocId: 'engine/session/session.go',
      reloadedContent: '// Updated by external tool (Claude Code)\npackage session\n',
      treeChanged: true,
      gitChanged: true,
    );
    await tester.pump(const Duration(milliseconds: 650));
    await tester.pump(const Duration(milliseconds: 50));

    expect(client.dispatchedCommands, contains('workspace.pollChanges'));
    final CodeCanvas canvasAfterReload = tester.widget<CodeCanvas>(find.byType(CodeCanvas).first);
    expect(
      canvasAfterReload.snapshot.lines.first.text,
      contains('Updated by external tool'),
    );

    // 2. External edit while buffer is dirty -> shows disk conflict banner with Reload / Keep.
    client.simulateExternalFileChange(
      conflictDocId: 'engine/session/session.go',
      conflictDiskContent: '// Disk version v3\npackage session\n',
    );
    await tester.pump(const Duration(milliseconds: 650));
    await tester.pump(const Duration(milliseconds: 50));

    expect(find.byKey(const Key('mach_disk_conflict_banner')), findsOneWidget);
    expect(find.byKey(const Key('mach_conflict_reload_btn')), findsOneWidget);
    expect(find.byKey(const Key('mach_conflict_keep_btn')), findsOneWidget);

    // Clicking Reload from Disk dispatches doc.reload and clears the banner.
    await tester.tap(find.byKey(const Key('mach_conflict_reload_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('doc.reload'));
    expect(find.byKey(const Key('mach_disk_conflict_banner')), findsNothing);
    final CodeCanvas canvasAfterDiskReload =
        tester.widget<CodeCanvas>(find.byType(CodeCanvas).first);
    expect(
      canvasAfterDiskReload.snapshot.lines.first.text,
      contains('Disk version v3'),
    );
  });

  testWidgets('Tier 1 Pillar 2: Open to the Side mounts two independent files side-by-side and collapses on close', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(_wrapShell(client));
    await tester.pumpAndSettle();

    expect(find.byType(CodeCanvas), findsOneWidget);
    expect(find.byKey(const Key('mach_secondary_tab_strip')), findsNothing);

    // Right-click a DIFFERENT file in the Project tree ('go.mod') and choose 'Open to the Side'.
    final Finder goModRow = find.text('go.mod');
    expect(goModRow, findsOneWidget);
    await tester.tapAt(tester.getCenter(goModRow), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();

    expect(find.text('Open to the Side'), findsOneWidget);
    await tester.tap(find.text('Open to the Side'));
    await tester.pumpAndSettle();

    // Two independent CodeCanvas panes are now mounted showing two DIFFERENT files!
    expect(find.byType(CodeCanvas), findsNWidgets(2));
    expect(find.byKey(const Key('mach_secondary_tab_strip')), findsOneWidget);

    final List<CodeCanvas> canvases = tester.widgetList<CodeCanvas>(find.byType(CodeCanvas)).toList();
    expect(canvases[0].snapshot.docId, equals('engine/session/session.go'));
    expect(canvases[1].snapshot.docId, equals('go.mod'));
    expect(canvases[0].snapshot.docId, isNot(equals(canvases[1].snapshot.docId)));

    // Closing the last tab in pane 2 collapses split view cleanly back to single pane.
    await tester.tap(find.byKey(const Key('mach_close_secondary_tab_go.mod')));
    await tester.pumpAndSettle();

    expect(find.byType(CodeCanvas), findsOneWidget);
    expect(find.byKey(const Key('mach_secondary_tab_strip')), findsNothing);
  });

  testWidgets('Tier 1 Pillar 3: streaming run populates Test Results Tree, stack links, and Re-run Failed', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient(
      enableStreamingRun: true,
    );
    await tester.pumpWidget(_wrapShell(client));
    await tester.pumpAndSettle();

    // Click Go gutter play icon on line 9 (TestPanicHuntSweepsEveryRegisteredCommand) -> launches run.start!
    final Finder canvasFinder = find.byType(CodeCanvas).first;
    final CodeCanvasRenderBox box = tester.renderObject<CodeCanvasRenderBox>(canvasFinder);
    final Offset topLeft = tester.getTopLeft(canvasFinder);
    final double playX = topLeft.dx + CodeCanvasRenderBox.gutterWidth - 8.5;
    final double line9Y =
        topLeft.dy + CodeCanvasRenderBox.topPadding + 8 * box.lineHeight + box.lineHeight / 2;

    await tester.tapAt(Offset(playX, line9Y));
    await tester.pump(const Duration(milliseconds: 100));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('run.start'));
    expect(client.dispatchedCommands, contains('run.poll'));
    expect(find.byKey(const Key('mach_test_results_tree')), findsOneWidget);
    expect(find.byKey(const Key('mach_output_selectable_text')), findsOneWidget);
    expect(find.text('TestMath'), findsOneWidget);
    expect(find.text('add'), findsOneWidget);
    expect(find.text('fail_case'), findsOneWidget);
    expect(find.byKey(const Key('mach_run_rerun_failed_btn')), findsOneWidget);

    // Click Re-run Failed -> dispatches run.start targeting the leaf failed subtest!
    await tester.tap(find.byKey(const Key('mach_run_rerun_failed_btn')));
    await tester.pump(const Duration(milliseconds: 100));
    await tester.pumpAndSettle();

    expect(
      client.lastCommandParams['run.start']?['target'],
      equals('TestMath/fail_case'),
    );
    expect(find.text('PASSED'), findsOneWidget);
  });
}

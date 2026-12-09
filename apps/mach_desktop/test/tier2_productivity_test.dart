import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets('Tier 2 Pillar 4: Replace in Files (Ctrl+Shift+R) and Find Usages (Alt+F7)', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Focus the editor shell so CallbackShortcuts receives Ctrl+Shift+R.
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();

    // 1. Ctrl+Shift+R opens Replace in Files mode directly.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyR);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    expect(find.text('Replace in Files'), findsOneWidget);
    expect(find.byKey(const Key('mach_replace_in_files_input')), findsOneWidget);

    await tester.enterText(find.byKey(const Key('mach_find_in_files_input')), 'CommandRegistry');
    await tester.enterText(find.byKey(const Key('mach_replace_in_files_input')), 'ActionRegistry');
    await tester.pump(const Duration(milliseconds: 200));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_replace_in_files_apply_btn')), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_replace_in_files_apply_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('navigate.replaceInFiles'));
    expect(client.lastCommandParams['navigate.replaceInFiles']?['previewOnly'], isFalse);
    final CodeCanvas updatedCanvas = tester.widget<CodeCanvas>(find.byType(CodeCanvas).first);
    expect(
      updatedCanvas.snapshot.lines.any((DisplayLineDto l) => l.text.contains('ActionRegistry')),
      isTrue,
    );

    // 2. Alt+F7 runs Find Usages and opens the docked USAGES panel grouped by file.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.altLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.f7);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.altLeft);
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('navigate.findUsages'));
    expect(find.byKey(const Key('mach_usages_panel')), findsOneWidget);
    expect(find.text('DEF'), findsAtLeastNWidgets(1));
  });

  testWidgets('Tier 2 Pillar 5: Settings > SDKs & Build Tools shows one-click jdtls, gopls, and dlv installers', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Focus the editor shell, then open Settings (Ctrl+Alt+S) and switch to SDKs & Build Tools.
    await tester.tap(find.byType(CodeCanvas).first);
    await tester.pumpAndSettle();
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.altLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyS);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.altLeft);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_settings_nav_sdks')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_settings_lsp_section_header')), findsOneWidget);
    expect(find.byKey(const Key('mach_settings_download_jdtls_btn')), findsOneWidget);
    expect(find.byKey(const Key('mach_settings_download_gopls_btn')), findsOneWidget);
    expect(find.byKey(const Key('mach_settings_download_dlv_btn')), findsOneWidget);

    // Scroll into view & click one-click jdtls installer.
    await tester.ensureVisible(find.byKey(const Key('mach_settings_download_jdtls_btn')));
    await tester.tap(find.byKey(const Key('mach_settings_download_jdtls_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('toolchains.install'));
    expect(client.lastCommandParams['toolchains.install']?['tool'], equals('jdtls'));
    expect(find.textContaining('1.43.0 · managed'), findsOneWidget);
  });

  testWidgets('Tier 2 Pillar 6: Inline Git Blame, Git Stash Save/Pop, and Side-by-Side Diff Viewer', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // 1. Inline Git Blame annotation appears in breadcrumb bar for active cursor line.
    expect(client.dispatchedCommands, contains('vcs.blame'));
    expect(find.byKey(const Key('mach_inline_blame_chip')), findsOneWidget);
    expect(find.textContaining('Mach Maintainer'), findsOneWidget);

    // 2. Open GIT dock -> Stash Save & Pop.
    await tester.tap(find.text('GIT'));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_vcs_stash_btn')), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_vcs_stash_btn')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_vcs_stash_dialog')), findsOneWidget);
    await tester.enterText(find.byKey(const Key('mach_vcs_stash_msg_input')), 'wip tier2');
    await tester.tap(find.byKey(const Key('mach_vcs_stash_save_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('vcs.stashSave'));
    expect(find.text('Stash (1)'), findsOneWidget);

    // Pop the stash back.
    await tester.tap(find.byKey(const Key('mach_vcs_stash_btn')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_vcs_stash_pop_0')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.stashPop'));

    // 3. Open Side-by-Side Diff Viewer for selected modified file.
    expect(find.byKey(const Key('mach_vcs_side_by_side_btn')), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_vcs_side_by_side_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('vcs.sideBySideDiff'));
    expect(find.byKey(const Key('mach_side_by_side_diff_dialog')), findsOneWidget);
    expect(find.text('const timeout = 15'), findsOneWidget);
    expect(find.text('const timeout = 30'), findsOneWidget);
    expect(find.byKey(const Key('mach_sbs_stage_hunk_0_btn')), findsOneWidget);
    expect(find.byKey(const Key('mach_sbs_rollback_hunk_0_btn')), findsOneWidget);
  });
}

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'Running from gutter/sidebar adds to top Run dropdown and Edit Configurations customizes list',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Click the gutter Play icon next to `func TestPanicHuntSweepsEveryRegisteredCommand` (line 9, rowIdx 8).
    final Finder canvasFinder = find.byType(CodeCanvas).first;
    final CodeCanvasRenderBox box = tester.renderObject(canvasFinder);
    final Offset canvasTopLeft = tester.getTopLeft(canvasFinder);
    final double playX = canvasTopLeft.dx + CodeCanvasRenderBox.gutterWidth - 8.5;
    final double playY =
        canvasTopLeft.dy + CodeCanvasRenderBox.topPadding + 8 * box.lineHeight + box.lineHeight / 2;
    await tester.tapAt(Offset(playX, playY));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('go.runTarget'));
    expect(client.dispatchedCommands, contains('run.listConfigurations'));
    // Newly created gutter run configuration is automatically selected in the top dropdown!
    expect(
      find.text('Go Test (TestPanicHuntSweepsEveryRegisteredCommand)'),
      findsOneWidget,
    );

    // 2. Open "Edit Configurations…" directly from the top Run dropdown.
    await tester.tap(find.byKey(const Key('mach_run_config_dropdown')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Edit Configurations…').last);
    await tester.pumpAndSettle();

    expect(find.text('Run / Debug Configurations'), findsOneWidget);

    // 3. Add a custom configuration and save it.
    await tester.tap(find.byKey(const Key('mach_run_cfg_add_btn')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('mach_run_cfg_name_field')), 'My Custom Runner');
    await tester.enterText(find.byKey(const Key('mach_run_cfg_target_field')), './cmd/server');
    await tester.enterText(find.byKey(const Key('mach_run_cfg_args_field')), '--port 9000');
    await tester.enterText(find.byKey(const Key('mach_run_cfg_env_field')), 'ENV=dev');
    await tester.tap(find.byKey(const Key('mach_run_cfg_save_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('run.saveConfiguration'));
    expect(client.lastCommandParams['run.saveConfiguration']?['name'], 'My Custom Runner');
    expect(
      client.lastCommandParams['run.saveConfiguration']?['env'],
      <String>['ENV=dev'],
    );

    // 4. Reorder the newly added configuration upward.
    await tester.tap(find.byKey(const Key('mach_run_cfg_up_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('run.reorderConfigurations'));

    // 5. Delete a configuration.
    await tester.tap(find.byKey(const Key('mach_run_cfg_delete_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('run.deleteConfiguration'));

    // 6. Close dialog cleanly.
    await tester.tap(find.text('Close'));
    await tester.pumpAndSettle();
    expect(find.text('Run / Debug Configurations'), findsNothing);
  });
}

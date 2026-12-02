import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M7: Alt+Enter Context Actions popup applies intention and PROBLEMS tab inspects workspace diagnostics',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Open Context Actions (Alt+Enter) via lightbulb button and apply JSON struct tags.
    await tester.tap(find.byTooltip('Show Context Actions (Alt+Enter)'));
    await tester.pumpAndSettle();
    expect(find.text('Context Actions (Alt+Enter)'), findsOneWidget);
    expect(find.text('Add JSON struct tags to exported fields'), findsOneWidget);

    await tester.tap(find.text('Add JSON struct tags to exported fields'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('code.contextActions'));

    // 2. Open PROBLEMS bottom dock tab -> dispatches `workspace.problems`.
    await tester.tap(find.text('PROBLEMS'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.problems'));
    expect(find.textContaining('Problems: 0 errors, 0 warnings'), findsOneWidget);
  });
}

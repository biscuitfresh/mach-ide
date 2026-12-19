import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets('MachShell mounts virtualized CodeCanvas without TextField and dispatches commands',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient fakeClient = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: fakeClient));
    await tester.pumpAndSettle();

    // Architectural rule check: editor viewport uses CodeCanvas (LeafRenderObjectWidget), never TextField.
    expect(find.byType(CodeCanvas), findsOneWidget);
    expect(find.byType(TextField), findsNothing);

    // Trigger Flutter Stateful Hot Reload command button and verify command dispatch through seam.
    await tester.tap(find.byTooltip('Flutter Stateful Hot Reload (Ctrl+\\)'));
    await tester.pumpAndSettle();
    expect(fakeClient.dispatchedCommands, contains('flutter.hotReload'));

    // Open Search Everywhere palette via toolbar button and execute workspace.inspect.
    await tester.tap(find.byTooltip('Search Everywhere (Double Shift · Ctrl+Shift+A)'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Search Everywhere'), findsOneWidget);

    await tester.tap(find.text('Inspect Workspace'));
    await tester.pumpAndSettle();
    expect(fakeClient.dispatchedCommands, contains('workspace.inspect'));
  });
}

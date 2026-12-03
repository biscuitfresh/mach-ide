import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'New Project wizard lists templates, scaffolds project & switches active workspace; Open Folder works',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.0));
    await tester.pumpAndSettle();

    // 1. Open New Project wizard from the top header bar.
    await tester.tap(find.byTooltip('New Project… (Ctrl+Shift+N)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.listTemplates'));
    expect(find.text('Go Application'), findsOneWidget);
    expect(find.text('Go HTTP Service'), findsOneWidget);
    expect(find.text('Flutter App'), findsOneWidget);
    expect(find.text('Polyglot Go + Flutter Stack'), findsOneWidget);

    // 2. Select Go HTTP Service, set name + location, and create.
    await tester.tap(find.text('Go HTTP Service'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('mach_new_project_name')), 'billing_api');
    await tester.enterText(find.byKey(const Key('mach_new_project_location')), '/projects');
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_new_project_create_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('workspace.createProject'));
    expect(find.textContaining('billing_api'), findsWidgets);
    expect(client.currentBufferText, contains('Hello from billing_api!'));

    // 3. Open Workspace Folder dialog dispatches workspace.open.
    await tester.tap(find.byTooltip('Open Workspace Folder… (Ctrl+O)'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_open_workspace_input')), findsOneWidget);
    await tester.enterText(find.byKey(const Key('mach_open_workspace_input')), '/projects/other');
    await tester.tap(find.text('Open'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.open'));
  });
}

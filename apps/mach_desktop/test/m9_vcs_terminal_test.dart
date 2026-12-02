import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M9: GIT tab resolves 3-way conflict via ThreeWayMergeDialog and TERMINAL tab jumps on clickable stack links',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Open GIT bottom dock tab -> dispatches `vcs.status` and `vcs.log`.
    await tester.tap(find.text('GIT'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.status'));
    expect(client.dispatchedCommands, contains('vcs.log'));
    expect(find.textContaining('Git branch: main'), findsOneWidget);
    expect(find.text('Resolve 3-Way'), findsOneWidget);

    // 2. Stage modified file.
    await tester.tap(find.text('Stage'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.stage'));

    // 3. Open 3-Way Merge Resolver dialog and accept Theirs.
    await tester.tap(find.text('Resolve 3-Way'));
    await tester.pumpAndSettle();
    expect(find.textContaining('3-Way Merge Resolver'), findsOneWidget);
    expect(find.text('const Port = 7070'), findsOneWidget);
    expect(find.text('const Port = 8080'), findsOneWidget);
    expect(find.text('const Port = 9090'), findsOneWidget);

    await tester.tap(find.text('Accept Theirs (feature)'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Apply & Stage Resolution'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.threeWayMerge'));
    expect(find.text('Resolve 3-Way'), findsNothing);

    // 4. Open TERMINAL tab -> dispatches `terminal.open` and `terminal.read`.
    await tester.tap(find.text('TERMINAL'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.open'));
    expect(client.dispatchedCommands, contains('terminal.read'));

    // 5. Click the rendered Go stack link chip -> dispatches `terminal.resolveLink`.
    final Finder linkFinder = find.text('↗ engine/session/session.go:278');
    expect(linkFinder, findsOneWidget);
    await tester.tap(linkFinder);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.resolveLink'));

    // 6. Type a command into the terminal prompt and click Run -> dispatches `terminal.write`.
    await tester.enterText(find.byType(EditableText), 'go test ./...');
    await tester.tap(find.text('Run'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.write'));
    expect(find.text('\$ go test ./...'), findsOneWidget);
  });
}

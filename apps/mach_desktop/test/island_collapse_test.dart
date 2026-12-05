import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets('Islands can be collapsed individually, re-expanded from edge rails, and collapsed/restored all at once',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // All three islands start visible.
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsOneWidget);
    expect(find.byTooltip('Collapse Bottom Island (Alt+4)'), findsOneWidget);
    expect(find.byTooltip('Collapse Flutter Inspector Island'), findsOneWidget);

    // 1. Collapse Project island from its header, then restore from left stripe.
    await tester.tap(find.byTooltip('Collapse Project Island (Alt+1)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsNothing);
    expect(client.dispatchedCommands, contains('workspace.setDockLayout'));

    await tester.tap(find.byTooltip('Project (Alt+1)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsOneWidget);

    // 2. Collapse Flutter Inspector island -> right edge rail appears -> click to expand.
    await tester.tap(find.byTooltip('Collapse Flutter Inspector Island'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Flutter Inspector Island'), findsNothing);
    expect(find.byTooltip('Expand Flutter Inspector Island'), findsOneWidget);

    await tester.tap(find.byTooltip('Expand Flutter Inspector Island'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Flutter Inspector Island'), findsOneWidget);

    // 3. Collapse Bottom island -> compact bottom pill bar appears -> click GIT to expand directly to GIT.
    await tester.tap(find.byTooltip('Collapse Bottom Island (Alt+4)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Bottom Island (Alt+4)'), findsNothing);
    expect(find.byTooltip('Expand Bottom Island (Alt+4)'), findsOneWidget);

    await tester.tap(find.text('GIT'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Bottom Island (Alt+4)'), findsOneWidget);
    expect(find.textContaining('Git branch: main'), findsOneWidget);

    // 4. Collapse All Islands -> hides all three; Restore Islands -> brings them back.
    await tester.tap(find.byTooltip('Collapse All Islands (Ctrl+Shift+F12)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsNothing);
    expect(find.byTooltip('Collapse Bottom Island (Alt+4)'), findsNothing);
    expect(find.byTooltip('Collapse Flutter Inspector Island'), findsNothing);
    expect(find.byTooltip('Restore Islands (Ctrl+Shift+F12)'), findsOneWidget);

    await tester.tap(find.byTooltip('Restore Islands (Ctrl+Shift+F12)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsOneWidget);
    expect(find.byTooltip('Collapse Bottom Island (Alt+4)'), findsOneWidget);
    expect(find.byTooltip('Collapse Flutter Inspector Island'), findsOneWidget);
  });
}

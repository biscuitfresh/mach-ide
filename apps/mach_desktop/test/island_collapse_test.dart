import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets('CodeCanvas never truncates cached line paragraphs when widened after island collapse',
      (WidgetTester tester) async {
    const String longLine =
        'func HandleIncomingWorkspaceRequest(ctx context.Context, req *WorkspaceRequest) (*WorkspaceResponse, error) { return nil, nil }';
    final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto.fromJson(<String, dynamic>{
      'docId': 'wide.go',
      'path': 'wide.go',
      'language': 'go',
      'dirty': false,
      'totalLines': 1,
      'activeLine': 0,
      'lines': <Map<String, dynamic>>[
        <String, dynamic>{'lineNumber': 1, 'text': longLine, 'byteOffsetStart': 0},
      ],
    });

    Widget buildAtWidth(double width) {
      return MaterialApp(
        theme: ThemeData.dark().copyWith(
          extensions: const <ThemeExtension<dynamic>>[MachTokens.islandsDark],
        ),
        home: Scaffold(
          body: SizedBox(
            width: width,
            height: 200,
            child: CodeCanvas(
              snapshot: snap,
              tokens: MachTokens.islandsDark,
              fontSize: 14,
              tabSize: 4,
              composingText: '',
              hasFocus: true,
            ),
          ),
        ),
      );
    }

    // Mount narrow first (simulating all islands open), then widen (simulating island collapse).
    await tester.pumpWidget(buildAtWidth(280));
    await tester.pumpAndSettle();
    final CodeCanvasRenderBox box = tester.renderObject<CodeCanvasRenderBox>(find.byType(CodeCanvas));
    final double narrowCachedWidth = box.debugCachedLineWidth(longLine) ?? 0.0;

    await tester.pumpWidget(buildAtWidth(1100));
    await tester.pumpAndSettle();
    final double wideCachedWidth = box.debugCachedLineWidth(longLine) ?? 0.0;

    // Even when initially painted at 280px, the cached paragraph must preserve the full line width (> 600px).
    expect(narrowCachedWidth, greaterThan(600.0));
    expect(wideCachedWidth, equals(narrowCachedWidth));
  });

  testWidgets('Islands can be collapsed individually, re-expanded from edge rails, and collapsed/restored all at once',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Project & Bottom islands start visible; Right Inspector starts collapsed by default (IntelliJ Islands).
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsOneWidget);
    expect(find.byTooltip('Collapse Bottom Island (Alt+4)'), findsOneWidget);
    expect(find.byTooltip('Expand Inspector Island'), findsOneWidget);

    // 1. Collapse Project island from its header, then restore from left stripe.
    await tester.tap(find.byTooltip('Collapse Project Island (Alt+1)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsNothing);
    expect(client.dispatchedCommands, contains('workspace.setDockLayout'));

    await tester.tap(find.byTooltip('Project (Alt+1)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsOneWidget);

    // 2. Expand Right Inspector island from right rail -> then collapse it -> then expand again.
    await tester.tap(find.byTooltip('Expand Inspector Island'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Inspector Island'), findsOneWidget);

    await tester.tap(find.byTooltip('Collapse Inspector Island'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Inspector Island'), findsNothing);
    expect(find.byTooltip('Expand Inspector Island'), findsOneWidget);

    await tester.tap(find.byTooltip('Expand Inspector Island'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Inspector Island'), findsOneWidget);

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
    expect(find.byTooltip('Collapse Inspector Island'), findsNothing);
    expect(find.byTooltip('Restore Islands (Ctrl+Shift+F12)'), findsOneWidget);

    await tester.tap(find.byTooltip('Restore Islands (Ctrl+Shift+F12)'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Collapse Project Island (Alt+1)'), findsOneWidget);
    expect(find.byTooltip('Collapse Bottom Island (Alt+4)'), findsOneWidget);
    expect(find.byTooltip('Collapse Inspector Island'), findsOneWidget);
  });
}

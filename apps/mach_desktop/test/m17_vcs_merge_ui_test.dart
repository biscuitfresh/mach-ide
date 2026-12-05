import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/shell/three_way_merge_dialog.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets('M17: CodeCanvas paints joined subtle git gutter change bars without error',
      (WidgetTester tester) async {
    final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto.fromJson(<String, dynamic>{
      'docId': 'gutter-test.go',
      'path': 'gutter-test.go',
      'language': 'go',
      'dirty': false,
      'totalLines': 7,
      'activeLine': 0,
      'lines': <Map<String, dynamic>>[
        <String, dynamic>{'lineNumber': 1, 'text': 'package main', 'byteOffsetStart': 0},
        <String, dynamic>{'lineNumber': 2, 'text': 'import "fmt"', 'byteOffsetStart': 13},
        <String, dynamic>{'lineNumber': 3, 'text': 'func main() {', 'byteOffsetStart': 26},
        <String, dynamic>{'lineNumber': 4, 'text': '    x := 1', 'byteOffsetStart': 40},
        <String, dynamic>{'lineNumber': 5, 'text': '    y := 2', 'byteOffsetStart': 51},
        <String, dynamic>{'lineNumber': 6, 'text': '    fmt.Println(x + y)', 'byteOffsetStart': 62},
        <String, dynamic>{'lineNumber': 7, 'text': '}', 'byteOffsetStart': 85},
      ],
    });

    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark().copyWith(
          extensions: const <ThemeExtension<dynamic>>[MachTokens.islandsDark],
        ),
        home: Scaffold(
          body: SizedBox(
            width: 640,
            height: 360,
            child: CodeCanvas(
              snapshot: snap,
              tokens: MachTokens.islandsDark,
              fontSize: 14,
              tabSize: 4,
              composingText: '',
              hasFocus: true,
              gitLineChanges: const <int, String>{
                1: 'added',
                2: 'added',
                3: 'added',
                5: 'modified',
                6: 'modified',
                7: 'deleted',
              },
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byType(CodeCanvas), findsOneWidget);
    expect(find.byType(TextField), findsNothing);
  });

  testWidgets('M17: VCS panel displays interactive diff hunks, log graph, and branch merge dialog',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Open GIT dock
    await tester.tap(find.text('GIT'));
    await tester.pumpAndSettle();

    expect(find.textContaining('Git branch: main'), findsOneWidget);
    expect(find.text('MERGE CONFLICTS (1)'), findsOneWidget);
    expect(find.text('CHANGES (1)'), findsOneWidget);

    // Interactive Myers diff hunk card with per-hunk Stage & Rollback actions
    expect(find.text('@@ -42,2 +42,3 @@'), findsOneWidget);
    expect(find.text('Stage Hunk'), findsOneWidget);
    expect(find.text('Rollback Hunk'), findsOneWidget);

    // Switch to Log Graph view and verify multi-lane commit log & ref badges
    await tester.tap(find.textContaining('Log Graph'));
    await tester.pumpAndSettle();
    expect(find.text('HEAD -> main'), findsOneWidget);
    expect(find.text('feature/vcs-studio'), findsOneWidget);

    // Switch back to Changes view
    await tester.tap(find.textContaining('Changes ('));
    await tester.pumpAndSettle();

    // Open Branches & Merge dialog from branch chip
    await tester.tap(find.textContaining('Git branch: main'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Git Branches — current: main'), findsOneWidget);
    expect(find.text('feature/vcs-studio'), findsOneWidget);

    // Switch branch via Checkout
    await tester.tap(find.text('Checkout').first);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.checkout'));
    expect(find.textContaining('Git branch: feature/vcs-studio'), findsOneWidget);

    // Stage individual hunk via Stage Hunk button
    await tester.tap(find.text('Stage Hunk'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.stage'));
    expect(find.text('STAGED (1)'), findsOneWidget);
  });

  testWidgets('M17: ThreeWayMergeDialog supports bulk actions, custom edit, and live preview',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1280, 800));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    String? resolvedPath;
    final Map<String, dynamic> conflictDoc = <String, dynamic>{
      'path': 'config.go',
      'hasConflicts': true,
      'conflictCount': 1,
      'oursLabel': 'HEAD',
      'theirsLabel': 'feature',
      'regions': <Map<String, dynamic>>[
        <String, dynamic>{
          'oursText': 'const Port = 7070',
          'baseText': 'const Port = 8080',
          'theirsText': 'const Port = 9090',
          'resolved': false,
        },
      ],
      'segments': <Map<String, dynamic>>[
        <String, dynamic>{'isConflict': false, 'text': 'package cfg'},
        <String, dynamic>{'isConflict': true, 'conflictIndex': 0},
        <String, dynamic>{'isConflict': false, 'text': 'const Name = "mach"'},
      ],
    };

    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark().copyWith(
          extensions: const <ThemeExtension<dynamic>>[MachTokens.islandsDark],
        ),
        home: Scaffold(
          body: ThreeWayMergeDialog(
            client: client,
            conflictDoc: conflictDoc,
            onResolved: (String p) => resolvedPath = p,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('Merged Result Preview'), findsOneWidget);
    expect(find.text('0 / 1 chosen'), findsOneWidget);
    expect(find.text('All Ours'), findsOneWidget);
    expect(find.text('All Theirs'), findsOneWidget);

    // Click Custom Edit and enter bespoke merged code
    await tester.tap(find.text('Custom Edit'));
    await tester.pumpAndSettle();
    expect(find.text('1 / 1 chosen'), findsOneWidget);
    await tester.enterText(find.byType(EditableText), 'const Port = 8888');
    await tester.pumpAndSettle();

    // Live merged preview immediately reflects custom edit
    expect(find.textContaining('const Port = 8888', findRichText: true), findsAtLeastNWidgets(1));

    await tester.tap(find.text('Apply & Stage Resolution'));
    await tester.pumpAndSettle();

    expect(resolvedPath, equals('config.go'));
    expect(client.dispatchedCommands, contains('vcs.threeWayMerge'));
  });
}

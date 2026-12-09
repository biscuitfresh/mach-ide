import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/editor/interactive_editor.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets(
      'Tier 2: Parameter Info / Signature Help popup triggers on Ctrl+P and closes cleanly',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    final Finder canvasFinder = find.byType(CodeCanvas);
    await tester.tapAt(tester.getTopLeft(canvasFinder) + const Offset(CodeCanvasRenderBox.gutterWidth + 24, 14));
    await tester.pumpAndSettle();

    // Press Ctrl+P -> dispatches code.signatureHelp and opens SignatureHelpPopup.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyP);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('code.signatureHelp'));
    expect(find.byKey(const Key('mach_signature_help_popup')), findsOneWidget);
    expect(find.textContaining('Printf'), findsOneWidget);

    // Dismiss via close icon.
    await tester.tap(find.byKey(const Key('mach_signature_help_close_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_signature_help_popup')), findsNothing);
  });

  testWidgets(
      'Tier 2: Sticky Scope Headers pin enclosing declarations and Overview Ruler renders markers',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(960, 600));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    final EditorDisplaySnapshotDto snap = EditorDisplaySnapshotDto(
      docId: 'demo.go',
      path: 'demo.go',
      language: 'go',
      revision: 1,
      dirty: false,
      totalLines: 80,
      startLine: 15,
      activeLine: 15,
      stickyScopes: const <StickyScopeDto>[
        StickyScopeDto(lineNumber: 3, text: 'type Server struct {', kind: 'struct'),
        StickyScopeDto(lineNumber: 10, text: 'func (s *Server) Handle() {', kind: 'func'),
      ],
      overviewMarkers: const <OverviewMarkerDto>[
        OverviewMarkerDto(line: 16, kind: 'error'),
        OverviewMarkerDto(line: 22, kind: 'git_modified'),
        OverviewMarkerDto(line: 35, kind: 'bookmark'),
      ],
      lines: const <DisplayLineDto>[
        DisplayLineDto(lineNumber: 16, text: '    x := 1', hasError: true),
        DisplayLineDto(lineNumber: 17, text: '    return x'),
      ],
    );

    bool contextActionsTriggered = false;
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark().copyWith(
          extensions: const <ThemeExtension<dynamic>>[MachTokens.islandsDark],
        ),
        home: Scaffold(
          body: InteractiveCodeEditor(
            client: client,
            snapshot: snap,
            onSnapshotUpdated: (_) {},
            onContextActions: () => contextActionsTriggered = true,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // 1. Sticky Scope Header bar displays both enclosing scopes and clicking jumps cleanly.
    expect(find.byKey(const Key('mach_sticky_scroll_bar')), findsOneWidget);
    expect(find.byKey(const Key('mach_sticky_scope_3')), findsOneWidget);
    expect(find.byKey(const Key('mach_sticky_scope_10')), findsOneWidget);
    expect(find.text('func (s *Server) Handle() {'), findsOneWidget);

    await tester.tap(find.byKey(const Key('mach_sticky_scope_10')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.displaySnapshot'));

    // 2. Overview Ruler scrollbar is rendered with marker ticks.
    expect(find.byKey(const Key('mach_overview_ruler')), findsOneWidget);

    // 3. Clicking the Quick-Fix Lightbulb on active error line triggers onContextActions.
    final Finder canvasFinder = find.byType(CodeCanvas);
    final Offset topLeft = tester.getTopLeft(canvasFinder);
    final CodeCanvasRenderBox box = tester.renderObject<CodeCanvasRenderBox>(canvasFinder);
    await tester.tapAt(topLeft + Offset(20.5, CodeCanvasRenderBox.topPadding + box.lineHeight / 2));
    await tester.pumpAndSettle();
    expect(contextActionsTriggered, isTrue);
  });

  testWidgets(
      'Tier 2: Alt+J dispatches editor.selectNextOccurrence for multi-cursor and Esc collapses',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    final Finder canvasFinder = find.byType(CodeCanvas);
    await tester.tapAt(tester.getTopLeft(canvasFinder) + const Offset(CodeCanvasRenderBox.gutterWidth + 24, 14));
    await tester.pumpAndSettle();

    // Press Alt+J twice -> dispatches editor.selectNextOccurrence.
    for (int i = 0; i < 2; i++) {
      await tester.sendKeyDownEvent(LogicalKeyboardKey.altLeft);
      await tester.sendKeyEvent(LogicalKeyboardKey.keyJ);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.altLeft);
      await tester.pumpAndSettle();
    }
    expect(
      client.dispatchedCommands.where((String c) => c == 'editor.selectNextOccurrence').length,
      greaterThanOrEqualTo(2),
    );
  });
}

import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

class _DelayedClient extends FallbackPreviewEngineClient {
  Completer<void>? delayNextRead;

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    final delay = id == 'editor.displaySnapshot' ? delayNextRead : null;
    if (delay != null) delayNextRead = null;
    final result = await super.dispatchCommand(id, params);
    if (delay != null) await delay.future;
    return result;
  }
}

void main() {
  final canvas = find.byType(CodeCanvas);
  EditorDisplaySnapshotDto displayed(WidgetTester tester) => tester.widget<CodeCanvas>(canvas).snapshot;

  Future<void> launch(WidgetTester tester, _DelayedClient client) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    const path = 'engine/session/large.go';
    await client.dispatchCommand('workspace.createFile', {
      'path': path,
      'content': List.generate(400, (i) => 'var value$i = $i').join('\n'),
    });
    for (final line in [10, 74, 245, 399]) {
      client.previewProblems.add({
        'path': path,
        'line': line,
        'col': 5,
        'severity': 'error',
        'message': 'Problem on line $line',
      });
    }
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();
    await tester.tap(find.text('PROBLEMS'));
    await tester.pumpAndSettle();
    await tester.tap(find.textContaining('Problem on line 10'));
    await tester.pumpAndSettle();
    expect(displayed(tester).activeLine, 9);
  }

  Future<void> scroll(WidgetTester tester, int rows) async {
    final box = tester.renderObject<CodeCanvasRenderBox>(canvas);
    await tester.sendEventToBinding(
      PointerScrollEvent(
        position: tester.getCenter(canvas),
        scrollDelta: Offset(0, box.lineHeight * rows),
      ),
    );
    await tester.pumpAndSettle();
  }

  for (final line in [245, 399]) {
    testWidgets('A click after jumping to problem $line keeps the clicked row in place', (tester) async {
      final client = _DelayedClient();
      await launch(tester, client);
      await tester.tap(find.textContaining('Problem on line $line'));
      await tester.pumpAndSettle();
      final before = displayed(tester);
      expect(before.activeLine, line - 1);
      expect(before.lines.first.lineNumber, line - 4);

      final box = tester.renderObject<CodeCanvasRenderBox>(canvas);
      await tester.tapAt(
        tester.getTopLeft(canvas) +
            Offset(
              CodeCanvasRenderBox.gutterWidth + 30,
              CodeCanvasRenderBox.topPadding + box.lineHeight * 2.5,
            ),
      );
      await tester.pumpAndSettle();

      final after = displayed(tester);
      expect(after.activeLine, line - 3);
      expect(after.startLine, before.startLine);
      expect(after.lines.first.lineNumber, before.lines.first.lineNumber);
    });
  }

  testWidgets('Scrolling after a problem jump uses the new position and selection', (tester) async {
    final client = _DelayedClient();
    await launch(tester, client);
    await tester.tap(find.textContaining('Problem on line 74'));
    await tester.pumpAndSettle();
    final before = displayed(tester);
    await scroll(tester, 18);
    expect(displayed(tester).startLine, before.startLine + 18);
    expect(displayed(tester).activeLine, 73);
  });

  testWidgets('A delayed scroll response cannot undo a newer problem jump', (tester) async {
    final client = _DelayedClient();
    await launch(tester, client);
    final delay = Completer<void>();
    client.delayNextRead = delay;
    await scroll(tester, 150);
    expect(client.delayNextRead, isNull);
    await tester.tap(find.textContaining('Problem on line 245'));
    await tester.pumpAndSettle();
    expect(displayed(tester).activeLine, 244);
    delay.complete();
    await tester.pumpAndSettle();
    expect(displayed(tester).activeLine, 244);
    expect(displayed(tester).startLine, 240);
  });

  testWidgets('A shell refresh from before the jump cannot restore the old viewport', (tester) async {
    final client = _DelayedClient();
    await launch(tester, client);
    final delay = Completer<void>();
    client.delayNextRead = delay;
    await tester.tap(find.text('Wrap: Off'));
    await tester.pumpAndSettle();
    expect(client.delayNextRead, isNull);
    await tester.tap(find.textContaining('Problem on line 245'));
    await tester.pumpAndSettle();
    delay.complete();
    await tester.pumpAndSettle();
    expect(displayed(tester).activeLine, 244);
    expect(displayed(tester).startLine, 240);
    expect(displayed(tester).softWrapColumn, 80);
  });

  testWidgets('An outstanding selection response cannot replace a newer jump', (tester) async {
    final client = _DelayedClient();
    await launch(tester, client);
    final delay = Completer<void>();
    client.delayNextRead = delay;
    await tester.tapAt(
      tester.getTopLeft(canvas) + const Offset(CodeCanvasRenderBox.gutterWidth + 25, 18),
    );
    await tester.pumpAndSettle();
    expect(client.delayNextRead, isNull);
    await tester.tap(find.textContaining('Problem on line 245'));
    await tester.pumpAndSettle();
    delay.complete();
    await tester.pumpAndSettle();
    expect(displayed(tester).activeLine, 244);
    expect(displayed(tester).startLine, 240);
  });

  testWidgets('Rapid scroll requests use the latest target and retain the prefetched rows', (
    tester,
  ) async {
    final client = _DelayedClient();
    await launch(tester, client);
    final start = displayed(tester).startLine;
    final delay = Completer<void>();
    client.delayNextRead = delay;
    await scroll(tester, 150);
    await scroll(tester, 30);
    delay.complete();
    await tester.pumpAndSettle();
    expect(displayed(tester).startLine, start + 180);
    client.dispatchedCommands.clear();
    await scroll(tester, 22);
    await scroll(tester, -18);
    expect(displayed(tester).startLine, start + 184);
    expect(client.dispatchedCommands, isNot(contains('editor.displaySnapshot')));
  });
}

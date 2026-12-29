import 'dart:async';
import 'dart:collection';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

class _IndexClient extends FallbackPreviewEngineClient {
  final searches = <String, Completer<dynamic>>{};

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) {
    if (id == 'navigate.searchEverywhere') {
      final query = params['query'] as String;
      final response = Completer<dynamic>();
      searches[query] = response;
      return response.future;
    }
    return super.dispatchCommand(id, params);
  }
}

class _TrackedEntry extends MapView<String, dynamic> {
  _TrackedEntry() : super({'name': 'hidden.go', 'relPath': 'src/hidden.go', 'depth': 1});

  int pathReads = 0;

  @override
  dynamic operator [](Object? key) {
    if (key == 'relPath') pathReads++;
    return super[key];
  }
}

class _TreeClient extends FallbackPreviewEngineClient {
  final entry = _TrackedEntry();

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    if (id == 'workspace.listTree') {
      return {
        'entries': [
          {'name': 'src', 'relPath': 'src', 'isDir': true},
          entry,
        ],
      };
    }
    return super.dispatchCommand(id, params);
  }
}

void main() {
  final input = find.byKey(const Key('mach_search_everywhere_input'));
  final search = find.byTooltip('Search Everywhere (Double Shift · Ctrl+Shift+A)');

  Future<void> launch(
    WidgetTester tester,
    FallbackPreviewEngineClient client, {
    bool welcome = false,
  }) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.35, showWelcomeIfEmpty: welcome));
    await tester.pumpAndSettle();
  }

  testWidgets('Search filters commands, scrolls with the keyboard and runs the selected action', (
    tester,
  ) async {
    final client = FallbackPreviewEngineClient();
    await launch(tester, client);
    await tester.tap(search);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.pumpAndSettle();
    expect(find.text('Go and Flutter API Graph').hitTestable(), findsOneWidget);
    await tester.enterText(input, 'WORKSPACE');
    await tester.pumpAndSettle();
    expect(find.text('Workspace index unavailable'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.inspect'));
    expect(input, findsNothing);
  });

  testWidgets(
    'Search debounces queries and ignores late responses, then jumps without reloading an open file',
    (tester) async {
      final client = _IndexClient();
      await launch(tester, client);
      await tester.tap(search);
      await tester.pumpAndSettle();
      await tester.enterText(input, 's');
      await tester.pump(const Duration(milliseconds: 50));
      await tester.enterText(input, 'se');
      await tester.pump(const Duration(milliseconds: 130));
      await tester.enterText(input, 'session');
      await tester.pump(const Duration(milliseconds: 130));
      expect(client.searches.keys, ['se', 'session']);
      client.searches['session']!.complete({
        'symbols': [
          {'name': 'Session', 'kind': 'struct', 'path': 'engine/session/session.go', 'line': 4},
        ],
      });
      await tester.pump();
      client.searches['se']!.complete({'symbols': null});
      await tester.pumpAndSettle();
      expect(find.text('engine/session/session.go:4'), findsOneWidget);
      client.dispatchedCommands.clear();
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pumpAndSettle();
      expect(input, findsNothing);
      expect(client.dispatchedCommands, isNot(contains('doc.open')));
      expect(client.dispatchedCommands, contains('editor.setSelections'));
      expect(find.textContaining('Ln 4, Col 1'), findsOneWidget);
    },
  );

  testWidgets('Empty results do not submit and selecting an indexed file opens it', (tester) async {
    final client = _IndexClient();
    await launch(tester, client);
    await tester.tap(search);
    await tester.pumpAndSettle();
    await tester.enterText(input, 'unmatched');
    await tester.pump(const Duration(milliseconds: 130));
    client.searches['unmatched']!.complete({'symbols': null});
    await tester.pumpAndSettle();
    expect(find.textContaining('No matching actions'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(input, findsOneWidget);
    await tester.enterText(input, 'go.mod');
    await tester.pump(const Duration(milliseconds: 130));
    client.searches['go.mod']!.complete({
      'symbols': [
        {'name': 'go.mod', 'kind': 'file', 'path': 'go.mod', 'line': 1},
      ],
    });
    await tester.pumpAndSettle();
    await tester.tap(find.text('file'));
    await tester.pumpAndSettle();
    expect(client.lastCommandParams['doc.open']?['path'], 'go.mod');
    expect(find.byKey(const Key('mach_editor_tab_go.mod')), findsOneWidget);
  });

  testWidgets('Search closes with Escape while a request is pending', (tester) async {
    final client = _IndexClient();
    await launch(tester, client);
    await tester.tap(search);
    await tester.pumpAndSettle();
    await tester.enterText(input, 'test');
    await tester.pump(const Duration(milliseconds: 130));
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    client.searches['test']!.completeError(StateError('offline'));
    await tester.pump();
    expect(input, findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Closing the last file hides file tools and offers a working reopen action', (
    tester,
  ) async {
    final client = FallbackPreviewEngineClient();
    await launch(tester, client);
    await tester.tap(find.byKey(const Key('mach_close_tab_engine/session/session.go')));
    await tester.pumpAndSettle();
    expect(find.byType(CodeCanvas), findsNothing);
    expect(find.text('Wrap: Off'), findsNothing);
    await tester.tap(find.text('Reopen Closed Tab'));
    await tester.pumpAndSettle();
    expect(find.byType(CodeCanvas), findsOneWidget);
    expect(client.lastCommandParams['doc.open']?['path'], 'engine/session/session.go');
  });

  testWidgets('Recent projects filter by path and open the first match on Enter', (tester) async {
    final client = FallbackPreviewEngineClient();
    await launch(tester, client, welcome: true);
    final filter = find.byKey(const Key('mach_recent_project_filter'));
    await tester.enterText(filter, 'nothing like this');
    await tester.pumpAndSettle();
    expect(find.text('No matching projects'), findsOneWidget);
    await tester.tap(find.byTooltip('Clear filter'));
    await tester.pumpAndSettle();
    expect(find.text('ide'), findsOneWidget);
    await tester.enterText(filter, '/PROJECTS/ord');
    await tester.pumpAndSettle();
    expect(find.text('ide'), findsNothing);
    expect(find.text('orders_api'), findsOneWidget);
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await tester.pumpAndSettle();
    expect(client.lastCommandParams['workspace.open']?['rootDir'], '/projects/orders_api');
    expect(find.byKey(const Key('mach_welcome_screen')), findsNothing);
  });

  testWidgets('Hidden tree rows are revisited only on expansion or refresh', (tester) async {
    final client = _TreeClient();
    await launch(tester, client);
    expect(find.text('hidden.go'), findsNothing);
    final reads = client.entry.pathReads;
    expect(reads, greaterThan(0));
    await tester.tap(find.byTooltip('Switch Theme (Islands Dark)'));
    await tester.pumpAndSettle();
    expect(client.entry.pathReads, reads);
    await tester.tap(find.byTooltip('Refresh Project Tree'));
    await tester.pumpAndSettle();
    expect(client.entry.pathReads, greaterThan(reads));
    await tester.tap(find.text('src'));
    await tester.pumpAndSettle();
    expect(find.text('hidden.go'), findsOneWidget);
  });

  testWidgets('Narrow toolbar keeps the selectors and search reachable with secondary tools in a menu', (
    tester,
  ) async {
    await launch(tester, FallbackPreviewEngineClient());
    await tester.binding.setSurfaceSize(const Size(900, 720));
    await tester.pumpAndSettle();
    for (final key in [
      'mach_git_branch_dropdown',
      'mach_project_switcher_btn',
      'mach_run_config_dropdown',
      'mach_topbar_settings_btn',
    ]) {
      expect(find.byKey(Key(key)).hitTestable(), findsOneWidget);
    }
    expect(search.hitTestable(), findsOneWidget);
    await tester.tap(find.byTooltip('More tools'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Switch Theme (Islands Dark)'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Islands Light'), findsNothing);
    expect(find.textContaining('Darcula Classic'), findsOneWidget);
  });

  testWidgets('Compact welcome rail provides theme selection and zoom', (tester) async {
    final client = FallbackPreviewEngineClient();
    await launch(tester, client, welcome: true);
    await tester.binding.setSurfaceSize(const Size(900, 720));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Customize'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Islands Light'));
    await tester.pumpAndSettle();
    expect(client.lastCommandParams['prefs.set']?['theme'], 'islands-light');
    await tester.ensureVisible(find.byTooltip('Zoom In'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Zoom In'));
    await tester.pumpAndSettle();
    expect(find.text('145%'), findsOneWidget);
  });

  testWidgets('Double Shift opens Search Everywhere and Shift+letter does not false-trigger', (
    tester,
  ) async {
    await launch(tester, FallbackPreviewEngineClient());

    // Shift+A followed by another Shift should NOT open Search Everywhere.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.keyA);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.keyA);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pumpAndSettle();
    expect(input, findsNothing);

    // Wait past the double-tap window so previous solo Shift resets cleanly.
    await tester.pump(const Duration(milliseconds: 500));

    // Pressing Shift twice quickly opens Search Everywhere.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pump(const Duration(milliseconds: 80));
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pumpAndSettle();

    expect(input, findsOneWidget);
  });
}

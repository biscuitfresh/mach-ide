import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/shell/mach_shell.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

class _RecentRestoreTestClient extends FallbackPreviewEngineClient {
  _RecentRestoreTestClient(this.recentPaths);

  final List<String> recentPaths;
  final List<String> openedWorkspaces = <String>[];

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    if (id == 'workspace.recentProjects') {
      dispatchedCommands.add(id);
      return <String, dynamic>{
        'projects': <Map<String, dynamic>>[
          for (final String p in recentPaths)
            <String, dynamic>{
              'path': p,
              'name': p.split(Platform.pathSeparator).where((String s) => s.isNotEmpty).last,
              'lastOpenedAt': '2026-12-04T00:00:00Z',
              'facets': <String>['go.module'],
            },
        ],
      };
    }
    if (id == 'workspace.open') {
      dispatchedCommands.add(id);
      openedWorkspaces.add((params['rootDir'] as String?) ?? '');
      return <String, dynamic>{
        'indexedSymbols': 12,
        'runConfigurations': <Map<String, dynamic>>[],
      };
    }
    return super.dispatchCommand(id, params);
  }
}

void main() {
  testWidgets('Reopens the last existing recent project on startup when workspaceDir is unset', (
    WidgetTester tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final Directory tmpRoot = Directory.systemTemp.createTempSync('mach_restore_test_');
    addTearDown(() => tmpRoot.deleteSync(recursive: true));

    final Directory lastProject = Directory('${tmpRoot.path}/my-awesome-go-app')..createSync();
    File('${lastProject.path}/main.go').writeAsStringSync('package main\nfunc main() {}\n');
    final Directory fallbackDir = Directory('${tmpRoot.path}/fallback-repo')..createSync();

    // First entry does not exist on disk -> should skip it and open lastProject!
    final _RecentRestoreTestClient client = _RecentRestoreTestClient(<String>[
      '${tmpRoot.path}/deleted-old-project',
      lastProject.path,
    ]);

    await tester.pumpWidget(
      MaterialApp(
        theme: MachTokens.islandsDark.toThemeData(),
        home: MachShell(
          client: client,
          initialSnapshot: FallbackPreviewEngineClient.sampleSnapshot(),
          workspaceDir: null,
          fallbackWorkspaceDir: fallbackDir.path,
          autoBootstrap: true,
          onCycleTheme: () {},
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('workspace.recentProjects'));
    expect(client.openedWorkspaces, <String>[lastProject.path]);
    expect(find.text('my-awesome-go-app'), findsOneWidget);
  });

  testWidgets('Respects explicit workspaceDir over recent projects (CLI arg / New Window)', (
    WidgetTester tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final Directory tmpRoot = Directory.systemTemp.createTempSync('mach_explicit_test_');
    addTearDown(() => tmpRoot.deleteSync(recursive: true));

    final Directory lastProject = Directory('${tmpRoot.path}/last-project')..createSync();
    final Directory explicitProject = Directory('${tmpRoot.path}/explicit-project')..createSync();

    final _RecentRestoreTestClient client = _RecentRestoreTestClient(<String>[lastProject.path]);

    await tester.pumpWidget(
      MaterialApp(
        theme: MachTokens.islandsDark.toThemeData(),
        home: MachShell(
          client: client,
          initialSnapshot: FallbackPreviewEngineClient.sampleSnapshot(),
          workspaceDir: explicitProject.path,
          fallbackWorkspaceDir: lastProject.path,
          autoBootstrap: true,
          onCycleTheme: () {},
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(client.openedWorkspaces, <String>[explicitProject.path]);
    expect(find.text('explicit-project'), findsOneWidget);
  });

  testWidgets('Falls back to fallbackWorkspaceDir when no recent projects exist', (
    WidgetTester tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final Directory tmpRoot = Directory.systemTemp.createTempSync('mach_fallback_test_');
    addTearDown(() => tmpRoot.deleteSync(recursive: true));

    final Directory fallbackDir = Directory('${tmpRoot.path}/default-repo')..createSync();
    final _RecentRestoreTestClient client = _RecentRestoreTestClient(const <String>[]);

    await tester.pumpWidget(
      MaterialApp(
        theme: MachTokens.islandsDark.toThemeData(),
        home: MachShell(
          client: client,
          initialSnapshot: FallbackPreviewEngineClient.sampleSnapshot(),
          workspaceDir: null,
          fallbackWorkspaceDir: fallbackDir.path,
          autoBootstrap: true,
          onCycleTheme: () {},
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(client.openedWorkspaces, <String>[fallbackDir.path]);
    expect(find.text('default-repo'), findsOneWidget);
  });
}

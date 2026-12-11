import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'Context-aware Right Dock hides Flutter Inspector on Go & Java files and switches to Structure, Go, Gradle, and Flutter appropriately',
      (WidgetTester tester) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    // Seed a Gradle + Java file in the preview workspace.
    await client.dispatchCommand('workspace.createFile', <String, dynamic>{
      'path': 'build.gradle.kts',
      'isDir': false,
      'content': 'plugins { java\n application }\n',
    });
    await client.dispatchCommand('workspace.createFile', <String, dynamic>{
      'path': 'src/Main.java',
      'isDir': false,
      'content': 'package com.example;\n\npublic class Main {\n    public static void main(String[] args) {}\n}\n',
    });

    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Right inspector starts collapsed by default (IntelliJ Islands layout) -> expand from right rail.
    await tester.tap(find.byTooltip('Expand Inspector Island'));
    await tester.pumpAndSettle();

    // 1. Default open file is Go (engine/session/session.go):
    //    Flutter Widget Inspector MUST be hidden; Structure + Go tabs are shown!
    expect(find.byKey(const Key('mach_right_tab_flutter')), findsNothing);
    expect(find.byKey(const Key('mach_right_flutter_panel')), findsNothing);
    expect(find.byKey(const Key('mach_right_tab_structure')), findsOneWidget);
    expect(find.byKey(const Key('mach_right_tab_goTools')), findsOneWidget);
    expect(find.byKey(const Key('mach_right_structure_panel')), findsOneWidget);
    expect(find.text('Session'), findsOneWidget);

    // Switch to Go tab -> shows Go tools and dispatches go.toolchains / go.discoverTargets.
    await tester.tap(find.byKey(const Key('mach_right_tab_goTools')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_right_go_panel')), findsOneWidget);
    expect(client.dispatchedCommands, contains('go.toolchains'));

    // 2. Open Java file (src/Main.java) in a Gradle workspace:
    //    Flutter Widget Inspector MUST stay hidden; Gradle + Structure tabs appear!
    final Finder srcDir = find.byKey(const Key('mach_tree_item_src'));
    await tester.scrollUntilVisible(srcDir, 100, scrollable: find.byType(Scrollable).first);
    await tester.tap(srcDir);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_tree_item_src/Main.java')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_right_tab_flutter')), findsNothing);
    expect(find.byKey(const Key('mach_right_tab_gradle')), findsOneWidget);
    expect(find.byKey(const Key('mach_right_tab_structure')), findsOneWidget);
    expect(find.byKey(const Key('mach_right_gradle_panel')), findsOneWidget);
    expect(client.dispatchedCommands, contains('java.gradleTasks'));

    // Click Gradle 'build' task -> dispatches java.runGradleTask!
    await tester.tap(find.byKey(const Key('mach_gradle_task_run_build')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('java.runGradleTask'));
    expect(client.lastCommandParams['java.runGradleTask']?['task'], 'build');

    // Switch to Structure tab on Java file -> shows class Main and method main!
    await tester.tap(find.byKey(const Key('mach_right_tab_structure')));
    await tester.pumpAndSettle();
    final Finder structurePanel = find.byKey(const Key('mach_right_structure_panel'));
    expect(structurePanel, findsOneWidget);
    expect(find.descendant(of: structurePanel, matching: find.text('Main')), findsOneWidget);
    expect(find.descendant(of: structurePanel, matching: find.text('main')), findsOneWidget);

    // 3. Open Flutter/Dart file (apps/mach_desktop/lib/main.dart):
    //    Flutter Widget Inspector automatically appears!
    final Finder desktopDir = find.byKey(const Key('mach_tree_item_apps/mach_desktop'));
    await tester.scrollUntilVisible(desktopDir, -100, scrollable: find.byType(Scrollable).first);
    await tester.tap(desktopDir);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_tree_item_apps/mach_desktop/lib')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_tree_item_apps/mach_desktop/lib/main.dart')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_right_tab_flutter')), findsOneWidget);
    expect(find.byKey(const Key('mach_right_tab_structure')), findsOneWidget);
    // Tap WIDGETS tab (since user explicitly clicked STRUCTURE on Java, ensure Flutter tab is selectable & renders).
    await tester.tap(find.byKey(const Key('mach_right_tab_flutter')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_right_flutter_panel')), findsOneWidget);
  });
}

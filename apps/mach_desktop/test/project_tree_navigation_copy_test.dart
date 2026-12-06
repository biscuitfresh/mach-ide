import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets('Project tree supports arrow key navigation, expand/collapse, Enter open, and Ctrl+C/X/V copy & cut',
      (WidgetTester tester) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    // Seed a Java-like folder structure in preview mode.
    await client.dispatchCommand('workspace.createFile', <String, dynamic>{
      'path': 'java/pkgA',
      'isDir': true,
    });
    await client.dispatchCommand('workspace.createFile', <String, dynamic>{
      'path': 'java/pkgB',
      'isDir': true,
    });
    await client.dispatchCommand('workspace.createFile', <String, dynamic>{
      'path': 'java/pkgA/Greeter.java',
      'isDir': false,
      'content': 'package pkgA;\npublic class Greeter {}\n',
    });

    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Click 'java' folder to focus the tree and expand it, then use ArrowRight / ArrowDown.
    final Finder javaFolder = find.byKey(const Key('mach_tree_item_java'));
    await tester.scrollUntilVisible(javaFolder, 100, scrollable: find.byType(Scrollable).first);
    await tester.tap(javaFolder);
    await tester.pumpAndSettle();

    // 'java' is now expanded and selected; ArrowRight steps into first child 'java/pkgA'.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_tree_item_java/pkgA')), findsOneWidget);

    // ArrowRight expands 'java/pkgA', then ArrowRight again steps onto 'java/pkgA/Greeter.java'.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_tree_item_java/pkgA/Greeter.java')), findsOneWidget);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pumpAndSettle();

    // Enter opens 'java/pkgA/Greeter.java' in the editor.
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(client.lastCommandParams['doc.open']?['path'], 'java/pkgA/Greeter.java');

    // Ctrl+C then Ctrl+V on the same folder prompts to copy the class with suggested name GreeterCopy.java.
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyC);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyV);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    final Finder copyInput = find.byKey(const Key('mach_tree_copy_input'));
    expect(copyInput, findsOneWidget);
    final TextField copyField = tester.widget<TextField>(copyInput);
    expect(copyField.controller?.text, 'GreeterCopy.java');

    await tester.enterText(copyInput, 'Farewell.java');
    await tester.tap(find.text('Copy'));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('workspace.copyFile'));
    expect(client.lastCommandParams['workspace.copyFile']?['sourcePath'], 'java/pkgA/Greeter.java');
    expect(client.lastCommandParams['workspace.copyFile']?['destPath'], 'java/pkgA/Farewell.java');
    expect(find.byKey(const Key('mach_tree_item_java/pkgA/Farewell.java')), findsOneWidget);

    // Focus Farewell.java, Cut (Ctrl+X), arrow down to pkgB, and Paste (Ctrl+V) to move it!
    await tester.tap(find.byKey(const Key('mach_tree_item_java/pkgA/Farewell.java')));
    await tester.pumpAndSettle();

    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyX);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    // ArrowLeft jumps up to pkgA, ArrowLeft collapses pkgA, ArrowDown selects pkgB!
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pumpAndSettle();

    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyV);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('workspace.renameFile'));
    expect(client.lastCommandParams['workspace.renameFile']?['oldPath'], 'java/pkgA/Farewell.java');
    expect(client.lastCommandParams['workspace.renameFile']?['newPath'], 'java/pkgB/Farewell.java');

    // Escape unfocuses the Project tree cleanly (no focus trap).
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    final Focus treeFocus = tester.widget<Focus>(find.byKey(const Key('mach_project_tree_focus')));
    expect(treeFocus.focusNode?.hasFocus, isFalse);
  });
}

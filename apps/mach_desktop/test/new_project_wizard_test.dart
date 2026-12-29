import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'New Project wizard lists templates, scaffolds project & switches active workspace; Open Folder works',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.0));
    await tester.pumpAndSettle();

    // 1. Open New Project wizard from the top header bar.
    await tester.tap(find.byTooltip('New Project… (Ctrl+Shift+N)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.listTemplates'));
    expect(find.text('Go Application'), findsOneWidget);
    expect(find.text('Go HTTP Service'), findsOneWidget);
    expect(find.text('Flutter App'), findsOneWidget);
    expect(find.text('Full-Stack Go + Flutter'), findsOneWidget);

    // 2. Select Go HTTP Service, set name + location, and create.
    await tester.tap(find.text('Go HTTP Service'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('mach_new_project_name')), 'billing_api');
    await tester.enterText(find.byKey(const Key('mach_new_project_location')), '/projects');
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_new_project_create_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('workspace.createProject'));
    expect(find.textContaining('billing_api'), findsWidgets);
    expect(client.currentBufferText, contains('Hello from billing_api!'));

    // 2b. Hover play icon & fold chevron on `func main() {` (line 5) -> cursor becomes click + hover pill activates,
    // and clicking Play runs `go.runTarget` in the NEW project directory (`/projects/billing_api`).
    final Offset canvasTopLeft = tester.getTopLeft(find.byType(CodeCanvas));
    final CodeCanvasRenderBox box =
        tester.renderObject<CodeCanvasRenderBox>(find.byType(CodeCanvas));
    final double line5Y = CodeCanvasRenderBox.topPadding + 4 * box.lineHeight + box.lineHeight / 2;
    final Offset playPos = canvasTopLeft + Offset(CodeCanvasRenderBox.gutterWidth - 8.5, line5Y);
    final Offset foldPos = canvasTopLeft + Offset(CodeCanvasRenderBox.gutterWidth - 22.0, line5Y);
    final Offset codePos = canvasTopLeft + Offset(CodeCanvasRenderBox.gutterWidth + 40.0, line5Y);

    final TestGesture mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await mouse.addPointer(location: codePos);
    await tester.pump();
    expect(tester.widget<CodeCanvas>(find.byType(CodeCanvas)).hoveredGutter, isNull);

    await mouse.moveTo(playPos);
    await tester.pump();
    expect(
      tester.widget<CodeCanvas>(find.byType(CodeCanvas)).hoveredGutter,
      equals(const GutterHoverHit(kind: 'run', lineNumber: 5)),
    );
    final MouseRegion editorMouse = tester.widget<MouseRegion>(
      find.ancestor(of: find.byType(CodeCanvas), matching: find.byType(MouseRegion)).first,
    );
    expect(editorMouse.cursor, equals(SystemMouseCursors.click));

    await mouse.moveTo(foldPos);
    await tester.pump();
    expect(
      tester.widget<CodeCanvas>(find.byType(CodeCanvas)).hoveredGutter,
      equals(const GutterHoverHit(kind: 'fold', lineNumber: 5)),
    );

    await mouse.moveTo(codePos);
    await tester.pump();
    final MouseRegion editorMouseText = tester.widget<MouseRegion>(
      find.ancestor(of: find.byType(CodeCanvas), matching: find.byType(MouseRegion)).first,
    );
    expect(editorMouseText.cursor, equals(SystemMouseCursors.text));

    await tester.tapAt(playPos);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('go.runTarget'));
    expect(client.lastCommandParams['go.runTarget']?['kind'], equals('go.main'));
    expect(client.lastCommandParams['go.runTarget']?['workingDir'], equals('/projects/billing_api'));

    // 3. Open Workspace Folder button launches visual FolderPickerDialog with Go/Flutter badges.
    await tester.tap(find.byTooltip('Open Workspace Folder… (Ctrl+O)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.browseDirs'));
    expect(find.byKey(const Key('mach_folder_picker_path')), findsOneWidget);
    expect(find.text('orders_api'), findsOneWidget);
    expect(find.text('mobile_app'), findsOneWidget);

    await tester.tap(find.text('orders_api'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_folder_confirm_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.open'));
    expect(client.lastCommandParams['workspace.open']?['rootDir'], equals('/projects/orders_api'));

    // 4. IntelliJ-style Project Switcher dropdown lists Recent Projects with Switch + Open in New Window!
    await tester.tap(find.byKey(const Key('mach_project_switcher_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('workspace.recentProjects'));
    expect(find.byKey(const Key('mach_project_switcher_menu')), findsOneWidget);
    expect(find.byTooltip('Open orders_api in New Window'), findsOneWidget);

    // Click 'ide' in Recent Projects -> prompts whether to open in This Window or New Window.
    await tester.tap(find.text('/projects/ide'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_open_project_window_dialog')), findsOneWidget);
    expect(find.byKey(const Key('mach_open_project_this_window_btn')), findsOneWidget);
    expect(find.byKey(const Key('mach_open_project_new_window_btn')), findsOneWidget);

    await tester.tap(find.byKey(const Key('mach_open_project_this_window_btn')));
    await tester.pumpAndSettle();
    expect(client.lastCommandParams['workspace.open']?['rootDir'], equals('/projects/ide'));
  });

  testWidgets('New Project wizard shows Flutter platform checkboxes and sends selected platforms',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.0));
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('New Project… (Ctrl+Shift+N)'));
    await tester.pumpAndSettle();

    // Go Application hides Flutter Target Platforms.
    expect(find.text('Flutter Target Platforms'), findsNothing);

    // Selecting Flutter App reveals all 6 platform checkboxes + presets.
    await tester.tap(find.text('Flutter App'));
    await tester.pumpAndSettle();
    expect(find.text('Flutter Target Platforms'), findsOneWidget);
    expect(find.byKey(const Key('mach_flutter_platform_linux')), findsOneWidget);
    expect(find.byKey(const Key('mach_flutter_platform_android')), findsOneWidget);
    expect(find.byKey(const Key('mach_flutter_platform_web')), findsOneWidget);

    // Tap Desktop preset (linux, macos, windows) and add web.
    await tester.tap(find.text('Desktop'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_flutter_platform_web')));
    await tester.pumpAndSettle();
    expect(find.text('linux/'), findsOneWidget);
    expect(find.text('web/'), findsOneWidget);
    expect(find.text('android/'), findsNothing);

    await tester.enterText(find.byKey(const Key('mach_new_project_name')), 'flutter_desk');
    await tester.enterText(find.byKey(const Key('mach_new_project_location')), '/projects');
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_new_project_create_btn')));
    await tester.pumpAndSettle();

    expect(client.lastCommandParams['workspace.createProject']?['template'], equals('flutter-app'));
    expect(
      client.lastCommandParams['workspace.createProject']?['platforms'],
      equals(<String>['linux', 'macos', 'windows', 'web']),
    );
  });

  testWidgets('New Project wizard supports Java Application (Maven) template with Java Package',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.0));
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('New Project… (Ctrl+Shift+N)'));
    await tester.pumpAndSettle();

    await tester.tap(find.text('Java Application (Maven)'));
    await tester.pumpAndSettle();

    expect(find.text('Java Package'), findsOneWidget);
    expect(find.byKey(const Key('mach_new_project_java_package')), findsOneWidget);

    await tester.enterText(find.byKey(const Key('mach_new_project_name')), 'billing_api');
    await tester.enterText(find.byKey(const Key('mach_new_project_location')), '/projects');
    await tester.enterText(
      find.byKey(const Key('mach_new_project_java_package')),
      'com.acme.billing',
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_new_project_create_btn')));
    await tester.pumpAndSettle();

    expect(client.lastCommandParams['workspace.createProject']?['template'], equals('java-cli'));
    expect(
      client.lastCommandParams['workspace.createProject']?['modulePath'],
      equals('com.acme.billing'),
    );
  });

  testWidgets('New Project wizard supports Java Application (Gradle) template with Java Package',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.0));
    await tester.pumpAndSettle();

    await tester.tap(find.byTooltip('New Project… (Ctrl+Shift+N)'));
    await tester.pumpAndSettle();

    await tester.tap(find.text('Java Application (Gradle)'));
    await tester.pumpAndSettle();

    expect(find.text('Java Package'), findsOneWidget);
    expect(find.text('build.gradle.kts'), findsOneWidget);
    expect(find.text('settings.gradle.kts'), findsOneWidget);

    await tester.enterText(find.byKey(const Key('mach_new_project_name')), 'orders_gradle');
    await tester.enterText(find.byKey(const Key('mach_new_project_location')), '/projects');
    await tester.enterText(
      find.byKey(const Key('mach_new_project_java_package')),
      'com.acme.orders',
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const Key('mach_new_project_create_btn')));
    await tester.pumpAndSettle();

    expect(client.lastCommandParams['workspace.createProject']?['template'], equals('java-gradle'));
    expect(
      client.lastCommandParams['workspace.createProject']?['modulePath'],
      equals('com.acme.orders'),
    );
  });

  testWidgets('Project switcher dropdown prompts This Window vs New Window and honors Cancel',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    final List<String> newWindowTargets = <String>[];

    await tester.pumpWidget(
      MachApp(
        client: client,
        workspaceDir: '/projects/orders_api',
        initialZoom: 1.0,
        onOpenInNewWindow: (String dir) async {
          newWindowTargets.add(dir);
          return true;
        },
      ),
    );
    await tester.pumpAndSettle();

    // Seed /projects/orders_api as current recent project so both orders_api and ide appear.
    await client.dispatchCommand('workspace.open', <String, dynamic>{'rootDir': '/projects/orders_api'});

    // 1. Clicking the already-open project closes the dropdown without prompting.
    await tester.tap(find.byKey(const Key('mach_project_switcher_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_project_switcher_menu')), findsOneWidget);
    await tester.tap(find.text('/projects/orders_api'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_open_project_window_dialog')), findsNothing);

    // 2. Selecting another project and clicking Cancel leaves workspace unchanged.
    await tester.tap(find.byKey(const Key('mach_project_switcher_btn')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('/projects/ide'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_open_project_window_dialog')), findsOneWidget);

    await tester.tap(find.byKey(const Key('mach_open_project_cancel_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_open_project_window_dialog')), findsNothing);
    expect(newWindowTargets, isEmpty);
    expect(client.lastCommandParams['workspace.open']?['rootDir'], equals('/projects/orders_api'));

    // 3. Selecting another project and clicking New Window launches a new instance without replacing current window.
    await tester.tap(find.byKey(const Key('mach_project_switcher_btn')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('/projects/ide'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_open_project_new_window_btn')));
    await tester.pumpAndSettle();

    expect(newWindowTargets, equals(<String>['/projects/ide']));
    expect(client.lastCommandParams['workspace.open']?['rootDir'], equals('/projects/orders_api'));

    // 4. Selecting another project and clicking This Window switches the current workspace.
    await tester.tap(find.byKey(const Key('mach_project_switcher_btn')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('/projects/ide'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_open_project_this_window_btn')));
    await tester.pumpAndSettle();

    expect(client.lastCommandParams['workspace.open']?['rootDir'], equals('/projects/ide'));
  });
}

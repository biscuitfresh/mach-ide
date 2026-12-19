import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets('Top bar right-aligns Settings cog as far-right button and places Git branch dropdown beside Project switcher',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    final Finder projFinder = find.byKey(const Key('mach_project_switcher_btn'));
    final Finder branchFinder = find.byKey(const Key('mach_git_branch_dropdown'));
    final Finder settingsFinder = find.byKey(const Key('mach_topbar_settings_btn'));
    final Finder themeFinder = find.byTooltip('Switch Theme (Islands Dark)');

    expect(projFinder, findsOneWidget);
    expect(branchFinder, findsOneWidget);
    expect(settingsFinder, findsOneWidget);
    expect(themeFinder, findsOneWidget);

    final Rect projRect = tester.getRect(projFinder);
    final Rect branchRect = tester.getRect(branchFinder);
    final Rect themeRect = tester.getRect(themeFinder);
    final Rect settingsRect = tester.getRect(settingsFinder);

    // Git branch dropdown sits right next to the Project switcher on the left.
    expect(branchRect.left, greaterThanOrEqualTo(projRect.right));
    expect(branchRect.left - projRect.right, lessThan(24.0));
    expect(find.descendant(of: branchFinder, matching: find.text('main')), findsOneWidget);

    // Settings cog is right-aligned at the far right edge, past Switch Theme.
    expect(settingsRect.left, greaterThanOrEqualTo(themeRect.right - 1.0));
    expect(settingsRect.right, greaterThan(1380.0));

    // Clicking the top-bar Git branch dropdown opens the branch switcher popover and checks out a branch.
    await tester.tap(branchFinder);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_git_branch_menu')), findsOneWidget);
    expect(find.text('feature/vcs-studio'), findsOneWidget);

    await tester.tap(find.text('Checkout').first);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.checkout'));
    expect(
      find.descendant(of: branchFinder, matching: find.text('feature/vcs-studio')),
      findsOneWidget,
    );

    // Project switcher menu also offers Welcome Screen navigation.
    await tester.tap(projFinder);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Welcome Screen'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_welcome_screen')), findsOneWidget);
  });

  testWidgets('First-time launch with no recent projects displays Mach Welcome Screen with Customize and Shortcuts tabs',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1280, 800));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(
      MachApp(
        client: client,
        showWelcomeIfEmpty: true,
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_welcome_screen')), findsOneWidget);
    expect(find.text('Welcome to Mach'), findsOneWidget);
    expect(find.text('v1.10.0'), findsAtLeastNWidgets(1));
    expect(find.byType(Image), findsAtLeastNWidgets(1));
    expect(find.text('New Project'), findsOneWidget);
    expect(find.text('Open Folder'), findsOneWidget);
    expect(find.text('Clone Repository'), findsOneWidget);

    // Clear any preview recent projects -> first-time Getting Started onboarding card appears.
    while (find.byTooltip('Remove from Recent Projects').evaluate().isNotEmpty) {
      await tester.tap(find.byTooltip('Remove from Recent Projects').first);
      await tester.pumpAndSettle();
    }
    expect(find.text('GETTING STARTED'), findsOneWidget);

    // Switch to Customize tab -> shows themes and zoom controls.
    await tester.tap(find.text('Customize'));
    await tester.pumpAndSettle();
    expect(find.text('Customize Appearance'), findsOneWidget);
    expect(find.text('Islands Light'), findsOneWidget);

    // Switch to Shortcuts & Tips tab -> shows keyboard shortcuts.
    await tester.tap(find.text('Shortcuts & Tips'));
    await tester.pumpAndSettle();
    expect(find.text('Keyboard Shortcuts & Tips'), findsOneWidget);
    expect(find.text('Ctrl+Shift+A'), findsOneWidget);
  });

  testWidgets('Output window is selectable/copyable and non-Git workspace offers Initialize Git Repository in dropdown',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final _NonRepoClient client = _NonRepoClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // RUN · OUTPUT uses SelectableText and provides a Copy Output button.
    expect(find.byKey(const Key('mach_output_selectable_text')), findsOneWidget);
    expect(find.byKey(const Key('mach_copy_output_btn')), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_copy_output_btn')));
    await tester.pump(const Duration(milliseconds: 50));

    // Opening Git branch dropdown when not a Git repo offers Initialize Git Repository.
    await tester.tap(find.byKey(const Key('mach_git_branch_dropdown')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_git_menu_init_repo_btn')), findsOneWidget);

    await tester.tap(find.byKey(const Key('mach_git_menu_init_repo_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.init'));
    expect(
      find.descendant(
        of: find.byKey(const Key('mach_git_branch_dropdown')),
        matching: find.text('main'),
      ),
      findsOneWidget,
    );
  });

  testWidgets('Git branch dropdown supports Manage Remotes, Push, Pull, and Fetch',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Open Git dropdown -> Manage Remotes -> add a second remote `upstream`.
    await tester.tap(find.byKey(const Key('mach_git_branch_dropdown')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_git_menu_remotes_btn')), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_git_menu_remotes_btn')));
    await tester.pumpAndSettle();

    expect(find.text('Manage Git Remotes'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('mach_remote_name_input')), 'upstream');
    await tester.enterText(
      find.byKey(const Key('mach_remote_url_input')),
      'git@github.com:mach-dev/upstream.git',
    );
    await tester.tap(find.byKey(const Key('mach_remote_save_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.remotes'));
    expect(find.text('upstream'), findsOneWidget);

    await tester.tap(find.text('Close'));
    await tester.pumpAndSettle();

    // Open Git dropdown -> Push -> confirm push.
    await tester.tap(find.byKey(const Key('mach_git_branch_dropdown')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_git_menu_push_btn')));
    await tester.pumpAndSettle();
    expect(find.text('Push Commits'), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_push_confirm_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.push'));

    // Pull & Fetch from top-bar Git dropdown.
    await tester.tap(find.byKey(const Key('mach_git_branch_dropdown')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_git_menu_pull_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.pull'));

    await tester.tap(find.byKey(const Key('mach_git_branch_dropdown')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_git_menu_fetch_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.fetch'));
  });

  testWidgets('Empty editor state, Settings brand header, and quick startup splash render cleanly',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(
      MachApp(
        client: client,
        initialThemeId: 'islands-light',
        showStartupSplash: true,
      ),
    );
    await tester.pump(const Duration(milliseconds: 50));

    // Startup splash is visible immediately on launch with Mach v1.10.0 branding.
    final Finder splashFinder = find.byKey(const Key('mach_startup_splash'));
    expect(splashFinder, findsOneWidget);
    expect(find.descendant(of: splashFinder, matching: find.text('Mach')), findsOneWidget);
    expect(find.descendant(of: splashFinder, matching: find.text('v1.10.0')), findsOneWidget);

    // After the brief splash minimum beat + fade-out, splash unmounts cleanly.
    await tester.pump(const Duration(milliseconds: 500));
    await tester.pump(const Duration(milliseconds: 350));
    await tester.pumpAndSettle();
    expect(splashFinder, findsNothing);

    // Closing the last open tab reveals the Mach Empty Editor State and hides breadcrumbs.
    final Finder closeTabFinder = find.byIcon(Icons.close).first;
    await tester.tap(closeTabFinder);
    await tester.pumpAndSettle();

    final Finder emptyBrand = find.byKey(const Key('mach_empty_editor_brand'));
    expect(emptyBrand, findsOneWidget);
    expect(find.byKey(const Key('mach_breadcrumb_bar')), findsNothing);
    expect(find.descendant(of: emptyBrand, matching: find.text('Mach')), findsOneWidget);
    expect(find.descendant(of: emptyBrand, matching: find.text('v1.10.0')), findsOneWidget);

    // Opening Settings displays the obsidian Mach brand header banner.
    await tester.tap(find.byKey(const Key('mach_topbar_settings_btn')));
    await tester.pumpAndSettle();
    final Finder settingsBrand = find.byKey(const Key('mach_settings_brand_header'));
    expect(settingsBrand, findsOneWidget);
    expect(find.descendant(of: settingsBrand, matching: find.text('Mach')), findsOneWidget);
    expect(find.descendant(of: settingsBrand, matching: find.text('v1.10.0')), findsOneWidget);
  });

  testWidgets('Settings SDKs & Build Tools downloads Gradle and persists paths via prefs.set', (
    WidgetTester tester,
  ) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Open Settings and switch to SDKs & Build Tools.
    await tester.tap(find.byKey(const Key('mach_topbar_settings_btn')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_settings_nav_sdks')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_settings_sdks_section')), findsOneWidget);
    expect(find.text('Java JDK (JAVA_HOME)'), findsOneWidget);
    expect(find.text('Gradle'), findsOneWidget);
    expect(find.text('Maven'), findsOneWidget);
    expect(find.text('Go SDK'), findsOneWidget);
    expect(find.text('Flutter SDK'), findsOneWidget);

    // Click Download Gradle and verify toolchains.install runs and populates the path field.
    await tester.tap(find.byKey(const Key('mach_settings_download_gradle_btn')));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('toolchains.install'));
    expect(client.lastCommandParams['toolchains.install']?['tool'], 'gradle');
    final TextField gradleField = tester.widget<TextField>(
      find.byKey(const Key('mach_settings_gradle_path')),
    );
    expect(gradleField.controller?.text, '/managed/mach/tools/gradle-8.12.1');

    // Apply & Save sends gradlePath in prefs.set.
    await tester.tap(find.byKey(const Key('mach_settings_save_btn')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('prefs.set'));
    expect(
      client.lastCommandParams['prefs.set']?['gradlePath'],
      '/managed/mach/tools/gradle-8.12.1',
    );
  });
}

class _NonRepoClient extends FallbackPreviewEngineClient {
  bool _initialized = false;

  @override
  Future<dynamic> dispatchCommand(String commandId, Map<String, dynamic> params) async {
    if (commandId == 'vcs.status' && !_initialized) {
      dispatchedCommands.add(commandId);
      return <String, dynamic>{
        'gitAvailable': true,
        'isRepo': false,
        'branch': '',
        'ahead': 0,
        'behind': 0,
        'files': const <Map<String, dynamic>>[],
        'conflicts': 0,
        'error': 'fatal: not a git repository',
      };
    }
    if (commandId == 'vcs.branches' && !_initialized) {
      dispatchedCommands.add(commandId);
      throw StateError('vcs: not a git repository');
    }
    if (commandId == 'vcs.init') {
      _initialized = true;
    }
    return super.dispatchCommand(commandId, params);
  }
}

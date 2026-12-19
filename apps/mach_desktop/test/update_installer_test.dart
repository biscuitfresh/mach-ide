import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
    'Click-to-update pill opens approval dialog, verifies SHA-256, and runs user-approved install',
    (WidgetTester tester) async {
      await tester.binding.setSurfaceSize(const Size(1440, 900));
      final FallbackPreviewEngineClient client = FallbackPreviewEngineClient(
        previewUpdateInfo: <String, dynamic>{
          'updateAvailable': true,
          'latestVersion': '1.11.0',
          'tagName': 'v1.11.0',
          'releaseName': 'Mach IDE v1.11.0',
          'releaseNotes': '- Click-to-update installer\n- SHA-256 checksum verification',
          'releaseUrl': 'https://github.com/biscuitfresh/mach-ide/releases/tag/v1.11.0',
          'assetName': 'mach-ide_1.11.0_amd64.deb',
          'assetUrl': 'https://github.com/biscuitfresh/mach-ide/releases/download/v1.11.0/mach-ide_1.11.0_amd64.deb',
          'assetSize': 42000000,
          'checksumsUrl': 'https://github.com/biscuitfresh/mach-ide/releases/download/v1.11.0/SHA256SUMS.txt',
          'canAutoInstall': true,
          'installStrategy': 'deb-pkexec',
        },
      );

      await tester.pumpWidget(MachApp(client: client));
      await tester.pumpAndSettle();

      // 1. Status bar shows Update v1.11.0 pill.
      final Finder pill = find.byKey(const Key('mach_update_available_pill'));
      expect(pill, findsOneWidget);
      expect(find.text('Update v1.11.0'), findsOneWidget);

      // 2. Clicking the pill opens MachUpdateDialog (does NOT auto-install before approval).
      await tester.tap(pill);
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('mach_update_dialog')), findsOneWidget);
      expect(find.textContaining('mach-ide_1.11.0_amd64.deb'), findsOneWidget);
      expect(find.text('SHA-256 verified'), findsOneWidget);
      expect(client.dispatchedCommands, isNot(contains('session.installUpdate')));

      // 3. Approving installation dispatches session.installUpdate with approved: true.
      await tester.tap(find.byKey(const Key('mach_update_install_btn')));
      await tester.pumpAndSettle();
      expect(client.dispatchedCommands, contains('session.installUpdate'));
      expect(client.lastCommandParams['session.installUpdate']?['approved'], isTrue);
      expect(find.text('SHA-256 OK'), findsOneWidget);
      expect(find.byKey(const Key('mach_update_quit_restart_btn')), findsOneWidget);
    },
  );

  testWidgets(
    'Settings dialog Check for Updates Now opens MachUpdateDialog and reports up-to-date',
    (WidgetTester tester) async {
      await tester.binding.setSurfaceSize(const Size(1440, 900));
      final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

      await tester.pumpWidget(MachApp(client: client));
      await tester.pumpAndSettle();

      await tester.tap(find.byTooltip('Settings (Ctrl+Alt+S)'));
      await tester.pumpAndSettle();

      final Finder checkNowBtn = find.byKey(const Key('mach_settings_check_updates_now_btn'));
      await tester.ensureVisible(checkNowBtn);
      await tester.pumpAndSettle();
      await tester.tap(checkNowBtn);
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('mach_update_dialog')), findsOneWidget);
      expect(find.textContaining('is up to date'), findsOneWidget);
    },
  );
}

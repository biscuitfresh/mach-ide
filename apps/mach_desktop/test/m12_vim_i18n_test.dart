import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M12: Status bar toggles L4 Vim modal mode and switches i18n locale live',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Toggle Vim mode via status bar pill -> dispatches `editor.vimToggle`.
    expect(find.text('Vim: Off'), findsOneWidget);
    await tester.tap(find.text('Vim: Off'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('editor.vimToggle'));
    expect(find.text('VIM: NORMAL'), findsOneWidget);

    // 2. Cycle locale en -> es -> dispatches `i18n.getCatalog` and translates dock header.
    expect(find.text('Locale: en'), findsOneWidget);
    await tester.tap(find.text('Locale: en'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('i18n.getCatalog'));
    expect(find.text('Locale: es'), findsOneWidget);
    expect(find.text('PROYECTO — MÓDULOS POLÍGLOTAS'), findsOneWidget);
  });

  testWidgets(
      'M12: Global IDE zoom renders cleanly at 135% on laptop viewport and supports + / - / reset',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1262, 1537));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client, initialZoom: 1.35));
    await tester.pumpAndSettle();

    expect(find.text('135%'), findsOneWidget);

    await tester.tap(find.byTooltip('Zoom In (Ctrl+=)'));
    await tester.pumpAndSettle();
    expect(find.text('145%'), findsOneWidget);

    await tester.tap(find.byTooltip('Zoom Out (Ctrl+-)'));
    await tester.pumpAndSettle();
    expect(find.text('135%'), findsOneWidget);

    await tester.tap(find.byTooltip('Zoom In (Ctrl+=)'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Reset Zoom (Ctrl+0)'));
    await tester.pumpAndSettle();
    expect(find.text('135%'), findsOneWidget);

    // Narrow tiled split at 160% zoom must also render with zero RenderFlex overflow.
    await tester.binding.setSurfaceSize(const Size(800, 600));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Zoom In (Ctrl+=)'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Zoom In (Ctrl+=)'));
    await tester.pumpAndSettle();
    expect(find.text('155%'), findsOneWidget);
  });
}

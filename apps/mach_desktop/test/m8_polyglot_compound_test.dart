import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M8: POLYGLOT tab renders Go <-> Dart bridge edges and Run/Stop buttons multiplex Compound logs',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Open POLYGLOT bottom dock tab -> dispatches `polyglot.graph`.
    await tester.tap(find.text('POLYGLOT'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('polyglot.graph'));
    expect(find.textContaining('[jsonrpc.method] session.ping'), findsOneWidget);
    expect(find.textContaining('engine/session/session.go:278'), findsOneWidget);

    // 2. Click header Run button -> dispatches `run.startCompound` and `run.logs`.
    await tester.tap(find.byTooltip('Run Selected Configuration'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(client.dispatchedCommands, contains('run.startCompound'));
    expect(client.dispatchedCommands, contains('run.logs'));
    expect(find.textContaining('[Go Engine]'), findsOneWidget);
    expect(find.textContaining('[Flutter Desktop]'), findsOneWidget);

    // 3. Click Stop button -> dispatches `run.stopCompound` and cancels log polling cleanly.
    final Finder stopBtn = find.byTooltip('Stop Active Compound Run (Ctrl+F2)');
    expect(stopBtn, findsOneWidget);
    await tester.tap(stopBtn);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('run.stopCompound'));
    expect(stopBtn, findsNothing);
  });
}

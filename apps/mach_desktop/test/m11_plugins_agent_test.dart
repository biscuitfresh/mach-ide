import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M11: Plug-ins & AI Integrations dialog runs wazero .wasm plug-in and generates 1-click MCP configs',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Open Plug-ins & AI Integrations dialog from top header.
    await tester.tap(find.byTooltip('Plug-ins & AI Integrations (Wasm · MCP)'));
    await tester.pumpAndSettle();

    expect(client.dispatchedCommands, contains('plugin.list'));
    expect(client.dispatchedCommands, contains('ai.mcpConfig'));
    expect(find.textContaining('0 host imports'), findsOneWidget);
    expect(find.textContaining('Missing context.Context Check'), findsOneWidget);
    expect(find.textContaining('--automation-read-root'), findsOneWidget);
    expect(find.textContaining('--automation-write-root'), findsOneWidget);

    // 2. Execute the sandboxed .wasm plug-in.
    await tester.tap(find.text('Run Wasm'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('plugin.run'));
    expect(find.textContaining('wazero sandbox check OK'), findsOneWidget);

    // 3. Switch MCP client preset to Cursor -> updates target file to .cursor/mcp.json.
    await tester.tap(find.text('Cursor'));
    await tester.pumpAndSettle();
    expect(find.textContaining('.cursor/mcp.json'), findsOneWidget);
  });
}

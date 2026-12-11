import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

class _LiveFlutterPreviewClient extends FallbackPreviewEngineClient {
  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    if (id == 'flutter.devices') {
      dispatchedCommands.add(id);
      return <String, dynamic>{
        'daemonAttached': true,
        'devices': <Map<String, dynamic>>[
          <String, dynamic>{'id': 'linux', 'name': 'Linux (desktop)', 'platform': 'linux-x64'},
        ],
      };
    }
    if (id == 'flutter.widgetTree') {
      dispatchedCommands.add(id);
      return <String, dynamic>{
        'attached': true,
        'root': <String, dynamic>{
          'id': 'w-0',
          'widgetType': 'MachApp',
          'sourcePath': 'lib/main.dart',
          'line': 30,
          'children': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'w-1',
              'widgetType': 'CodeCanvasLive',
              'sourcePath': 'lib/src/editor/code_canvas.dart',
              'line': 42,
            },
          ],
        },
      };
    }
    if (id == 'flutter.selectWidget') {
      dispatchedCommands.add(id);
      return <String, dynamic>{
        'attached': true,
        'direction': 'widget_to_source',
        'node': <String, dynamic>{
          'id': params['widgetId'],
          'widgetType': 'CodeCanvasLive',
          'sourcePath': 'lib/src/editor/code_canvas.dart',
          'line': 42,
        },
      };
    }
    return super.dispatchCommand(id, params);
  }
}

void main() {
  testWidgets(
      'M6 Alpha Gate UI: Flutter Inspector refreshes live VM widget tree, selects widget -> source, and starts Dart DAP',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final _LiveFlutterPreviewClient client = _LiveFlutterPreviewClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Open a Flutter/Dart file so the context-aware Right Dock switches to Flutter Widget Inspector.
    await tester.tap(find.byKey(const Key('mach_tree_item_apps/mach_desktop')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_tree_item_apps/mach_desktop/lib')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_tree_item_apps/mach_desktop/lib/main.dart')));
    await tester.pumpAndSettle();

    // Expand Right Inspector from right rail (starts collapsed by default in Islands layout).
    await tester.tap(find.byTooltip('Expand Inspector Island'));
    await tester.pumpAndSettle();

    // 1. Refresh live widget tree from VM Service -> renders live tree & device count.
    await tester.tap(find.byTooltip('Refresh Live Widget Tree'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('flutter.devices'));
    expect(client.dispatchedCommands, contains('flutter.widgetTree'));
    expect(find.textContaining('VM Service: attached · 1 device(s)'), findsOneWidget);
    expect(find.text('CodeCanvasLive :42'), findsOneWidget);

    // 2. Click live widget node -> dispatches bidirectional `flutter.selectWidget`.
    await tester.tap(find.text('CodeCanvasLive :42'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('flutter.selectWidget'));

    // 3. Launch Dart DAP from Inspector dock -> dispatches `debug.startDart`.
    await tester.tap(find.byTooltip('Debug Flutter / Dart Target'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('debug.startDart'));

    // 4. Verify responsive tiling-WM layout (e.g. i3 half-screen 1262x1537 & narrow 800x600) has zero overflow.
    await tester.binding.setSurfaceSize(const Size(1262, 1537));
    await tester.pumpAndSettle();
    await tester.binding.setSurfaceSize(const Size(800, 600));
    await tester.pumpAndSettle();
  });
}

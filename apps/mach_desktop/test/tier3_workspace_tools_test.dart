import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/editor/code_canvas.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/shell/markdown_preview_pane.dart';
import 'package:mach_desktop/src/shell/tools_profiler_panels.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  testWidgets(
      'Tier 3: Editor tab right-click menu exposes Pin Tab, Close Others, Copy Path & Reveal in Tree',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    final Finder tabFinder = find.byKey(const Key('mach_editor_tab_engine/session/session.go'));
    expect(tabFinder, findsOneWidget);

    // Right-click tab -> opens enhanced context menu.
    final Offset tabCenter = tester.getCenter(tabFinder);
    final TestGesture gesture = await tester.startGesture(
      tabCenter,
      kind: PointerDeviceKind.mouse,
      buttons: kSecondaryMouseButton,
    );
    await gesture.up();
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_tab_menu_pin')), findsOneWidget);
    expect(find.byKey(const Key('mach_tab_menu_close_others')), findsOneWidget);
    expect(find.byKey(const Key('mach_tab_menu_close_unmodified')), findsOneWidget);
    expect(find.byKey(const Key('mach_tab_menu_copy_rel')), findsOneWidget);
    expect(find.byKey(const Key('mach_tab_menu_reveal')), findsOneWidget);

    // Pin the tab -> pin icon appears inside the tab chip.
    await tester.tap(find.byKey(const Key('mach_tab_menu_pin')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_pinned_tab_icon_engine/session/session.go')), findsOneWidget);
  });

  testWidgets(
      'Tier 3: Terminal panel supports Find-in-Buffer bar and Side-by-Side Split Terminal',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    await tester.tap(find.text('TERMINAL'));
    await tester.pumpAndSettle();

    // Open Find-in-Buffer bar.
    await tester.tap(find.byKey(const Key('mach_terminal_find_toggle_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_terminal_find_bar')), findsOneWidget);

    await tester.enterText(find.byKey(const Key('mach_terminal_find_input')), 'mach');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_terminal_find_close')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_terminal_find_bar')), findsNothing);

    // Split Terminal Side-by-Side -> renders two independent terminal panes.
    await tester.tap(find.byKey(const Key('mach_terminal_split_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_terminal_split_view')), findsOneWidget);

    // Clicking split button again closes split back to single terminal.
    await tester.tap(find.byKey(const Key('mach_terminal_split_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_terminal_split_view')), findsNothing);
  });

  testWidgets(
      'Tier 3: Markdown Live Preview, Visual HTTP/DB Tools, and Clickable Profiler Flame Bars render cleanly',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1100, 760));
    String? jumpedFile;
    int? jumpedLine;
    bool mdClosed = false;

    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark().copyWith(
          extensions: const <ThemeExtension<dynamic>>[MachTokens.islandsDark],
        ),
        home: Scaffold(
          body: Column(
            children: <Widget>[
              Expanded(
                child: MachMarkdownPreviewPane(
                  markdown: '# Mach IDE\n\n> Fast native IDE\n\n- **Go** and `Flutter`\n\n| Col | Val |\n|---|---|\n| A | 1 |\n\n```go\nfunc main() {}\n```\n',
                  fileName: 'README.md',
                  onClose: () => mdClosed = true,
                ),
              ),
              Expanded(
                child: MachToolsPanel(
                  summary: 'HTTP 200 OK',
                  httpResponse: const <String, dynamic>{
                    'statusCode': 200,
                    'durationMs': 12.4,
                    'body': '{"status":"ok","count":3}',
                  },
                  dbTables: const <Map<String, dynamic>>[
                    <String, dynamic>{
                      'name': 'users',
                      'columns': <Map<String, dynamic>>[
                        <String, dynamic>{'name': 'id', 'type': 'INTEGER', 'primaryKey': true},
                        <String, dynamic>{'name': 'email', 'type': 'TEXT', 'nullable': false},
                      ],
                    },
                  ],
                  onRunHttp: () {},
                  onInspectDb: () {},
                ),
              ),
              Expanded(
                child: MachProfilerPanel(
                  summary: 'pprof CPU profile',
                  flameFrames: const <Map<String, dynamic>>[
                    <String, dynamic>{
                      'name': 'session.Dispatch',
                      'file': 'engine/session/session.go',
                      'line': 42,
                      'totalPct': 48.5,
                    },
                  ],
                  timelineFrames: const <Map<String, dynamic>>[
                    <String, dynamic>{'frameNumber': 1, 'totalMs': 5.2, 'jank': false},
                    <String, dynamic>{'frameNumber': 2, 'totalMs': 19.4, 'jank': true},
                  ],
                  onJumpToLocation: (String p, int l) {
                    jumpedFile = p;
                    jumpedLine = l;
                  },
                ),
              ),
            ],
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // 1. Markdown preview content + close button.
    expect(find.byKey(const Key('mach_markdown_preview_pane')), findsOneWidget);
    expect(find.textContaining('func main() {}'), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_markdown_preview_close_btn')));
    expect(mdClosed, isTrue);

    // 2. HTTP JSON viewer & DB Schema switcher.
    expect(find.byKey(const Key('mach_http_response_viewer')), findsOneWidget);
    expect(find.text('HTTP 200'), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_tools_mode_db')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_db_schema_browser')), findsOneWidget);
    expect(find.textContaining('users'), findsOneWidget);
    expect(find.text('PRIMARY KEY'), findsOneWidget);

    // 3. Clickable pprof flame bar jumps to source.
    expect(find.byKey(const Key('mach_profiler_visual_panel')), findsOneWidget);
    await tester.tap(find.byKey(const Key('mach_flame_bar_0')));
    expect(jumpedFile, 'engine/session/session.go');
    expect(jumpedLine, 42);
  });

  testWidgets(
      'Font ligatures are disabled by default across CodeCanvas and toggleable in Settings',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // Default: ligatures OFF (calt=0, liga=0, dlig=0) so != renders literally.
    final CodeCanvas initialCanvas = tester.widget<CodeCanvas>(find.byType(CodeCanvas).first);
    expect(initialCanvas.fontLigatures, isFalse);
    final List<FontFeature>? disabledFeatures = machCodeFontFeatures(ligatures: false);
    expect(disabledFeatures, isNotNull);
    expect(
      disabledFeatures!.map((FontFeature f) => '${f.feature}=${f.value}').toList(),
      containsAll(<String>['calt=0', 'liga=0', 'dlig=0']),
    );
    expect(machCodeFontFeatures(ligatures: true), isNull);

    // Open Settings and verify the ligatures switch defaults to false and toggles cleanly.
    await tester.tap(find.byTooltip('Settings (Ctrl+Alt+S)'));
    await tester.pumpAndSettle();
    final Finder switchFinder = find.byKey(const Key('mach_settings_ligatures_switch'));
    await tester.ensureVisible(switchFinder);
    final SwitchListTile initialTile = tester.widget<SwitchListTile>(switchFinder);
    expect(initialTile.value, isFalse);

    await tester.tap(switchFinder);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('mach_settings_save_btn')));
    await tester.pumpAndSettle();

    final CodeCanvas updatedCanvas = tester.widget<CodeCanvas>(find.byType(CodeCanvas).first);
    expect(updatedCanvas.fontLigatures, isTrue);
  });
}

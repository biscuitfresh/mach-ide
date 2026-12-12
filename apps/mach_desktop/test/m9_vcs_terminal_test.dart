import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';
import 'package:mach_desktop/src/shell/terminal_panel.dart';
import 'package:xterm/xterm.dart';

void main() {
  testWidgets(
      'M9: GIT tab resolves 3-way conflict via ThreeWayMergeDialog and TERMINAL tab jumps on clickable stack links',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Open GIT bottom dock tab -> dispatches `vcs.status` and `vcs.log`.
    await tester.tap(find.text('GIT'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.status'));
    expect(client.dispatchedCommands, contains('vcs.log'));
    expect(find.textContaining('Git branch: main'), findsOneWidget);
    expect(find.text('Resolve 3-Way'), findsOneWidget);

    // 2. Stage modified file.
    await tester.tap(find.text('Stage'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.stage'));

    // 3. Open 3-Way Merge Resolver dialog and accept Theirs.
    await tester.tap(find.text('Resolve 3-Way'));
    await tester.pumpAndSettle();
    expect(find.textContaining('3-Way Merge Resolver'), findsOneWidget);
    expect(find.text('const Port = 7070'), findsOneWidget);
    expect(find.text('const Port = 8080'), findsOneWidget);
    expect(find.text('const Port = 9090'), findsOneWidget);

    await tester.tap(find.text('Accept Theirs (feature)'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Apply & Stage Resolution'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('vcs.threeWayMerge'));
    expect(find.text('Resolve 3-Way'), findsNothing);

    // 4. Open TERMINAL tab -> dispatches `terminal.open` and `terminal.read`.
    await tester.tap(find.text('TERMINAL'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.open'));
    expect(client.dispatchedCommands, contains('terminal.read'));

    // 5. Click the rendered Go stack link chip -> dispatches `terminal.resolveLink`.
    final Finder linkFinder = find.text('↗ engine/session/session.go:278');
    expect(linkFinder, findsOneWidget);
    await tester.tap(linkFinder);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.resolveLink'));

    // 6. Type a command into the terminal prompt and click Run -> dispatches `terminal.write`.
    await tester.enterText(find.byType(EditableText), 'go test ./...');
    await tester.tap(find.text('Run'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.write'));
    expect(find.text('\$ go test ./...'), findsOneWidget);
  });

  testWidgets(
      'Interactive PTY terminal renders xterm TerminalView, streams rawBase64 ANSI output, and sends raw keystrokes',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final _PtyPreviewClient client = _PtyPreviewClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Open TERMINAL tab -> receives pty: true and mounts xterm TerminalView!
    await tester.tap(find.text('TERMINAL'));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('mach_xterm_view')), findsOneWidget);
    final TerminalView termView =
        tester.widget<TerminalView>(find.byKey(const Key('mach_xterm_view')));
    expect(
      termView.theme.selection.a,
      allOf(greaterThan(0.1), lessThan(0.6)),
      reason: 'xterm paints selection over glyphs, so selection must stay translucent',
    );
    expect(termView.theme.cursor.a, lessThan(1.0));
    expect(find.text('Run'), findsNothing);
    expect(client.dispatchedCommands, contains('terminal.open'));
    expect(client.dispatchedCommands, contains('terminal.read'));

    // Clickable Go stack link bar still works alongside xterm!
    expect(find.text('↗ engine/session/session.go:278'), findsOneWidget);

    // Send a raw keystroke (Enter) into TerminalView -> dispatches terminal.write.
    await tester.tap(find.byKey(const Key('mach_xterm_view')));
    await tester.pump(const Duration(milliseconds: 350));
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.write'));
  });

  testWidgets('Multiple terminal tabs open independent sessions, switch cleanly, and close individually',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    addTearDown(() => tester.binding.setSurfaceSize(null));

    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();
    await tester.pumpWidget(MachApp(client: client, showStartupSplash: false));
    await tester.pumpAndSettle();

    // Open TERMINAL tab -> creates first terminal tab ("sh").
    await tester.tap(find.text('TERMINAL'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_terminal_tab_0')), findsOneWidget);
    expect(find.text('sh'), findsOneWidget);

    // Click '+' to open a second independent terminal tab ("sh (2)").
    await tester.tap(find.byKey(const Key('mach_terminal_new_tab_btn')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('mach_terminal_tab_1')), findsOneWidget);
    expect(find.text('sh (2)'), findsOneWidget);

    // Run a command in tab 2 and verify it stays isolated to tab 2.
    await tester.enterText(find.byType(EditableText), 'echo tab-two');
    await tester.tap(find.text('Run'));
    await tester.pumpAndSettle();
    expect(find.text('\$ echo tab-two'), findsOneWidget);

    // Switch back to tab 1 -> tab 1 has its own independent scrollback!
    await tester.tap(find.byKey(const Key('mach_terminal_tab_0')));
    await tester.pumpAndSettle();
    expect(find.text('\$ echo tab-two'), findsNothing);
    expect(find.text('↗ engine/session/session.go:278'), findsOneWidget);

    // Close tab 2 -> dispatches terminal.close while tab 1 stays open.
    await tester.tap(find.byKey(const Key('mach_terminal_tab_close_1')));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('terminal.close'));
    expect(find.byKey(const Key('mach_terminal_tab_1')), findsNothing);
    expect(find.byKey(const Key('mach_terminal_tab_0')), findsOneWidget);
  });

  test('normalizePtyEscapeSequences fixes SGR 4:0, 58 underline color, colon RGB, and split chunks so xterm never gets stuck underlines',
      () {
    // 1. SGR 4:0 turns underline OFF (24) instead of xterm 4.0 leaving it stuck on.
    final (String s1, String c1) = normalizePtyEscapeSequences('\x1b[4mhi\x1b[4:0m ok');
    expect(c1, isEmpty);
    expect(s1, '\x1b[4mhi\x1b[24m ok');

    // 2. SGR 58 underline color containing '4' or '2' is stripped cleanly without turning underline ON.
    final (String s2, String c2) =
        normalizePtyEscapeSequences('\x1b[58;2;255;4;0m\x1b[38:2::10:20:30mtext\x1b[59m');
    expect(c2, isEmpty);
    expect(s2, '\x1b[38;2;10;20;30mtext');

    // 3. Split CSI sequence across two chunks carries cleanly.
    final (String part1, String carry) = normalizePtyEscapeSequences('\x1b[4mA\x1b[4');
    expect(part1, '\x1b[4mA');
    expect(carry, '\x1b[4');
    final (String part2, String carry2) = normalizePtyEscapeSequences(':0mB', carry: carry);
    expect(part2, '\x1b[24mB');
    expect(carry2, isEmpty);

    // 4. Verify directly against xterm Terminal buffer: 'A' is underlined, 'B' is NOT!
    final Terminal term = Terminal();
    term.write(part1);
    term.write(part2);
    final CellData cellA = CellData.empty();
    final CellData cellB = CellData.empty();
    term.buffer.lines[0].getCellData(0, cellA);
    term.buffer.lines[0].getCellData(1, cellB);
    expect(cellA.flags & CellFlags.underline, isNonZero);
    expect(cellB.flags & CellFlags.underline, 0);
  });

  test('normalizePtyEscapeSequences strips private-prefix CSI m (XTMODKEYS) that xterm misreads as SGR underline',
      () {
    // Claude Code / Neovim send `CSI > 4 ; 2 m` (modifyOtherKeys) and `CSI > 4 m`
    // (reset). xterm 4.0 ignores the `>` prefix and applies SGR 4 (underline).
    final (String s1, String c1) = normalizePtyEscapeSequences('\x1b[>4;2mA\x1b[>4mB\x1b[?4mC\x1b[0m');
    expect(c1, isEmpty);
    expect(s1, 'ABC\x1b[0m');

    // Split across PTY chunks: the prefixed fragment must be carried, not leaked.
    final (String p1, String carry) = normalizePtyEscapeSequences('X\x1b[>4');
    expect(p1, 'X');
    expect(carry, '\x1b[>4');
    final (String p2, String carry2) = normalizePtyEscapeSequences(';2mY', carry: carry);
    expect(p2, 'Y');
    expect(carry2, isEmpty);

    final Terminal term = Terminal();
    term.write(s1);
    term.write(p1);
    term.write(p2);
    final CellData cell = CellData.empty();
    for (int col = 0; col < 5; col++) {
      term.buffer.lines[0].getCellData(col, cell);
      expect(cell.flags & CellFlags.underline, 0, reason: 'column $col must not be underlined');
    }
  });

  test('MachTerminalMouseHandler reports wheel as SGR buttons 64/65 (xterm 4.0 sends Shift-modified 68/69)', () {
    final List<String> sent = <String>[];
    final Terminal term = Terminal(mouseHandler: const MachTerminalMouseHandler(), onOutput: sent.add);
    // Fullscreen TUIs (Claude Code `tui: fullscreen`, Neovim) enable button-event
    // tracking with SGR encoding on the alternate screen.
    term.write('\x1b[?1049h\x1b[?1002h\x1b[?1006h');

    expect(term.mouseInput(TerminalMouseButton.wheelUp, TerminalMouseButtonState.down, const CellOffset(4, 2)), isTrue);
    expect(term.mouseInput(TerminalMouseButton.wheelDown, TerminalMouseButtonState.down, const CellOffset(4, 2)), isTrue);
    expect(term.mouseInput(TerminalMouseButton.left, TerminalMouseButtonState.down, const CellOffset(0, 0)), isTrue);
    expect(term.mouseInput(TerminalMouseButton.left, TerminalMouseButtonState.up, const CellOffset(0, 0)), isTrue);
    // Wheel "release" events are never reported.
    expect(term.mouseInput(TerminalMouseButton.wheelUp, TerminalMouseButtonState.up, const CellOffset(4, 2)), isFalse);
    expect(sent, <String>['\x1b[<64;5;3M', '\x1b[<65;5;3M', '\x1b[<0;1;1M', '\x1b[<0;1;1m']);

    // Legacy X10 encoding: 32 + code, 1-based coordinates (xterm 4.0 adds an extra row).
    sent.clear();
    term.write('\x1b[?1006l');
    term.mouseInput(TerminalMouseButton.wheelDown, TerminalMouseButtonState.down, const CellOffset(4, 2));
    expect(sent, <String>['\x1b[M${String.fromCharCode(32 + 65)}${String.fromCharCode(32 + 5)}${String.fromCharCode(32 + 3)}']);

    // No tracking enabled: nothing reported, so xterm falls back to arrow keys.
    sent.clear();
    term.write('\x1b[?1002l');
    expect(term.mouseInput(TerminalMouseButton.wheelUp, TerminalMouseButtonState.down, const CellOffset(0, 0)), isFalse);
    expect(sent, isEmpty);
  });
}

class _PtyPreviewClient extends FallbackPreviewEngineClient {
  @override
  Future<dynamic> dispatchCommand(String commandId, Map<String, dynamic> params) async {
    if (commandId == 'terminal.open') {
      dispatchedCommands.add(commandId);
      lastCommandParams[commandId] = params;
      return <String, dynamic>{
        'sessionId': 'term-pty-1',
        'shell': 'bash',
        'workingDir': '/projects/ide',
        'cols': params['cols'] ?? 120,
        'rows': params['rows'] ?? 24,
        'pty': true,
        'running': true,
        'rawOffset': 0,
      };
    }
    if (commandId == 'terminal.read') {
      dispatchedCommands.add(commandId);
      lastCommandParams[commandId] = params;
      final String ansi = '\x1b[32muser@mach\x1b[0m:\x1b[34m~\x1b[0m\$ claude\r\n';
      return <String, dynamic>{
        'info': <String, dynamic>{
          'sessionId': 'term-pty-1',
          'shell': 'bash',
          'workingDir': '/projects/ide',
          'cols': 120,
          'rows': 24,
          'pty': true,
          'running': true,
          'rawOffset': ansi.length,
        },
        'rawBase64': base64Encode(utf8.encode(ansi)),
        'rawOffset': ansi.length,
        'lines': <Map<String, dynamic>>[
          <String, dynamic>{
            'index': 0,
            'stream': 'stdout',
            'text': 'FAIL engine/session/session.go:278',
            'stackLinks': <Map<String, dynamic>>[
              <String, dynamic>{
                'path': 'engine/session/session.go',
                'line': 278,
                'col': 1,
              },
            ],
          },
        ],
      };
    }
    return super.dispatchCommand(commandId, params);
  }
}

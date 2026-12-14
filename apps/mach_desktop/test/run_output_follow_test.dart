import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/src/shell/run_output_panel.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('Run output follows Flutter debug lines and stays put when scrolled up', (
    WidgetTester tester,
  ) async {
    String log = _debugLog(12);
    await tester.pumpWidget(_harness(fallback: log));
    await tester.pumpAndSettle();

    ScrollPosition position = _consolePosition(tester);
    expect(position.maxScrollExtent, greaterThan(0));
    expect(position.maxScrollExtent - position.pixels, lessThan(2));

    log = _debugLog(40);
    await tester.pumpWidget(_harness(fallback: log));
    await tester.pumpAndSettle();
    position = _consolePosition(tester);
    expect(position.maxScrollExtent - position.pixels, lessThan(2));

    position.jumpTo(0);
    await tester.pump();
    expect(position.pixels, 0);

    log = _debugLog(70);
    await tester.pumpWidget(_harness(fallback: log));
    await tester.pumpAndSettle();
    position = _consolePosition(tester);
    expect(position.pixels, lessThan(position.maxScrollExtent - 48));

    position.jumpTo(position.maxScrollExtent);
    await tester.pump();
    log = _debugLog(100);
    await tester.pumpWidget(_harness(fallback: log));
    await tester.pumpAndSettle();
    position = _consolePosition(tester);
    expect(position.maxScrollExtent - position.pixels, lessThan(2));
  });

  testWidgets('Run output follows streamed lines as they arrive', (WidgetTester tester) async {
    await tester.pumpWidget(_harness(run: _stream(8)));
    await tester.pumpAndSettle();

    await tester.pumpWidget(_harness(run: _stream(48)));
    await tester.pumpAndSettle();

    final ScrollPosition position = _consolePosition(tester);
    expect(position.maxScrollExtent, greaterThan(0));
    expect(position.maxScrollExtent - position.pixels, lessThan(2));
  });
}

Widget _harness({StreamRunState? run, String fallback = ''}) {
  return MaterialApp(
    theme: ThemeData.dark().copyWith(
      extensions: const <ThemeExtension<dynamic>>[MachTokens.islandsDark],
    ),
    home: Scaffold(
      body: SizedBox(
        width: 420,
        height: 140,
        child: MachRunOutputPanel(
          streamRun: run,
          fallbackText: fallback,
          onStop: () {},
          onRerun: () {},
          onRerunFailed: (_) {},
          onJumpToStackLink: (_, _, _) {},
          onOpenSdkSettings: () {},
        ),
      ),
    ),
  );
}

String _debugLog(int lines) {
  return List<String>.generate(
    lines,
    (int i) => 'flutter: debug line $i — Syncing files to device',
  ).join('\n');
}

StreamRunState _stream(int lines) {
  return StreamRunState(
    runId: 'flutter-debug',
    title: 'Flutter',
    kind: 'flutter.app',
    command: 'flutter run',
    workingDir: '/tmp/app',
    running: true,
    passed: false,
    stopped: false,
    exitCode: 0,
    lines: List<StreamLineDto>.generate(
      lines,
      (int i) => StreamLineDto(
        index: i,
        stream: i.isEven ? 'stdout' : 'stderr',
        text: 'flutter: stream line $i',
      ),
    ),
  );
}

ScrollPosition _consolePosition(WidgetTester tester) {
  final Iterable<ScrollPosition> positions = tester
      .stateList<ScrollableState>(find.byType(Scrollable))
      .map((ScrollableState state) => state.position)
      .where((ScrollPosition position) => position.axis == Axis.vertical);
  expect(positions, isNotEmpty);
  return positions.first;
}

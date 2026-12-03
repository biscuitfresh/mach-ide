import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/main.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

void main() {
  testWidgets(
      'M10: PROFILER renders Go pprof flamegraph, coverage gutters & Dart timeline; HTTP/DB runs requests & inspects schema',
      (WidgetTester tester) async {
    await tester.binding.setSurfaceSize(const Size(1440, 900));
    final FallbackPreviewEngineClient client = FallbackPreviewEngineClient();

    await tester.pumpWidget(MachApp(client: client));
    await tester.pumpAndSettle();

    // 1. Open PROFILER tab -> run pprof benchmark flamegraph.
    await tester.tap(find.text('PROFILER'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Profile Go Benchmark (pprof)'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('profile.goBenchmark'));
    expect(find.textContaining('64.2%'), findsOneWidget);
    expect(find.textContaining('inline editor annotations'), findsOneWidget);

    // 2. Run coverage gutters -> updates snapshot with covered/uncovered lines.
    await tester.tap(find.byTooltip('Run Test Coverage Gutters'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('coverage.run'));
    expect(find.textContaining('Coverage: 83.3%'), findsOneWidget);

    // 3. Inspect Dart frame timeline -> shows jank frame count & p95.
    await tester.tap(find.byTooltip('Inspect Dart Frame Timeline'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('profile.dartTimeline'));
    expect(find.textContaining('1 jank'), findsOneWidget);
    expect(find.textContaining('[JANK]'), findsOneWidget);

    // 4. Open HTTP / DB tab -> run .http request and inspect DB schema.
    await tester.ensureVisible(find.text('HTTP / DB'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('HTTP / DB'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Run .http Request'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('tools.runHttp'));
    expect(find.textContaining('HTTP 200 OK'), findsOneWidget);

    await tester.tap(find.byTooltip('Inspect SQLite / Postgres Schema'));
    await tester.pumpAndSettle();
    expect(client.dispatchedCommands, contains('tools.dbSchema'));
    expect(find.textContaining('TABLE users'), findsOneWidget);
    expect(find.textContaining('TABLE sessions'), findsOneWidget);
  });
}

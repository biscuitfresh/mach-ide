import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show ScrollDirection;

import '../theme/mach_tokens.dart';

/// Clickable file:line reference extracted from streamed Go, Dart, or Java output.
class StreamStackLinkDto {
  const StreamStackLinkDto({
    required this.path,
    required this.line,
    this.column = 1,
    this.raw = '',
  });

  final String path;
  final int line;
  final int column;
  final String raw;

  factory StreamStackLinkDto.fromJson(Map<String, dynamic> json) {
    return StreamStackLinkDto(
      path: (json['path'] as String?) ?? '',
      line: (json['line'] as num?)?.toInt() ?? 1,
      column: (json['column'] as num?)?.toInt() ?? 1,
      raw: (json['raw'] as String?) ?? '',
    );
  }
}

/// One live output line emitted by `run.start` / `run.poll`.
class StreamLineDto {
  const StreamLineDto({
    required this.index,
    required this.stream,
    required this.text,
    this.stackLinks = const <StreamStackLinkDto>[],
  });

  final int index;
  final String stream; // 'stdout' | 'stderr' | 'system'
  final String text;
  final List<StreamStackLinkDto> stackLinks;

  factory StreamLineDto.fromJson(Map<String, dynamic> json) {
    final List<dynamic> linksRaw = json['stackLinks'] as List<dynamic>? ?? const <dynamic>[];
    return StreamLineDto(
      index: (json['index'] as num?)?.toInt() ?? 0,
      stream: (json['stream'] as String?) ?? 'stdout',
      text: (json['text'] as String?) ?? '',
      stackLinks: linksRaw
          .whereType<Map<String, dynamic>>()
          .map(StreamStackLinkDto.fromJson)
          .where((StreamStackLinkDto l) => l.path.isNotEmpty)
          .toList(growable: false),
    );
  }
}

/// One test or nested subtest row in Mach's interactive Test Results Tree.
class TestNodeDto {
  const TestNodeDto({
    required this.id,
    required this.name,
    this.parentId = '',
    this.packageName = '',
    required this.status,
    this.durationMs = 0,
    this.output = '',
  });

  final String id;
  final String name;
  final String parentId;
  final String packageName;
  final String status; // 'running' | 'passed' | 'failed' | 'skipped'
  final int durationMs;
  final String output;

  bool get isNested => parentId.isNotEmpty;

  /// Full Go `-run` pattern name (e.g. `TestMath/fail_case` from `pkg::TestMath/fail_case`).
  String get fullTestName {
    final int sep = id.indexOf('::');
    if (sep >= 0 && sep + 2 < id.length) {
      return id.substring(sep + 2);
    }
    return name;
  }

  factory TestNodeDto.fromJson(Map<String, dynamic> json) {
    return TestNodeDto(
      id: (json['id'] as String?) ?? '',
      name: (json['name'] as String?) ?? '',
      parentId: (json['parentId'] as String?) ?? '',
      packageName: (json['package'] as String?) ?? '',
      status: (json['status'] as String?) ?? 'running',
      durationMs: (json['durationMs'] as num?)?.toInt() ?? 0,
      output: (json['output'] as String?) ?? '',
    );
  }
}

/// Summary counters for a live streaming test run.
class TestSummaryDto {
  const TestSummaryDto({
    this.total = 0,
    this.passed = 0,
    this.failed = 0,
    this.skipped = 0,
    this.running = 0,
  });

  final int total;
  final int passed;
  final int failed;
  final int skipped;
  final int running;

  factory TestSummaryDto.fromJson(Map<String, dynamic> json) {
    return TestSummaryDto(
      total: (json['total'] as num?)?.toInt() ?? 0,
      passed: (json['passed'] as num?)?.toInt() ?? 0,
      failed: (json['failed'] as num?)?.toInt() ?? 0,
      skipped: (json['skipped'] as num?)?.toInt() ?? 0,
      running: (json['running'] as num?)?.toInt() ?? 0,
    );
  }
}

/// Accumulated client state for the active or most recent streaming run.
class StreamRunState {
  const StreamRunState({
    required this.runId,
    required this.title,
    required this.kind,
    required this.command,
    required this.workingDir,
    required this.running,
    required this.passed,
    required this.stopped,
    required this.exitCode,
    this.error = '',
    this.durationMs = 0,
    this.lineCount = 0,
    this.lines = const <StreamLineDto>[],
    this.testResults = const <TestNodeDto>[],
    this.summary = const TestSummaryDto(),
    this.launchParams = const <String, dynamic>{},
  });

  final String runId;
  final String title;
  final String kind;
  final String command;
  final String workingDir;
  final bool running;
  final bool passed;
  final bool stopped;
  final int exitCode;
  final String error;
  final int durationMs;
  final int lineCount;
  final List<StreamLineDto> lines;
  final List<TestNodeDto> testResults;
  final TestSummaryDto summary;
  final Map<String, dynamic> launchParams;

  bool get needsToolchainSetup {
    final String lower = error.toLowerCase();
    if (lower.contains('not found on path') || lower.contains('sdks & build tools')) {
      return true;
    }
    return lines.any((StreamLineDto l) {
      final String t = l.text.toLowerCase();
      return t.contains('not found on path') || t.contains('sdks & build tools');
    });
  }

  /// Plain text copy of all streamed output for the Copy Output action.
  String toPlainText() {
    final StringBuffer buf = StringBuffer();
    buf.writeln('$title ($command)');
    for (final StreamLineDto ln in lines) {
      buf.writeln(ln.text);
    }
    if (error.isNotEmpty && !lines.any((StreamLineDto l) => l.text.contains(error))) {
      buf.writeln('ERROR: $error');
    }
    return buf.toString().trimRight();
  }

  /// Merges a fresh `run.start` or incremental `run.poll` JSON payload.
  StreamRunState mergePoll(Map<String, dynamic> json) {
    final List<StreamLineDto> incoming = (json['lines'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<Map<String, dynamic>>()
        .map(StreamLineDto.fromJson)
        .toList(growable: false);

    final List<StreamLineDto> mergedLines;
    if (incoming.isEmpty) {
      mergedLines = lines;
    } else if (lines.isEmpty || incoming.first.index <= lines.first.index) {
      mergedLines = incoming;
    } else {
      final int lastIdx = lines.last.index;
      mergedLines = <StreamLineDto>[
        ...lines,
        ...incoming.where((StreamLineDto l) => l.index > lastIdx),
      ];
    }

    final List<TestNodeDto> parsedTests = (json['testResults'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<Map<String, dynamic>>()
        .map(TestNodeDto.fromJson)
        .toList(growable: false);
    final dynamic sumRaw = json['summary'];
    final TestSummaryDto parsedSummary =
        sumRaw is Map<String, dynamic> ? TestSummaryDto.fromJson(sumRaw) : summary;

    return StreamRunState(
      runId: (json['runId'] as String?) ?? runId,
      title: (json['title'] as String?) ?? title,
      kind: (json['kind'] as String?) ?? kind,
      command: (json['command'] as String?) ?? command,
      workingDir: (json['workingDir'] as String?) ?? workingDir,
      running: (json['running'] as bool?) ?? false,
      passed: (json['passed'] as bool?) ?? false,
      stopped: (json['stopped'] as bool?) ?? false,
      exitCode: (json['exitCode'] as num?)?.toInt() ?? exitCode,
      error: (json['error'] as String?) ?? error,
      durationMs: (json['durationMs'] as num?)?.toInt() ?? durationMs,
      lineCount: (json['lineCount'] as num?)?.toInt() ?? mergedLines.length,
      lines: mergedLines,
      testResults: parsedTests,
      summary: parsedSummary,
      launchParams: launchParams,
    );
  }

  factory StreamRunState.fromStart(
    Map<String, dynamic> json, {
    required Map<String, dynamic> launchParams,
  }) {
    return StreamRunState(
      runId: (json['runId'] as String?) ?? '',
      title: (json['title'] as String?) ?? 'Run',
      kind: (json['kind'] as String?) ?? '',
      command: (json['command'] as String?) ?? '',
      workingDir: (json['workingDir'] as String?) ?? '',
      running: (json['running'] as bool?) ?? false,
      passed: (json['passed'] as bool?) ?? false,
      stopped: (json['stopped'] as bool?) ?? false,
      exitCode: (json['exitCode'] as num?)?.toInt() ?? 0,
      error: (json['error'] as String?) ?? '',
      durationMs: (json['durationMs'] as num?)?.toInt() ?? 0,
      lineCount: (json['lineCount'] as num?)?.toInt() ?? 0,
      launchParams: Map<String, dynamic>.from(launchParams),
    ).mergePoll(json);
  }
}

/// Live streaming Run / Gradle console with split interactive Test Results Tree.
class MachRunOutputPanel extends StatefulWidget {
  const MachRunOutputPanel({
    super.key,
    required this.streamRun,
    required this.fallbackText,
    required this.onStop,
    required this.onRerun,
    required this.onRerunFailed,
    required this.onJumpToStackLink,
    required this.onOpenSdkSettings,
  });

  final StreamRunState? streamRun;
  final String fallbackText;
  final VoidCallback onStop;
  final VoidCallback onRerun;
  final ValueChanged<List<TestNodeDto>> onRerunFailed;
  final void Function(String path, int line, int column) onJumpToStackLink;
  final VoidCallback onOpenSdkSettings;

  @override
  State<MachRunOutputPanel> createState() => _MachRunOutputPanelState();
}

class _MachRunOutputPanelState extends State<MachRunOutputPanel> {
  final ScrollController _consoleScroll = ScrollController();
  String? _selectedTestId;
  bool _failedOnly = false;
  int _lastLineCount = 0;
  int _lastFallbackChars = 0;

  /// True while the viewport is sitting on the latest line. Flutter debug and
  /// `flutter run` append to [MachRunOutputPanel.fallbackText]; Go and Java
  /// runs append [StreamRunState.lines]. Scrolling up to read pauses this.
  bool _pinToBottom = true;
  bool _applyingTail = false;
  int _tailGen = 0;

  @override
  void initState() {
    super.initState();
    _lastLineCount = widget.streamRun?.lines.length ?? 0;
    _lastFallbackChars = widget.fallbackText.length;
    if (_lastLineCount > 0 || _lastFallbackChars > 0) {
      _scheduleFollowTail();
    }
  }

  @override
  void didUpdateWidget(covariant MachRunOutputPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.streamRun?.runId != widget.streamRun?.runId) {
      _selectedTestId = null;
      _failedOnly = false;
      _lastLineCount = 0;
      _pinToBottom = true;
    }
    final int count = widget.streamRun?.lines.length ?? 0;
    final bool linesGrew = count > _lastLineCount;
    final bool showingFallback = widget.streamRun == null;
    final bool fallbackGrew =
        showingFallback && widget.fallbackText.length > _lastFallbackChars;
    // A new launch replaces a long log with a short status line.
    if (showingFallback && widget.fallbackText.length + 64 < _lastFallbackChars) {
      _pinToBottom = true;
    }
    _lastLineCount = count;
    _lastFallbackChars = widget.fallbackText.length;
    if (_selectedTestId == null && _pinToBottom && (linesGrew || fallbackGrew)) {
      _scheduleFollowTail();
    }
  }

  @override
  void dispose() {
    _tailGen++;
    _consoleScroll.dispose();
    super.dispose();
  }

  bool _onConsoleScroll(ScrollNotification notification) {
    if (_applyingTail || notification.metrics.axis != Axis.vertical) {
      return false;
    }
    final bool atBottom = notification.metrics.maxScrollExtent - notification.metrics.pixels <= 48;
    if (notification is UserScrollNotification) {
      // forward moves toward offset 0 (older lines). reverse moves toward the tail.
      if (notification.direction == ScrollDirection.forward) {
        _pinToBottom = false;
      } else if (notification.direction == ScrollDirection.reverse && atBottom) {
        _pinToBottom = true;
      }
      return false;
    }
    if (notification is ScrollEndNotification) {
      _pinToBottom = atBottom;
    }
    return false;
  }

  void _scheduleFollowTail() {
    final int gen = ++_tailGen;
    WidgetsBinding.instance.addPostFrameCallback((_) => _jumpToTail(gen));
  }

  void _jumpToTail(int gen, [int attempt = 0]) {
    if (!mounted || gen != _tailGen || !_pinToBottom) return;
    if (!_consoleScroll.hasClients || !_consoleScroll.position.hasContentDimensions) {
      if (attempt < 8) {
        WidgetsBinding.instance.addPostFrameCallback((_) => _jumpToTail(gen, attempt + 1));
      }
      return;
    }
    final ScrollPosition position = _consoleScroll.position;
    final double gap = position.maxScrollExtent - position.pixels;
    if (gap > 1) {
      _applyingTail = true;
      position.jumpTo(position.maxScrollExtent);
      _applyingTail = false;
    }
    // ListView estimates extent until the new rows lay out, so the first
    // jump can land short of the real tail. Check again next frame.
    final bool stillShort = _consoleScroll.hasClients &&
        _consoleScroll.position.maxScrollExtent - _consoleScroll.position.pixels > 1;
    if (attempt < 8 && (stillShort || attempt == 0)) {
      WidgetsBinding.instance.addPostFrameCallback((_) => _jumpToTail(gen, attempt + 1));
    }
  }

  Widget _consoleView(Widget scrollView) {
    return NotificationListener<ScrollNotification>(
      onNotification: _onConsoleScroll,
      child: scrollView,
    );
  }

  String _formatDuration(int ms) {
    if (ms < 1000) return '${ms}ms';
    return '${(ms / 1000.0).toStringAsFixed(2)}s';
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final StreamRunState? run = widget.streamRun;

    if (run == null) {
      return _consoleView(
        SelectionArea(
          key: const Key('mach_output_selectable_text'),
          child: SingleChildScrollView(
            controller: _consoleScroll,
            child: SizedBox(
              width: double.infinity,
              child: Text(
                widget.fallbackText,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 12,
                ),
              ),
            ),
          ),
        ),
      );
    }

    final Color statusColor = run.running
        ? tokens.accent
        : (run.stopped
            ? tokens.textSecondary
            : (run.passed ? tokens.runGreen : tokens.errorRed));
    final String statusLabel = run.running
        ? 'RUNNING'
        : (run.stopped ? 'STOPPED' : (run.passed ? 'PASSED' : 'FAILED'));

    final List<TestNodeDto> allTests = run.testResults;
    final List<TestNodeDto> failedTests = allTests
        .where((TestNodeDto t) => t.status == 'failed')
        .toList(growable: false);
    final List<TestNodeDto> visibleTests = _failedOnly ? failedTests : allTests;

    TestNodeDto? selectedNode;
    if (_selectedTestId != null) {
      for (final TestNodeDto t in allTests) {
        if (t.id == _selectedTestId) {
          selectedNode = t;
          break;
        }
      }
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        // Live run status & action toolbar
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
          decoration: BoxDecoration(
            color: tokens.headerBg,
            border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
          ),
          child: Wrap(
            spacing: 8,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: <Widget>[
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                decoration: BoxDecoration(
                  color: tokens.panelBg,
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  border: Border.all(color: statusColor),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    Icon(
                      run.running
                          ? Icons.play_circle_outline
                          : (run.passed
                              ? Icons.check_circle_outline
                              : (run.stopped ? Icons.stop_circle_outlined : Icons.cancel_outlined)),
                      size: 12,
                      color: statusColor,
                    ),
                    const SizedBox(width: 4),
                    Text(
                      statusLabel,
                      style: TextStyle(
                        color: statusColor,
                        fontSize: 10.5,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ],
                ),
              ),
              Text(
                run.title,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 11.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
              Text(
                _formatDuration(run.durationMs),
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 10.5,
                ),
              ),
              if (run.summary.total > 0) ...<Widget>[
                Text(
                  '${run.summary.passed} passed · ${run.summary.failed} failed'
                  '${run.summary.skipped > 0 ? ' · ${run.summary.skipped} skipped' : ''}',
                  style: TextStyle(
                    color: run.summary.failed > 0 ? tokens.errorRed : tokens.runGreen,
                    fontSize: 11,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ],
              if (run.running)
                _toolbarButton(
                  key: const Key('mach_run_stop_btn'),
                  tokens: tokens,
                  icon: Icons.stop_rounded,
                  label: 'Stop',
                  color: tokens.errorRed,
                  onTap: widget.onStop,
                ),
              _toolbarButton(
                key: const Key('mach_run_rerun_btn'),
                tokens: tokens,
                icon: Icons.replay_rounded,
                label: 'Re-run',
                color: tokens.accent,
                onTap: widget.onRerun,
              ),
              if (!run.running && failedTests.isNotEmpty)
                _toolbarButton(
                  key: const Key('mach_run_rerun_failed_btn'),
                  tokens: tokens,
                  icon: Icons.refresh_rounded,
                  label: 'Re-run Failed',
                  color: tokens.errorRed,
                  onTap: () => widget.onRerunFailed(failedTests),
                ),
              if (run.needsToolchainSetup)
                _toolbarButton(
                  key: const Key('mach_run_setup_sdks_btn'),
                  tokens: tokens,
                  icon: Icons.build_circle_outlined,
                  label: 'Setup SDKs…',
                  color: tokens.accent,
                  onTap: widget.onOpenSdkSettings,
                ),
            ],
          ),
        ),
        // Split Test Results Tree + Live Console
        Expanded(
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              if (allTests.isNotEmpty) ...<Widget>[
                SizedBox(
                  key: const Key('mach_test_results_tree'),
                  width: 260,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      Container(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                        decoration: BoxDecoration(
                          color: tokens.headerBg,
                          border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
                        ),
                        child: Row(
                          children: <Widget>[
                            Text(
                              'TESTS (${visibleTests.length})',
                              style: TextStyle(
                                color: tokens.textSecondary,
                                fontSize: 10.5,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                            const Spacer(),
                            if (_selectedTestId != null)
                              InkWell(
                                onTap: () => setState(() => _selectedTestId = null),
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                                  child: Text(
                                    'All Output',
                                    style: TextStyle(color: tokens.accent, fontSize: 10.5),
                                  ),
                                ),
                              ),
                            if (failedTests.isNotEmpty)
                              InkWell(
                                key: const Key('mach_test_filter_failed_btn'),
                                onTap: () => setState(() => _failedOnly = !_failedOnly),
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                                  child: Text(
                                    _failedOnly ? 'Show All' : 'Failed Only',
                                    style: TextStyle(
                                      color: _failedOnly ? tokens.accent : tokens.errorRed,
                                      fontSize: 10.5,
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                ),
                              ),
                          ],
                        ),
                      ),
                      Expanded(
                        child: ListView.builder(
                          itemCount: visibleTests.length,
                          itemBuilder: (BuildContext ctx, int idx) {
                            final TestNodeDto node = visibleTests[idx];
                            final bool selected = node.id == _selectedTestId;
                            final IconData icon;
                            final Color iconColor;
                            switch (node.status) {
                              case 'passed':
                                icon = Icons.check_circle_outline;
                                iconColor = tokens.runGreen;
                              case 'failed':
                                icon = Icons.cancel_outlined;
                                iconColor = tokens.errorRed;
                              case 'skipped':
                                icon = Icons.remove_circle_outline;
                                iconColor = tokens.textSecondary;
                              default:
                                icon = Icons.timelapse;
                                iconColor = tokens.accent;
                            }
                            return InkWell(
                              key: Key('mach_test_node_${node.id}'),
                              onTap: () => setState(() {
                                _selectedTestId = selected ? null : node.id;
                              }),
                              child: Container(
                                color: selected ? tokens.selectionBg : Colors.transparent,
                                padding: EdgeInsets.fromLTRB(
                                  node.isNested ? 20 : 8,
                                  4,
                                  8,
                                  4,
                                ),
                                child: Row(
                                  children: <Widget>[
                                    Icon(icon, size: 13, color: iconColor),
                                    const SizedBox(width: 6),
                                    Expanded(
                                      child: Text(
                                        node.name,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: tokens.textPrimary,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 11.5,
                                          fontWeight: node.isNested ? FontWeight.w400 : FontWeight.w600,
                                        ),
                                      ),
                                    ),
                                    if (node.durationMs > 0)
                                      Text(
                                        _formatDuration(node.durationMs),
                                        style: TextStyle(
                                          color: tokens.textSecondary,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 10,
                                        ),
                                      ),
                                  ],
                                ),
                              ),
                            );
                          },
                        ),
                      ),
                    ],
                  ),
                ),
                Container(width: 1, color: tokens.borderSubtle),
              ],
              Expanded(
                child: _consoleView(
                  SelectionArea(
                    key: const Key('mach_output_selectable_text'),
                    child: selectedNode != null && selectedNode.output.isNotEmpty
                        ? SingleChildScrollView(
                            padding: const EdgeInsets.all(8),
                            child: SizedBox(
                              width: double.infinity,
                              child: Text(
                                selectedNode.output,
                                style: TextStyle(
                                  color: selectedNode.status == 'failed'
                                      ? tokens.errorRed
                                      : tokens.textPrimary,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 12,
                                ),
                              ),
                            ),
                          )
                        : ListView.builder(
                            controller: _consoleScroll,
                            padding: const EdgeInsets.all(8),
                            itemCount: run.lines.length,
                            itemBuilder: (BuildContext ctx, int idx) {
                              final StreamLineDto ln = run.lines[idx];
                              final Color lineColor = ln.stream == 'stderr'
                                  ? tokens.errorRed
                                  : (ln.stream == 'system'
                                      ? tokens.textSecondary
                                      : tokens.textPrimary);
                              return Padding(
                                padding: const EdgeInsets.symmetric(vertical: 1),
                                child: Wrap(
                                  spacing: 6,
                                  crossAxisAlignment: WrapCrossAlignment.center,
                                  children: <Widget>[
                                    Text(
                                      ln.text,
                                      style: TextStyle(
                                        color: lineColor,
                                        fontFamily: kMachCodeFontFamily,
                                        fontSize: 12,
                                      ),
                                    ),
                                    for (final StreamStackLinkDto link in ln.stackLinks)
                                      InkWell(
                                        key: Key('mach_run_stack_link_${link.path}_${link.line}'),
                                        onTap: () => widget.onJumpToStackLink(
                                          link.path,
                                          link.line,
                                          link.column,
                                        ),
                                        child: Text(
                                          '↗ ${link.path}:${link.line}',
                                          style: TextStyle(
                                            color: tokens.accent,
                                            fontFamily: kMachCodeFontFamily,
                                            fontSize: 11.5,
                                            decoration: TextDecoration.underline,
                                          ),
                                        ),
                                      ),
                                  ],
                                ),
                              );
                            },
                          ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _toolbarButton({
    required Key key,
    required MachTokens tokens,
    required IconData icon,
    required String label,
    required Color color,
    required VoidCallback onTap,
  }) {
    return InkWell(
      key: key,
      onTap: onTap,
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
        decoration: BoxDecoration(
          color: tokens.panelBg,
          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Icon(icon, size: 13, color: color),
            const SizedBox(width: 4),
            Text(
              label,
              style: TextStyle(
                color: color,
                fontSize: 11,
                fontWeight: FontWeight.w600,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

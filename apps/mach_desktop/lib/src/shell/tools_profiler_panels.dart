import 'dart:convert';

import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Visual **HTTP Client & Database Schema Browser** panel for the `HTTP / DB` bottom tab.
class MachToolsPanel extends StatefulWidget {
  const MachToolsPanel({
    super.key,
    required this.summary,
    required this.httpResponse,
    required this.dbTables,
    required this.onRunHttp,
    required this.onInspectDb,
  });

  final String summary;
  final Map<String, dynamic>? httpResponse;
  final List<Map<String, dynamic>> dbTables;
  final VoidCallback onRunHttp;
  final VoidCallback onInspectDb;

  @override
  State<MachToolsPanel> createState() => _MachToolsPanelState();
}

class _MachToolsPanelState extends State<MachToolsPanel> {
  String _mode = 'auto'; // 'auto' | 'http' | 'db'
  int _selectedTableIndex = 0;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final String effectiveMode = _mode == 'auto'
        ? (widget.dbTables.isNotEmpty && widget.httpResponse == null ? 'db' : 'http')
        : _mode;

    return Column(
      key: const Key('mach_tools_visual_panel'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        // Sub-header toolbar
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: tokens.headerBg,
            border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
          ),
          child: Row(
            children: <Widget>[
              _modeChip('HTTP Client', 'http', effectiveMode == 'http', tokens),
              const SizedBox(width: 6),
              _modeChip(
                'DB Schema (${widget.dbTables.length})',
                'db',
                effectiveMode == 'db',
                tokens,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: (effectiveMode == 'http' && widget.httpResponse != null)
                    ? const SizedBox.shrink()
                    : Text(
                        widget.summary,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                      ),
              ),
              TextButton(
                key: const Key('mach_tools_run_http_btn'),
                style: TextButton.styleFrom(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                  minimumSize: const Size(0, 22),
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                onPressed: () {
                  setState(() => _mode = 'http');
                  widget.onRunHttp();
                },
                child: Text(
                  'Run .http',
                  style: TextStyle(color: tokens.runGreen, fontSize: 11),
                ),
              ),
              const SizedBox(width: 4),
              TextButton(
                key: const Key('mach_tools_inspect_db_btn'),
                style: TextButton.styleFrom(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                  minimumSize: const Size(0, 22),
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                onPressed: () {
                  setState(() => _mode = 'db');
                  widget.onInspectDb();
                },
                child: Text(
                  'Inspect DB',
                  style: TextStyle(color: tokens.accent, fontSize: 11),
                ),
              ),
            ],
          ),
        ),
        Expanded(
          child: effectiveMode == 'db'
              ? _buildDbBrowser(tokens)
              : _buildHttpViewer(tokens),
        ),
      ],
    );
  }

  Widget _modeChip(String label, String value, bool active, MachTokens tokens) {
    return InkWell(
      key: Key('mach_tools_mode_$value'),
      borderRadius: BorderRadius.circular(4),
      onTap: () => setState(() => _mode = value),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
        decoration: BoxDecoration(
          color: active ? tokens.selectionBg : tokens.foldBadgeBg,
          borderRadius: BorderRadius.circular(4),
          border: Border.all(
            color: active ? tokens.accent : tokens.borderSubtle,
          ),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: tokens.textPrimary,
            fontSize: 10.5,
            fontWeight: active ? FontWeight.w600 : FontWeight.w400,
          ),
        ),
      ),
    );
  }

  Widget _buildHttpViewer(MachTokens tokens) {
    final Map<String, dynamic>? resp = widget.httpResponse;
    if (resp == null) {
      return Padding(
        padding: const EdgeInsets.all(10),
        child: Text(
          widget.summary,
          style: TextStyle(
            color: tokens.textSecondary,
            fontSize: 11.5,
            fontFamily: kMachCodeFontFamily,
            fontFamilyFallback: kMachCodeFontFallback,
          ),
        ),
      );
    }
    final int statusCode = (resp['statusCode'] as num?)?.toInt() ?? 0;
    final String statusText = (resp['status'] as String?) ??
        (statusCode > 0 ? '$statusCode' : '');
    final num durationMs = (resp['durationMs'] as num?) ?? 0;
    final String bodyRaw = (resp['body'] as String?) ?? '';
    String formattedBody = bodyRaw;
    try {
      if (bodyRaw.trim().startsWith('{') || bodyRaw.trim().startsWith('[')) {
        final dynamic parsed = jsonDecode(bodyRaw);
        formattedBody = const JsonEncoder.withIndent('  ').convert(parsed);
      }
    } catch (_) {}

    final Color statusColor = (statusCode >= 200 && statusCode < 300) ||
            statusText.startsWith('2')
        ? tokens.runGreen
        : (statusCode >= 400 || statusText.startsWith('4') || statusText.startsWith('5')
            ? tokens.errorRed
            : tokens.syntaxFunction);

    return Column(
      key: const Key('mach_http_response_viewer'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
          decoration: BoxDecoration(
            color: tokens.panelBg,
            border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
          ),
          child: Row(
            children: <Widget>[
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                decoration: BoxDecoration(
                  color: statusColor.withValues(alpha: 0.16),
                  borderRadius: BorderRadius.circular(4),
                  border: Border.all(color: statusColor),
                ),
                child: Text(
                  'HTTP $statusText',
                  style: TextStyle(
                    color: statusColor,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w700,
                    fontFamily: kMachCodeFontFamily,
                    fontFamilyFallback: kMachCodeFontFallback,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Text(
                '${durationMs.toStringAsFixed(1)} ms',
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontSize: 11,
                  fontFamily: kMachCodeFontFamily,
                  fontFamilyFallback: kMachCodeFontFallback,
                ),
              ),
            ],
          ),
        ),
        Expanded(
          child: SelectionArea(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(10),
              child: Text(
                formattedBody.isEmpty ? '<empty body>' : formattedBody,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 11.5,
                  fontFamily: kMachCodeFontFamily,
                  fontFamilyFallback: kMachCodeFontFallback,
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildDbBrowser(MachTokens tokens) {
    if (widget.dbTables.isEmpty) {
      return Padding(
        padding: const EdgeInsets.all(10),
        child: Text(
          'No database tables loaded — click Inspect DB to introspect SQLite / Postgres schemas.',
          style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
        ),
      );
    }
    final int safeIdx = _selectedTableIndex.clamp(0, widget.dbTables.length - 1);
    final Map<String, dynamic> activeTable = widget.dbTables[safeIdx];
    final List<Map<String, dynamic>> columns =
        (activeTable['columns'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);

    return Row(
      key: const Key('mach_db_schema_browser'),
      children: <Widget>[
        // Left table list
        SizedBox(
          width: 210,
          child: Container(
            decoration: BoxDecoration(
              border: Border(right: BorderSide(color: tokens.borderSubtle)),
            ),
            child: ListView.builder(
              itemCount: widget.dbTables.length,
              itemBuilder: (BuildContext context, int idx) {
                final Map<String, dynamic> tb = widget.dbTables[idx];
                final String name = (tb['name'] as String?) ?? 'table';
                final int colCount =
                    (tb['columns'] as List<dynamic>? ?? const <dynamic>[]).length;
                final bool selected = idx == safeIdx;
                return InkWell(
                  key: Key('mach_db_table_$idx'),
                  onTap: () => setState(() => _selectedTableIndex = idx),
                  child: Container(
                    color: selected
                        ? tokens.selectionBg.withValues(alpha: 0.7)
                        : Colors.transparent,
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                    child: Row(
                      children: <Widget>[
                        Icon(
                          Icons.table_chart_outlined,
                          size: 13,
                          color: selected ? tokens.accent : tokens.textSecondary,
                        ),
                        const SizedBox(width: 6),
                        Expanded(
                          child: Text(
                            'TABLE $name',
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontSize: 11.5,
                              fontFamily: kMachCodeFontFamily,
                              fontFamilyFallback: kMachCodeFontFallback,
                            ),
                          ),
                        ),
                        Text(
                          '$colCount',
                          style: TextStyle(
                            color: tokens.textSecondary,
                            fontSize: 10.5,
                          ),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
          ),
        ),
        // Right column schema grid
        Expanded(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(8),
            child: Table(
              border: TableBorder.all(color: tokens.borderSubtle),
              columnWidths: const <int, TableColumnWidth>{
                0: FlexColumnWidth(3),
                1: FlexColumnWidth(2),
                2: FlexColumnWidth(2),
              },
              children: <TableRow>[
                TableRow(
                  decoration: BoxDecoration(color: tokens.panelBg),
                  children: <Widget>[
                    _cell('COLUMN', tokens, bold: true),
                    _cell('TYPE', tokens, bold: true),
                    _cell('ATTRIBUTES', tokens, bold: true),
                  ],
                ),
                for (final Map<String, dynamic> col in columns)
                  TableRow(
                    children: <Widget>[
                      _cell((col['name'] as String?) ?? '', tokens),
                      _cell(
                        (col['type'] as String?) ?? 'TEXT',
                        tokens,
                        color: tokens.syntaxType,
                      ),
                      _cell(
                        (col['primaryKey'] == true)
                            ? 'PRIMARY KEY'
                            : ((col['nullable'] == false) ? 'NOT NULL' : 'NULL'),
                        tokens,
                        color: (col['primaryKey'] == true)
                            ? tokens.syntaxFunction
                            : tokens.textSecondary,
                      ),
                    ],
                  ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _cell(String text, MachTokens tokens, {bool bold = false, Color? color}) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      child: Text(
        text,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
          color: color ?? tokens.textPrimary,
          fontSize: 11,
          fontWeight: bold ? FontWeight.w600 : FontWeight.w400,
          fontFamily: kMachCodeFontFamily,
          fontFamilyFallback: kMachCodeFontFallback,
        ),
      ),
    );
  }
}

/// Visual **Profiler** panel rendering clickable proportional Go pprof flame bars
/// and 120 Hz Dart Frame Timeline jank bars.
class MachProfilerPanel extends StatelessWidget {
  const MachProfilerPanel({
    super.key,
    required this.summary,
    required this.flameFrames,
    required this.timelineFrames,
    required this.onJumpToLocation,
  });

  final String summary;
  final List<Map<String, dynamic>> flameFrames;
  final List<Map<String, dynamic>> timelineFrames;
  final void Function(String path, int line) onJumpToLocation;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Column(
      key: const Key('mach_profiler_visual_panel'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Padding(
          padding: const EdgeInsets.fromLTRB(8, 4, 8, 4),
          child: Text(
            summary,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
        ),
        Expanded(
          child: Row(
            children: <Widget>[
              // Left: Clickable pprof Flamegraph Bars
              Expanded(
                flex: 6,
                child: Container(
                  decoration: BoxDecoration(
                    border: Border(right: BorderSide(color: tokens.borderSubtle)),
                  ),
                  child: flameFrames.isEmpty
                      ? Padding(
                          padding: const EdgeInsets.all(10),
                          child: Text(
                            'Run Go pprof Benchmark from the toolbar to inspect flame bars.',
                            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                          ),
                        )
                      : ListView.builder(
                          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                          itemCount: flameFrames.length,
                          itemBuilder: (BuildContext context, int idx) {
                            final Map<String, dynamic> fr = flameFrames[idx];
                            final String fn = (fr['function'] as String?) ??
                                (fr['name'] as String?) ??
                                '<frame>';
                            final String file = (fr['file'] as String?) ??
                                (fr['path'] as String?) ??
                                '';
                            final int line = (fr['line'] as num?)?.toInt() ?? 1;
                            final double pct = (((fr['pct'] as num?) ??
                                        (fr['totalPct'] as num?))
                                    ?.toDouble() ??
                                0.0)
                                .clamp(1.0, 100.0);
                            final Color barColor = pct >= 40.0
                                ? tokens.errorRed
                                : (pct >= 15.0 ? tokens.syntaxFunction : tokens.accent);
                            return InkWell(
                              key: Key('mach_flame_bar_$idx'),
                              onTap: file.isNotEmpty
                                  ? () => onJumpToLocation(file, line)
                                  : null,
                              child: Padding(
                                padding: const EdgeInsets.symmetric(vertical: 2),
                                child: LayoutBuilder(
                                  builder: (BuildContext _, BoxConstraints bc) {
                                    final double barW = (bc.maxWidth * (pct / 100.0)).clamp(36.0, bc.maxWidth);
                                    return Stack(
                                      alignment: Alignment.centerLeft,
                                      children: <Widget>[
                                        Container(
                                          width: barW,
                                          height: 20,
                                          decoration: BoxDecoration(
                                            color: barColor.withValues(alpha: 0.24),
                                            borderRadius: BorderRadius.circular(3),
                                            border: Border.all(
                                              color: barColor.withValues(alpha: 0.7),
                                            ),
                                          ),
                                        ),
                                        Padding(
                                          padding: const EdgeInsets.symmetric(horizontal: 6),
                                          child: Row(
                                            children: <Widget>[
                                              Expanded(
                                                child: Text(
                                                  fn,
                                                  overflow: TextOverflow.ellipsis,
                                                  style: TextStyle(
                                                    color: tokens.textPrimary,
                                                    fontSize: 11,
                                                    fontFamily: kMachCodeFontFamily,
                                                    fontFamilyFallback: kMachCodeFontFallback,
                                                  ),
                                                ),
                                              ),
                                              Text(
                                                '${pct.toStringAsFixed(1)}%',
                                                style: TextStyle(
                                                  color: barColor,
                                                  fontSize: 10.5,
                                                  fontWeight: FontWeight.w700,
                                                  fontFamily: kMachCodeFontFamily,
                                                  fontFamilyFallback: kMachCodeFontFallback,
                                                ),
                                              ),
                                            ],
                                          ),
                                        ),
                                      ],
                                    );
                                  },
                                ),
                              ),
                            );
                          },
                        ),
                ),
              ),
              // Right: Dart 120 Hz Frame Timeline Jank Bars
              Expanded(
                flex: 4,
                child: timelineFrames.isEmpty
                    ? Padding(
                        padding: const EdgeInsets.all(10),
                        child: Text(
                          'Inspect Dart Frame Timeline to visualize 120 Hz frame budgets.',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                        ),
                      )
                    : ListView.builder(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                        itemCount: timelineFrames.length,
                        itemBuilder: (BuildContext context, int idx) {
                          final Map<String, dynamic> tf = timelineFrames[idx];
                          final num totalMs = (tf['totalMs'] as num?) ?? 0;
                          final bool jank = (tf['jank'] as bool?) ?? (totalMs > 16.6);
                          final Color c = jank
                              ? tokens.errorRed
                              : (totalMs > 8.3 ? tokens.syntaxFunction : tokens.runGreen);
                          return Padding(
                            padding: const EdgeInsets.symmetric(vertical: 2),
                            child: Row(
                              children: <Widget>[
                                SizedBox(
                                  width: 58,
                                  child: Text(
                                    'Frame #${tf['frameNumber'] ?? idx + 1}',
                                    style: TextStyle(
                                      color: tokens.textSecondary,
                                      fontSize: 10.5,
                                    ),
                                  ),
                                ),
                                Expanded(
                                  child: FractionallySizedBox(
                                    alignment: Alignment.centerLeft,
                                    widthFactor: (totalMs.toDouble() / 24.0).clamp(0.08, 1.0),
                                    child: Container(
                                      height: 12,
                                      decoration: BoxDecoration(
                                        color: c.withValues(alpha: 0.75),
                                        borderRadius: BorderRadius.circular(2),
                                      ),
                                    ),
                                  ),
                                ),
                                const SizedBox(width: 6),
                                Text(
                                  '${totalMs.toStringAsFixed(1)} ms${jank ? ' [JANK]' : ''}',
                                  style: TextStyle(
                                    color: c,
                                    fontSize: 10.5,
                                    fontWeight: FontWeight.w600,
                                    fontFamily: kMachCodeFontFamily,
                                    fontFamilyFallback: kMachCodeFontFallback,
                                  ),
                                ),
                              ],
                            ),
                          );
                        },
                      ),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

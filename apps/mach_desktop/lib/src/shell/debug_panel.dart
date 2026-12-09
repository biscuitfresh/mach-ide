import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Interactive IntelliJ-class Debug Tool Window supporting Go (`dlv dap`),
/// Flutter/Dart (`dart-dap`), and Java (`java-dap`) sessions.
///
/// Displays:
/// - Execution toolbar: Continue (F9), Step Over (F8), Step Into (F7),
///   Step Out (Shift+F8), Pause, Restart, Stop (Ctrl+F2), plus Go/Flutter/Java
///   launchers and honest adapter attachment status.
/// - Three synchronized panes: Threads / Goroutines & clickable Call Stack,
///   expandable Variables / Locals tree, and Watches / Expression Evaluator (Alt+F8).
class MachDebugPanel extends StatefulWidget {
  const MachDebugPanel({
    super.key,
    required this.client,
    required this.attached,
    required this.adapter,
    required this.statusLabel,
    required this.installHint,
    required this.goroutines,
    required this.frames,
    required this.locals,
    required this.watches,
    required this.activeThreadId,
    required this.activeFrameId,
    required this.onStartGo,
    required this.onStartFlutter,
    required this.onStartJava,
    required this.onStep,
    required this.onRefresh,
    required this.onSelectThread,
    required this.onSelectFrame,
    required this.onJumpToLocation,
    required this.onWatchesChanged,
    this.evalFocusNode,
  });

  final MachEngineClient client;
  final bool attached;
  final String adapter;
  final String statusLabel;
  final String installHint;
  final List<Map<String, dynamic>> goroutines;
  final List<Map<String, dynamic>> frames;
  final List<Map<String, dynamic>> locals;
  final List<Map<String, dynamic>> watches;
  final int activeThreadId;
  final int activeFrameId;
  final VoidCallback onStartGo;
  final VoidCallback onStartFlutter;
  final VoidCallback onStartJava;
  final ValueChanged<String> onStep;
  final VoidCallback onRefresh;
  final ValueChanged<int> onSelectThread;
  final ValueChanged<int> onSelectFrame;
  final void Function(String path, int line) onJumpToLocation;
  final ValueChanged<List<Map<String, dynamic>>> onWatchesChanged;
  final FocusNode? evalFocusNode;

  @override
  State<MachDebugPanel> createState() => _MachDebugPanelState();
}

class _MachDebugPanelState extends State<MachDebugPanel> {
  final TextEditingController _evalController = TextEditingController();
  final Map<int, List<Map<String, dynamic>>> _expandedVars =
      <int, List<Map<String, dynamic>>>{};
  final Set<int> _loadingVarRefs = <int>{};
  String _evalOutput = '';
  bool _evalIsError = false;
  bool _evaluating = false;

  @override
  void dispose() {
    _evalController.dispose();
    super.dispose();
  }

  Future<void> _toggleVariableExpand(int varRef) async {
    if (varRef <= 0) return;
    if (_expandedVars.containsKey(varRef)) {
      setState(() => _expandedVars.remove(varRef));
      return;
    }
    setState(() => _loadingVarRefs.add(varRef));
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'debug.variables',
        <String, dynamic>{'variablesReference': varRef},
      );
      if (!mounted) return;
      final List<Map<String, dynamic>> children = raw is Map<String, dynamic>
          ? (raw['variables'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false)
          : const <Map<String, dynamic>>[];
      setState(() {
        _loadingVarRefs.remove(varRef);
        _expandedVars[varRef] = children;
      });
    } catch (_) {
      if (mounted) {
        setState(() => _loadingVarRefs.remove(varRef));
      }
    }
  }

  Future<void> _evaluateExpression() async {
    final String expr = _evalController.text.trim();
    if (expr.isEmpty) return;
    setState(() => _evaluating = true);
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'debug.eval',
        <String, dynamic>{
          'expr': expr,
          if (widget.activeFrameId > 0) 'frameId': widget.activeFrameId,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final String err = (raw['error'] as String?) ?? '';
        if (err.isNotEmpty) {
          setState(() {
            _evalIsError = true;
            _evalOutput = '$expr => $err';
            _evaluating = false;
          });
          return;
        }
        final Map<String, dynamic>? result =
            raw['result'] as Map<String, dynamic>?;
        final String val = (result?['value'] as String?) ?? '';
        final String typ = (result?['type'] as String?) ?? '';
        setState(() {
          _evalIsError = false;
          _evalOutput =
              '$expr = $val${typ.isNotEmpty ? ' ($typ)' : ''}';
          _evaluating = false;
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _evalIsError = true;
          _evalOutput = '$expr => $err';
          _evaluating = false;
        });
      }
    }
  }

  Future<void> _addWatch() async {
    final String expr = _evalController.text.trim();
    if (expr.isEmpty) return;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'debug.watches',
        <String, dynamic>{
          'action': 'add',
          'expr': expr,
          if (widget.activeFrameId > 0) 'frameId': widget.activeFrameId,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> watches =
            (raw['watches'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        widget.onWatchesChanged(watches);
        _evalController.clear();
      }
    } catch (_) {}
  }

  Future<void> _removeWatch(String expr) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'debug.watches',
        <String, dynamic>{
          'action': 'remove',
          'expr': expr,
          if (widget.activeFrameId > 0) 'frameId': widget.activeFrameId,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> watches =
            (raw['watches'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        widget.onWatchesChanged(watches);
      }
    } catch (_) {}
  }

  Widget _stepButton({
    required Key key,
    required IconData icon,
    required String tooltip,
    required Color color,
    required bool enabled,
    required VoidCallback onPressed,
  }) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        key: key,
        borderRadius: BorderRadius.circular(4),
        onTap: enabled ? onPressed : null,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 3),
          child: Icon(
            icon,
            size: 16,
            color: enabled ? color : color.withValues(alpha: 0.35),
          ),
        ),
      ),
    );
  }

  Widget _launcherChip({
    required Key key,
    required String label,
    required String tooltip,
    required MachTokens tokens,
    required VoidCallback onPressed,
  }) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        key: key,
        borderRadius: BorderRadius.circular(4),
        onTap: onPressed,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
          decoration: BoxDecoration(
            color: tokens.foldBadgeBg,
            borderRadius: BorderRadius.circular(4),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Icon(Icons.bug_report, size: 12, color: tokens.runGreen),
              const SizedBox(width: 4),
              Text(
                label,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 11,
                  fontWeight: FontWeight.w500,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  List<Widget> _buildVariableRows(
    List<Map<String, dynamic>> vars,
    MachTokens tokens,
    int depth,
  ) {
    final List<Widget> rows = <Widget>[];
    for (final Map<String, dynamic> v in vars) {
      final String name = (v['name'] as String?) ?? '';
      final String value = (v['value'] as String?) ?? '';
      final String type = (v['type'] as String?) ?? '';
      final int ref = (v['variablesReference'] as num?)?.toInt() ?? 0;
      final bool expanded = ref > 0 && _expandedVars.containsKey(ref);
      final bool loading = ref > 0 && _loadingVarRefs.contains(ref);

      rows.add(
        InkWell(
          onTap: ref > 0 ? () => _toggleVariableExpand(ref) : null,
          child: Padding(
            padding: EdgeInsets.only(
              left: 6.0 + depth * 14.0,
              right: 6.0,
              top: 3.0,
              bottom: 3.0,
            ),
            child: Row(
              children: <Widget>[
                if (ref > 0)
                  Icon(
                    loading
                        ? Icons.hourglass_empty
                        : (expanded ? Icons.expand_more : Icons.chevron_right),
                    size: 13,
                    color: tokens.textSecondary,
                  )
                else
                  const SizedBox(width: 13),
                const SizedBox(width: 3),
                Flexible(
                  child: RichText(
                    overflow: TextOverflow.ellipsis,
                    text: TextSpan(
                      style: TextStyle(
                        fontFamily: kMachCodeFontFamily,
                        fontFamilyFallback: kMachCodeFontFallback,
                        fontSize: 11,
                      ),
                      children: <InlineSpan>[
                        TextSpan(
                          text: name,
                          style: TextStyle(
                            color: tokens.syntaxKeyword,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        if (type.isNotEmpty)
                          TextSpan(
                            text: ' ($type)',
                            style: TextStyle(color: tokens.syntaxType),
                          ),
                        TextSpan(
                          text: ' = ',
                          style: TextStyle(color: tokens.textSecondary),
                        ),
                        TextSpan(
                          text: value,
                          style: TextStyle(color: tokens.textPrimary),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      );
      if (expanded && depth < 3) {
        rows.addAll(
          _buildVariableRows(_expandedVars[ref]!, tokens, depth + 1),
        );
      }
    }
    return rows;
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final Color statusColor = widget.attached ? tokens.runGreen : tokens.textSecondary;

    return Column(
      key: const Key('mach_debug_panel'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        // Top Debug Toolbar
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: tokens.headerBg,
            border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
          ),
          child: Row(
            children: <Widget>[
              Expanded(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      _launcherChip(
                        key: const Key('mach_debug_launch_go_btn'),
                        label: 'Go',
                        tooltip: 'Debug Go Target (Delve)',
                        tokens: tokens,
                        onPressed: widget.onStartGo,
                      ),
                      const SizedBox(width: 5),
                      _launcherChip(
                        key: const Key('mach_debug_launch_flutter_btn'),
                        label: 'Flutter',
                        tooltip: 'Debug Flutter / Dart Target',
                        tokens: tokens,
                        onPressed: widget.onStartFlutter,
                      ),
                      const SizedBox(width: 5),
                      _launcherChip(
                        key: const Key('mach_debug_launch_java_btn'),
                        label: 'Java',
                        tooltip: 'Debug Java Target (JDWP/DAP)',
                        tokens: tokens,
                        onPressed: widget.onStartJava,
                      ),
                      const SizedBox(width: 8),
                      Container(width: 1, height: 14, color: tokens.borderSubtle),
                      const SizedBox(width: 6),
                      _stepButton(
                        key: const Key('mach_debug_continue_btn'),
                        icon: Icons.play_arrow,
                        tooltip: 'Continue (F9)',
                        color: tokens.runGreen,
                        enabled: widget.attached,
                        onPressed: () => widget.onStep('continue'),
                      ),
                      _stepButton(
                        key: const Key('mach_debug_pause_btn'),
                        icon: Icons.pause,
                        tooltip: 'Pause',
                        color: tokens.textPrimary,
                        enabled: widget.attached,
                        onPressed: () => widget.onStep('pause'),
                      ),
                      _stepButton(
                        key: const Key('mach_debug_step_over_btn'),
                        icon: Icons.redo,
                        tooltip: 'Step Over (F8)',
                        color: tokens.accent,
                        enabled: widget.attached,
                        onPressed: () => widget.onStep('next'),
                      ),
                      _stepButton(
                        key: const Key('mach_debug_step_into_btn'),
                        icon: Icons.arrow_downward,
                        tooltip: 'Step Into (F7)',
                        color: tokens.accent,
                        enabled: widget.attached,
                        onPressed: () => widget.onStep('stepIn'),
                      ),
                      _stepButton(
                        key: const Key('mach_debug_step_out_btn'),
                        icon: Icons.arrow_upward,
                        tooltip: 'Step Out (Shift+F8)',
                        color: tokens.accent,
                        enabled: widget.attached,
                        onPressed: () => widget.onStep('stepOut'),
                      ),
                      _stepButton(
                        key: const Key('mach_debug_restart_btn'),
                        icon: Icons.replay,
                        tooltip: 'Restart Debugger',
                        color: tokens.textPrimary,
                        enabled: widget.attached,
                        onPressed: () => widget.onStep('restart'),
                      ),
                      _stepButton(
                        key: const Key('mach_debug_stop_btn'),
                        icon: Icons.stop,
                        tooltip: 'Stop Debugger (Ctrl+F2)',
                        color: tokens.errorRed,
                        enabled: widget.attached,
                        onPressed: () => widget.onStep('stop'),
                      ),
                      _stepButton(
                        key: const Key('mach_debug_refresh_btn'),
                        icon: Icons.refresh,
                        tooltip: 'Refresh Frames & Locals',
                        color: tokens.textSecondary,
                        enabled: true,
                        onPressed: widget.onRefresh,
                      ),
                    ],
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Container(
                key: const Key('mach_debug_status_badge'),
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                decoration: BoxDecoration(
                  color: tokens.foldBadgeBg,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(
                    color: widget.attached ? tokens.runGreen : tokens.borderSubtle,
                  ),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    Container(
                      width: 6,
                      height: 6,
                      decoration: BoxDecoration(
                        color: statusColor,
                        shape: BoxShape.circle,
                      ),
                    ),
                    const SizedBox(width: 5),
                    Text(
                      widget.adapter.isNotEmpty
                          ? '${widget.adapter}: ${widget.statusLabel}'
                          : widget.statusLabel,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 10,
                        fontWeight: FontWeight.w500,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
        // Three panes: Threads & Stack | Variables | Watches & Evaluate
        Expanded(
          child: Row(
            children: <Widget>[
              // Pane 1: Threads / Goroutines & Call Stack
              Expanded(
                flex: 4,
                child: Container(
                  decoration: BoxDecoration(
                    border: Border(right: BorderSide(color: tokens.borderSubtle)),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      _paneHeader(
                        'THREADS & CALL STACK (${widget.frames.length})',
                        tokens,
                      ),
                      if (widget.goroutines.isNotEmpty)
                        Container(
                          height: 26,
                          padding: const EdgeInsets.symmetric(horizontal: 6),
                          decoration: BoxDecoration(
                            border: Border(
                              bottom: BorderSide(color: tokens.borderSubtle),
                            ),
                          ),
                          child: ListView.separated(
                            scrollDirection: Axis.horizontal,
                            itemCount: widget.goroutines.length,
                            separatorBuilder: (_, _) => const SizedBox(width: 4),
                            itemBuilder: (BuildContext context, int idx) {
                              final Map<String, dynamic> g = widget.goroutines[idx];
                              final int tid = (g['id'] as num?)?.toInt() ?? 0;
                              final String fn = (g['function'] as String?) ?? 'thread #$tid';
                              final bool selected = tid == widget.activeThreadId;
                              return Center(
                                child: InkWell(
                                  borderRadius: BorderRadius.circular(3),
                                  onTap: () => widget.onSelectThread(tid),
                                  child: Container(
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 6,
                                      vertical: 2,
                                    ),
                                    decoration: BoxDecoration(
                                      color: selected
                                          ? tokens.selectionBg
                                          : tokens.foldBadgeBg,
                                      borderRadius: BorderRadius.circular(3),
                                    ),
                                    child: Text(
                                      '#$tid $fn',
                                      style: TextStyle(
                                        color: tokens.textPrimary,
                                        fontSize: 10,
                                        fontWeight: selected
                                            ? FontWeight.w600
                                            : FontWeight.w400,
                                      ),
                                    ),
                                  ),
                                ),
                              );
                            },
                          ),
                        ),
                      Expanded(
                        child: widget.frames.isEmpty
                            ? _emptyPaneHint(
                                widget.attached
                                    ? 'Running — pause or hit a breakpoint to inspect stack frames.'
                                    : (widget.installHint.isNotEmpty
                                        ? 'attached: false · ${widget.installHint}'
                                        : 'Click Go, Flutter, or Java above to start a debug session.'),
                                tokens,
                              )
                            : ListView.builder(
                                itemCount: widget.frames.length,
                                itemBuilder: (BuildContext context, int idx) {
                                  final Map<String, dynamic> fr = widget.frames[idx];
                                  final int fid = (fr['id'] as num?)?.toInt() ?? 0;
                                  final String name = (fr['name'] as String?) ?? '<frame>';
                                  final String path = (fr['path'] as String?) ?? '';
                                  final int line = (fr['line'] as num?)?.toInt() ?? 0;
                                  final String shortFile = path.isNotEmpty
                                      ? path.split(RegExp(r'[/\\]')).last
                                      : '';
                                  final bool selected = fid == widget.activeFrameId;
                                  return InkWell(
                                    key: Key('mach_debug_frame_$fid'),
                                    onTap: () {
                                      widget.onSelectFrame(fid);
                                      if (path.isNotEmpty && line > 0) {
                                        widget.onJumpToLocation(path, line);
                                      }
                                    },
                                    child: Container(
                                      color: selected
                                          ? tokens.selectionBg.withValues(alpha: 0.6)
                                          : Colors.transparent,
                                      padding: const EdgeInsets.symmetric(
                                        horizontal: 8,
                                        vertical: 4,
                                      ),
                                      child: Row(
                                        children: <Widget>[
                                          Icon(
                                            selected
                                                ? Icons.play_arrow
                                                : Icons.layers_outlined,
                                            size: 12,
                                            color: selected
                                                ? tokens.accent
                                                : tokens.textSecondary,
                                          ),
                                          const SizedBox(width: 5),
                                          Expanded(
                                            child: Text(
                                              name,
                                              overflow: TextOverflow.ellipsis,
                                              style: TextStyle(
                                                color: tokens.textPrimary,
                                                fontSize: 11,
                                                fontFamily: kMachCodeFontFamily,
                                                fontFamilyFallback:
                                                    kMachCodeFontFallback,
                                              ),
                                            ),
                                          ),
                                          if (shortFile.isNotEmpty)
                                            Text(
                                              '$shortFile:$line',
                                              style: TextStyle(
                                                color: tokens.textSecondary,
                                                fontSize: 10,
                                                fontFamily: kMachCodeFontFamily,
                                                fontFamilyFallback:
                                                    kMachCodeFontFallback,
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
              ),
              // Pane 2: Variables / Locals
              Expanded(
                flex: 4,
                child: Container(
                  decoration: BoxDecoration(
                    border: Border(right: BorderSide(color: tokens.borderSubtle)),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      _paneHeader(
                        'VARIABLES (${widget.locals.length})',
                        tokens,
                      ),
                      Expanded(
                        child: widget.locals.isEmpty
                            ? _emptyPaneHint('No local variables in scope.', tokens)
                            : ListView(
                                children: _buildVariableRows(
                                  widget.locals,
                                  tokens,
                                  0,
                                ),
                              ),
                      ),
                    ],
                  ),
                ),
              ),
              // Pane 3: Watches & Expression Evaluator (Alt+F8)
              Expanded(
                flex: 4,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    _paneHeader(
                      'WATCHES & EVALUATE (${widget.watches.length})',
                      tokens,
                    ),
                    Padding(
                      padding: const EdgeInsets.fromLTRB(6, 3, 6, 3),
                      child: Row(
                        children: <Widget>[
                          Expanded(
                            child: SizedBox(
                              height: 22,
                              child: TextField(
                                key: const Key('mach_debug_eval_input'),
                                controller: _evalController,
                                focusNode: widget.evalFocusNode,
                                onSubmitted: (_) => _evaluateExpression(),
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontSize: 11,
                                  fontFamily: kMachCodeFontFamily,
                                  fontFamilyFallback: kMachCodeFontFallback,
                                ),
                                decoration: InputDecoration(
                                  isDense: true,
                                  hintText: 'Evaluate expression or add watch…',
                                  hintStyle: TextStyle(
                                    color: tokens.textSecondary,
                                    fontSize: 11,
                                  ),
                                  contentPadding: const EdgeInsets.symmetric(
                                    horizontal: 6,
                                    vertical: 4,
                                  ),
                                  filled: true,
                                  fillColor: tokens.canvasBg,
                                  border: OutlineInputBorder(
                                    borderRadius: BorderRadius.circular(4),
                                    borderSide:
                                        BorderSide(color: tokens.borderSubtle),
                                  ),
                                  enabledBorder: OutlineInputBorder(
                                    borderRadius: BorderRadius.circular(4),
                                    borderSide:
                                        BorderSide(color: tokens.borderSubtle),
                                  ),
                                ),
                              ),
                            ),
                          ),
                          const SizedBox(width: 4),
                          Tooltip(
                            message: 'Evaluate (Enter)',
                            child: InkWell(
                              key: const Key('mach_debug_eval_run_btn'),
                              borderRadius: BorderRadius.circular(4),
                              onTap: _evaluating ? null : _evaluateExpression,
                              child: Container(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 6,
                                  vertical: 4,
                                ),
                                decoration: BoxDecoration(
                                  color: tokens.foldBadgeBg,
                                  borderRadius: BorderRadius.circular(4),
                                  border: Border.all(color: tokens.borderSubtle),
                                ),
                                child: Text(
                                  'Eval',
                                  style: TextStyle(
                                    color: tokens.accent,
                                    fontSize: 10,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                              ),
                            ),
                          ),
                          const SizedBox(width: 4),
                          Tooltip(
                            message: 'Add Watch Expression',
                            child: InkWell(
                              key: const Key('mach_debug_add_watch_btn'),
                              borderRadius: BorderRadius.circular(4),
                              onTap: _addWatch,
                              child: Container(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 5,
                                  vertical: 4,
                                ),
                                decoration: BoxDecoration(
                                  color: tokens.foldBadgeBg,
                                  borderRadius: BorderRadius.circular(4),
                                  border: Border.all(color: tokens.borderSubtle),
                                ),
                                child: Icon(
                                  Icons.add,
                                  size: 13,
                                  color: tokens.textPrimary,
                                ),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (_evalOutput.isNotEmpty)
                      Container(
                        key: const Key('mach_debug_eval_output'),
                        margin: const EdgeInsets.fromLTRB(6, 0, 6, 2),
                        padding: const EdgeInsets.symmetric(
                          horizontal: 6,
                          vertical: 2,
                        ),
                        decoration: BoxDecoration(
                          color: tokens.canvasBg,
                          borderRadius: BorderRadius.circular(4),
                          border: Border.all(
                            color: _evalIsError
                                ? tokens.errorRed
                                : tokens.borderSubtle,
                          ),
                        ),
                        child: Text(
                          _evalOutput,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: _evalIsError
                                ? tokens.errorRed
                                : tokens.runGreen,
                            fontSize: 10.5,
                            fontFamily: kMachCodeFontFamily,
                            fontFamilyFallback: kMachCodeFontFallback,
                          ),
                        ),
                      ),
                    Expanded(
                      child: widget.watches.isEmpty
                          ? _emptyPaneHint(
                              'Add expressions above to watch across steps.',
                              tokens,
                            )
                          : ListView.builder(
                              itemCount: widget.watches.length,
                              itemBuilder: (BuildContext context, int idx) {
                                final Map<String, dynamic> w = widget.watches[idx];
                                final String expr = (w['expr'] as String?) ?? '';
                                final String val = (w['value'] as String?) ?? '';
                                final String err = (w['error'] as String?) ?? '';
                                return Padding(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 8,
                                    vertical: 2,
                                  ),
                                  child: Row(
                                    children: <Widget>[
                                      Expanded(
                                        child: Text(
                                          err.isNotEmpty
                                              ? '$expr => $err'
                                              : '$expr = $val',
                                          overflow: TextOverflow.ellipsis,
                                          style: TextStyle(
                                            color: err.isNotEmpty
                                                ? tokens.errorRed
                                                : tokens.textPrimary,
                                            fontSize: 11,
                                            fontFamily: kMachCodeFontFamily,
                                            fontFamilyFallback:
                                                kMachCodeFontFallback,
                                          ),
                                        ),
                                      ),
                                      InkWell(
                                        key: Key('mach_debug_remove_watch_$idx'),
                                        onTap: () => _removeWatch(expr),
                                        child: Icon(
                                          Icons.close,
                                          size: 13,
                                          color: tokens.textSecondary,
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
          ),
        ),
      ],
    );
  }

  Widget _paneHeader(String title, MachTokens tokens) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
      ),
      child: Text(
        title,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
          color: tokens.textSecondary,
          fontSize: 10,
          fontWeight: FontWeight.w600,
          letterSpacing: 0.4,
        ),
      ),
    );
  }

  Widget _emptyPaneHint(String text, MachTokens tokens) {
    return Padding(
      padding: const EdgeInsets.all(10),
      child: Text(
        text,
        style: TextStyle(
          color: tokens.textSecondary,
          fontSize: 11,
        ),
      ),
    );
  }
}

import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'code_canvas.dart';

/// Interactive 120 Hz editor surface wrapping [CodeCanvas] with:
/// - Hardware keyboard navigation & IDE power-editing (`Ctrl+Backspace`,
///   `Ctrl+Delete`, `Ctrl+Left/Right`, `Ctrl+A/C/X/V`, `Ctrl+D`, `Ctrl+Y`,
///   `Ctrl+/`, `Alt+Shift+Up/Down`, `PageUp/PageDown`, smart `Enter`) with
///   zero focus traps (`Tab`/`Shift+Tab` traverse normally; `Esc` unfocuses)
/// - Desktop IME `TextInputClient` preedit + commit (`TextInput.attach`)
/// - Pointer click, double-click word select, triple-click line select,
///   `Alt+Click` multi-cursor, `Alt+Shift+Drag` rectangular selection,
///   gutter breakpoint/run/fold clicks
/// - Smooth mouse-wheel + trackpad scrolling + draggable vertical scrollbar +
///   auto-scroll to keep the active caret in view.
///
/// Architectural invariant (`AGENTS.md` #7 & #8): NEVER uses `TextField`; all
/// buffer state mutations dispatch registered Engine `CommandId`s.
class InteractiveCodeEditor extends StatefulWidget {
  const InteractiveCodeEditor({
    super.key,
    required this.client,
    required this.snapshot,
    required this.onSnapshotUpdated,
    this.onStatusMessage,
    this.onRunGutterTarget,
    this.onContextActions,
    this.onZoomDelta,
    this.onZoomReset,
    this.onTriggerCompletion,
    this.onAutoCompletionRefresh,
    this.onTriggerHover,
    this.onTriggerSignatureHelp,
    this.onDismissSignatureHelp,
    this.onEditBreakpointCondition,
    this.onBufferEdited,
    this.onRenameSymbol,
    this.onGoToLine,
    this.onFileStructure,
    this.onContextMenu,
    this.onCtrlClickSymbol,
    this.onClickGitGutter,
    this.onNavigateBack,
    this.onNavigateForward,
    this.completionOpen = false,
    this.onCompletionMove,
    this.onCompletionAccept,
    this.onDismissOverlays,
    this.keymapPreset = 'intellij',
    this.fontSize = 14.0,
    this.fontLigatures = false,
    this.tabSize = 4,
    this.gitLineChanges = const <int, String>{},
    this.diagnosticGraceDuration = const Duration(milliseconds: 650),
  });

  final MachEngineClient client;
  final EditorDisplaySnapshotDto snapshot;
  final ValueChanged<EditorDisplaySnapshotDto> onSnapshotUpdated;
  final ValueChanged<String>? onStatusMessage;
  final void Function(String iconKind, String targetName)? onRunGutterTarget;
  final VoidCallback? onContextActions;
  final ValueChanged<double>? onZoomDelta;
  final VoidCallback? onZoomReset;
  final ValueChanged<Offset>? onTriggerCompletion;
  final ValueChanged<Offset>? onAutoCompletionRefresh;
  final ValueChanged<Offset>? onTriggerHover;
  final ValueChanged<Offset>? onTriggerSignatureHelp;
  final VoidCallback? onDismissSignatureHelp;
  final void Function(int line, String existingCondition)? onEditBreakpointCondition;
  final VoidCallback? onBufferEdited;
  final VoidCallback? onRenameSymbol;
  final VoidCallback? onGoToLine;
  final VoidCallback? onFileStructure;
  final ValueChanged<Offset>? onContextMenu;
  final void Function(int logicalLine, int col)? onCtrlClickSymbol;
  final void Function(int lineNumber, Offset localAnchor)? onClickGitGutter;
  final VoidCallback? onNavigateBack;
  final VoidCallback? onNavigateForward;
  final bool completionOpen;
  final ValueChanged<int>? onCompletionMove;
  final VoidCallback? onCompletionAccept;
  final VoidCallback? onDismissOverlays;
  final String keymapPreset;
  final double fontSize;
  final bool fontLigatures;
  final int tabSize;
  final Map<int, String> gitLineChanges;
  final Duration diagnosticGraceDuration;

  @override
  State<InteractiveCodeEditor> createState() => _InteractiveCodeEditorState();
}

class _InteractiveCodeEditorState extends State<InteractiveCodeEditor>
    with TextInputClient {
  final GlobalKey _canvasKey = GlobalKey();
  late final FocusNode _focusNode;

  TextInputConnection? _imeConnection;
  TextEditingValue _imeValue = TextEditingValue.empty;
  String _composingText = '';
  int _viewportStartLine = 0;

  // Scroll coalescing & fractional trackpad/smooth-wheel accumulator.
  double _scrollAccumPx = 0.0;
  bool _snapshotInFlight = false;
  int? _pendingStartLine;
  EditorDisplaySnapshotDto? _cachedBufferSnapshot;
  EditorDisplaySnapshotDto? _lastPublishedSnapshot;
  int _navigationGeneration = 0;

  // Multi-click (double-click word, triple-click line) tracking.
  DateTime _lastTapTime = DateTime.fromMillisecondsSinceEpoch(0);
  Offset _lastTapPos = Offset.zero;
  int _tapStreak = 0;

  CanvasHitPosition? _dragAnchor;
  bool _dragRectangular = false;
  bool _trackpadPanZoomActive = false;
  double _trackpadZoomAccumPx = 0.0;
  GutterHoverHit? _hoveredGutter;
  CtrlHoverSymbol? _ctrlHoveredSymbol;
  bool _gutterPressed = false;
  MouseCursor _cursor = SystemMouseCursors.text;
  Timer? _diagnosticGraceTimer;
  int? _suppressedDiagnosticLine;
  bool _editRefreshInProgress = false;

  void _markTypingActivity({int? explicitLine}) {
    final int targetLine = explicitLine ?? (widget.snapshot.activeLine + 1);
    _diagnosticGraceTimer?.cancel();
    if (_suppressedDiagnosticLine != targetLine) {
      if (mounted) {
        setState(() => _suppressedDiagnosticLine = targetLine);
      } else {
        _suppressedDiagnosticLine = targetLine;
      }
    }
    _diagnosticGraceTimer = Timer(widget.diagnosticGraceDuration, () {
      if (!mounted) return;
      if (_suppressedDiagnosticLine != null) {
        setState(() => _suppressedDiagnosticLine = null);
      }
      // Pull debounced fallback diagnostics & refreshed background gutter targets once typing pauses.
      unawaited(_refreshSnapshot(ensureCaretVisible: false));
    });
  }

  void _clearDiagnosticGrace() {
    _diagnosticGraceTimer?.cancel();
    _diagnosticGraceTimer = null;
    if (_suppressedDiagnosticLine != null) {
      if (mounted) {
        setState(() => _suppressedDiagnosticLine = null);
      } else {
        _suppressedDiagnosticLine = null;
      }
    }
  }

  @override
  void initState() {
    super.initState();
    _viewportStartLine = widget.snapshot.startLine;
    _cachedBufferSnapshot = widget.snapshot;
    _focusNode = FocusNode(debugLabel: 'MachCodeEditorFocus')
      ..addListener(_handleFocusChange);
  }

  @override
  void didUpdateWidget(covariant InteractiveCodeEditor oldWidget) {
    super.didUpdateWidget(oldWidget);
    final previous = oldWidget.snapshot;
    final next = widget.snapshot;
    // The shell also supplies snapshots directly (Problems, Find, navigation
    // history). A jump can change the viewport without changing the document
    // or its revision. Keep the larger prefetch buffer only for our own slices.
    if (!identical(next, previous) && !identical(next, _lastPublishedSnapshot)) {
      _lastPublishedSnapshot = null;
      _cachedBufferSnapshot = next;
      // A background refresh at the same position shouldn't cancel an edit.
      if (next.docId != previous.docId ||
          next.startLine != previous.startLine ||
          next.activeLine != previous.activeLine ||
          next.selections.firstOrNull?.headOffset != previous.selections.firstOrNull?.headOffset) {
        _viewportStartLine = next.startLine;
        _scrollAccumPx = 0.0;
        _pendingStartLine = null;
        _snapshotInFlight = false;
        _navigationGeneration++;
        _tapStreak = 0;
      }
    }
    if (previous.docId != next.docId ||
        (!_editRefreshInProgress &&
            _suppressedDiagnosticLine != null &&
            next.activeLine + 1 != _suppressedDiagnosticLine)) {
      _clearDiagnosticGrace();
    }
  }

  void _publishSnapshot(EditorDisplaySnapshotDto next, {EditorDisplaySnapshotDto? buffer}) {
    _viewportStartLine = next.startLine;
    _cachedBufferSnapshot = buffer ?? next;
    _lastPublishedSnapshot = next;
    widget.onSnapshotUpdated(next);
  }

  @override
  void dispose() {
    _diagnosticGraceTimer?.cancel();
    _diagnosticGraceTimer = null;
    _detachIme();
    _focusNode.removeListener(_handleFocusChange);
    _focusNode.dispose();
    super.dispose();
  }

  void _handleFocusChange() {
    if (_focusNode.hasFocus) {
      _attachIme();
    } else {
      _detachIme();
    }
    if (mounted) {
      setState(() {});
    }
  }

  void _attachIme() {
    if (_imeConnection != null && _imeConnection!.attached) return;
    _imeValue = TextEditingValue.empty;
    _imeConnection = TextInput.attach(
      this,
      const TextInputConfiguration(
        inputType: TextInputType.multiline,
        inputAction: TextInputAction.newline,
        autocorrect: false,
        enableSuggestions: false,
      ),
    )
      ..setEditingState(_imeValue)
      ..show();
  }

  void _detachIme() {
    if (_imeConnection != null && _imeConnection!.attached) {
      _imeConnection!.close();
    }
    _imeConnection = null;
    if (_composingText.isNotEmpty) {
      _composingText = '';
    }
  }

  CodeCanvasRenderBox? get _renderBox {
    final RenderObject? ro = _canvasKey.currentContext?.findRenderObject();
    return ro is CodeCanvasRenderBox ? ro : null;
  }

  int get _visibleLines => _renderBox?.visibleLineCount ?? 40;

  int get _maxStartLine {
    final int total = widget.snapshot.totalLines;
    if (total <= 1) return 0;
    // Navigation can position the last few lines above the usual scroll
    // limit. A selection on that screen must not move the viewport upward.
    final int scrollLimit = total - math.max<int>(1, _visibleLines ~/ 2);
    return math.max(widget.snapshot.startLine.clamp(0, total - 1), scrollLimit);
  }

  int _typingRequestLines() => (_visibleLines + 12).clamp(40, 200);

  int _scrollRequestLines() => math.max(100, _visibleLines + 48).clamp(80, 500);

  /// Slices [buf] locally when [targetStart] and the visible viewport are
  /// completely covered by consecutive (unfolded) lines already in [buf].
  /// Returns `null` when a daemon RPC is needed.
  EditorDisplaySnapshotDto? _trySliceBufferedSnapshot(
    EditorDisplaySnapshotDto buf,
    int targetStart,
  ) {
    if (buf.docId != widget.snapshot.docId || buf.lines.isEmpty) return null;
    final int offset = targetStart - buf.startLine;
    if (offset < 0 || offset >= buf.lines.length) return null;
    final int needed = math.min(_visibleLines, math.max(1, buf.totalLines - targetStart));
    if (offset + needed > buf.lines.length) return null;
    // Only slice locally when lines in the window are strictly contiguous
    // logical lines (no collapsed fold skips).
    final int firstLineNum = buf.lines[offset].lineNumber;
    if (firstLineNum != targetStart + 1) return null;
    for (int i = 1; i < needed; i++) {
      if (buf.lines[offset + i].lineNumber != firstLineNum + i) {
        return null;
      }
    }
    return EditorDisplaySnapshotDto(
      docId: buf.docId,
      path: buf.path,
      language: buf.language,
      revision: buf.revision,
      dirty: buf.dirty,
      totalLines: buf.totalLines,
      startLine: targetStart,
      activeLine: buf.activeLine,
      softWrapColumn: buf.softWrapColumn,
      selections: buf.selections,
      lines: buf.lines.sublist(offset),
    );
  }

  void _scrollToLine(int target) {
    final int clamped = target.clamp(0, _maxStartLine);
    if (clamped == _viewportStartLine) return;
    _viewportStartLine = clamped;

    final EditorDisplaySnapshotDto? buf = _cachedBufferSnapshot;
    if (buf != null) {
      final EditorDisplaySnapshotDto? sliced = _trySliceBufferedSnapshot(buf, clamped);
      if (sliced != null) {
        _publishSnapshot(sliced, buffer: buf);
        // Seamlessly prefetch a fresh buffered window only when nearing either edge.
        const int prefetchMargin = 16;
        final int bufEnd = buf.startLine + buf.lines.length;
        final bool nearTop = clamped - buf.startLine < prefetchMargin && buf.startLine > 0;
        final bool nearBottom =
            bufEnd - (clamped + _visibleLines) < prefetchMargin && bufEnd < buf.totalLines;
        if (nearTop || nearBottom) {
          final int fetchStart = math.max(0, clamped - 24);
          unawaited(_refreshSnapshot(startLine: fetchStart, displayStartLine: clamped));
        }
        return;
      }
    }
    final int fetchStart = math.max(0, clamped - 16);
    unawaited(_refreshSnapshot(startLine: fetchStart, displayStartLine: clamped));
  }

  Future<void> _refreshSnapshot({
    int? startLine,
    int? displayStartLine,
    bool ensureCaretVisible = false,
    int? maxLinesOverride,
  }) async {
    final int clamped = (startLine ?? _viewportStartLine).clamp(0, _maxStartLine);
    final int targetDisplay = (displayStartLine ?? clamped).clamp(0, _maxStartLine);
    _viewportStartLine = targetDisplay;

    if (_snapshotInFlight) {
      _pendingStartLine = targetDisplay;
      return;
    }
    _snapshotInFlight = true;
    final generation = _navigationGeneration;
    try {
      final int requestLines = maxLinesOverride ?? _scrollRequestLines();
      final dynamic raw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'startLine': clamped,
          'maxLines': requestLines,
        },
      );
      if (!mounted || generation != _navigationGeneration || targetDisplay != _viewportStartLine) return;
      if (raw is Map<String, dynamic>) {
        final EditorDisplaySnapshotDto next = EditorDisplaySnapshotDto.fromJson(raw);
        if (ensureCaretVisible) {
          final int vis = _visibleLines;
          final int active = next.activeLine;
          int? adjusted;
          if (active < _viewportStartLine) {
            adjusted = math.max(0, active - 2);
          } else if (active >= _viewportStartLine + math.max(1, vis - 2)) {
            adjusted = math.max(0, active - vis + 4);
          }
          if (adjusted != null && adjusted != _viewportStartLine) {
            _viewportStartLine = adjusted.clamp(0, math.max(0, next.totalLines - 1));
            _snapshotInFlight = false;
            await _refreshSnapshot(startLine: _viewportStartLine);
            return;
          }
        }
        if (targetDisplay != next.startLine) {
          final EditorDisplaySnapshotDto? sliced = _trySliceBufferedSnapshot(next, targetDisplay);
          _publishSnapshot(sliced ?? next, buffer: next);
        } else {
          _publishSnapshot(next);
        }
      }
    } catch (err) {
      if (mounted && generation == _navigationGeneration) {
        widget.onStatusMessage?.call('editor.displaySnapshot failed: $err');
      }
    } finally {
      // An older read must not clear a new viewport's in-flight request.
      if (mounted && generation == _navigationGeneration) {
        _snapshotInFlight = false;
        final pending = _pendingStartLine;
        _pendingStartLine = null;
        if (pending != null && pending != targetDisplay && pending == _viewportStartLine) {
          unawaited(_refreshSnapshot(startLine: math.max(0, pending - 16), displayStartLine: pending));
        }
      }
    }
  }

  static const Set<String> _mutatingEditCommands = <String>{
    'editor.typeText',
    'editor.backspace',
    'editor.deleteForward',
    'editor.deleteWordBackward',
    'editor.deleteWordForward',
    'editor.newlineIndent',
    'editor.indent',
    'editor.toggleComment',
    'editor.duplicateLine',
    'editor.deleteLine',
    'editor.moveLine',
    'editor.format',
    'edit.undo',
    'edit.redo',
  };

  Future<void> _dispatchAndRefresh(
    String commandId,
    Map<String, dynamic> params, {
    bool ensureCaretVisible = true,
  }) async {
    final bool isTypingEdit = _mutatingEditCommands.contains(commandId) &&
        commandId != 'editor.format';
    if (isTypingEdit) {
      _editRefreshInProgress = true;
      _markTypingActivity();
    }
    try {
      final int reqLines = isTypingEdit ? _typingRequestLines() : _scrollRequestLines();
      final generation = _navigationGeneration;
      final dynamic combined = await widget.client.dispatchCommand(
        'editor.applyAndSnapshot',
        <String, dynamic>{
          'command': commandId,
          'params': params,
          'docId': widget.snapshot.docId,
          'startLine': _viewportStartLine.clamp(0, _maxStartLine),
          'maxLines': reqLines,
          'visibleLines': _visibleLines,
          'ensureCaretVisible': ensureCaretVisible,
          'allowStaleGutter': isTypingEdit,
        },
      );
      if (!mounted || generation != _navigationGeneration) return;
      if (combined is Map<String, dynamic> && combined['snapshot'] is Map<String, dynamic>) {
        final EditorDisplaySnapshotDto next =
            EditorDisplaySnapshotDto.fromJson(combined['snapshot'] as Map<String, dynamic>);
        _publishSnapshot(next);
      } else {
        await _refreshSnapshot(ensureCaretVisible: ensureCaretVisible);
      }
      if (commandId == 'editor.newlineIndent') {
        // Move grace window to the newly created line so any error on the completed line appears.
        _markTypingActivity(explicitLine: widget.snapshot.activeLine + 1);
      }
      if (_mutatingEditCommands.contains(commandId)) {
        widget.onBufferEdited?.call();
      }
    } catch (err) {
      widget.onStatusMessage?.call('$commandId failed: $err');
    } finally {
      if (isTypingEdit) {
        _editRefreshInProgress = false;
      }
    }
  }

  Future<void> _saveActiveDocument() async {
    _clearDiagnosticGrace();
    try {
      final generation = _navigationGeneration;
      final dynamic combined = await widget.client.dispatchCommand(
        'editor.applyAndSnapshot',
        <String, dynamic>{
          'command': 'doc.save',
          'params': <String, dynamic>{'docId': widget.snapshot.docId},
          'docId': widget.snapshot.docId,
          'startLine': _viewportStartLine.clamp(0, _maxStartLine),
          'maxLines': _scrollRequestLines(),
          'visibleLines': _visibleLines,
          'ensureCaretVisible': false,
          'allowStaleGutter': false,
        },
      );
      final dynamic res = combined is Map<String, dynamic> ? combined['result'] : null;
      if (!mounted || generation != _navigationGeneration) return;
      if (combined is Map<String, dynamic> && combined['snapshot'] is Map<String, dynamic>) {
        final EditorDisplaySnapshotDto next =
            EditorDisplaySnapshotDto.fromJson(combined['snapshot'] as Map<String, dynamic>);
        _publishSnapshot(next);
      } else {
        await _refreshSnapshot(ensureCaretVisible: false);
      }
      final bool formatted = res is Map<String, dynamic> && res['formatted'] == true;
      widget.onStatusMessage?.call(
        formatted ? 'Formatted & saved ${widget.snapshot.path}' : 'Saved ${widget.snapshot.path}',
      );
    } catch (err) {
      widget.onStatusMessage?.call('doc.save failed: $err');
    }
  }

  Future<void> _formatActiveDocument() async {
    _clearDiagnosticGrace();
    try {
      final generation = _navigationGeneration;
      final dynamic combined = await widget.client.dispatchCommand(
        'editor.applyAndSnapshot',
        <String, dynamic>{
          'command': 'editor.format',
          'params': <String, dynamic>{'docId': widget.snapshot.docId},
          'docId': widget.snapshot.docId,
          'startLine': _viewportStartLine.clamp(0, _maxStartLine),
          'maxLines': _scrollRequestLines(),
          'visibleLines': _visibleLines,
          'ensureCaretVisible': false,
          'allowStaleGutter': false,
        },
      );
      final dynamic res = combined is Map<String, dynamic> ? combined['result'] : null;
      if (!mounted || generation != _navigationGeneration) return;
      if (combined is Map<String, dynamic> && combined['snapshot'] is Map<String, dynamic>) {
        final EditorDisplaySnapshotDto next =
            EditorDisplaySnapshotDto.fromJson(combined['snapshot'] as Map<String, dynamic>);
        _publishSnapshot(next);
      } else {
        await _refreshSnapshot(ensureCaretVisible: false);
      }
      final bool changed = res is Map<String, dynamic> && res['changed'] == true;
      widget.onStatusMessage?.call(
        changed ? 'Formatted ${widget.snapshot.path}' : '${widget.snapshot.path} already formatted',
      );
    } catch (err) {
      widget.onStatusMessage?.call('Format failed: $err');
    }
  }

  (String, String)? _charsAroundPrimaryCaret() {
    if (widget.snapshot.selections.length != 1) return null;
    final SelectionViewDto sel = widget.snapshot.selections.first;
    if (!sel.isCollapsed) return null;
    for (final DisplayLineDto row in widget.snapshot.lines) {
      final int rowStart = row.byteOffsetStart;
      final int rel = sel.headOffset - rowStart;
      if (rel >= 0 && rel <= row.text.length && sel.headLine == row.lineNumber - 1) {
        final String prev = rel > 0 ? row.text[rel - 1] : '';
        final String next = rel < row.text.length ? row.text[rel] : '';
        return (prev, next);
      }
    }
    return null;
  }

  static bool _isIdentChar(String ch) {
    if (ch.length != 1) return false;
    final int c = ch.codeUnitAt(0);
    return (c >= 0x30 && c <= 0x39) ||
        (c >= 0x41 && c <= 0x5A) ||
        (c >= 0x61 && c <= 0x7A) ||
        c == 0x5F;
  }

  Future<void> _handleTypedCharacter(String ch) async {
    const Map<String, String> openToClose = <String, String>{
      '(': ')',
      '{': '}',
      '[': ']',
      '"': '"',
      "'": "'",
      '`': '`',
    };
    const Set<String> closeBrackets = <String>{')', '}', ']'};
    const Set<String> quoteChars = <String>{'"', "'", '`'};

    // 1. Surround non-empty selection when typing an opening bracket or quote!
    if (widget.snapshot.selections.length == 1 &&
        !widget.snapshot.selections.first.isCollapsed &&
        openToClose.containsKey(ch)) {
      final String closer = openToClose[ch]!;
      final SelectionViewDto origSel = widget.snapshot.selections.first;
      try {
        final dynamic selRes = await widget.client.dispatchCommand(
          'editor.getSelectedText',
          <String, dynamic>{'docId': widget.snapshot.docId},
        );
        final String selected = selRes is Map<String, dynamic> ? ((selRes['text'] as String?) ?? '') : '';
        final bool lineFallback =
            selRes is Map<String, dynamic> && (selRes['usedLineFallback'] as bool? ?? false);
        if (selected.isNotEmpty && !lineFallback) {
          _markTypingActivity();
          await widget.client.dispatchCommand(
            'editor.typeText',
            <String, dynamic>{'docId': widget.snapshot.docId, 'text': '$ch$selected$closer'},
          );
          final int innerStart = origSel.lo + ch.length;
          final int innerEnd = innerStart + selected.length;
          await widget.client.dispatchCommand(
            'editor.setSelections',
            <String, dynamic>{
              'docId': widget.snapshot.docId,
              'selections': <Map<String, int>>[
                <String, int>{'anchorOffset': innerStart, 'headOffset': innerEnd},
              ],
            },
          );
          await _refreshSnapshot(ensureCaretVisible: true);
          widget.onBufferEdited?.call();
          return;
        }
      } catch (_) {}
    }

    // 2. Auto-close & skip-over on single collapsed caret.
    final (String, String)? around = _charsAroundPrimaryCaret();
    if (around != null) {
      final String prevChar = around.$1;
      final String nextChar = around.$2;

      // Skip over an immediately adjacent closing bracket or matching quote.
      if ((closeBrackets.contains(ch) || (quoteChars.contains(ch) && prevChar != '\\')) &&
          nextChar == ch) {
        await _dispatchAndRefresh(
          'editor.moveCursor',
          <String, dynamic>{
            'docId': widget.snapshot.docId,
            'direction': 'right',
            'extend': false,
          },
        );
        if (widget.completionOpen) {
          widget.onDismissOverlays?.call();
        }
        return;
      }

      // Auto-close `(`, `{`, `[`, `"`, `'`, `` ` `` when followed by EOL, whitespace, or delimiter.
      final String? closer = openToClose[ch];
      final bool isQuote = quoteChars.contains(ch);
      final bool quotePrevOk = !isQuote ||
          (prevChar.isEmpty ||
              (!_isIdentChar(prevChar) && prevChar != '\\' && prevChar != ch));
      if (closer != null &&
          quotePrevOk &&
          (nextChar.isEmpty ||
              nextChar == ' ' ||
              nextChar == '\t' ||
              nextChar == ')' ||
              nextChar == '}' ||
              nextChar == ']' ||
              nextChar == ',' ||
              nextChar == ';')) {
        if (widget.completionOpen) {
          widget.onDismissOverlays?.call();
        }
        try {
          _markTypingActivity();
          await widget.client.dispatchCommand(
            'editor.typeText',
            <String, dynamic>{'docId': widget.snapshot.docId, 'text': '$ch$closer'},
          );
          await widget.client.dispatchCommand(
            'editor.moveCursor',
            <String, dynamic>{
              'docId': widget.snapshot.docId,
              'direction': 'left',
              'extend': false,
            },
          );
          await _refreshSnapshot(ensureCaretVisible: true);
          widget.onBufferEdited?.call();
          if (ch == '(' && mounted) {
            widget.onTriggerSignatureHelp?.call(
              _renderBox?.caretLocalOffset() ?? const Offset(96, 32),
            );
          }
        } catch (err) {
          widget.onStatusMessage?.call('editor.typeText failed: $err');
        }
        return;
      }
    }

    await _dispatchAndRefresh(
      'editor.typeText',
      <String, dynamic>{'docId': widget.snapshot.docId, 'text': ch},
    );

    if (!mounted) return;
    if (ch == '(' || ch == ',') {
      widget.onTriggerSignatureHelp?.call(
        _renderBox?.caretLocalOffset() ?? const Offset(96, 32),
      );
    } else if (ch == ')') {
      widget.onDismissSignatureHelp?.call();
    }
    if (ch == '.') {
      widget.onAutoCompletionRefresh?.call(
        _renderBox?.caretLocalOffset() ?? const Offset(96, 32),
      );
    } else if (widget.completionOpen) {
      if (_isIdentChar(ch)) {
        widget.onAutoCompletionRefresh?.call(
          _renderBox?.caretLocalOffset() ?? const Offset(96, 32),
        );
      } else {
        widget.onDismissOverlays?.call();
      }
    }
  }

  Future<void> _handleSmartBackspace({required bool ctrl}) async {
    if (!ctrl) {
      final (String, String)? around = _charsAroundPrimaryCaret();
      if (around != null) {
        const Map<String, String> emptyPairs = <String, String>{
          '(': ')',
          '{': '}',
          '[': ']',
          '"': '"',
          "'": "'",
          '`': '`',
        };
        if (emptyPairs[around.$1] == around.$2 && around.$2.isNotEmpty) {
          try {
            _markTypingActivity();
            await widget.client.dispatchCommand(
              'editor.deleteForward',
              <String, dynamic>{'docId': widget.snapshot.docId},
            );
            await widget.client.dispatchCommand(
              'editor.backspace',
              <String, dynamic>{'docId': widget.snapshot.docId},
            );
            await _refreshSnapshot(ensureCaretVisible: true);
            widget.onBufferEdited?.call();
            return;
          } catch (_) {}
        }
      }
    }
    await _dispatchAndRefresh(
      ctrl ? 'editor.deleteWordBackward' : 'editor.backspace',
      <String, dynamic>{'docId': widget.snapshot.docId},
    );
    if (mounted && widget.completionOpen) {
      widget.onAutoCompletionRefresh?.call(
        _renderBox?.caretLocalOffset() ?? const Offset(96, 32),
      );
    }
  }

  Future<void> _copySelection({required bool cut}) async {
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'editor.getSelectedText',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      if (res is Map<String, dynamic>) {
        final String txt = (res['text'] as String?) ?? '';
        final bool lineFallback = (res['usedLineFallback'] as bool?) ?? false;
        if (txt.isNotEmpty) {
          await Clipboard.setData(ClipboardData(text: txt));
        }
        if (cut) {
          if (lineFallback) {
            await _dispatchAndRefresh(
              'editor.deleteLine',
              <String, dynamic>{'docId': widget.snapshot.docId},
            );
          } else {
            await _dispatchAndRefresh(
              'editor.backspace',
              <String, dynamic>{'docId': widget.snapshot.docId},
            );
          }
        }
      }
    } catch (err) {
      widget.onStatusMessage?.call('${cut ? 'Cut' : 'Copy'} failed: $err');
    }
  }

  Future<void> _pasteClipboard() async {
    try {
      final ClipboardData? data = await Clipboard.getData(Clipboard.kTextPlain);
      final String? txt = data?.text;
      if (txt != null && txt.isNotEmpty) {
        await _dispatchAndRefresh(
          'editor.typeText',
          <String, dynamic>{'docId': widget.snapshot.docId, 'text': txt},
        );
      }
    } catch (err) {
      widget.onStatusMessage?.call('Paste failed: $err');
    }
  }

  // ---- TextInputClient (Desktop IME support) ----

  @override
  TextEditingValue? get currentTextEditingValue => _imeValue;

  @override
  AutofillScope? get currentAutofillScope => null;

  @override
  void updateEditingValue(TextEditingValue value) {
    _imeValue = value;
    final TextRange comp = value.composing;
    if (comp.isValid && !comp.isCollapsed) {
      final String preedit = value.text.substring(
        comp.start.clamp(0, value.text.length),
        comp.end.clamp(0, value.text.length),
      );
      if (mounted) {
        setState(() => _composingText = preedit);
      }
      return;
    }

    if (mounted && _composingText.isNotEmpty) {
      setState(() => _composingText = '');
    }
    if (value.text.isNotEmpty) {
      final String committed = value.text;
      _imeValue = TextEditingValue.empty;
      _imeConnection?.setEditingState(_imeValue);
      _dispatchAndRefresh(
        'editor.typeText',
        <String, dynamic>{'docId': widget.snapshot.docId, 'text': committed},
      );
    }
  }

  @override
  void performAction(TextInputAction action) {
    if (action == TextInputAction.newline) {
      _dispatchAndRefresh(
        'editor.newlineIndent',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
    }
  }

  @override
  void updateFloatingCursor(RawFloatingCursorPoint point) {}

  @override
  void showAutocorrectionPromptRect(int start, int end) {}

  @override
  void connectionClosed() {
    _imeConnection = null;
  }

  @override
  void performPrivateCommand(String action, Map<String, dynamic> data) {}

  @override
  void insertTextPlaceholder(Size size) {}

  @override
  void removeTextPlaceholder() {}

  @override
  void showToolbar() {}

  @override
  void didChangeInputControl(TextInputControl? oldControl, TextInputControl? newControl) {}

  @override
  void performSelector(String selectorName) {}

  @override
  void insertContent(KeyboardInsertedContent content) {}

  // ---- Hardware Keyboard Input (zero focus traps) ----

  KeyEventResult _handleKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }

    final LogicalKeyboardKey key = event.logicalKey;
    final bool ctrl = HardwareKeyboard.instance.isControlPressed ||
        HardwareKeyboard.instance.isMetaPressed;
    final bool shift = HardwareKeyboard.instance.isShiftPressed;
    final bool alt = HardwareKeyboard.instance.isAltPressed;

    // Tab / Shift+Tab: indent/unindent code (or accept active completion).
    // Let Ctrl+Tab bubble up to MachShell's editor-tab switcher.
    // Escape always dismisses overlays or exits editor focus cleanly (zero focus traps).
    if (key == LogicalKeyboardKey.tab) {
      if (ctrl || alt) {
        return KeyEventResult.ignored;
      }
      if (widget.completionOpen && !shift) {
        widget.onCompletionAccept?.call();
        return KeyEventResult.handled;
      }
      if (!shift &&
          widget.snapshot.selections.length == 1 &&
          widget.snapshot.selections.first.isCollapsed) {
        unawaited(_tryExpandLiveTemplateOrIndent());
        return KeyEventResult.handled;
      }
      _dispatchAndRefresh(
        'editor.indent',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'direction': shift ? 'unindent' : 'indent',
        },
      );
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.escape) {
      if (widget.snapshot.selections.length > 1) {
        _dispatchAndRefresh(
          'editor.selectNextOccurrence',
          <String, dynamic>{'docId': widget.snapshot.docId, 'collapse': true},
          ensureCaretVisible: false,
        );
        return KeyEventResult.handled;
      }
      if (widget.completionOpen) {
        widget.onDismissOverlays?.call();
        return KeyEventResult.handled;
      }
      widget.onDismissOverlays?.call();
      _focusNode.unfocus();
      return KeyEventResult.handled;
    }

    // M14: Active completion popup navigation (Up/Down/Enter) and Ctrl+Space / Ctrl+Q / F1 triggers.
    if (widget.completionOpen) {
      if (key == LogicalKeyboardKey.arrowDown) {
        widget.onCompletionMove?.call(1);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.arrowUp) {
        widget.onCompletionMove?.call(-1);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.enter || key == LogicalKeyboardKey.numpadEnter) {
        widget.onCompletionAccept?.call();
        return KeyEventResult.handled;
      }
    }
    if (ctrl && !alt && key == LogicalKeyboardKey.space && widget.onTriggerCompletion != null) {
      widget.onTriggerCompletion!(_renderBox?.caretLocalOffset() ?? const Offset(96, 32));
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyP &&
        widget.onTriggerSignatureHelp != null) {
      widget.onTriggerSignatureHelp!(_renderBox?.caretLocalOffset() ?? const Offset(96, 32));
      return KeyEventResult.handled;
    }
    if (!ctrl && alt && !shift && key == LogicalKeyboardKey.keyJ) {
      _dispatchAndRefresh(
        'editor.selectNextOccurrence',
        <String, dynamic>{'docId': widget.snapshot.docId},
        ensureCaretVisible: false,
      );
      return KeyEventResult.handled;
    }
    if (((ctrl && !alt && !shift && key == LogicalKeyboardKey.keyQ) ||
            key == LogicalKeyboardKey.f1) &&
        widget.onTriggerHover != null) {
      widget.onTriggerHover!(_renderBox?.caretLocalOffset() ?? const Offset(96, 32));
      return KeyEventResult.handled;
    }

    // Clipboard & selection
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyA) {
      _dispatchAndRefresh(
        'editor.selectAll',
        <String, dynamic>{'docId': widget.snapshot.docId},
        ensureCaretVisible: false,
      );
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyC) {
      _copySelection(cut: false);
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyX) {
      _copySelection(cut: true);
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyV) {
      _pasteClipboard();
      return KeyEventResult.handled;
    }

    // Undo / Redo / Save / Format / IntelliJ, VS Code, macOS & Eclipse power-editing
    final bool isEclipse = widget.keymapPreset == 'eclipse';
    final bool isVSCode = widget.keymapPreset == 'vscode';
    if (ctrl && !alt && key == LogicalKeyboardKey.keyZ) {
      _dispatchAndRefresh(shift ? 'edit.redo' : 'edit.undo', const <String, dynamic>{});
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyS) {
      _saveActiveDocument();
      return KeyEventResult.handled;
    }
    // Reformat Code: Ctrl+Alt+L (IntelliJ/macOS), Alt+Shift+F (VS Code), Ctrl+Shift+F (Eclipse)
    if ((ctrl && alt && !shift && key == LogicalKeyboardKey.keyL) ||
        (!ctrl && alt && shift && key == LogicalKeyboardKey.keyF) ||
        (isEclipse && ctrl && shift && !alt && key == LogicalKeyboardKey.keyF)) {
      _formatActiveDocument();
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyD) {
      _dispatchAndRefresh(
        isEclipse ? 'editor.deleteLine' : 'editor.duplicateLine',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyY) {
      final bool redoOnCtrlY = isEclipse || isVSCode;
      _dispatchAndRefresh(
        redoOnCtrlY ? 'edit.redo' : 'editor.deleteLine',
        redoOnCtrlY ? const <String, dynamic>{} : <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }
    if (isVSCode && ctrl && shift && !alt && key == LogicalKeyboardKey.keyK) {
      _dispatchAndRefresh(
        'editor.deleteLine',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }
    if (isEclipse && ctrl && alt && !shift && key == LogicalKeyboardKey.arrowDown) {
      _dispatchAndRefresh(
        'editor.duplicateLine',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }
    if (isEclipse && ctrl && !alt && !shift && key == LogicalKeyboardKey.digit1) {
      widget.onContextActions?.call();
      return KeyEventResult.handled;
    }
    if (((isEclipse && key == LogicalKeyboardKey.f3) ||
            (isVSCode && key == LogicalKeyboardKey.f12)) &&
        !ctrl &&
        !alt &&
        !shift) {
      final int col =
          widget.snapshot.selections.isNotEmpty ? widget.snapshot.selections.first.headCol : 0;
      _dispatchAndRefresh(
        'navigate.goToDeclaration',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'line': widget.snapshot.activeLine,
          'col': col,
        },
        ensureCaretVisible: false,
      );
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.slash) {
      _dispatchAndRefresh(
        'editor.toggleComment',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }
    if ((isEclipse || isVSCode) &&
        alt &&
        !shift &&
        !ctrl &&
        (key == LogicalKeyboardKey.arrowUp || key == LogicalKeyboardKey.arrowDown)) {
      _dispatchAndRefresh(
        'editor.moveLine',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'direction': key == LogicalKeyboardKey.arrowUp ? 'up' : 'down',
        },
      );
      return KeyEventResult.handled;
    }
    if (alt && shift && !ctrl && (key == LogicalKeyboardKey.arrowUp || key == LogicalKeyboardKey.arrowDown)) {
      if (isEclipse) {
        _dispatchAndRefresh(
          key == LogicalKeyboardKey.arrowUp ? 'edit.expandSelection' : 'edit.shrinkSelection',
          <String, dynamic>{'docId': widget.snapshot.docId},
        );
      } else if (isVSCode && key == LogicalKeyboardKey.arrowDown) {
        _dispatchAndRefresh(
          'editor.duplicateLine',
          <String, dynamic>{'docId': widget.snapshot.docId},
        );
      } else {
        _dispatchAndRefresh(
          'editor.moveLine',
          <String, dynamic>{
            'docId': widget.snapshot.docId,
            'direction': key == LogicalKeyboardKey.arrowUp ? 'up' : 'down',
          },
        );
      }
      return KeyEventResult.handled;
    }

    // Extend / Shrink selection, Fold, Go to Declaration/Implementation, Breakpoint, Multi-cursor
    if (!isEclipse && !isVSCode && ctrl && !alt && key == LogicalKeyboardKey.keyW) {
      _dispatchAndRefresh(
        shift ? 'edit.shrinkSelection' : 'edit.expandSelection',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && key == LogicalKeyboardKey.period) {
      if (isVSCode) {
        widget.onContextActions?.call();
      } else {
        _dispatchAndRefresh(
          'editor.toggleFold',
          <String, dynamic>{'docId': widget.snapshot.docId, 'line': widget.snapshot.activeLine},
          ensureCaretVisible: false,
        );
      }
      return KeyEventResult.handled;
    }
    if (ctrl && !shift && key == LogicalKeyboardKey.keyB) {
      final int col =
          widget.snapshot.selections.isNotEmpty ? widget.snapshot.selections.first.headCol : 0;
      final String cmd = alt ? 'navigate.goToImplementation' : 'navigate.goToDeclaration';
      widget.client.dispatchCommand(cmd, <String, dynamic>{
        'docId': widget.snapshot.docId,
        'line': widget.snapshot.activeLine,
        'col': col,
      }).then((dynamic res) {
        widget.onStatusMessage?.call('$cmd → $res');
      }).catchError((Object err) {
        widget.onStatusMessage?.call('$cmd failed: $err');
      });
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.f8) {
      _dispatchAndRefresh(
        'debug.setBreakpoint',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'line': widget.snapshot.activeLine + 1,
        },
        ensureCaretVisible: false,
      );
      return KeyEventResult.handled;
    }
    if (ctrl && alt && key == LogicalKeyboardKey.arrowDown) {
      final int nextLine =
          math.min(math.max(0, widget.snapshot.totalLines - 1), widget.snapshot.activeLine + 1);
      final int col =
          widget.snapshot.selections.isNotEmpty ? widget.snapshot.selections.first.headCol : 0;
      _dispatchAndRefresh(
        'editor.addCursor',
        <String, dynamic>{'docId': widget.snapshot.docId, 'line': nextLine, 'col': col},
      );
      return KeyEventResult.handled;
    }

    // Ctrl+= / Ctrl++ (zoom in), Ctrl+- (zoom out), Ctrl+0 (reset zoom)
    if (ctrl && !alt) {
      if (key == LogicalKeyboardKey.equal ||
          key == LogicalKeyboardKey.add ||
          key == LogicalKeyboardKey.numpadAdd) {
        widget.onZoomDelta?.call(0.10);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.minus ||
          key == LogicalKeyboardKey.numpadSubtract) {
        widget.onZoomDelta?.call(-0.10);
        return KeyEventResult.handled;
      }
      if (key == LogicalKeyboardKey.digit0 ||
          key == LogicalKeyboardKey.numpad0) {
        widget.onZoomReset?.call();
        return KeyEventResult.handled;
      }
    }

    // Go to Line (Ctrl+G), File Structure (Ctrl+F12), Rename Symbol (Shift+F6 / F2 / Alt+Shift+R)
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyG && widget.onGoToLine != null) {
      widget.onGoToLine!();
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.f12 && widget.onFileStructure != null) {
      widget.onFileStructure!();
      return KeyEventResult.handled;
    }
    if (widget.onRenameSymbol != null &&
        ((shift && !ctrl && !alt && key == LogicalKeyboardKey.f6) ||
            (isVSCode && !ctrl && !alt && !shift && key == LogicalKeyboardKey.f2) ||
            (isEclipse && alt && shift && !ctrl && key == LogicalKeyboardKey.keyR))) {
      widget.onRenameSymbol!();
      return KeyEventResult.handled;
    }

    // Deletion: Backspace (with empty-pair deletion), Ctrl+Backspace, Delete, Ctrl+Delete
    if (key == LogicalKeyboardKey.backspace) {
      _handleSmartBackspace(ctrl: ctrl);
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.delete) {
      _dispatchAndRefresh(
        ctrl ? 'editor.deleteWordForward' : 'editor.deleteForward',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }

    // Alt+Enter -> Show Context Actions (IntelliJ lightbulb intentions)
    if (alt && !ctrl && !shift && (key == LogicalKeyboardKey.enter || key == LogicalKeyboardKey.numpadEnter)) {
      widget.onContextActions?.call();
      return KeyEventResult.handled;
    }

    // Smart Enter (preserves leading whitespace + brace splitting; Shift+Enter / Ctrl+Enter
    // starts new line below; Ctrl+Alt+Enter / Ctrl+Shift+Enter opens new line above).
    if (key == LogicalKeyboardKey.enter || key == LogicalKeyboardKey.numpadEnter) {
      String mode = 'inline';
      if ((ctrl && alt) || (ctrl && shift)) {
        mode = 'above';
      } else if (shift || ctrl) {
        mode = 'below';
      }
      _dispatchAndRefresh(
        'editor.newlineIndent',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          if (mode != 'inline') 'mode': mode,
        },
      );
      return KeyEventResult.handled;
    }

    // Cursor navigation (char, word, line, page, document)
    String? moveDir;
    if (key == LogicalKeyboardKey.arrowLeft) {
      moveDir = ctrl ? 'wordLeft' : 'left';
    } else if (key == LogicalKeyboardKey.arrowRight) {
      moveDir = ctrl ? 'wordRight' : 'right';
    } else if (key == LogicalKeyboardKey.arrowUp && !alt) {
      moveDir = 'up';
    } else if (key == LogicalKeyboardKey.arrowDown && !alt) {
      moveDir = 'down';
    } else if (key == LogicalKeyboardKey.home) {
      moveDir = ctrl ? 'docStart' : 'home';
    } else if (key == LogicalKeyboardKey.end) {
      moveDir = ctrl ? 'docEnd' : 'end';
    } else if (key == LogicalKeyboardKey.pageUp) {
      moveDir = 'pageUp';
    } else if (key == LogicalKeyboardKey.pageDown) {
      moveDir = 'pageDown';
    }
    if (moveDir != null) {
      final Map<String, dynamic> params = <String, dynamic>{
        'docId': widget.snapshot.docId,
        'direction': moveDir,
        'extend': shift,
      };
      if (moveDir == 'pageUp' || moveDir == 'pageDown') {
        params['pageLines'] = math.max(5, _visibleLines - 2);
      }
      if (widget.completionOpen) {
        widget.onDismissOverlays?.call();
      }
      _dispatchAndRefresh('editor.moveCursor', params);
      return KeyEventResult.handled;
    }

    // Printable character input when IME is not actively composing
    final String? ch = event.character;
    if (!ctrl && !alt && ch != null && ch.isNotEmpty && _composingText.isEmpty) {
      final int code = ch.codeUnitAt(0);
      if (code >= 0x20 && code != 0x7f) {
        _handleTypedCharacter(ch);
        return KeyEventResult.handled;
      }
    }

    return KeyEventResult.ignored;
  }

  Future<void> _tryExpandLiveTemplateOrIndent() async {
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'editor.expandTemplate',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      if (!mounted) return;
      if (res is Map<String, dynamic> && res['expanded'] == true) {
        await _refreshSnapshot(ensureCaretVisible: true);
        widget.onBufferEdited?.call();
        return;
      }
    } catch (_) {
      // Fall through to standard Tab indentation.
    }
    if (!mounted) return;
    await _dispatchAndRefresh(
      'editor.indent',
      <String, dynamic>{
        'docId': widget.snapshot.docId,
        'direction': 'indent',
      },
    );
  }

  // ---- Pointer, Multi-Click & Scroll Interaction ----

  void _handleHover(PointerHoverEvent event) {
    final CodeCanvasRenderBox? box = _renderBox;
    if (box == null) return;
    final GutterHoverHit? hit = box.hitTestGutterAction(event.localPosition);
    final bool ctrlHeld = HardwareKeyboard.instance.isControlPressed ||
        HardwareKeyboard.instance.isMetaPressed;
    final CtrlHoverSymbol? nextCtrlSym =
        (hit == null && ctrlHeld) ? box.hitTestIdentifierSpan(event.localPosition) : null;
    final MouseCursor nextCursor = (hit != null || nextCtrlSym != null)
        ? SystemMouseCursors.click
        : (event.localPosition.dx <= CodeCanvasRenderBox.gutterWidth
            ? SystemMouseCursors.basic
            : SystemMouseCursors.text);
    if (hit != _hoveredGutter || nextCtrlSym != _ctrlHoveredSymbol || nextCursor != _cursor) {
      setState(() {
        _hoveredGutter = hit;
        _ctrlHoveredSymbol = nextCtrlSym;
        _cursor = nextCursor;
      });
    }
  }

  void _handleHoverExit(PointerExitEvent event) {
    if (_hoveredGutter != null ||
        _ctrlHoveredSymbol != null ||
        _gutterPressed ||
        _cursor != SystemMouseCursors.text) {
      setState(() {
        _hoveredGutter = null;
        _ctrlHoveredSymbol = null;
        _gutterPressed = false;
        _cursor = SystemMouseCursors.text;
      });
    }
  }

  void _clearGutterPressed() {
    if (_gutterPressed) {
      setState(() => _gutterPressed = false);
    }
  }

  void _handleTapDown(TapDownDetails details) {
    _focusNode.requestFocus();
    final CodeCanvasRenderBox? box = _renderBox;
    if (box == null) return;

    final GutterHoverHit? gutterHit = box.hitTestGutterAction(details.localPosition);
    if (gutterHit != null) {
      setState(() {
        _hoveredGutter = gutterHit;
        _gutterPressed = true;
      });
    }

    final int? qfLine = box.hitTestQuickFixLightbulb(details.localPosition);
    if (qfLine != null && widget.onContextActions != null) {
      widget.onContextActions!();
      return;
    }

    final int? bpLine = box.hitTestBreakpointGutter(details.localPosition);
    if (bpLine != null) {
      if (HardwareKeyboard.instance.isShiftPressed &&
          widget.onEditBreakpointCondition != null) {
        widget.onEditBreakpointCondition!(
          bpLine,
          box.breakpointConditionForLine(bpLine),
        );
        return;
      }
      _dispatchAndRefresh(
        'debug.setBreakpoint',
        <String, dynamic>{'docId': widget.snapshot.docId, 'line': bpLine},
        ensureCaretVisible: false,
      );
      return;
    }

    final int? gitLine = box.hitTestGitGutter(details.localPosition);
    if (gitLine != null && widget.onClickGitGutter != null) {
      widget.onClickGitGutter!(gitLine, details.localPosition);
      return;
    }

    final (String, String)? runHit = box.hitTestRunGutter(details.localPosition);
    if (runHit != null) {
      widget.onRunGutterTarget?.call(runHit.$1, runHit.$2);
      return;
    }

    final int? foldLine = box.hitTestFoldChevron(details.localPosition);
    if (foldLine != null) {
      _dispatchAndRefresh(
        'editor.toggleFold',
        <String, dynamic>{'docId': widget.snapshot.docId, 'line': foldLine},
        ensureCaretVisible: false,
      );
      return;
    }

    final CanvasHitPosition? hit = box.hitTestPosition(details.localPosition);
    if (hit == null) return;

    final bool ctrlHeld = HardwareKeyboard.instance.isControlPressed ||
        HardwareKeyboard.instance.isMetaPressed;
    if (ctrlHeld && widget.onCtrlClickSymbol != null) {
      final CtrlHoverSymbol? sym = box.hitTestIdentifierSpan(details.localPosition);
      if (sym != null) {
        widget.onCtrlClickSymbol!(hit.logicalLine, hit.col);
        return;
      }
    }

    final DateTime now = DateTime.now();
    final bool sameSpot = (details.localPosition - _lastTapPos).distance < 12.0;
    if (now.difference(_lastTapTime).inMilliseconds < 400 && sameSpot) {
      _tapStreak = (_tapStreak % 3) + 1;
    } else {
      _tapStreak = 1;
    }
    _lastTapTime = now;
    _lastTapPos = details.localPosition;

    if (HardwareKeyboard.instance.isAltPressed) {
      _dispatchAndRefresh(
        'editor.addCursor',
        <String, dynamic>{'docId': widget.snapshot.docId, 'offset': hit.byteOffset},
        ensureCaretVisible: false,
      );
    } else if (HardwareKeyboard.instance.isShiftPressed &&
        widget.snapshot.selections.isNotEmpty) {
      final int anchor = widget.snapshot.selections.first.anchorOffset;
      _dispatchAndRefresh(
        'editor.setSelections',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'selections': <Map<String, int>>[
            <String, int>{'anchorOffset': anchor, 'headOffset': hit.byteOffset},
          ],
        },
        ensureCaretVisible: false,
      );
    } else if (_tapStreak == 2) {
      _dispatchAndRefresh(
        'editor.selectWord',
        <String, dynamic>{'docId': widget.snapshot.docId, 'offset': hit.byteOffset},
        ensureCaretVisible: false,
      );
    } else if (_tapStreak == 3) {
      _dispatchAndRefresh(
        'editor.selectLine',
        <String, dynamic>{'docId': widget.snapshot.docId, 'line': hit.logicalLine},
        ensureCaretVisible: false,
      );
    } else {
      _dispatchAndRefresh(
        'editor.setSelections',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'selections': <Map<String, int>>[
            <String, int>{'anchorOffset': hit.byteOffset, 'headOffset': hit.byteOffset},
          ],
        },
        ensureCaretVisible: false,
      );
    }
  }

  void _handlePanStart(DragStartDetails details) {
    if (_trackpadPanZoomActive || details.kind == PointerDeviceKind.trackpad) {
      _dragAnchor = null;
      _dragRectangular = false;
      return;
    }
    _focusNode.requestFocus();
    final CodeCanvasRenderBox? box = _renderBox;
    if (box == null) return;
    _dragAnchor = box.hitTestPosition(details.localPosition);
    _dragRectangular = HardwareKeyboard.instance.isAltPressed &&
        HardwareKeyboard.instance.isShiftPressed;
  }

  void _handlePanUpdate(DragUpdateDetails details) {
    if (_trackpadPanZoomActive) {
      _dragAnchor = null;
      _dragRectangular = false;
      return;
    }
    final CanvasHitPosition? anchor = _dragAnchor;
    final CodeCanvasRenderBox? box = _renderBox;
    if (anchor == null || box == null) return;
    final CanvasHitPosition? current = box.hitTestPosition(details.localPosition);
    if (current == null) return;

    if (_dragRectangular) {
      _dispatchAndRefresh(
        'editor.rectangularSelect',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'startLine': anchor.logicalLine,
          'startCol': anchor.col,
          'endLine': current.logicalLine,
          'endCol': current.col,
        },
        ensureCaretVisible: false,
      );
    } else {
      _dispatchAndRefresh(
        'editor.setSelections',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'selections': <Map<String, int>>[
            <String, int>{'anchorOffset': anchor.byteOffset, 'headOffset': current.byteOffset},
          ],
        },
        ensureCaretVisible: false,
      );
    }
  }

  void _handlePanEnd(DragEndDetails details) {
    _dragAnchor = null;
    _dragRectangular = false;
  }

  void _handlePanCancel() {
    _dragAnchor = null;
    _dragRectangular = false;
  }

  void _handlePointerPanZoomStart(PointerPanZoomStartEvent event) {
    _trackpadPanZoomActive = true;
    _dragAnchor = null;
    _dragRectangular = false;
    _trackpadZoomAccumPx = 0.0;
  }

  void _handlePointerPanZoomEnd(PointerPanZoomEndEvent event) {
    _trackpadPanZoomActive = false;
    _scrollAccumPx = 0.0;
    _trackpadZoomAccumPx = 0.0;
  }

  void _scrollByPixels(double dy) {
    final double linePx = _renderBox?.lineHeight ?? 21.0;
    _scrollAccumPx += dy;
    int deltaLines = (_scrollAccumPx / linePx).truncate();
    if (deltaLines == 0 && dy.abs() >= 12.0) {
      deltaLines = dy > 0 ? 1 : -1;
      _scrollAccumPx = 0.0;
    } else if (deltaLines != 0) {
      _scrollAccumPx -= deltaLines * linePx;
    }
    if (deltaLines != 0) {
      final int next = (_viewportStartLine + deltaLines).clamp(0, _maxStartLine);
      if (next != _viewportStartLine) {
        _scrollToLine(next);
      }
    }
  }

  void _handlePointerSignal(PointerSignalEvent event) {
    if (event is PointerScrollEvent) {
      GestureBinding.instance.pointerSignalResolver.register(event, (PointerSignalEvent e) {
        if (e is PointerScrollEvent) {
          if (HardwareKeyboard.instance.isControlPressed && widget.onZoomDelta != null) {
            widget.onZoomDelta!(e.scrollDelta.dy < 0 ? 0.10 : -0.10);
            return;
          }
          _scrollByPixels(e.scrollDelta.dy);
        }
      });
    }
  }

  void _handlePointerPanZoomUpdate(PointerPanZoomUpdateEvent event) {
    _trackpadPanZoomActive = true;
    _dragAnchor = null;
    _dragRectangular = false;
    if (event.panDelta.dy != 0.0) {
      if (HardwareKeyboard.instance.isControlPressed && widget.onZoomDelta != null) {
        _trackpadZoomAccumPx += event.panDelta.dy;
        if (_trackpadZoomAccumPx.abs() >= 48.0) {
          widget.onZoomDelta!(_trackpadZoomAccumPx > 0 ? 0.10 : -0.10);
          _trackpadZoomAccumPx = 0.0;
        }
        return;
      }
      // Natural trackpad drag: dragging fingers up (negative panDelta.dy) scrolls down.
      _scrollByPixels(-event.panDelta.dy);
    }
  }

  Widget _buildStickyScopeHeaders(MachTokens tokens) {
    final List<StickyScopeDto> scopes = widget.snapshot.stickyScopes;
    if (scopes.isEmpty) return const SizedBox.shrink();
    return Container(
      key: const Key('mach_sticky_scroll_bar'),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          for (final StickyScopeDto scope in scopes)
            MouseRegion(
              cursor: SystemMouseCursors.click,
              child: GestureDetector(
                key: Key('mach_sticky_scope_${scope.lineNumber}'),
                behavior: HitTestBehavior.opaque,
                onTap: () => _scrollToLine(math.max(0, scope.lineNumber - 1)),
                child: Container(
                  height: 20,
                  padding: const EdgeInsets.only(left: 14, right: 12),
                  alignment: Alignment.centerLeft,
                  child: Row(
                    children: <Widget>[
                      SizedBox(
                        width: CodeCanvasRenderBox.gutterWidth - 20.0,
                        child: Text(
                          scope.lineNumber.toString().padLeft(4),
                          textAlign: TextAlign.right,
                          style: TextStyle(
                            color: tokens.textSecondary,
                            fontFamily: kMachCodeFontFamily,
                            fontFamilyFallback: kMachCodeFontFallback,
                            fontSize: math.max(10.0, widget.fontSize - 2.5),
                          ),
                        ),
                      ),
                      const SizedBox(width: 14),
                      Expanded(
                        child: Text(
                          scope.text,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontFamily: kMachCodeFontFamily,
                            fontFamilyFallback: kMachCodeFontFallback,
                            fontFeatures: machCodeFontFeatures(ligatures: widget.fontLigatures),
                            fontSize: math.max(11.0, widget.fontSize - 1.5),
                            fontWeight: FontWeight.w500,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Color _overviewMarkerColor(String kind, MachTokens tokens) {
    switch (kind) {
      case 'error':
      case 'breakpoint':
      case 'git_deleted':
        return tokens.errorRed;
      case 'warning':
      case 'bookmark':
        return tokens.syntaxFunction;
      case 'git_added':
        return tokens.runGreen;
      case 'git_modified':
      case 'debug':
      default:
        return tokens.accent;
    }
  }

  Widget _buildVerticalScrollbar(MachTokens tokens) {
    final int total = math.max(1, widget.snapshot.totalLines);
    final int visible = math.max(1, _visibleLines);
    final int maxStart = math.max(1, _maxStartLine);
    final List<OverviewMarkerDto> markers = widget.snapshot.overviewMarkers;

    return LayoutBuilder(
      builder: (BuildContext ctx, BoxConstraints constraints) {
        final double trackH = math.max(1.0, constraints.maxHeight);
        final double thumbFraction = (visible / total).clamp(0.06, 1.0);
        final double thumbH = math.max(24.0, trackH * thumbFraction);
        final double maxTravel = math.max(0.0, trackH - thumbH);
        final double progress = (_viewportStartLine / maxStart).clamp(0.0, 1.0);
        final double thumbTop = maxTravel * progress;

        void jumpToOffset(double localY) {
          if (maxTravel <= 0.0) return;
          final double frac = ((localY - thumbH / 2) / maxTravel).clamp(0.0, 1.0);
          final int target = (frac * _maxStartLine).round().clamp(0, _maxStartLine);
          if (target != _viewportStartLine) {
            _scrollToLine(target);
          }
        }

        return MouseRegion(
          cursor: SystemMouseCursors.click,
          child: GestureDetector(
            key: const Key('mach_overview_ruler'),
            behavior: HitTestBehavior.opaque,
            onTapDown: (TapDownDetails d) => jumpToOffset(d.localPosition.dy),
            onVerticalDragUpdate: (DragUpdateDetails d) => jumpToOffset(d.localPosition.dy),
            child: Container(
              width: 14.0,
              decoration: BoxDecoration(
                color: tokens.panelBg,
                border: Border(left: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Stack(
                children: <Widget>[
                  // Scrollbar thumb underneath overview ticks
                  Positioned(
                    top: thumbTop,
                    left: 2.0,
                    right: 2.0,
                    height: thumbH,
                    child: Container(
                      decoration: BoxDecoration(
                        color: tokens.borderSubtle.withValues(alpha: 0.75),
                        borderRadius: BorderRadius.circular(4.0),
                      ),
                    ),
                  ),
                  // IntelliJ-style Error, Git, Breakpoint & Bookmark ticks
                  for (final OverviewMarkerDto mk in markers)
                    Positioned(
                      top: (((mk.line - 1) / total).clamp(0.0, 1.0) * math.max(0.0, trackH - 3.0)),
                      left: mk.kind.startsWith('git_') ? 1.5 : 3.5,
                      right: mk.kind.startsWith('git_') ? 7.5 : 1.5,
                      height: mk.kind == 'error' || mk.kind == 'debug' ? 3.0 : 2.5,
                      child: DecoratedBox(
                        decoration: BoxDecoration(
                          color: _overviewMarkerColor(mk.kind, tokens),
                          borderRadius: BorderRadius.circular(1.0),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Focus(
      focusNode: _focusNode,
      onKeyEvent: _handleKeyEvent,
      child: Row(
        children: <Widget>[
          Expanded(
            child: Column(
              children: <Widget>[
                _buildStickyScopeHeaders(tokens),
                Expanded(
                  child: MouseRegion(
              cursor: _cursor,
              onHover: _handleHover,
              onExit: _handleHoverExit,
              child: Listener(
                behavior: HitTestBehavior.opaque,
                onPointerDown: (PointerDownEvent event) {
                  if (event.buttons == kBackMouseButton) {
                    widget.onNavigateBack?.call();
                  } else if (event.buttons == kForwardMouseButton) {
                    widget.onNavigateForward?.call();
                  }
                },
                onPointerSignal: _handlePointerSignal,
                onPointerPanZoomStart: _handlePointerPanZoomStart,
                onPointerPanZoomUpdate: _handlePointerPanZoomUpdate,
                onPointerPanZoomEnd: _handlePointerPanZoomEnd,
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  dragStartBehavior: DragStartBehavior.down,
                  supportedDevices: const <PointerDeviceKind>{
                    PointerDeviceKind.mouse,
                    PointerDeviceKind.touch,
                    PointerDeviceKind.stylus,
                    PointerDeviceKind.invertedStylus,
                  },
                  onTapDown: _handleTapDown,
                  onTapUp: (_) => _clearGutterPressed(),
                  onTapCancel: _clearGutterPressed,
                  onSecondaryTapDown: (TapDownDetails details) {
                    final CodeCanvasRenderBox? box = _renderBox;
                    if (box == null) return;
                    final int? bpLine = box.hitTestBreakpointGutter(details.localPosition);
                    if (bpLine != null && widget.onEditBreakpointCondition != null) {
                      widget.onEditBreakpointCondition!(
                        bpLine,
                        box.breakpointConditionForLine(bpLine),
                      );
                      return;
                    }
                    widget.onContextMenu?.call(details.globalPosition);
                  },
                  onPanStart: _handlePanStart,
                  onPanUpdate: _handlePanUpdate,
                  onPanEnd: _handlePanEnd,
                  onPanCancel: _handlePanCancel,
                  child: RepaintBoundary(
                    child: CodeCanvas(
                      key: _canvasKey,
                      snapshot: widget.snapshot,
                      tokens: tokens,
                      fontSize: widget.fontSize,
                      fontLigatures: widget.fontLigatures,
                      tabSize: widget.tabSize,
                      composingText: _composingText,
                      hasFocus: _focusNode.hasFocus,
                      hoveredGutter: _hoveredGutter,
                      ctrlHoveredSymbol: _ctrlHoveredSymbol,
                      gutterPressed: _gutterPressed,
                      gitLineChanges: widget.gitLineChanges,
                      suppressedDiagnosticLine: _suppressedDiagnosticLine,
                    ),
                    ),
                  ),
                ),
              ),
                ),
              ],
            ),
          ),
          _buildVerticalScrollbar(tokens),
        ],
      ),
    );
  }
}

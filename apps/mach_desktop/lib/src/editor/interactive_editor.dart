import 'dart:math' as math;

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'code_canvas.dart';

/// Interactive 120 Hz editor surface wrapping [CodeCanvas] with:
/// - Hardware keyboard navigation & shortcuts (zero focus traps: `Tab` /
///   `Shift+Tab` traverse normally and `Esc` releases focus cleanly)
/// - Desktop IME `TextInputClient` preedit + commit (`TextInput.attach`)
/// - Pointer click, `Alt+Click` multi-cursor, `Alt+Shift+Drag` rectangular
///   selection, gutter fold chevron toggle, and virtualized wheel scrolling.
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
    this.fontSize = 13.5,
  });

  final MachEngineClient client;
  final EditorDisplaySnapshotDto snapshot;
  final ValueChanged<EditorDisplaySnapshotDto> onSnapshotUpdated;
  final ValueChanged<String>? onStatusMessage;
  final void Function(String iconKind, String targetName)? onRunGutterTarget;
  final double fontSize;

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

  CanvasHitPosition? _dragAnchor;
  bool _dragRectangular = false;

  @override
  void initState() {
    super.initState();
    _viewportStartLine = widget.snapshot.startLine;
    _focusNode = FocusNode(debugLabel: 'MachCodeEditorFocus')
      ..addListener(_handleFocusChange);
  }

  @override
  void didUpdateWidget(covariant InteractiveCodeEditor oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.snapshot.docId != widget.snapshot.docId) {
      _viewportStartLine = widget.snapshot.startLine;
    }
  }

  @override
  void dispose() {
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

  Future<void> _refreshSnapshot({int? startLine}) async {
    final int nextStart = (startLine ?? _viewportStartLine)
        .clamp(0, math.max(0, widget.snapshot.totalLines - 1));
    _viewportStartLine = nextStart;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'editor.displaySnapshot',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'startLine': nextStart,
          'maxLines': 80,
        },
      );
      if (raw is Map<String, dynamic> && mounted) {
        widget.onSnapshotUpdated(EditorDisplaySnapshotDto.fromJson(raw));
      }
    } catch (err) {
      widget.onStatusMessage?.call('editor.displaySnapshot failed: $err');
    }
  }

  Future<void> _dispatchAndRefresh(String commandId, Map<String, dynamic> params) async {
    try {
      await widget.client.dispatchCommand(commandId, params);
      await _refreshSnapshot();
    } catch (err) {
      widget.onStatusMessage?.call('$commandId failed: $err');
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
        'editor.typeText',
        <String, dynamic>{'docId': widget.snapshot.docId, 'text': '\n'},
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

    // Zero focus traps (AGENTS.md #12): Tab / Shift+Tab always traverse focus,
    // and Escape exits editor focus cleanly to the next focusable control.
    if (key == LogicalKeyboardKey.tab) {
      return KeyEventResult.ignored;
    }
    if (key == LogicalKeyboardKey.escape) {
      _focusNode.unfocus();
      return KeyEventResult.handled;
    }

    // Standard editing & IDE shortcuts
    if (ctrl && !alt && key == LogicalKeyboardKey.keyZ) {
      _dispatchAndRefresh(shift ? 'edit.redo' : 'edit.undo', const <String, dynamic>{});
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && !shift && key == LogicalKeyboardKey.keyS) {
      _dispatchAndRefresh('doc.save', <String, dynamic>{'docId': widget.snapshot.docId});
      widget.onStatusMessage?.call('Saved ${widget.snapshot.path}');
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && key == LogicalKeyboardKey.keyW) {
      _dispatchAndRefresh(
        shift ? 'edit.shrinkSelection' : 'edit.expandSelection',
        <String, dynamic>{'docId': widget.snapshot.docId},
      );
      return KeyEventResult.handled;
    }
    if (ctrl && !alt && key == LogicalKeyboardKey.period) {
      _dispatchAndRefresh(
        'editor.toggleFold',
        <String, dynamic>{'docId': widget.snapshot.docId, 'line': widget.snapshot.activeLine},
      );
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

    if (key == LogicalKeyboardKey.backspace) {
      _dispatchAndRefresh('editor.backspace', <String, dynamic>{'docId': widget.snapshot.docId});
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.enter || key == LogicalKeyboardKey.numpadEnter) {
      _dispatchAndRefresh(
        'editor.typeText',
        <String, dynamic>{'docId': widget.snapshot.docId, 'text': '\n'},
      );
      return KeyEventResult.handled;
    }

    String? moveDir;
    if (key == LogicalKeyboardKey.arrowLeft) {
      moveDir = 'left';
    } else if (key == LogicalKeyboardKey.arrowRight) {
      moveDir = 'right';
    } else if (key == LogicalKeyboardKey.arrowUp) {
      moveDir = 'up';
    } else if (key == LogicalKeyboardKey.arrowDown) {
      moveDir = 'down';
    } else if (key == LogicalKeyboardKey.home) {
      moveDir = 'home';
    } else if (key == LogicalKeyboardKey.end) {
      moveDir = 'end';
    }
    if (moveDir != null) {
      _dispatchAndRefresh(
        'editor.moveCursor',
        <String, dynamic>{
          'docId': widget.snapshot.docId,
          'direction': moveDir,
          'extend': shift,
        },
      );
      return KeyEventResult.handled;
    }

    // Printable character input when IME is not actively composing
    final String? ch = event.character;
    if (!ctrl && !alt && ch != null && ch.isNotEmpty && _composingText.isEmpty) {
      final int code = ch.codeUnitAt(0);
      if (code >= 0x20 && code != 0x7f) {
        _dispatchAndRefresh(
          'editor.typeText',
          <String, dynamic>{'docId': widget.snapshot.docId, 'text': ch},
        );
        return KeyEventResult.handled;
      }
    }

    return KeyEventResult.ignored;
  }

  // ---- Pointer & Scroll Interaction ----

  void _handleTapDown(TapDownDetails details) {
    _focusNode.requestFocus();
    final CodeCanvasRenderBox? box = _renderBox;
    if (box == null) return;

    final int? bpLine = box.hitTestBreakpointGutter(details.localPosition);
    if (bpLine != null) {
      _dispatchAndRefresh(
        'debug.setBreakpoint',
        <String, dynamic>{'docId': widget.snapshot.docId, 'line': bpLine},
      );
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
      );
      return;
    }

    final CanvasHitPosition? hit = box.hitTestPosition(details.localPosition);
    if (hit == null) return;

    if (HardwareKeyboard.instance.isAltPressed) {
      _dispatchAndRefresh(
        'editor.addCursor',
        <String, dynamic>{'docId': widget.snapshot.docId, 'offset': hit.byteOffset},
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
      );
    }
  }

  void _handlePanStart(DragStartDetails details) {
    _focusNode.requestFocus();
    final CodeCanvasRenderBox? box = _renderBox;
    if (box == null) return;
    _dragAnchor = box.hitTestPosition(details.localPosition);
    _dragRectangular = HardwareKeyboard.instance.isAltPressed &&
        HardwareKeyboard.instance.isShiftPressed;
  }

  void _handlePanUpdate(DragUpdateDetails details) {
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
      );
    }
  }

  void _handlePanEnd(DragEndDetails details) {
    _dragAnchor = null;
    _dragRectangular = false;
  }

  void _handlePointerSignal(PointerSignalEvent event) {
    if (event is PointerScrollEvent) {
      final int deltaLines = (event.scrollDelta.dy / 20.0).round();
      if (deltaLines != 0) {
        final int next = (_viewportStartLine + deltaLines)
            .clamp(0, math.max(0, widget.snapshot.totalLines - 1));
        if (next != _viewportStartLine) {
          _refreshSnapshot(startLine: next);
        }
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Focus(
      focusNode: _focusNode,
      onKeyEvent: _handleKeyEvent,
      child: MouseRegion(
        cursor: SystemMouseCursors.text,
        child: Listener(
          onPointerSignal: _handlePointerSignal,
          child: GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTapDown: _handleTapDown,
            onPanStart: _handlePanStart,
            onPanUpdate: _handlePanUpdate,
            onPanEnd: _handlePanEnd,
            child: CodeCanvas(
              key: _canvasKey,
              snapshot: widget.snapshot,
              tokens: tokens,
              fontSize: widget.fontSize,
              composingText: _composingText,
              hasFocus: _focusNode.hasFocus,
            ),
          ),
        ),
      ),
    );
  }
}

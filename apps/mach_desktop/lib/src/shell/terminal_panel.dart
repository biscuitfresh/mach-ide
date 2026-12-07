import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:xterm/xterm.dart';

import '../theme/mach_tokens.dart';

/// Full-height integrated terminal emulator surface for Mach's bottom dock.
///
/// When backed by a real OS PTY (`ptyAttached == true`), renders a full
/// VT100/xterm-256color/truecolor terminal emulator (`TerminalView`) supporting
/// interactive TUIs (`claude`, `vim`, `htop`, `fzf`, `bash`/`zsh` line editing,
/// `SIGWINCH` resize, raw keystrokes, and bracketed paste) plus clickable
/// Go/Dart/Java stack-link chips.
///
/// When running on a non-PTY pipe fallback (`ptyAttached == false`), renders a
/// clean inline-prompt terminal with wrapped scrollback, command history, and
/// clickable stack links.
class MachTerminalPanel extends StatefulWidget {
  const MachTerminalPanel({
    super.key,
    required this.lines,
    required this.inputController,
    required this.inputFocusNode,
    required this.workingDir,
    required this.shellName,
    required this.running,
    required this.commandHistory,
    required this.onSubmitCommand,
    required this.onOpenStackLink,
    required this.onClear,
    required this.onInterrupt,
    this.ptyAttached = false,
    this.ptyTerminal,
    this.ptyController,
    this.onRestart,
  });

  final List<Map<String, dynamic>> lines;
  final TextEditingController inputController;
  final FocusNode inputFocusNode;
  final String workingDir;
  final String shellName;
  final bool running;
  final List<String> commandHistory;
  final VoidCallback onSubmitCommand;
  final ValueChanged<Map<String, dynamic>> onOpenStackLink;
  final VoidCallback onClear;
  final VoidCallback onInterrupt;
  final bool ptyAttached;
  final Terminal? ptyTerminal;
  final TerminalController? ptyController;
  final VoidCallback? onRestart;

  @override
  State<MachTerminalPanel> createState() => _MachTerminalPanelState();
}

class _MachTerminalPanelState extends State<MachTerminalPanel> {
  final ScrollController _scrollController = ScrollController();
  int _historyIndex = -1; // -1 = editing new command
  String _draftCommand = '';

  @override
  void initState() {
    super.initState();
    _syncFocusHandler();
    _scheduleScrollToBottom();
  }

  @override
  void didUpdateWidget(covariant MachTerminalPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.inputFocusNode != widget.inputFocusNode ||
        oldWidget.ptyAttached != widget.ptyAttached) {
      if (oldWidget.inputFocusNode.onKeyEvent == _handlePromptKeyEvent) {
        oldWidget.inputFocusNode.onKeyEvent = null;
      }
      _syncFocusHandler();
    }
    if (!widget.ptyAttached && widget.lines.length != oldWidget.lines.length) {
      _historyIndex = -1;
      _scheduleScrollToBottom();
    }
  }

  void _syncFocusHandler() {
    if (!widget.ptyAttached) {
      widget.inputFocusNode.onKeyEvent = _handlePromptKeyEvent;
    } else if (widget.inputFocusNode.onKeyEvent == _handlePromptKeyEvent) {
      widget.inputFocusNode.onKeyEvent = null;
    }
  }

  @override
  void dispose() {
    if (widget.inputFocusNode.onKeyEvent == _handlePromptKeyEvent) {
      widget.inputFocusNode.onKeyEvent = null;
    }
    _scrollController.dispose();
    super.dispose();
  }

  void _scheduleScrollToBottom() {
    if (widget.ptyAttached) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_scrollController.hasClients) return;
      final double maxExtent = _scrollController.position.maxScrollExtent;
      if (maxExtent > 0) {
        _scrollController.jumpTo(maxExtent);
      }
    });
  }

  void _setPromptText(String value) {
    widget.inputController.value = TextEditingValue(
      text: value,
      selection: TextSelection.collapsed(offset: value.length),
    );
  }

  KeyEventResult _handlePromptKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final LogicalKeyboardKey key = event.logicalKey;
    final bool ctrl = HardwareKeyboard.instance.isControlPressed ||
        HardwareKeyboard.instance.isMetaPressed;

    if (key == LogicalKeyboardKey.escape) {
      widget.inputFocusNode.unfocus();
      return KeyEventResult.handled;
    }
    if (ctrl && key == LogicalKeyboardKey.keyL) {
      widget.onClear();
      return KeyEventResult.handled;
    }
    if (ctrl && key == LogicalKeyboardKey.keyC) {
      if (widget.inputController.selection.isCollapsed) {
        _historyIndex = -1;
        widget.onInterrupt();
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    if (!ctrl && key == LogicalKeyboardKey.arrowUp) {
      if (widget.commandHistory.isEmpty) return KeyEventResult.handled;
      if (_historyIndex == -1) {
        _draftCommand = widget.inputController.text;
        _historyIndex = widget.commandHistory.length - 1;
      } else if (_historyIndex > 0) {
        _historyIndex--;
      }
      _setPromptText(widget.commandHistory[_historyIndex]);
      return KeyEventResult.handled;
    }
    if (!ctrl && key == LogicalKeyboardKey.arrowDown) {
      if (_historyIndex == -1) return KeyEventResult.handled;
      if (_historyIndex < widget.commandHistory.length - 1) {
        _historyIndex++;
        _setPromptText(widget.commandHistory[_historyIndex]);
      } else {
        _historyIndex = -1;
        _setPromptText(_draftCommand);
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _copyPtySelection() async {
    final Terminal? term = widget.ptyTerminal;
    final TerminalController? ctrl = widget.ptyController;
    if (term == null || ctrl == null) return;
    final BufferRange? sel = ctrl.selection;
    if (sel == null) return;
    final String text = term.buffer.getText(sel);
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    ctrl.clearSelection();
  }

  Future<void> _pasteIntoPty() async {
    final Terminal? term = widget.ptyTerminal;
    if (term == null) return;
    final ClipboardData? data = await Clipboard.getData(Clipboard.kTextPlain);
    final String text = data?.text ?? '';
    if (text.isNotEmpty) {
      term.paste(text);
    }
  }

  KeyEventResult _handlePtyKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) {
      return KeyEventResult.ignored;
    }
    final LogicalKeyboardKey key = event.logicalKey;
    final bool ctrl = HardwareKeyboard.instance.isControlPressed;
    final bool meta = HardwareKeyboard.instance.isMetaPressed;
    final bool shift = HardwareKeyboard.instance.isShiftPressed;

    // Ctrl+Shift+Escape releases terminal focus cleanly (plain Escape goes to vim/claude!).
    if (key == LogicalKeyboardKey.escape && ctrl && shift) {
      widget.inputFocusNode.unfocus();
      return KeyEventResult.handled;
    }
    // Ctrl+Shift+C / Cmd+C copies active selection.
    if (key == LogicalKeyboardKey.keyC && ((ctrl && shift) || meta)) {
      _copyPtySelection();
      return KeyEventResult.handled;
    }
    // Ctrl+C copies if text is selected; otherwise lets xterm send SIGINT (\x03) to the PTY.
    if (key == LogicalKeyboardKey.keyC && ctrl && !shift && !meta) {
      if (widget.ptyController?.selection != null) {
        _copyPtySelection();
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    // Ctrl+Shift+V / Cmd+V pastes into the PTY (supports bracketed paste).
    if (key == LogicalKeyboardKey.keyV && ((ctrl && shift) || meta)) {
      _pasteIntoPty();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _showPtyContextMenu(Offset globalPos) async {
    final MachTokens tokens = MachTokens.of(context);
    final RenderBox? overlay = Overlay.of(context).context.findRenderObject() as RenderBox?;
    if (overlay == null) return;
    final bool hasSel = widget.ptyController?.selection != null;
    final String? action = await showMenu<String>(
      context: context,
      color: tokens.panelBg,
      position: RelativeRect.fromRect(
        Rect.fromLTWH(globalPos.dx, globalPos.dy, 1, 1),
        Offset.zero & overlay.size,
      ),
      items: <PopupMenuEntry<String>>[
        PopupMenuItem<String>(
          value: 'copy',
          enabled: hasSel,
          child: Text(
            'Copy  (Ctrl+Shift+C)',
            style: TextStyle(
              color: hasSel ? tokens.textPrimary : tokens.textSecondary,
              fontSize: 12,
            ),
          ),
        ),
        PopupMenuItem<String>(
          value: 'paste',
          child: Text('Paste  (Ctrl+Shift+V)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        const PopupMenuDivider(height: 6),
        PopupMenuItem<String>(
          value: 'clear',
          child: Text('Clear Terminal', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        if (widget.onRestart != null)
          PopupMenuItem<String>(
            value: 'restart',
            child: Text('Restart Shell', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
          ),
      ],
    );
    if (!mounted || action == null) return;
    switch (action) {
      case 'copy':
        await _copyPtySelection();
      case 'paste':
        await _pasteIntoPty();
      case 'clear':
        widget.onClear();
      case 'restart':
        widget.onRestart?.call();
    }
  }

  TerminalTheme _buildXtermTheme(MachTokens tokens) {
    return TerminalTheme(
      cursor: tokens.accent,
      selection: tokens.selectionBg,
      foreground: tokens.textPrimary,
      background: tokens.canvasBg,
      black: tokens.headerBg,
      red: tokens.errorRed,
      green: tokens.runGreen,
      yellow: tokens.syntaxNumber,
      blue: tokens.accent,
      magenta: tokens.syntaxKeyword,
      cyan: tokens.syntaxType,
      white: tokens.textPrimary,
      brightBlack: tokens.textSecondary,
      brightRed: tokens.errorRed,
      brightGreen: tokens.syntaxString,
      brightYellow: tokens.syntaxFunction,
      brightBlue: tokens.accent,
      brightMagenta: tokens.syntaxKeyword,
      brightCyan: tokens.syntaxType,
      brightWhite: tokens.textPrimary,
      searchHitBackground: tokens.selectionBg,
      searchHitBackgroundCurrent: tokens.accent,
      searchHitForeground: tokens.canvasBg,
    );
  }

  List<Map<String, dynamic>> _recentStackLinks() {
    final List<Map<String, dynamic>> out = <Map<String, dynamic>>[];
    final Set<String> seen = <String>{};
    for (int i = widget.lines.length - 1; i >= 0 && out.length < 5; i--) {
      final List<dynamic> links =
          widget.lines[i]['stackLinks'] as List<dynamic>? ?? const <dynamic>[];
      for (final dynamic raw in links) {
        if (raw is! Map<String, dynamic>) continue;
        final String key = '${raw['path']}:${raw['line']}';
        if (seen.add(key)) {
          out.add(raw);
          if (out.length >= 5) break;
        }
      }
    }
    return out;
  }

  String _promptDirLabel() {
    final String wd = widget.workingDir.trim();
    if (wd.isEmpty) return '~';
    final List<String> parts =
        wd.split(Platform.pathSeparator).where((String s) => s.isNotEmpty).toList();
    if (parts.isEmpty) return wd;
    return parts.last;
  }

  Widget _buildPtyTerminal(MachTokens tokens) {
    final Terminal term = widget.ptyTerminal!;
    final List<Map<String, dynamic>> recentLinks = _recentStackLinks();

    return Container(
      key: const Key('mach_terminal_screen'),
      decoration: BoxDecoration(
        color: tokens.canvasBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(
          color: widget.inputFocusNode.hasFocus ? tokens.accent : tokens.borderSubtle,
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Expanded(
            child: ClipRRect(
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              child: TerminalView(
                term,
                key: const Key('mach_xterm_view'),
                controller: widget.ptyController,
                focusNode: widget.inputFocusNode,
                autofocus: true,
                autoResize: true,
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                theme: _buildXtermTheme(tokens),
                textStyle: const TerminalStyle(
                  fontFamily: kMachCodeFontFamily,
                  fontFamilyFallback: kMachCodeFontFallback,
                  fontSize: 12.5,
                  height: 1.25,
                ),
                keyboardAppearance: tokens.brightness,
                onKeyEvent: _handlePtyKeyEvent,
                onSecondaryTapDown: (TapDownDetails details, CellOffset _) {
                  _showPtyContextMenu(details.globalPosition);
                },
              ),
            ),
          ),
          if (recentLinks.isNotEmpty)
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
              decoration: BoxDecoration(
                color: tokens.panelBg,
                border: Border(top: BorderSide(color: tokens.borderSubtle)),
              ),
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: <Widget>[
                    Text(
                      'Links: ',
                      style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                    ),
                    for (final Map<String, dynamic> lk in recentLinks)
                      Padding(
                        padding: const EdgeInsets.only(right: 10),
                        child: MouseRegion(
                          cursor: SystemMouseCursors.click,
                          child: InkWell(
                            onTap: () => widget.onOpenStackLink(lk),
                            child: Text(
                              '↗ ${lk['path']}:${lk['line']}',
                              style: TextStyle(
                                color: tokens.accent,
                                fontFamily: kMachCodeFontFamily,
                                fontSize: 10.5,
                                decoration: TextDecoration.underline,
                                decorationColor: tokens.accent,
                              ),
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    if (widget.ptyAttached && widget.ptyTerminal != null) {
      return _buildPtyTerminal(tokens);
    }

    final String dirLabel = _promptDirLabel();
    final String shellLabel = widget.shellName.isEmpty ? 'sh' : widget.shellName;
    final String banner = widget.workingDir.isEmpty
        ? '$shellLabel · interactive terminal'
        : '$shellLabel — ${widget.workingDir}';

    return MouseRegion(
      cursor: SystemMouseCursors.text,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () {
          widget.inputFocusNode.requestFocus();
          _scheduleScrollToBottom();
        },
        child: Container(
          key: const Key('mach_terminal_screen'),
          decoration: BoxDecoration(
            color: tokens.canvasBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(
              color: widget.inputFocusNode.hasFocus ? tokens.accent : tokens.borderSubtle,
            ),
          ),
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
          child: Scrollbar(
            controller: _scrollController,
            child: ListView.builder(
              controller: _scrollController,
              itemCount: widget.lines.length + 2,
              itemBuilder: (BuildContext ctx, int idx) {
                if (idx == 0) {
                  return Padding(
                    padding: const EdgeInsets.only(bottom: 4),
                    child: Text(
                      banner,
                      style: TextStyle(
                        color: tokens.textSecondary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11,
                      ),
                    ),
                  );
                }

                if (idx == widget.lines.length + 1) {
                  return Padding(
                    padding: const EdgeInsets.only(top: 2),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.center,
                      children: <Widget>[
                        Text(
                          dirLabel,
                          style: TextStyle(
                            color: tokens.accent,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 12,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          ' \$ ',
                          style: TextStyle(
                            color: widget.running ? tokens.runGreen : tokens.errorRed,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        Expanded(
                          child: EditableText(
                            controller: widget.inputController,
                            focusNode: widget.inputFocusNode,
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontFamily: kMachCodeFontFamily,
                              fontSize: 12,
                              height: 1.35,
                            ),
                            cursorColor: tokens.accent,
                            backgroundCursorColor: tokens.selectionBg,
                            cursorWidth: 7.0,
                            onSubmitted: (_) {
                              _historyIndex = -1;
                              widget.onSubmitCommand();
                              widget.inputFocusNode.requestFocus();
                              _scheduleScrollToBottom();
                            },
                          ),
                        ),
                      ],
                    ),
                  );
                }

                final Map<String, dynamic> ln = widget.lines[idx - 1];
                final String txt = (ln['text'] as String?) ?? '';
                final String stream = (ln['stream'] as String?) ?? 'stdout';
                final List<Map<String, dynamic>> links =
                    (ln['stackLinks'] as List<dynamic>? ?? const <dynamic>[])
                        .whereType<Map<String, dynamic>>()
                        .toList(growable: false);

                final Color lineColor = stream == 'stderr'
                    ? tokens.errorRed
                    : (stream == 'system' ? tokens.textSecondary : tokens.textPrimary);
                final bool isInputEcho = stream == 'input' || txt.startsWith('\$ ');

                return Padding(
                  padding: const EdgeInsets.symmetric(vertical: 1),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      SelectionArea(
                        child: Text(
                          txt,
                          softWrap: true,
                          style: TextStyle(
                            color: lineColor,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 12,
                            height: 1.35,
                            fontWeight: isInputEcho ? FontWeight.w600 : FontWeight.w400,
                            fontStyle: stream == 'system' ? FontStyle.italic : FontStyle.normal,
                          ),
                        ),
                      ),
                      if (links.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.only(top: 1, bottom: 2),
                          child: Wrap(
                            spacing: 10,
                            runSpacing: 2,
                            children: <Widget>[
                              for (final Map<String, dynamic> lk in links)
                                MouseRegion(
                                  cursor: SystemMouseCursors.click,
                                  child: InkWell(
                                    onTap: () => widget.onOpenStackLink(lk),
                                    child: Text(
                                      '↗ ${lk['path']}:${lk['line']}',
                                      style: TextStyle(
                                        color: tokens.accent,
                                        fontFamily: kMachCodeFontFamily,
                                        fontSize: 11,
                                        decoration: TextDecoration.underline,
                                        decorationColor: tokens.accent,
                                      ),
                                    ),
                                  ),
                                ),
                            ],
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
    );
  }
}

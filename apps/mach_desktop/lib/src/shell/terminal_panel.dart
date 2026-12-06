import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../theme/mach_tokens.dart';

/// Full-height integrated terminal emulator surface for Mach's bottom dock.
///
/// Renders a unified dark terminal screen (`tokens.canvasBg`) with natural
/// top-to-bottom wrapped scrollback, clickable Go/Dart stack links, an inline
/// shell prompt right after the last output line, click-anywhere focus,
/// `↑`/`↓` command history, `Ctrl+L` screen clear, and `Ctrl+C` interrupt.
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
    widget.inputFocusNode.onKeyEvent = _handlePromptKeyEvent;
    _scheduleScrollToBottom();
  }

  @override
  void didUpdateWidget(covariant MachTerminalPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.inputFocusNode != widget.inputFocusNode) {
      widget.inputFocusNode.onKeyEvent = _handlePromptKeyEvent;
    }
    if (widget.lines.length != oldWidget.lines.length) {
      _historyIndex = -1;
      _scheduleScrollToBottom();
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
      // If text is selected inside the prompt, let standard copy work; otherwise send ^C.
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

  String _promptDirLabel() {
    final String wd = widget.workingDir.trim();
    if (wd.isEmpty) return '~';
    final List<String> parts = wd.split(Platform.pathSeparator).where((String s) => s.isNotEmpty).toList();
    if (parts.isEmpty) return wd;
    return parts.last;
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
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
                // Row 0: subtle terminal session header line.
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

                // Final row: inline interactive shell prompt flowing right after the last output line.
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

                // Scrollback output rows (full wrapped lines + clickable Go/Dart stack links).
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
                                        fontSize: 11.5,
                                        decoration: TextDecoration.underline,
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

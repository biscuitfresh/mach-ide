import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:xterm/xterm.dart';

import '../theme/mach_tokens.dart';

final RegExp _sgrSequenceRe = RegExp(r'\x1b\[([0-9;:]*)m');
// `CSI <|=|>|? ... m` and `CSI ... <intermediate> m` are not SGR (e.g. XTMODKEYS
// `CSI > 4 ; 2 m`), but xterm 4.0.0 drops the prefix/intermediates and runs them
// through its SGR handler, turning `CSI > 4 m` into "underline on".
final RegExp _nonSgrCsiMRe = RegExp(r'\x1b\[(?:[<=>?][0-?]*|[0-?]*[ -/]+)m');
// Any CSI still missing its final byte (parameters/prefix 0x30-0x3F,
// intermediates 0x20-0x2F).
final RegExp _trailingIncompleteCsiRe = RegExp(r'\x1b(?:\[[ -?]*)?$');

/// Normalizes modern ECMA-48 / Kitty SGR escape sequences that `xterm` 4.0.0's
/// CSI parser mishandles (which otherwise causes stuck underlines across the
/// entire terminal in TUIs like Claude Code and Neovim):
/// - `CSI 4:0 m` (underline off) -> `CSI 24 m`
/// - `CSI 4:1..5 m` (styled underline) -> `CSI 4 m`
/// - `CSI 58;2;r;g;b m` / `CSI 58;5;n m` / `CSI 58:... m` / `CSI 59 m` -> stripped
/// - `CSI 38:2:... m` / `CSI 48:2:... m` / `38:5:n` -> standard semicolon form
/// - Leading/empty `;` SGR params (e.g. `CSI ;32 m`) -> explicit `0` reset
/// - Private-prefix / intermediate `CSI ... m` (XTMODKEYS `CSI > 4 ; 2 m`,
///   sent by Claude Code) -> stripped, since xterm would apply them as SGR 4
///
/// Returns `(normalizedChunk, carry)` where `carry` holds any incomplete
/// trailing `ESC`/`CSI` fragment to prepend to the next PTY chunk.
(String, String) normalizePtyEscapeSequences(String input, {String carry = ''}) {
  final String data = carry.isEmpty ? input : '$carry$input';
  if (data.isEmpty) return ('', '');

  String body = data;
  String nextCarry = '';
  final RegExpMatch? trailing = _trailingIncompleteCsiRe.firstMatch(data);
  if (trailing != null && data.length - trailing.start <= 64) {
    body = data.substring(0, trailing.start);
    nextCarry = data.substring(trailing.start);
  }
  if (body.isEmpty || !body.contains('\x1b[')) {
    return (body, nextCarry);
  }

  final String normalized = body.replaceAll(_nonSgrCsiMRe, '').replaceAllMapped(_sgrSequenceRe, (Match m) {
    final String raw = m.group(1) ?? '';
    if (raw.isEmpty) return '\x1b[0m';
    final List<String> parts = raw.split(';');
    final List<String> out = <String>[];

    for (int i = 0; i < parts.length; i++) {
      final String part = parts[i];
      if (part.isEmpty) {
        out.add('0');
        continue;
      }
      if (part.contains(':')) {
        final List<String> sub = part.split(':');
        final String head = sub[0];
        if (head == '4') {
          final String style = sub.length > 1 ? sub[1] : '';
          out.add(style == '0' ? '24' : '4');
        } else if (head == '38' || head == '48') {
          if (sub.length >= 3 && sub[1] == '5') {
            out.addAll(<String>[head, '5', sub[2]]);
          } else if (sub.length >= 6 && sub[1] == '2') {
            out.addAll(<String>[head, '2', sub[3], sub[4], sub[5]]);
          } else if (sub.length >= 5 && sub[1] == '2') {
            out.addAll(<String>[head, '2', sub[2], sub[3], sub[4]]);
          }
        } else if (head == '58') {
          // Strip underline color sub-parameters cleanly.
        }
        continue;
      }
      if (part == '58') {
        if (i + 1 < parts.length && parts[i + 1] == '5') {
          i += 2;
        } else if (i + 1 < parts.length && parts[i + 1] == '2') {
          i += 4;
        }
        continue;
      }
      if (part == '59') {
        continue;
      }
      out.add(part);
    }

    if (out.isEmpty) {
      return '';
    }
    return '\x1b[${out.join(';')}m';
  });

  return (normalized, nextCarry);
}

/// Mouse reporter replacing xterm 4.0.0's `defaultMouseHandler`, which encodes
/// the wheel as button codes 68/69 (`64 + 4`/`64 + 5`) instead of 64/65. In
/// the SGR/X10 protocols bit 2 is the Shift modifier, so fullscreen TUIs (Claude
/// Code `tui: fullscreen`, Neovim, less) saw Shift+wheel and ignored it, leaving
/// alternate-screen history unscrollable. Its X10/UTF-8 encoding also reported
/// the row one too low; both are corrected here.
class MachTerminalMouseHandler implements TerminalMouseHandler {
  const MachTerminalMouseHandler();

  static int _buttonCode(TerminalMouseButton button) {
    switch (button) {
      case TerminalMouseButton.left:
        return 0;
      case TerminalMouseButton.middle:
        return 1;
      case TerminalMouseButton.right:
        return 2;
      case TerminalMouseButton.wheelUp:
        return 64;
      case TerminalMouseButton.wheelDown:
        return 65;
      case TerminalMouseButton.wheelLeft:
        return 66;
      case TerminalMouseButton.wheelRight:
        return 67;
    }
  }

  @override
  String? call(TerminalMouseEvent event) {
    final TerminalMouseButton button = event.button;
    final bool isUp = event.buttonState == TerminalMouseButtonState.up;
    switch (event.state.mouseMode) {
      case MouseMode.none:
        return null;
      case MouseMode.clickOnly:
        // X10 compatibility: only presses of the three primary buttons.
        if (isUp || button.isWheel) return null;
      case MouseMode.upDownScroll:
      case MouseMode.upDownScrollDrag:
      case MouseMode.upDownScrollMove:
        // The wheel has no release event.
        if (isUp && button.isWheel) return null;
    }

    final int code = _buttonCode(button);
    final int x = event.position.x + 1;
    final int y = event.position.y + 1;
    switch (event.state.mouseReportMode) {
      case MouseReportMode.sgr:
        return '\x1b[<$code;$x;$y${isUp ? 'm' : 'M'}';
      case MouseReportMode.urxvt:
        return '\x1b[${32 + (isUp ? 3 : code)};$x;${y}M';
      case MouseReportMode.normal:
      case MouseReportMode.utf:
        final int limit = event.state.mouseReportMode == MouseReportMode.normal ? 223 : 2015;
        String coord(int v) => v > limit ? '\x00' : String.fromCharCode(32 + v);
        return '\x1b[M${String.fromCharCode(32 + (isUp ? 3 : code))}${coord(x)}${coord(y)}';
    }
  }
}

/// State for one independent integrated terminal tab/session (its own live OS
/// PTY, xterm screen buffer, scrollback, focus node, and working directory).
class TerminalTabSession {
  TerminalTabSession({
    required this.localId,
    required this.title,
    this.sessionId = '',
    this.shell = 'sh',
    this.workingDir = '',
    this.running = true,
    this.isPty = false,
    this.clearSince = 0,
    this.rawOffset = 0,
    this.pollInFlight = false,
    this.lastCols = 120,
    this.lastRows = 24,
    this.ptyTerminal,
  });

  final String localId;
  String title;
  String sessionId;
  String shell;
  String workingDir;
  bool running;
  bool isPty;
  int clearSince;
  int rawOffset;
  String sgrCarry = '';
  bool pollInFlight;
  int lastCols;
  int lastRows;
  Terminal? ptyTerminal;
  final TerminalController ptyController = TerminalController();
  final ScrollController scrollController = ScrollController();
  final TextEditingController inputController = TextEditingController();
  final FocusNode focusNode = FocusNode();
  final List<String> history = <String>[];
  List<Map<String, dynamic>> lines = const <Map<String, dynamic>>[];

  void dispose() {
    ptyController.dispose();
    scrollController.dispose();
    inputController.dispose();
    focusNode.dispose();
  }
}

class _MachTerminalStyle extends TerminalStyle {
  const _MachTerminalStyle({
    super.fontSize,
    super.height,
    super.fontFamily,
    super.fontFamilyFallback,
    this.fontLigatures = false,
  });

  final bool fontLigatures;

  @override
  TextStyle toTextStyle({
    Color? color,
    Color? backgroundColor,
    bool bold = false,
    bool italic = false,
    bool underline = false,
  }) {
    return super
        .toTextStyle(
          color: color,
          backgroundColor: backgroundColor,
          bold: bold,
          italic: italic,
          underline: underline,
        )
        .copyWith(fontFeatures: machCodeFontFeatures(ligatures: fontLigatures));
  }
}

/// Full-height multi-tab integrated terminal emulator surface for Mach's bottom dock.
///
/// Supports multiple concurrent live PTY shells via a compact tab strip (`+` to
/// open a new terminal, `×` to close one). Each PTY tab renders a full
/// VT100/xterm-256color/truecolor terminal emulator (`TerminalView`) alongside
/// clickable Go/Dart/Java stack links.
class MachTerminalPanel extends StatefulWidget {
  const MachTerminalPanel({
    super.key,
    required this.tabs,
    required this.activeIndex,
    this.splitIndex,
    this.fontLigatures = false,
    this.fontSize = 13.5,
    this.uiFontSize = 14.0,
    required this.onSelectTab,
    required this.onNewTab,
    required this.onCloseTab,
    this.onSplitTerminal,
    this.onCloseSplitTerminal,
    required this.onSubmitCommand,
    required this.onOpenStackLink,
    required this.onClear,
    required this.onInterrupt,
    required this.onRestart,
  });

  final List<TerminalTabSession> tabs;
  final int activeIndex;
  final int? splitIndex;
  final bool fontLigatures;
  final double fontSize;
  final double uiFontSize;
  final ValueChanged<int> onSelectTab;
  final VoidCallback onNewTab;
  final ValueChanged<int> onCloseTab;
  final VoidCallback? onSplitTerminal;
  final VoidCallback? onCloseSplitTerminal;
  final VoidCallback onSubmitCommand;
  final ValueChanged<Map<String, dynamic>> onOpenStackLink;
  final VoidCallback onClear;
  final VoidCallback onInterrupt;
  final VoidCallback onRestart;

  @override
  State<MachTerminalPanel> createState() => _MachTerminalPanelState();
}

class _MachTerminalPanelState extends State<MachTerminalPanel> {
  final TextEditingController _findController = TextEditingController();
  final FocusNode _findFocus = FocusNode();
  bool _findOpen = false;
  List<int> _findMatchRows = const <int>[];
  int _findCurrentIdx = 0;
  int _historyIndex = -1; // -1 = editing new command
  String _draftCommand = '';
  FocusNode? _boundPromptFocus;

  TerminalTabSession? get _activeTab {
    if (widget.tabs.isEmpty) return null;
    final int idx = widget.activeIndex.clamp(0, widget.tabs.length - 1);
    return widget.tabs[idx];
  }

  TerminalTabSession? get _splitTab {
    final int? si = widget.splitIndex;
    if (si == null || si < 0 || si >= widget.tabs.length) return null;
    if (si == widget.activeIndex) return null;
    return widget.tabs[si];
  }

  void _runTerminalFind(String rawQuery) {
    final String q = rawQuery.trim().toLowerCase();
    final TerminalTabSession? tab = _activeTab;
    if (q.isEmpty || tab == null) {
      setState(() {
        _findMatchRows = const <int>[];
        _findCurrentIdx = 0;
      });
      return;
    }
    final List<int> hits = <int>[];
    if (tab.isPty && tab.ptyTerminal != null) {
      final buffer = tab.ptyTerminal!.buffer;
      for (int row = 0; row < buffer.lines.length; row++) {
        final String text = buffer.lines[row].getText().toLowerCase();
        if (text.contains(q)) {
          hits.add(row);
        }
      }
    } else {
      for (int i = 0; i < tab.lines.length; i++) {
        final String text = ((tab.lines[i]['text'] as String?) ?? '').toLowerCase();
        if (text.contains(q)) {
          hits.add(i);
        }
      }
    }
    setState(() {
      _findMatchRows = hits;
      _findCurrentIdx = hits.isEmpty ? 0 : hits.length - 1;
    });
  }

  void _stepTerminalFind(int delta) {
    if (_findMatchRows.isEmpty) return;
    setState(() {
      _findCurrentIdx =
          (_findCurrentIdx + delta + _findMatchRows.length) % _findMatchRows.length;
    });
  }

  @override
  void initState() {
    super.initState();
    _syncFocusHandler();
    _scheduleScrollToBottom();
  }

  @override
  void didUpdateWidget(covariant MachTerminalPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    _syncFocusHandler();
    final TerminalTabSession? cur = _activeTab;
    if (cur != null && !cur.isPty) {
      _scheduleScrollToBottom();
    }
  }

  void _syncFocusHandler() {
    final TerminalTabSession? tab = _activeTab;
    final FocusNode? target = (tab != null && !tab.isPty) ? tab.focusNode : null;
    if (_boundPromptFocus != null && _boundPromptFocus != target) {
      if (_boundPromptFocus!.onKeyEvent == _handlePromptKeyEvent) {
        _boundPromptFocus!.onKeyEvent = null;
      }
      _boundPromptFocus = null;
    }
    if (target != null) {
      target.onKeyEvent = _handlePromptKeyEvent;
      _boundPromptFocus = target;
    }
  }

  @override
  void dispose() {
    if (_boundPromptFocus != null && _boundPromptFocus!.onKeyEvent == _handlePromptKeyEvent) {
      _boundPromptFocus!.onKeyEvent = null;
    }
    _findController.dispose();
    _findFocus.dispose();
    super.dispose();
  }

  void _scheduleScrollToBottom() {
    final TerminalTabSession? tab = _activeTab;
    if (tab == null || tab.isPty) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !tab.scrollController.hasClients) return;
      final double maxExtent = tab.scrollController.position.maxScrollExtent;
      if (maxExtent > 0) {
        tab.scrollController.jumpTo(maxExtent);
      }
    });
  }

  void _setPromptText(TerminalTabSession tab, String value) {
    tab.inputController.value = TextEditingValue(
      text: value,
      selection: TextSelection.collapsed(offset: value.length),
    );
  }

  KeyEventResult _handlePromptKeyEvent(FocusNode node, KeyEvent event) {
    final TerminalTabSession? tab = _activeTab;
    if (tab == null || (event is! KeyDownEvent && event is! KeyRepeatEvent)) {
      return KeyEventResult.ignored;
    }
    final LogicalKeyboardKey key = event.logicalKey;
    final bool ctrl = HardwareKeyboard.instance.isControlPressed ||
        HardwareKeyboard.instance.isMetaPressed;

    if (key == LogicalKeyboardKey.escape) {
      tab.focusNode.unfocus();
      return KeyEventResult.handled;
    }
    if (ctrl && key == LogicalKeyboardKey.keyL) {
      widget.onClear();
      return KeyEventResult.handled;
    }
    if (ctrl && key == LogicalKeyboardKey.keyC) {
      if (tab.inputController.selection.isCollapsed) {
        _historyIndex = -1;
        widget.onInterrupt();
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    if (!ctrl && key == LogicalKeyboardKey.arrowUp) {
      if (tab.history.isEmpty) return KeyEventResult.handled;
      if (_historyIndex == -1) {
        _draftCommand = tab.inputController.text;
        _historyIndex = tab.history.length - 1;
      } else if (_historyIndex > 0) {
        _historyIndex--;
      }
      _setPromptText(tab, tab.history[_historyIndex]);
      return KeyEventResult.handled;
    }
    if (!ctrl && key == LogicalKeyboardKey.arrowDown) {
      if (_historyIndex == -1) return KeyEventResult.handled;
      if (_historyIndex < tab.history.length - 1) {
        _historyIndex++;
        _setPromptText(tab, tab.history[_historyIndex]);
      } else {
        _historyIndex = -1;
        _setPromptText(tab, _draftCommand);
      }
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _copyPtySelection(TerminalTabSession tab) async {
    final Terminal? term = tab.ptyTerminal;
    if (term == null) return;
    final BufferRange? sel = tab.ptyController.selection;
    if (sel == null) return;
    final String text = term.buffer.getText(sel);
    if (text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: text));
    tab.ptyController.clearSelection();
  }

  Future<void> _pasteIntoPty(TerminalTabSession tab) async {
    final Terminal? term = tab.ptyTerminal;
    if (term == null) return;
    final ClipboardData? data = await Clipboard.getData(Clipboard.kTextPlain);
    final String text = data?.text ?? '';
    if (text.isNotEmpty) {
      term.paste(text);
    }
  }

  KeyEventResult _handlePtyKeyEvent(TerminalTabSession tab, FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) {
      return KeyEventResult.ignored;
    }
    final LogicalKeyboardKey key = event.logicalKey;
    final bool ctrl = HardwareKeyboard.instance.isControlPressed;
    final bool meta = HardwareKeyboard.instance.isMetaPressed;
    final bool shift = HardwareKeyboard.instance.isShiftPressed;

    // Ctrl+Shift+Escape releases terminal focus cleanly (plain Escape goes to vim/claude!).
    if (key == LogicalKeyboardKey.escape && ctrl && shift) {
      tab.focusNode.unfocus();
      return KeyEventResult.handled;
    }
    // Ctrl+Shift+T opens a new terminal tab.
    if (key == LogicalKeyboardKey.keyT && (ctrl || meta) && shift) {
      widget.onNewTab();
      return KeyEventResult.handled;
    }
    // Ctrl+Shift+C / Cmd+C copies active selection.
    if (key == LogicalKeyboardKey.keyC && ((ctrl && shift) || meta)) {
      _copyPtySelection(tab);
      return KeyEventResult.handled;
    }
    // Ctrl+C copies if text is selected; otherwise lets xterm send SIGINT (\x03) to the PTY.
    if (key == LogicalKeyboardKey.keyC && ctrl && !shift && !meta) {
      if (tab.ptyController.selection != null) {
        _copyPtySelection(tab);
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    }
    // Ctrl+Shift+V / Cmd+V pastes into the PTY (supports bracketed paste).
    if (key == LogicalKeyboardKey.keyV && ((ctrl && shift) || meta)) {
      _pasteIntoPty(tab);
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<void> _showPtyContextMenu(TerminalTabSession tab, Offset globalPos) async {
    final MachTokens tokens = MachTokens.of(context);
    final RenderBox? overlay = Overlay.of(context).context.findRenderObject() as RenderBox?;
    if (overlay == null) return;
    final bool hasSel = tab.ptyController.selection != null;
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
          value: 'newTab',
          child: Text('New Terminal  (Ctrl+Shift+T)', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'clear',
          child: Text('Clear Terminal', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
        PopupMenuItem<String>(
          value: 'restart',
          child: Text('Restart Shell', style: TextStyle(color: tokens.textPrimary, fontSize: 12)),
        ),
      ],
    );
    if (!mounted || action == null) return;
    switch (action) {
      case 'copy':
        await _copyPtySelection(tab);
      case 'paste':
        await _pasteIntoPty(tab);
      case 'newTab':
        widget.onNewTab();
      case 'clear':
        widget.onClear();
      case 'restart':
        widget.onRestart();
    }
  }

  TerminalTheme _buildXtermTheme(MachTokens tokens) {
    // xterm's RenderTerminal paints selection and block-cursor overlays ON TOP
    // of rendered glyphs, so both MUST be translucent to keep selected text legible.
    return TerminalTheme(
      cursor: tokens.accent.withValues(alpha: 0.72),
      selection: tokens.accent.withValues(alpha: 0.34),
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
      searchHitBackground: tokens.accent.withValues(alpha: 0.30),
      searchHitBackgroundCurrent: tokens.accent.withValues(alpha: 0.55),
      searchHitForeground: tokens.textPrimary,
    );
  }

  List<Map<String, dynamic>> _recentStackLinks(TerminalTabSession tab) {
    final List<Map<String, dynamic>> out = <Map<String, dynamic>>[];
    final Set<String> seen = <String>{};
    for (int i = tab.lines.length - 1; i >= 0 && out.length < 5; i--) {
      final List<dynamic> links =
          tab.lines[i]['stackLinks'] as List<dynamic>? ?? const <dynamic>[];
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

  String _promptDirLabel(String workingDir) {
    final String wd = workingDir.trim();
    if (wd.isEmpty) return '~';
    final List<String> parts =
        wd.split(Platform.pathSeparator).where((String s) => s.isNotEmpty).toList();
    if (parts.isEmpty) return wd;
    return parts.last;
  }

  Widget _buildTabStrip(MachTokens tokens) {
    final double tabFontSize = (widget.uiFontSize - 1.5).clamp(11.0, 18.0);
    return Container(
      key: const Key('mach_terminal_tab_strip'),
      height: 28,
      margin: const EdgeInsets.only(bottom: 4),
      child: Row(
        children: <Widget>[
          Expanded(
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              itemCount: widget.tabs.length,
              separatorBuilder: (BuildContext _, int _) => const SizedBox(width: 4),
              itemBuilder: (BuildContext ctx, int i) {
                final TerminalTabSession tab = widget.tabs[i];
                final bool selected = i == widget.activeIndex;
                return InkWell(
                  key: Key('mach_terminal_tab_$i'),
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
                  onTap: () {
                    _historyIndex = -1;
                    widget.onSelectTab(i);
                  },
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 3),
                    decoration: BoxDecoration(
                      color: selected ? tokens.selectionBg : Colors.transparent,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
                      border: selected
                          ? Border.all(color: tokens.accent.withValues(alpha: 0.45))
                          : Border.all(color: Colors.transparent),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        Container(
                          width: 6,
                          height: 6,
                          decoration: BoxDecoration(
                            color: tab.running ? tokens.runGreen : tokens.errorRed,
                            shape: BoxShape.circle,
                          ),
                        ),
                        const SizedBox(width: 6),
                        Text(
                          tab.title,
                          style: TextStyle(
                            color: selected ? tokens.textPrimary : tokens.textSecondary,
                            fontSize: tabFontSize,
                            fontWeight: selected ? FontWeight.w600 : FontWeight.w400,
                          ),
                        ),
                        const SizedBox(width: 6),
                        InkWell(
                          key: Key('mach_terminal_tab_close_$i'),
                          borderRadius: BorderRadius.circular(3),
                          onTap: () => widget.onCloseTab(i),
                          child: Icon(
                            Icons.close,
                            size: 13,
                            color: tokens.textSecondary,
                          ),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
          ),
          const SizedBox(width: 4),
          Tooltip(
            message: 'Find in Terminal (Ctrl+Shift+F)',
            child: InkWell(
              key: const Key('mach_terminal_find_toggle_btn'),
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              onTap: () {
                setState(() => _findOpen = !_findOpen);
                if (_findOpen) {
                  _findFocus.requestFocus();
                  _runTerminalFind(_findController.text);
                }
              },
              child: Container(
                width: 24,
                height: 24,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: _findOpen ? tokens.selectionBg : tokens.canvasBg,
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  border: Border.all(
                    color: _findOpen ? tokens.accent : tokens.borderSubtle,
                  ),
                ),
                child: Icon(Icons.search, size: 13, color: tokens.textPrimary),
              ),
            ),
          ),
          if (widget.onSplitTerminal != null) ...<Widget>[
            const SizedBox(width: 4),
            Tooltip(
              message: _splitTab != null ? 'Close Split Terminal' : 'Split Terminal Side-by-Side',
              child: InkWell(
                key: const Key('mach_terminal_split_btn'),
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                onTap: _splitTab != null
                    ? widget.onCloseSplitTerminal
                    : widget.onSplitTerminal,
                child: Container(
                  width: 24,
                  height: 24,
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    color: _splitTab != null ? tokens.selectionBg : tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: Border.all(
                      color: _splitTab != null ? tokens.accent : tokens.borderSubtle,
                    ),
                  ),
                  child: Icon(
                    Icons.vertical_split,
                    size: 13,
                    color: _splitTab != null ? tokens.accent : tokens.textPrimary,
                  ),
                ),
              ),
            ),
          ],
          const SizedBox(width: 4),
          Tooltip(
            message: 'New Terminal (Ctrl+Shift+T)',
            child: InkWell(
              key: const Key('mach_terminal_new_tab_btn'),
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              onTap: widget.onNewTab,
              child: Container(
                width: 24,
                height: 24,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: tokens.canvasBg,
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  border: Border.all(color: tokens.borderSubtle),
                ),
                child: Icon(Icons.add, size: 14, color: tokens.accent),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildPtyTerminal(MachTokens tokens, TerminalTabSession tab) {
    final Terminal term = tab.ptyTerminal!;
    final List<Map<String, dynamic>> recentLinks = _recentStackLinks(tab);

    return Container(
      key: const Key('mach_terminal_screen'),
      decoration: BoxDecoration(
        color: tokens.canvasBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(
          color: tab.focusNode.hasFocus ? tokens.accent : tokens.borderSubtle,
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Expanded(
            child: ClipRRect(
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              child: KeyedSubtree(
                key: Key('mach_xterm_view_${tab.localId}'),
                child: TerminalView(
                  term,
                  key: const Key('mach_xterm_view'),
                  controller: tab.ptyController,
                  focusNode: tab.focusNode,
                  autofocus: true,
                  autoResize: true,
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                  theme: _buildXtermTheme(tokens),
                  textStyle: _MachTerminalStyle(
                    fontFamily: kMachCodeFontFamily,
                    fontFamilyFallback: kMachCodeFontFallback,
                    fontSize: widget.fontSize,
                    height: 1.32,
                    fontLigatures: widget.fontLigatures,
                  ),
                  keyboardAppearance: tokens.brightness,
                  onKeyEvent: (FocusNode node, KeyEvent event) =>
                      _handlePtyKeyEvent(tab, node, event),
                  onSecondaryTapDown: (TapDownDetails details, CellOffset _) {
                    _showPtyContextMenu(tab, details.globalPosition);
                  },
                ),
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

  Widget _buildPipeTerminal(MachTokens tokens, TerminalTabSession tab) {
    final String dirLabel = _promptDirLabel(tab.workingDir);
    final String shellLabel = tab.shell.isEmpty ? 'sh' : tab.shell;
    final String banner = tab.workingDir.isEmpty
        ? '$shellLabel · interactive terminal'
        : '$shellLabel — ${tab.workingDir}';

    return MouseRegion(
      cursor: SystemMouseCursors.text,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () {
          tab.focusNode.requestFocus();
          _scheduleScrollToBottom();
        },
        child: Container(
          key: const Key('mach_terminal_screen'),
          decoration: BoxDecoration(
            color: tokens.canvasBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(
              color: tab.focusNode.hasFocus ? tokens.accent : tokens.borderSubtle,
            ),
          ),
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
          child: Scrollbar(
            controller: tab.scrollController,
            child: ListView.builder(
              controller: tab.scrollController,
              itemCount: tab.lines.length + 2,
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

                if (idx == tab.lines.length + 1) {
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
                            color: tab.running ? tokens.runGreen : tokens.errorRed,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        Expanded(
                          child: EditableText(
                            controller: tab.inputController,
                            focusNode: tab.focusNode,
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontFamily: kMachCodeFontFamily,
                              fontFeatures:
                                  machCodeFontFeatures(ligatures: widget.fontLigatures),
                              fontSize: widget.fontSize,
                              height: 1.35,
                            ),
                            cursorColor: tokens.accent,
                            backgroundCursorColor: tokens.selectionBg,
                            cursorWidth: 7.0,
                            onSubmitted: (_) {
                              _historyIndex = -1;
                              widget.onSubmitCommand();
                              tab.focusNode.requestFocus();
                              _scheduleScrollToBottom();
                            },
                          ),
                        ),
                      ],
                    ),
                  );
                }

                final Map<String, dynamic> ln = tab.lines[idx - 1];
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
                            fontFeatures:
                                machCodeFontFeatures(ligatures: widget.fontLigatures),
                            fontSize: widget.fontSize,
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

  Widget _buildFindBar(MachTokens tokens) {
    final String countLabel = _findController.text.trim().isEmpty
        ? ''
        : (_findMatchRows.isEmpty
            ? '0 matches'
            : '${_findCurrentIdx + 1}/${_findMatchRows.length} (line ${_findMatchRows[_findCurrentIdx] + 1})');
    return Container(
      key: const Key('mach_terminal_find_bar'),
      height: 28,
      margin: const EdgeInsets.only(bottom: 4),
      padding: const EdgeInsets.symmetric(horizontal: 8),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Row(
        children: <Widget>[
          Icon(Icons.search, size: 13, color: tokens.textSecondary),
          const SizedBox(width: 6),
          Expanded(
            child: TextField(
              key: const Key('mach_terminal_find_input'),
              controller: _findController,
              focusNode: _findFocus,
              onChanged: _runTerminalFind,
              onSubmitted: (_) => _stepTerminalFind(1),
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 11.5,
                fontFamily: kMachCodeFontFamily,
                fontFamilyFallback: kMachCodeFontFallback,
              ),
              decoration: InputDecoration(
                isDense: true,
                border: InputBorder.none,
                hintText: 'Find in terminal output…',
                hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
              ),
            ),
          ),
          if (countLabel.isNotEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 6),
              child: Text(
                countLabel,
                style: TextStyle(
                  color: _findMatchRows.isEmpty ? tokens.errorRed : tokens.textSecondary,
                  fontSize: 10.5,
                  fontFamily: kMachCodeFontFamily,
                  fontFamilyFallback: kMachCodeFontFallback,
                ),
              ),
            ),
          InkWell(
            key: const Key('mach_terminal_find_prev'),
            onTap: () => _stepTerminalFind(-1),
            child: Icon(Icons.keyboard_arrow_up, size: 15, color: tokens.textSecondary),
          ),
          InkWell(
            key: const Key('mach_terminal_find_next'),
            onTap: () => _stepTerminalFind(1),
            child: Icon(Icons.keyboard_arrow_down, size: 15, color: tokens.textSecondary),
          ),
          const SizedBox(width: 4),
          InkWell(
            key: const Key('mach_terminal_find_close'),
            onTap: () => setState(() => _findOpen = false),
            child: Icon(Icons.close, size: 14, color: tokens.textSecondary),
          ),
        ],
      ),
    );
  }

  Widget _buildSingleTerminalBody(MachTokens tokens, TerminalTabSession tab) {
    return tab.isPty && tab.ptyTerminal != null
        ? _buildPtyTerminal(tokens, tab)
        : _buildPipeTerminal(tokens, tab);
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final TerminalTabSession? tab = _activeTab;
    final TerminalTabSession? splitTab = _splitTab;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        _buildTabStrip(tokens),
        if (_findOpen) _buildFindBar(tokens),
        Expanded(
          child: tab == null
              ? Container(
                  key: const Key('mach_terminal_empty'),
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: Border.all(color: tokens.borderSubtle),
                  ),
                  child: OutlinedButton.icon(
                    style: OutlinedButton.styleFrom(
                      foregroundColor: tokens.accent,
                      side: BorderSide(color: tokens.borderSubtle),
                    ),
                    onPressed: widget.onNewTab,
                    icon: const Icon(Icons.add, size: 15),
                    label: const Text('New Terminal'),
                  ),
                )
              : (splitTab != null
                  ? Row(
                      key: const Key('mach_terminal_split_view'),
                      children: <Widget>[
                        Expanded(child: _buildSingleTerminalBody(tokens, tab)),
                        Container(width: 4, color: Colors.transparent),
                        Expanded(child: _buildSingleTerminalBody(tokens, splitTab)),
                      ],
                    )
                  : _buildSingleTerminalBody(tokens, tab)),
        ),
      ],
    );
  }
}

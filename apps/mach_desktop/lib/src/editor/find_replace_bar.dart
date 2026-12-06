import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../theme/mach_tokens.dart';

/// Compact inline Find & Replace bar (`Ctrl+F` / `Ctrl+H`) anchored at the top
/// of the editor viewport. Never mounts when hidden so idle shells mount zero
/// `TextField` widgets; `Esc` closes cleanly with zero focus traps.
class FindReplaceBar extends StatelessWidget {
  const FindReplaceBar({
    super.key,
    required this.findController,
    required this.replaceController,
    required this.findFocusNode,
    required this.showReplace,
    required this.caseSensitive,
    required this.wholeWord,
    required this.useRegex,
    required this.matchCount,
    required this.activeMatchIndex,
    required this.errorText,
    required this.onQueryChanged,
    required this.onToggleReplace,
    required this.onToggleCase,
    required this.onToggleWholeWord,
    required this.onToggleRegex,
    required this.onNextMatch,
    required this.onPrevMatch,
    required this.onReplaceOne,
    required this.onReplaceAll,
    required this.onClose,
  });

  final TextEditingController findController;
  final TextEditingController replaceController;
  final FocusNode findFocusNode;
  final bool showReplace;
  final bool caseSensitive;
  final bool wholeWord;
  final bool useRegex;
  final int matchCount;
  final int activeMatchIndex;
  final String errorText;
  final ValueChanged<String> onQueryChanged;
  final VoidCallback onToggleReplace;
  final VoidCallback onToggleCase;
  final VoidCallback onToggleWholeWord;
  final VoidCallback onToggleRegex;
  final VoidCallback onNextMatch;
  final VoidCallback onPrevMatch;
  final VoidCallback onReplaceOne;
  final VoidCallback onReplaceAll;
  final VoidCallback onClose;

  Widget _togglePill({
    required MachTokens tokens,
    required String label,
    required String tooltip,
    required bool active,
    required VoidCallback onTap,
  }) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(4),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 3),
          decoration: BoxDecoration(
            color: active ? tokens.selectionBg : Colors.transparent,
            borderRadius: BorderRadius.circular(4),
            border: Border.all(color: active ? tokens.accent : tokens.borderSubtle),
          ),
          child: Text(
            label,
            style: TextStyle(
              color: active ? tokens.textPrimary : tokens.textSecondary,
              fontSize: 11,
              fontFamily: kMachCodeFontFamily,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final ButtonStyle compactIcon = IconButton.styleFrom(
      minimumSize: const Size(24, 24),
      padding: EdgeInsets.zero,
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    );
    final String counterText = errorText.isNotEmpty
        ? errorText
        : (findController.text.isEmpty
            ? ''
            : (matchCount == 0
                ? '0 / 0'
                : '${(activeMatchIndex % matchCount) + 1} / $matchCount'));

    return CallbackShortcuts(
      bindings: <ShortcutActivator, VoidCallback>{
        const SingleActivator(LogicalKeyboardKey.escape): onClose,
        const SingleActivator(LogicalKeyboardKey.f3): onNextMatch,
        const SingleActivator(LogicalKeyboardKey.f3, shift: true): onPrevMatch,
      },
      child: Container(
        margin: const EdgeInsets.fromLTRB(4, 0, 4, 4),
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
        decoration: BoxDecoration(
          color: tokens.panelBg,
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Row(
              children: <Widget>[
                IconButton(
                  style: compactIcon,
                  tooltip: showReplace ? 'Hide Replace' : 'Show Replace (Ctrl+H)',
                  icon: Icon(
                    showReplace ? Icons.keyboard_arrow_down : Icons.keyboard_arrow_right,
                    size: 16,
                    color: tokens.textSecondary,
                  ),
                  onPressed: onToggleReplace,
                ),
                const SizedBox(width: 4),
                Expanded(
                  child: SizedBox(
                    height: 26,
                    child: TextField(
                      key: const Key('mach_find_input'),
                      controller: findController,
                      focusNode: findFocusNode,
                      onChanged: onQueryChanged,
                      onSubmitted: (_) => onNextMatch(),
                      style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                      decoration: InputDecoration(
                        isDense: true,
                        contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                        hintText: 'Find in file…',
                        hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                        filled: true,
                        fillColor: tokens.canvasBg,
                        border: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(4),
                          borderSide: BorderSide(color: tokens.borderSubtle),
                        ),
                        enabledBorder: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(4),
                          borderSide: BorderSide(color: tokens.borderSubtle),
                        ),
                        focusedBorder: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(4),
                          borderSide: BorderSide(color: tokens.accent),
                        ),
                      ),
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                _togglePill(
                  tokens: tokens,
                  label: 'Aa',
                  tooltip: 'Match Case',
                  active: caseSensitive,
                  onTap: onToggleCase,
                ),
                const SizedBox(width: 4),
                _togglePill(
                  tokens: tokens,
                  label: 'W',
                  tooltip: 'Whole Word',
                  active: wholeWord,
                  onTap: onToggleWholeWord,
                ),
                const SizedBox(width: 4),
                _togglePill(
                  tokens: tokens,
                  label: '.*',
                  tooltip: 'Regular Expression',
                  active: useRegex,
                  onTap: onToggleRegex,
                ),
                if (counterText.isNotEmpty) ...<Widget>[
                  const SizedBox(width: 8),
                  Text(
                    counterText,
                    style: TextStyle(
                      color: errorText.isNotEmpty ? tokens.errorRed : tokens.textSecondary,
                      fontSize: 11,
                      fontFamily: kMachCodeFontFamily,
                    ),
                  ),
                ],
                const SizedBox(width: 4),
                IconButton(
                  style: compactIcon,
                  tooltip: 'Previous Match (Shift+F3)',
                  icon: Icon(Icons.arrow_upward, size: 14, color: tokens.textSecondary),
                  onPressed: matchCount > 0 ? onPrevMatch : null,
                ),
                IconButton(
                  style: compactIcon,
                  tooltip: 'Next Match (F3)',
                  icon: Icon(Icons.arrow_downward, size: 14, color: tokens.textSecondary),
                  onPressed: matchCount > 0 ? onNextMatch : null,
                ),
                IconButton(
                  style: compactIcon,
                  tooltip: 'Close Find Bar (Esc)',
                  icon: Icon(Icons.close, size: 14, color: tokens.textSecondary),
                  onPressed: onClose,
                ),
              ],
            ),
            if (showReplace) ...<Widget>[
              const SizedBox(height: 5),
              Row(
                children: <Widget>[
                  const SizedBox(width: 28),
                  Expanded(
                    child: SizedBox(
                      height: 26,
                      child: TextField(
                        key: const Key('mach_replace_input'),
                        controller: replaceController,
                        onSubmitted: (_) => onReplaceOne(),
                        style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                        decoration: InputDecoration(
                          isDense: true,
                          contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                          hintText: 'Replace with…',
                          hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                          filled: true,
                          fillColor: tokens.canvasBg,
                          border: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(4),
                            borderSide: BorderSide(color: tokens.borderSubtle),
                          ),
                          enabledBorder: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(4),
                            borderSide: BorderSide(color: tokens.borderSubtle),
                          ),
                          focusedBorder: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(4),
                            borderSide: BorderSide(color: tokens.accent),
                          ),
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 6),
                  TextButton(
                    onPressed: matchCount > 0 ? onReplaceOne : null,
                    style: TextButton.styleFrom(
                      foregroundColor: tokens.textPrimary,
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                      minimumSize: Size.zero,
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    ),
                    child: const Text('Replace', style: TextStyle(fontSize: 11)),
                  ),
                  const SizedBox(width: 4),
                  TextButton(
                    onPressed: matchCount > 0 ? onReplaceAll : null,
                    style: TextButton.styleFrom(
                      foregroundColor: tokens.accent,
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                      minimumSize: Size.zero,
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    ),
                    child: const Text('Replace All', style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600)),
                  ),
                ],
              ),
            ],
          ],
        ),
      ),
    );
  }
}

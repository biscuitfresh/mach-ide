import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Selection returned when the user picks a match inside [FindInFilesDialog].
class FindInFilesJumpTarget {
  const FindInFilesJumpTarget({
    required this.path,
    required this.line,
    required this.col,
  });

  final String path;
  final int line; // 1-based
  final int col; // 1-based
}

/// Workspace-wide Find in Files dialog (`Ctrl+Shift+F`) backed by Mach's L2
/// trigram-accelerated `navigate.findInFiles` Engine command.
class FindInFilesDialog extends StatefulWidget {
  const FindInFilesDialog({
    super.key,
    required this.client,
    this.workspaceRoot = '',
    this.initialQuery = '',
  });

  final MachEngineClient client;
  final String workspaceRoot;
  final String initialQuery;

  @override
  State<FindInFilesDialog> createState() => _FindInFilesDialogState();
}

class _FindInFilesDialogState extends State<FindInFilesDialog> {
  final TextEditingController _queryController = TextEditingController();
  final FocusNode _queryFocus = FocusNode();
  Timer? _debounce;

  bool _caseSensitive = false;
  bool _searching = false;
  String? _error;
  List<Map<String, dynamic>> _matches = const <Map<String, dynamic>>[];
  int _selectedIndex = 0;

  @override
  void initState() {
    super.initState();
    _queryController.text = widget.initialQuery;
    if (widget.initialQuery.trim().isNotEmpty) {
      Future<void>.microtask(_runSearch);
    }
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _queryController.dispose();
    _queryFocus.dispose();
    super.dispose();
  }

  void _scheduleSearch() {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 120), _runSearch);
  }

  Future<void> _runSearch() async {
    final String query = _queryController.text.trim();
    if (query.isEmpty) {
      if (mounted) {
        setState(() {
          _matches = const <Map<String, dynamic>>[];
          _selectedIndex = 0;
          _error = null;
          _searching = false;
        });
      }
      return;
    }
    setState(() {
      _searching = true;
      _error = null;
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'navigate.findInFiles',
        <String, dynamic>{
          'query': query,
          'caseSensitive': _caseSensitive,
          'limit': 150,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> found =
            (raw['matches'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        setState(() {
          _matches = found;
          _selectedIndex = 0;
          _searching = false;
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _error = err.toString();
          _searching = false;
        });
      }
    }
  }

  void _jumpToMatch(Map<String, dynamic> match) {
    final String path = (match['path'] as String?) ?? '';
    final int line = (match['line'] as num?)?.toInt() ?? 1;
    final int col = (match['col'] as num?)?.toInt() ?? 1;
    if (path.isEmpty) return;
    Navigator.of(context).pop(
      FindInFilesJumpTarget(path: path, line: line, col: col),
    );
  }

  String _displayPath(String path) {
    final String root = widget.workspaceRoot.trim();
    if (root.isNotEmpty && path.startsWith(root)) {
      final String rel = path.substring(root.length);
      return rel.startsWith('/') || rel.startsWith('\\') ? rel.substring(1) : rel;
    }
    return path;
  }

  TextSpan _highlightedSnippet(String lineText, String query, MachTokens tokens) {
    final TextStyle baseStyle = TextStyle(
      color: tokens.textPrimary,
      fontFamily: kMachCodeFontFamily,
      fontSize: 11.5,
    );
    if (query.isEmpty) {
      return TextSpan(text: lineText.trim(), style: baseStyle);
    }
    final String trimmed = lineText.trim();
    final String hay = _caseSensitive ? trimmed : trimmed.toLowerCase();
    final String needle = _caseSensitive ? query : query.toLowerCase();
    final int hit = hay.indexOf(needle);
    if (hit < 0) {
      return TextSpan(text: trimmed, style: baseStyle);
    }
    return TextSpan(
      style: baseStyle,
      children: <InlineSpan>[
        if (hit > 0) TextSpan(text: trimmed.substring(0, hit)),
        TextSpan(
          text: trimmed.substring(hit, hit + query.length),
          style: TextStyle(
            backgroundColor: tokens.selectionBg,
            color: tokens.accent,
            fontWeight: FontWeight.w700,
          ),
        ),
        if (hit + query.length < trimmed.length)
          TextSpan(text: trimmed.substring(hit + query.length)),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final String query = _queryController.text.trim();

    return KeyboardListener(
      focusNode: FocusNode(skipTraversal: true),
      onKeyEvent: (KeyEvent event) {
        if (event is! KeyDownEvent && event is! KeyRepeatEvent) return;
        if (event.logicalKey == LogicalKeyboardKey.arrowDown && _matches.isNotEmpty) {
          setState(() => _selectedIndex = (_selectedIndex + 1) % _matches.length);
        } else if (event.logicalKey == LogicalKeyboardKey.arrowUp && _matches.isNotEmpty) {
          setState(
            () => _selectedIndex = (_selectedIndex - 1 + _matches.length) % _matches.length,
          );
        }
      },
      child: AlertDialog(
        backgroundColor: tokens.panelBg,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          side: BorderSide(color: tokens.borderSubtle),
        ),
        titlePadding: const EdgeInsets.fromLTRB(16, 14, 16, 8),
        contentPadding: const EdgeInsets.fromLTRB(16, 4, 16, 12),
        title: Row(
          children: <Widget>[
            Icon(Icons.manage_search, size: 18, color: tokens.accent),
            const SizedBox(width: 8),
            Text(
              'Find in Files',
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 15,
                fontWeight: FontWeight.w600,
              ),
            ),
            const Spacer(),
            Text(
              query.isEmpty
                  ? 'Trigram full-text workspace search'
                  : '${_matches.length} match${_matches.length == 1 ? '' : 'es'}',
              style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
            ),
          ],
        ),
        content: SizedBox(
          width: 680,
          height: 410,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Expanded(
                    child: TextField(
                      key: const Key('mach_find_in_files_input'),
                      controller: _queryController,
                      focusNode: _queryFocus,
                      autofocus: true,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 13,
                      ),
                      decoration: InputDecoration(
                        hintText: 'Search across workspace files…',
                        hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 12),
                        isDense: true,
                        filled: true,
                        fillColor: tokens.canvasBg,
                        prefixIcon: Icon(Icons.search, size: 16, color: tokens.textSecondary),
                        contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
                        enabledBorder: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          borderSide: BorderSide(color: tokens.borderSubtle),
                        ),
                        focusedBorder: OutlineInputBorder(
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          borderSide: BorderSide(color: tokens.accent),
                        ),
                      ),
                      onChanged: (_) => _scheduleSearch(),
                      onSubmitted: (_) {
                        if (_matches.isNotEmpty) {
                          _jumpToMatch(_matches[_selectedIndex.clamp(0, _matches.length - 1)]);
                        } else {
                          _runSearch();
                        }
                      },
                    ),
                  ),
                  const SizedBox(width: 8),
                  Tooltip(
                    message: 'Match Case',
                    child: InkWell(
                      key: const Key('mach_find_in_files_case_btn'),
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      onTap: () {
                        setState(() => _caseSensitive = !_caseSensitive);
                        _runSearch();
                      },
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 8),
                        decoration: BoxDecoration(
                          color: _caseSensitive ? tokens.selectionBg : tokens.canvasBg,
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          border: Border.all(
                            color: _caseSensitive ? tokens.accent : tokens.borderSubtle,
                          ),
                        ),
                        child: Text(
                          'Aa',
                          style: TextStyle(
                            color: _caseSensitive ? tokens.accent : tokens.textSecondary,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 10),
              if (_error != null)
                Padding(
                  padding: const EdgeInsets.only(bottom: 6),
                  child: Text(
                    _error!,
                    style: TextStyle(color: tokens.errorRed, fontSize: 11.5),
                  ),
                ),
              Expanded(
                child: Container(
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: Border.all(color: tokens.borderSubtle),
                  ),
                  child: _searching
                      ? Center(
                          child: Text(
                            'Searching workspace…',
                            style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                          ),
                        )
                      : _matches.isEmpty
                          ? Center(
                              child: Text(
                                query.isEmpty
                                    ? 'Type a symbol, string, or identifier to search all indexed files.'
                                    : 'No matches found for "$query".',
                                style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                              ),
                            )
                          : ListView.builder(
                              itemCount: _matches.length,
                              itemBuilder: (BuildContext ctx, int idx) {
                                final Map<String, dynamic> m = _matches[idx];
                                final String path = (m['path'] as String?) ?? '';
                                final int line = (m['line'] as num?)?.toInt() ?? 1;
                                final int col = (m['col'] as num?)?.toInt() ?? 1;
                                final String lineText = (m['lineText'] as String?) ?? '';
                                final bool selected = idx == _selectedIndex;
                                return InkWell(
                                  onTap: () => _jumpToMatch(m),
                                  onHover: (bool h) {
                                    if (h && _selectedIndex != idx) {
                                      setState(() => _selectedIndex = idx);
                                    }
                                  },
                                  child: Container(
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 10,
                                      vertical: 7,
                                    ),
                                    decoration: BoxDecoration(
                                      color: selected ? tokens.activeLineBg : Colors.transparent,
                                      border: Border(
                                        bottom: BorderSide(
                                          color: tokens.borderSubtle.withValues(alpha: 0.45),
                                        ),
                                      ),
                                    ),
                                    child: Column(
                                      crossAxisAlignment: CrossAxisAlignment.start,
                                      children: <Widget>[
                                        Text(
                                          '${_displayPath(path)}:$line:$col',
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: TextStyle(
                                            color: tokens.accent,
                                            fontFamily: kMachCodeFontFamily,
                                            fontSize: 11,
                                            fontWeight: FontWeight.w600,
                                          ),
                                        ),
                                        const SizedBox(height: 2),
                                        RichText(
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          text: _highlightedSnippet(lineText, query, tokens),
                                        ),
                                      ],
                                    ),
                                  ),
                                );
                              },
                            ),
                ),
              ),
            ],
          ),
        ),
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(context).pop(),
            child: Text('Close', style: TextStyle(color: tokens.textSecondary)),
          ),
          if (_matches.isNotEmpty)
            ElevatedButton(
              style: ElevatedButton.styleFrom(
                backgroundColor: tokens.accent,
                foregroundColor: tokens.canvasBg,
              ),
              onPressed: () =>
                  _jumpToMatch(_matches[_selectedIndex.clamp(0, _matches.length - 1)]),
              child: const Text('Open Match'),
            ),
        ],
      ),
    );
  }
}

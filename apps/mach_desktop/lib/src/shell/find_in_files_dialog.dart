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
    this.didReplace = false,
  });

  final String path;
  final int line; // 1-based
  final int col; // 1-based
  final bool didReplace;
}

/// Workspace-wide Find in Files (`Ctrl+Shift+F`) & Replace in Files (`Ctrl+Shift+R`)
/// dialog backed by Mach's L2 trigram search and transactional `navigate.replaceInFiles`.
class FindInFilesDialog extends StatefulWidget {
  const FindInFilesDialog({
    super.key,
    required this.client,
    this.workspaceRoot = '',
    this.initialQuery = '',
    this.initialReplaceMode = false,
  });

  final MachEngineClient client;
  final String workspaceRoot;
  final String initialQuery;
  final bool initialReplaceMode;

  @override
  State<FindInFilesDialog> createState() => _FindInFilesDialogState();
}

class _FindInFilesDialogState extends State<FindInFilesDialog> {
  final TextEditingController _queryController = TextEditingController();
  final TextEditingController _replaceController = TextEditingController();
  final TextEditingController _globController = TextEditingController();
  final FocusNode _queryFocus = FocusNode();
  Timer? _debounce;

  late bool _replaceMode;
  bool _caseSensitive = false;
  bool _wholeWord = false;
  bool _useRegex = false;
  bool _searching = false;
  bool _replacing = false;
  String? _error;
  String? _replaceSummary;

  List<Map<String, dynamic>> _matches = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _replaceFiles = const <Map<String, dynamic>>[];
  int _replaceTotalCount = 0;
  final Set<String> _excludedPaths = <String>{};
  int _selectedIndex = 0;

  @override
  void initState() {
    super.initState();
    _replaceMode = widget.initialReplaceMode;
    _queryController.text = widget.initialQuery;
    if (widget.initialQuery.trim().isNotEmpty) {
      Future<void>.microtask(_runSearch);
    }
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _queryController.dispose();
    _replaceController.dispose();
    _globController.dispose();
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
          _replaceFiles = const <Map<String, dynamic>>[];
          _replaceTotalCount = 0;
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
      _replaceSummary = null;
    });
    try {
      if (_replaceMode) {
        final dynamic raw = await widget.client.dispatchCommand(
          'navigate.replaceInFiles',
          <String, dynamic>{
            'query': query,
            'replacement': _replaceController.text,
            'caseSensitive': _caseSensitive,
            'wholeWord': _wholeWord,
            'regex': _useRegex,
            if (_globController.text.trim().isNotEmpty) 'fileGlob': _globController.text.trim(),
            'previewOnly': true,
            'limit': 300,
          },
        );
        if (!mounted) return;
        if (raw is Map<String, dynamic>) {
          final List<Map<String, dynamic>> files =
              (raw['files'] as List<dynamic>? ?? const <dynamic>[])
                  .whereType<Map<String, dynamic>>()
                  .toList(growable: false);
          setState(() {
            _replaceFiles = files;
            _replaceTotalCount = (raw['replacementCount'] as num?)?.toInt() ?? 0;
            _searching = false;
          });
        }
      } else {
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

  Future<void> _applyReplace() async {
    final String query = _queryController.text.trim();
    if (query.isEmpty || _replacing) return;
    final List<String> selectedPaths = _replaceFiles
        .map((Map<String, dynamic> f) => (f['path'] as String?) ?? '')
        .where((String p) => p.isNotEmpty && !_excludedPaths.contains(p))
        .toList(growable: false);
    if (selectedPaths.isEmpty) return;

    setState(() {
      _replacing = true;
      _error = null;
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'navigate.replaceInFiles',
        <String, dynamic>{
          'query': query,
          'replacement': _replaceController.text,
          'caseSensitive': _caseSensitive,
          'wholeWord': _wholeWord,
          'regex': _useRegex,
          if (_globController.text.trim().isNotEmpty) 'fileGlob': _globController.text.trim(),
          'paths': selectedPaths,
          'previewOnly': false,
        },
      );
      if (!mounted) return;
      final int fc = raw is Map<String, dynamic> ? ((raw['fileCount'] as num?)?.toInt() ?? 0) : 0;
      final int rc =
          raw is Map<String, dynamic> ? ((raw['replacementCount'] as num?)?.toInt() ?? 0) : 0;
      setState(() {
        _replacing = false;
        _replaceSummary = 'Replaced $rc occurrence${rc == 1 ? '' : 's'} across $fc file${fc == 1 ? '' : 's'} (Ctrl+Z to undo open buffers)';
      });
      Navigator.of(context).pop(
        FindInFilesJumpTarget(
          path: selectedPaths.first,
          line: 1,
          col: 1,
          didReplace: true,
        ),
      );
    } catch (err) {
      if (mounted) {
        setState(() {
          _replacing = false;
          _error = err.toString();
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

  Widget _togglePill({
    required Key key,
    required MachTokens tokens,
    required String label,
    required String tooltip,
    required bool active,
    required VoidCallback onTap,
  }) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        key: key,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
          decoration: BoxDecoration(
            color: active ? tokens.selectionBg : tokens.canvasBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(color: active ? tokens.accent : tokens.borderSubtle),
          ),
          child: Text(
            label,
            style: TextStyle(
              color: active ? tokens.accent : tokens.textSecondary,
              fontFamily: kMachCodeFontFamily,
              fontSize: 11.5,
              fontWeight: FontWeight.w700,
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final String query = _queryController.text.trim();
    final int selectedFileCount = _replaceFiles
        .where((Map<String, dynamic> f) => !_excludedPaths.contains((f['path'] as String?) ?? ''))
        .length;

    return KeyboardListener(
      focusNode: FocusNode(skipTraversal: true),
      onKeyEvent: (KeyEvent event) {
        if (event is! KeyDownEvent && event is! KeyRepeatEvent) return;
        if (!_replaceMode && _matches.isNotEmpty) {
          if (event.logicalKey == LogicalKeyboardKey.arrowDown) {
            setState(() => _selectedIndex = (_selectedIndex + 1) % _matches.length);
          } else if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
            setState(
              () => _selectedIndex = (_selectedIndex - 1 + _matches.length) % _matches.length,
            );
          }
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
            Icon(
              _replaceMode ? Icons.find_replace : Icons.manage_search,
              size: 18,
              color: tokens.accent,
            ),
            const SizedBox(width: 8),
            Text(
              _replaceMode ? 'Replace in Files' : 'Find in Files',
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 15,
                fontWeight: FontWeight.w600,
              ),
            ),
            const SizedBox(width: 10),
            InkWell(
              key: const Key('mach_find_in_files_toggle_replace_btn'),
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              onTap: () {
                setState(() => _replaceMode = !_replaceMode);
                _runSearch();
              },
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                decoration: BoxDecoration(
                  color: _replaceMode ? tokens.selectionBg : tokens.canvasBg,
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  border: Border.all(
                    color: _replaceMode ? tokens.accent : tokens.borderSubtle,
                  ),
                ),
                child: Text(
                  _replaceMode ? 'Replace Mode' : 'Switch to Replace',
                  style: TextStyle(
                    color: _replaceMode ? tokens.accent : tokens.textSecondary,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ),
            const Spacer(),
            Text(
              _replaceMode
                  ? (query.isEmpty
                      ? 'Regex capture groups & diff preview'
                      : '$_replaceTotalCount match${_replaceTotalCount == 1 ? '' : 'es'} in ${_replaceFiles.length} file${_replaceFiles.length == 1 ? '' : 's'}')
                  : (query.isEmpty
                      ? 'Trigram full-text workspace search'
                      : '${_matches.length} match${_matches.length == 1 ? '' : 'es'}'),
              style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
            ),
          ],
        ),
        content: SizedBox(
          width: 740,
          height: _replaceMode ? 480 : 410,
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
                        if (!_replaceMode && _matches.isNotEmpty) {
                          _jumpToMatch(_matches[_selectedIndex.clamp(0, _matches.length - 1)]);
                        } else {
                          _runSearch();
                        }
                      },
                    ),
                  ),
                  const SizedBox(width: 6),
                  _togglePill(
                    key: const Key('mach_find_in_files_case_btn'),
                    tokens: tokens,
                    label: 'Aa',
                    tooltip: 'Match Case',
                    active: _caseSensitive,
                    onTap: () {
                      setState(() => _caseSensitive = !_caseSensitive);
                      _runSearch();
                    },
                  ),
                  if (_replaceMode) ...<Widget>[
                    const SizedBox(width: 4),
                    _togglePill(
                      key: const Key('mach_replace_word_btn'),
                      tokens: tokens,
                      label: 'W',
                      tooltip: 'Whole Word',
                      active: _wholeWord,
                      onTap: () {
                        setState(() => _wholeWord = !_wholeWord);
                        _runSearch();
                      },
                    ),
                    const SizedBox(width: 4),
                    _togglePill(
                      key: const Key('mach_replace_regex_btn'),
                      tokens: tokens,
                      label: '.*',
                      tooltip: 'Regular Expression (supports \$1 capture groups)',
                      active: _useRegex,
                      onTap: () {
                        setState(() => _useRegex = !_useRegex);
                        _runSearch();
                      },
                    ),
                  ],
                ],
              ),
              if (_replaceMode) ...<Widget>[
                const SizedBox(height: 8),
                Row(
                  children: <Widget>[
                    Expanded(
                      flex: 3,
                      child: TextField(
                        key: const Key('mach_replace_in_files_input'),
                        controller: _replaceController,
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 13,
                        ),
                        decoration: InputDecoration(
                          hintText: 'Replace with… (regex supports \$1, \$2)',
                          hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 12),
                          isDense: true,
                          filled: true,
                          fillColor: tokens.canvasBg,
                          prefixIcon:
                              Icon(Icons.find_replace, size: 16, color: tokens.textSecondary),
                          contentPadding:
                              const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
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
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      flex: 1,
                      child: TextField(
                        key: const Key('mach_replace_glob_input'),
                        controller: _globController,
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 12,
                        ),
                        decoration: InputDecoration(
                          hintText: 'Files (*.go)',
                          hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                          isDense: true,
                          filled: true,
                          fillColor: tokens.canvasBg,
                          contentPadding:
                              const EdgeInsets.symmetric(horizontal: 8, vertical: 9),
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
                      ),
                    ),
                  ],
                ),
              ],
              const SizedBox(height: 10),
              if (_error != null)
                Padding(
                  padding: const EdgeInsets.only(bottom: 6),
                  child: Text(
                    _error!,
                    style: TextStyle(color: tokens.errorRed, fontSize: 11.5),
                  ),
                ),
              if (_replaceSummary != null)
                Padding(
                  padding: const EdgeInsets.only(bottom: 6),
                  child: Text(
                    _replaceSummary!,
                    style: TextStyle(color: tokens.runGreen, fontSize: 11.5),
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
                      : (_replaceMode
                          ? _buildReplacePreviewList(tokens, query)
                          : _buildFindMatchesList(tokens, query)),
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
          if (!_replaceMode && _matches.isNotEmpty)
            ElevatedButton(
              style: ElevatedButton.styleFrom(
                backgroundColor: tokens.accent,
                foregroundColor: tokens.canvasBg,
              ),
              onPressed: () =>
                  _jumpToMatch(_matches[_selectedIndex.clamp(0, _matches.length - 1)]),
              child: const Text('Open Match'),
            ),
          if (_replaceMode && selectedFileCount > 0)
            ElevatedButton(
              key: const Key('mach_replace_in_files_apply_btn'),
              style: ElevatedButton.styleFrom(
                backgroundColor: tokens.accent,
                foregroundColor: tokens.canvasBg,
              ),
              onPressed: _replacing ? null : _applyReplace,
              child: Text(
                _replacing
                    ? 'Replacing…'
                    : 'Replace in $selectedFileCount File${selectedFileCount == 1 ? '' : 's'}',
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildFindMatchesList(MachTokens tokens, String query) {
    if (_matches.isEmpty) {
      return Center(
        child: Text(
          query.isEmpty
              ? 'Type a symbol, string, or identifier to search all indexed files.'
              : 'No matches found for "$query".',
          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
        ),
      );
    }
    return ListView.builder(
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
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
            decoration: BoxDecoration(
              color: selected ? tokens.activeLineBg : Colors.transparent,
              border: Border(
                bottom: BorderSide(color: tokens.borderSubtle.withValues(alpha: 0.45)),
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
    );
  }

  Widget _buildReplacePreviewList(MachTokens tokens, String query) {
    if (_replaceFiles.isEmpty) {
      return Center(
        child: Text(
          query.isEmpty
              ? 'Type a pattern and replacement to preview inline diffs across the workspace.'
              : 'No matches found for "$query".',
          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
        ),
      );
    }
    return ListView.builder(
      itemCount: _replaceFiles.length,
      itemBuilder: (BuildContext ctx, int idx) {
        final Map<String, dynamic> file = _replaceFiles[idx];
        final String path = (file['path'] as String?) ?? '';
        final String relPath = (file['relPath'] as String?) ?? _displayPath(path);
        final bool checked = !_excludedPaths.contains(path);
        final List<Map<String, dynamic>> fileMatches =
            (file['matches'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);

        return Container(
          decoration: BoxDecoration(
            border: Border(
              bottom: BorderSide(color: tokens.borderSubtle.withValues(alpha: 0.6)),
            ),
          ),
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  SizedBox(
                    width: 20,
                    height: 20,
                    child: Checkbox(
                      key: Key('mach_replace_file_cb_$relPath'),
                      value: checked,
                      activeColor: tokens.accent,
                      onChanged: (bool? v) {
                        setState(() {
                          if (v == true) {
                            _excludedPaths.remove(path);
                          } else {
                            _excludedPaths.add(path);
                          }
                        });
                      },
                    ),
                  ),
                  const SizedBox(width: 6),
                  Expanded(
                    child: Text(
                      relPath,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.accent,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11.5,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  Text(
                    '${fileMatches.length} line${fileMatches.length == 1 ? '' : 's'}',
                    style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                  ),
                ],
              ),
              for (final Map<String, dynamic> m in fileMatches.take(5)) ...<Widget>[
                const SizedBox(height: 3),
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                  color: tokens.errorRed.withValues(alpha: 0.12),
                  child: Text(
                    '- L${m['line']}: ${(m['beforeLine'] as String? ?? '').trim()}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.errorRed,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 11,
                    ),
                  ),
                ),
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                  color: tokens.runGreen.withValues(alpha: 0.12),
                  child: Text(
                    '+ L${m['line']}: ${(m['afterLine'] as String? ?? '').trim()}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.runGreen,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 11,
                    ),
                  ),
                ),
              ],
            ],
          ),
        );
      },
    );
  }
}

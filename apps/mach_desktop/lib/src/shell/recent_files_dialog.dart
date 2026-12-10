import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Descriptor for one tool window entry in the left column of [MachRecentFilesDialog].
class MachToolWindowEntry {
  const MachToolWindowEntry({
    required this.id,
    required this.label,
    required this.icon,
    this.shortcut = '',
  });

  final String id;
  final String label;
  final IconData icon;
  final String shortcut;
}

/// Result returned when the user chooses a file or tool window in [MachRecentFilesDialog].
class MachRecentSwitcherResult {
  const MachRecentSwitcherResult.file(this.filePath, this.line)
      : toolWindowId = null;
  const MachRecentSwitcherResult.toolWindow(this.toolWindowId)
      : filePath = null,
        line = 1;

  final String? filePath;
  final int line;
  final String? toolWindowId;
}

/// IntelliJ-style two-column **Recent Files (`Ctrl+E`)** switcher:
/// - Left column: Tool Windows (`Project`, `Run`, `Debug`, `Problems`, `Git`, `Terminal`, `Usages`, ...)
/// - Right column: MRU recently visited files from `navigate.recentFiles` with live fuzzy filter.
class MachRecentFilesDialog extends StatefulWidget {
  const MachRecentFilesDialog({
    super.key,
    required this.client,
    required this.toolWindows,
  });

  final MachEngineClient client;
  final List<MachToolWindowEntry> toolWindows;

  @override
  State<MachRecentFilesDialog> createState() => _MachRecentFilesDialogState();
}

class _MachRecentFilesDialogState extends State<MachRecentFilesDialog> {
  final TextEditingController _queryController = TextEditingController();
  final FocusNode _inputFocus = FocusNode();
  List<Map<String, dynamic>> _files = const <Map<String, dynamic>>[];
  int _selectedFileIdx = 0;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    _loadFiles('');
  }

  @override
  void dispose() {
    _queryController.dispose();
    _inputFocus.dispose();
    super.dispose();
  }

  Future<void> _loadFiles(String query) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'navigate.recentFiles',
        <String, dynamic>{'query': query, 'limit': 30},
      );
      if (!mounted) return;
      final List<Map<String, dynamic>> list = raw is Map<String, dynamic>
          ? (raw['files'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false)
          : const <Map<String, dynamic>>[];
      setState(() {
        _files = list;
        _selectedFileIdx = 0;
        _loading = false;
      });
    } catch (_) {
      if (mounted) {
        setState(() => _loading = false);
      }
    }
  }

  void _openSelectedFile() {
    if (_files.isEmpty) return;
    final int idx = _selectedFileIdx.clamp(0, _files.length - 1);
    final Map<String, dynamic> f = _files[idx];
    final String path = (f['path'] as String?) ?? '';
    final int line = (f['line'] as num?)?.toInt() ?? 1;
    if (path.isNotEmpty) {
      Navigator.of(context).pop(MachRecentSwitcherResult.file(path, line));
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Dialog(
      key: const Key('mach_recent_files_dialog'),
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: Focus(
        onKeyEvent: (FocusNode _, KeyEvent event) {
          if (event is! KeyDownEvent) return KeyEventResult.ignored;
          if (event.logicalKey == LogicalKeyboardKey.arrowDown) {
            if (_files.isNotEmpty) {
              setState(() {
                _selectedFileIdx = (_selectedFileIdx + 1) % _files.length;
              });
            }
            return KeyEventResult.handled;
          }
          if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
            if (_files.isNotEmpty) {
              setState(() {
                _selectedFileIdx =
                    (_selectedFileIdx - 1 + _files.length) % _files.length;
              });
            }
            return KeyEventResult.handled;
          }
          if (event.logicalKey == LogicalKeyboardKey.enter) {
            _openSelectedFile();
            return KeyEventResult.handled;
          }
          if (event.logicalKey == LogicalKeyboardKey.escape) {
            Navigator.of(context).pop();
            return KeyEventResult.handled;
          }
          return KeyEventResult.ignored;
        },
        child: SizedBox(
          width: 660,
          height: 400,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              // Header + Filter Input
              Container(
                padding: const EdgeInsets.fromLTRB(14, 10, 14, 10),
                decoration: BoxDecoration(
                  color: tokens.headerBg,
                  borderRadius: BorderRadius.vertical(
                    top: Radius.circular(tokens.cornerRadius),
                  ),
                  border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
                ),
                child: Row(
                  children: <Widget>[
                    Text(
                      'Recent Files',
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: SizedBox(
                        height: 28,
                        child: TextField(
                          key: const Key('mach_recent_files_filter'),
                          controller: _queryController,
                          focusNode: _inputFocus,
                          autofocus: true,
                          onChanged: _loadFiles,
                          onSubmitted: (_) => _openSelectedFile(),
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontSize: 12,
                          ),
                          decoration: InputDecoration(
                            isDense: true,
                            hintText: 'Filter recent files…',
                            hintStyle: TextStyle(
                              color: tokens.textSecondary,
                              fontSize: 12,
                            ),
                            prefixIcon: Icon(
                              Icons.search,
                              size: 14,
                              color: tokens.textSecondary,
                            ),
                            prefixIconConstraints:
                                const BoxConstraints(minWidth: 28, minHeight: 24),
                            contentPadding: const EdgeInsets.symmetric(
                              horizontal: 8,
                              vertical: 6,
                            ),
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
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Text(
                      'Ctrl+E',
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
                child: Row(
                  children: <Widget>[
                    // Left Column: Tool Windows
                    SizedBox(
                      width: 210,
                      child: Container(
                        decoration: BoxDecoration(
                          border: Border(
                            right: BorderSide(color: tokens.borderSubtle),
                          ),
                        ),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: <Widget>[
                            Padding(
                              padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
                              child: Text(
                                'TOOL WINDOWS',
                                style: TextStyle(
                                  color: tokens.textSecondary,
                                  fontSize: 10,
                                  fontWeight: FontWeight.w600,
                                  letterSpacing: 0.4,
                                ),
                              ),
                            ),
                            Expanded(
                              child: ListView.builder(
                                itemCount: widget.toolWindows.length,
                                itemBuilder: (BuildContext context, int idx) {
                                  final MachToolWindowEntry tw =
                                      widget.toolWindows[idx];
                                  return InkWell(
                                    key: Key('mach_recent_tw_${tw.id}'),
                                    onTap: () => Navigator.of(context).pop(
                                      MachRecentSwitcherResult.toolWindow(tw.id),
                                    ),
                                    child: Padding(
                                      padding: const EdgeInsets.symmetric(
                                        horizontal: 12,
                                        vertical: 6,
                                      ),
                                      child: Row(
                                        children: <Widget>[
                                          Icon(
                                            tw.icon,
                                            size: 14,
                                            color: tokens.textSecondary,
                                          ),
                                          const SizedBox(width: 8),
                                          Expanded(
                                            child: Text(
                                              tw.label,
                                              overflow: TextOverflow.ellipsis,
                                              style: TextStyle(
                                                color: tokens.textPrimary,
                                                fontSize: 12,
                                              ),
                                            ),
                                          ),
                                          if (tw.shortcut.isNotEmpty)
                                            Text(
                                              tw.shortcut,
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
                    // Right Column: Recent Files
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: <Widget>[
                          Padding(
                            padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
                            child: Text(
                              'FILES (${_files.length})',
                              style: TextStyle(
                                color: tokens.textSecondary,
                                fontSize: 10,
                                fontWeight: FontWeight.w600,
                                letterSpacing: 0.4,
                              ),
                            ),
                          ),
                          Expanded(
                            child: _loading
                                ? Center(
                                    child: Text(
                                      'Loading recent files…',
                                      style: TextStyle(
                                        color: tokens.textSecondary,
                                        fontSize: 12,
                                      ),
                                    ),
                                  )
                                : _files.isEmpty
                                    ? Center(
                                        child: Text(
                                          'No matching recent files.',
                                          style: TextStyle(
                                            color: tokens.textSecondary,
                                            fontSize: 12,
                                          ),
                                        ),
                                      )
                                    : ListView.builder(
                                        itemCount: _files.length,
                                        itemBuilder:
                                            (BuildContext context, int idx) {
                                          final Map<String, dynamic> f =
                                              _files[idx];
                                          final String name =
                                              (f['name'] as String?) ?? '';
                                          final String rel =
                                              (f['relPath'] as String?) ??
                                                  (f['path'] as String?) ??
                                                  '';
                                          final String path =
                                              (f['path'] as String?) ?? '';
                                          final int line =
                                              (f['line'] as num?)?.toInt() ?? 1;
                                          final bool selected =
                                              idx == _selectedFileIdx;
                                          return InkWell(
                                            key: Key('mach_recent_file_$idx'),
                                            onTap: () => Navigator.of(context)
                                                .pop(MachRecentSwitcherResult.file(
                                                    path, line)),
                                            child: Container(
                                              color: selected
                                                  ? tokens.selectionBg
                                                  : Colors.transparent,
                                              padding:
                                                  const EdgeInsets.symmetric(
                                                horizontal: 12,
                                                vertical: 6,
                                              ),
                                              child: Row(
                                                children: <Widget>[
                                                  Icon(
                                                    Icons.description_outlined,
                                                    size: 14,
                                                    color: tokens.accent,
                                                  ),
                                                  const SizedBox(width: 8),
                                                  Text(
                                                    name,
                                                    style: TextStyle(
                                                      color: tokens.textPrimary,
                                                      fontSize: 12,
                                                      fontWeight: FontWeight.w500,
                                                    ),
                                                  ),
                                                  const SizedBox(width: 8),
                                                  Expanded(
                                                    child: Text(
                                                      rel,
                                                      overflow:
                                                          TextOverflow.ellipsis,
                                                      style: TextStyle(
                                                        color:
                                                            tokens.textSecondary,
                                                        fontSize: 11,
                                                      ),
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
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Workspace Bookmarks Manager (`Shift+F11`): lists persisted bookmarks with
/// mnemonic badges, jump-on-click, per-entry delete, and Clear All.
class MachBookmarksDialog extends StatefulWidget {
  const MachBookmarksDialog({
    super.key,
    required this.client,
    required this.onBookmarksChanged,
  });

  final MachEngineClient client;
  final VoidCallback onBookmarksChanged;

  @override
  State<MachBookmarksDialog> createState() => _MachBookmarksDialogState();
}

class _MachBookmarksDialogState extends State<MachBookmarksDialog> {
  List<Map<String, dynamic>> _bookmarks = const <Map<String, dynamic>>[];
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    _refresh();
  }

  Future<void> _refresh() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'navigate.listBookmarks',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      final List<Map<String, dynamic>> list = raw is Map<String, dynamic>
          ? (raw['bookmarks'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false)
          : const <Map<String, dynamic>>[];
      setState(() {
        _bookmarks = list;
        _loading = false;
      });
    } catch (_) {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _remove(Map<String, dynamic> bm) async {
    try {
      await widget.client.dispatchCommand(
        'navigate.toggleBookmark',
        <String, dynamic>{
          'path': bm['path'],
          'line': bm['line'],
          'remove': true,
        },
      );
      widget.onBookmarksChanged();
      await _refresh();
    } catch (_) {}
  }

  Future<void> _clearAll() async {
    try {
      await widget.client.dispatchCommand(
        'navigate.clearBookmarks',
        const <String, dynamic>{},
      );
      widget.onBookmarksChanged();
      await _refresh();
    } catch (_) {}
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Dialog(
      key: const Key('mach_bookmarks_dialog'),
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: SizedBox(
        width: 540,
        height: 360,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
              decoration: BoxDecoration(
                color: tokens.headerBg,
                borderRadius: BorderRadius.vertical(
                  top: Radius.circular(tokens.cornerRadius),
                ),
                border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Row(
                children: <Widget>[
                  Icon(Icons.bookmark, size: 15, color: tokens.syntaxFunction),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'Bookmarks (${_bookmarks.length})',
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  if (_bookmarks.isNotEmpty)
                    TextButton(
                      key: const Key('mach_bookmarks_clear_btn'),
                      onPressed: _clearAll,
                      child: Text(
                        'Clear All',
                        style: TextStyle(color: tokens.errorRed, fontSize: 11),
                      ),
                    ),
                  IconButton(
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
            ),
            Expanded(
              child: _loading
                  ? Center(
                      child: Text(
                        'Loading bookmarks…',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                      ),
                    )
                  : _bookmarks.isEmpty
                      ? Center(
                          child: Text(
                            'No bookmarks yet — press F11 on any line to bookmark it.',
                            style: TextStyle(
                              color: tokens.textSecondary,
                              fontSize: 12,
                            ),
                          ),
                        )
                      : ListView.builder(
                          itemCount: _bookmarks.length,
                          itemBuilder: (BuildContext context, int idx) {
                            final Map<String, dynamic> bm = _bookmarks[idx];
                            final String rel = (bm['relPath'] as String?) ??
                                (bm['path'] as String?) ??
                                '';
                            final int line = (bm['line'] as num?)?.toInt() ?? 1;
                            final String mnem = (bm['mnemonic'] as String?) ?? '';
                            final String desc = (bm['description'] as String?) ?? '';
                            return InkWell(
                              key: Key('mach_bookmark_row_$idx'),
                              onTap: () => Navigator.of(context).pop(bm),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 14,
                                  vertical: 7,
                                ),
                                child: Row(
                                  children: <Widget>[
                                    Container(
                                      width: 22,
                                      height: 22,
                                      alignment: Alignment.center,
                                      decoration: BoxDecoration(
                                        color: tokens.foldBadgeBg,
                                        borderRadius: BorderRadius.circular(4),
                                        border: Border.all(
                                          color: mnem.isNotEmpty
                                              ? tokens.syntaxFunction
                                              : tokens.borderSubtle,
                                        ),
                                      ),
                                      child: mnem.isNotEmpty
                                          ? Text(
                                              mnem,
                                              style: TextStyle(
                                                color: tokens.syntaxFunction,
                                                fontSize: 11,
                                                fontWeight: FontWeight.w700,
                                              ),
                                            )
                                          : Icon(
                                              Icons.bookmark,
                                              size: 13,
                                              color: tokens.syntaxFunction,
                                            ),
                                    ),
                                    const SizedBox(width: 10),
                                    Expanded(
                                      child: Column(
                                        crossAxisAlignment: CrossAxisAlignment.start,
                                        children: <Widget>[
                                          Text(
                                            '$rel:$line',
                                            overflow: TextOverflow.ellipsis,
                                            style: TextStyle(
                                              color: tokens.textPrimary,
                                              fontSize: 12,
                                              fontFamily: kMachCodeFontFamily,
                                              fontFamilyFallback:
                                                  kMachCodeFontFallback,
                                            ),
                                          ),
                                          if (desc.isNotEmpty)
                                            Text(
                                              desc,
                                              overflow: TextOverflow.ellipsis,
                                              style: TextStyle(
                                                color: tokens.textSecondary,
                                                fontSize: 11,
                                              ),
                                            ),
                                        ],
                                      ),
                                    ),
                                    IconButton(
                                      key: Key('mach_bookmark_delete_$idx'),
                                      icon: Icon(
                                        Icons.delete_outline,
                                        size: 15,
                                        color: tokens.textSecondary,
                                      ),
                                      onPressed: () => _remove(bm),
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
    );
  }
}

/// Compact floating popover anchored beside a clicked Git gutter change marker,
/// showing the removed/added lines and one-click Stage Hunk, Rollback Hunk,
/// and Copy Old Lines actions.
class MachGitHunkPopover extends StatelessWidget {
  const MachGitHunkPopover({
    super.key,
    required this.hunk,
    required this.onStageHunk,
    required this.onRollbackHunk,
    required this.onCopyOldLines,
    required this.onClose,
  });

  final Map<String, dynamic> hunk;
  final VoidCallback onStageHunk;
  final VoidCallback onRollbackHunk;
  final VoidCallback onCopyOldLines;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final String header = (hunk['header'] as String?) ?? 'Git Change';
    final String kind = (hunk['kind'] as String?) ?? 'modified';
    final List<String> removed =
        (hunk['removedLines'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<String>()
            .toList(growable: false);
    final List<String> added =
        (hunk['addedLines'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<String>()
            .toList(growable: false);
    final bool dirty = (hunk['dirty'] as bool?) ?? false;
    final bool canStage = (hunk['canStage'] as bool?) ?? !dirty;
    final bool canRollback = (hunk['canRollback'] as bool?) ?? !dirty;

    return Material(
      key: const Key('mach_git_hunk_popover'),
      color: tokens.panelBg,
      elevation: 8,
      borderRadius: BorderRadius.circular(tokens.cornerRadius),
      child: Container(
        width: 440,
        constraints: const BoxConstraints(maxHeight: 260),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            // Header toolbar
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
              decoration: BoxDecoration(
                color: tokens.headerBg,
                borderRadius: BorderRadius.vertical(
                  top: Radius.circular(tokens.cornerRadius),
                ),
                border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Row(
                children: <Widget>[
                  Container(
                    width: 8,
                    height: 8,
                    decoration: BoxDecoration(
                      color: kind == 'added'
                          ? tokens.runGreen
                          : (kind == 'deleted' ? tokens.errorRed : tokens.accent),
                      shape: BoxShape.circle,
                    ),
                  ),
                  const SizedBox(width: 6),
                  Expanded(
                    child: Text(
                      header,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 11,
                        fontFamily: kMachCodeFontFamily,
                        fontFamilyFallback: kMachCodeFontFallback,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  _actionBtn(
                    key: const Key('mach_git_popover_stage_btn'),
                    label: 'Stage',
                    color: tokens.runGreen,
                    enabled: canStage,
                    tokens: tokens,
                    onTap: onStageHunk,
                  ),
                  const SizedBox(width: 4),
                  _actionBtn(
                    key: const Key('mach_git_popover_rollback_btn'),
                    label: 'Rollback',
                    color: tokens.errorRed,
                    enabled: canRollback,
                    tokens: tokens,
                    onTap: onRollbackHunk,
                  ),
                  if (removed.isNotEmpty) ...<Widget>[
                    const SizedBox(width: 4),
                    _actionBtn(
                      key: const Key('mach_git_popover_copy_btn'),
                      label: 'Copy Old',
                      color: tokens.textPrimary,
                      enabled: true,
                      tokens: tokens,
                      onTap: onCopyOldLines,
                    ),
                  ],
                  const SizedBox(width: 4),
                  InkWell(
                    key: const Key('mach_git_popover_close_btn'),
                    onTap: onClose,
                    child: Icon(
                      Icons.close,
                      size: 14,
                      color: tokens.textSecondary,
                    ),
                  ),
                ],
              ),
            ),
            if (dirty)
              Padding(
                padding: const EdgeInsets.fromLTRB(10, 4, 10, 2),
                child: Text(
                  'Unsaved buffer preview — save file (Ctrl+S) to stage or rollback this hunk.',
                  style: TextStyle(color: tokens.textSecondary, fontSize: 10),
                ),
              ),
            Flexible(
              child: SingleChildScrollView(
                padding: const EdgeInsets.all(8),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    for (final String line in removed)
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 6,
                          vertical: 1.5,
                        ),
                        color: tokens.errorRed.withValues(alpha: 0.14),
                        child: Text(
                          '- $line',
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontSize: 11,
                            fontFamily: kMachCodeFontFamily,
                            fontFamilyFallback: kMachCodeFontFallback,
                            fontFeatures: kMachNoLigaturesFeatures,
                          ),
                        ),
                      ),
                    for (final String line in added)
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 6,
                          vertical: 1.5,
                        ),
                        color: tokens.runGreen.withValues(alpha: 0.14),
                        child: Text(
                          '+ $line',
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontSize: 11,
                            fontFamily: kMachCodeFontFamily,
                            fontFamilyFallback: kMachCodeFontFallback,
                            fontFeatures: kMachNoLigaturesFeatures,
                          ),
                        ),
                      ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _actionBtn({
    required Key key,
    required String label,
    required Color color,
    required bool enabled,
    required MachTokens tokens,
    required VoidCallback onTap,
  }) {
    return InkWell(
      key: key,
      borderRadius: BorderRadius.circular(4),
      onTap: enabled ? onTap : null,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
        decoration: BoxDecoration(
          color: tokens.foldBadgeBg,
          borderRadius: BorderRadius.circular(4),
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: enabled ? color : color.withValues(alpha: 0.4),
            fontSize: 10,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    );
  }
}

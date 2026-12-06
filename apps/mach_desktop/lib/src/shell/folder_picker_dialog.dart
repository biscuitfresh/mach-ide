import 'dart:io';

import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Result returned by [FolderPickerDialog].
class FolderPickerResult {
  const FolderPickerResult({
    required this.path,
    this.openInNewWindow = false,
  });

  final String path;
  final bool openInNewWindow;
}

/// Visual, theme-tokenized Folder Picker Dialog backed by `workspace.browseDirs`,
/// with optional native OS folder picker integration (`zenity` / `kdialog` /
/// `osascript`) and Go/Flutter project badges on detected project folders.
class FolderPickerDialog extends StatefulWidget {
  const FolderPickerDialog({
    super.key,
    required this.client,
    this.initialDir,
    this.title = 'Open Project Folder',
    this.confirmLabel = 'Open Project',
    this.allowNewWindow = true,
  });

  final MachEngineClient client;
  final String? initialDir;
  final String title;
  final String confirmLabel;
  final bool allowNewWindow;

  @override
  State<FolderPickerDialog> createState() => _FolderPickerDialogState();
}

class _FolderPickerDialogState extends State<FolderPickerDialog> {
  late final TextEditingController _pathController;
  String _currentDir = '';
  String _parentDir = '/';
  String _selectedPath = '';
  bool _showHidden = false;
  bool _loading = true;
  String _error = '';
  String _lastTapPath = '';
  DateTime _lastTapAt = DateTime.fromMillisecondsSinceEpoch(0);
  List<Map<String, dynamic>> _quickRoots = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _dirs = const <Map<String, dynamic>>[];

  @override
  void initState() {
    super.initState();
    _pathController = TextEditingController(text: widget.initialDir ?? '');
    _loadDir(widget.initialDir ?? '');
  }

  @override
  void dispose() {
    _pathController.dispose();
    super.dispose();
  }

  Future<void> _loadDir(String dir) async {
    setState(() {
      _loading = true;
      _error = '';
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.browseDirs',
        <String, dynamic>{
          if (dir.isNotEmpty) 'dir': dir,
          'showHidden': _showHidden,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final String cur = (raw['currentDir'] as String?) ?? dir;
        setState(() {
          _currentDir = cur;
          _parentDir = (raw['parentDir'] as String?) ?? '/';
          _selectedPath = cur;
          _pathController.text = cur;
          _quickRoots = (raw['quickRoots'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
          _dirs = (raw['dirs'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
          _loading = false;
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _loading = false;
          _error = err.toString().replaceFirst('Exception: ', '');
        });
      }
    }
  }

  Future<void> _openNativeOsPicker() async {
    try {
      ProcessResult? result;
      final String startDir = _currentDir.isNotEmpty ? _currentDir : Directory.current.path;
      if (Platform.isLinux) {
        for (final (String bin, List<String> args) in <(String, List<String>)>[
          ('zenity', <String>['--file-selection', '--directory', '--title=${widget.title}', '--filename=$startDir/']),
          ('kdialog', <String>['--getexistingdirectory', startDir, '--title', widget.title]),
        ]) {
          final ProcessResult which = await Process.run('which', <String>[bin]);
          if (which.exitCode == 0) {
            result = await Process.run(bin, args);
            break;
          }
        }
      } else if (Platform.isMacOS) {
        result = await Process.run('osascript', <String>[
          '-e',
          'POSIX path of (choose folder with prompt "${widget.title}")',
        ]);
      }
      if (!mounted) return;
      if (result == null) {
        setState(() => _error = 'No native OS dialog (zenity/kdialog) installed — use the built-in browser above.');
        return;
      }
      if (result.exitCode == 0) {
        final String chosen = result.stdout.toString().trim();
        if (chosen.isNotEmpty) {
          await _loadDir(chosen);
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() => _error = 'Native picker unavailable: $err');
      }
    }
  }

  void _confirm({required bool newWindow}) {
    final String target = _selectedPath.trim().isNotEmpty
        ? _selectedPath.trim()
        : _pathController.text.trim();
    if (target.isEmpty) {
      setState(() => _error = 'Select a folder first.');
      return;
    }
    Navigator.of(context).pop(FolderPickerResult(path: target, openInNewWindow: newWindow));
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Dialog(
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 640, maxHeight: 490),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(Icons.folder_open_outlined, size: 18, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      widget.title,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 15,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  TextButton.icon(
                    onPressed: _openNativeOsPicker,
                    style: TextButton.styleFrom(
                      foregroundColor: tokens.textSecondary,
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                      minimumSize: Size.zero,
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    ),
                    icon: const Icon(Icons.launch, size: 14),
                    label: const Text('System Picker', style: TextStyle(fontSize: 11)),
                  ),
                  IconButton(
                    tooltip: 'Close',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 26, minHeight: 26),
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              // Path bar + Up button + Hidden toggle
              Row(
                children: <Widget>[
                  IconButton(
                    tooltip: 'Parent Folder (..)',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 28, minHeight: 28),
                    icon: Icon(Icons.arrow_upward, size: 16, color: tokens.textPrimary),
                    onPressed: _parentDir.isNotEmpty && _parentDir != _currentDir
                        ? () => _loadDir(_parentDir)
                        : null,
                  ),
                  const SizedBox(width: 4),
                  Expanded(
                    child: SizedBox(
                      height: 30,
                      child: TextField(
                        key: const Key('mach_folder_picker_path'),
                        controller: _pathController,
                        onSubmitted: (String v) => _loadDir(v.trim()),
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontSize: 12,
                          fontFamily: kMachCodeFontFamily,
                        ),
                        decoration: InputDecoration(
                          isDense: true,
                          contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                          filled: true,
                          fillColor: tokens.canvasBg,
                          border: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(4),
                            borderSide: BorderSide(color: tokens.borderSubtle),
                          ),
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 6),
                  Tooltip(
                    message: _showHidden ? 'Hide Dotfiles' : 'Show Hidden Folders',
                    child: InkWell(
                      onTap: () {
                        setState(() => _showHidden = !_showHidden);
                        _loadDir(_currentDir);
                      },
                      borderRadius: BorderRadius.circular(4),
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 5),
                        decoration: BoxDecoration(
                          color: _showHidden ? tokens.selectionBg : Colors.transparent,
                          borderRadius: BorderRadius.circular(4),
                          border: Border.all(
                            color: _showHidden ? tokens.accent : tokens.borderSubtle,
                          ),
                        ),
                        child: Text(
                          '.*',
                          style: TextStyle(
                            color: _showHidden ? tokens.textPrimary : tokens.textSecondary,
                            fontSize: 11,
                            fontFamily: kMachCodeFontFamily,
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
              if (_quickRoots.isNotEmpty) ...<Widget>[
                const SizedBox(height: 8),
                Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  children: _quickRoots.map((Map<String, dynamic> r) {
                    final String label = (r['label'] as String?) ?? '';
                    final String p = (r['path'] as String?) ?? '';
                    final bool active = p == _currentDir;
                    return InkWell(
                      onTap: () => _loadDir(p),
                      borderRadius: BorderRadius.circular(4),
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                        decoration: BoxDecoration(
                          color: active ? tokens.selectionBg : tokens.foldBadgeBg,
                          borderRadius: BorderRadius.circular(4),
                          border: Border.all(color: active ? tokens.accent : tokens.borderSubtle),
                        ),
                        child: Text(
                          label,
                          style: TextStyle(
                            color: active ? tokens.textPrimary : tokens.textSecondary,
                            fontSize: 11,
                          ),
                        ),
                      ),
                    );
                  }).toList(growable: false),
                ),
              ],
              const SizedBox(height: 8),
              // Visual directory list
              Expanded(
                child: Container(
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                    border: Border.all(color: tokens.borderSubtle),
                  ),
                  child: _loading
                      ? Center(
                          child: Text(
                            'Loading folders…',
                            style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                          ),
                        )
                      : _dirs.isEmpty
                          ? Center(
                              child: Text(
                                'No subfolders in $_currentDir',
                                style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                              ),
                            )
                          : ListView.builder(
                              padding: const EdgeInsets.all(4),
                              itemCount: _dirs.length,
                              itemBuilder: (BuildContext ctx, int idx) {
                                final Map<String, dynamic> d = _dirs[idx];
                                final String name = (d['name'] as String?) ?? '';
                                final String full = (d['path'] as String?) ?? '';
                                final String badge = (d['projectBadge'] as String?) ?? '';
                                final bool isSel = _selectedPath == full;
                                return InkWell(
                                  borderRadius: BorderRadius.circular(4),
                                  onTap: () {
                                    final DateTime now = DateTime.now();
                                    final bool isDoubleClick = _lastTapPath == full &&
                                        now.difference(_lastTapAt).inMilliseconds < 400;
                                    _lastTapPath = full;
                                    _lastTapAt = now;
                                    if (isDoubleClick) {
                                      _loadDir(full);
                                      return;
                                    }
                                    setState(() {
                                      _selectedPath = full;
                                      _pathController.text = full;
                                    });
                                  },
                                  child: Container(
                                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                                    decoration: BoxDecoration(
                                      color: isSel ? tokens.selectionBg : Colors.transparent,
                                      borderRadius: BorderRadius.circular(4),
                                      border: Border.all(
                                        color: isSel ? tokens.accent : Colors.transparent,
                                      ),
                                    ),
                                    child: Row(
                                      children: <Widget>[
                                        Icon(
                                          badge.isNotEmpty
                                              ? Icons.folder_special_outlined
                                              : Icons.folder_outlined,
                                          size: 16,
                                          color: badge.isNotEmpty ? tokens.accent : tokens.textSecondary,
                                        ),
                                        const SizedBox(width: 8),
                                        Expanded(
                                          child: Text(
                                            name,
                                            maxLines: 1,
                                            overflow: TextOverflow.ellipsis,
                                            style: TextStyle(
                                              color: tokens.textPrimary,
                                              fontSize: 12,
                                              fontWeight: isSel ? FontWeight.w600 : FontWeight.w400,
                                            ),
                                          ),
                                        ),
                                        if (badge.isNotEmpty) ...<Widget>[
                                          Container(
                                            padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                                            decoration: BoxDecoration(
                                              color: tokens.foldBadgeBg,
                                              borderRadius: BorderRadius.circular(3),
                                              border: Border.all(color: tokens.borderSubtle),
                                            ),
                                            child: Text(
                                              badge,
                                              style: TextStyle(color: tokens.accent, fontSize: 10),
                                            ),
                                          ),
                                          const SizedBox(width: 6),
                                        ],
                                        InkWell(
                                          onTap: () => _loadDir(full),
                                          child: Tooltip(
                                            message: 'Enter $name',
                                            child: Padding(
                                              padding: const EdgeInsets.all(2),
                                              child: Icon(
                                                Icons.chevron_right,
                                                size: 15,
                                                color: tokens.textSecondary,
                                              ),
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
              ),
              if (_error.isNotEmpty) ...<Widget>[
                const SizedBox(height: 6),
                Text(_error, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
              ],
              const SizedBox(height: 10),
              Row(
                children: <Widget>[
                  Expanded(
                    child: Text(
                      'Selected: ${_selectedPath.isEmpty ? _currentDir : _selectedPath}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textSecondary,
                        fontSize: 10.5,
                        fontFamily: kMachCodeFontFamily,
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  TextButton(
                    onPressed: () => Navigator.of(context).pop(),
                    child: const Text('Cancel'),
                  ),
                  if (widget.allowNewWindow) ...<Widget>[
                    const SizedBox(width: 6),
                    OutlinedButton.icon(
                      key: const Key('mach_folder_open_new_window_btn'),
                      onPressed: () => _confirm(newWindow: true),
                      style: OutlinedButton.styleFrom(
                        foregroundColor: tokens.textPrimary,
                        side: BorderSide(color: tokens.borderSubtle),
                        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                      ),
                      icon: const Icon(Icons.open_in_new, size: 14),
                      label: const Text('New Window', style: TextStyle(fontSize: 11.5)),
                    ),
                  ],
                  const SizedBox(width: 6),
                  ElevatedButton(
                    key: const Key('mach_folder_confirm_btn'),
                    onPressed: () => _confirm(newWindow: false),
                    style: ElevatedButton.styleFrom(
                      backgroundColor: tokens.accent,
                      foregroundColor: tokens.canvasBg,
                      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
                    ),
                    child: Text(widget.confirmLabel, style: const TextStyle(fontSize: 12)),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}

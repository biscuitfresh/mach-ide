import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// IntelliJ-style Local History viewer dialog backed by Mach's content-addressed
/// `.mach/history` store (`vcs.localHistory`, `vcs.localHistoryDiff`, `vcs.restoreHistory`).
class LocalHistoryDialog extends StatefulWidget {
  const LocalHistoryDialog({
    super.key,
    required this.client,
    required this.filePath,
  });

  final MachEngineClient client;
  final String filePath;

  @override
  State<LocalHistoryDialog> createState() => _LocalHistoryDialogState();
}

class _LocalHistoryDialogState extends State<LocalHistoryDialog> {
  List<Map<String, dynamic>> _records = const <Map<String, dynamic>>[];
  int _selectedIdx = 0;
  List<String> _diffLines = const <String>[];
  bool _loading = true;
  bool _restoring = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _loadHistory();
  }

  Future<void> _loadHistory() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.localHistory',
        <String, dynamic>{'path': widget.filePath},
      );
      if (!mounted) return;
      final List<Map<String, dynamic>> list = (raw is List<dynamic> ? raw : const <dynamic>[])
          .whereType<Map<String, dynamic>>()
          .toList()
          .reversed
          .toList(growable: false);
      setState(() {
        _records = list;
        _selectedIdx = 0;
        _loading = false;
      });
      if (list.isNotEmpty) {
        await _loadDiffFor(0);
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _error = err.toString();
          _loading = false;
        });
      }
    }
  }

  Future<void> _loadDiffFor(int idx) async {
    if (idx < 0 || idx >= _records.length) return;
    final String sha = (_records[idx]['sha256'] as String?) ?? '';
    setState(() {
      _selectedIdx = idx;
      _diffLines = const <String>['Loading diff…'];
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'vcs.localHistoryDiff',
        <String, dynamic>{'path': widget.filePath, 'sha256': sha},
      );
      if (!mounted) return;
      final List<String> lines = <String>[];
      if (raw is Map<String, dynamic>) {
        final List<dynamic> hunks = raw['hunks'] as List<dynamic>? ?? const <dynamic>[];
        for (final dynamic h in hunks) {
          if (h is Map<String, dynamic>) {
            final String patch = (h['patchText'] as String?) ?? '';
            if (patch.isNotEmpty) {
              lines.addAll(patch.split('\n'));
            }
          }
        }
      }
      setState(() {
        _diffLines = lines.isEmpty
            ? const <String>['Snapshot matches current file contents identically.']
            : lines;
      });
    } catch (err) {
      if (mounted) {
        setState(() => _diffLines = <String>['Diff failed: $err']);
      }
    }
  }

  Future<void> _restoreSelected() async {
    if (_selectedIdx < 0 || _selectedIdx >= _records.length) return;
    final String sha = (_records[_selectedIdx]['sha256'] as String?) ?? '';
    if (sha.isEmpty) return;
    setState(() {
      _restoring = true;
      _error = null;
    });
    try {
      await widget.client.dispatchCommand(
        'vcs.restoreHistory',
        <String, dynamic>{'path': widget.filePath, 'sha256': sha},
      );
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } catch (err) {
      if (mounted) {
        setState(() {
          _error = err.toString();
          _restoring = false;
        });
      }
    }
  }

  String _formatTimestamp(String iso) {
    if (iso.isEmpty) return '';
    return iso.replaceFirst('T', ' ').replaceFirst('Z', ' UTC').split('.').first;
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final String shortName = widget.filePath.split('/').last;

    return AlertDialog(
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      titlePadding: const EdgeInsets.fromLTRB(16, 14, 16, 8),
      contentPadding: const EdgeInsets.fromLTRB(16, 4, 16, 12),
      title: Row(
        children: <Widget>[
          Icon(Icons.history, size: 18, color: tokens.accent),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              'Local History · $shortName',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 15,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
          Text(
            '${_records.length} snapshot${_records.length == 1 ? '' : 's'}',
            style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
          ),
        ],
      ),
      content: SizedBox(
        width: 720,
        height: 410,
        child: _loading
            ? Center(
                child: Text(
                  'Loading Local History…',
                  style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                ),
              )
            : _records.isEmpty
                ? Center(
                    child: Text(
                      'No Local History snapshots recorded for $shortName yet.\nSave or auto-save the file to record snapshots.',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                    ),
                  )
                : Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      if (_error != null)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 6),
                          child: Text(
                            _error!,
                            style: TextStyle(color: tokens.errorRed, fontSize: 11.5),
                          ),
                        ),
                      Expanded(
                        child: Row(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: <Widget>[
                            SizedBox(
                              width: 245,
                              child: Container(
                                decoration: BoxDecoration(
                                  color: tokens.canvasBg,
                                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                  border: Border.all(color: tokens.borderSubtle),
                                ),
                                child: ListView.builder(
                                  itemCount: _records.length,
                                  itemBuilder: (BuildContext ctx, int idx) {
                                    final Map<String, dynamic> rec = _records[idx];
                                    final String label = (rec['label'] as String?) ?? 'save';
                                    final String ts = _formatTimestamp(
                                      (rec['savedAt'] as String?) ?? '',
                                    );
                                    final int bytes = (rec['bytes'] as num?)?.toInt() ?? 0;
                                    final bool active = idx == _selectedIdx;
                                    return InkWell(
                                      onTap: () => _loadDiffFor(idx),
                                      child: Container(
                                        padding: const EdgeInsets.symmetric(
                                          horizontal: 10,
                                          vertical: 7,
                                        ),
                                        color: active ? tokens.selectionBg : Colors.transparent,
                                        child: Column(
                                          crossAxisAlignment: CrossAxisAlignment.start,
                                          children: <Widget>[
                                            Row(
                                              children: <Widget>[
                                                Container(
                                                  padding: const EdgeInsets.symmetric(
                                                    horizontal: 5,
                                                    vertical: 1,
                                                  ),
                                                  decoration: BoxDecoration(
                                                    color: tokens.foldBadgeBg,
                                                    borderRadius: BorderRadius.circular(3),
                                                  ),
                                                  child: Text(
                                                    label,
                                                    style: TextStyle(
                                                      color: tokens.accent,
                                                      fontFamily: kMachCodeFontFamily,
                                                      fontSize: 10.5,
                                                      fontWeight: FontWeight.w600,
                                                    ),
                                                  ),
                                                ),
                                                const Spacer(),
                                                Text(
                                                  '$bytes B',
                                                  style: TextStyle(
                                                    color: tokens.textSecondary,
                                                    fontSize: 10.5,
                                                  ),
                                                ),
                                              ],
                                            ),
                                            if (ts.isNotEmpty) ...<Widget>[
                                              const SizedBox(height: 3),
                                              Text(
                                                ts,
                                                maxLines: 1,
                                                overflow: TextOverflow.ellipsis,
                                                style: TextStyle(
                                                  color: tokens.textSecondary,
                                                  fontSize: 10.5,
                                                ),
                                              ),
                                            ],
                                          ],
                                        ),
                                      ),
                                    );
                                  },
                                ),
                              ),
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Container(
                                padding: const EdgeInsets.all(10),
                                decoration: BoxDecoration(
                                  color: tokens.canvasBg,
                                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                  border: Border.all(color: tokens.borderSubtle),
                                ),
                                child: ListView.builder(
                                  itemCount: _diffLines.length,
                                  itemBuilder: (BuildContext ctx, int i) {
                                    final String line = _diffLines[i];
                                    Color color = tokens.textPrimary;
                                    if (line.startsWith('+') && !line.startsWith('+++')) {
                                      color = tokens.runGreen;
                                    } else if (line.startsWith('-') && !line.startsWith('---')) {
                                      color = tokens.errorRed;
                                    } else if (line.startsWith('@@')) {
                                      color = tokens.accent;
                                    }
                                    return Text(
                                      line,
                                      style: TextStyle(
                                        color: color,
                                        fontFamily: kMachCodeFontFamily,
                                        fontSize: 11.5,
                                        height: 1.35,
                                      ),
                                    );
                                  },
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: Text('Close', style: TextStyle(color: tokens.textSecondary)),
        ),
        if (_records.isNotEmpty)
          ElevatedButton.icon(
            key: const Key('mach_local_history_restore_btn'),
            style: ElevatedButton.styleFrom(
              backgroundColor: tokens.accent,
              foregroundColor: tokens.canvasBg,
            ),
            onPressed: _restoring ? null : _restoreSelected,
            icon: const Icon(Icons.restore, size: 15),
            label: const Text('Restore Snapshot'),
          ),
      ],
    );
  }
}

import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// IntelliJ-style 3-way Git merge conflict resolver dialog (`vcs.threeWayMerge`).
///
/// Displays OURS (HEAD), BASE (common ancestor), and THEIRS (incoming) side by
/// side per conflict region with one-click resolution choices.
class ThreeWayMergeDialog extends StatefulWidget {
  const ThreeWayMergeDialog({
    super.key,
    required this.client,
    required this.conflictDoc,
    required this.onResolved,
  });

  final MachEngineClient client;
  final Map<String, dynamic> conflictDoc;
  final ValueChanged<String> onResolved;

  @override
  State<ThreeWayMergeDialog> createState() => _ThreeWayMergeDialogState();
}

class _ThreeWayMergeDialogState extends State<ThreeWayMergeDialog> {
  final Map<int, String> _choices = <int, String>{};
  bool _applying = false;
  String? _error;

  List<Map<String, dynamic>> get _regions {
    final List<dynamic> raw =
        widget.conflictDoc['regions'] as List<dynamic>? ?? const <dynamic>[];
    return raw.whereType<Map<String, dynamic>>().toList(growable: false);
  }

  Future<void> _applyResolutions() async {
    setState(() {
      _applying = true;
      _error = null;
    });
    final String path = (widget.conflictDoc['path'] as String?) ?? '';
    final Map<String, dynamic> resolutions = <String, dynamic>{};
    for (int i = 0; i < _regions.length; i++) {
      resolutions['$i'] = <String, dynamic>{
        'choice': _choices[i] ?? 'ours',
      };
    }
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'vcs.threeWayMerge',
        <String, dynamic>{
          'path': path,
          'resolutions': resolutions,
          'apply': true,
          'stageAfter': true,
        },
      );
      if (!mounted) return;
      final bool ok = res is Map<String, dynamic> && (res['applied'] as bool? ?? false);
      if (ok) {
        widget.onResolved(path);
        Navigator.of(context).pop();
      } else {
        setState(() {
          _applying = false;
          _error = 'Merge resolution was not applied';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _applying = false;
          _error = 'vcs.threeWayMerge failed: $err';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final String path = (widget.conflictDoc['path'] as String?) ?? '';
    final String oursLabel = (widget.conflictDoc['oursLabel'] as String?) ?? 'HEAD';
    final String theirsLabel = (widget.conflictDoc['theirsLabel'] as String?) ?? 'THEIRS';
    final List<Map<String, dynamic>> regions = _regions;

    return Dialog(
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 820, maxHeight: 520),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(Icons.merge_type, size: 18, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      '3-Way Merge Resolver — $path (${regions.length} conflict${regions.length == 1 ? '' : 's'})',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontWeight: FontWeight.w600,
                        fontSize: 13.5,
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip: 'Close',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              if (_error != null) ...<Widget>[
                const SizedBox(height: 6),
                Text(_error!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
              ],
              const SizedBox(height: 8),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 8),
              Expanded(
                child: regions.isEmpty
                    ? Center(
                        child: Text(
                          'No conflict markers in $path',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                        ),
                      )
                    : ListView.separated(
                        itemCount: regions.length,
                        separatorBuilder: (_, _) => const SizedBox(height: 10),
                        itemBuilder: (BuildContext ctx, int idx) {
                          final Map<String, dynamic> reg = regions[idx];
                          final String choice = _choices[idx] ?? 'ours';
                          return Container(
                            padding: const EdgeInsets.all(8),
                            decoration: BoxDecoration(
                              color: tokens.canvasBg,
                              borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                              border: Border.all(color: tokens.borderSubtle),
                            ),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.stretch,
                              children: <Widget>[
                                Wrap(
                                  spacing: 6,
                                  runSpacing: 4,
                                  crossAxisAlignment: WrapCrossAlignment.center,
                                  children: <Widget>[
                                    Text(
                                      'Conflict #${idx + 1}',
                                      style: TextStyle(
                                        color: tokens.textPrimary,
                                        fontWeight: FontWeight.w600,
                                        fontSize: 12,
                                      ),
                                    ),
                                    _choiceButton(tokens, idx, 'ours', 'Accept Ours ($oursLabel)', choice),
                                    _choiceButton(tokens, idx, 'theirs', 'Accept Theirs ($theirsLabel)', choice),
                                    _choiceButton(tokens, idx, 'both_ours_first', 'Accept Both', choice),
                                    if (((reg['baseText'] as String?) ?? '').isNotEmpty)
                                      _choiceButton(tokens, idx, 'base', 'Keep Base', choice),
                                  ],
                                ),
                                const SizedBox(height: 8),
                                Row(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: <Widget>[
                                    Expanded(
                                      child: _paneColumn(
                                        tokens,
                                        'OURS ($oursLabel)',
                                        (reg['oursText'] as String?) ?? '',
                                        highlighted: choice == 'ours' || choice == 'both_ours_first',
                                      ),
                                    ),
                                    const SizedBox(width: 6),
                                    Expanded(
                                      child: _paneColumn(
                                        tokens,
                                        'BASE',
                                        (reg['baseText'] as String?) ?? '(no base recorded)',
                                        highlighted: choice == 'base',
                                      ),
                                    ),
                                    const SizedBox(width: 6),
                                    Expanded(
                                      child: _paneColumn(
                                        tokens,
                                        'THEIRS ($theirsLabel)',
                                        (reg['theirsText'] as String?) ?? '',
                                        highlighted: choice == 'theirs' || choice == 'both_ours_first',
                                      ),
                                    ),
                                  ],
                                ),
                              ],
                            ),
                          );
                        },
                      ),
              ),
              const SizedBox(height: 10),
              Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: <Widget>[
                  TextButton(
                    onPressed: _applying ? null : () => Navigator.of(context).pop(),
                    child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
                  ),
                  const SizedBox(width: 8),
                  ElevatedButton(
                    style: ElevatedButton.styleFrom(
                      backgroundColor: tokens.accent,
                      foregroundColor: tokens.canvasBg,
                    ),
                    onPressed: _applying || regions.isEmpty ? null : _applyResolutions,
                    child: Text(_applying ? 'Applying…' : 'Apply & Stage Resolution'),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _choiceButton(
    MachTokens tokens,
    int regionIdx,
    String value,
    String label,
    String activeValue,
  ) {
    final bool selected = value == activeValue;
    return InkWell(
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      onTap: () => setState(() => _choices[regionIdx] = value),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
        decoration: BoxDecoration(
          color: selected ? tokens.selectionBg : tokens.panelBg,
          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
          border: Border.all(color: selected ? tokens.accent : tokens.borderSubtle),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: selected ? tokens.textPrimary : tokens.textSecondary,
            fontSize: 11,
            fontWeight: selected ? FontWeight.w600 : FontWeight.w400,
          ),
        ),
      ),
    );
  }

  Widget _paneColumn(
    MachTokens tokens,
    String title,
    String body, {
    required bool highlighted,
  }) {
    return Container(
      padding: const EdgeInsets.all(6),
      decoration: BoxDecoration(
        color: highlighted ? tokens.activeLineBg : tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: highlighted ? tokens.accent : tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: <Widget>[
          Text(
            title,
            style: TextStyle(
              color: tokens.textSecondary,
              fontSize: 10,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            body,
            style: TextStyle(
              color: tokens.textPrimary,
              fontFamily: 'monospace',
              fontSize: 11.5,
            ),
          ),
        ],
      ),
    );
  }
}

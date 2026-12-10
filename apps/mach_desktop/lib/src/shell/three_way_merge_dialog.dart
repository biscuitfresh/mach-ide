import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// IntelliJ-caliber 3-way Git merge conflict studio (`vcs.threeWayMerge`).
///
/// Displays OURS (HEAD), BASE (common ancestor), and THEIRS (incoming) side by
/// side per conflict region with bulk actions, conflict stepper, inline custom
/// editing, and a live full-file merged result preview.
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
  final Set<int> _explicitlyDecided = <int>{};
  final Map<int, TextEditingController> _customControllers = <int, TextEditingController>{};
  final Map<int, FocusNode> _customFocusNodes = <int, FocusNode>{};
  int _activeRegion = 0;
  bool _stageAfter = true;
  bool _applying = false;
  String? _error;

  List<Map<String, dynamic>> get _regions {
    final List<dynamic> raw =
        widget.conflictDoc['regions'] as List<dynamic>? ?? const <dynamic>[];
    return raw.whereType<Map<String, dynamic>>().toList(growable: false);
  }

  List<Map<String, dynamic>> get _segments {
    final List<dynamic> raw =
        widget.conflictDoc['segments'] as List<dynamic>? ?? const <dynamic>[];
    return raw.whereType<Map<String, dynamic>>().toList(growable: false);
  }

  @override
  void dispose() {
    for (final TextEditingController c in _customControllers.values) {
      c.dispose();
    }
    for (final FocusNode f in _customFocusNodes.values) {
      f.dispose();
    }
    super.dispose();
  }

  String _resolvedTextForRegion(int idx, Map<String, dynamic> reg) {
    final String choice = _choices[idx] ?? 'ours';
    final String ours = (reg['oursText'] as String?) ?? '';
    final String base = (reg['baseText'] as String?) ?? '';
    final String theirs = (reg['theirsText'] as String?) ?? '';
    switch (choice) {
      case 'theirs':
        return theirs;
      case 'base':
        return base;
      case 'both_ours_first':
        if (ours.isEmpty) return theirs;
        if (theirs.isEmpty) return ours;
        return '$ours\n$theirs';
      case 'both_theirs_first':
        if (theirs.isEmpty) return ours;
        if (ours.isEmpty) return theirs;
        return '$theirs\n$ours';
      case 'custom':
        return _customControllers[idx]?.text ?? ours;
      case 'ours':
      default:
        return ours;
    }
  }

  void _selectChoice(int idx, String choice) {
    final List<Map<String, dynamic>> regs = _regions;
    if (choice == 'custom' && idx >= 0 && idx < regs.length) {
      final String seed = _resolvedTextForRegion(idx, regs[idx]);
      _customControllers.putIfAbsent(idx, () => TextEditingController(text: seed));
      _customFocusNodes.putIfAbsent(idx, FocusNode.new);
    }
    setState(() {
      _choices[idx] = choice;
      _explicitlyDecided.add(idx);
      _activeRegion = idx;
    });
  }

  void _applyBulkChoice(String choice) {
    final List<Map<String, dynamic>> regs = _regions;
    setState(() {
      for (int i = 0; i < regs.length; i++) {
        _choices[i] = choice;
        _explicitlyDecided.add(i);
      }
    });
  }

  List<_PreviewLine> _buildMergedPreviewLines() {
    final List<Map<String, dynamic>> regs = _regions;
    final List<Map<String, dynamic>> segs = _segments;
    final List<_PreviewLine> out = <_PreviewLine>[];
    int lineNum = 1;

    if (segs.isNotEmpty) {
      for (final Map<String, dynamic> seg in segs) {
        final bool isConflict = seg['isConflict'] == true;
        if (!isConflict) {
          final String txt = (seg['text'] as String?) ?? '';
          if (txt.isEmpty) continue;
          for (final String ln in txt.split('\n')) {
            out.add(_PreviewLine(lineNumber: lineNum++, text: ln, fromConflict: false));
          }
        } else {
          final int idx = (seg['conflictIndex'] as num?)?.toInt() ?? 0;
          final Map<String, dynamic> reg =
              idx >= 0 && idx < regs.length ? regs[idx] : const <String, dynamic>{};
          final String resolved = _resolvedTextForRegion(idx, reg);
          final String choice = _choices[idx] ?? 'ours';
          for (final String ln in resolved.split('\n')) {
            out.add(
              _PreviewLine(
                lineNumber: lineNum++,
                text: ln,
                fromConflict: true,
                conflictIndex: idx,
                choice: choice,
              ),
            );
          }
        }
      }
      return out;
    }

    for (int i = 0; i < regs.length; i++) {
      final String resolved = _resolvedTextForRegion(i, regs[i]);
      final String choice = _choices[i] ?? 'ours';
      for (final String ln in resolved.split('\n')) {
        out.add(
          _PreviewLine(
            lineNumber: lineNum++,
            text: ln,
            fromConflict: true,
            conflictIndex: i,
            choice: choice,
          ),
        );
      }
    }
    return out;
  }

  Future<void> _applyResolutions() async {
    setState(() {
      _applying = true;
      _error = null;
    });
    final String path = (widget.conflictDoc['path'] as String?) ?? '';
    final Map<String, dynamic> resolutions = <String, dynamic>{};
    for (int i = 0; i < _regions.length; i++) {
      final String ch = _choices[i] ?? 'ours';
      resolutions['$i'] = <String, dynamic>{
        'choice': ch,
        if (ch == 'custom') 'customText': _customControllers[i]?.text ?? '',
      };
    }
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'vcs.threeWayMerge',
        <String, dynamic>{
          'path': path,
          'resolutions': resolutions,
          'apply': true,
          'stageAfter': _stageAfter,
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
    final Size vp = MediaQuery.sizeOf(context);
    final String path = (widget.conflictDoc['path'] as String?) ?? '';
    final String oursLabel = (widget.conflictDoc['oursLabel'] as String?) ?? 'HEAD';
    final String theirsLabel = (widget.conflictDoc['theirsLabel'] as String?) ?? 'THEIRS';
    final List<Map<String, dynamic>> regions = _regions;
    final int decidedCount = _explicitlyDecided.length;
    final bool allDecided = regions.isNotEmpty && decidedCount >= regions.length;
    final List<_PreviewLine> previewLines = _buildMergedPreviewLines();

    final double dialogW = (vp.width - 48).clamp(520.0, 1080.0);
    final double dialogH = (vp.height - 48).clamp(420.0, 660.0);

    return Dialog(
      backgroundColor: tokens.panelBg,
      insetPadding: const EdgeInsets.all(20),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: SizedBox(
        width: dialogW,
        height: dialogH,
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              // ── Header Bar ─────────────────────────────────────────────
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
                  if (regions.isNotEmpty) ...<Widget>[
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                      decoration: BoxDecoration(
                        color: (allDecided ? tokens.runGreen : tokens.accent)
                            .withValues(alpha: 0.14),
                        borderRadius: BorderRadius.circular(10),
                        border: Border.all(
                          color: (allDecided ? tokens.runGreen : tokens.accent)
                              .withValues(alpha: 0.45),
                        ),
                      ),
                      child: Text(
                        '$decidedCount / ${regions.length} chosen',
                        style: TextStyle(
                          color: allDecided ? tokens.runGreen : tokens.textPrimary,
                          fontSize: 11,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                  ],
                  IconButton(
                    tooltip: 'Close',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              if (regions.isNotEmpty) ...<Widget>[
                const SizedBox(height: 8),
                // ── Bulk Actions & Conflict Stepper Toolbar ──────────────
                Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: <Widget>[
                    Text(
                      'Bulk:',
                      style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                    ),
                    _toolbarPill(
                      tokens,
                      label: 'All Ours',
                      icon: Icons.west,
                      color: tokens.runGreen,
                      onTap: () => _applyBulkChoice('ours'),
                    ),
                    _toolbarPill(
                      tokens,
                      label: 'All Theirs',
                      icon: Icons.east,
                      color: tokens.accent,
                      onTap: () => _applyBulkChoice('theirs'),
                    ),
                    _toolbarPill(
                      tokens,
                      label: 'All Both',
                      icon: Icons.call_merge,
                      color: tokens.textPrimary,
                      onTap: () => _applyBulkChoice('both_ours_first'),
                    ),
                    if (regions.length > 1) ...<Widget>[
                      const SizedBox(width: 8),
                      _toolbarPill(
                        tokens,
                        label: 'Prev',
                        icon: Icons.keyboard_arrow_up,
                        color: tokens.textSecondary,
                        onTap: () => setState(() {
                          _activeRegion = (_activeRegion - 1 + regions.length) % regions.length;
                        }),
                      ),
                      _toolbarPill(
                        tokens,
                        label: 'Next',
                        icon: Icons.keyboard_arrow_down,
                        color: tokens.textSecondary,
                        onTap: () => setState(() {
                          _activeRegion = (_activeRegion + 1) % regions.length;
                        }),
                      ),
                      for (int i = 0; i < regions.length; i++)
                        _conflictChip(tokens, i),
                    ],
                  ],
                ),
              ],
              if (_error != null) ...<Widget>[
                const SizedBox(height: 6),
                Text(_error!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
              ],
              const SizedBox(height: 8),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 8),

              // ── Upper: Per-Conflict 3-Way Comparison Cards ─────────────
              Expanded(
                flex: 3,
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
                          return _buildConflictCard(
                            tokens,
                            idx,
                            regions[idx],
                            oursLabel: oursLabel,
                            theirsLabel: theirsLabel,
                          );
                        },
                      ),
              ),

              // ── Lower: Live Full-File Merged Result Preview ────────────
              if (regions.isNotEmpty) ...<Widget>[
                const SizedBox(height: 8),
                Expanded(
                  flex: 2,
                  child: Container(
                    decoration: BoxDecoration(
                      color: tokens.canvasBg,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                      border: Border.all(color: tokens.borderSubtle),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: <Widget>[
                        Container(
                          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                          decoration: BoxDecoration(
                            color: tokens.headerBg,
                            border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
                          ),
                          child: Row(
                            children: <Widget>[
                              Icon(Icons.fact_check_outlined, size: 13, color: tokens.runGreen),
                              const SizedBox(width: 6),
                              Text(
                                'Merged Result Preview',
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              const SizedBox(width: 8),
                              Expanded(
                                child: Text(
                                  '· 0 conflict markers remaining · ${previewLines.length} lines',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                                ),
                              ),
                            ],
                          ),
                        ),
                        Expanded(
                          child: SingleChildScrollView(
                            padding: const EdgeInsets.all(8),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.stretch,
                              children: <Widget>[
                                for (final _PreviewLine pl in previewLines)
                                  Container(
                                    padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                                    decoration: pl.fromConflict
                                        ? BoxDecoration(
                                            color: (pl.choice == 'theirs'
                                                    ? tokens.accent
                                                    : tokens.runGreen)
                                                .withValues(alpha: 0.10),
                                            border: Border(
                                              left: BorderSide(
                                                width: 2.5,
                                                color: pl.choice == 'theirs'
                                                    ? tokens.accent
                                                    : tokens.runGreen,
                                              ),
                                            ),
                                          )
                                        : null,
                                    child: Text.rich(
                                      TextSpan(
                                        children: <InlineSpan>[
                                          TextSpan(
                                            text: '${pl.lineNumber.toString().padLeft(3)}  ',
                                            style: TextStyle(
                                              color: tokens.textSecondary,
                                              fontFamily: kMachCodeFontFamily,
                                              fontSize: 11,
                                            ),
                                          ),
                                          TextSpan(
                                            text: pl.text,
                                            style: TextStyle(
                                              color: pl.fromConflict
                                                  ? tokens.textPrimary
                                                  : tokens.textSecondary,
                                              fontFamily: kMachCodeFontFamily,
                                              fontFeatures: kMachNoLigaturesFeatures,
                                              fontSize: 11.5,
                                            ),
                                          ),
                                        ],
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
                ),
              ],

              const SizedBox(height: 10),
              // ── Footer Actions ─────────────────────────────────────────
              Row(
                children: <Widget>[
                  Expanded(
                    child: Align(
                      alignment: Alignment.centerLeft,
                      child: InkWell(
                        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                        onTap: () => setState(() => _stageAfter = !_stageAfter),
                        child: Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 4),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: <Widget>[
                              Icon(
                                _stageAfter ? Icons.check_box : Icons.check_box_outline_blank,
                                size: 15,
                                color: _stageAfter ? tokens.accent : tokens.textSecondary,
                              ),
                              const SizedBox(width: 5),
                              Flexible(
                                child: Text(
                                  'Stage after apply',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  TextButton(
                    onPressed: _applying ? null : () => Navigator.of(context).pop(),
                    child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
                  ),
                  const SizedBox(width: 6),
                  ElevatedButton.icon(
                    style: ElevatedButton.styleFrom(
                      backgroundColor: tokens.accent,
                      foregroundColor: tokens.canvasBg,
                      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                    ),
                    onPressed: _applying || regions.isEmpty ? null : _applyResolutions,
                    icon: const Icon(Icons.done_all, size: 14),
                    label: Text(
                      _applying
                          ? 'Applying…'
                          : (_stageAfter ? 'Apply & Stage Resolution' : 'Apply Resolution'),
                      style: const TextStyle(fontSize: 12),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildConflictCard(
    MachTokens tokens,
    int idx,
    Map<String, dynamic> reg, {
    required String oursLabel,
    required String theirsLabel,
  }) {
    final String choice = _choices[idx] ?? 'ours';
    final bool decided = _explicitlyDecided.contains(idx);
    final bool isActive = _activeRegion == idx;
    final String oursText = (reg['oursText'] as String?) ?? '';
    final String baseText = (reg['baseText'] as String?) ?? '';
    final String theirsText = (reg['theirsText'] as String?) ?? '';

    return Container(
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: tokens.canvasBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
        border: Border.all(
          color: isActive ? tokens.accent.withValues(alpha: 0.65) : tokens.borderSubtle,
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Wrap(
            spacing: 6,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: <Widget>[
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                decoration: BoxDecoration(
                  color: (decided ? tokens.runGreen : tokens.accent).withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: <Widget>[
                    Icon(
                      decided ? Icons.check_circle : Icons.warning_amber_rounded,
                      size: 12,
                      color: decided ? tokens.runGreen : tokens.accent,
                    ),
                    const SizedBox(width: 4),
                    Text(
                      'Conflict #${idx + 1}',
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontWeight: FontWeight.w600,
                        fontSize: 11.5,
                      ),
                    ),
                  ],
                ),
              ),
              _choiceButton(tokens, idx, 'ours', 'Accept Ours ($oursLabel)', choice),
              _choiceButton(tokens, idx, 'theirs', 'Accept Theirs ($theirsLabel)', choice),
              _choiceButton(tokens, idx, 'both_ours_first', 'Accept Both', choice),
              _choiceButton(tokens, idx, 'both_theirs_first', 'Both (Theirs First)', choice),
              if (baseText.isNotEmpty)
                _choiceButton(tokens, idx, 'base', 'Keep Base', choice),
              _choiceButton(tokens, idx, 'custom', 'Custom Edit', choice),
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
                  oursText,
                  accentColor: tokens.runGreen,
                  highlighted: choice == 'ours' ||
                      choice == 'both_ours_first' ||
                      choice == 'both_theirs_first',
                  quickLabel: 'Use »',
                  onQuickSelect: () => _selectChoice(idx, 'ours'),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: _paneColumn(
                  tokens,
                  'BASE (Ancestor)',
                  baseText.isEmpty ? '(no base recorded)' : baseText,
                  accentColor: tokens.textSecondary,
                  highlighted: choice == 'base',
                  quickLabel: baseText.isNotEmpty ? 'Keep' : null,
                  onQuickSelect: baseText.isNotEmpty ? () => _selectChoice(idx, 'base') : null,
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: _paneColumn(
                  tokens,
                  'THEIRS ($theirsLabel)',
                  theirsText,
                  accentColor: tokens.accent,
                  highlighted: choice == 'theirs' ||
                      choice == 'both_ours_first' ||
                      choice == 'both_theirs_first',
                  quickLabel: '« Use',
                  onQuickSelect: () => _selectChoice(idx, 'theirs'),
                ),
              ),
            ],
          ),
          if (choice == 'custom') ...<Widget>[
            const SizedBox(height: 8),
            Container(
              padding: const EdgeInsets.all(8),
              decoration: BoxDecoration(
                color: tokens.panelBg,
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                border: Border.all(color: tokens.accent),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    'CUSTOM MERGED OUTPUT (Conflict #${idx + 1})',
                    style: TextStyle(
                      color: tokens.accent,
                      fontSize: 10,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  const SizedBox(height: 4),
                  EditableText(
                    controller: _customControllers.putIfAbsent(
                      idx,
                      () => TextEditingController(text: oursText),
                    ),
                    focusNode: _customFocusNodes.putIfAbsent(idx, FocusNode.new),
                    maxLines: null,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 11.5,
                    ),
                    cursorColor: tokens.accent,
                    backgroundCursorColor: tokens.selectionBg,
                    onChanged: (_) => setState(() {}),
                  ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _conflictChip(MachTokens tokens, int idx) {
    final bool active = _activeRegion == idx;
    final bool decided = _explicitlyDecided.contains(idx);
    return InkWell(
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      onTap: () => setState(() => _activeRegion = idx),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
        decoration: BoxDecoration(
          color: active ? tokens.selectionBg : tokens.canvasBg,
          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
          border: Border.all(
            color: active
                ? tokens.accent
                : (decided ? tokens.runGreen.withValues(alpha: 0.5) : tokens.borderSubtle),
          ),
        ),
        child: Text(
          decided ? '#${idx + 1} ✓' : '#${idx + 1}',
          style: TextStyle(
            color: decided ? tokens.runGreen : tokens.textPrimary,
            fontSize: 10.5,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    );
  }

  Widget _toolbarPill(
    MachTokens tokens, {
    required String label,
    required IconData icon,
    required Color color,
    required VoidCallback onTap,
  }) {
    return InkWell(
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
        decoration: BoxDecoration(
          color: tokens.canvasBg,
          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Icon(icon, size: 12, color: color),
            const SizedBox(width: 4),
            Text(label, style: TextStyle(color: tokens.textPrimary, fontSize: 11)),
          ],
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
      onTap: () => _selectChoice(regionIdx, value),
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
    required Color accentColor,
    required bool highlighted,
    String? quickLabel,
    VoidCallback? onQuickSelect,
  }) {
    return Container(
      decoration: BoxDecoration(
        color: highlighted ? accentColor.withValues(alpha: 0.08) : tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(
          color: highlighted ? accentColor.withValues(alpha: 0.75) : tokens.borderSubtle,
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
            decoration: BoxDecoration(
              color: accentColor.withValues(alpha: highlighted ? 0.16 : 0.08),
              border: Border(
                bottom: BorderSide(color: tokens.borderSubtle),
              ),
            ),
            child: Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontSize: 10.5,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
                if (quickLabel != null && onQuickSelect != null)
                  InkWell(
                    onTap: onQuickSelect,
                    borderRadius: BorderRadius.circular(3),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                      child: Text(
                        quickLabel,
                        style: TextStyle(
                          color: accentColor,
                          fontSize: 10,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
          Padding(
            padding: const EdgeInsets.all(8),
            child: Text(
              body,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 11.5,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _PreviewLine {
  const _PreviewLine({
    required this.lineNumber,
    required this.text,
    required this.fromConflict,
    this.conflictIndex = -1,
    this.choice = '',
  });

  final int lineNumber;
  final String text;
  final bool fromConflict;
  final int conflictIndex;
  final String choice;
}

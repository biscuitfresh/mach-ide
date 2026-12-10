import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Synchronized Side-by-Side Git Diff Viewer dialog with line numbers,
/// added/deleted/modified row highlights, and per-hunk Stage / Rollback controls.
class SideBySideDiffDialog extends StatelessWidget {
  const SideBySideDiffDialog({
    super.key,
    required this.path,
    required this.staged,
    required this.leftLabel,
    required this.rightLabel,
    required this.rows,
    required this.hunks,
    this.onStageHunk,
    this.onRollbackHunk,
    this.onOpenFile,
  });

  final String path;
  final bool staged;
  final String leftLabel;
  final String rightLabel;
  final List<Map<String, dynamic>> rows;
  final List<Map<String, dynamic>> hunks;
  final ValueChanged<int>? onStageHunk;
  final ValueChanged<int>? onRollbackHunk;
  final VoidCallback? onOpenFile;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    int addedCount = 0;
    int deletedCount = 0;
    int modifiedCount = 0;
    for (final Map<String, dynamic> r in rows) {
      switch (r['kind'] as String?) {
        case 'added':
          addedCount++;
        case 'deleted':
          deletedCount++;
        case 'modified':
          modifiedCount++;
      }
    }

    return Dialog(
      key: const Key('mach_side_by_side_diff_dialog'),
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 1080, maxHeight: 680),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            // Header
            Container(
              padding: const EdgeInsets.fromLTRB(14, 10, 10, 10),
              decoration: BoxDecoration(
                color: tokens.headerBg,
                borderRadius: BorderRadius.vertical(top: Radius.circular(tokens.cornerRadius)),
                border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Row(
                children: <Widget>[
                  Icon(Icons.compare_arrows, size: 17, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'Side-by-Side Diff — $path',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  Text(
                    '+$addedCount  -$deletedCount  ~$modifiedCount',
                    style: TextStyle(
                      color: tokens.textSecondary,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 11,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  if (hunks.isNotEmpty && onStageHunk != null) ...<Widget>[
                    const SizedBox(width: 10),
                    OutlinedButton(
                      key: const Key('mach_sbs_stage_hunk_0_btn'),
                      style: OutlinedButton.styleFrom(
                        foregroundColor: tokens.runGreen,
                        side: BorderSide(color: tokens.borderSubtle),
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                        minimumSize: Size.zero,
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      ),
                      onPressed: () {
                        onStageHunk!(0);
                        Navigator.of(context).pop();
                      },
                      child: Text(
                        staged ? 'Unstage Hunk' : 'Stage Hunk',
                        style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
                      ),
                    ),
                  ],
                  if (hunks.isNotEmpty && !staged && onRollbackHunk != null) ...<Widget>[
                    const SizedBox(width: 6),
                    OutlinedButton(
                      key: const Key('mach_sbs_rollback_hunk_0_btn'),
                      style: OutlinedButton.styleFrom(
                        foregroundColor: tokens.errorRed,
                        side: BorderSide(color: tokens.borderSubtle),
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                        minimumSize: Size.zero,
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      ),
                      onPressed: () {
                        onRollbackHunk!(0);
                        Navigator.of(context).pop();
                      },
                      child: const Text(
                        'Revert Hunk',
                        style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
                      ),
                    ),
                  ],
                  if (onOpenFile != null) ...<Widget>[
                    const SizedBox(width: 6),
                    TextButton(
                      onPressed: () {
                        Navigator.of(context).pop();
                        onOpenFile!();
                      },
                      child: Text(
                        'Open File',
                        style: TextStyle(color: tokens.accent, fontSize: 11.5),
                      ),
                    ),
                  ],
                  IconButton(
                    tooltip: 'Close',
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
            ),
            // Column labels
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
              decoration: BoxDecoration(
                color: tokens.panelBg,
                border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Row(
                children: <Widget>[
                  Expanded(
                    child: Text(
                      leftLabel,
                      style: TextStyle(
                        color: tokens.textSecondary,
                        fontSize: 11,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Text(
                      rightLabel,
                      style: TextStyle(
                        color: tokens.textSecondary,
                        fontSize: 11,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                ],
              ),
            ),
            // Aligned diff rows
            Expanded(
              child: rows.isEmpty
                  ? Center(
                      child: Text(
                        'No textual differences for $path.',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                      ),
                    )
                  : SelectionArea(
                      child: ListView.builder(
                        itemCount: rows.length,
                        itemBuilder: (BuildContext ctx, int idx) {
                          final Map<String, dynamic> row = rows[idx];
                          final String kind = (row['kind'] as String?) ?? 'equal';
                          final int leftLine = (row['leftLine'] as num?)?.toInt() ?? 0;
                          final int rightLine = (row['rightLine'] as num?)?.toInt() ?? 0;
                          final String leftText = (row['leftText'] as String?) ?? '';
                          final String rightText = (row['rightText'] as String?) ?? '';

                          final Color leftBg = (kind == 'deleted' || kind == 'modified')
                              ? tokens.errorRed.withValues(alpha: 0.14)
                              : tokens.canvasBg;
                          final Color rightBg = (kind == 'added' || kind == 'modified')
                              ? tokens.runGreen.withValues(alpha: 0.14)
                              : tokens.canvasBg;

                          return Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: <Widget>[
                              Expanded(
                                child: Container(
                                  color: leftBg,
                                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                                  child: Row(
                                    crossAxisAlignment: CrossAxisAlignment.start,
                                    children: <Widget>[
                                      SizedBox(
                                        width: 36,
                                        child: Text(
                                          leftLine > 0 ? '$leftLine' : '',
                                          textAlign: TextAlign.right,
                                          style: TextStyle(
                                            color: tokens.textSecondary,
                                            fontFamily: kMachCodeFontFamily,
                                            fontSize: 11,
                                          ),
                                        ),
                                      ),
                                      const SizedBox(width: 8),
                                      Expanded(
                                        child: Text(
                                          leftText,
                                          style: TextStyle(
                                            color: tokens.textPrimary,
                                            fontFamily: kMachCodeFontFamily,
                                            fontFeatures: kMachNoLigaturesFeatures,
                                            fontSize: 11.5,
                                          ),
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                              Container(width: 1, height: 20, color: tokens.borderSubtle),
                              Expanded(
                                child: Container(
                                  color: rightBg,
                                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                                  child: Row(
                                    crossAxisAlignment: CrossAxisAlignment.start,
                                    children: <Widget>[
                                      SizedBox(
                                        width: 36,
                                        child: Text(
                                          rightLine > 0 ? '$rightLine' : '',
                                          textAlign: TextAlign.right,
                                          style: TextStyle(
                                            color: tokens.textSecondary,
                                            fontFamily: kMachCodeFontFamily,
                                            fontSize: 11,
                                          ),
                                        ),
                                      ),
                                      const SizedBox(width: 8),
                                      Expanded(
                                        child: Text(
                                          rightText,
                                          style: TextStyle(
                                            color: tokens.textPrimary,
                                            fontFamily: kMachCodeFontFamily,
                                            fontFeatures: kMachNoLigaturesFeatures,
                                            fontSize: 11.5,
                                          ),
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                            ],
                          );
                        },
                      ),
                    ),
            ),
          ],
        ),
      ),
    );
  }
}

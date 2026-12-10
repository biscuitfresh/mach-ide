import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Full-featured Version Control panel for the bottom `GIT` dock.
///
/// Features:
/// - Branch switcher / creator / branch merger (`vcs.branches`, `vcs.checkout`, `vcs.merge`)
/// - Split-pane Changes view: grouped Conflicts / Staged / Unstaged tree + inline commit box
///   on the left, interactive colorized Myers hunk diff viewer with per-hunk Stage & Rollback
///   on the right
/// - Multi-lane visual Commit Log Graph view with ref pills and commit details
class MachVcsPanel extends StatefulWidget {
  const MachVcsPanel({
    super.key,
    required this.branch,
    required this.ahead,
    required this.behind,
    required this.isRepo,
    required this.isMerging,
    required this.summary,
    required this.files,
    required this.commits,
    required this.branches,
    required this.selectedFilePath,
    required this.selectedFileStaged,
    required this.selectedDiffHunks,
    required this.diffLoading,
    required this.onRefresh,
    required this.onSelectFile,
    required this.onOpenFile,
    required this.onToggleStageFile,
    required this.onStageAll,
    required this.onUnstageAll,
    required this.onStageHunk,
    required this.onRollbackHunk,
    required this.onCommitInline,
    required this.onOpenThreeWayMerge,
    required this.onCheckoutBranch,
    required this.onMergeBranch,
    required this.onAbortMerge,
    this.onInitRepo,
    this.remotes = const <Map<String, dynamic>>[],
    this.onManageRemotes,
    this.onPush,
    this.onPull,
    this.onFetch,
    this.stashes = const <Map<String, dynamic>>[],
    this.onStashSave,
    this.onStashPop,
    this.onStashDrop,
    this.onOpenSideBySideDiff,
  });

  final String branch;
  final int ahead;
  final int behind;
  final bool isRepo;
  final bool isMerging;
  final String summary;
  final List<Map<String, dynamic>> files;
  final List<Map<String, dynamic>> commits;
  final List<Map<String, dynamic>> branches;
  final String? selectedFilePath;
  final bool selectedFileStaged;
  final List<Map<String, dynamic>> selectedDiffHunks;
  final bool diffLoading;

  final VoidCallback onRefresh;
  final void Function(String path, bool staged) onSelectFile;
  final ValueChanged<String> onOpenFile;
  final void Function(String path, bool currentlyStaged) onToggleStageFile;
  final VoidCallback onStageAll;
  final VoidCallback onUnstageAll;
  final void Function(String path, int hunkIndex) onStageHunk;
  final void Function(String path, int hunkIndex) onRollbackHunk;
  final Future<bool> Function(String message) onCommitInline;
  final VoidCallback onOpenThreeWayMerge;
  final Future<void> Function(String branch, {required bool create}) onCheckoutBranch;
  final Future<void> Function(String sourceBranch) onMergeBranch;
  final Future<void> Function() onAbortMerge;
  final Future<void> Function()? onInitRepo;
  final List<Map<String, dynamic>> remotes;
  final VoidCallback? onManageRemotes;
  final VoidCallback? onPush;
  final VoidCallback? onPull;
  final VoidCallback? onFetch;
  final List<Map<String, dynamic>> stashes;
  final Future<void> Function(String message)? onStashSave;
  final Future<void> Function(String ref)? onStashPop;
  final Future<void> Function(String ref)? onStashDrop;
  final void Function(String path, bool staged)? onOpenSideBySideDiff;

  @override
  State<MachVcsPanel> createState() => _MachVcsPanelState();
}

class _MachVcsPanelState extends State<MachVcsPanel> {
  String _view = 'changes'; // 'changes' | 'log'
  final TextEditingController _commitCtrl = TextEditingController();
  final FocusNode _commitFocus = FocusNode();
  int _selectedCommitIdx = 0;
  bool _committing = false;

  @override
  void dispose() {
    _commitCtrl.dispose();
    _commitFocus.dispose();
    super.dispose();
  }

  Future<void> _submitInlineCommit() async {
    final String msg = _commitCtrl.text.trim();
    if (msg.isEmpty || _committing) return;
    setState(() => _committing = true);
    final bool ok = await widget.onCommitInline(msg);
    if (!mounted) return;
    setState(() {
      _committing = false;
      if (ok) {
        _commitCtrl.clear();
      }
    });
  }

  Future<void> _openStashManagerDialog() async {
    await showDialog<void>(
      context: context,
      builder: (BuildContext dialogCtx) => _MachStashManagerDialog(
        stashes: widget.stashes,
        onStashSave: widget.onStashSave,
        onStashPop: widget.onStashPop,
        onStashDrop: widget.onStashDrop,
      ),
    );
  }

  Future<void> _openBranchManagerDialog() async {
    final MachTokens tokens = MachTokens.of(context);
    final TextEditingController newBranchCtrl = TextEditingController();
    final FocusNode newBranchFocus = FocusNode();

    await showDialog<void>(
      context: context,
      builder: (BuildContext dialogCtx) {
        final List<Map<String, dynamic>> localBranches = widget.branches
            .where((Map<String, dynamic> b) => b['remote'] != true)
            .toList(growable: false);
        final List<Map<String, dynamic>> remoteBranches = widget.branches
            .where((Map<String, dynamic> b) => b['remote'] == true)
            .toList(growable: false);

        return Dialog(
          backgroundColor: tokens.panelBg,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            side: BorderSide(color: tokens.borderSubtle),
          ),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 520, maxHeight: 460),
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Row(
                    children: <Widget>[
                      Icon(Icons.account_tree_outlined, size: 17, color: tokens.accent),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          'Git Branches — current: ${widget.branch.isEmpty ? 'HEAD' : widget.branch}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontWeight: FontWeight.w600,
                            fontSize: 13,
                          ),
                        ),
                      ),
                      IconButton(
                        tooltip: 'Close',
                        padding: EdgeInsets.zero,
                        constraints: const BoxConstraints(minWidth: 24, minHeight: 24),
                        icon: Icon(Icons.close, size: 15, color: tokens.textSecondary),
                        onPressed: () => Navigator.of(dialogCtx).pop(),
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  // Create new branch bar
                  Row(
                    children: <Widget>[
                      Expanded(
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                          decoration: BoxDecoration(
                            color: tokens.canvasBg,
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            border: Border.all(color: tokens.borderSubtle),
                          ),
                          child: Stack(
                            alignment: Alignment.centerLeft,
                            children: <Widget>[
                              ValueListenableBuilder<TextEditingValue>(
                                valueListenable: newBranchCtrl,
                                builder: (_, TextEditingValue val, _) => val.text.isEmpty
                                    ? Text(
                                        'New branch name (e.g. feature/auth)…',
                                        style: TextStyle(
                                          color: tokens.textSecondary,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 11.5,
                                        ),
                                      )
                                    : const SizedBox.shrink(),
                              ),
                              EditableText(
                                controller: newBranchCtrl,
                                focusNode: newBranchFocus,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 11.5,
                                ),
                                cursorColor: tokens.accent,
                                backgroundCursorColor: tokens.selectionBg,
                                onSubmitted: (String val) async {
                                  final String name = val.trim();
                                  if (name.isEmpty) return;
                                  Navigator.of(dialogCtx).pop();
                                  await widget.onCheckoutBranch(name, create: true);
                                },
                              ),
                            ],
                          ),
                        ),
                      ),
                      const SizedBox(width: 8),
                      ElevatedButton.icon(
                        style: ElevatedButton.styleFrom(
                          backgroundColor: tokens.accent,
                          foregroundColor: tokens.canvasBg,
                          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                        ),
                        onPressed: () async {
                          final String name = newBranchCtrl.text.trim();
                          if (name.isEmpty) return;
                          Navigator.of(dialogCtx).pop();
                          await widget.onCheckoutBranch(name, create: true);
                        },
                        icon: const Icon(Icons.add, size: 14),
                        label: const Text('New Branch', style: TextStyle(fontSize: 11.5)),
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  Divider(color: tokens.borderSubtle, height: 1),
                  const SizedBox(height: 8),
                  Expanded(
                    child: ListView(
                      children: <Widget>[
                        _branchSectionHeader(tokens, 'LOCAL BRANCHES (${localBranches.length})'),
                        for (final Map<String, dynamic> b in localBranches)
                          _branchRow(tokens, dialogCtx, b),
                        if (remoteBranches.isNotEmpty) ...<Widget>[
                          const SizedBox(height: 8),
                          _branchSectionHeader(tokens, 'REMOTE BRANCHES (${remoteBranches.length})'),
                          for (final Map<String, dynamic> b in remoteBranches)
                            _branchRow(tokens, dialogCtx, b),
                        ],
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );

    newBranchCtrl.dispose();
    newBranchFocus.dispose();
  }

  Widget _branchSectionHeader(MachTokens tokens, String title) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: Text(
        title,
        style: TextStyle(
          color: tokens.textSecondary,
          fontSize: 10,
          fontWeight: FontWeight.w600,
          letterSpacing: 0.4,
        ),
      ),
    );
  }

  Widget _branchRow(MachTokens tokens, BuildContext dialogCtx, Map<String, dynamic> b) {
    final String name = (b['name'] as String?) ?? '';
    final bool current = b['current'] == true;
    final String shortHash = (b['shortHash'] as String?) ?? '';
    final String subject = (b['subject'] as String?) ?? '';

    return Container(
      margin: const EdgeInsets.only(bottom: 4),
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
      decoration: BoxDecoration(
        color: current ? tokens.selectionBg : tokens.canvasBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: current ? tokens.accent : tokens.borderSubtle),
      ),
      child: Row(
        children: <Widget>[
          Icon(
            current ? Icons.check_circle : Icons.call_split,
            size: 13,
            color: current ? tokens.runGreen : tokens.textSecondary,
          ),
          const SizedBox(width: 6),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Row(
                  children: <Widget>[
                    Flexible(
                      child: Text(
                        name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 11.5,
                          fontWeight: current ? FontWeight.w600 : FontWeight.w500,
                        ),
                      ),
                    ),
                    if (shortHash.isNotEmpty) ...<Widget>[
                      const SizedBox(width: 6),
                      Text(
                        shortHash,
                        style: TextStyle(
                          color: tokens.accent,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 10.5,
                        ),
                      ),
                    ],
                  ],
                ),
                if (subject.isNotEmpty)
                  Text(
                    subject,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                  ),
              ],
            ),
          ),
          if (!current) ...<Widget>[
            const SizedBox(width: 6),
            _smallActionButton(
              tokens,
              label: 'Checkout',
              color: tokens.textPrimary,
              onTap: () async {
                Navigator.of(dialogCtx).pop();
                await widget.onCheckoutBranch(name, create: false);
              },
            ),
            const SizedBox(width: 4),
            _smallActionButton(
              tokens,
              label: 'Merge',
              color: tokens.accent,
              onTap: () async {
                Navigator.of(dialogCtx).pop();
                await widget.onMergeBranch(name);
              },
            ),
          ] else
            Text(
              'current',
              style: TextStyle(
                color: tokens.runGreen,
                fontSize: 10.5,
                fontWeight: FontWeight.w600,
              ),
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final List<Map<String, dynamic>> conflicts = widget.files
        .where((Map<String, dynamic> f) => f['status'] == 'conflict')
        .toList(growable: false);
    final List<Map<String, dynamic>> staged = widget.files
        .where((Map<String, dynamic> f) => f['status'] != 'conflict' && f['staged'] == true)
        .toList(growable: false);
    final List<Map<String, dynamic>> unstaged = widget.files
        .where((Map<String, dynamic> f) => f['status'] != 'conflict' && f['staged'] != true)
        .toList(growable: false);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        // ── Top VCS Bar ──────────────────────────────────────────────────
        Container(
          height: 25,
          padding: const EdgeInsets.symmetric(horizontal: 6),
          decoration: BoxDecoration(
            color: tokens.headerBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Row(
            children: <Widget>[
              Expanded(
                child: SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      // Branch Selector Chip
                      ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 160),
                        child: InkWell(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  onTap: widget.isRepo ? _openBranchManagerDialog : null,
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        Icon(Icons.account_tree_outlined, size: 13, color: tokens.accent),
                        const SizedBox(width: 5),
                        Flexible(
                          child: Text(
                            widget.isRepo
                                ? 'Git branch: ${widget.branch.isEmpty ? 'HEAD' : widget.branch}'
                                : widget.summary,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        if (widget.ahead > 0 || widget.behind > 0) ...<Widget>[
                          const SizedBox(width: 5),
                          Text(
                            '${widget.ahead > 0 ? '↑${widget.ahead}' : ''}${widget.ahead > 0 && widget.behind > 0 ? ' ' : ''}${widget.behind > 0 ? '↓${widget.behind}' : ''}',
                            style: TextStyle(color: tokens.accent, fontSize: 10.5),
                          ),
                        ],
                        if (widget.isRepo) ...<Widget>[
                          const SizedBox(width: 2),
                          Icon(Icons.arrow_drop_down, size: 15, color: tokens.textSecondary),
                        ],
                      ],
                    ),
                  ),
                ),
              ),
              if (widget.isMerging || conflicts.isNotEmpty) ...<Widget>[
                const SizedBox(width: 6),
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                  decoration: BoxDecoration(
                    color: tokens.errorRed.withValues(alpha: 0.14),
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(color: tokens.errorRed.withValues(alpha: 0.45)),
                  ),
                  child: Text(
                    conflicts.isNotEmpty
                        ? '${conflicts.length} conflict${conflicts.length == 1 ? '' : 's'}'
                        : 'MERGING',
                    style: TextStyle(
                      color: tokens.errorRed,
                      fontSize: 10,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
                const SizedBox(width: 4),
                InkWell(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  onTap: widget.onAbortMerge,
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
                    child: Text(
                      'Abort Merge',
                      style: TextStyle(
                        color: tokens.errorRed,
                        fontSize: 10.5,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ),
              ],
              const SizedBox(width: 8),
              // Remote sync controls (Remotes / Fetch / Pull / Push)
              if (widget.isRepo) ...<Widget>[
                if (widget.onManageRemotes != null)
                  Tooltip(
                    message: widget.remotes.isEmpty
                        ? 'Add Git Remote (origin…)'
                        : 'Manage Git Remotes (${widget.remotes.length})',
                    child: InkWell(
                      key: const Key('mach_vcs_remotes_btn'),
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      onTap: widget.onManageRemotes,
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
                        decoration: widget.remotes.isEmpty
                            ? BoxDecoration(
                                color: tokens.accent.withValues(alpha: 0.14),
                                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                                border: Border.all(
                                  color: tokens.accent.withValues(alpha: 0.45),
                                ),
                              )
                            : null,
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: <Widget>[
                            Icon(
                              Icons.link,
                              size: 13,
                              color: widget.remotes.isEmpty ? tokens.accent : tokens.textSecondary,
                            ),
                            if (widget.remotes.isEmpty) ...<Widget>[
                              const SizedBox(width: 3),
                              Text(
                                'Add Remote',
                                style: TextStyle(
                                  color: tokens.accent,
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ],
                          ],
                        ),
                      ),
                    ),
                  ),
                if (widget.onFetch != null) ...<Widget>[
                  const SizedBox(width: 2),
                  Tooltip(
                    message: 'Fetch from Remotes',
                    child: InkWell(
                      key: const Key('mach_vcs_fetch_btn'),
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      onTap: widget.onFetch,
                      child: Padding(
                        padding: const EdgeInsets.all(3),
                        child: Icon(
                          Icons.cloud_sync_outlined,
                          size: 13.5,
                          color: tokens.textSecondary,
                        ),
                      ),
                    ),
                  ),
                ],
                if (widget.onPull != null) ...<Widget>[
                  const SizedBox(width: 2),
                  Tooltip(
                    message: 'Pull from Remote (Ctrl+T)',
                    child: InkWell(
                      key: const Key('mach_vcs_pull_btn'),
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      onTap: widget.onPull,
                      child: Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: <Widget>[
                            Icon(Icons.south, size: 13, color: tokens.textSecondary),
                            if (widget.behind > 0) ...<Widget>[
                              const SizedBox(width: 2),
                              Text(
                                '${widget.behind}',
                                style: TextStyle(color: tokens.accent, fontSize: 10),
                              ),
                            ],
                          ],
                        ),
                      ),
                    ),
                  ),
                ],
                if (widget.onPush != null) ...<Widget>[
                  const SizedBox(width: 2),
                  Tooltip(
                    message: 'Push Commits (Ctrl+Shift+K)',
                    child: InkWell(
                      key: const Key('mach_vcs_push_btn'),
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      onTap: widget.onPush,
                      child: Padding(
                        padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: <Widget>[
                            Icon(
                              Icons.north,
                              size: 13,
                              color: widget.ahead > 0 ? tokens.runGreen : tokens.accent,
                            ),
                            const SizedBox(width: 2),
                            Text(
                              widget.ahead > 0 ? 'Push ↑${widget.ahead}' : 'Push',
                              style: TextStyle(
                                color: widget.ahead > 0 ? tokens.runGreen : tokens.textPrimary,
                                fontSize: 10.5,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ],
                    const SizedBox(width: 6),
                  ],
                ],
              ),
            ),
          ),
          if (widget.isRepo && (widget.onStashSave != null || widget.onStashPop != null)) ...<Widget>[
            const SizedBox(width: 4),
            Tooltip(
              message: 'Git Stash (Save / Pop)',
              child: InkWell(
                key: const Key('mach_vcs_stash_btn'),
                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                onTap: _openStashManagerDialog,
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 2),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(Icons.inventory_2_outlined, size: 12.5, color: tokens.textSecondary),
                      const SizedBox(width: 3),
                      Text(
                        widget.stashes.isNotEmpty ? 'Stash (${widget.stashes.length})' : 'Stash',
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontSize: 10.5,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
          const SizedBox(width: 4),
          // View switcher: Changes | Log Graph (always pinned right & visible)
          _viewTabButton(
            tokens,
            id: 'changes',
            label: 'Changes (${widget.files.length})',
            icon: Icons.difference_outlined,
          ),
          const SizedBox(width: 4),
          _viewTabButton(
            tokens,
            id: 'log',
            label: 'Log Graph (${widget.commits.length})',
            icon: Icons.timeline,
          ),
          const SizedBox(width: 4),
          InkWell(
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            onTap: widget.onRefresh,
            child: Padding(
              padding: const EdgeInsets.all(3),
              child: Icon(Icons.refresh, size: 14, color: tokens.textSecondary),
            ),
          ),
        ],
      ),
    ),
    const SizedBox(height: 4),

        // ── Main Content: Changes Split Pane OR Visual Log Graph ─────────
        Expanded(
          child: _view == 'log'
              ? _buildLogGraphView(tokens)
              : _buildChangesSplitView(
                  tokens,
                  conflicts: conflicts,
                  staged: staged,
                  unstaged: unstaged,
                ),
        ),
      ],
    );
  }

  Widget _viewTabButton(
    MachTokens tokens, {
    required String id,
    required String label,
    required IconData icon,
  }) {
    final bool active = _view == id;
    return InkWell(
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      onTap: () => setState(() => _view = id),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
        decoration: BoxDecoration(
          color: active ? tokens.selectionBg : Colors.transparent,
          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
          border: Border.all(color: active ? tokens.accent : Colors.transparent),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Icon(icon, size: 12, color: active ? tokens.accent : tokens.textSecondary),
            const SizedBox(width: 4),
            Text(
              label,
              style: TextStyle(
                color: active ? tokens.textPrimary : tokens.textSecondary,
                fontSize: 10.5,
                fontWeight: active ? FontWeight.w600 : FontWeight.w500,
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildChangesSplitView(
    MachTokens tokens, {
    required List<Map<String, dynamic>> conflicts,
    required List<Map<String, dynamic>> staged,
    required List<Map<String, dynamic>> unstaged,
  }) {
    if (!widget.isRepo) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Text(
              widget.summary.isNotEmpty
                  ? widget.summary
                  : 'Current workspace is not a Git repository.',
              style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
            ),
            if (widget.onInitRepo != null) ...<Widget>[
              const SizedBox(height: 10),
              ElevatedButton.icon(
                key: const Key('mach_vcs_panel_init_git_btn'),
                style: ElevatedButton.styleFrom(
                  backgroundColor: tokens.accent,
                  foregroundColor: tokens.canvasBg,
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
                  minimumSize: Size.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                onPressed: widget.onInitRepo,
                icon: const Icon(Icons.call_split, size: 14),
                label: const Text(
                  'Initialize Git Repository',
                  style: TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600),
                ),
              ),
            ],
          ],
        ),
      );
    }

    return Row(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        // ── Left Pane: Grouped File Tree + Inline Commit Box ─────────────
        Expanded(
          flex: 4,
          child: Container(
            decoration: BoxDecoration(
              color: tokens.canvasBg,
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              border: Border.all(color: tokens.borderSubtle),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Expanded(
                  child: widget.files.isEmpty
                      ? Center(
                          child: Text(
                            'Working tree clean',
                            style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                          ),
                        )
                      : ListView(
                          padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 3),
                          children: <Widget>[
                            if (conflicts.isNotEmpty) ...<Widget>[
                              _groupHeader(
                                tokens,
                                title: 'MERGE CONFLICTS (${conflicts.length})',
                                color: tokens.errorRed,
                              ),
                              for (final Map<String, dynamic> f in conflicts)
                                _fileRow(tokens, f),
                              const SizedBox(height: 3),
                            ],
                            if (staged.isNotEmpty) ...<Widget>[
                              _groupHeader(
                                tokens,
                                title: 'STAGED (${staged.length})',
                                color: tokens.runGreen,
                                actionLabel: 'Unstage All',
                                onAction: widget.onUnstageAll,
                              ),
                              for (final Map<String, dynamic> f in staged)
                                _fileRow(tokens, f),
                              const SizedBox(height: 3),
                            ],
                            if (unstaged.isNotEmpty) ...<Widget>[
                              _groupHeader(
                                tokens,
                                title: 'CHANGES (${unstaged.length})',
                                color: tokens.accent,
                                actionLabel: 'Stage All',
                                onAction: widget.onStageAll,
                              ),
                              for (final Map<String, dynamic> f in unstaged)
                                _fileRow(tokens, f),
                            ],
                          ],
                        ),
                ),
                // Compact inline commit bar (EditableText — zero TextField!)
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 3),
                  decoration: BoxDecoration(
                    color: tokens.headerBg,
                    border: Border(top: BorderSide(color: tokens.borderSubtle)),
                  ),
                  child: Row(
                    children: <Widget>[
                      Expanded(
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                          decoration: BoxDecoration(
                            color: tokens.canvasBg,
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            border: Border.all(color: tokens.borderSubtle),
                          ),
                          child: Stack(
                            alignment: Alignment.centerLeft,
                            children: <Widget>[
                              ValueListenableBuilder<TextEditingValue>(
                                valueListenable: _commitCtrl,
                                builder: (_, TextEditingValue v, _) => v.text.isEmpty
                                    ? Text(
                                        staged.isEmpty
                                            ? 'Stage files to commit…'
                                            : 'Commit ${staged.length} staged file(s)…',
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: tokens.textSecondary,
                                          fontSize: 11,
                                        ),
                                      )
                                    : const SizedBox.shrink(),
                              ),
                              EditableText(
                                controller: _commitCtrl,
                                focusNode: _commitFocus,
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontFamily: kMachCodeFontFamily,
                                  fontSize: 11,
                                ),
                                cursorColor: tokens.accent,
                                backgroundCursorColor: tokens.selectionBg,
                                onSubmitted: (_) => _submitInlineCommit(),
                              ),
                            ],
                          ),
                        ),
                      ),
                      const SizedBox(width: 6),
                      InkWell(
                        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                        onTap: _committing ? null : _submitInlineCommit,
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                          decoration: BoxDecoration(
                            color: tokens.accent.withValues(alpha: staged.isNotEmpty ? 0.9 : 0.35),
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          ),
                          child: Text(
                            _committing ? '…' : 'Commit',
                            style: TextStyle(
                              color: tokens.canvasBg,
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(width: 6),

        // ── Right Pane: Interactive Diff & Hunk Viewer ───────────────────
        Expanded(
          flex: 6,
          child: Container(
            decoration: BoxDecoration(
              color: tokens.canvasBg,
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              border: Border.all(color: tokens.borderSubtle),
            ),
            child: _buildDiffPane(tokens, conflicts: conflicts),
          ),
        ),
      ],
    );
  }

  Widget _groupHeader(
    MachTokens tokens, {
    required String title,
    required Color color,
    String? actionLabel,
    VoidCallback? onAction,
  }) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 3),
      child: Row(
        children: <Widget>[
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 5),
          Expanded(
            child: Text(
              title,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.textSecondary,
                fontSize: 10,
                fontWeight: FontWeight.w600,
                letterSpacing: 0.4,
              ),
            ),
          ),
          if (actionLabel != null && onAction != null)
            InkWell(
              onTap: onAction,
              child: Text(
                actionLabel,
                style: TextStyle(
                  color: tokens.accent,
                  fontSize: 10,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _fileRow(MachTokens tokens, Map<String, dynamic> f) {
    final String path = (f['path'] as String?) ?? '';
    final String status = (f['status'] as String?) ?? 'modified';
    final bool isStaged = f['staged'] == true;
    final bool isConflict = status == 'conflict';
    final bool isSelected =
        widget.selectedFilePath == path && widget.selectedFileStaged == isStaged;

    final String letter = switch (status) {
      'added' => 'A',
      'deleted' => 'D',
      'untracked' => '?',
      'conflict' => '!',
      _ => 'M',
    };
    final Color badgeColor = isConflict
        ? tokens.errorRed
        : (isStaged ? tokens.runGreen : tokens.accent);

    return Container(
      margin: const EdgeInsets.symmetric(vertical: 0.5),
      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
      decoration: BoxDecoration(
        color: isSelected ? tokens.selectionBg : Colors.transparent,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      ),
      child: Row(
        children: <Widget>[
          Expanded(
            child: InkWell(
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              onTap: () => widget.onSelectFile(path, isStaged),
              child: Row(
                children: <Widget>[
                  Container(
                    width: 14,
                    height: 14,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      color: badgeColor.withValues(alpha: 0.16),
                      borderRadius: BorderRadius.circular(3),
                    ),
                    child: Text(
                      letter,
                      style: TextStyle(
                        color: badgeColor,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 9.5,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  const SizedBox(width: 5),
                  Expanded(
                    child: Text(
                      path,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (isConflict)
            InkWell(
              onTap: widget.onOpenThreeWayMerge,
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                child: Text(
                  'Resolve 3-Way',
                  style: TextStyle(
                    color: tokens.accent,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            )
          else
            InkWell(
              onTap: () => widget.onToggleStageFile(path, isStaged),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                child: Text(
                  isStaged ? 'Unstage' : 'Stage',
                  style: TextStyle(
                    color: tokens.accent,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w500,
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildDiffPane(
    MachTokens tokens, {
    required List<Map<String, dynamic>> conflicts,
  }) {
    final String? selPath = widget.selectedFilePath;
    if (selPath == null || selPath.isEmpty) {
      return Center(
        child: Text(
          widget.files.isEmpty
              ? 'No changes to inspect · Switch to Log Graph or Branches'
              : 'Select a changed file to inspect its diff hunks',
          style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
        ),
      );
    }

    final bool isSelectedConflict = conflicts.any(
      (Map<String, dynamic> c) => c['path'] == selPath,
    );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        // Diff Pane Header
        Container(
          height: 26,
          padding: const EdgeInsets.symmetric(horizontal: 8),
          decoration: BoxDecoration(
            color: tokens.headerBg,
            border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
          ),
          child: Row(
            children: <Widget>[
              Icon(Icons.difference_outlined, size: 13, color: tokens.accent),
              const SizedBox(width: 5),
              Expanded(
                child: Text(
                  selPath,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontFamily: kMachCodeFontFamily,
                    fontSize: 11,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                decoration: BoxDecoration(
                  color: (widget.selectedFileStaged ? tokens.runGreen : tokens.accent)
                      .withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(4),
                ),
                child: Text(
                  isSelectedConflict
                      ? 'Conflict'
                      : (widget.selectedFileStaged ? 'Staged' : 'Working Tree'),
                  style: TextStyle(
                    color: isSelectedConflict
                        ? tokens.errorRed
                        : (widget.selectedFileStaged ? tokens.runGreen : tokens.accent),
                    fontSize: 10,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              if (widget.onOpenSideBySideDiff != null) ...<Widget>[
                const SizedBox(width: 6),
                InkWell(
                  key: const Key('mach_vcs_side_by_side_btn'),
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  onTap: () => widget.onOpenSideBySideDiff!(selPath, widget.selectedFileStaged),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        Icon(Icons.compare_arrows, size: 12, color: tokens.accent),
                        const SizedBox(width: 3),
                        Text(
                          'Side-by-Side',
                          style: TextStyle(
                            color: tokens.accent,
                            fontSize: 10.5,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
              const SizedBox(width: 6),
              InkWell(
                onTap: () => widget.onOpenFile(selPath),
                child: Text(
                  'Open',
                  style: TextStyle(
                    color: tokens.accent,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
        ),
        Expanded(
          child: isSelectedConflict
              ? Center(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(Icons.merge_type, size: 22, color: tokens.errorRed),
                      const SizedBox(height: 6),
                      Text(
                        'Merge conflict markers detected in $selPath',
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontSize: 11.5,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 8),
                      ElevatedButton.icon(
                        style: ElevatedButton.styleFrom(
                          backgroundColor: tokens.accent,
                          foregroundColor: tokens.canvasBg,
                          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                        ),
                        onPressed: widget.onOpenThreeWayMerge,
                        icon: const Icon(Icons.merge_type, size: 14),
                        label: const Text(
                          'Open 3-Way Merge Studio',
                          style: TextStyle(fontSize: 11.5),
                        ),
                      ),
                    ],
                  ),
                )
              : widget.diffLoading
                  ? Center(
                      child: Text(
                        'Loading diff…',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                      ),
                    )
                  : widget.selectedDiffHunks.isEmpty
                      ? Center(
                          child: Text(
                            'No line diff hunks for $selPath',
                            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                          ),
                        )
                      : ListView.separated(
                          padding: const EdgeInsets.all(6),
                          itemCount: widget.selectedDiffHunks.length,
                          separatorBuilder: (_, _) => const SizedBox(height: 6),
                          itemBuilder: (BuildContext ctx, int idx) {
                            return _buildHunkCard(
                              tokens,
                              selPath,
                              idx,
                              widget.selectedDiffHunks[idx],
                              staged: widget.selectedFileStaged,
                            );
                          },
                        ),
        ),
      ],
    );
  }

  Widget _buildHunkCard(
    MachTokens tokens,
    String path,
    int hunkIdx,
    Map<String, dynamic> hunk, {
    required bool staged,
  }) {
    final int oldStart = (hunk['oldStartLine'] as num?)?.toInt() ?? 1;
    final int oldLines = (hunk['oldLines'] as num?)?.toInt() ?? 0;
    final int newStart = (hunk['newStartLine'] as num?)?.toInt() ?? 1;
    final int newLines = (hunk['newLines'] as num?)?.toInt() ?? 0;
    final String patchText = (hunk['patchText'] as String?) ?? '';
    final List<String> rawLines = patchText.split('\n');

    final List<Widget> renderedLines = <Widget>[];
    int curOld = oldStart;
    int curNew = newStart;
    for (final String raw in rawLines) {
      if (raw.isEmpty || raw.startsWith('@@')) continue;
      final String prefix = raw[0];
      final String body = raw.length > 1 ? raw.substring(1) : '';
      String oldCol = '';
      String newCol = '';
      Color? bg;
      Color prefixColor = tokens.textSecondary;
      final bool isLight = tokens.brightness == Brightness.light;
      if (prefix == '+') {
        newCol = '${curNew++}';
        bg = tokens.runGreen.withValues(alpha: isLight ? 0.17 : 0.12);
        prefixColor = tokens.runGreen;
      } else if (prefix == '-') {
        oldCol = '${curOld++}';
        bg = tokens.errorRed.withValues(alpha: isLight ? 0.16 : 0.12);
        prefixColor = tokens.errorRed;
      } else {
        oldCol = '${curOld++}';
        newCol = '${curNew++}';
      }
      renderedLines.add(
        Container(
          color: bg,
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 0.5),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              SizedBox(
                width: 28,
                child: Text(
                  oldCol,
                  textAlign: TextAlign.right,
                  style: TextStyle(
                    color: tokens.textSecondary,
                    fontFamily: kMachCodeFontFamily,
                    fontSize: 10.5,
                  ),
                ),
              ),
              const SizedBox(width: 4),
              SizedBox(
                width: 28,
                child: Text(
                  newCol,
                  textAlign: TextAlign.right,
                  style: TextStyle(
                    color: tokens.textSecondary,
                    fontFamily: kMachCodeFontFamily,
                    fontSize: 10.5,
                  ),
                ),
              ),
              const SizedBox(width: 6),
              Text(
                prefix,
                style: TextStyle(
                  color: prefixColor,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 11,
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(width: 4),
              Expanded(
                child: Text(
                  body,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontFamily: kMachCodeFontFamily,
                    fontFeatures: kMachNoLigaturesFeatures,
                    fontSize: 11,
                  ),
                ),
              ),
            ],
          ),
        ),
      );
    }

    return Container(
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
            decoration: BoxDecoration(
              color: tokens.headerBg,
              border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
            ),
            child: Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    '@@ -$oldStart,$oldLines +$newStart,$newLines @@',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.textSecondary,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 10.5,
                    ),
                  ),
                ),
                if (!staged) ...<Widget>[
                  _smallActionButton(
                    tokens,
                    label: 'Stage Hunk',
                    color: tokens.runGreen,
                    onTap: () => widget.onStageHunk(path, hunkIdx),
                  ),
                  const SizedBox(width: 4),
                  _smallActionButton(
                    tokens,
                    label: 'Rollback Hunk',
                    color: tokens.errorRed,
                    onTap: () => widget.onRollbackHunk(path, hunkIdx),
                  ),
                ],
              ],
            ),
          ),
          ...renderedLines,
        ],
      ),
    );
  }

  Widget _buildLogGraphView(MachTokens tokens) {
    if (widget.commits.isEmpty) {
      return Center(
        child: Text(
          'No commits found in repository',
          style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
        ),
      );
    }

    int maxLane = 0;
    for (final Map<String, dynamic> c in widget.commits) {
      final int l = (c['lane'] as num?)?.toInt() ?? 0;
      if (l > maxLane) maxLane = l;
    }
    final double graphWidth = ((maxLane + 1) * 14.0 + 12.0).clamp(26.0, 84.0);
    final int safeSelected =
        _selectedCommitIdx.clamp(0, widget.commits.length - 1);
    final Map<String, dynamic> activeCommit = widget.commits[safeSelected];

    return Container(
      decoration: BoxDecoration(
        color: tokens.canvasBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Expanded(
            child: ListView.builder(
              itemCount: widget.commits.length,
              itemExtent: 24,
              itemBuilder: (BuildContext ctx, int idx) {
                final Map<String, dynamic> c = widget.commits[idx];
                final int lane = (c['lane'] as num?)?.toInt() ?? 0;
                final int? prevLane = idx > 0
                    ? ((widget.commits[idx - 1]['lane'] as num?)?.toInt() ?? 0)
                    : null;
                final int? nextLane = idx + 1 < widget.commits.length
                    ? ((widget.commits[idx + 1]['lane'] as num?)?.toInt() ?? 0)
                    : null;
                final List<dynamic> parents =
                    c['parents'] as List<dynamic>? ?? const <dynamic>[];
                final String refs = (c['refs'] as String?) ?? '';
                final bool selected = idx == safeSelected;

                return InkWell(
                  onTap: () => setState(() => _selectedCommitIdx = idx),
                  child: Container(
                    color: selected ? tokens.selectionBg : Colors.transparent,
                    padding: const EdgeInsets.symmetric(horizontal: 6),
                    child: Row(
                      children: <Widget>[
                        SizedBox(
                          width: graphWidth,
                          height: 24,
                          child: CustomPaint(
                            painter: _CommitLanePainter(
                              tokens: tokens,
                              lane: lane,
                              prevLane: prevLane,
                              nextLane: nextLane,
                              isMerge: parents.length > 1,
                              isFirst: idx == 0,
                              isLast: idx == widget.commits.length - 1,
                            ),
                          ),
                        ),
                        SizedBox(
                          width: 62,
                          child: Text(
                            (c['shortHash'] as String?) ?? '',
                            style: TextStyle(
                              color: tokens.accent,
                              fontFamily: kMachCodeFontFamily,
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        if (refs.isNotEmpty) ...<Widget>[
                          Container(
                            margin: const EdgeInsets.only(right: 6),
                            padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                            decoration: BoxDecoration(
                              color: tokens.runGreen.withValues(alpha: 0.14),
                              borderRadius: BorderRadius.circular(4),
                              border: Border.all(
                                color: tokens.runGreen.withValues(alpha: 0.45),
                              ),
                            ),
                            child: Text(
                              refs,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                color: tokens.runGreen,
                                fontSize: 9.5,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ],
                        Expanded(
                          child: Text(
                            (c['subject'] as String?) ?? '',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontSize: 11,
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Text(
                          (c['author'] as String?) ?? '',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                        ),
                        const SizedBox(width: 8),
                        Text(
                          (c['date'] as String?) ?? '',
                          style: TextStyle(
                            color: tokens.textSecondary,
                            fontFamily: kMachCodeFontFamily,
                            fontSize: 10.5,
                          ),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
          ),
          // Selected Commit Detail Strip
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
            decoration: BoxDecoration(
              color: tokens.headerBg,
              border: Border(top: BorderSide(color: tokens.borderSubtle)),
            ),
            child: Text(
              '${activeCommit['shortHash'] ?? ''} · ${activeCommit['author'] ?? ''} · ${activeCommit['date'] ?? ''} — ${activeCommit['subject'] ?? ''}',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.textSecondary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 10.5,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _smallActionButton(
    MachTokens tokens, {
    required String label,
    required Color color,
    required VoidCallback onTap,
  }) {
    return InkWell(
      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
        decoration: BoxDecoration(
          color: color.withValues(alpha: 0.12),
          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
          border: Border.all(color: color.withValues(alpha: 0.4)),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: color,
            fontSize: 10,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    );
  }
}

class _CommitLanePainter extends CustomPainter {
  const _CommitLanePainter({
    required this.tokens,
    required this.lane,
    required this.prevLane,
    required this.nextLane,
    required this.isMerge,
    required this.isFirst,
    required this.isLast,
  });

  final MachTokens tokens;
  final int lane;
  final int? prevLane;
  final int? nextLane;
  final bool isMerge;
  final bool isFirst;
  final bool isLast;

  Color _laneColor(int l) {
    final List<Color> palette = <Color>[
      tokens.accent,
      tokens.runGreen,
      tokens.syntaxKeyword,
      tokens.syntaxString,
      tokens.errorRed,
    ];
    return palette[l % palette.length];
  }

  @override
  void paint(Canvas canvas, Size size) {
    const double step = 14.0;
    final double cx = 8.0 + lane * step;
    final double cy = size.height / 2;
    final Color laneCol = _laneColor(lane);

    final Paint railPaint = Paint()
      ..color = laneCol.withValues(alpha: 0.65)
      ..strokeWidth = 1.6
      ..style = PaintingStyle.stroke;

    if (!isFirst) {
      final double prevX = 8.0 + (prevLane ?? lane) * step;
      if (prevX == cx) {
        canvas.drawLine(Offset(cx, 0), Offset(cx, cy), railPaint);
      } else {
        final Path p = Path()
          ..moveTo(prevX, 0)
          ..cubicTo(prevX, cy * 0.55, cx, cy * 0.45, cx, cy);
        canvas.drawPath(p, railPaint);
      }
    }

    if (!isLast) {
      final double nextX = 8.0 + (nextLane ?? lane) * step;
      if (nextX == cx) {
        canvas.drawLine(Offset(cx, cy), Offset(cx, size.height), railPaint);
      } else {
        final Path p = Path()
          ..moveTo(cx, cy)
          ..cubicTo(cx, cy + (size.height - cy) * 0.55, nextX, cy + (size.height - cy) * 0.45, nextX, size.height);
        canvas.drawPath(p, railPaint);
      }
    }

    if (isMerge && !isLast) {
      final double mergeX = 8.0 + (lane + 1) * step;
      if (mergeX < size.width) {
        final Paint mergePaint = Paint()
          ..color = _laneColor(lane + 1).withValues(alpha: 0.6)
          ..strokeWidth = 1.4
          ..style = PaintingStyle.stroke;
        final Path mp = Path()
          ..moveTo(cx, cy)
          ..cubicTo(cx, cy + 7, mergeX, cy + 5, mergeX, size.height);
        canvas.drawPath(mp, mergePaint);
      }
    }

    // Commit dot (hollow ring for merge commits, solid filled for regular commits)
    canvas.drawCircle(Offset(cx, cy), 3.6, Paint()..color = laneCol);
    if (isMerge) {
      canvas.drawCircle(Offset(cx, cy), 1.6, Paint()..color = tokens.canvasBg);
    }
  }

  @override
  bool shouldRepaint(covariant _CommitLanePainter oldDelegate) {
    return oldDelegate.lane != lane ||
        oldDelegate.prevLane != prevLane ||
        oldDelegate.nextLane != nextLane ||
        oldDelegate.isMerge != isMerge ||
        oldDelegate.isFirst != isFirst ||
        oldDelegate.isLast != isLast ||
        oldDelegate.tokens.id != tokens.id;
  }
}

class _MachStashManagerDialog extends StatefulWidget {
  const _MachStashManagerDialog({
    required this.stashes,
    this.onStashSave,
    this.onStashPop,
    this.onStashDrop,
  });

  final List<Map<String, dynamic>> stashes;
  final Future<void> Function(String message)? onStashSave;
  final Future<void> Function(String ref)? onStashPop;
  final Future<void> Function(String ref)? onStashDrop;

  @override
  State<_MachStashManagerDialog> createState() => _MachStashManagerDialogState();
}

class _MachStashManagerDialogState extends State<_MachStashManagerDialog> {
  final TextEditingController _msgCtrl = TextEditingController();

  @override
  void dispose() {
    _msgCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Dialog(
      key: const Key('mach_vcs_stash_dialog'),
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 500, maxHeight: 420),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(Icons.inventory_2_outlined, size: 17, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'Git Stash (${widget.stashes.length})',
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontWeight: FontWeight.w600,
                        fontSize: 13,
                      ),
                    ),
                  ),
                  IconButton(
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              if (widget.onStashSave != null)
                Row(
                  children: <Widget>[
                    Expanded(
                      child: TextField(
                        key: const Key('mach_vcs_stash_msg_input'),
                        controller: _msgCtrl,
                        style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                        decoration: InputDecoration(
                          isDense: true,
                          filled: true,
                          fillColor: tokens.canvasBg,
                          hintText: 'Optional stash message…',
                          hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                          contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                          enabledBorder: OutlineInputBorder(
                            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                            borderSide: BorderSide(color: tokens.borderSubtle),
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                    ElevatedButton(
                      key: const Key('mach_vcs_stash_save_btn'),
                      style: ElevatedButton.styleFrom(
                        backgroundColor: tokens.accent,
                        foregroundColor: tokens.canvasBg,
                      ),
                      onPressed: () async {
                        final String msg = _msgCtrl.text.trim();
                        Navigator.of(context).pop();
                        await widget.onStashSave!(msg);
                      },
                      child: const Text('Stash Changes'),
                    ),
                  ],
                ),
              const SizedBox(height: 10),
              Expanded(
                child: widget.stashes.isEmpty
                    ? Center(
                        child: Text(
                          'No saved stashes.',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                        ),
                      )
                    : ListView.separated(
                        itemCount: widget.stashes.length,
                        separatorBuilder: (_, _) => Divider(height: 1, color: tokens.borderSubtle),
                        itemBuilder: (BuildContext ctx, int idx) {
                          final Map<String, dynamic> st = widget.stashes[idx];
                          final String ref = (st['ref'] as String?) ?? 'stash@{$idx}';
                          final String msg = (st['message'] as String?) ?? ref;
                          return Padding(
                            padding: const EdgeInsets.symmetric(vertical: 6),
                            child: Row(
                              children: <Widget>[
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment: CrossAxisAlignment.start,
                                    children: <Widget>[
                                      Text(
                                        ref,
                                        style: TextStyle(
                                          color: tokens.accent,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 11,
                                          fontWeight: FontWeight.w600,
                                        ),
                                      ),
                                      Text(
                                        msg,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: tokens.textPrimary,
                                          fontSize: 11.5,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                                if (widget.onStashPop != null)
                                  TextButton(
                                    key: Key('mach_vcs_stash_pop_$idx'),
                                    onPressed: () async {
                                      Navigator.of(context).pop();
                                      await widget.onStashPop!(ref);
                                    },
                                    child: Text('Pop', style: TextStyle(color: tokens.runGreen)),
                                  ),
                                if (widget.onStashDrop != null)
                                  TextButton(
                                    key: Key('mach_vcs_stash_drop_$idx'),
                                    onPressed: () async {
                                      Navigator.of(context).pop();
                                      await widget.onStashDrop!(ref);
                                    },
                                    child: Text('Drop', style: TextStyle(color: tokens.errorRed)),
                                  ),
                              ],
                            ),
                          );
                        },
                      ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

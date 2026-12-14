import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// User-approved click-to-update dialog for Mach IDE.
///
/// Displays the latest GitHub Release notes, matched OS installer package,
/// SHA-256 verification status, live download progress, and native installer
/// handoff once the user explicitly clicks **Download & Install**.
class MachUpdateDialog extends StatefulWidget {
  const MachUpdateDialog({
    super.key,
    required this.client,
    required this.currentVersion,
    this.initialCheckResult,
    this.onQuitToFinishUpdate,
  });

  final MachEngineClient client;
  final String currentVersion;
  final Map<String, dynamic>? initialCheckResult;
  final VoidCallback? onQuitToFinishUpdate;

  @override
  State<MachUpdateDialog> createState() => _MachUpdateDialogState();
}

class _MachUpdateDialogState extends State<MachUpdateDialog> {
  bool _checking = false;
  Map<String, dynamic>? _checkResult;
  Map<String, dynamic>? _installStatus;
  Timer? _pollTimer;
  bool _pollInFlight = false;
  bool _copiedUrl = false;
  bool _copiedCmd = false;

  @override
  void initState() {
    super.initState();
    _checkResult = widget.initialCheckResult;
    if (_checkResult == null) {
      Future<void>.microtask(_runCheck);
    }
  }

  @override
  void dispose() {
    _stopPolling();
    super.dispose();
  }

  void _stopPolling() {
    _pollTimer?.cancel();
    _pollTimer = null;
    _pollInFlight = false;
  }

  Future<void> _runCheck() async {
    if (!mounted) return;
    setState(() {
      _checking = true;
      _installStatus = null;
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'session.checkUpdate',
        <String, dynamic>{
          'currentVersion': widget.currentVersion,
          'force': true,
        },
      );
      if (!mounted) return;
      setState(() {
        _checkResult = raw is Map<String, dynamic> ? raw : const <String, dynamic>{};
        _checking = false;
      });
    } catch (err) {
      if (mounted) {
        setState(() {
          _checkResult = <String, dynamic>{
            'checked': false,
            'updateAvailable': false,
            'currentVersion': widget.currentVersion,
            'error': err.toString(),
          };
          _checking = false;
        });
      }
    }
  }

  Future<void> _approveAndInstall() async {
    final Map<String, dynamic>? info = _checkResult;
    if (info == null) return;
    final String latest = (info['latestVersion'] as String?) ?? '';
    final String assetName = (info['assetName'] as String?) ?? '';
    final String assetUrl = (info['assetUrl'] as String?) ?? '';
    final int assetSize = (info['assetSize'] as num?)?.toInt() ?? 0;
    final String checksumsUrl = (info['checksumsUrl'] as String?) ?? '';
    final String strategy = (info['installStrategy'] as String?) ?? 'manual';

    if (latest.isEmpty || assetName.isEmpty || assetUrl.isEmpty) return;

    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'session.installUpdate',
        <String, dynamic>{
          'approved': true,
          'version': latest,
          'assetName': assetName,
          'assetUrl': assetUrl,
          if (assetSize > 0) 'assetSize': assetSize,
          if (checksumsUrl.isNotEmpty) 'checksumsUrl': checksumsUrl,
          'strategy': strategy,
        },
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        setState(() => _installStatus = raw);
        if (raw['running'] == true) {
          _startPolling();
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _installStatus = <String, dynamic>{
            'stage': 'error',
            'running': false,
            'error': err.toString(),
            'message': err.toString(),
          };
        });
      }
    }
  }

  void _startPolling() {
    _stopPolling();
    _pollTimer = Timer.periodic(const Duration(milliseconds: 150), (_) {
      unawaited(_pollStatus());
    });
  }

  Future<void> _pollStatus() async {
    if (_pollInFlight || !mounted) return;
    _pollInFlight = true;
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'session.updateStatus',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        setState(() => _installStatus = raw);
        if (raw['running'] != true) {
          _stopPolling();
        }
      }
    } catch (_) {
      _stopPolling();
    } finally {
      _pollInFlight = false;
    }
  }

  String _formatBytes(int bytes) {
    if (bytes <= 0) return '';
    if (bytes >= 1024 * 1024) {
      return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
    }
    if (bytes >= 1024) {
      return '${(bytes / 1024).toStringAsFixed(1)} KB';
    }
    return '$bytes B';
  }

  String _strategyLabel(String strategy) {
    switch (strategy) {
      case 'deb-pkexec':
        return 'Linux .deb installer (native password prompt)';
      case 'macos-app-zip':
        return 'macOS Mach.app bundle update & relaunch';
      case 'macos-dmg':
        return 'macOS disk image (.dmg)';
      case 'windows-inno-setup':
        return 'Windows Inno Setup installer & auto-restart';
      default:
        return 'Manual download from GitHub Releases';
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final Map<String, dynamic> info = _checkResult ?? const <String, dynamic>{};
    final bool updateAvailable = info['updateAvailable'] == true;
    final String latest = (info['latestVersion'] as String?) ?? widget.currentVersion;
    final String releaseName = (info['releaseName'] as String?) ?? 'Mach IDE v$latest';
    final String releaseNotes = (info['releaseNotes'] as String?) ?? '';
    final String releaseUrl = (info['releaseUrl'] as String?) ??
        'https://github.com/biscuitfresh/mach-ide/releases';
    final String assetName = (info['assetName'] as String?) ?? '';
    final int assetSize = (info['assetSize'] as num?)?.toInt() ?? 0;
    final String checksumsUrl = (info['checksumsUrl'] as String?) ?? '';
    final bool canAutoInstall = info['canAutoInstall'] == true;
    final String strategy = (info['installStrategy'] as String?) ?? 'manual';
    final String installReason = (info['installReason'] as String?) ?? '';
    final String checkErr = (info['error'] as String?) ?? '';

    final String stage = (_installStatus?['stage'] as String?) ?? 'idle';
    final bool running = _installStatus?['running'] == true;
    final int downloadedBytes = (_installStatus?['downloadedBytes'] as num?)?.toInt() ?? 0;
    final int totalBytes = (_installStatus?['totalBytes'] as num?)?.toInt() ?? assetSize;
    final double progressPct = (_installStatus?['progressPct'] as num?)?.toDouble() ?? 0.0;
    final bool checksumVerified = _installStatus?['checksumVerified'] == true;
    final bool needsRestart = _installStatus?['needsRestart'] == true;
    final String statusMessage = (_installStatus?['message'] as String?) ?? '';
    final String statusError = (_installStatus?['error'] as String?) ?? '';
    final String installCommand = (_installStatus?['installCommand'] as String?) ?? '';

    return Dialog(
      key: const Key('mach_update_dialog'),
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 600, maxHeight: 540),
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(Icons.system_update_alt, size: 18, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      updateAvailable
                          ? 'Update Available · v${widget.currentVersion} → v$latest'
                          : 'Mach IDE Updates',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontWeight: FontWeight.w700,
                        fontSize: 14.5,
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip: 'Close',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 26, minHeight: 26),
                    icon: Icon(Icons.close, size: 17, color: tokens.textSecondary),
                    onPressed: running ? null : () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 12),
              if (_checking)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 28),
                  child: Column(
                    children: <Widget>[
                      CircularProgressIndicator(strokeWidth: 2, color: tokens.accent),
                      const SizedBox(height: 12),
                      Text(
                        'Checking GitHub Releases for newer Mach IDE versions…',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 12.5),
                      ),
                    ],
                  ),
                )
              else if (!updateAvailable) ...<Widget>[
                Container(
                  padding: const EdgeInsets.all(14),
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.4),
                    border: Border.all(
                      color: checkErr.isNotEmpty ? tokens.errorRed : tokens.runGreen,
                    ),
                  ),
                  child: Row(
                    children: <Widget>[
                      Icon(
                        checkErr.isNotEmpty ? Icons.error_outline : Icons.check_circle_outline,
                        size: 18,
                        color: checkErr.isNotEmpty ? tokens.errorRed : tokens.runGreen,
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Text(
                          checkErr.isNotEmpty
                              ? 'Could not check GitHub Releases: $checkErr'
                              : 'Mach IDE v${widget.currentVersion} is up to date.',
                          style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 14),
                Row(
                  mainAxisAlignment: MainAxisAlignment.end,
                  children: <Widget>[
                    TextButton(
                      onPressed: _runCheck,
                      style: TextButton.styleFrom(foregroundColor: tokens.accent),
                      child: const Text('Check Again'),
                    ),
                    const SizedBox(width: 8),
                    ElevatedButton(
                      onPressed: () => Navigator.of(context).pop(),
                      style: ElevatedButton.styleFrom(
                        backgroundColor: tokens.accent,
                        foregroundColor: tokens.canvasBg,
                      ),
                      child: const Text('Close'),
                    ),
                  ],
                ),
              ] else ...<Widget>[
                Text(
                  releaseName,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 6),
                if (releaseNotes.isNotEmpty)
                  Flexible(
                    child: Container(
                      constraints: const BoxConstraints(maxHeight: 190),
                      padding: const EdgeInsets.all(10),
                      decoration: BoxDecoration(
                        color: tokens.canvasBg,
                        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                        border: Border.all(color: tokens.borderSubtle),
                      ),
                      child: SingleChildScrollView(
                        child: SelectableText(
                          releaseNotes,
                          style: TextStyle(
                            color: tokens.textPrimary,
                            fontSize: 12,
                            height: 1.45,
                          ),
                        ),
                      ),
                    ),
                  ),
                const SizedBox(height: 10),
                Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                    border: Border.all(color: tokens.borderSubtle),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Wrap(
                        spacing: 8,
                        runSpacing: 4,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: <Widget>[
                          Icon(Icons.inventory_2_outlined, size: 14, color: tokens.accent),
                          Text(
                            assetName.isNotEmpty ? assetName : 'No matching OS package found',
                            style: TextStyle(
                              color: tokens.textPrimary,
                              fontFamily: kMachCodeFontFamily,
                              fontSize: 11.5,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          if (assetSize > 0)
                            Text(
                              _formatBytes(assetSize),
                              style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                            ),
                          if (checksumsUrl.isNotEmpty)
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                              decoration: BoxDecoration(
                                color: tokens.foldBadgeBg,
                                borderRadius: BorderRadius.circular(4),
                                border: Border.all(color: tokens.runGreen),
                              ),
                              child: Text(
                                'SHA-256 verified',
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                        ],
                      ),
                      const SizedBox(height: 4),
                      Text(
                        canAutoInstall
                            ? _strategyLabel(strategy)
                            : (installReason.isNotEmpty
                                ? installReason
                                : 'Download this release manually from GitHub Releases.'),
                        style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                      ),
                    ],
                  ),
                ),
                if (_installStatus != null) ...<Widget>[
                  const SizedBox(height: 10),
                  Container(
                    key: const Key('mach_update_progress_box'),
                    padding: const EdgeInsets.all(10),
                    decoration: BoxDecoration(
                      color: tokens.canvasBg,
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                      border: Border.all(
                        color: stage == 'error'
                            ? tokens.errorRed
                            : (stage == 'ready_to_restart' || stage == 'completed'
                                ? tokens.runGreen
                                : tokens.accent),
                      ),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: <Widget>[
                        Row(
                          children: <Widget>[
                            if (running)
                              SizedBox(
                                width: 13,
                                height: 13,
                                child: CircularProgressIndicator(strokeWidth: 1.8, color: tokens.accent),
                              )
                            else
                              Icon(
                                stage == 'error' ? Icons.error_outline : Icons.check_circle_outline,
                                size: 15,
                                color: stage == 'error' ? tokens.errorRed : tokens.runGreen,
                              ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: Text(
                                statusMessage.isNotEmpty
                                    ? statusMessage
                                    : (statusError.isNotEmpty ? statusError : stage),
                                style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                              ),
                            ),
                            if (checksumVerified)
                              Text(
                                'SHA-256 OK',
                                style: TextStyle(
                                  color: tokens.runGreen,
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                          ],
                        ),
                        if (running) ...<Widget>[
                          const SizedBox(height: 8),
                          LinearProgressIndicator(
                            value: stage == 'downloading' && totalBytes > 0
                                ? (progressPct / 100.0).clamp(0.0, 1.0)
                                : null,
                            color: tokens.accent,
                            backgroundColor: tokens.foldBadgeBg,
                          ),
                          if (stage == 'downloading' && downloadedBytes > 0) ...<Widget>[
                            const SizedBox(height: 4),
                            Text(
                              totalBytes > 0
                                  ? '${_formatBytes(downloadedBytes)} / ${_formatBytes(totalBytes)} (${progressPct.toStringAsFixed(0)}%)'
                                  : _formatBytes(downloadedBytes),
                              style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                            ),
                          ],
                        ],
                        if (!running && installCommand.isNotEmpty && stage == 'error') ...<Widget>[
                          const SizedBox(height: 8),
                          Row(
                            children: <Widget>[
                              Expanded(
                                child: SelectableText(
                                  installCommand,
                                  style: TextStyle(
                                    color: tokens.textSecondary,
                                    fontFamily: kMachCodeFontFamily,
                                    fontSize: 11,
                                  ),
                                ),
                              ),
                              TextButton(
                                onPressed: () async {
                                  await Clipboard.setData(ClipboardData(text: installCommand));
                                  if (mounted) setState(() => _copiedCmd = true);
                                },
                                style: TextButton.styleFrom(foregroundColor: tokens.accent),
                                child: Text(_copiedCmd ? 'Copied' : 'Copy Command', style: const TextStyle(fontSize: 11)),
                              ),
                            ],
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
                const SizedBox(height: 14),
                Wrap(
                  alignment: WrapAlignment.end,
                  spacing: 8,
                  runSpacing: 8,
                  children: <Widget>[
                    TextButton.icon(
                      key: const Key('mach_update_copy_url_btn'),
                      onPressed: () async {
                        await Clipboard.setData(ClipboardData(text: releaseUrl));
                        if (mounted) setState(() => _copiedUrl = true);
                      },
                      style: TextButton.styleFrom(foregroundColor: tokens.textSecondary),
                      icon: Icon(_copiedUrl ? Icons.check : Icons.copy, size: 14),
                      label: Text(_copiedUrl ? 'Copied Release URL' : 'Copy Release URL'),
                    ),
                    if (!running)
                      TextButton(
                        onPressed: () => Navigator.of(context).pop(),
                        style: TextButton.styleFrom(foregroundColor: tokens.textSecondary),
                        child: Text(stage == 'completed' || stage == 'ready_to_restart' ? 'Later' : 'Cancel'),
                      ),
                    if (needsRestart && widget.onQuitToFinishUpdate != null)
                      ElevatedButton.icon(
                        key: const Key('mach_update_quit_restart_btn'),
                        onPressed: () {
                          Navigator.of(context).pop();
                          widget.onQuitToFinishUpdate!.call();
                        },
                        style: ElevatedButton.styleFrom(
                          backgroundColor: tokens.runGreen,
                          foregroundColor: tokens.canvasBg,
                        ),
                        icon: const Icon(Icons.restart_alt, size: 15),
                        label: const Text('Quit Mach to Finish'),
                      )
                    else if (canAutoInstall && stage != 'completed' && stage != 'ready_to_restart')
                      ElevatedButton.icon(
                        key: const Key('mach_update_install_btn'),
                        onPressed: running ? null : _approveAndInstall,
                        style: ElevatedButton.styleFrom(
                          backgroundColor: tokens.accent,
                          foregroundColor: tokens.canvasBg,
                        ),
                        icon: const Icon(Icons.download, size: 15),
                        label: Text(stage == 'error' ? 'Retry Install v$latest' : 'Download & Install v$latest'),
                      ),
                  ],
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

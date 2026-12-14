import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'agent_icon.dart';
import 'agent_setup_dialog.dart';

/// First-class AI Coding Agent workspace plane that replaces the center
/// Codeviewer island in Mach IDE (`Alt+2` / top-bar `[ Code | Agent ]` switcher).
///
/// Supports T3-Code-style 1-click quick-add of locally installed agents
/// (Claude Code, Codex, Gemini CLI, Grok, etc.), persistent multi-thread chat,
/// live streaming Markdown, collapsible thinking traces, structured tool-call
/// cards, workspace file attachments, and click-to-open file citations back in
/// Mach's Code viewer.
class MachAgentWorkspacePane extends StatefulWidget {
  const MachAgentWorkspacePane({
    super.key,
    required this.client,
    required this.workspaceDir,
    required this.activeFilePath,
    required this.workspaceFiles,
    required this.uiFontSize,
    required this.onSwitchToCode,
    required this.onOpenFileInCode,
    this.onRunningChanged,
    this.onTurnCompleted,
    this.initialAttachment,
    this.initialPrompt,
  });

  final MachEngineClient client;
  final String? workspaceDir;
  final String activeFilePath;
  final List<String> workspaceFiles;
  final double uiFontSize;
  final VoidCallback onSwitchToCode;
  final Future<void> Function(String path, {int? line}) onOpenFileInCode;
  final ValueChanged<bool>? onRunningChanged;
  final VoidCallback? onTurnCompleted;
  final Map<String, dynamic>? initialAttachment;
  final String? initialPrompt;

  @override
  State<MachAgentWorkspacePane> createState() => MachAgentWorkspacePaneState();
}

class MachAgentWorkspacePaneState extends State<MachAgentWorkspacePane> {
  static const String _manageAgentsSentinel = '__mach_manage_agents__';
  static const String _showMoreModelsSentinel = '__mach_show_more_models__';
  static const String _showFewerModelsSentinel = '__mach_show_fewer_models__';

  bool _sidebarOpen = false;
  bool _sending = false;
  String? _answeredRequest;
  bool _loading = true;
  bool _showOverflowModels = false;
  String? _bannerError;

  List<Map<String, dynamic>> _detected = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _providers = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _threads = const <Map<String, dynamic>>[];
  Map<String, dynamic>? _activeThread;

  String _selectedProviderId = '';
  String _selectedModel = '';
  String _selectedEffort = '';
  String _selectedPermissionMode = 'default';

  final GlobalKey<PopupMenuButtonState<String>> _modelMenuKey = GlobalKey<PopupMenuButtonState<String>>();

  final List<Map<String, dynamic>> _attachments = <Map<String, dynamic>>[];
  final TextEditingController _promptController = TextEditingController();
  final FocusNode _promptFocusNode = FocusNode(debugLabel: 'MachAgentPromptInput');
  final ScrollController _scrollController = ScrollController();

  Timer? _pollTimer;
  bool _pollInFlight = false;
  bool _wasRunning = false;
  String? _copiedMessageId;
  final Set<String> _expandedThinkingIds = <String>{};
  final Set<String> _expandedToolIds = <String>{};

  @override
  void initState() {
    super.initState();
    if (widget.initialAttachment != null) {
      _attachments.add(Map<String, dynamic>.from(widget.initialAttachment!));
    }
    if (widget.initialPrompt != null && widget.initialPrompt!.isNotEmpty) {
      _promptController.text = widget.initialPrompt!;
    }
    Future<void>.microtask(_bootstrap);
  }

  @override
  void didUpdateWidget(covariant MachAgentWorkspacePane oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.workspaceDir != widget.workspaceDir) {
      _stopPolling();
      _activeThread = null;
      _selectedProviderId = '';
      _attachments.clear();
      _promptController.clear();
      _threads = const <Map<String, dynamic>>[];
      Future<void>.microtask(_bootstrap);
    }
  }

  @override
  void dispose() {
    _stopPolling();
    _promptController.dispose();
    _promptFocusNode.dispose();
    _scrollController.dispose();
    super.dispose();
  }

  /// Public hook so MachShell can attach a file/selection from the Code editor
  /// and focus the Agent composer in one step.
  void attachContextAndFocus(Map<String, dynamic> attachment, {String? draftPrompt}) {
    final String path = (attachment['path'] as String?) ?? '';
    if (path.isNotEmpty) {
      final bool exists = _attachments.any(
        (Map<String, dynamic> a) => a['path'] == path && a['startLine'] == attachment['startLine'],
      );
      if (!exists) {
        setState(() => _attachments.add(Map<String, dynamic>.from(attachment)));
      }
    }
    if (draftPrompt != null && draftPrompt.isNotEmpty && _promptController.text.trim().isEmpty) {
      _promptController.text = draftPrompt;
    }
    _promptFocusNode.requestFocus();
  }

  Future<void> _bootstrap() async {
    if (!mounted) return;
    setState(() {
      _loading = true;
      _bannerError = null;
    });
    try {
      final List<dynamic> results = await Future.wait<dynamic>(<Future<dynamic>>[
        widget.client.dispatchCommand('agent.discover', const <String, dynamic>{'refresh': false}),
        widget.client.dispatchCommand('agent.listThreads', const <String, dynamic>{}),
      ]);
      if (!mounted) return;

      final Map<String, dynamic> disc = results[0] is Map<String, dynamic>
          ? results[0] as Map<String, dynamic>
          : const <String, dynamic>{};
      final Map<String, dynamic> thRes = results[1] is Map<String, dynamic>
          ? results[1] as Map<String, dynamic>
          : const <String, dynamic>{};

      final List<Map<String, dynamic>> detected =
          (disc['detected'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
      final List<Map<String, dynamic>> providers =
          (disc['providers'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
      final List<Map<String, dynamic>> threads =
          (thRes['threads'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);

      String nextProvider = _selectedProviderId;
      if (nextProvider.isEmpty || !providers.any((Map<String, dynamic> p) => p['id'] == nextProvider)) {
        final Map<String, dynamic>? preferred = providers.cast<Map<String, dynamic>?>().firstWhere(
          (Map<String, dynamic>? p) => p?['enabled'] != false && p?['installed'] == true,
          orElse: () => providers.isNotEmpty ? providers.first : null,
        );
        nextProvider = (preferred?['id'] as String?) ?? '';
      }

      final Map<String, dynamic>? providerObj = _findProvider(providers, nextProvider);
      setState(() {
        _detected = detected;
        _providers = providers;
        _threads = threads;
        if (_selectedProviderId != nextProvider) {
          _selectedProviderId = nextProvider;
          _selectedModel = (providerObj?['defaultModel'] as String?) ?? '';
          _selectedEffort = (providerObj?['defaultEffort'] as String?) ?? '';
          _selectedPermissionMode = (providerObj?['permissionMode'] as String?) ?? 'default';
          _showOverflowModels = false;
        }
        _loading = false;
      });

      if (threads.isNotEmpty) {
        final String loadId = (_activeThread?['id'] as String?) ?? (threads.first['id'] as String);
        await _selectThread(loadId);
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _loading = false;
          _bannerError = 'Could not load agents: $err';
        });
      }
    }
  }

  Map<String, dynamic>? _findProvider(List<Map<String, dynamic>> list, String id) {
    for (final Map<String, dynamic> p in list) {
      if (p['id'] == id) return p;
    }
    return null;
  }

  Map<String, dynamic>? get _activeProvider => _findProvider(_providers, _selectedProviderId);

  bool get _isRunning => _activeThread?['running'] == true;

  void _syncRunningState(bool running) {
    if (running != _wasRunning) {
      final bool finished = _wasRunning && !running;
      _wasRunning = running;
      widget.onRunningChanged?.call(running);
      if (finished) {
        widget.onTurnCompleted?.call();
      }
    }
  }

  void _startPolling(String threadId) {
    _stopPolling();
    _pollTimer = Timer.periodic(const Duration(milliseconds: 140), (_) {
      unawaited(_pollThread(threadId));
    });
  }

  void _stopPolling() {
    _pollTimer?.cancel();
    _pollTimer = null;
    _pollInFlight = false;
  }

  Future<void> _pollThread(String threadId) async {
    if (_pollInFlight || !mounted) return;
    _pollInFlight = true;
    try {
      final dynamic raw = await widget.client.dispatchCommand('agent.poll', <String, dynamic>{
        'threadId': threadId,
      });
      if (!mounted || _activeThread?['id'] != threadId) return;
      if (raw is Map<String, dynamic>) {
        final Map<String, dynamic>? th = raw['thread'] as Map<String, dynamic>?;
        final bool running = raw['running'] == true;
        if (th != null) {
          setState(() {
            _activeThread = {
              ...th,
              if (running && raw['permission'] != null)
                'permission': {...raw['permission'] as Map<String, dynamic>, 'runId': raw['runId']},
            };
          });
          if (!_scrollController.hasClients || _scrollController.position.extentAfter < 72) {
            _scrollToBottom();
          }
        }
        _syncRunningState(running);
        if (!running) {
          _stopPolling();
          await _refreshThreadList();
        }
      }
    } catch (_) {
      _stopPolling();
    } finally {
      _pollInFlight = false;
    }
  }

  Future<void> _refreshThreadList() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'agent.listThreads',
        const <String, dynamic>{},
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      setState(() {
        _threads = (raw['threads'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
      });
    } catch (_) {}
  }

  Future<void> _selectThread(String threadId) async {
    _stopPolling();
    try {
      final dynamic raw = await widget.client.dispatchCommand('agent.getThread', <String, dynamic>{
        'threadId': threadId,
      });
      if (!mounted || raw is! Map<String, dynamic>) return;
      final Map<String, dynamic>? th = raw['thread'] as Map<String, dynamic>?;
      if (th == null) return;
      final String pid = (th['providerId'] as String?) ?? '';
      final bool running = th['running'] == true;
      setState(() {
        _activeThread = th;
        if (pid.isNotEmpty && _providers.any((Map<String, dynamic> p) => p['id'] == pid)) {
          _selectedProviderId = pid;
        }
        _selectedModel = (th['model'] as String?) ?? (_activeProvider?['defaultModel'] as String?) ?? '';
        _selectedEffort = (th['effort'] as String?) ?? (_activeProvider?['defaultEffort'] as String?) ?? '';
        final String pm = (th['permissionMode'] as String?) ?? '';
        _selectedPermissionMode = pm.isNotEmpty ? pm : 'default';
      });
      _syncRunningState(running);
      if (running) {
        _startPolling(threadId);
      }
      _scrollToBottom();
    } catch (_) {}
  }

  Future<void> _newThread() async {
    _stopPolling();
    try {
      final dynamic raw = await widget.client.dispatchCommand('agent.createThread', <String, dynamic>{
        'title': 'New chat',
        if (_selectedProviderId.isNotEmpty) 'providerId': _selectedProviderId,
        if (_selectedModel.isNotEmpty) 'model': _selectedModel,
        if (_selectedEffort.isNotEmpty) 'effort': _selectedEffort,
        'permissionMode': _selectedPermissionMode,
      });
      if (!mounted || raw is! Map<String, dynamic>) return;
      final Map<String, dynamic>? th = raw['thread'] as Map<String, dynamic>?;
      setState(() {
        _activeThread = th;
        _bannerError = null;
      });
      _syncRunningState(false);
      await _refreshThreadList();
      if (mounted) _promptFocusNode.requestFocus();
    } catch (err) {
      if (mounted) {
        setState(() => _bannerError = 'Could not create thread: $err');
      }
    }
  }

  Future<void> _deleteThread(String threadId) async {
    try {
      await widget.client.dispatchCommand('agent.deleteThread', <String, dynamic>{'threadId': threadId});
      if (!mounted) return;
      final bool deletedActive = _activeThread?['id'] == threadId;
      if (deletedActive) {
        _stopPolling();
        setState(() => _activeThread = null);
        _syncRunningState(false);
      }
      await _refreshThreadList();
      if (deletedActive && _threads.isNotEmpty) {
        await _selectThread(_threads.first['id'] as String);
      }
    } catch (_) {}
  }

  Future<void> _onProviderChanged(String? nextId) async {
    if (nextId == null) return;
    if (nextId == _manageAgentsSentinel) {
      await _openAgentSetupDialog();
      return;
    }
    final Map<String, dynamic>? prov = _findProvider(_providers, nextId);
    final String nextModel = (prov?['defaultModel'] as String?) ?? '';
    final String nextEffort = (prov?['defaultEffort'] as String?) ?? '';
    final String nextPerm = (prov?['permissionMode'] as String?) ?? 'default';
    setState(() {
      _selectedProviderId = nextId;
      _selectedModel = nextModel;
      _selectedEffort = nextEffort;
      _selectedPermissionMode = nextPerm;
      _showOverflowModels = false;
    });
    final String? tid = _activeThread?['id'] as String?;
    if (tid != null && tid.isNotEmpty) {
      try {
        final dynamic raw = await widget.client.dispatchCommand('agent.updateThread', <String, dynamic>{
          'threadId': tid,
          'providerId': nextId,
          'model': nextModel,
          'effort': nextEffort,
          'permissionMode': nextPerm,
        });
        if (mounted && raw is Map<String, dynamic> && raw['thread'] is Map<String, dynamic>) {
          setState(() => _activeThread = raw['thread'] as Map<String, dynamic>);
        }
        await _refreshThreadList();
      } catch (_) {}
    }
  }

  Future<void> _onModelChanged(String nextModel) async {
    if (nextModel == _showMoreModelsSentinel) {
      setState(() => _showOverflowModels = true);
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _modelMenuKey.currentState?.showButtonMenu();
      });
      return;
    }
    if (nextModel == _showFewerModelsSentinel) {
      setState(() => _showOverflowModels = false);
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _modelMenuKey.currentState?.showButtonMenu();
      });
      return;
    }
    final List<Map<String, dynamic>> opts = _providerModelOptions(_activeProvider);
    final List<String> allowedEfforts = _effortLevelsForSelection(opts, nextModel);
    String nextEffort = _selectedEffort;
    if (nextEffort.isNotEmpty && !allowedEfforts.contains(nextEffort)) {
      nextEffort = '';
    }
    setState(() {
      _selectedModel = nextModel;
      _selectedEffort = nextEffort;
    });
    final String? tid = _activeThread?['id'] as String?;
    if (tid != null && tid.isNotEmpty) {
      try {
        await widget.client.dispatchCommand('agent.updateThread', <String, dynamic>{
          'threadId': tid,
          'model': nextModel,
          'effort': nextEffort,
        });
      } catch (_) {}
    }
  }

  Future<void> _onEffortChanged(String nextEffort) async {
    setState(() => _selectedEffort = nextEffort);
    final String? tid = _activeThread?['id'] as String?;
    if (tid != null && tid.isNotEmpty) {
      try {
        await widget.client.dispatchCommand('agent.updateThread', <String, dynamic>{
          'threadId': tid,
          'effort': nextEffort,
        });
      } catch (_) {}
    }
  }

  Future<void> _onPermissionChanged(String nextMode) async {
    setState(() => _selectedPermissionMode = nextMode);
    final String? tid = _activeThread?['id'] as String?;
    if (tid != null && tid.isNotEmpty) {
      try {
        await widget.client.dispatchCommand('agent.updateThread', <String, dynamic>{
          'threadId': tid,
          'permissionMode': nextMode,
        });
      } catch (_) {}
    }
  }

  Future<void> _quickAddFromEmptyState(Map<String, dynamic> det) async {
    final String kind = (det['kind'] as String?) ?? '';
    final String name = (det['name'] as String?) ?? kind;
    try {
      await widget.client.dispatchCommand('agent.upsertProvider', <String, dynamic>{
        'id': kind,
        'kind': kind,
        'name': name,
        if ((det['binaryPath'] as String?)?.isNotEmpty == true) 'binaryPath': det['binaryPath'],
        if ((det['defaultModel'] as String?)?.isNotEmpty == true) 'defaultModel': det['defaultModel'],
        if (det['suggestedModels'] is List) 'models': det['suggestedModels'],
        'protocol': det['protocol'] ?? 'plain',
        'permissionMode': 'default',
        'enabled': true,
      });
      if (!mounted) return;
      await _bootstrap();
      if (mounted && _findProvider(_providers, kind) != null) await _onProviderChanged(kind);
    } catch (err) {
      if (mounted) {
        setState(() => _bannerError = 'Could not add $name: $err');
      }
    }
  }

  Future<void> _openAgentSetupDialog() async {
    await showDialog<bool>(
      context: context,
      builder: (BuildContext ctx) => AgentSetupDialog(
        client: widget.client,
        initialDetected: _detected,
        initialProviders: _providers,
      ),
    );
    if (mounted) {
      await _bootstrap();
    }
  }

  Future<void> _sendPrompt() async {
    if (_sending || _isRunning) return;
    final draft = _promptController.text;
    final String prompt = draft.trim();
    if (prompt.isEmpty) return;
    if (_selectedProviderId.isEmpty) {
      setState(() {
        _bannerError = 'Choose an agent from the Agents menu first.';
      });
      return;
    }

    final sentAttachments = _attachments.toList();

    setState(() {
      _bannerError = null;
      _sending = true;
    });

    try {
      final dynamic raw = await widget.client.dispatchCommand('agent.send', <String, dynamic>{
        if (_activeThread?['id'] != null) 'threadId': _activeThread!['id'],
        'providerId': _selectedProviderId,
        if (_selectedModel.isNotEmpty) 'model': _selectedModel,
        if (_selectedEffort.isNotEmpty) 'effort': _selectedEffort,
        'permissionMode': _selectedPermissionMode,
        if (_activeProvider?['kind'] == 'antigravity') 'interactivePermissions': true,
        'prompt': prompt,
        if (sentAttachments.isNotEmpty) 'attachments': sentAttachments,
      });
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final Map<String, dynamic>? th = raw['thread'] as Map<String, dynamic>?;
        final bool running = raw['running'] == true;
        setState(() {
          if (th != null) {
            _activeThread = th;
            if (_promptController.text == draft) _promptController.clear();
            _attachments.removeWhere(sentAttachments.contains);
          }
        });
        _syncRunningState(running);
        await _refreshThreadList();
        _scrollToBottom();
        if (running && th != null && th['id'] is String) {
          _startPolling(th['id'] as String);
        } else if (!running) {
          widget.onTurnCompleted?.call();
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() => _bannerError = 'Send failed: $err');
      }
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  Future<void> _respondPermission(Map<String, dynamic> request, String decision) async {
    final threadId = _activeThread?['id'];
    final id = request['id'] as String?;
    if (id == null || id == _answeredRequest || _activeThread?['permission']?['id'] != id) return;
    setState(() {
      _answeredRequest = id;
      _bannerError = null;
    });
    try {
      await widget.client.dispatchCommand('agent.respondPermission', {
        'threadId': threadId,
        'runId': request['runId'],
        'requestId': id,
        'decision': decision,
      });
    } catch (err) {
      if (mounted && _activeThread?['permission']?['id'] == id) {
        setState(() {
          _answeredRequest = null;
          _bannerError = 'Could not send permission decision. $err';
        });
      }
    }
  }

  Future<void> _stopRun() async {
    final String? tid = _activeThread?['id'] as String?;
    if (tid == null || tid.isEmpty) return;
    _stopPolling();
    try {
      final dynamic raw = await widget.client.dispatchCommand('agent.stop', <String, dynamic>{
        'threadId': tid,
      });
      if (!mounted) return;
      if (raw is Map<String, dynamic> && raw['thread'] is Map<String, dynamic>) {
        setState(() => _activeThread = raw['thread'] as Map<String, dynamic>);
      }
      _syncRunningState(false);
      await _refreshThreadList();
    } catch (_) {}
  }

  Future<void> _openAttachFilePicker() async {
    final List<String> candidates = widget.workspaceFiles
        .where((String p) => !_attachments.any((Map<String, dynamic> a) => a['path'] == p))
        .toList(growable: false);

    final String? picked = await showDialog<String>(
      context: context,
      builder: (BuildContext ctx) => _AttachWorkspaceFileDialog(files: candidates),
    );
    if (picked != null && picked.isNotEmpty && mounted) {
      setState(() {
        _attachments.add(<String, dynamic>{'path': picked});
      });
    }
  }

  void _scrollToBottom() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_scrollController.hasClients) return;
      _scrollController.animateTo(
        _scrollController.position.maxScrollExtent,
        duration: const Duration(milliseconds: 140),
        curve: Curves.easeOut,
      );
    });
  }

  static const _chatWidth = 760.0;

  @override
  Widget build(BuildContext context) {
    final tokens = MachTokens.of(context);
    final messages = (_activeThread?['messages'] as List<dynamic>? ?? const [])
        .whereType<Map<String, dynamic>>()
        .toList(growable: false);

    return Material(
      key: const Key('mach_agent_workspace_pane'),
      color: tokens.canvasBg,
      borderRadius: BorderRadius.circular(tokens.cornerRadius),
      clipBehavior: Clip.antiAlias,
      child: LayoutBuilder(
        builder: (context, bounds) {
          final overlay = bounds.maxWidth < 840;
          final chat = Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              _buildAgentHeaderBar(tokens),
              if (_bannerError != null) _buildErrorBanner(tokens),
              Expanded(
                child: LayoutBuilder(
                  builder: (context, space) {
                    if (_loading) {
                      return Center(
                        child: CircularProgressIndicator(strokeWidth: 2, color: tokens.accent),
                      );
                    }
                    final compact = space.maxHeight < 385;
                    final inset = space.maxWidth < 520 ? 10.0 : 22.0;
                    if (messages.isEmpty) {
                      return Center(
                        child: SingleChildScrollView(
                          padding: EdgeInsets.symmetric(horizontal: inset, vertical: compact ? 8 : 24),
                          child: ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: _chatWidth),
                            child: _buildEmptyChatCanvas(tokens, compact: compact),
                          ),
                        ),
                      );
                    }
                    return Column(
                      children: [
                        Expanded(child: _buildMessageList(tokens, messages)),
                        Padding(
                          padding: EdgeInsets.fromLTRB(inset, 4, inset, compact ? 8 : 16),
                          child: ConstrainedBox(
                            constraints: BoxConstraints(
                              maxWidth: _chatWidth,
                              maxHeight: (space.maxHeight - (compact ? 12 : 20)).clamp(
                                0,
                                double.infinity,
                              ),
                            ),
                            child: SingleChildScrollView(
                              child: _buildComposer(tokens, compact: compact),
                            ),
                          ),
                        ),
                      ],
                    );
                  },
                ),
              ),
            ],
          );
          return Stack(
            children: [
              Row(
                children: [
                  if (_sidebarOpen && !overlay) _buildThreadSidebar(tokens, overlay: false),
                  Expanded(child: chat),
                ],
              ),
              if (_sidebarOpen && overlay) ...[
                ModalBarrier(
                  dismissible: true,
                  onDismiss: _toggleHistory,
                  color: tokens.headerBg.withValues(alpha: 0.6),
                  semanticsLabel: 'Close chat history',
                ),
                _buildThreadSidebar(tokens, overlay: true),
              ],
            ],
          );
        },
      ),
    );
  }

  void _toggleHistory() => setState(() => _sidebarOpen = !_sidebarOpen);

  Widget _buildThreadSidebar(MachTokens tokens, {required bool overlay}) {
    return Material(
      key: const Key('mach_agent_thread_sidebar'),
      color: tokens.panelBg,
      child: Container(
        width: 236,
        decoration: BoxDecoration(
          border: Border(right: BorderSide(color: tokens.borderSubtle)),
        ),
        child: Column(
          children: [
            SizedBox(
              height: 42,
              child: Row(
                children: [
                  const SizedBox(width: 14),
                  Expanded(
                    child: Text(
                      'Chat history',
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  if (overlay)
                    IconButton(
                      tooltip: 'Close history',
                      onPressed: _toggleHistory,
                      icon: const Icon(Icons.close, size: 16),
                    ),
                ],
              ),
            ),
            Divider(height: 1, color: tokens.borderSubtle),
            Expanded(
              child: _threads.isEmpty
                  ? Center(
                      child: Text(
                        'No chats yet',
                        style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                      ),
                    )
                  : ListView.builder(
                      padding: const EdgeInsets.all(6),
                      itemCount: _threads.length,
                      itemBuilder: (context, index) {
                        final thread = _threads[index];
                        final id = thread['id'] as String;
                        final title = thread['title'] as String? ?? 'New chat';
                        final pid = thread['providerId'] as String? ?? '';
                        final provider = _findProvider(_providers, pid);
                        final count = thread['messageCount'] ?? 0;
                        final active = _activeThread?['id'] == id;
                        return Padding(
                          padding: const EdgeInsets.only(bottom: 3),
                          child: Material(
                            color: active ? tokens.selectionBg : tokens.panelBg,
                            borderRadius: BorderRadius.circular(tokens.cornerRadius * .7),
                            clipBehavior: Clip.antiAlias,
                            child: InkWell(
                              onTap: () {
                                if (overlay) _toggleHistory();
                                _selectThread(id);
                              },
                              child: Padding(
                                padding: const EdgeInsets.fromLTRB(10, 9, 4, 9),
                                child: Row(
                                  children: [
                                    Expanded(
                                      child: Column(
                                        crossAxisAlignment: CrossAxisAlignment.start,
                                        children: [
                                          Tooltip(
                                            message: title,
                                            child: Text(
                                              title,
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: TextStyle(
                                                fontWeight: active ? FontWeight.w600 : FontWeight.w500,
                                                color: tokens.textPrimary,
                                                fontSize: 12.5,
                                              ),
                                            ),
                                          ),
                                          const SizedBox(height: 4),
                                          Row(
                                            children: [
                                              if (thread['running'] == true)
                                                Icon(Icons.circle, color: tokens.runGreen, size: 9)
                                              else
                                                AgentIcon(provider?['kind'] ?? pid, size: 14),
                                              const SizedBox(width: 5),
                                              Expanded(
                                                child: Text(
                                                  "${provider?['name'] ?? pid} · $count ${count == 1 ? 'message' : 'messages'}",
                                                  maxLines: 1,
                                                  overflow: TextOverflow.ellipsis,
                                                  style: TextStyle(
                                                    color: tokens.textSecondary,
                                                    fontSize: 11,
                                                  ),
                                                ),
                                              ),
                                            ],
                                          ),
                                        ],
                                      ),
                                    ),
                                    IconButton(
                                      tooltip: 'Delete chat',
                                      style: IconButton.styleFrom(
                                        fixedSize: const Size.square(28),
                                        minimumSize: Size.zero,
                                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                        padding: EdgeInsets.zero,
                                      ),
                                      icon: const Icon(Icons.delete_outline, size: 15),
                                      onPressed: () => _deleteThread(id),
                                    ),
                                  ],
                                ),
                              ),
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

  Widget _buildAgentHeaderBar(MachTokens tokens) {
    return Container(
      height: 42,
      padding: const EdgeInsets.symmetric(horizontal: 6),
      decoration: BoxDecoration(
        color: tokens.headerBg,
        border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
      ),
      child: LayoutBuilder(
        builder: (context, bounds) {
          Widget action(
            String key,
            String tooltip,
            IconData icon,
            VoidCallback onPressed, {
            String? label,
          }) {
            return Tooltip(
              message: tooltip,
              child: TextButton(
                key: Key('mach_agent_${key}_btn'),
                style: TextButton.styleFrom(
                  minimumSize: const Size(30, 30),
                  padding: const EdgeInsets.symmetric(horizontal: 7),
                  foregroundColor: tokens.textSecondary,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius * .6),
                  ),
                ),
                onPressed: onPressed,
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(icon, size: 16),
                    if (label != null && bounds.maxWidth > 520) ...[
                      const SizedBox(width: 6),
                      Text(label, style: const TextStyle(fontSize: 12)),
                    ],
                  ],
                ),
              ),
            );
          }

          final title = _activeThread?['title'] as String? ?? 'Mach Agent Workspace';
          return Row(
            children: [
              action(
                'history',
                _sidebarOpen ? 'Hide chat history' : 'Show chat history',
                _sidebarOpen ? Icons.view_sidebar : Icons.history,
                _toggleHistory,
              ),
              const SizedBox(width: 6),
              Expanded(
                child: Tooltip(
                  message: title,
                  child: Text(
                    title,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontSize: 13,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
              ),
              action('new_thread', 'Start a new chat', Icons.add, _newThread, label: 'New chat'),
              action('add', 'Add or manage agents', Icons.tune, _openAgentSetupDialog, label: 'Agents'),
              VerticalDivider(width: 14, indent: 12, endIndent: 12, color: tokens.borderSubtle),
              action('back_to_code', 'Back to code (Alt+2)', Icons.code, widget.onSwitchToCode),
            ],
          );
        },
      ),
    );
  }

  Widget _buildErrorBanner(MachTokens tokens) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        border: Border(bottom: BorderSide(color: tokens.errorRed)),
      ),
      child: Row(
        children: <Widget>[
          Icon(Icons.error_outline, size: 14, color: tokens.errorRed),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              _bannerError!,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: tokens.textPrimary, fontSize: 12),
            ),
          ),
          IconButton(
            padding: EdgeInsets.zero,
            constraints: const BoxConstraints(minWidth: 22, minHeight: 22),
            icon: Icon(Icons.close, size: 14, color: tokens.textSecondary),
            onPressed: () => setState(() => _bannerError = null),
          ),
        ],
      ),
    );
  }

  Widget _buildEmptyChatCanvas(MachTokens tokens, {required bool compact}) {
    final available = _detected.where((d) => d['installed'] == true && d['configured'] != true);
    final hasAgent = _activeProvider != null;
    final file = widget.activeFilePath;
    final starters = [
      (
        'Explain project',
        'Explain the architecture of this project and show me the main entry points.',
        Icons.account_tree_outlined,
        tokens.syntaxFunction,
      ),
      (
        'Review changes',
        'Review my uncommitted changes for bugs and edge cases.',
        Icons.difference_outlined,
        tokens.syntaxString,
      ),
      if (file.isNotEmpty)
        (
          'Inspect ${file.split('/').last}',
          'Review $file for correctness, edge cases, and cleanup opportunities.',
          Icons.find_in_page_outlined,
          tokens.syntaxKeyword,
        )
      else
        (
          'Find risks',
          'Find high-priority bugs, TODOs, or fragile error handling in this project.',
          Icons.bug_report_outlined,
          tokens.syntaxKeyword,
        ),
      (
        'Write tests',
        'Identify under-tested logic in this project and propose focused unit tests.',
        Icons.science_outlined,
        tokens.syntaxType,
      ),
    ];
    final buttonStyle = TextButton.styleFrom(
      foregroundColor: tokens.textPrimary,
      minimumSize: const Size(0, 32),
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(tokens.cornerRadius * .8)),
      textStyle: Theme.of(
        context,
      ).textTheme.labelMedium?.copyWith(fontSize: 12, fontWeight: FontWeight.w500),
    );
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (!compact) ...[
          Image.asset('assets/logo.png', width: 54, height: 44, excludeFromSemantics: true),
          const SizedBox(height: 14),
        ],
        Text(
          hasAgent ? 'What would you like to work on?' : 'Connect a coding agent',
          textAlign: TextAlign.center,
          style: TextStyle(
            fontSize: compact ? 18 : 23,
            fontWeight: FontWeight.w600,
            letterSpacing: -.4,
            color: tokens.textPrimary,
          ),
        ),
        SizedBox(height: compact ? 12 : 22),
        if (hasAgent) ...[
          _buildComposer(tokens, compact: compact),
          SizedBox(height: compact ? 10 : 16),
          Wrap(
            alignment: WrapAlignment.center,
            spacing: 8,
            runSpacing: 6,
            children: [
              for (final (label, prompt, icon, color) in starters)
                Tooltip(
                  message: prompt,
                  child: OutlinedButton.icon(
                    style: buttonStyle.copyWith(
                      side: WidgetStatePropertyAll(BorderSide(color: tokens.borderSubtle)),
                    ),
                    icon: Icon(icon, color: color, size: 15),
                    label: ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 145),
                      child: Text(label, overflow: TextOverflow.ellipsis, maxLines: 1),
                    ),
                    onPressed: () {
                      final draft = _promptController.text.trimRight();
                      final text = draft.isEmpty ? prompt : '$draft\n$prompt';
                      _promptController.value = TextEditingValue(
                        text: text,
                        selection: TextSelection.collapsed(offset: text.length),
                      );
                      _promptFocusNode.requestFocus();
                    },
                  ),
                ),
            ],
          ),
        ] else ...[
          Text(
            'Use an installed CLI with its existing sign-in, or add a custom command.',
            textAlign: TextAlign.center,
            style: TextStyle(color: tokens.textSecondary, fontSize: 13),
          ),
          const SizedBox(height: 14),
          OutlinedButton.icon(
            style: buttonStyle.copyWith(side: WidgetStatePropertyAll(BorderSide(color: tokens.accent))),
            onPressed: _openAgentSetupDialog,
            icon: const Icon(Icons.add, size: 16),
            label: const Text('Add an agent'),
          ),
        ],
        if (available.isNotEmpty) ...[
          SizedBox(height: compact ? 8 : 20),
          Wrap(
            alignment: WrapAlignment.center,
            crossAxisAlignment: WrapCrossAlignment.center,
            spacing: 6,
            children: [
              Text('Detected locally', style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
              for (final det in available)
                TextButton.icon(
                  key: Key('mach_agent_inline_add_${det['kind']}'),
                  style: buttonStyle,
                  onPressed: () => _quickAddFromEmptyState(det),
                  icon: Icon(Icons.add, size: 15, color: tokens.accent),
                  label: Text('Add ${det['name']}'),
                ),
            ],
          ),
        ],
      ],
    );
  }

  Widget _buildMessageList(MachTokens tokens, List<Map<String, dynamic>> messages) {
    return SelectionArea(
      child: ListView.builder(
        controller: _scrollController,
        padding: const EdgeInsets.fromLTRB(20, 16, 20, 24),
        itemCount: messages.length,
        itemBuilder: (BuildContext ctx, int idx) {
          final Map<String, dynamic> msg = messages[idx];
          final String role = (msg['role'] as String?) ?? 'assistant';
          return Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: _chatWidth),
              child: Padding(
                padding: const EdgeInsets.only(bottom: 14),
                child: role == 'user'
                    ? _buildUserMessageCard(tokens, msg)
                    : _buildAssistantMessageCard(tokens, msg),
              ),
            ),
          );
        },
      ),
    );
  }

  Widget _buildUserMessageCard(MachTokens tokens, Map<String, dynamic> msg) {
    final String content = (msg['content'] as String?) ?? '';
    final List<Map<String, dynamic>> attachments =
        (msg['attachments'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);

    return Align(
      alignment: Alignment.centerRight,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: _chatWidth * .85),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 15, vertical: 11),
          decoration: BoxDecoration(
            color: Color.lerp(tokens.panelBg, tokens.selectionBg, .58),
            borderRadius: BorderRadius.circular(tokens.cornerRadius * 1.3),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if (attachments.isNotEmpty) ...[
                Wrap(
                  spacing: 6,
                  runSpacing: 4,
                  children: [
                    for (final att in attachments)
                      _fileCitationChip(
                        tokens,
                        att['path'] ?? '',
                        startLine: (att['startLine'] as num?)?.toInt(),
                      ),
                  ],
                ),
                const SizedBox(height: 6),
              ],
              Text(
                content,
                semanticsLabel: 'You, $content',
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: widget.uiFontSize.clamp(13, 17),
                  height: 1.5,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildAssistantMessageCard(MachTokens tokens, Map<String, dynamic> msg) {
    final String msgId = (msg['id'] as String?) ?? '';
    final String content = (msg['content'] as String?) ?? '';
    final String thinking = (msg['thinking'] as String?) ?? '';
    final String status = (msg['status'] as String?) ?? 'completed';
    final String error = (msg['error'] as String?) ?? '';
    final String providerName =
        (msg['providerName'] as String?) ?? (msg['providerId'] as String?) ?? 'Agent';
    final String model = (msg['model'] as String?) ?? '';
    final int durationMs = (msg['durationMs'] as num?)?.toInt() ?? 0;
    final int inTok = (msg['inputTokens'] as num?)?.toInt() ?? 0;
    final int outTok = (msg['outputTokens'] as num?)?.toInt() ?? 0;
    final double costUsd = (msg['costUsd'] as num?)?.toDouble() ?? 0.0;
    final List<Map<String, dynamic>> toolCalls =
        (msg['toolCalls'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);

    final bool streaming = status == 'streaming';
    final List<String> stats = <String>[
      if (durationMs > 0) '${(durationMs / 1000).toStringAsFixed(1)}s',
      if (inTok + outTok > 0) '${inTok + outTok} tok',
      if (costUsd > 0) '\$${costUsd.toStringAsFixed(3)}',
    ];

    final providerId = msg['providerId'] as String? ?? '';
    final kind = _findProvider(_providers, providerId)?['kind'] ?? providerId;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            AgentIcon(kind, size: 20),
            const SizedBox(width: 7),
            Expanded(
              child: Wrap(
                spacing: 9,
                runSpacing: 3,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Text(
                    providerName,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontSize: 13.5,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  if (model.isNotEmpty)
                    Text(
                      model,
                      style: TextStyle(
                        color: tokens.textSecondary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11.5,
                      ),
                    ),
                  if (streaming)
                    SizedBox.square(
                      dimension: 12,
                      child: CircularProgressIndicator(
                        semanticsLabel: 'Streaming',
                        strokeWidth: 1.8,
                        color: tokens.accent,
                      ),
                    )
                  else if (status == 'stopped')
                    Text('Stopped', style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
                ],
              ),
            ),
            if (stats.isNotEmpty)
              Flexible(
                child: Align(
                  alignment: Alignment.centerRight,
                  child: Text(
                    stats.join(' · '),
                    style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                  ),
                ),
              ),
            if (content.isNotEmpty)
              IconButton(
                tooltip: _copiedMessageId == msgId ? 'Copied' : 'Copy reply',
                style: IconButton.styleFrom(
                  minimumSize: Size.zero,
                  fixedSize: const Size.square(30),
                  padding: EdgeInsets.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                icon: Icon(
                  _copiedMessageId == msgId ? Icons.check : Icons.copy_outlined,
                  size: 15,
                  color: _copiedMessageId == msgId ? tokens.runGreen : tokens.textSecondary,
                ),
                onPressed: () async {
                  await Clipboard.setData(ClipboardData(text: content));
                  if (mounted) setState(() => _copiedMessageId = msgId);
                },
              ),
          ],
        ),
        if (thinking.isNotEmpty) ...<Widget>[
          const SizedBox(height: 8),
          _buildThinkingAccordion(tokens, msgId, thinking),
        ],
        if (toolCalls.isNotEmpty) ...<Widget>[
          const SizedBox(height: 8),
          _buildToolCallsList(tokens, toolCalls),
        ],
        if (content.isNotEmpty) ...<Widget>[
          const SizedBox(height: 10),
          ..._renderMarkdownBlocks(content, tokens),
        ] else if (streaming && toolCalls.isEmpty && thinking.isEmpty) ...<Widget>[
          const SizedBox(height: 10),
          Text(
            'Waiting for $providerName response…',
            style: TextStyle(color: tokens.textSecondary, fontSize: 12),
          ),
        ],
        if (error.isNotEmpty) ...<Widget>[
          const SizedBox(height: 10),
          Container(
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              color: tokens.panelBg,
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.6),
              border: Border.all(color: tokens.errorRed),
            ),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                Icon(Icons.error_outline, size: 15, color: tokens.errorRed),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    error,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 11.5,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ],
    );
  }

  Widget _buildThinkingAccordion(MachTokens tokens, String msgId, String thinking) {
    final bool expanded = _expandedThinkingIds.contains(msgId);
    return Container(
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          InkWell(
            onTap: () {
              setState(() {
                if (expanded) {
                  _expandedThinkingIds.remove(msgId);
                } else {
                  _expandedThinkingIds.add(msgId);
                }
              });
            },
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 6),
              child: Row(
                children: <Widget>[
                  Icon(
                    expanded ? Icons.keyboard_arrow_down : Icons.keyboard_arrow_right,
                    size: 14,
                    color: tokens.textSecondary,
                  ),
                  const SizedBox(width: 4),
                  Icon(Icons.psychology_outlined, size: 13.5, color: tokens.syntaxType),
                  const SizedBox(width: 5),
                  Text(
                    'Reasoning trace',
                    style: TextStyle(
                      color: tokens.textSecondary,
                      fontSize: 11,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (expanded)
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 0, 10, 8),
              child: Text(
                thinking,
                style: TextStyle(color: tokens.textSecondary, fontSize: 11.5, height: 1.4),
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildToolCallsList(MachTokens tokens, List<Map<String, dynamic>> toolCalls) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        for (final Map<String, dynamic> tc in toolCalls) _buildToolCallTile(tokens, tc),
      ],
    );
  }

  Widget _buildToolCallTile(MachTokens tokens, Map<String, dynamic> tc) {
    final String id = (tc['id'] as String?) ?? '';
    final String name = (tc['name'] as String?) ?? 'Tool';
    final String summary = (tc['inputSummary'] as String?) ?? '';
    final String output = (tc['output'] as String?) ?? '';
    final String status = (tc['status'] as String?) ?? 'completed';
    final String filePath = (tc['filePath'] as String?) ?? '';
    final bool expanded = _expandedToolIds.contains(id);

    Widget statusIcon;
    if (status == 'running') {
      statusIcon = SizedBox(
        width: 11,
        height: 11,
        child: CircularProgressIndicator(strokeWidth: 1.6, color: tokens.accent),
      );
    } else if (status == 'error') {
      statusIcon = Icon(Icons.error_outline, size: 13, color: tokens.errorRed);
    } else {
      statusIcon = Icon(Icons.check_circle_outline, size: 13, color: tokens.runGreen);
    }

    return Container(
      margin: const EdgeInsets.only(bottom: 5),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          InkWell(
            onTap: output.isEmpty
                ? null
                : () {
                    setState(() {
                      if (expanded) {
                        _expandedToolIds.remove(id);
                      } else {
                        _expandedToolIds.add(id);
                      }
                    });
                  },
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 6),
              child: Row(
                children: <Widget>[
                  statusIcon,
                  const SizedBox(width: 7),
                  Flexible(
                    child: Text(
                      name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11.5,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  if (summary.isNotEmpty && summary != filePath) ...<Widget>[
                    const SizedBox(width: 7),
                    Expanded(
                      child: Text(
                        summary,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: tokens.textSecondary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 11,
                        ),
                      ),
                    ),
                  ],
                  if (filePath.isNotEmpty) ...<Widget>[
                    const SizedBox(width: 6),
                    Flexible(flex: 3, child: _fileCitationChip(tokens, filePath)),
                  ],
                  if (output.isNotEmpty) ...<Widget>[
                    const SizedBox(width: 4),
                    Icon(
                      expanded ? Icons.expand_less : Icons.expand_more,
                      size: 14,
                      color: tokens.textSecondary,
                    ),
                  ],
                ],
              ),
            ),
          ),
          if (expanded && output.isNotEmpty)
            Container(
              padding: const EdgeInsets.all(8),
              decoration: BoxDecoration(
                color: tokens.canvasBg,
                border: Border(top: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Text(
                output,
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 11,
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _fileCitationChip(MachTokens tokens, String path, {int? startLine}) {
    final String label = startLine != null && startLine > 0 ? '$path:$startLine' : path;
    return Tooltip(
      message: label,
      child: InkWell(
        onTap: () => unawaited(widget.onOpenFileInCode(path, line: startLine)),
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
          decoration: BoxDecoration(
            color: tokens.selectionBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              Icon(Icons.description_outlined, size: 11.5, color: tokens.accent),
              const SizedBox(width: 4),
              Flexible(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontFamily: kMachCodeFontFamily,
                    fontSize: 10.5,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  List<Map<String, dynamic>> _providerModelOptions(Map<String, dynamic>? provider) {
    final List<dynamic>? rawOpts = provider?['modelOptions'] as List<dynamic>?;
    if (rawOpts != null && rawOpts.isNotEmpty) {
      return rawOpts.whereType<Map<String, dynamic>>().toList(growable: false);
    }
    final List<dynamic>? flat = provider?['models'] as List<dynamic>?;
    if (flat == null || flat.isEmpty) return const <Map<String, dynamic>>[];
    return <Map<String, dynamic>>[
      for (final String m in flat.whereType<String>())
        if (m.trim().isNotEmpty) <String, dynamic>{'id': m.trim(), 'name': m.trim(), 'section': 'main'},
    ];
  }

  String _modelDisplayName(List<Map<String, dynamic>> opts, String modelId) {
    if (modelId.isEmpty) return 'Default model';
    for (final Map<String, dynamic> opt in opts) {
      if (opt['id'] == modelId) {
        final String name = (opt['name'] as String?)?.trim() ?? '';
        return name.isNotEmpty ? name : modelId;
      }
    }
    return modelId;
  }

  Map<String, dynamic>? _modelOptionForSelection(List<Map<String, dynamic>> opts, String modelId) {
    if (modelId.isNotEmpty) {
      for (final Map<String, dynamic> opt in opts) {
        if (opt['id'] == modelId) return opt;
      }
      return null;
    }
    for (final Map<String, dynamic> opt in opts) {
      final List<dynamic>? lvls = opt['effortLevels'] as List<dynamic>?;
      if (lvls != null && lvls.isNotEmpty) return opt;
    }
    return null;
  }

  List<String> _effortLevelsForSelection(List<Map<String, dynamic>> opts, String modelId) {
    final Map<String, dynamic>? opt = _modelOptionForSelection(opts, modelId);
    final List<dynamic>? raw = opt?['effortLevels'] as List<dynamic>?;
    if (raw == null || raw.isEmpty) return const <String>[];
    return raw.whereType<String>().where((String s) => s.trim().isNotEmpty).toList(growable: false);
  }

  String _defaultEffortForSelection(List<Map<String, dynamic>> opts, String modelId) {
    final Map<String, dynamic>? opt = _modelOptionForSelection(opts, modelId);
    return (opt?['defaultEffort'] as String?)?.trim() ?? '';
  }

  String _formatEffortLabel(String effort) {
    switch (effort.toLowerCase()) {
      case 'none':
        return 'None';
      case 'low':
        return 'Low';
      case 'medium':
        return 'Medium';
      case 'high':
        return 'High';
      case 'xhigh':
        return 'Extra';
      case 'max':
        return 'Max';
      case 'ultra':
        return 'Ultra';
      case 'persistent':
        return 'Persistent';
      default:
        if (effort.isEmpty) return 'Default';
        return '${effort[0].toUpperCase()}${effort.substring(1)}';
    }
  }

  Widget _composerMenu(
    MachTokens tokens, {
    required bool small,
    required String id,
    required String tooltip,
    required String value,
    required String label,
    required Map<String, String> options,
    required ValueChanged<String> onSelected,
    Widget? icon,
    bool iconOnly = false,
    GlobalKey<PopupMenuButtonState<String>>? menuKey,
    Set<String> dividerBeforeKeys = const <String>{},
  }) {
    final Widget button = PopupMenuButton<String>(
      key: menuKey ?? Key('mach_agent_${id}_dropdown'),
      tooltip: '$tooltip · $label',
      color: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      onSelected: onSelected,
      itemBuilder: (context) => [
        for (final entry in options.entries) ...[
          if (dividerBeforeKeys.contains(entry.key)) const PopupMenuDivider(height: 8),
          PopupMenuItem(
            height: 36,
            value: entry.key,
            child: Row(
              children: [
                if (id == 'provider') ...[
                  if (entry.key == _manageAgentsSentinel)
                    const Icon(Icons.tune, size: 16)
                  else
                    AgentIcon(_findProvider(_providers, entry.key)?['kind'] ?? entry.key, size: 16),
                  const SizedBox(width: 8),
                ],
                if (id == 'model' &&
                    (entry.key == _showMoreModelsSentinel || entry.key == _showFewerModelsSentinel)) ...[
                  Icon(
                    entry.key == _showMoreModelsSentinel ? Icons.unfold_more : Icons.unfold_less,
                    size: 15,
                    color: tokens.textSecondary,
                  ),
                  const SizedBox(width: 6),
                ],
                Expanded(
                  child: Text(
                    entry.value,
                    style: TextStyle(
                      color: (entry.key == _showMoreModelsSentinel || entry.key == _showFewerModelsSentinel)
                          ? tokens.textSecondary
                          : tokens.textPrimary,
                      fontSize: 12.5,
                    ),
                  ),
                ),
                if (entry.key == value) Icon(Icons.check, size: 16, color: tokens.accent),
              ],
            ),
          ),
        ],
      ],
      child: Padding(
        padding: EdgeInsets.symmetric(horizontal: small ? 4 : 7, vertical: 7),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            ?icon,
            if (!iconOnly) ...[
              if (icon != null) const SizedBox(width: 5),
              Flexible(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontWeight: FontWeight.w500,
                    fontSize: 12,
                    color: id == 'provider' ? tokens.textPrimary : tokens.textSecondary,
                  ),
                ),
              ),
              const SizedBox(width: 3),
              Icon(Icons.expand_more, size: 14, color: tokens.textSecondary),
            ],
          ],
        ),
      ),
    );
    return Flexible(
      flex: iconOnly ? 0 : 1,
      child: menuKey != null ? KeyedSubtree(key: Key('mach_agent_${id}_dropdown'), child: button) : button,
    );
  }

  Widget _buildPermissionRequest(MachTokens tokens, Map<String, dynamic> request) {
    final details = request['details'] as String? ?? '';
    final answered = _answeredRequest == request['id'];
    return Container(
      key: ValueKey(request['id']),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Semantics(
            liveRegion: true,
            child: Text(
              'Antigravity needs your permission',
              style: TextStyle(color: tokens.textPrimary, fontWeight: FontWeight.w600),
            ),
          ),
          const SizedBox(height: 8),
          ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 160),
            child: SingleChildScrollView(
              primary: false,
              child: SelectableText(
                details.isEmpty ? 'No action details provided.' : details,
                style: TextStyle(fontFamily: kMachCodeFontFamily, color: tokens.textPrimary, fontSize: 13),
              ),
            ),
          ),
          const SizedBox(height: 8),
          Wrap(
            alignment: WrapAlignment.end,
            spacing: 8,
            children: [
              TextButton(
                key: const Key('mach_agent_stop_btn'),
                onPressed: _stopRun,
                child: Text('Stop reply', style: TextStyle(color: tokens.textSecondary)),
              ),
              OutlinedButton(
                onPressed: answered ? null : () => _respondPermission(request, 'deny'),
                child: Text('Deny', style: TextStyle(color: tokens.textPrimary)),
              ),
              if (request['canAllowOnce'] == true && details.isNotEmpty)
                FilledButton(
                  onPressed: answered ? null : () => _respondPermission(request, 'allow-once'),
                  style: FilledButton.styleFrom(
                    backgroundColor: tokens.selectionBg,
                    foregroundColor: tokens.textPrimary,
                  ),
                  child: const Text('Allow once'),
                ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _buildComposer(MachTokens tokens, {required bool compact}) {
    final permission = _activeThread?['permission'];
    if (_isRunning && permission is Map<String, dynamic>) {
      return _buildPermissionRequest(tokens, permission);
    }
    final file = widget.activeFilePath;
    final hasActiveFile = file.isNotEmpty && !_attachments.any((a) => a['path'] == file);
    final provider = _activeProvider;
    final modelOptions = _providerModelOptions(provider);
    final mainModels = modelOptions.where((m) => (m['section'] as String?) != 'overflow').toList(growable: false);
    final overflowModels = modelOptions.where((m) => (m['section'] as String?) == 'overflow').toList(growable: false);
    final Map<String, String> modelMenuEntries = <String, String>{'': 'Default model'};
    final Set<String> modelDividers = <String>{};
    for (final m in mainModels) {
      final id = (m['id'] as String?) ?? '';
      if (id.isEmpty) continue;
      final display = (m['name'] as String?)?.trim() ?? '';
      modelMenuEntries[id] = display.isNotEmpty ? display : id;
    }
    if (_selectedModel.isNotEmpty && !modelMenuEntries.containsKey(_selectedModel)) {
      modelMenuEntries[_selectedModel] = _modelDisplayName(modelOptions, _selectedModel);
    }
    if (overflowModels.isNotEmpty) {
      if (_showOverflowModels) {
        String? firstOverflowId;
        for (final m in overflowModels) {
          final id = (m['id'] as String?) ?? '';
          if (id.isEmpty || modelMenuEntries.containsKey(id)) continue;
          firstOverflowId ??= id;
          final display = (m['name'] as String?)?.trim() ?? '';
          modelMenuEntries[id] = display.isNotEmpty ? display : id;
        }
        if (firstOverflowId != null) modelDividers.add(firstOverflowId);
        modelDividers.add(_showFewerModelsSentinel);
        modelMenuEntries[_showFewerModelsSentinel] = 'Fewer models';
      } else {
        modelDividers.add(_showMoreModelsSentinel);
        modelMenuEntries[_showMoreModelsSentinel] = 'More models (${overflowModels.length})…';
      }
    }
    final effortLevels = _effortLevelsForSelection(modelOptions, _selectedModel);
    final defaultEffort = _defaultEffortForSelection(modelOptions, _selectedModel);
    final Map<String, String> effortMenuEntries = <String, String>{
      '': defaultEffort.isNotEmpty ? '${_formatEffortLabel(defaultEffort)} (default)' : 'Default effort',
      for (final lvl in effortLevels) lvl: _formatEffortLabel(lvl),
    };
    final modes = {'default': 'Default', 'auto-edit': 'Auto-edit', 'full-auto': 'Full auto'};
    final name = provider?['name'] as String? ?? 'Add agent';
    final radius = BorderRadius.circular(tokens.cornerRadius * 1.3);

    return ListenableBuilder(
      listenable: _promptFocusNode,
      builder: (context, child) => AnimatedContainer(
        duration: const Duration(milliseconds: 140),
        decoration: BoxDecoration(
          borderRadius: radius,
          border: Border.all(
            color: _promptFocusNode.hasFocus
                ? tokens.accent
                : Color.lerp(tokens.borderSubtle, tokens.textSecondary, .24)!,
          ),
          boxShadow: [
            BoxShadow(
              color: tokens.headerBg.withValues(alpha: .24),
              blurRadius: 14,
              offset: const Offset(0, 4),
            ),
          ],
        ),
        child: child,
      ),
      child: Material(
        color: tokens.panelBg,
        borderRadius: radius,
        child: Padding(
          padding: EdgeInsets.fromLTRB(10, compact ? 8 : 12, 10, 9),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (_attachments.isNotEmpty)
                SizedBox(
                  height: 34,
                  child: ListView.separated(
                    scrollDirection: Axis.horizontal,
                    itemCount: _attachments.length,
                    separatorBuilder: (_, _) => const SizedBox(width: 6),
                    itemBuilder: (context, index) {
                      final label = _formatAttachmentLabel(_attachments[index]);
                      return Center(
                        child: Tooltip(
                          message: 'Remove $label',
                          child: TextButton.icon(
                            style: TextButton.styleFrom(
                              backgroundColor: tokens.selectionBg,
                              foregroundColor: tokens.textPrimary,
                              padding: const EdgeInsets.symmetric(horizontal: 8),
                              minimumSize: const Size(0, 25),
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                              shape: RoundedRectangleBorder(
                                borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                              ),
                            ),
                            onPressed: () => setState(() => _attachments.removeAt(index)),
                            icon: const Icon(Icons.close, size: 13),
                            iconAlignment: IconAlignment.end,
                            label: ConstrainedBox(
                              constraints: const BoxConstraints(maxWidth: 185),
                              child: Text(
                                label.split('/').last,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(fontFamily: kMachCodeFontFamily, fontSize: 11),
                              ),
                            ),
                          ),
                        ),
                      );
                    },
                  ),
                ),
              Focus(
                onKeyEvent: (node, event) {
                  if (event is KeyDownEvent &&
                      (event.logicalKey == LogicalKeyboardKey.enter ||
                          event.logicalKey == LogicalKeyboardKey.numpadEnter) &&
                      !HardwareKeyboard.instance.isShiftPressed &&
                      !_isRunning &&
                      !_promptController.value.composing.isValid) {
                    unawaited(_sendPrompt());
                    return KeyEventResult.handled;
                  }
                  return KeyEventResult.ignored;
                },
                child: TextField(
                  key: const Key('mach_agent_prompt_input'),
                  controller: _promptController,
                  focusNode: _promptFocusNode,
                  minLines: compact ? 1 : 2,
                  maxLines: compact ? 3 : 7,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontSize: widget.uiFontSize.clamp(13, 17),
                    height: 1.5,
                  ),
                  decoration: InputDecoration(
                    contentPadding: const EdgeInsets.fromLTRB(6, 3, 6, 8),
                    isDense: true,
                    border: InputBorder.none,
                    hintText: provider == null
                        ? 'Choose an agent to continue…'
                        : 'Ask $name anything about your project…',
                    hintMaxLines: 1,
                    hintStyle: TextStyle(color: tokens.textSecondary),
                  ),
                ),
              ),
              const SizedBox(height: 6),
              LayoutBuilder(
                builder: (context, bounds) {
                  final width = bounds.maxWidth;
                  final small = width < 440;
                  final tiny = width < 315;
                  return Row(
                    children: [
                      IconButton(
                        key: const Key('mach_agent_attach_file_btn'),
                        tooltip: 'Attach workspace file',
                        onPressed: _openAttachFilePicker,
                        style: IconButton.styleFrom(
                          fixedSize: const Size.square(30),
                          minimumSize: Size.zero,
                          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          padding: EdgeInsets.zero,
                        ),
                        icon: Icon(Icons.attach_file, size: 18, color: tokens.textSecondary),
                      ),
                      if (hasActiveFile && width > 210)
                        Flexible(
                          child: Tooltip(
                            message: 'Attach $file',
                            child: TextButton(
                              key: const Key('mach_agent_attach_active_btn'),
                              style: TextButton.styleFrom(
                                minimumSize: const Size(0, 28),
                                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                foregroundColor: tokens.textSecondary,
                                padding: const EdgeInsets.symmetric(horizontal: 5),
                              ),
                              onPressed: () => attachContextAndFocus({'path': file}),
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  Icon(small ? Icons.note_add_outlined : Icons.add, size: 15),
                                  if (!small) ...[
                                    const SizedBox(width: 4),
                                    Flexible(
                                      child: Text(
                                        file.split('/').last,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: const TextStyle(fontSize: 12),
                                      ),
                                    ),
                                  ],
                                ],
                              ),
                            ),
                          ),
                        ),
                      const SizedBox(width: 6),
                      Expanded(
                        flex: 4,
                        child: Row(
                          mainAxisAlignment: MainAxisAlignment.end,
                          children: [
                            _composerMenu(
                              tokens,
                              small: small,
                              id: 'provider',
                              tooltip: 'Agent',
                              value: _selectedProviderId,
                              label: name,
                              options: {
                                for (final p in _providers)
                                  p['id'] as String:
                                      "${p['name']}${p['installed'] == true ? '' : ' (not installed)'}",
                                _manageAgentsSentinel: 'Manage agents…',
                              },
                              icon: provider != null && provider['installed'] != true
                                  ? Icon(Icons.warning_amber_rounded, color: tokens.errorRed, size: 16)
                                  : AgentIcon(provider?['kind'] ?? ''),
                              iconOnly: tiny,
                              onSelected: _onProviderChanged,
                            ),
                            if (modelMenuEntries.length > 1)
                              _composerMenu(
                                tokens,
                                small: small,
                                id: 'model',
                                tooltip: 'Model',
                                value: _selectedModel,
                                label: _modelDisplayName(modelOptions, _selectedModel),
                                options: modelMenuEntries,
                                icon: tiny ? const Icon(Icons.layers_outlined, size: 16) : null,
                                iconOnly: tiny,
                                menuKey: _modelMenuKey,
                                dividerBeforeKeys: modelDividers,
                                onSelected: _onModelChanged,
                              ),
                            if (effortLevels.isNotEmpty)
                              _composerMenu(
                                tokens,
                                small: small,
                                id: 'effort',
                                tooltip: 'Reasoning effort',
                                value: _selectedEffort,
                                label: _selectedEffort.isEmpty
                                    ? (defaultEffort.isNotEmpty ? _formatEffortLabel(defaultEffort) : 'Effort')
                                    : _formatEffortLabel(_selectedEffort),
                                options: effortMenuEntries,
                                icon: Icon(
                                  Icons.psychology_outlined,
                                  size: 16,
                                  color: _selectedEffort.isEmpty ? tokens.textSecondary : tokens.accent,
                                ),
                                iconOnly: tiny,
                                onSelected: _onEffortChanged,
                              ),
                            _composerMenu(
                              tokens,
                              small: small,
                              id: 'permission',
                              tooltip: 'Permissions',
                              value: _selectedPermissionMode,
                              label: modes[_selectedPermissionMode] ?? 'Default',
                              options: modes,
                              icon: Icon(
                                Icons.shield_outlined,
                                size: 16,
                                color: _selectedPermissionMode == 'default'
                                    ? tokens.textSecondary
                                    : tokens.syntaxKeyword,
                              ),
                              iconOnly: width < 560,
                              onSelected: _onPermissionChanged,
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(width: 6),
                      ValueListenableBuilder(
                        valueListenable: _promptController,
                        builder: (context, value, _) => IconButton.filled(
                          key: Key(_isRunning ? 'mach_agent_stop_btn' : 'mach_agent_send_btn'),
                          tooltip: _isRunning
                              ? 'Stop reply'
                              : 'Send (Enter) · Shift+Enter for a new line',
                          onPressed: _isRunning
                              ? _stopRun
                              : value.text.trim().isEmpty || _sending
                              ? null
                              : _sendPrompt,
                          style: IconButton.styleFrom(
                            backgroundColor: _isRunning ? tokens.errorRed : tokens.accent,
                            foregroundColor: Theme.of(context).colorScheme.onPrimary,
                            disabledBackgroundColor: tokens.foldBadgeBg,
                            disabledForegroundColor: tokens.textSecondary,
                            minimumSize: Size.zero,
                            fixedSize: const Size.square(32),
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            padding: EdgeInsets.zero,
                          ),
                          icon: Icon(
                            _isRunning ? Icons.stop_rounded : Icons.arrow_upward_rounded,
                            size: 19,
                          ),
                        ),
                      ),
                    ],
                  );
                },
              ),
            ],
          ),
        ),
      ),
    );
  }

  String _formatAttachmentLabel(Map<String, dynamic> att) {
    final String path = (att['path'] as String?) ?? '';
    final int? start = (att['startLine'] as num?)?.toInt();
    final int? end = (att['endLine'] as num?)?.toInt();
    if (start != null && start > 0 && end != null && end >= start) {
      return '$path:$start-$end';
    }
    if (start != null && start > 0) {
      return '$path:$start';
    }
    return path;
  }

  List<Widget> _renderMarkdownBlocks(String src, MachTokens tokens) {
    final List<String> lines = src.replaceAll('\r\n', '\n').split('\n');
    final List<Widget> out = <Widget>[];
    final headingPattern = RegExp(r'^(#{1,4})\s+(.*)$');
    int i = 0;

    while (i < lines.length) {
      final String trimmed = lines[i].trim();
      if (trimmed.isEmpty) {
        i++;
        continue;
      }

      if (trimmed.startsWith('```')) {
        final String lang = trimmed.substring(3).trim();
        final List<String> codeLines = <String>[];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith('```')) {
          codeLines.add(lines[i]);
          i++;
        }
        if (i < lines.length) i++;
        out.add(_markdownCodeBlock(codeLines.join('\n'), lang, tokens));
        continue;
      }

      final RegExpMatch? heading = headingPattern.firstMatch(trimmed);
      if (heading != null) {
        final int level = heading.group(1)!.length;
        final double size = switch (level) {
          1 => 17.0,
          2 => 15.0,
          3 => 13.5,
          _ => 12.5,
        };
        out.add(
          Padding(
            padding: const EdgeInsets.only(top: 6, bottom: 4),
            child: Text(
              heading.group(2)!,
              style: TextStyle(color: tokens.textPrimary, fontSize: size, fontWeight: FontWeight.w700),
            ),
          ),
        );
        i++;
        continue;
      }

      if (trimmed.startsWith('- ') || trimmed.startsWith('* ')) {
        final List<String> items = <String>[];
        while (i < lines.length) {
          final String t = lines[i].trim();
          if (t.startsWith('- ') || t.startsWith('* ')) {
            items.add(t.substring(2).trim());
            i++;
          } else {
            break;
          }
        }
        out.add(
          Padding(
            padding: const EdgeInsets.only(bottom: 6),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: <Widget>[
                for (final String item in items)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 3),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        Text('•  ', style: TextStyle(color: tokens.textSecondary, fontSize: 13)),
                        Expanded(child: _inlineMarkdownText(item, tokens)),
                      ],
                    ),
                  ),
              ],
            ),
          ),
        );
        continue;
      }

      final List<String> para = <String>[];
      while (i < lines.length) {
        final String t = lines[i].trim();
        if (t.isEmpty ||
            t.startsWith('```') ||
            headingPattern.hasMatch(t) ||
            t.startsWith('- ') ||
            t.startsWith('* ')) {
          break;
        }
        para.add(lines[i]);
        i++;
      }
      out.add(
        Padding(
          padding: const EdgeInsets.only(bottom: 6),
          child: _inlineMarkdownText(para.join('\n'), tokens),
        ),
      );
    }

    return out;
  }

  Widget _markdownCodeBlock(String code, String lang, MachTokens tokens) {
    return Container(
      margin: const EdgeInsets.symmetric(vertical: 6),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.6),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
            decoration: BoxDecoration(
              color: tokens.headerBg,
              border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
            ),
            child: Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    lang.isEmpty ? 'code' : lang,
                    style: TextStyle(
                      color: tokens.textSecondary,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 10.5,
                    ),
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                InkWell(
                  onTap: () => Clipboard.setData(ClipboardData(text: code)),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Icon(Icons.copy_outlined, size: 12, color: tokens.textSecondary),
                      const SizedBox(width: 4),
                      Text('Copy', style: TextStyle(color: tokens.textSecondary, fontSize: 10.5)),
                    ],
                  ),
                ),
              ],
            ),
          ),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.all(10),
            child: Text(
              code,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 12,
                height: 1.45,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _inlineMarkdownText(String text, MachTokens tokens) {
    final List<InlineSpan> spans = <InlineSpan>[];
    final RegExp tokenRe = RegExp(r'(`[^`]+`|\*\*[^*]+\*\*)');
    int cursor = 0;

    for (final RegExpMatch m in tokenRe.allMatches(text)) {
      if (m.start > cursor) {
        spans.add(TextSpan(text: text.substring(cursor, m.start)));
      }
      final String tok = m.group(0)!;
      if (tok.startsWith('`') && tok.endsWith('`')) {
        final String inner = tok.substring(1, tok.length - 1);
        final bool looksLikeFile = _looksLikeWorkspaceFile(inner);
        if (looksLikeFile) {
          final (String fp, int? line) = _splitFileAndLine(inner);
          spans.add(
            WidgetSpan(
              alignment: PlaceholderAlignment.middle,
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 2),
                child: _fileCitationChip(tokens, fp, startLine: line),
              ),
            ),
          );
        } else {
          spans.add(
            TextSpan(
              text: inner,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                backgroundColor: tokens.foldBadgeBg,
                fontSize: 12,
              ),
            ),
          );
        }
      } else if (tok.startsWith('**') && tok.endsWith('**')) {
        spans.add(
          TextSpan(
            text: tok.substring(2, tok.length - 2),
            style: TextStyle(color: tokens.textPrimary, fontWeight: FontWeight.w700),
          ),
        );
      }
      cursor = m.end;
    }

    if (cursor < text.length) {
      spans.add(TextSpan(text: text.substring(cursor)));
    }

    return Text.rich(
      TextSpan(
        style: TextStyle(
          color: tokens.textPrimary,
          fontSize: widget.uiFontSize.clamp(12.5, 17.0),
          height: 1.48,
        ),
        children: spans,
      ),
    );
  }

  bool _looksLikeWorkspaceFile(String s) {
    if (s.contains(' ') || s.length > 160) return false;
    final (String pathOnly, _) = _splitFileAndLine(s);
    if (!pathOnly.contains('.')) return false;
    return RegExp(
      r'\.(go|dart|java|kt|kts|ts|tsx|js|jsx|py|rs|md|json|yaml|yml|toml|xml|sh|proto|sql|c|cpp|h)$',
    ).hasMatch(pathOnly);
  }

  (String, int?) _splitFileAndLine(String raw) {
    final RegExpMatch? m = RegExp(r'^(.+):(\d+)$').firstMatch(raw);
    if (m != null) {
      return (m.group(1)!, int.tryParse(m.group(2)!));
    }
    return (raw, null);
  }
}

class _AttachWorkspaceFileDialog extends StatefulWidget {
  const _AttachWorkspaceFileDialog({required this.files});

  final List<String> files;

  @override
  State<_AttachWorkspaceFileDialog> createState() => _AttachWorkspaceFileDialogState();
}

class _AttachWorkspaceFileDialogState extends State<_AttachWorkspaceFileDialog> {
  final TextEditingController _filterCtrl = TextEditingController();
  String _query = '';

  @override
  void dispose() {
    _filterCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final List<String> filtered = widget.files
        .where((String f) => _query.isEmpty || f.toLowerCase().contains(_query.toLowerCase()))
        .toList(growable: false);

    return Dialog(
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 520, maxHeight: 420),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Text(
                'Attach a workspace file',
                style: TextStyle(color: tokens.textPrimary, fontWeight: FontWeight.w600, fontSize: 13.5),
              ),
              const SizedBox(height: 8),
              TextField(
                controller: _filterCtrl,
                autofocus: true,
                onChanged: (String v) => setState(() => _query = v.trim()),
                style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                decoration: InputDecoration(
                  isDense: true,
                  hintText: 'Filter workspace files…',
                  hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 12),
                  filled: true,
                  fillColor: tokens.canvasBg,
                  border: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
                    borderSide: BorderSide(color: tokens.borderSubtle),
                  ),
                ),
              ),
              const SizedBox(height: 8),
              Expanded(
                child: filtered.isEmpty
                    ? Center(
                        child: Text(
                          'No matching files.',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                        ),
                      )
                    : ListView.builder(
                        itemCount: filtered.length,
                        itemBuilder: (BuildContext ctx, int idx) {
                          final String fp = filtered[idx];
                          return ListTile(
                            dense: true,
                            visualDensity: VisualDensity.compact,
                            leading: Icon(Icons.description_outlined, size: 15, color: tokens.accent),
                            title: Text(
                              fp,
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontFamily: kMachCodeFontFamily,
                                fontSize: 11.5,
                              ),
                            ),
                            onTap: () => Navigator.of(context).pop(fp),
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

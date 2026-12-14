import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'agent_icon.dart';

/// T3-Code-inspired Quick-Add & Manage AI Agents dialog.
///
/// Auto-discovers locally installed coding agent CLIs (Claude Code, Codex,
/// Gemini CLI, Antigravity, Grok, Copilot, OpenCode, Aider) for 1-click addition, lets
/// users configure models/approval modes, and supports adding custom CLI agents.
class AgentSetupDialog extends StatefulWidget {
  const AgentSetupDialog({
    super.key,
    required this.client,
    this.initialDetected = const <Map<String, dynamic>>[],
    this.initialProviders = const <Map<String, dynamic>>[],
  });

  final MachEngineClient client;
  final List<Map<String, dynamic>> initialDetected;
  final List<Map<String, dynamic>> initialProviders;

  @override
  State<AgentSetupDialog> createState() => _AgentSetupDialogState();
}

class _AgentSetupDialogState extends State<AgentSetupDialog> {
  String _tab = 'discover'; // 'discover' | 'configured' | 'custom'
  bool _loading = false;
  String? _statusNote;
  bool _statusIsError = false;
  String? _copiedHintKind;

  List<Map<String, dynamic>> _detected = const <Map<String, dynamic>>[];
  List<Map<String, dynamic>> _providers = const <Map<String, dynamic>>[];

  // Custom CLI agent form controllers.
  final TextEditingController _customNameCtrl = TextEditingController();
  final TextEditingController _customBinCtrl = TextEditingController();
  final TextEditingController _customModelCtrl = TextEditingController();
  final TextEditingController _customArgsCtrl = TextEditingController(text: '{prompt}');
  String _customProtocol = 'plain';
  String _customPermission = 'default';

  @override
  void initState() {
    super.initState();
    _detected = widget.initialDetected;
    _providers = widget.initialProviders;
    Future<void>.microtask(() => _refreshDiscovery(refresh: true));
  }

  @override
  void dispose() {
    _customNameCtrl.dispose();
    _customBinCtrl.dispose();
    _customModelCtrl.dispose();
    _customArgsCtrl.dispose();
    super.dispose();
  }

  Future<void> _refreshDiscovery({bool refresh = false}) async {
    setState(() => _loading = true);
    try {
      final dynamic raw = await widget.client.dispatchCommand('agent.discover', <String, dynamic>{
        'refresh': refresh,
      });
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        setState(() {
          _detected = (raw['detected'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
          _providers = (raw['providers'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .toList(growable: false);
          _loading = false;
        });
      } else {
        setState(() => _loading = false);
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _loading = false;
          _statusNote = 'Discovery failed: $err';
          _statusIsError = true;
        });
      }
    }
  }

  Future<void> _quickAddDetected(Map<String, dynamic> det) async {
    final String kind = (det['kind'] as String?) ?? '';
    final String name = (det['name'] as String?) ?? kind;
    final String bin = (det['binaryPath'] as String?) ?? '';
    final String defaultModel = (det['defaultModel'] as String?) ?? '';
    final List<String> models = (det['suggestedModels'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<String>()
        .toList(growable: false);
    final String proto = (det['protocol'] as String?) ?? 'plain';

    try {
      await widget.client.dispatchCommand('agent.upsertProvider', <String, dynamic>{
        'id': kind,
        'kind': kind,
        'name': name,
        if (bin.isNotEmpty) 'binaryPath': bin,
        if (defaultModel.isNotEmpty) 'defaultModel': defaultModel,
        if (models.isNotEmpty) 'models': models,
        'protocol': proto,
        'permissionMode': 'default',
        'enabled': true,
      });
      if (!mounted) return;
      setState(() {
        _statusNote = 'Added $name.';
        _statusIsError = false;
      });
      await _refreshDiscovery(refresh: false);
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusNote = 'Could not add $name: $err';
          _statusIsError = true;
        });
      }
    }
  }

  Future<void> _removeProvider(String id, String name) async {
    try {
      await widget.client.dispatchCommand('agent.removeProvider', <String, dynamic>{'id': id});
      if (!mounted) return;
      setState(() {
        _statusNote = 'Removed $name from configured agents.';
        _statusIsError = false;
      });
      await _refreshDiscovery(refresh: false);
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusNote = 'Could not remove $name: $err';
          _statusIsError = true;
        });
      }
    }
  }

  Future<void> _updateProviderField(
    Map<String, dynamic> provider, {
    String? permissionMode,
    String? defaultModel,
    bool? enabled,
  }) async {
    try {
      await widget.client.dispatchCommand('agent.upsertProvider', <String, dynamic>{
        'id': provider['id'],
        'kind': provider['kind'],
        'name': provider['name'],
        'description': provider['description'] ?? '',
        'binaryPath': provider['binaryPath'] ?? '',
        'defaultModel': defaultModel ?? (provider['defaultModel'] ?? ''),
        'models': (provider['models'] as List<dynamic>? ?? const <dynamic>[]),
        'permissionMode': permissionMode ?? (provider['permissionMode'] ?? 'default'),
        'protocol': provider['protocol'] ?? 'plain',
        'extraArgs': (provider['extraArgs'] as List<dynamic>? ?? const <dynamic>[]),
        'enabled': enabled ?? (provider['enabled'] != false),
      });
      if (!mounted) return;
      await _refreshDiscovery(refresh: false);
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusNote = 'Update failed: $err';
          _statusIsError = true;
        });
      }
    }
  }

  Future<void> _saveCustomAgent() async {
    final String name = _customNameCtrl.text.trim();
    final String bin = _customBinCtrl.text.trim();
    if (name.isEmpty || bin.isEmpty) {
      setState(() {
        _statusNote = 'Display name and CLI binary path are required.';
        _statusIsError = true;
      });
      return;
    }
    final List<String> args = _customArgsCtrl.text
        .trim()
        .split(RegExp(r'\s+'))
        .where((String s) => s.isNotEmpty)
        .toList(growable: false);
    final String model = _customModelCtrl.text.trim();
    try {
      await widget.client.dispatchCommand('agent.upsertProvider', <String, dynamic>{
        'kind': 'custom',
        'name': name,
        'binaryPath': bin,
        if (model.isNotEmpty) 'defaultModel': model,
        if (model.isNotEmpty) 'models': <String>[model],
        'protocol': _customProtocol,
        'permissionMode': _customPermission,
        'extraArgs': args,
        'enabled': true,
      });
      if (!mounted) return;
      _customNameCtrl.clear();
      _customBinCtrl.clear();
      _customModelCtrl.clear();
      _customArgsCtrl.text = '{prompt}';
      setState(() {
        _tab = 'configured';
        _statusNote = 'Added custom agent "$name".';
        _statusIsError = false;
      });
      await _refreshDiscovery(refresh: false);
    } catch (err) {
      if (mounted) {
        setState(() {
          _statusNote = 'Could not add custom agent: $err';
          _statusIsError = true;
        });
      }
    }
  }

  Future<void> _copyInstallHint(String kind, String hint) async {
    await Clipboard.setData(ClipboardData(text: hint));
    if (mounted) {
      setState(() => _copiedHintKind = kind);
    }
  }

  @override
  Widget build(BuildContext context) {
    final tokens = MachTokens.of(context);
    final installed = _detected.where((d) => d['installed'] == true).toList();
    final missing = _detected.where((d) => d['installed'] != true).toList();
    final narrow = MediaQuery.sizeOf(context).width < 580;
    return Dialog(
      key: const Key('mach_agent_setup_dialog'),
      insetPadding: const EdgeInsets.symmetric(horizontal: 20, vertical: 18),
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius * 1.2),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 700, maxHeight: 570),
        child: Padding(
          padding: EdgeInsets.fromLTRB(narrow ? 12 : 22, 14, narrow ? 12 : 22, 12),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      'Coding agents',
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontWeight: FontWeight.w600,
                        fontSize: 18,
                      ),
                    ),
                  ),
                  TextButton.icon(
                    key: const Key('mach_agent_rescan_btn'),
                    onPressed: _loading ? null : () => _refreshDiscovery(refresh: true),
                    style: TextButton.styleFrom(foregroundColor: tokens.textSecondary),
                    icon: _loading
                        ? SizedBox.square(
                            dimension: 13,
                            child: CircularProgressIndicator(strokeWidth: 1.8, color: tokens.accent),
                          )
                        : const Icon(Icons.refresh, size: 16),
                    label: const Text('Rescan', style: TextStyle(fontSize: 12)),
                  ),
                  IconButton(
                    tooltip: 'Close',
                    icon: Icon(Icons.close, size: 18, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(true),
                  ),
                ],
              ),
              if (!narrow)
                Text(
                  'Mach uses the command-line tools and accounts already set up on this computer.',
                  style: TextStyle(color: tokens.textSecondary, fontSize: 12.5),
                ),
              const SizedBox(height: 12),
              Row(
                children: [
                  for (final (id, label, icon) in [
                    ('discover', 'Discover', Icons.radar),
                    ('configured', 'Configured (${_providers.length})', Icons.tune),
                    ('custom', 'Custom CLI', Icons.terminal),
                  ])
                    Flexible(
                      child: Semantics(
                        selected: _tab == id,
                        button: true,
                        child: Tooltip(
                          message: label,
                          child: InkWell(
                            key: Key('mach_agent_setup_tab_$id'),
                            onTap: () => setState(() {
                              _tab = id;
                              _statusNote = null;
                            }),
                            child: Container(
                              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                              decoration: BoxDecoration(
                                border: Border(
                                  bottom: BorderSide(
                                    width: 2,
                                    color: _tab == id ? tokens.accent : tokens.panelBg,
                                  ),
                                ),
                              ),
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  Icon(
                                    icon,
                                    size: 16,
                                    color: _tab == id ? tokens.accent : tokens.textSecondary,
                                  ),
                                  if (!narrow || id == _tab) ...[
                                    const SizedBox(width: 7),
                                    Flexible(
                                      child: Text(
                                        label,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: _tab == id ? tokens.textPrimary : tokens.textSecondary,
                                          fontWeight: FontWeight.w500,
                                          fontSize: 12.5,
                                        ),
                                      ),
                                    ),
                                  ],
                                ],
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                ],
              ),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 12),
              Expanded(
                child: switch (_tab) {
                  'discover' => _buildDiscoverBody(tokens, installed, missing),
                  'configured' => _buildConfiguredBody(tokens),
                  _ => _buildCustomBody(tokens),
                },
              ),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 8),
              Row(
                children: [
                  if (_statusNote != null) ...[
                    Icon(
                      _statusIsError ? Icons.error_outline : Icons.check_circle_outline,
                      size: 16,
                      color: _statusIsError ? tokens.errorRed : tokens.runGreen,
                    ),
                    const SizedBox(width: 7),
                    Expanded(
                      child: Tooltip(
                        message: _statusNote!,
                        child: Text(
                          _statusNote!,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                        ),
                      ),
                    ),
                  ] else
                    const Spacer(),
                  FilledButton(
                    key: const Key('mach_agent_setup_done_btn'),
                    style: _primaryButtonStyle(tokens),
                    onPressed: () => Navigator.of(context).pop(true),
                    child: const Text('Done'),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  ButtonStyle _primaryButtonStyle(MachTokens tokens) => FilledButton.styleFrom(
    backgroundColor: tokens.brightness == Brightness.dark
        ? Color.lerp(tokens.accent, tokens.textPrimary, .22)
        : tokens.accent,
    foregroundColor: Theme.of(context).colorScheme.onPrimary,
    padding: const EdgeInsets.symmetric(horizontal: 16),
    minimumSize: const Size(72, 32),
    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(tokens.cornerRadius * .7)),
  );

  Widget _buildDiscoverBody(
    MachTokens tokens,
    List<Map<String, dynamic>> installed,
    List<Map<String, dynamic>> missing,
  ) {
    Widget section(String title, List<Map<String, dynamic>> agents) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(0, 4, 0, 9),
            child: Text(
              title,
              style: TextStyle(color: tokens.textSecondary, fontWeight: FontWeight.w600, fontSize: 12),
            ),
          ),
          Container(
            decoration: BoxDecoration(
              color: tokens.canvasBg,
              border: Border.all(color: tokens.borderSubtle),
              borderRadius: BorderRadius.circular(tokens.cornerRadius),
            ),
            child: Column(
              children: [
                if (agents.isEmpty)
                  Padding(
                    padding: const EdgeInsets.all(14),
                    child: Text(
                      'No supported agents found. Install one below and rescan, or add a custom CLI.',
                      style: TextStyle(color: tokens.textSecondary, fontSize: 12.5),
                    ),
                  ),
                for (final (index, agent) in agents.indexed) ...[
                  if (index > 0) Divider(height: 1, color: tokens.borderSubtle, indent: 48),
                  _buildDetectedRow(tokens, agent),
                ],
              ],
            ),
          ),
          const SizedBox(height: 14),
        ],
      );
    }

    return ListView(
      children: [
        section('Detected locally', installed),
        if (missing.isNotEmpty) section('Available to install', missing),
      ],
    );
  }

  Widget _buildDetectedRow(MachTokens tokens, Map<String, dynamic> det) {
    final kind = det['kind'] as String? ?? '';
    final name = det['name'] as String? ?? kind;
    final desc = det['description'] as String? ?? '';
    final version = det['version'] as String? ?? '';
    final binPath = det['binaryPath'] as String? ?? '';
    final installHint = det['installHint'] as String? ?? '';
    final configured = det['configured'] == true;
    final installed = det['installed'] == true;
    final detail = installed ? binPath : installHint;

    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      child: Row(
        children: [
          AgentIcon(kind, size: 23),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Wrap(
                  spacing: 9,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    Text(
                      name,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 13.5,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    if (version.isNotEmpty)
                      Text(version, style: TextStyle(color: tokens.textSecondary, fontSize: 11)),
                  ],
                ),
                if (desc.isNotEmpty) ...[
                  const SizedBox(height: 3),
                  Text(desc, style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
                ],
                if (detail.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Row(
                    children: [
                      Flexible(
                        child: Tooltip(
                          message: detail,
                          child: Text(
                            detail,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              color: tokens.textSecondary,
                              fontFamily: kMachCodeFontFamily,
                              fontSize: 11,
                            ),
                          ),
                        ),
                      ),
                      if (!installed)
                        IconButton(
                          tooltip: _copiedHintKind == kind ? 'Copied' : 'Copy install command',
                          icon: Icon(
                            _copiedHintKind == kind ? Icons.check : Icons.copy_outlined,
                            size: 14,
                          ),
                          style: IconButton.styleFrom(
                            fixedSize: const Size.square(24),
                            minimumSize: Size.zero,
                            padding: EdgeInsets.zero,
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          ),
                          onPressed: () => _copyInstallHint(kind, installHint),
                        ),
                    ],
                  ),
                ],
              ],
            ),
          ),
          const SizedBox(width: 10),
          if (configured) ...[
            Icon(Icons.check, color: tokens.runGreen, size: 16),
            const SizedBox(width: 5),
            Text('Added', style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
          ] else if (installed)
            FilledButton.icon(
              key: Key('mach_agent_quick_add_$kind'),
              style: _primaryButtonStyle(tokens),
              onPressed: () => _quickAddDetected(det),
              icon: const Icon(Icons.add, size: 15),
              label: const Text('Add', style: TextStyle(fontSize: 12)),
            )
          else
            TextButton(
              key: Key('mach_agent_quick_add_$kind'),
              style: TextButton.styleFrom(foregroundColor: tokens.textSecondary),
              onPressed: () => _quickAddDetected(det),
              child: const Text('Add anyway', style: TextStyle(fontSize: 12)),
            ),
        ],
      ),
    );
  }

  Widget _buildConfiguredBody(MachTokens tokens) {
    if (_providers.isEmpty) {
      return Center(
        child: Text(
          'Choose Discover to add an installed agent.',
          style: TextStyle(color: tokens.textSecondary, fontSize: 12.5),
        ),
      );
    }

    return ListView.builder(
      itemCount: _providers.length,
      itemBuilder: (BuildContext ctx, int idx) {
        final Map<String, dynamic> p = _providers[idx];
        final String id = (p['id'] as String?) ?? '';
        final String name = (p['name'] as String?) ?? id;
        final String kind = (p['kind'] as String?) ?? 'custom';
        final String bin = (p['resolvedBin'] as String?)?.isNotEmpty == true
            ? p['resolvedBin'] as String
            : ((p['binaryPath'] as String?) ?? kind);
        final String model = (p['defaultModel'] as String?) ?? '';
        final List<String> models = (p['models'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<String>()
            .toList(growable: false);
        final String perm = (p['permissionMode'] as String?) ?? 'default';
        final bool installed = p['installed'] == true;

        return Container(
          margin: const EdgeInsets.only(bottom: 8),
          padding: const EdgeInsets.all(11),
          decoration: BoxDecoration(
            color: tokens.canvasBg,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.4),
            border: Border.all(color: tokens.borderSubtle),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Row(
                children: <Widget>[
                  AgentIcon(kind),
                  const SizedBox(width: 8),
                  Container(
                    width: 8,
                    height: 8,
                    decoration: BoxDecoration(
                      color: installed ? tokens.runGreen : tokens.errorRed,
                      shape: BoxShape.circle,
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      name,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  IconButton(
                    key: Key('mach_agent_remove_$id'),
                    tooltip: 'Remove $name',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 26, minHeight: 26),
                    icon: Icon(Icons.delete_outline, size: 16, color: tokens.textSecondary),
                    onPressed: () => _removeProvider(id, name),
                  ),
                ],
              ),
              const SizedBox(height: 4),
              Text(
                bin,
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontFamily: kMachCodeFontFamily,
                  fontSize: 11,
                ),
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 12,
                runSpacing: 6,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: <Widget>[
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      Text('Approval:', style: TextStyle(color: tokens.textSecondary, fontSize: 11.5)),
                      const SizedBox(width: 6),
                      DropdownButton<String>(
                        isDense: true,
                        value: const <String>['default', 'auto-edit', 'full-auto'].contains(perm)
                            ? perm
                            : 'default',
                        dropdownColor: tokens.panelBg,
                        style: TextStyle(color: tokens.textPrimary, fontSize: 11.5),
                        items: const <DropdownMenuItem<String>>[
                          DropdownMenuItem<String>(value: 'default', child: Text('Default')),
                          DropdownMenuItem<String>(value: 'auto-edit', child: Text('Auto-Edit')),
                          DropdownMenuItem<String>(value: 'full-auto', child: Text('Full Auto')),
                        ],
                        onChanged: (String? next) {
                          if (next != null) {
                            _updateProviderField(p, permissionMode: next);
                          }
                        },
                      ),
                    ],
                  ),
                  if (models.isNotEmpty)
                    Row(
                      mainAxisSize: MainAxisSize.min,
                      children: <Widget>[
                        Text(
                          'Default model:',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                        ),
                        const SizedBox(width: 6),
                        DropdownButton<String>(
                          isDense: true,
                          value: models.contains(model) ? model : '',
                          dropdownColor: tokens.panelBg,
                          style: TextStyle(color: tokens.textPrimary, fontSize: 11.5),
                          items: <DropdownMenuItem<String>>[
                            const DropdownMenuItem<String>(value: '', child: Text('CLI Default')),
                            for (final String m in models)
                              DropdownMenuItem<String>(value: m, child: Text(m)),
                          ],
                          onChanged: (String? next) {
                            if (next != null) {
                              _updateProviderField(p, defaultModel: next);
                            }
                          },
                        ),
                      ],
                    ),
                ],
              ),
            ],
          ),
        );
      },
    );
  }

  Widget _buildCustomBody(MachTokens tokens) {
    InputDecoration dec(String label, String hint) => InputDecoration(
      labelText: label,
      hintText: hint,
      isDense: true,
      labelStyle: TextStyle(color: tokens.textSecondary, fontSize: 12),
      hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
      filled: true,
      fillColor: tokens.canvasBg,
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
        borderSide: BorderSide(color: tokens.borderSubtle),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
        borderSide: BorderSide(color: tokens.borderSubtle),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.8),
        borderSide: BorderSide(color: tokens.accent),
      ),
    );

    return ListView(
      children: <Widget>[
        Text(
          'Add a local CLI or wrapper script. Use {prompt}, {model} and {cwd} in the arguments template.',
          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
        ),
        const SizedBox(height: 12),
        TextField(
          key: const Key('mach_custom_agent_name'),
          controller: _customNameCtrl,
          style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
          decoration: dec('Display Name', 'e.g. Local Qwen Coder'),
        ),
        const SizedBox(height: 10),
        TextField(
          key: const Key('mach_custom_agent_bin'),
          controller: _customBinCtrl,
          style: TextStyle(color: tokens.textPrimary, fontFamily: kMachCodeFontFamily, fontSize: 12),
          decoration: dec('CLI Binary or Path', 'e.g. /usr/local/bin/my-agent'),
        ),
        const SizedBox(height: 10),
        TextField(
          key: const Key('mach_custom_agent_args'),
          controller: _customArgsCtrl,
          style: TextStyle(color: tokens.textPrimary, fontFamily: kMachCodeFontFamily, fontSize: 12),
          decoration: dec('Arguments Template', 'e.g. --non-interactive --cwd {cwd} {prompt}'),
        ),
        const SizedBox(height: 10),
        TextField(
          key: const Key('mach_custom_agent_model'),
          controller: _customModelCtrl,
          style: TextStyle(color: tokens.textPrimary, fontSize: 12),
          decoration: dec('Default Model (optional)', 'e.g. qwen-2.5-coder'),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 16,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: <Widget>[
            Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text('Stream Protocol:', style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
                const SizedBox(width: 8),
                DropdownButton<String>(
                  isDense: true,
                  value: _customProtocol,
                  dropdownColor: tokens.panelBg,
                  style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                  items: const <DropdownMenuItem<String>>[
                    DropdownMenuItem<String>(
                      value: 'plain',
                      child: Text('Plain stdout (text/markdown)'),
                    ),
                    DropdownMenuItem<String>(
                      value: 'claude-stream-json',
                      child: Text('Claude / Grok stream-json'),
                    ),
                    DropdownMenuItem<String>(value: 'codex-jsonl', child: Text('Codex JSONL')),
                    DropdownMenuItem<String>(
                      value: 'gemini-stream-json',
                      child: Text('Gemini stream-json'),
                    ),
                    DropdownMenuItem<String>(
                      value: 'antigravity-stream-json',
                      child: Text('Antigravity stream-json'),
                    ),
                  ],
                  onChanged: (String? v) {
                    if (v != null) setState(() => _customProtocol = v);
                  },
                ),
              ],
            ),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text('Approval:', style: TextStyle(color: tokens.textSecondary, fontSize: 12)),
                const SizedBox(width: 8),
                DropdownButton<String>(
                  isDense: true,
                  value: _customPermission,
                  dropdownColor: tokens.panelBg,
                  style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                  items: const <DropdownMenuItem<String>>[
                    DropdownMenuItem<String>(value: 'default', child: Text('Default')),
                    DropdownMenuItem<String>(value: 'auto-edit', child: Text('Auto-Edit')),
                    DropdownMenuItem<String>(value: 'full-auto', child: Text('Full Auto')),
                  ],
                  onChanged: (String? v) {
                    if (v != null) setState(() => _customPermission = v);
                  },
                ),
              ],
            ),
          ],
        ),
        const SizedBox(height: 14),
        Align(
          alignment: Alignment.centerLeft,
          child: FilledButton.icon(
            key: const Key('mach_custom_agent_save_btn'),
            onPressed: _saveCustomAgent,
            style: _primaryButtonStyle(tokens),
            icon: const Icon(Icons.add, size: 15),
            label: const Text('Add Custom Agent'),
          ),
        ),
      ],
    );
  }
}

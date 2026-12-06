import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Preferences > Plug-ins & AI Integrations dialog (`wazero` ABI v1 + 1-click MCP).
class PluginsAndAIDialog extends StatefulWidget {
  const PluginsAndAIDialog({
    super.key,
    required this.client,
    required this.activeDocId,
    this.workspaceDir,
  });

  final MachEngineClient client;
  final String activeDocId;
  final String? workspaceDir;

  @override
  State<PluginsAndAIDialog> createState() => _PluginsAndAIDialogState();
}

class _PluginsAndAIDialogState extends State<PluginsAndAIDialog> {
  List<Map<String, dynamic>> _plugins = const <Map<String, dynamic>>[];
  String _limitsSummary = '0 host imports · 256 MiB RAM · 50M fuel · 30s timeout';
  String _pluginRunOutput = '';
  String _selectedClient = 'claude-desktop';
  String _targetConfigPath = 'claude_desktop_config.json';
  String _mcpConfigJson = '';
  int _toolCount = 0;
  bool _copied = false;

  @override
  void initState() {
    super.initState();
    Future<void>.microtask(_loadAll);
  }

  Future<void> _loadAll() async {
    await Future.wait<void>(<Future<void>>[
      _loadPlugins(),
      _loadMcpConfig(_selectedClient),
    ]);
  }

  Future<void> _loadPlugins() async {
    try {
      final dynamic raw =
          await widget.client.dispatchCommand('plugin.list', const <String, dynamic>{});
      if (!mounted || raw is! Map<String, dynamic>) return;
      final List<dynamic> list = raw['plugins'] as List<dynamic>? ?? const <dynamic>[];
      final Map<String, dynamic>? lim = raw['limits'] as Map<String, dynamic>?;
      setState(() {
        _plugins = list.whereType<Map<String, dynamic>>().toList(growable: false);
        if (lim != null) {
          final bool allowImp = (lim['allowHostImport'] as bool?) ?? false;
          final int mem = (lim['maxMemoryMiB'] as num?)?.toInt() ?? 256;
          final int wall = (lim['maxWallClockSec'] as num?)?.toInt() ?? 30;
          _limitsSummary =
              '${allowImp ? 'imports allowed' : '0 host imports'} · $mem MiB linear memory · ${wall}s cap';
        }
      });
    } catch (_) {}
  }

  Future<void> _runPlugin(String id) async {
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'plugin.run',
        <String, dynamic>{'id': id, 'docId': widget.activeDocId},
      );
      if (!mounted) return;
      if (res is Map<String, dynamic>) {
        setState(() {
          _pluginRunOutput =
              'Ran $id in ${res['durationMs'] ?? 0} ms (trapped: ${res['trapped'] ?? false}) → ${res['output'] ?? res['error'] ?? '{}'}';
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _pluginRunOutput = 'plugin.run($id) failed: $err');
      }
    }
  }

  Future<void> _loadMcpConfig(String clientName) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'ai.mcpConfig',
        <String, dynamic>{
          'client': clientName,
          if (widget.workspaceDir != null && widget.workspaceDir!.isNotEmpty) ...<String, dynamic>{
            'readRoot': widget.workspaceDir,
            'writeRoot': widget.workspaceDir,
          },
        },
      );
      if (!mounted || raw is! Map<String, dynamic>) return;
      setState(() {
        _selectedClient = clientName;
        _targetConfigPath = (raw['targetConfigPath'] as String?) ?? '';
        _mcpConfigJson = (raw['configJson'] as String?) ?? '';
        _toolCount = (raw['toolCount'] as num?)?.toInt() ?? 0;
        _copied = false;
      });
    } catch (_) {}
  }

  Future<void> _copyConfig() async {
    if (_mcpConfigJson.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: _mcpConfigJson));
    if (mounted) {
      setState(() => _copied = true);
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    const List<(String, String)> clients = <(String, String)>[
      ('claude-desktop', 'Claude Desktop'),
      ('cursor', 'Cursor'),
      ('vscode', 'VS Code'),
      ('generic', 'Generic MCP'),
    ];

    return Dialog(
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 740, maxHeight: 540),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(Icons.extension_outlined, size: 18, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'Plug-ins (wazero .wasm Sandbox) & AI Integrations (MCP)',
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
              const SizedBox(height: 6),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 8),
              Text(
                'SANDBOXED WEBASSEMBLY PLUG-INS · $_limitsSummary',
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontSize: 10.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 6),
              Container(
                height: 115,
                padding: const EdgeInsets.all(8),
                decoration: BoxDecoration(
                  color: tokens.canvasBg,
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  border: Border.all(color: tokens.borderSubtle),
                ),
                child: _plugins.isEmpty
                    ? Center(
                        child: Text(
                          'No .wasm plug-ins installed. Use `plugin.install` to load a capability-free ABI v1 module.',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                        ),
                      )
                    : ListView.builder(
                        itemCount: _plugins.length,
                        itemBuilder: (BuildContext ctx, int idx) {
                          final Map<String, dynamic> p = _plugins[idx];
                          final Map<String, dynamic> man =
                              p['manifest'] as Map<String, dynamic>? ?? const <String, dynamic>{};
                          final String id = (man['id'] as String?) ?? '';
                          final String name = (man['name'] as String?) ?? id;
                          final String ver = (man['version'] as String?) ?? '';
                          final String kind = (man['kind'] as String?) ?? '';
                          return Row(
                            children: <Widget>[
                              Expanded(
                                child: Text(
                                  '$name ($id v$ver · $kind)',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(
                                    color: tokens.textPrimary,
                                    fontFamily: kMachCodeFontFamily,
                                    fontSize: 11.5,
                                  ),
                                ),
                              ),
                              TextButton(
                                onPressed: () => _runPlugin(id),
                                style: TextButton.styleFrom(
                                  foregroundColor: tokens.runGreen,
                                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                                  minimumSize: Size.zero,
                                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                ),
                                child: const Text('Run Wasm', style: TextStyle(fontSize: 11)),
                              ),
                            ],
                          );
                        },
                      ),
              ),
              if (_pluginRunOutput.isNotEmpty) ...<Widget>[
                const SizedBox(height: 4),
                Text(
                  _pluginRunOutput,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: tokens.runGreen,
                    fontFamily: kMachCodeFontFamily,
                    fontSize: 11,
                  ),
                ),
              ],
              const SizedBox(height: 12),
              Text(
                'AI INTEGRATIONS · 1-CLICK MCP REGISTRATION ($_toolCount TOOLS EXPOSED)',
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontSize: 10.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 6),
              Wrap(
                spacing: 6,
                runSpacing: 4,
                children: <Widget>[
                  for (final (String id, String label) in clients)
                    InkWell(
                      onTap: () => _loadMcpConfig(id),
                      borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                        decoration: BoxDecoration(
                          color: _selectedClient == id ? tokens.selectionBg : tokens.canvasBg,
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                          border: Border.all(
                            color: _selectedClient == id ? tokens.accent : tokens.borderSubtle,
                          ),
                        ),
                        child: Text(
                          label,
                          style: TextStyle(
                            color: _selectedClient == id ? tokens.textPrimary : tokens.textSecondary,
                            fontSize: 11,
                            fontWeight: _selectedClient == id ? FontWeight.w600 : FontWeight.w400,
                          ),
                        ),
                      ),
                    ),
                ],
              ),
              const SizedBox(height: 6),
              Text(
                'Target file: $_targetConfigPath',
                style: TextStyle(color: tokens.textSecondary, fontSize: 11),
              ),
              const SizedBox(height: 4),
              Expanded(
                child: Container(
                  padding: const EdgeInsets.all(8),
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: Border.all(color: tokens.borderSubtle),
                  ),
                  child: SingleChildScrollView(
                    child: Text(
                      _mcpConfigJson,
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontFamily: kMachCodeFontFamily,
                        fontSize: 11.5,
                      ),
                    ),
                  ),
                ),
              ),
              const SizedBox(height: 10),
              Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: <Widget>[
                  ElevatedButton.icon(
                    style: ElevatedButton.styleFrom(
                      backgroundColor: tokens.accent,
                      foregroundColor: tokens.canvasBg,
                    ),
                    onPressed: _copyConfig,
                    icon: Icon(_copied ? Icons.check : Icons.copy, size: 14),
                    label: Text(_copied ? 'Copied MCP Config' : 'Copy MCP Config'),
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

import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'folder_picker_dialog.dart';

/// Result returned when closing [RunConfigurationsDialog].
class RunConfigsDialogResult {
  const RunConfigsDialogResult({
    required this.configurations,
    this.selectedName,
    this.runImmediately = false,
  });

  final List<Map<String, dynamic>> configurations;
  final String? selectedName;
  final bool runImmediately;
}

/// IntelliJ-style Run/Debug Configurations manager allowing users to add,
/// edit, reorder, delete, and launch workspace configurations persisted to
/// `.mach/run-configs.json` via Engine commands.
class RunConfigurationsDialog extends StatefulWidget {
  const RunConfigurationsDialog({
    super.key,
    required this.client,
    required this.initialConfigurations,
    this.initialSelectedName,
    this.defaultWorkingDir = '',
  });

  final MachEngineClient client;
  final List<Map<String, dynamic>> initialConfigurations;
  final String? initialSelectedName;
  final String defaultWorkingDir;

  static IconData iconForKind(String kind) {
    switch (kind) {
      case 'go.binary':
        return Icons.play_circle_outline;
      case 'go.test':
        return Icons.science_outlined;
      case 'flutter.app':
      case 'flutter.test':
        return Icons.flutter_dash;
      case 'java.app':
        return Icons.coffee_outlined;
      case 'java.test':
        return Icons.science_outlined;
      case 'java.gradleTask':
        return Icons.build_circle_outlined;
      case 'compound.fullstack':
        return Icons.layers_outlined;
      case 'shell.command':
        return Icons.terminal;
      default:
        return Icons.play_arrow;
    }
  }

  @override
  State<RunConfigurationsDialog> createState() => _RunConfigurationsDialogState();
}

class _RunConfigurationsDialogState extends State<RunConfigurationsDialog> {
  static const List<(String, String)> _kindChoices = <(String, String)>[
    ('go.binary', 'Go Run (go run)'),
    ('go.test', 'Go Test (go test)'),
    ('flutter.app', 'Flutter Run'),
    ('flutter.test', 'Flutter Test'),
    ('java.app', 'Java Run (Maven / Gradle / JDK)'),
    ('java.test', 'Java Test (JUnit)'),
    ('java.gradleTask', 'Gradle Task (./gradlew)'),
    ('compound.fullstack', 'Compound Stack'),
    ('shell.command', 'Shell Command'),
  ];

  late List<Map<String, dynamic>> _configs;
  int _selectedIndex = -1;
  bool _isNewUnsaved = false;
  bool _saving = false;
  String? _error;

  final TextEditingController _nameController = TextEditingController();
  final TextEditingController _targetController = TextEditingController();
  final TextEditingController _workDirController = TextEditingController();
  final TextEditingController _argsController = TextEditingController();
  final TextEditingController _envController = TextEditingController();

  String _editingId = '';
  String _editingKind = 'go.binary';
  final Set<String> _editingCompoundIds = <String>{};

  @override
  void initState() {
    super.initState();
    _configs = widget.initialConfigurations
        .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
        .toList();
    if (_configs.isNotEmpty) {
      int idx = 0;
      if (widget.initialSelectedName != null) {
        final int found = _configs.indexWhere(
          (Map<String, dynamic> c) => c['name'] == widget.initialSelectedName,
        );
        if (found >= 0) idx = found;
      }
      _loadIntoForm(idx);
    } else {
      _startNewConfig();
    }
  }

  @override
  void dispose() {
    _nameController.dispose();
    _targetController.dispose();
    _workDirController.dispose();
    _argsController.dispose();
    _envController.dispose();
    super.dispose();
  }

  void _loadIntoForm(int index) {
    if (index < 0 || index >= _configs.length) return;
    final Map<String, dynamic> c = _configs[index];
    _selectedIndex = index;
    _isNewUnsaved = false;
    _error = null;
    _editingId = (c['id'] as String?) ?? '';
    _editingKind = (c['kind'] as String?) ?? 'go.binary';
    if (!_kindChoices.any(((String, String) k) => k.$1 == _editingKind)) {
      _editingKind = 'go.binary';
    }
    _nameController.text = (c['name'] as String?) ?? '';
    _targetController.text = (c['target'] as String?) ?? '';
    _workDirController.text = (c['workingDir'] as String?) ?? widget.defaultWorkingDir;
    final List<dynamic> args = c['args'] as List<dynamic>? ?? const <dynamic>[];
    _argsController.text = args.map((dynamic e) => e.toString()).join(' ');
    final List<dynamic> env = c['env'] as List<dynamic>? ?? const <dynamic>[];
    _envController.text = env.map((dynamic e) => e.toString()).join('\n');
    _editingCompoundIds
      ..clear()
      ..addAll(
        (c['compoundIds'] as List<dynamic>? ?? const <dynamic>[]).map((dynamic e) => e.toString()),
      );
  }

  void _startNewConfig() {
    setState(() {
      _selectedIndex = -1;
      _isNewUnsaved = true;
      _error = null;
      _editingId = '';
      _editingKind = 'go.binary';
      _nameController.text = 'New Run Config';
      _targetController.text = '.';
      _workDirController.text = widget.defaultWorkingDir;
      _argsController.text = '';
      _envController.text = '';
      _editingCompoundIds.clear();
    });
  }

  List<String> _parseArgs(String raw) {
    final String trimmed = raw.trim();
    if (trimmed.isEmpty) return const <String>[];
    return trimmed.split(RegExp(r'\s+')).where((String s) => s.isNotEmpty).toList(growable: false);
  }

  List<String> _parseEnv(String raw) {
    return raw
        .split(RegExp(r'[\r\n,]+'))
        .map((String s) => s.trim())
        .where((String s) => s.isNotEmpty)
        .toList(growable: false);
  }

  Future<bool> _saveCurrent({bool runAfter = false}) async {
    final String name = _nameController.text.trim();
    if (name.isEmpty) {
      setState(() => _error = 'Configuration name is required.');
      return false;
    }
    final List<String> envList = _parseEnv(_envController.text);
    for (final String e in envList) {
      if (!e.contains('=')) {
        setState(() => _error = 'Environment variable "$e" must be KEY=VALUE.');
        return false;
      }
    }

    setState(() {
      _saving = true;
      _error = null;
    });

    try {
      final Map<String, dynamic> payload = <String, dynamic>{
        if (_editingId.isNotEmpty) 'id': _editingId,
        'name': name,
        'kind': _editingKind,
        'workingDir': _workDirController.text.trim(),
        'target': _targetController.text.trim(),
        'args': _parseArgs(_argsController.text),
        'env': envList,
        if (_editingKind == 'compound.fullstack')
          'compoundIds': _editingCompoundIds.toList(growable: false),
        'temporary': false,
      };
      final dynamic res = await widget.client.dispatchCommand('run.saveConfiguration', payload);
      if (!mounted) return false;

      if (res is Map<String, dynamic>) {
        final List<dynamic> listRaw =
            res['configurations'] as List<dynamic>? ?? const <dynamic>[];
        final Map<String, dynamic>? saved = res['configuration'] as Map<String, dynamic>?;
        setState(() {
          _configs = listRaw
              .whereType<Map<String, dynamic>>()
              .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
              .toList();
          final String savedId = (saved?['id'] as String?) ?? _editingId;
          final int newIdx = _configs.indexWhere((Map<String, dynamic> c) => c['id'] == savedId);
          if (newIdx >= 0) {
            _loadIntoForm(newIdx);
          }
          _saving = false;
        });
        if (runAfter && mounted) {
          Navigator.of(context).pop(
            RunConfigsDialogResult(
              configurations: _configs,
              selectedName: name,
              runImmediately: true,
            ),
          );
        }
        return true;
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _error = err.toString();
          _saving = false;
        });
      }
    }
    return false;
  }

  Future<void> _deleteSelected() async {
    if (_selectedIndex < 0 || _selectedIndex >= _configs.length) return;
    final String id = (_configs[_selectedIndex]['id'] as String?) ?? '';
    final String name = (_configs[_selectedIndex]['name'] as String?) ?? '';
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'run.deleteConfiguration',
        <String, dynamic>{'id': id, 'name': name},
      );
      if (!mounted) return;
      if (res is Map<String, dynamic>) {
        final List<dynamic> listRaw =
            res['configurations'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _configs = listRaw
              .whereType<Map<String, dynamic>>()
              .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
              .toList();
          if (_configs.isEmpty) {
            _startNewConfig();
          } else {
            _loadIntoForm(_selectedIndex.clamp(0, _configs.length - 1));
          }
          _saving = false;
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _error = err.toString();
          _saving = false;
        });
      }
    }
  }

  Future<void> _moveSelected(int delta) async {
    if (_selectedIndex < 0 || _selectedIndex >= _configs.length) return;
    final int target = _selectedIndex + delta;
    if (target < 0 || target >= _configs.length) return;

    final List<Map<String, dynamic>> next = List<Map<String, dynamic>>.from(_configs);
    final Map<String, dynamic> item = next.removeAt(_selectedIndex);
    next.insert(target, item);
    final List<String> ids = next
        .map((Map<String, dynamic> c) => (c['id'] as String?) ?? '')
        .where((String id) => id.isNotEmpty)
        .toList(growable: false);

    try {
      final dynamic res = await widget.client.dispatchCommand(
        'run.reorderConfigurations',
        <String, dynamic>{'ids': ids},
      );
      if (!mounted) return;
      if (res is Map<String, dynamic>) {
        final List<dynamic> listRaw =
            res['configurations'] as List<dynamic>? ?? const <dynamic>[];
        setState(() {
          _configs = listRaw
              .whereType<Map<String, dynamic>>()
              .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
              .toList();
          _loadIntoForm(target.clamp(0, _configs.length - 1));
        });
      }
    } catch (err) {
      if (mounted) {
        setState(() => _error = err.toString());
      }
    }
  }

  Future<void> _browseWorkDir() async {
    final String? picked = await showDialog<String>(
      context: context,
      builder: (BuildContext ctx) => FolderPickerDialog(
        client: widget.client,
        initialDir: _workDirController.text.trim().isNotEmpty
            ? _workDirController.text.trim()
            : widget.defaultWorkingDir,
        title: 'Select Working Directory',
        confirmLabel: 'Use Folder',
      ),
    );
    if (picked != null && picked.isNotEmpty && mounted) {
      setState(() => _workDirController.text = picked);
    }
  }

  String _targetLabelForKind(String kind) {
    switch (kind) {
      case 'go.binary':
        return 'Package / File Target (e.g. . or ./cmd/app)';
      case 'go.test':
        return 'Package Target (e.g. ./... or .)';
      case 'flutter.app':
      case 'flutter.test':
        return 'Dart Entrypoint / Test Target (e.g. lib/main.dart)';
      case 'shell.command':
        return 'Shell Command (e.g. go generate ./...)';
      default:
        return 'Target';
    }
  }

  InputDecoration _fieldDecoration(MachTokens tokens, String label, {String? hint}) {
    return InputDecoration(
      labelText: label,
      hintText: hint,
      isDense: true,
      labelStyle: TextStyle(color: tokens.textSecondary, fontSize: 12),
      hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
      filled: true,
      fillColor: tokens.canvasBg,
      contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        borderSide: BorderSide(color: tokens.borderSubtle),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        borderSide: BorderSide(color: tokens.accent),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final ButtonStyle miniIcon = IconButton.styleFrom(
      minimumSize: const Size(26, 26),
      padding: EdgeInsets.zero,
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    );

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
          Icon(Icons.tune, size: 18, color: tokens.accent),
          const SizedBox(width: 8),
          Text(
            'Run / Debug Configurations',
            style: TextStyle(
              color: tokens.textPrimary,
              fontSize: 15,
              fontWeight: FontWeight.w600,
            ),
          ),
        ],
      ),
      content: SizedBox(
        width: 720,
        height: 430,
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            // Left list column: add / reorder / delete configurations
            SizedBox(
              width: 240,
              child: Container(
                decoration: BoxDecoration(
                  color: tokens.canvasBg,
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  border: Border.all(color: tokens.borderSubtle),
                ),
                child: Column(
                  children: <Widget>[
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
                      decoration: BoxDecoration(
                        border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
                      ),
                      child: Row(
                        children: <Widget>[
                          TextButton.icon(
                            key: const Key('mach_run_cfg_add_btn'),
                            style: TextButton.styleFrom(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                              minimumSize: const Size(0, 26),
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            ),
                            onPressed: _saving ? null : _startNewConfig,
                            icon: Icon(Icons.add, size: 15, color: tokens.runGreen),
                            label: Text(
                              'Add',
                              style: TextStyle(color: tokens.textPrimary, fontSize: 11.5),
                            ),
                          ),
                          const Spacer(),
                          IconButton(
                            key: const Key('mach_run_cfg_up_btn'),
                            style: miniIcon,
                            tooltip: 'Move Up',
                            icon: Icon(Icons.arrow_upward, size: 14, color: tokens.textSecondary),
                            onPressed: (!_saving && _selectedIndex > 0)
                                ? () => _moveSelected(-1)
                                : null,
                          ),
                          IconButton(
                            key: const Key('mach_run_cfg_down_btn'),
                            style: miniIcon,
                            tooltip: 'Move Down',
                            icon: Icon(Icons.arrow_downward, size: 14, color: tokens.textSecondary),
                            onPressed: (!_saving &&
                                    _selectedIndex >= 0 &&
                                    _selectedIndex < _configs.length - 1)
                                ? () => _moveSelected(1)
                                : null,
                          ),
                          IconButton(
                            key: const Key('mach_run_cfg_delete_btn'),
                            style: miniIcon,
                            tooltip: 'Delete Configuration',
                            icon: Icon(Icons.delete_outline, size: 15, color: tokens.errorRed),
                            onPressed: (!_saving && _selectedIndex >= 0) ? _deleteSelected : null,
                          ),
                        ],
                      ),
                    ),
                    Expanded(
                      child: ListView.builder(
                        itemCount: _configs.length,
                        itemBuilder: (BuildContext ctx, int idx) {
                          final Map<String, dynamic> c = _configs[idx];
                          final String name = (c['name'] as String?) ?? '';
                          final String kind = (c['kind'] as String?) ?? '';
                          final bool temp = (c['temporary'] as bool?) ?? false;
                          final bool selected = !_isNewUnsaved && idx == _selectedIndex;
                          return InkWell(
                            onTap: () => setState(() => _loadIntoForm(idx)),
                            child: Container(
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 7),
                              color: selected ? tokens.selectionBg : Colors.transparent,
                              child: Row(
                                children: <Widget>[
                                  Icon(
                                    RunConfigurationsDialog.iconForKind(kind),
                                    size: 14,
                                    color: selected ? tokens.accent : tokens.textSecondary,
                                  ),
                                  const SizedBox(width: 6),
                                  Expanded(
                                    child: Text(
                                      name,
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: TextStyle(
                                        color: tokens.textPrimary,
                                        fontSize: 12,
                                        fontWeight:
                                            selected ? FontWeight.w600 : FontWeight.w400,
                                        fontStyle: temp ? FontStyle.italic : FontStyle.normal,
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
                  ],
                ),
              ),
            ),
            const SizedBox(width: 14),
            // Right detail form
            Expanded(
              child: SingleChildScrollView(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    TextField(
                      key: const Key('mach_run_cfg_name_field'),
                      controller: _nameController,
                      style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                      decoration: _fieldDecoration(tokens, 'Name'),
                    ),
                    const SizedBox(height: 10),
                    DropdownButtonFormField<String>(
                      key: const Key('mach_run_cfg_kind_field'),
                      initialValue: _editingKind,
                      dropdownColor: tokens.panelBg,
                      style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                      decoration: _fieldDecoration(tokens, 'Configuration Type'),
                      items: _kindChoices
                          .map(
                            ((String, String) choice) => DropdownMenuItem<String>(
                              value: choice.$1,
                              child: Text(choice.$2),
                            ),
                          )
                          .toList(growable: false),
                      onChanged: (String? next) {
                        if (next != null) {
                          setState(() => _editingKind = next);
                        }
                      },
                    ),
                    const SizedBox(height: 10),
                    if (_editingKind != 'compound.fullstack') ...<Widget>[
                      TextField(
                        key: const Key('mach_run_cfg_target_field'),
                        controller: _targetController,
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 12,
                        ),
                        decoration: _fieldDecoration(
                          tokens,
                          _targetLabelForKind(_editingKind),
                        ),
                      ),
                      const SizedBox(height: 10),
                      Row(
                        children: <Widget>[
                          Expanded(
                            child: TextField(
                              key: const Key('mach_run_cfg_workdir_field'),
                              controller: _workDirController,
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontFamily: kMachCodeFontFamily,
                                fontSize: 12,
                              ),
                              decoration: _fieldDecoration(tokens, 'Working Directory'),
                            ),
                          ),
                          const SizedBox(width: 6),
                          IconButton(
                            tooltip: 'Browse Working Directory…',
                            icon: Icon(Icons.folder_open_outlined, size: 18, color: tokens.accent),
                            onPressed: _browseWorkDir,
                          ),
                        ],
                      ),
                      const SizedBox(height: 10),
                      TextField(
                        key: const Key('mach_run_cfg_args_field'),
                        controller: _argsController,
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 12,
                        ),
                        decoration: _fieldDecoration(
                          tokens,
                          'Arguments',
                          hint: 'e.g. -v -run ^TestMyFeature\$',
                        ),
                      ),
                      const SizedBox(height: 10),
                      TextField(
                        key: const Key('mach_run_cfg_env_field'),
                        controller: _envController,
                        minLines: 2,
                        maxLines: 3,
                        style: TextStyle(
                          color: tokens.textPrimary,
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 12,
                        ),
                        decoration: _fieldDecoration(
                          tokens,
                          'Environment Variables (KEY=VALUE, one per line)',
                          hint: 'PORT=8080\nLOG_LEVEL=debug',
                        ),
                      ),
                    ] else ...<Widget>[
                      Text(
                        'Configurations to Launch Together:',
                        style: TextStyle(
                          color: tokens.textSecondary,
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 6),
                      for (final Map<String, dynamic> candidate in _configs)
                        if (candidate['kind'] != 'compound.fullstack' &&
                            candidate['id'] != _editingId)
                          CheckboxListTile(
                            dense: true,
                            contentPadding: EdgeInsets.zero,
                            controlAffinity: ListTileControlAffinity.leading,
                            activeColor: tokens.accent,
                            title: Text(
                              (candidate['name'] as String?) ?? '',
                              style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                            ),
                            value: _editingCompoundIds.contains(candidate['id']),
                            onChanged: (bool? checked) {
                              final String cid = (candidate['id'] as String?) ?? '';
                              if (cid.isEmpty) return;
                              setState(() {
                                if (checked == true) {
                                  _editingCompoundIds.add(cid);
                                } else {
                                  _editingCompoundIds.remove(cid);
                                }
                              });
                            },
                          ),
                    ],
                    if (_error != null) ...<Widget>[
                      const SizedBox(height: 8),
                      Text(
                        _error!,
                        style: TextStyle(color: tokens.errorRed, fontSize: 11.5),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(
            RunConfigsDialogResult(
              configurations: _configs,
              selectedName: _selectedIndex >= 0 && _selectedIndex < _configs.length
                  ? (_configs[_selectedIndex]['name'] as String?)
                  : null,
            ),
          ),
          child: Text('Close', style: TextStyle(color: tokens.textSecondary)),
        ),
        ElevatedButton(
          key: const Key('mach_run_cfg_save_btn'),
          style: ElevatedButton.styleFrom(
            backgroundColor: tokens.accent,
            foregroundColor: tokens.canvasBg,
          ),
          onPressed: _saving ? null : () => _saveCurrent(runAfter: false),
          child: const Text('Save'),
        ),
        ElevatedButton.icon(
          key: const Key('mach_run_cfg_save_run_btn'),
          style: ElevatedButton.styleFrom(
            backgroundColor: tokens.runGreen,
            foregroundColor: tokens.canvasBg,
          ),
          onPressed: _saving ? null : () => _saveCurrent(runAfter: true),
          icon: const Icon(Icons.play_arrow, size: 16),
          label: const Text('Save & Run'),
        ),
      ],
    );
  }
}

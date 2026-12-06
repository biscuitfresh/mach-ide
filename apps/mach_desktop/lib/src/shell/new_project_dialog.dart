import 'dart:io';

import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'folder_picker_dialog.dart';

/// IntelliJ/GoLand-inspired New Project Wizard dispatching `workspace.listTemplates`
/// and `workspace.createProject`.
class NewProjectDialog extends StatefulWidget {
  const NewProjectDialog({
    super.key,
    required this.client,
    this.initialParentDir,
  });

  final MachEngineClient client;
  final String? initialParentDir;

  @override
  State<NewProjectDialog> createState() => _NewProjectDialogState();
}

class _NewProjectDialogState extends State<NewProjectDialog> {
  late final TextEditingController _nameController;
  late final TextEditingController _parentDirController;
  late final TextEditingController _moduleController;
  late final TextEditingController _javaPackageController;

  static const List<(String, String)> _flutterPlatformOptions = <(String, String)>[
    ('linux', 'Linux'),
    ('macos', 'macOS'),
    ('windows', 'Windows'),
    ('android', 'Android'),
    ('ios', 'iOS'),
    ('web', 'Web'),
  ];

  List<Map<String, dynamic>> _templates = const <Map<String, dynamic>>[];
  String _selectedTemplateId = 'go-cli';
  bool _moduleCustomized = false;
  bool _javaPackageCustomized = false;
  bool _initGit = true;
  final Set<String> _selectedPlatforms = <String>{
    'linux',
    'macos',
    'windows',
    'android',
    'ios',
    'web',
  };
  bool _creating = false;
  String _error = '';

  @override
  void initState() {
    super.initState();
    _nameController = TextEditingController(text: 'my_app');
    _parentDirController = TextEditingController(text: _defaultParentDir());
    _moduleController = TextEditingController(text: 'example.com/my_app');
    _javaPackageController = TextEditingController(text: 'com.example.my_app');
    _nameController.addListener(_syncDefaultModulePath);
    _loadTemplates();
  }

  String _defaultParentDir() {
    final String? ws = widget.initialParentDir;
    if (ws != null && ws.trim().isNotEmpty) {
      final Directory parent = Directory(ws).parent;
      if (parent.path.isNotEmpty) return parent.path;
    }
    final String? home = Platform.environment['HOME'] ?? Platform.environment['USERPROFILE'];
    if (home != null && home.isNotEmpty) {
      final Directory dev = Directory('$home/dev');
      if (dev.existsSync()) return dev.path;
      return home;
    }
    return Directory.current.path;
  }

  void _syncDefaultModulePath() {
    final String slug = _nameController.text.trim().toLowerCase();
    if (!_moduleCustomized) {
      _moduleController.text = slug.isEmpty ? 'example.com/app' : 'example.com/$slug';
    }
    if (!_javaPackageCustomized) {
      final String javaSlug = slug.replaceAll(RegExp(r'[^a-z0-9_]'), '_');
      _javaPackageController.text =
          javaSlug.isEmpty ? 'com.example.app' : 'com.example.$javaSlug';
    }
    if (mounted) setState(() {});
  }

  Future<void> _loadTemplates() async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'workspace.listTemplates',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> list =
            (raw['templates'] as List<dynamic>? ?? const <dynamic>[])
                .whereType<Map<String, dynamic>>()
                .toList(growable: false);
        if (list.isNotEmpty) {
          setState(() {
            _templates = list;
            _selectedTemplateId = (list.first['id'] as String?) ?? 'go-cli';
          });
        }
      }
    } catch (err) {
      if (mounted) {
        setState(() => _error = 'Failed to load templates: $err');
      }
    }
  }

  Map<String, dynamic>? get _selectedTemplate {
    for (final Map<String, dynamic> t in _templates) {
      if (t['id'] == _selectedTemplateId) return t;
    }
    return _templates.isNotEmpty ? _templates.first : null;
  }

  bool get _showsGoModule =>
      _selectedTemplateId == 'go-cli' ||
      _selectedTemplateId == 'go-service' ||
      _selectedTemplateId == 'polyglot-fullstack';

  bool get _showsJavaPackage =>
      _selectedTemplateId == 'java-cli' || _selectedTemplateId == 'java-gradle';

  bool get _showsFlutterPlatforms =>
      _selectedTemplateId == 'flutter-app' ||
      _selectedTemplateId == 'polyglot-fullstack';

  List<String> get _orderedSelectedPlatforms => _flutterPlatformOptions
      .map(((String, String) opt) => opt.$1)
      .where(_selectedPlatforms.contains)
      .toList(growable: false);

  Future<void> _createProject() async {
    final String name = _nameController.text.trim();
    final String parentDir = _parentDirController.text.trim();
    if (name.isEmpty) {
      setState(() => _error = 'Enter a project name (letters, digits, - or _).');
      return;
    }
    if (parentDir.isEmpty) {
      setState(() => _error = 'Enter a parent folder path for the new project.');
      return;
    }
    setState(() {
      _creating = true;
      _error = '';
    });
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'workspace.createProject',
        <String, dynamic>{
          'parentDir': parentDir,
          'name': name,
          'template': _selectedTemplateId,
          if (_showsGoModule && _moduleController.text.trim().isNotEmpty)
            'modulePath': _moduleController.text.trim(),
          if (_showsJavaPackage && _javaPackageController.text.trim().isNotEmpty)
            'modulePath': _javaPackageController.text.trim(),
          if (_showsFlutterPlatforms && _selectedPlatforms.isNotEmpty)
            'platforms': _orderedSelectedPlatforms,
          'openAfterCreate': true,
          'initGit': _initGit,
        },
      );
      if (!mounted) return;
      Navigator.of(context).pop(res is Map<String, dynamic> ? res : <String, dynamic>{});
    } catch (err) {
      if (mounted) {
        setState(() {
          _creating = false;
          _error = err.toString().replaceFirst('Exception: ', '');
        });
      }
    }
  }

  @override
  void dispose() {
    _nameController.removeListener(_syncDefaultModulePath);
    _nameController.dispose();
    _parentDirController.dispose();
    _moduleController.dispose();
    _javaPackageController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final Map<String, dynamic>? selected = _selectedTemplate;
    final List<String> previewFiles = (selected?['files'] as List<dynamic>? ?? const <dynamic>[])
        .whereType<String>()
        .toList(growable: false);
    final String fullTargetPath =
        '${_parentDirController.text.trim()}/${_nameController.text.trim()}';

    return Dialog(
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 680, maxHeight: 480),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(Icons.create_new_folder_outlined, size: 18, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'New Project',
                      style: TextStyle(
                        color: tokens.textPrimary,
                        fontSize: 15,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  IconButton(
                    tooltip: 'Close',
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints(minWidth: 26, minHeight: 26),
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 10),
              Expanded(
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    // Left column: Project templates
                    SizedBox(
                      width: 220,
                      child: Container(
                        decoration: BoxDecoration(
                          color: tokens.canvasBg,
                          borderRadius: BorderRadius.circular(tokens.cornerRadius / 1.5),
                          border: Border.all(color: tokens.borderSubtle),
                        ),
                        child: ListView.builder(
                          padding: const EdgeInsets.all(4),
                          itemCount: _templates.length,
                          itemBuilder: (BuildContext ctx, int idx) {
                            final Map<String, dynamic> t = _templates[idx];
                            final String id = (t['id'] as String?) ?? '';
                            final String name = (t['name'] as String?) ?? id;
                            final String cat = (t['category'] as String?) ?? '';
                            final bool isSel = id == _selectedTemplateId;
                            return InkWell(
                              borderRadius: BorderRadius.circular(4),
                              onTap: () => setState(() => _selectedTemplateId = id),
                              child: Container(
                                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 7),
                                margin: const EdgeInsets.only(bottom: 2),
                                decoration: BoxDecoration(
                                  color: isSel ? tokens.selectionBg : Colors.transparent,
                                  borderRadius: BorderRadius.circular(4),
                                  border: Border.all(
                                    color: isSel ? tokens.accent : Colors.transparent,
                                  ),
                                ),
                                child: Row(
                                  children: <Widget>[
                                    Expanded(
                                      child: Text(
                                        name,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: tokens.textPrimary,
                                          fontSize: 12,
                                          fontWeight: isSel ? FontWeight.w600 : FontWeight.w400,
                                        ),
                                      ),
                                    ),
                                    if (cat.isNotEmpty)
                                      Container(
                                        padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                                        decoration: BoxDecoration(
                                          color: tokens.foldBadgeBg,
                                          borderRadius: BorderRadius.circular(3),
                                        ),
                                        child: Text(
                                          cat,
                                          style: TextStyle(
                                            color: tokens.textSecondary,
                                            fontSize: 9.5,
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
                    ),
                    const SizedBox(width: 12),
                    // Right column: Project settings
                    Expanded(
                      child: SingleChildScrollView(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: <Widget>[
                            if (selected != null) ...<Widget>[
                              Text(
                                (selected['description'] as String?) ?? '',
                                style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                              ),
                              const SizedBox(height: 10),
                            ],
                            Text(
                              'Project Name',
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontSize: 11.5,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                            const SizedBox(height: 4),
                            TextField(
                              key: const Key('mach_new_project_name'),
                              controller: _nameController,
                              autofocus: true,
                              style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                              decoration: InputDecoration(
                                isDense: true,
                                contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                filled: true,
                                fillColor: tokens.canvasBg,
                                border: OutlineInputBorder(
                                  borderRadius: BorderRadius.circular(4),
                                  borderSide: BorderSide(color: tokens.borderSubtle),
                                ),
                              ),
                            ),
                            const SizedBox(height: 10),
                            Text(
                              'Location (Parent Folder)',
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontSize: 11.5,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                            const SizedBox(height: 4),
                            Row(
                              children: <Widget>[
                                Expanded(
                                  child: TextField(
                                    key: const Key('mach_new_project_location'),
                                    controller: _parentDirController,
                                    onChanged: (_) => setState(() {}),
                                    style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                                    decoration: InputDecoration(
                                      isDense: true,
                                      contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                      filled: true,
                                      fillColor: tokens.canvasBg,
                                      border: OutlineInputBorder(
                                        borderRadius: BorderRadius.circular(4),
                                        borderSide: BorderSide(color: tokens.borderSubtle),
                                      ),
                                    ),
                                  ),
                                ),
                                const SizedBox(width: 6),
                                OutlinedButton(
                                  key: const Key('mach_new_project_browse_btn'),
                                  onPressed: () async {
                                    final FolderPickerResult? picked =
                                        await showDialog<FolderPickerResult>(
                                      context: context,
                                      builder: (BuildContext ctx) => FolderPickerDialog(
                                        client: widget.client,
                                        initialDir: _parentDirController.text.trim(),
                                        title: 'Choose Parent Folder',
                                        confirmLabel: 'Select Folder',
                                        allowNewWindow: false,
                                      ),
                                    );
                                    if (picked != null && mounted) {
                                      setState(() => _parentDirController.text = picked.path);
                                    }
                                  },
                                  style: OutlinedButton.styleFrom(
                                    foregroundColor: tokens.textPrimary,
                                    side: BorderSide(color: tokens.borderSubtle),
                                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                                    minimumSize: Size.zero,
                                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                  ),
                                  child: const Text('Browse…', style: TextStyle(fontSize: 11.5)),
                                ),
                              ],
                            ),
                            const SizedBox(height: 4),
                            Text(
                              'Project will be created at: $fullTargetPath',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                color: tokens.textSecondary,
                                fontSize: 10.5,
                                fontFamily: kMachCodeFontFamily,
                              ),
                            ),
                            if (_showsGoModule) ...<Widget>[
                              const SizedBox(height: 10),
                              Text(
                                'Go Module Path',
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontSize: 11.5,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              const SizedBox(height: 4),
                              TextField(
                                key: const Key('mach_new_project_module'),
                                controller: _moduleController,
                                onChanged: (_) => _moduleCustomized = true,
                                style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                                decoration: InputDecoration(
                                  isDense: true,
                                  contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                  filled: true,
                                  fillColor: tokens.canvasBg,
                                  border: OutlineInputBorder(
                                    borderRadius: BorderRadius.circular(4),
                                    borderSide: BorderSide(color: tokens.borderSubtle),
                                  ),
                                ),
                              ),
                            ],
                            if (_showsJavaPackage) ...<Widget>[
                              const SizedBox(height: 10),
                              Text(
                                'Java Package',
                                style: TextStyle(
                                  color: tokens.textPrimary,
                                  fontSize: 11.5,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              const SizedBox(height: 4),
                              TextField(
                                key: const Key('mach_new_project_java_package'),
                                controller: _javaPackageController,
                                onChanged: (_) => _javaPackageCustomized = true,
                                style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                                decoration: InputDecoration(
                                  isDense: true,
                                  contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                                  filled: true,
                                  fillColor: tokens.canvasBg,
                                  border: OutlineInputBorder(
                                    borderRadius: BorderRadius.circular(4),
                                    borderSide: BorderSide(color: tokens.borderSubtle),
                                  ),
                                ),
                              ),
                            ],
                            if (_showsFlutterPlatforms) ...<Widget>[
                              const SizedBox(height: 10),
                              Row(
                                children: <Widget>[
                                  Expanded(
                                    child: Text(
                                      'Flutter Target Platforms',
                                      style: TextStyle(
                                        color: tokens.textPrimary,
                                        fontSize: 11.5,
                                        fontWeight: FontWeight.w600,
                                      ),
                                    ),
                                  ),
                                  InkWell(
                                    onTap: () => setState(() {
                                      _selectedPlatforms
                                        ..clear()
                                        ..addAll(const <String>[
                                          'linux',
                                          'macos',
                                          'windows',
                                          'android',
                                          'ios',
                                          'web',
                                        ]);
                                    }),
                                    child: Padding(
                                      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                                      child: Text(
                                        'All',
                                        style: TextStyle(color: tokens.accent, fontSize: 10.5),
                                      ),
                                    ),
                                  ),
                                  InkWell(
                                    onTap: () => setState(() {
                                      _selectedPlatforms
                                        ..clear()
                                        ..addAll(const <String>['linux', 'macos', 'windows']);
                                    }),
                                    child: Padding(
                                      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                                      child: Text(
                                        'Desktop',
                                        style: TextStyle(color: tokens.accent, fontSize: 10.5),
                                      ),
                                    ),
                                  ),
                                  InkWell(
                                    onTap: () => setState(() {
                                      _selectedPlatforms
                                        ..clear()
                                        ..addAll(const <String>['android', 'ios']);
                                    }),
                                    child: Padding(
                                      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                                      child: Text(
                                        'Mobile',
                                        style: TextStyle(color: tokens.accent, fontSize: 10.5),
                                      ),
                                    ),
                                  ),
                                ],
                              ),
                              const SizedBox(height: 6),
                              Wrap(
                                spacing: 10,
                                runSpacing: 4,
                                children: _flutterPlatformOptions.map(((String, String) opt) {
                                  final String id = opt.$1;
                                  final String label = opt.$2;
                                  final bool checked = _selectedPlatforms.contains(id);
                                  return InkWell(
                                    key: Key('mach_flutter_platform_$id'),
                                    borderRadius: BorderRadius.circular(4),
                                    onTap: () => setState(() {
                                      if (checked) {
                                        _selectedPlatforms.remove(id);
                                      } else {
                                        _selectedPlatforms.add(id);
                                      }
                                    }),
                                    child: Padding(
                                      padding: const EdgeInsets.symmetric(horizontal: 2, vertical: 2),
                                      child: Row(
                                        mainAxisSize: MainAxisSize.min,
                                        children: <Widget>[
                                          SizedBox(
                                            width: 16,
                                            height: 16,
                                            child: Checkbox(
                                              value: checked,
                                              activeColor: tokens.accent,
                                              checkColor: tokens.canvasBg,
                                              side: BorderSide(color: tokens.borderSubtle),
                                              onChanged: (bool? v) => setState(() {
                                                if (v == true) {
                                                  _selectedPlatforms.add(id);
                                                } else {
                                                  _selectedPlatforms.remove(id);
                                                }
                                              }),
                                            ),
                                          ),
                                          const SizedBox(width: 5),
                                          Text(
                                            label,
                                            style: TextStyle(
                                              color: tokens.textPrimary,
                                              fontSize: 11.5,
                                            ),
                                          ),
                                        ],
                                      ),
                                    ),
                                  );
                                }).toList(growable: false),
                              ),
                            ],
                            if (previewFiles.isNotEmpty) ...<Widget>[
                              const SizedBox(height: 10),
                              Text(
                                'Starter Files',
                                style: TextStyle(
                                  color: tokens.textSecondary,
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              const SizedBox(height: 4),
                              Wrap(
                                spacing: 5,
                                runSpacing: 4,
                                children: <String>[
                                  ...previewFiles,
                                  if (_showsFlutterPlatforms)
                                    ..._orderedSelectedPlatforms.map(
                                      (String p) => _selectedTemplateId == 'polyglot-fullstack'
                                          ? 'frontend/$p/'
                                          : '$p/',
                                    ),
                                ]
                                    .map((String f) => Container(
                                          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                                          decoration: BoxDecoration(
                                            color: tokens.foldBadgeBg,
                                            borderRadius: BorderRadius.circular(3),
                                            border: Border.all(color: tokens.borderSubtle),
                                          ),
                                          child: Text(
                                            f,
                                            style: TextStyle(
                                              color: tokens.textSecondary,
                                              fontSize: 10.5,
                                              fontFamily: kMachCodeFontFamily,
                                            ),
                                          ),
                                        ))
                                    .toList(growable: false),
                              ),
                            ],
                            const SizedBox(height: 10),
                            InkWell(
                              borderRadius: BorderRadius.circular(4),
                              onTap: () => setState(() => _initGit = !_initGit),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(vertical: 2),
                                child: Row(
                                  mainAxisSize: MainAxisSize.min,
                                  children: <Widget>[
                                    SizedBox(
                                      width: 18,
                                      height: 18,
                                      child: Checkbox(
                                        value: _initGit,
                                        activeColor: tokens.accent,
                                        checkColor: tokens.canvasBg,
                                        side: BorderSide(color: tokens.borderSubtle),
                                        onChanged: (bool? v) =>
                                            setState(() => _initGit = v ?? true),
                                      ),
                                    ),
                                    const SizedBox(width: 8),
                                    Flexible(
                                      child: Text(
                                        'Initialize Git repository (branch: main)',
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: tokens.textPrimary,
                                          fontSize: 11.5,
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                            if (_error.isNotEmpty) ...<Widget>[
                              const SizedBox(height: 8),
                              Text(
                                _error,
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
              const SizedBox(height: 10),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 8),
              Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: <Widget>[
                  TextButton(
                    onPressed: _creating ? null : () => Navigator.of(context).pop(),
                    child: const Text('Cancel'),
                  ),
                  const SizedBox(width: 8),
                  ElevatedButton.icon(
                    key: const Key('mach_new_project_create_btn'),
                    onPressed: _creating ? null : _createProject,
                    style: ElevatedButton.styleFrom(
                      backgroundColor: tokens.accent,
                      foregroundColor: tokens.canvasBg,
                      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
                    ),
                    icon: const Icon(Icons.add, size: 16),
                    label: Text(_creating ? 'Creating…' : 'Create Project'),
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

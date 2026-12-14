import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'folder_picker_dialog.dart';
import 'welcome_screen.dart';

/// Typed Settings UI dialog (`Ctrl+Alt+S`) exposing Mach's Appearance, Editor,
/// Workflow preferences, and an IntelliJ-style **SDKs & Build Tools** manager
/// (`JAVA_HOME`, Gradle, Maven, Go, Flutter) with system Browse and one-click
/// Mach-managed downloads (`~/.mach/tools`).
class MachSettingsDialog extends StatefulWidget {
  const MachSettingsDialog({
    super.key,
    required this.client,
    required this.initialPrefs,
    this.initialSection = 'general',
    this.onCheckForUpdates,
  });

  final MachEngineClient client;
  final Map<String, dynamic> initialPrefs;
  final String initialSection;
  final VoidCallback? onCheckForUpdates;

  @override
  State<MachSettingsDialog> createState() => _MachSettingsDialogState();
}

class _MachSettingsDialogState extends State<MachSettingsDialog> {
  static const List<(String, String)> _themes = <(String, String)>[
    ('islands-dark', 'Islands Dark'),
    ('darcula', 'Darcula'),
    ('islands-light', 'Islands Light'),
    ('high-contrast', 'High Contrast'),
  ];

  static const List<(String, String)> _locales = <(String, String)>[
    ('en', 'English (en)'),
    ('es', 'Español (es)'),
    ('de', 'Deutsch (de)'),
    ('ja', '日本語 (ja)'),
    ('zh-Hans', '简体中文 (zh-Hans)'),
  ];

  late String _activeSection;
  late String _theme;
  late int _uiFontSize;
  late double _uiZoom;
  late int _editorFontSize;
  late bool _fontLigatures;
  late int _tabSize;
  late int _softWrapColumn;
  late bool _formatOnSave;
  late bool _autoSave;
  late bool _hotReloadOnSave;
  late bool _checkForUpdates;
  late int _historyMaxDepth;
  late int _viewportMaxLines;
  late bool _vimMode;
  late String _locale;

  late final TextEditingController _javaHomeCtrl;
  late final TextEditingController _gradlePathCtrl;
  late final TextEditingController _mavenPathCtrl;
  late final TextEditingController _goPathCtrl;
  late final TextEditingController _flutterPathCtrl;

  String _managedToolsDir = '';
  List<Map<String, dynamic>> _toolchains = const <Map<String, dynamic>>[];
  bool _loadingToolchains = false;
  String? _installingTool;
  String? _toolchainNotice;
  bool _toolchainNoticeIsError = false;

  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _activeSection = widget.initialSection == 'sdks' ? 'sdks' : 'general';
    final Map<String, dynamic> p = widget.initialPrefs;
    _theme = (p['theme'] as String?) ?? 'islands-dark';
    if (!_themes.any(((String, String) t) => t.$1 == _theme)) {
      _theme = 'islands-dark';
    }
    _uiFontSize = ((p['uiFontSize'] as num?)?.toInt() ?? 14).clamp(10, 24);
    _uiZoom = ((p['uiZoom'] as num?)?.toDouble() ?? 1.35).clamp(0.8, 2.2);
    _editorFontSize = ((p['editorFontSize'] as num?)?.toInt() ?? 14).clamp(10, 32);
    _fontLigatures = (p['fontLigatures'] as bool?) ?? false;
    _tabSize = ((p['tabSize'] as num?)?.toInt() ?? 4).clamp(1, 8);
    final int sw = (p['softWrapColumn'] as num?)?.toInt() ?? 0;
    _softWrapColumn = sw == 0 ? 0 : sw.clamp(40, 240);
    _formatOnSave = (p['formatOnSave'] as bool?) ?? true;
    _autoSave = (p['autoSave'] as bool?) ?? true;
    _hotReloadOnSave = (p['hotReloadOnSave'] as bool?) ?? true;
    _checkForUpdates = (p['checkForUpdates'] as bool?) ?? true;
    _historyMaxDepth = ((p['historyMaxDepth'] as num?)?.toInt() ?? 500).clamp(10, 5000);
    _viewportMaxLines = ((p['viewportMaxLines'] as num?)?.toInt() ?? 80).clamp(20, 500);
    _vimMode = (p['vimMode'] as bool?) ?? false;
    _locale = (p['locale'] as String?) ?? 'en';
    if (!_locales.any(((String, String) l) => l.$1 == _locale)) {
      _locale = 'en';
    }

    _javaHomeCtrl = TextEditingController(text: (p['javaHome'] as String?) ?? '');
    _gradlePathCtrl = TextEditingController(text: (p['gradlePath'] as String?) ?? '');
    _mavenPathCtrl = TextEditingController(text: (p['mavenPath'] as String?) ?? '');
    _goPathCtrl = TextEditingController(text: (p['goPath'] as String?) ?? '');
    _flutterPathCtrl = TextEditingController(text: (p['flutterPath'] as String?) ?? '');

    _refreshToolchains();
  }

  @override
  void dispose() {
    _javaHomeCtrl.dispose();
    _gradlePathCtrl.dispose();
    _mavenPathCtrl.dispose();
    _goPathCtrl.dispose();
    _flutterPathCtrl.dispose();
    super.dispose();
  }

  TextEditingController _controllerForTool(String id) {
    switch (id) {
      case 'java':
        return _javaHomeCtrl;
      case 'gradle':
        return _gradlePathCtrl;
      case 'maven':
        return _mavenPathCtrl;
      case 'go':
        return _goPathCtrl;
      case 'flutter':
        return _flutterPathCtrl;
      default:
        return _gradlePathCtrl;
    }
  }

  Key _fieldKeyForTool(String id) {
    switch (id) {
      case 'java':
        return const Key('mach_settings_java_home');
      case 'gradle':
        return const Key('mach_settings_gradle_path');
      case 'maven':
        return const Key('mach_settings_maven_path');
      case 'go':
        return const Key('mach_settings_go_path');
      case 'flutter':
        return const Key('mach_settings_flutter_path');
      default:
        return Key('mach_settings_tool_$id');
    }
  }

  Future<void> _refreshToolchains() async {
    setState(() => _loadingToolchains = true);
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'toolchains.inspect',
        const <String, dynamic>{},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final List<Map<String, dynamic>> list = (raw['toolchains'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
        setState(() {
          _managedToolsDir = (raw['managedDir'] as String?) ?? '';
          _toolchains = list;
          _loadingToolchains = false;
        });
      } else {
        setState(() => _loadingToolchains = false);
      }
    } catch (_) {
      if (mounted) {
        setState(() => _loadingToolchains = false);
      }
    }
  }

  Future<void> _browseToolPath(String id, String label) async {
    final TextEditingController ctrl = _controllerForTool(id);
    final FolderPickerResult? picked = await showDialog<FolderPickerResult>(
      context: context,
      builder: (BuildContext ctx) => FolderPickerDialog(
        client: widget.client,
        initialDir: ctrl.text.trim().isNotEmpty ? ctrl.text.trim() : null,
        title: 'Select $label Directory',
        confirmLabel: 'Select Folder',
        allowNewWindow: false,
      ),
    );
    if (picked == null || picked.path.trim().isEmpty || !mounted) return;
    setState(() {
      ctrl.text = picked.path.trim();
      _toolchainNotice = 'Selected $label path: ${picked.path.trim()} — click Apply & Save to activate.';
      _toolchainNoticeIsError = false;
    });
  }

  Future<void> _downloadManagedTool(String toolId, String label) async {
    setState(() {
      _installingTool = toolId;
      _toolchainNotice = 'Downloading & unpacking $label into Mach managed tools…';
      _toolchainNoticeIsError = false;
    });
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'toolchains.install',
        <String, dynamic>{'tool': toolId},
      );
      if (!mounted) return;
      if (raw is Map<String, dynamic>) {
        final Map<String, dynamic>? installed = raw['installed'] as Map<String, dynamic>?;
        final String homeDir = (installed?['homeDir'] as String?) ?? '';
        final String ver = (installed?['version'] as String?) ?? '';
        final bool already = installed?['alreadyInstalled'] == true;
        if (homeDir.isNotEmpty &&
            (toolId == 'java' ||
                toolId == 'gradle' ||
                toolId == 'maven' ||
                toolId == 'go' ||
                toolId == 'flutter')) {
          _controllerForTool(toolId).text = homeDir;
        }
        final List<Map<String, dynamic>> list = (raw['toolchains'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);
        setState(() {
          if (list.isNotEmpty) _toolchains = list;
          if (raw['managedDir'] is String) _managedToolsDir = raw['managedDir'] as String;
          _installingTool = null;
          _toolchainNotice = already
              ? '$label $ver is already installed and configured at $homeDir'
              : 'Installed & configured $label $ver at $homeDir';
          _toolchainNoticeIsError = false;
        });
      } else {
        setState(() => _installingTool = null);
        await _refreshToolchains();
      }
    } catch (err) {
      if (mounted) {
        setState(() {
          _installingTool = null;
          _toolchainNotice = 'Failed to install $label: ${err.toString().replaceFirst('Exception: ', '')}';
          _toolchainNoticeIsError = true;
        });
      }
    }
  }

  Future<void> _saveSettings() async {
    setState(() {
      _saving = true;
      _error = null;
    });
    final Map<String, dynamic> nextPrefs = <String, dynamic>{
      'theme': _theme,
      'uiFontSize': _uiFontSize,
      'uiZoom': (_uiZoom * 100).round() / 100.0,
      'editorFontSize': _editorFontSize,
      'fontLigatures': _fontLigatures,
      'tabSize': _tabSize,
      'softWrapColumn': _softWrapColumn,
      'formatOnSave': _formatOnSave,
      'autoSave': _autoSave,
      'hotReloadOnSave': _hotReloadOnSave,
      'checkForUpdates': _checkForUpdates,
      'historyMaxDepth': _historyMaxDepth,
      'viewportMaxLines': _viewportMaxLines,
      'vimMode': _vimMode,
      'locale': _locale,
      'goPath': _goPathCtrl.text.trim(),
      'flutterPath': _flutterPathCtrl.text.trim(),
      'javaHome': _javaHomeCtrl.text.trim(),
      'gradlePath': _gradlePathCtrl.text.trim(),
      'mavenPath': _mavenPathCtrl.text.trim(),
    };
    try {
      await widget.client.dispatchCommand('prefs.set', nextPrefs);
      if (!mounted) return;
      Navigator.of(context).pop(nextPrefs);
    } catch (err) {
      if (mounted) {
        setState(() {
          _error = err.toString();
          _saving = false;
        });
      }
    }
  }

  Widget _sectionHeader(MachTokens tokens, String title) {
    return Padding(
      padding: const EdgeInsets.only(top: 10, bottom: 6),
      child: Text(
        title,
        style: TextStyle(
          color: tokens.accent,
          fontSize: 11.5,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.4,
        ),
      ),
    );
  }

  Widget _stepperRow(
    MachTokens tokens, {
    required String label,
    required String valueLabel,
    required VoidCallback? onDec,
    required VoidCallback? onInc,
    Key? incKey,
  }) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        children: <Widget>[
          Expanded(
            child: Text(label, style: TextStyle(color: tokens.textPrimary, fontSize: 12.5)),
          ),
          IconButton(
            style: IconButton.styleFrom(
              minimumSize: const Size(26, 26),
              padding: EdgeInsets.zero,
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            ),
            icon: Icon(Icons.remove, size: 15, color: tokens.textSecondary),
            onPressed: onDec,
          ),
          SizedBox(
            width: 68,
            child: Text(
              valueLabel,
              textAlign: TextAlign.center,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 12,
                fontWeight: FontWeight.w600,
              ),
            ),
          ),
          IconButton(
            key: incKey,
            style: IconButton.styleFrom(
              minimumSize: const Size(26, 26),
              padding: EdgeInsets.zero,
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            ),
            icon: Icon(Icons.add, size: 15, color: tokens.textSecondary),
            onPressed: onInc,
          ),
        ],
      ),
    );
  }

  Widget _navItem(
    MachTokens tokens, {
    required Key key,
    required String id,
    required IconData icon,
    required String label,
    bool showWarningDot = false,
  }) {
    final bool selected = _activeSection == id;
    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: InkWell(
        key: key,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        onTap: () => setState(() => _activeSection = id),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
          decoration: BoxDecoration(
            color: selected ? tokens.accent.withValues(alpha: 0.16) : Colors.transparent,
            borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
            border: Border.all(
              color: selected ? tokens.accent.withValues(alpha: 0.5) : Colors.transparent,
            ),
          ),
          child: Row(
            children: <Widget>[
              Icon(
                icon,
                size: 16,
                color: selected ? tokens.accent : tokens.textSecondary,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  label,
                  style: TextStyle(
                    color: selected ? tokens.textPrimary : tokens.textSecondary,
                    fontSize: 12,
                    fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                  ),
                ),
              ),
              if (showWarningDot)
                Container(
                  width: 7,
                  height: 7,
                  decoration: BoxDecoration(
                    color: tokens.errorRed,
                    shape: BoxShape.circle,
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildGeneralSection(MachTokens tokens) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        const MachBrandBanner(
          key: Key('mach_settings_brand_header'),
          title: 'Mach',
          version: kMachVersion,
          subtitle: 'Pure-Go Engine · 120 Hz Flutter Shell',
          logoSize: 38,
          fontSize: 19,
          padding: EdgeInsets.symmetric(horizontal: 16, vertical: 12),
          expand: true,
        ),
        const SizedBox(height: 8),
        _sectionHeader(tokens, 'APPEARANCE'),
        Row(
          children: <Widget>[
            Expanded(
              child: Text('Theme', style: TextStyle(color: tokens.textPrimary, fontSize: 12.5)),
            ),
            SizedBox(
              width: 210,
              child: DropdownButtonFormField<String>(
                key: const Key('mach_settings_theme_dropdown'),
                initialValue: _theme,
                dropdownColor: tokens.panelBg,
                isDense: true,
                isExpanded: true,
                style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                decoration: InputDecoration(
                  filled: true,
                  fillColor: tokens.canvasBg,
                  contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                  enabledBorder: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    borderSide: BorderSide(color: tokens.borderSubtle),
                  ),
                ),
                items: _themes
                    .map(
                      ((String, String) t) => DropdownMenuItem<String>(
                        value: t.$1,
                        child: Text(t.$2),
                      ),
                    )
                    .toList(growable: false),
                onChanged: (String? v) {
                  if (v != null) setState(() => _theme = v);
                },
              ),
            ),
          ],
        ),
        const SizedBox(height: 8),
        Row(
          children: <Widget>[
            Expanded(
              child: Text(
                'Language / Locale',
                style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
              ),
            ),
            SizedBox(
              width: 210,
              child: DropdownButtonFormField<String>(
                key: const Key('mach_settings_locale_dropdown'),
                initialValue: _locale,
                dropdownColor: tokens.panelBg,
                isDense: true,
                isExpanded: true,
                style: TextStyle(color: tokens.textPrimary, fontSize: 12),
                decoration: InputDecoration(
                  filled: true,
                  fillColor: tokens.canvasBg,
                  contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                  enabledBorder: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    borderSide: BorderSide(color: tokens.borderSubtle),
                  ),
                ),
                items: _locales
                    .map(
                      ((String, String) l) => DropdownMenuItem<String>(
                        value: l.$1,
                        child: Text(l.$2),
                      ),
                    )
                    .toList(growable: false),
                onChanged: (String? v) {
                  if (v != null) setState(() => _locale = v);
                },
              ),
            ),
          ],
        ),
        const SizedBox(height: 6),
        Row(
          children: <Widget>[
            Text(
              'UI Zoom (${(_uiZoom * 100).round()}%)',
              style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
            ),
            Expanded(
              child: Slider(
                value: _uiZoom,
                min: 0.8,
                max: 2.2,
                divisions: 28,
                activeColor: tokens.accent,
                onChanged: (double v) => setState(() => _uiZoom = v),
              ),
            ),
          ],
        ),
        _stepperRow(
          tokens,
          label: 'UI Font Size',
          valueLabel: '$_uiFontSize pt',
          onDec: _uiFontSize > 10 ? () => setState(() => _uiFontSize--) : null,
          onInc: _uiFontSize < 24 ? () => setState(() => _uiFontSize++) : null,
        ),
        _sectionHeader(tokens, 'EDITOR'),
        _stepperRow(
          tokens,
          label: 'Editor Font Size',
          valueLabel: '$_editorFontSize pt',
          onDec: _editorFontSize > 10 ? () => setState(() => _editorFontSize--) : null,
          onInc: _editorFontSize < 32 ? () => setState(() => _editorFontSize++) : null,
          incKey: const Key('mach_settings_editor_font_inc'),
        ),
        SwitchListTile(
          key: const Key('mach_settings_ligatures_switch'),
          dense: true,
          contentPadding: EdgeInsets.zero,
          activeThumbColor: tokens.accent,
          title: Text(
            'Enable Font Ligatures',
            style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
          ),
          subtitle: Text(
            'Combine multi-character operators such as !=, ->, and <= into single glyphs',
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
          value: _fontLigatures,
          onChanged: (bool v) => setState(() => _fontLigatures = v),
        ),
        _stepperRow(
          tokens,
          label: 'Tab Size',
          valueLabel: '$_tabSize spaces',
          onDec: _tabSize > 1 ? () => setState(() => _tabSize--) : null,
          onInc: _tabSize < 8 ? () => setState(() => _tabSize++) : null,
          incKey: const Key('mach_settings_tab_size_inc'),
        ),
        _stepperRow(
          tokens,
          label: 'Soft Wrap Column',
          valueLabel: _softWrapColumn == 0 ? 'Off' : '$_softWrapColumn col',
          onDec: _softWrapColumn == 0
              ? null
              : () => setState(
                    () => _softWrapColumn =
                        _softWrapColumn <= 40 ? 0 : (_softWrapColumn - 20).clamp(40, 240),
                  ),
          onInc: _softWrapColumn >= 240
              ? null
              : () => setState(
                    () => _softWrapColumn =
                        _softWrapColumn == 0 ? 100 : (_softWrapColumn + 20).clamp(40, 240),
                  ),
        ),
        SwitchListTile(
          key: const Key('mach_settings_format_on_save_switch'),
          dense: true,
          contentPadding: EdgeInsets.zero,
          activeThumbColor: tokens.accent,
          title: Text(
            'Format & Organize Imports on Save',
            style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
          ),
          subtitle: Text(
            'Formats Go & Java buffers and cleans up unused / missing imports on Ctrl+S',
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
          value: _formatOnSave,
          onChanged: (bool v) => setState(() => _formatOnSave = v),
        ),
        SwitchListTile(
          key: const Key('mach_settings_vim_switch'),
          dense: true,
          contentPadding: EdgeInsets.zero,
          activeThumbColor: tokens.accent,
          title: Text(
            'Vim Modal Editing',
            style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
          ),
          value: _vimMode,
          onChanged: (bool v) => setState(() => _vimMode = v),
        ),
        _sectionHeader(tokens, 'WORKFLOW & ENGINE'),
        SwitchListTile(
          key: const Key('mach_settings_autosave_switch'),
          dense: true,
          contentPadding: EdgeInsets.zero,
          activeThumbColor: tokens.accent,
          title: Text(
            'Auto-Save Files & Keep Edit History',
            style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
          ),
          subtitle: Text(
            'Saves dirty buffers on idle pause, tab switch/close, and exit (stored in Local History)',
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
          value: _autoSave,
          onChanged: (bool v) => setState(() => _autoSave = v),
        ),
        SwitchListTile(
          dense: true,
          contentPadding: EdgeInsets.zero,
          activeThumbColor: tokens.accent,
          title: Text(
            'Flutter Stateful Hot Reload on Save',
            style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
          ),
          value: _hotReloadOnSave,
          onChanged: (bool v) => setState(() => _hotReloadOnSave = v),
        ),
        SwitchListTile(
          key: const Key('mach_settings_check_updates_switch'),
          dense: true,
          contentPadding: EdgeInsets.zero,
          activeThumbColor: tokens.accent,
          title: Text(
            'Check for Mach IDE Updates on Startup',
            style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
          ),
          subtitle: Text(
            'Non-blocking check against GitHub Releases for newer installers',
            style: TextStyle(color: tokens.textSecondary, fontSize: 11),
          ),
          value: _checkForUpdates,
          onChanged: (bool v) => setState(() => _checkForUpdates = v),
        ),
        if (widget.onCheckForUpdates != null)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Align(
              alignment: Alignment.centerLeft,
              child: OutlinedButton.icon(
                key: const Key('mach_settings_check_updates_now_btn'),
                onPressed: () {
                  Navigator.of(context).pop();
                  widget.onCheckForUpdates!.call();
                },
                style: OutlinedButton.styleFrom(
                  foregroundColor: tokens.accent,
                  side: BorderSide(color: tokens.borderSubtle),
                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                ),
                icon: const Icon(Icons.system_update_alt, size: 14),
                label: const Text('Check for Updates Now…', style: TextStyle(fontSize: 12)),
              ),
            ),
          ),
        _stepperRow(
          tokens,
          label: 'Undo History Depth',
          valueLabel: '$_historyMaxDepth',
          onDec: _historyMaxDepth > 50
              ? () => setState(() => _historyMaxDepth = (_historyMaxDepth - 100).clamp(10, 5000))
              : null,
          onInc: _historyMaxDepth < 5000
              ? () => setState(() => _historyMaxDepth = (_historyMaxDepth + 100).clamp(10, 5000))
              : null,
        ),
        _stepperRow(
          tokens,
          label: 'Viewport Max Lines',
          valueLabel: '$_viewportMaxLines',
          onDec: _viewportMaxLines > 20
              ? () => setState(() => _viewportMaxLines = (_viewportMaxLines - 20).clamp(20, 500))
              : null,
          onInc: _viewportMaxLines < 500
              ? () => setState(() => _viewportMaxLines = (_viewportMaxLines + 20).clamp(20, 500))
              : null,
        ),
      ],
    );
  }

  List<Map<String, dynamic>> get _effectiveToolchains {
    if (_toolchains.isNotEmpty) return _toolchains;
    return <Map<String, dynamic>>[
      <String, dynamic>{
        'id': 'java',
        'label': 'Java JDK (JAVA_HOME)',
        'found': false,
        'source': 'missing',
        'canDownload': true,
        'downloadLabel': 'Download JDK 21',
      },
      <String, dynamic>{
        'id': 'gradle',
        'label': 'Gradle',
        'found': false,
        'source': 'missing',
        'canDownload': true,
        'downloadLabel': 'Download Gradle 8.12.1',
      },
      <String, dynamic>{
        'id': 'maven',
        'label': 'Maven',
        'found': false,
        'source': 'missing',
        'canDownload': true,
        'downloadLabel': 'Download Maven 3.9.9',
      },
      <String, dynamic>{
        'id': 'go',
        'label': 'Go SDK',
        'found': false,
        'source': 'missing',
        'canDownload': false,
      },
      <String, dynamic>{
        'id': 'flutter',
        'label': 'Flutter SDK',
        'found': false,
        'source': 'missing',
        'canDownload': false,
      },
      <String, dynamic>{
        'id': 'jdtls',
        'label': 'Java Language Server (jdtls)',
        'found': false,
        'source': 'missing',
        'canDownload': true,
        'downloadLabel': 'Download jdtls 1.43',
      },
      <String, dynamic>{
        'id': 'gopls',
        'label': 'Go Language Server (gopls)',
        'found': false,
        'source': 'missing',
        'canDownload': true,
        'downloadLabel': 'Install gopls',
      },
      <String, dynamic>{
        'id': 'dlv',
        'label': 'Go Debugger (Delve / dlv)',
        'found': false,
        'source': 'missing',
        'canDownload': true,
        'downloadLabel': 'Install Delve (dlv)',
      },
    ];
  }

  static const Set<String> _languageServerToolIds = <String>{'jdtls', 'gopls', 'dlv'};

  Widget _buildSDKsSection(MachTokens tokens) {
    final List<Map<String, dynamic>> items = _effectiveToolchains;
    final List<Map<String, dynamic>> sdkItems = items
        .where((Map<String, dynamic> tc) => !_languageServerToolIds.contains(tc['id']))
        .toList(growable: false);
    final List<Map<String, dynamic>> lspItems = items
        .where((Map<String, dynamic> tc) => _languageServerToolIds.contains(tc['id']))
        .toList(growable: false);
    return Column(
      key: const Key('mach_settings_sdks_section'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        Row(
          children: <Widget>[
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    'SDKs & BUILD TOOLS',
                    style: TextStyle(
                      color: tokens.accent,
                      fontSize: 11.5,
                      fontWeight: FontWeight.w700,
                      letterSpacing: 0.4,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    'Point to an existing installation or download a Mach-managed copy'
                    '${_managedToolsDir.isNotEmpty ? ' ($_managedToolsDir)' : ''}.',
                    style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 8),
            OutlinedButton.icon(
              key: const Key('mach_settings_rescan_sdks_btn'),
              style: OutlinedButton.styleFrom(
                foregroundColor: tokens.textPrimary,
                side: BorderSide(color: tokens.borderSubtle),
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                minimumSize: const Size(0, 28),
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
              onPressed: _loadingToolchains || _installingTool != null ? null : _refreshToolchains,
              icon: _loadingToolchains
                  ? SizedBox(
                      width: 12,
                      height: 12,
                      child: CircularProgressIndicator(strokeWidth: 1.8, color: tokens.accent),
                    )
                  : Icon(Icons.refresh, size: 14, color: tokens.textSecondary),
              label: const Text('Re-scan', style: TextStyle(fontSize: 11.5)),
            ),
          ],
        ),
        if (_toolchainNotice != null) ...<Widget>[
          const SizedBox(height: 8),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
            decoration: BoxDecoration(
              color: (_toolchainNoticeIsError ? tokens.errorRed : tokens.runGreen).withValues(alpha: 0.12),
              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
              border: Border.all(
                color: (_toolchainNoticeIsError ? tokens.errorRed : tokens.runGreen).withValues(alpha: 0.45),
              ),
            ),
            child: Row(
              children: <Widget>[
                Icon(
                  _toolchainNoticeIsError ? Icons.error_outline : Icons.check_circle_outline,
                  size: 14,
                  color: _toolchainNoticeIsError ? tokens.errorRed : tokens.runGreen,
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    _toolchainNotice!,
                    style: TextStyle(color: tokens.textPrimary, fontSize: 11.5),
                  ),
                ),
              ],
            ),
          ),
        ],
        const SizedBox(height: 10),
        for (final Map<String, dynamic> tc in sdkItems) _buildToolchainCard(tokens, tc),
        if (lspItems.isNotEmpty) ...<Widget>[
          const SizedBox(height: 6),
          Text(
            'LANGUAGE SERVERS & DEBUGGERS',
            key: const Key('mach_settings_lsp_section_header'),
            style: TextStyle(
              color: tokens.accent,
              fontSize: 11.5,
              fontWeight: FontWeight.w700,
              letterSpacing: 0.4,
            ),
          ),
          const SizedBox(height: 6),
          for (final Map<String, dynamic> tc in lspItems)
            _buildToolchainCard(tokens, tc, managedInstallOnly: true),
        ],
      ],
    );
  }

  Widget _buildToolchainCard(
    MachTokens tokens,
    Map<String, dynamic> tc, {
    bool managedInstallOnly = false,
  }) {
    final String id = (tc['id'] as String?) ?? '';
    final String label = (tc['label'] as String?) ?? id;
    final bool found = tc['found'] == true;
    final String source = (tc['source'] as String?) ?? (found ? 'system' : 'missing');
    final String version = (tc['version'] as String?) ?? '';
    final String resolved = (tc['resolvedPath'] as String?) ?? '';
    final bool canDownload = tc['canDownload'] == true;
    final String downloadLabel = (tc['downloadLabel'] as String?) ?? 'Download';
    final bool isInstallingThis = _installingTool == id;
    final TextEditingController? ctrl = managedInstallOnly ? null : _controllerForTool(id);

    final Color statusColor = found ? tokens.runGreen : tokens.errorRed;
    final String statusText = found
        ? '${version.isNotEmpty ? version : 'Found'} · $source'
        : 'Not found';

    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: tokens.canvasBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Row(
            children: <Widget>[
              Expanded(
                child: Text(
                  label,
                  style: TextStyle(
                    color: tokens.textPrimary,
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                decoration: BoxDecoration(
                  color: statusColor.withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: statusColor.withValues(alpha: 0.45)),
                ),
                child: Text(
                  statusText,
                  style: TextStyle(
                    color: statusColor,
                    fontSize: 10.5,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Row(
            children: <Widget>[
              if (!managedInstallOnly && ctrl != null) ...<Widget>[
                Expanded(
                  child: TextField(
                    key: _fieldKeyForTool(id),
                    controller: ctrl,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 11.5,
                    ),
                    decoration: InputDecoration(
                      isDense: true,
                      filled: true,
                      fillColor: tokens.panelBg,
                      hintText: resolved.isNotEmpty
                          ? 'Auto-detected: $resolved'
                          : 'Auto-detect from PATH or enter home / binary path',
                      hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 11),
                      contentPadding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
                      enabledBorder: OutlineInputBorder(
                        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                        borderSide: BorderSide(color: tokens.borderSubtle),
                      ),
                      focusedBorder: OutlineInputBorder(
                        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                        borderSide: BorderSide(color: tokens.accent),
                      ),
                      suffixIcon: ctrl.text.isNotEmpty
                          ? IconButton(
                              tooltip: 'Clear custom path (auto-detect)',
                              icon: Icon(Icons.close, size: 13, color: tokens.textSecondary),
                              onPressed: () => setState(() => ctrl.clear()),
                            )
                          : null,
                    ),
                    onChanged: (_) => setState(() {}),
                  ),
                ),
                const SizedBox(width: 6),
                OutlinedButton(
                  key: Key('mach_settings_browse_${id}_btn'),
                  style: OutlinedButton.styleFrom(
                    foregroundColor: tokens.textPrimary,
                    side: BorderSide(color: tokens.borderSubtle),
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                    minimumSize: const Size(0, 30),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  onPressed: _installingTool != null ? null : () => _browseToolPath(id, label),
                  child: const Text('Browse…', style: TextStyle(fontSize: 11.5)),
                ),
              ] else
                Expanded(
                  child: Text(
                    resolved.isNotEmpty
                        ? resolved
                        : 'Not installed yet — click to install into Mach managed tools',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.textSecondary,
                      fontFamily: kMachCodeFontFamily,
                      fontSize: 11,
                    ),
                  ),
                ),
              if (canDownload) ...<Widget>[
                const SizedBox(width: 6),
                ElevatedButton.icon(
                  key: Key('mach_settings_download_${id}_btn'),
                  style: ElevatedButton.styleFrom(
                    backgroundColor: tokens.accent,
                    foregroundColor: tokens.canvasBg,
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                    minimumSize: const Size(0, 30),
                    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  ),
                  onPressed: _installingTool != null ? null : () => _downloadManagedTool(id, label),
                  icon: isInstallingThis
                      ? SizedBox(
                          width: 12,
                          height: 12,
                          child: CircularProgressIndicator(strokeWidth: 1.8, color: tokens.canvasBg),
                        )
                      : const Icon(Icons.download_outlined, size: 14),
                  label: Text(
                    isInstallingThis ? 'Downloading…' : downloadLabel,
                    style: const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600),
                  ),
                ),
              ],
            ],
          ),
          if (resolved.isNotEmpty) ...<Widget>[
            const SizedBox(height: 4),
            Text(
              'Active executable: $resolved',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: tokens.textSecondary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 10.5,
              ),
            ),
          ],
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final bool hasMissingBuildTool = _toolchains.any(
      (Map<String, dynamic> tc) =>
          (tc['id'] == 'gradle' || tc['id'] == 'java') && tc['found'] != true,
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
          Icon(Icons.settings_outlined, size: 18, color: tokens.accent),
          const SizedBox(width: 8),
          Text(
            'Settings',
            style: TextStyle(
              color: tokens.textPrimary,
              fontSize: 15,
              fontWeight: FontWeight.w600,
            ),
          ),
        ],
      ),
      content: SizedBox(
        width: 740,
        height: 500,
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            SizedBox(
              width: 172,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  _navItem(
                    tokens,
                    key: const Key('mach_settings_nav_general'),
                    id: 'general',
                    icon: Icons.tune_outlined,
                    label: 'General & Editor',
                  ),
                  _navItem(
                    tokens,
                    key: const Key('mach_settings_nav_sdks'),
                    id: 'sdks',
                    icon: Icons.build_circle_outlined,
                    label: 'SDKs & Build Tools',
                    showWarningDot: hasMissingBuildTool,
                  ),
                ],
              ),
            ),
            VerticalDivider(width: 20, thickness: 1, color: tokens.borderSubtle),
            Expanded(
              child: SingleChildScrollView(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: <Widget>[
                    if (_activeSection == 'sdks')
                      _buildSDKsSection(tokens)
                    else
                      _buildGeneralSection(tokens),
                    if (_error != null) ...<Widget>[
                      const SizedBox(height: 8),
                      Text(_error!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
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
          onPressed: _installingTool != null ? null : () => Navigator.of(context).pop(),
          child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
        ),
        ElevatedButton(
          key: const Key('mach_settings_save_btn'),
          style: ElevatedButton.styleFrom(
            backgroundColor: tokens.accent,
            foregroundColor: tokens.canvasBg,
          ),
          onPressed: _saving || _installingTool != null ? null : _saveSettings,
          child: const Text('Apply & Save'),
        ),
      ],
    );
  }
}

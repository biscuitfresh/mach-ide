import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'welcome_screen.dart';

/// Typed Settings UI dialog (`Ctrl+Alt+S`) exposing all 12 `session.Preferences`
/// fields via `prefs.get` / `prefs.set` with instant live application.
class MachSettingsDialog extends StatefulWidget {
  const MachSettingsDialog({
    super.key,
    required this.client,
    required this.initialPrefs,
  });

  final MachEngineClient client;
  final Map<String, dynamic> initialPrefs;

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

  late String _theme;
  late int _uiFontSize;
  late double _uiZoom;
  late int _editorFontSize;
  late int _tabSize;
  late int _softWrapColumn;
  late bool _formatOnSave;
  late bool _autoSave;
  late bool _hotReloadOnSave;
  late int _historyMaxDepth;
  late int _viewportMaxLines;
  late bool _vimMode;
  late String _locale;

  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    final Map<String, dynamic> p = widget.initialPrefs;
    _theme = (p['theme'] as String?) ?? 'islands-dark';
    if (!_themes.any(((String, String) t) => t.$1 == _theme)) {
      _theme = 'islands-dark';
    }
    _uiFontSize = ((p['uiFontSize'] as num?)?.toInt() ?? 13).clamp(10, 24);
    _uiZoom = ((p['uiZoom'] as num?)?.toDouble() ?? 1.35).clamp(0.8, 2.2);
    _editorFontSize = ((p['editorFontSize'] as num?)?.toInt() ?? 14).clamp(10, 32);
    _tabSize = ((p['tabSize'] as num?)?.toInt() ?? 4).clamp(1, 8);
    final int sw = (p['softWrapColumn'] as num?)?.toInt() ?? 0;
    _softWrapColumn = sw == 0 ? 0 : sw.clamp(40, 240);
    _formatOnSave = (p['formatOnSave'] as bool?) ?? true;
    _autoSave = (p['autoSave'] as bool?) ?? true;
    _hotReloadOnSave = (p['hotReloadOnSave'] as bool?) ?? true;
    _historyMaxDepth = ((p['historyMaxDepth'] as num?)?.toInt() ?? 500).clamp(10, 5000);
    _viewportMaxLines = ((p['viewportMaxLines'] as num?)?.toInt() ?? 80).clamp(20, 500);
    _vimMode = (p['vimMode'] as bool?) ?? false;
    _locale = (p['locale'] as String?) ?? 'en';
    if (!_locales.any(((String, String) l) => l.$1 == _locale)) {
      _locale = 'en';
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
      'tabSize': _tabSize,
      'softWrapColumn': _softWrapColumn,
      'formatOnSave': _formatOnSave,
      'autoSave': _autoSave,
      'hotReloadOnSave': _hotReloadOnSave,
      'historyMaxDepth': _historyMaxDepth,
      'viewportMaxLines': _viewportMaxLines,
      'vimMode': _vimMode,
      'locale': _locale,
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

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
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
        width: 560,
        height: 460,
        child: SingleChildScrollView(
          child: Column(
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
                  'Format & Organize Go Imports on Save',
                  style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                ),
                subtitle: Text(
                  'Runs gofmt and cleans up unused / missing stdlib imports on Ctrl+S',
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
              if (_error != null) ...<Widget>[
                const SizedBox(height: 8),
                Text(_error!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
              ],
            ],
          ),
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
        ),
        ElevatedButton(
          key: const Key('mach_settings_save_btn'),
          style: ElevatedButton.styleFrom(
            backgroundColor: tokens.accent,
            foregroundColor: tokens.canvasBg,
          ),
          onPressed: _saving ? null : _saveSettings,
          child: const Text('Apply & Save'),
        ),
      ],
    );
  }
}

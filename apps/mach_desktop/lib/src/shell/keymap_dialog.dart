import 'package:flutter/material.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Customizable IntelliJ / GoLand / VS Code / macOS / Eclipse Keymap Editor dialog (`M4`).
///
/// Mutates keymap state strictly via Engine commands (`keymap.setPreset` and
/// `keymap.setBinding`), persisting overrides to `<workspace>/.mach/keymap.json`.
class KeymapEditorDialog extends StatefulWidget {
  const KeymapEditorDialog({
    super.key,
    required this.client,
    required this.initialProfile,
    required this.onProfileChanged,
  });

  final MachEngineClient client;
  final KeymapProfileDto initialProfile;
  final ValueChanged<KeymapProfileDto> onProfileChanged;

  @override
  State<KeymapEditorDialog> createState() => _KeymapEditorDialogState();
}

class _KeymapEditorDialogState extends State<KeymapEditorDialog> {
  late KeymapProfileDto _profile;
  String? _statusError;

  static const List<(String, String)> _presets = <(String, String)>[
    ('intellij', 'IntelliJ / GoLand'),
    ('vscode', 'VS Code'),
    ('eclipse', 'Eclipse'),
    ('macos', 'macOS'),
  ];

  static const List<String> _quickShortcuts = <String>[
    'Ctrl+Alt+S',
    'Ctrl+Shift+P',
    'Ctrl+Shift+A',
    'Ctrl+Alt+M',
    'Ctrl+K',
    'Ctrl+Z',
    'Alt+2',
    'F5',
  ];

  @override
  void initState() {
    super.initState();
    _profile = widget.initialProfile;
  }

  Future<void> _selectPreset(String preset) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'keymap.setPreset',
        <String, dynamic>{'preset': preset},
      );
      if (raw is Map<String, dynamic> && mounted) {
        final KeymapProfileDto next = KeymapProfileDto.fromJson(raw);
        setState(() {
          _profile = next;
          _statusError = null;
        });
        widget.onProfileChanged(next);
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusError = 'Failed to set preset: $err');
      }
    }
  }

  Future<void> _setBinding(String actionId, String shortcut) async {
    try {
      final dynamic raw = await widget.client.dispatchCommand(
        'keymap.setBinding',
        <String, dynamic>{'actionId': actionId, 'shortcut': shortcut},
      );
      if (raw is Map<String, dynamic> && mounted) {
        final KeymapProfileDto next = KeymapProfileDto.fromJson(raw);
        setState(() {
          _profile = next;
          _statusError = null;
        });
        widget.onProfileChanged(next);
      }
    } catch (err) {
      if (mounted) {
        setState(() => _statusError = 'Failed to update binding: $err');
      }
    }
  }

  Future<void> _openRebindPicker(KeyBindingDto binding) async {
    final MachTokens tokens = MachTokens.of(context);
    final String? chosen = await showDialog<String>(
      context: context,
      builder: (BuildContext ctx) {
        return Dialog(
          backgroundColor: tokens.panelBg,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(tokens.cornerRadius),
            side: BorderSide(color: tokens.borderSubtle),
          ),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 360),
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Text(
                    'Rebind: ${binding.label}',
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontWeight: FontWeight.w600,
                      fontSize: 13,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    binding.actionId,
                    style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                  ),
                  const SizedBox(height: 10),
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: _quickShortcuts
                        .map(
                          (String sc) => OutlinedButton(
                            onPressed: () => Navigator.of(ctx).pop(sc),
                            style: OutlinedButton.styleFrom(
                              foregroundColor: tokens.textPrimary,
                              side: BorderSide(color: tokens.borderSubtle),
                              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                            ),
                            child: Text(sc, style: const TextStyle(fontSize: 11.5)),
                          ),
                        )
                        .toList(growable: false),
                  ),
                  const SizedBox(height: 12),
                  Row(
                    mainAxisAlignment: MainAxisAlignment.end,
                    children: <Widget>[
                      TextButton(
                        onPressed: () => Navigator.of(ctx).pop(''),
                        child: Text(
                          'Reset Default',
                          style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                        ),
                      ),
                      const SizedBox(width: 6),
                      TextButton(
                        onPressed: () => Navigator.of(ctx).pop(),
                        child: Text(
                          'Cancel',
                          style: TextStyle(color: tokens.accent, fontSize: 12),
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
    if (chosen != null) {
      await _setBinding(binding.actionId, chosen);
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Dialog(
      backgroundColor: tokens.panelBg,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
        side: BorderSide(color: tokens.borderSubtle),
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 640, maxHeight: 500),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              Row(
                children: <Widget>[
                  Icon(Icons.keyboard_outlined, size: 18, color: tokens.accent),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'Keymap Editor — Preset & Custom Shortcuts',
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
                    tooltip: 'Close Keymap Editor',
                    icon: Icon(Icons.close, size: 16, color: tokens.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 8,
                children: _presets.map(((String, String) entry) {
                  final (String presetId, String label) = entry;
                  final bool selected = _profile.preset == presetId;
                  return ChoiceChip(
                    label: Text(
                      label,
                      style: TextStyle(
                        color: selected ? tokens.textPrimary : tokens.textSecondary,
                        fontSize: 12,
                      ),
                    ),
                    selected: selected,
                    selectedColor: tokens.selectionBg,
                    backgroundColor: tokens.canvasBg,
                    side: BorderSide(color: selected ? tokens.accent : tokens.borderSubtle),
                    onSelected: (_) => _selectPreset(presetId),
                  );
                }).toList(growable: false),
              ),
              if (_profile.conflicts.isNotEmpty) ...<Widget>[
                const SizedBox(height: 8),
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: Border.all(color: tokens.errorRed),
                  ),
                  child: Text(
                    'Shortcut conflict: ${_profile.conflicts.map((KeymapConflictDto c) => "${c.shortcut} (${c.actionIds.join(', ')})").join(' · ')}',
                    style: TextStyle(color: tokens.errorRed, fontSize: 11.5),
                  ),
                ),
              ],
              if (_statusError != null) ...<Widget>[
                const SizedBox(height: 6),
                Text(
                  _statusError!,
                  style: TextStyle(color: tokens.errorRed, fontSize: 11.5),
                ),
              ],
              const SizedBox(height: 8),
              Divider(color: tokens.borderSubtle, height: 1),
              Expanded(
                child: ListView.builder(
                  itemCount: _profile.bindings.length,
                  itemBuilder: (BuildContext ctx, int idx) {
                    final KeyBindingDto b = _profile.bindings[idx];
                    return ListTile(
                      dense: true,
                      contentPadding: const EdgeInsets.symmetric(horizontal: 6),
                      title: Text(
                        b.label,
                        style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                      ),
                      subtitle: Text(
                        b.actionId,
                        style: TextStyle(color: tokens.textSecondary, fontSize: 11),
                      ),
                      trailing: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: <Widget>[
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                            decoration: BoxDecoration(
                              color: b.custom ? tokens.selectionBg : tokens.foldBadgeBg,
                              borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                              border: Border.all(
                                color: b.custom ? tokens.accent : tokens.borderSubtle,
                              ),
                            ),
                            child: Text(
                              b.shortcut,
                              style: TextStyle(
                                color: tokens.textPrimary,
                                fontFamily: kMachCodeFontFamily,
                                fontSize: 11,
                              ),
                            ),
                          ),
                          const SizedBox(width: 6),
                          TextButton(
                            onPressed: () => _openRebindPicker(b),
                            child: Text(
                              'Rebind',
                              style: TextStyle(color: tokens.accent, fontSize: 11.5),
                            ),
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

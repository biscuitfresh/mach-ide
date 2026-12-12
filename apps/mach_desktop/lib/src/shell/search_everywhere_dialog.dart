import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';
import 'shortcut_hint.dart';

sealed class SearchChoice {
  const SearchChoice(this.label, this.icon);
  final String label;
  final IconData icon;
}

class SearchAction extends SearchChoice {
  const SearchAction(this.id, super.label, super.icon, [this.shortcut = '']);
  final String id;
  final String shortcut;
}

class SearchLocation extends SearchChoice {
  SearchLocation(String name, this.path, this.line, this.kind)
    : super(name, kind == 'file' ? Icons.insert_drive_file_outlined : Icons.code);

  final String path;
  final int line;
  final String kind;
}

/// The local actions work immediately, even when the workspace index is offline.
class SearchEverywhereDialog extends StatefulWidget {
  const SearchEverywhereDialog({super.key, required this.client, this.root});

  final MachEngineClient client;
  final String? root;

  @override
  State<SearchEverywhereDialog> createState() => _SearchEverywhereDialogState();
}

class _SearchEverywhereDialogState extends State<SearchEverywhereDialog> {
  static const _actions = [
    SearchAction('workspace.createProject', 'New Project…', Icons.add_box_outlined, 'Ctrl+Shift+N'),
    SearchAction('workspace.open', 'Open Workspace Folder…', Icons.folder_open_outlined, 'Ctrl+O'),
    SearchAction('workspace.inspect', 'Inspect Workspace', Icons.info_outline),
    SearchAction('navigate.recentFiles', 'Recent Files', Icons.history, 'Ctrl+E'),
    SearchAction('navigate.findInFiles', 'Find in Files', Icons.manage_search),
    SearchAction('prefs.set', 'Settings…', Icons.settings_outlined, 'Ctrl+Alt+S'),
    SearchAction('window.cycleTheme', 'Switch Appearance Theme', Icons.palette_outlined),
    SearchAction('window.openKeymap', 'Keymap Editor…', Icons.keyboard_outlined, 'Ctrl+Alt+K'),
    SearchAction(
      'window.splitEditorVertical',
      'Split Editor Vertically',
      Icons.vertical_split_outlined,
      'Ctrl+Shift+\\',
    ),
    SearchAction(
      'window.toggleProjectDock',
      'Toggle Project Tool Window',
      Icons.folder_outlined,
      'Alt+1',
    ),
    SearchAction(
      'window.toggleRunDock',
      'Toggle Bottom Tool Window',
      Icons.play_circle_outline,
      'Alt+4',
    ),
    SearchAction('window.toggleFlutterInspector', 'Toggle Inspector', Icons.view_sidebar_outlined),
    SearchAction(
      'window.toggleAllToolWindows',
      'Hide / Restore All Islands',
      Icons.unfold_less,
      'Ctrl+Shift+F12',
    ),
    SearchAction('run.listConfigurations', 'Edit Run Configurations…', Icons.tune),
    SearchAction('run.startCompound', 'Run Compound Stack (Go + Flutter)', Icons.play_arrow),
    SearchAction('go.discoverTargets', 'Discover Go Tests & Subtests', Icons.science_outlined),
    SearchAction('flutter.hotReload', 'Flutter Stateful Hot Reload', Icons.electric_bolt),
    SearchAction('polyglot.graph', 'Go and Flutter API Graph', Icons.account_tree_outlined),
  ];

  final _scroll = ScrollController();
  Timer? _timer;
  int _revision = 0;
  List<SearchChoice> _matches = _actions;
  int _selected = 0;
  bool _searching = false;
  bool _unavailable = false;

  @override
  void dispose() {
    _timer?.cancel();
    _scroll.dispose();
    super.dispose();
  }

  void _filter(String value) {
    final query = value.trim();
    final terms = query.toLowerCase().split(RegExp(r'\s+'));
    _timer?.cancel();
    final revision = ++_revision;
    if (_scroll.hasClients) _scroll.jumpTo(0);
    setState(() {
      _selected = 0;
      _matches = query.isEmpty
          ? _actions
          : _actions.where((action) {
              final text = '${action.label} ${action.id} ${action.shortcut}'.toLowerCase();
              return terms.every(text.contains);
            }).toList();
      _searching = query.isNotEmpty;
      _unavailable = false;
    });
    if (_searching) {
      _timer = Timer(const Duration(milliseconds: 120), () => _searchIndex(query, revision));
    }
  }

  Future<void> _searchIndex(String query, int revision) async {
    try {
      final raw = await widget.client.dispatchCommand('navigate.searchEverywhere', {
        'query': query,
        'limit': 40,
      });
      if (!mounted || revision != _revision) return;
      // A nil slice in the Go response is a valid empty search.
      if (raw is! Map || !raw.containsKey('symbols')) {
        throw const FormatException('No symbol index response');
      }
      final symbols = raw['symbols'] as List? ?? const [];
      final locations = <SearchLocation>[];
      for (final row in symbols) {
        if (row case {
          'name': String name,
          'path': String path,
          'kind': String kind,
        } when path.isNotEmpty && name.isNotEmpty) {
          final line = row['line'];
          locations.add(SearchLocation(name, path, line is int && line > 0 ? line : 1, kind));
        }
      }
      setState(() {
        // Keep the current selection stable when slower results arrive.
        _matches = [..._matches, ...locations];
        _searching = false;
      });
    } catch (_) {
      if (!mounted || revision != _revision) return;
      setState(() {
        _searching = false;
        _unavailable = true;
      });
    }
  }

  void _submit() {
    if (_matches.isNotEmpty && ModalRoute.of(context)!.isCurrent) {
      Navigator.pop(context, _matches[_selected]);
    }
  }

  void _move(int delta, double extent) {
    if (_matches.isEmpty) return;
    setState(() => _selected = (_selected + delta) % _matches.length);
    if (!_scroll.hasClients) return;
    final position = _scroll.position;
    final top = extent * _selected;
    final bottom = top + extent - position.viewportDimension;
    if (top < position.pixels) {
      _scroll.jumpTo(top);
    } else if (bottom > position.pixels) {
      _scroll.jumpTo(bottom.clamp(0.0, position.maxScrollExtent));
    }
  }

  String _locationLabel(SearchLocation location) {
    final root = widget.root;
    var path = location.path;
    if (root != null && root.isNotEmpty && (path.startsWith('$root/') || path.startsWith('$root\\'))) {
      path = path.substring(root.length + 1);
    }
    return location.kind == 'file' ? path : '$path:${location.line}';
  }

  @override
  Widget build(BuildContext context) {
    final tokens = MachTokens.of(context);
    final extent = MediaQuery.textScalerOf(context).scale(34) + 16;
    final muted = TextStyle(fontSize: 12, color: tokens.textSecondary);
    return Dialog(
      backgroundColor: tokens.panelBg,
      insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
      shape: RoundedRectangleBorder(
        side: BorderSide(color: tokens.borderSubtle),
        borderRadius: BorderRadius.circular(tokens.cornerRadius),
      ),
      clipBehavior: Clip.antiAlias,
      child: SizedBox(
        width: 620,
        height: 446,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            CallbackShortcuts(
              bindings: {
                const SingleActivator(LogicalKeyboardKey.arrowDown): () => _move(1, extent),
                const SingleActivator(LogicalKeyboardKey.arrowUp): () => _move(-1, extent),
                const SingleActivator(LogicalKeyboardKey.enter): _submit,
                const SingleActivator(LogicalKeyboardKey.numpadEnter): _submit,
                const SingleActivator(LogicalKeyboardKey.escape): () => Navigator.pop(context),
              },
              child: TextField(
                key: const Key('mach_search_everywhere_input'),
                autofocus: true,
                onChanged: _filter,
                onEditingComplete: () {},
                onSubmitted: (_) => _submit(),
                style: TextStyle(color: tokens.textPrimary, fontSize: 16),
                decoration: InputDecoration(
                  border: InputBorder.none,
                  contentPadding: const EdgeInsets.symmetric(vertical: 16),
                  prefixIcon: Icon(Icons.search, size: 22, color: tokens.accent),
                  hintText: 'Search Everywhere',
                  hintStyle: TextStyle(color: tokens.textSecondary),
                  suffixIcon: IconButton(
                    tooltip: 'Close search (Esc)',
                    onPressed: () => Navigator.pop(context),
                    icon: Icon(Icons.close, size: 18, color: tokens.textSecondary),
                  ),
                ),
              ),
            ),
            Divider(height: 1, color: tokens.borderSubtle),
            Expanded(
              child: _matches.isEmpty
                  ? Center(
                      child: Text(
                        _searching
                            ? 'Searching the index…'
                            : _unavailable
                            ? 'No matching actions. Workspace index unavailable.'
                            : 'No matching actions, files or symbols',
                        textAlign: TextAlign.center,
                        style: muted,
                      ),
                    )
                  : Padding(
                      padding: const EdgeInsets.all(6),
                      child: ListView.builder(
                        controller: _scroll,
                        itemExtent: extent,
                        itemCount: _matches.length,
                        itemBuilder: (context, index) => _result(tokens, index),
                      ),
                    ),
            ),
            Divider(height: 1, color: tokens.borderSubtle),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      _searching
                          ? 'Searching the index…'
                          : _unavailable
                          ? 'Workspace index unavailable'
                          : 'Actions, files and symbols',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: muted,
                    ),
                  ),
                  Icon(Icons.unfold_more, color: tokens.textSecondary, size: 16),
                  Text(' Select', style: muted),
                  const SizedBox(width: 16),
                  Icon(Icons.keyboard_return, color: tokens.textSecondary, size: 16),
                  Text(' Open', style: muted),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _result(MachTokens tokens, int index) {
    final match = _matches[index];
    final selected = index == _selected;
    final (detail, hint) = switch (match) {
      SearchAction() => (match.id, match.shortcut),
      SearchLocation() => (_locationLabel(match), match.kind),
    };
    final radius = BorderRadius.circular(tokens.cornerRadius * 0.7);
    return Semantics(
      selected: selected,
      button: true,
      child: Ink(
        decoration: BoxDecoration(color: selected ? tokens.selectionBg : null, borderRadius: radius),
        child: InkWell(
          borderRadius: radius,
          onTap: () => Navigator.pop(context, match),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12),
            child: Row(
              children: [
                Icon(match.icon, size: 18, color: selected ? tokens.textPrimary : tokens.textSecondary),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        match.label,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 14,
                          color: tokens.textPrimary,
                          fontWeight: FontWeight.w500,
                        ),
                      ),
                      Text(
                        detail,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontFamily: kMachCodeFontFamily,
                          fontSize: 11,
                          color: tokens.textSecondary,
                        ),
                      ),
                    ],
                  ),
                ),
                if (hint.isNotEmpty) ...[
                  const SizedBox(width: 10),
                  ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 136),
                    child: ShortcutHint(hint),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Parsed structural symbol inside the currently open source buffer.
class FileSymbolEntry {
  const FileSymbolEntry({
    required this.name,
    required this.kind,
    required this.line1,
    required this.signature,
  });

  final String name;
  final String kind; // 'func' | 'method' | 'struct' | 'interface' | 'class' | 'test'
  final int line1; // 1-based line number
  final String signature;
}

/// Fast client-side outline extractor over Go / Java / Dart / Markdown source lines for
/// File Structure (`Ctrl+F12`), Right Dock Structure panel, and Editor Breadcrumbs.
List<FileSymbolEntry> extractOutlineSymbols(List<String> lines) {
  final RegExp goFuncRe = RegExp(r'^func\s+(?:\([^)]+\)\s*)?([A-Za-z_][A-Za-z0-9_]*)');
  final RegExp goTypeRe = RegExp(r'^type\s+([A-Za-z_][A-Za-z0-9_]*)\s+(struct|interface|\S+)');
  final RegExp typeDeclRe = RegExp(
    r'^(?:(?:public|private|protected|abstract|final|sealed|static)\s+)*(class|interface|enum|record|mixin|extension)\s+([A-Za-z_][A-Za-z0-9_]*)',
  );
  final RegExp methodRe = RegExp(
    r'^(?:(?:public|private|protected|static|final|synchronized|abstract|default|override|async)\s+)*(?:<[^>]+>\s+)?(?:Future<[^>]+>|Stream<[^>]+>|List<[^>]+>|Map<[^>]+>|Set<[^>]+>|Optional<[^>]+>|void|String|int|long|double|float|boolean|bool|char|byte|short|Widget|State<[^>]+>|dynamic|[A-Z][A-Za-z0-9_<>?,\[\]]*)\s+([a-zA-Z_][A-Za-z0-9_]*)\s*\(',
  );
  final RegExp mdHeadingRe = RegExp(r'^(#{1,4})\s+(.+)$');
  const Set<String> controlKeywords = <String>{
    'if',
    'for',
    'while',
    'switch',
    'catch',
    'return',
    'new',
    'throw',
    'else',
    'synchronized',
    'super',
    'this',
    'assert',
  };

  final List<FileSymbolEntry> out = <FileSymbolEntry>[];
  bool pendingJavaTest = false;
  for (int i = 0; i < lines.length; i++) {
    final String trimmed = lines[i].trim();
    if (trimmed.isEmpty || trimmed.startsWith('//') || trimmed.startsWith('/*') || trimmed.startsWith('*')) {
      continue;
    }
    if (trimmed.startsWith('@Test') || trimmed.startsWith('@ParameterizedTest')) {
      pendingJavaTest = true;
      continue;
    }

    final RegExpMatch? md = mdHeadingRe.firstMatch(trimmed);
    if (md != null) {
      out.add(FileSymbolEntry(
        name: md.group(2)!.trim(),
        kind: 'heading',
        line1: i + 1,
        signature: trimmed,
      ));
      pendingJavaTest = false;
      continue;
    }

    final RegExpMatch? gf = goFuncRe.firstMatch(trimmed);
    if (gf != null) {
      final String name = gf.group(1)!;
      final bool isMethod = trimmed.startsWith('func (');
      final bool isTest = name.startsWith('Test') || name.startsWith('Benchmark');
      out.add(FileSymbolEntry(
        name: name,
        kind: isTest ? 'test' : (isMethod ? 'method' : 'func'),
        line1: i + 1,
        signature: trimmed.replaceFirst(RegExp(r'\s*\{.*$'), ''),
      ));
      pendingJavaTest = false;
      continue;
    }

    final RegExpMatch? gt = goTypeRe.firstMatch(trimmed);
    if (gt != null) {
      final String name = gt.group(1)!;
      final String k = gt.group(2) == 'interface' ? 'interface' : 'struct';
      out.add(FileSymbolEntry(
        name: name,
        kind: k,
        line1: i + 1,
        signature: trimmed.replaceFirst(RegExp(r'\s*\{.*$'), ''),
      ));
      pendingJavaTest = false;
      continue;
    }

    final RegExpMatch? dc = typeDeclRe.firstMatch(trimmed);
    if (dc != null) {
      final String kw = dc.group(1)!;
      out.add(FileSymbolEntry(
        name: dc.group(2)!,
        kind: kw == 'interface' ? 'interface' : 'class',
        line1: i + 1,
        signature: trimmed.replaceFirst(RegExp(r'\s*\{.*$'), ''),
      ));
      pendingJavaTest = false;
      continue;
    }

    if (trimmed.startsWith('@')) {
      continue;
    }
    if (!trimmed.endsWith(';')) {
      final RegExpMatch? dm = methodRe.firstMatch(trimmed);
      if (dm != null) {
        final String name = dm.group(1)!;
        if (!controlKeywords.contains(name)) {
          final bool indented = lines[i].startsWith(' ') || lines[i].startsWith('\t');
          final bool isTest = pendingJavaTest || name.startsWith('test');
          out.add(FileSymbolEntry(
            name: name,
            kind: isTest ? 'test' : (indented ? 'method' : 'func'),
            line1: i + 1,
            signature: trimmed.replaceFirst(RegExp(r'\s*\{.*$'), ''),
          ));
          pendingJavaTest = false;
        }
      }
    }
  }
  return out;
}

/// Filterable File Structure / Outline popup (`Ctrl+F12`).
class FileStructureDialog extends StatefulWidget {
  const FileStructureDialog({
    super.key,
    required this.fileName,
    required this.symbols,
  });

  final String fileName;
  final List<FileSymbolEntry> symbols;

  @override
  State<FileStructureDialog> createState() => _FileStructureDialogState();
}

class _FileStructureDialogState extends State<FileStructureDialog> {
  final TextEditingController _filterController = TextEditingController();
  int _selected = 0;

  @override
  void dispose() {
    _filterController.dispose();
    super.dispose();
  }

  List<FileSymbolEntry> _filtered() {
    final String q = _filterController.text.trim().toLowerCase();
    if (q.isEmpty) return widget.symbols;
    return widget.symbols
        .where(
          (FileSymbolEntry s) =>
              s.name.toLowerCase().contains(q) || s.signature.toLowerCase().contains(q),
        )
        .toList(growable: false);
  }

  String _glyph(String kind) {
    switch (kind) {
      case 'func':
        return 'F';
      case 'method':
        return 'M';
      case 'struct':
      case 'class':
        return 'C';
      case 'interface':
        return 'I';
      case 'test':
        return 'T';
      default:
        return 'S';
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final List<FileSymbolEntry> items = _filtered();
    final int safeIdx = items.isEmpty ? 0 : _selected.clamp(0, items.length - 1);

    return KeyboardListener(
      focusNode: FocusNode(skipTraversal: true),
      onKeyEvent: (KeyEvent ev) {
        if (ev is! KeyDownEvent && ev is! KeyRepeatEvent) return;
        if (items.isEmpty) return;
        if (ev.logicalKey == LogicalKeyboardKey.arrowDown) {
          setState(() => _selected = (safeIdx + 1) % items.length);
        } else if (ev.logicalKey == LogicalKeyboardKey.arrowUp) {
          setState(() => _selected = (safeIdx - 1 + items.length) % items.length);
        }
      },
      child: AlertDialog(
        backgroundColor: tokens.panelBg,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          side: BorderSide(color: tokens.borderSubtle),
        ),
        titlePadding: const EdgeInsets.fromLTRB(16, 14, 16, 8),
        contentPadding: const EdgeInsets.fromLTRB(16, 4, 16, 12),
        title: Row(
          children: <Widget>[
            Icon(Icons.account_tree_outlined, size: 18, color: tokens.accent),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                'File Structure · ${widget.fileName}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textPrimary,
                  fontSize: 15,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
          ],
        ),
        content: SizedBox(
          width: 520,
          height: 360,
          child: Column(
            children: <Widget>[
              TextField(
                key: const Key('mach_structure_filter_input'),
                controller: _filterController,
                autofocus: true,
                style: TextStyle(color: tokens.textPrimary, fontSize: 12.5),
                decoration: InputDecoration(
                  hintText: 'Filter functions, methods, structs, classes…',
                  hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 12),
                  isDense: true,
                  filled: true,
                  fillColor: tokens.canvasBg,
                  prefixIcon: Icon(Icons.search, size: 16, color: tokens.textSecondary),
                  enabledBorder: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    borderSide: BorderSide(color: tokens.borderSubtle),
                  ),
                  focusedBorder: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    borderSide: BorderSide(color: tokens.accent),
                  ),
                ),
                onChanged: (_) => setState(() => _selected = 0),
                onSubmitted: (_) {
                  if (items.isNotEmpty) {
                    Navigator.of(context).pop(items[safeIdx]);
                  }
                },
              ),
              const SizedBox(height: 8),
              Expanded(
                child: Container(
                  decoration: BoxDecoration(
                    color: tokens.canvasBg,
                    borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                    border: Border.all(color: tokens.borderSubtle),
                  ),
                  child: items.isEmpty
                      ? Center(
                          child: Text(
                            'No matching symbols in ${widget.fileName}',
                            style: TextStyle(color: tokens.textSecondary, fontSize: 12),
                          ),
                        )
                      : ListView.builder(
                          itemCount: items.length,
                          itemBuilder: (BuildContext ctx, int idx) {
                            final FileSymbolEntry sym = items[idx];
                            final bool active = idx == safeIdx;
                            return InkWell(
                              onTap: () => Navigator.of(context).pop(sym),
                              child: Container(
                                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                                color: active ? tokens.selectionBg : Colors.transparent,
                                child: Row(
                                  children: <Widget>[
                                    Container(
                                      width: 18,
                                      height: 18,
                                      alignment: Alignment.center,
                                      decoration: BoxDecoration(
                                        color: tokens.foldBadgeBg,
                                        borderRadius: BorderRadius.circular(3),
                                      ),
                                      child: Text(
                                        _glyph(sym.kind),
                                        style: TextStyle(
                                          color: tokens.accent,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 10,
                                          fontWeight: FontWeight.w700,
                                        ),
                                      ),
                                    ),
                                    const SizedBox(width: 8),
                                    Expanded(
                                      child: Text(
                                        sym.signature,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: TextStyle(
                                          color: tokens.textPrimary,
                                          fontFamily: kMachCodeFontFamily,
                                          fontSize: 12,
                                        ),
                                      ),
                                    ),
                                    const SizedBox(width: 8),
                                    Text(
                                      ':${sym.line1}',
                                      style: TextStyle(
                                        color: tokens.textSecondary,
                                        fontFamily: kMachCodeFontFamily,
                                        fontSize: 11,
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
            ],
          ),
        ),
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(context).pop(),
            child: Text('Close', style: TextStyle(color: tokens.textSecondary)),
          ),
        ],
      ),
    );
  }
}

/// Compact Go to Line / Column dialog (`Ctrl+G`).
class GoToLineDialog extends StatefulWidget {
  const GoToLineDialog({
    super.key,
    required this.currentLine1,
    required this.totalLines,
  });

  final int currentLine1;
  final int totalLines;

  @override
  State<GoToLineDialog> createState() => _GoToLineDialogState();
}

class _GoToLineDialogState extends State<GoToLineDialog> {
  late final TextEditingController _controller;
  String? _error;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(text: '${widget.currentLine1}');
    _controller.selection = TextSelection(
      baseOffset: 0,
      extentOffset: _controller.text.length,
    );
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _submit() {
    final String raw = _controller.text.trim();
    final List<String> parts = raw.split(':');
    final int? line = int.tryParse(parts[0].trim());
    final int col = parts.length > 1 ? (int.tryParse(parts[1].trim()) ?? 1) : 1;
    if (line == null || line < 1) {
      setState(() => _error = 'Enter a line number (e.g. 42 or 42:10).');
      return;
    }
    Navigator.of(context).pop((line.clamp(1, widget.totalLines), col.clamp(1, 10000)));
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
      title: Text(
        'Go to Line / Column',
        style: TextStyle(color: tokens.textPrimary, fontSize: 15, fontWeight: FontWeight.w600),
      ),
      content: SizedBox(
        width: 340,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            TextField(
              key: const Key('mach_goto_line_input'),
              controller: _controller,
              autofocus: true,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 13,
              ),
              decoration: InputDecoration(
                hintText: 'line[:column] (1..${widget.totalLines})',
                hintStyle: TextStyle(color: tokens.textSecondary, fontSize: 12),
                isDense: true,
                filled: true,
                fillColor: tokens.canvasBg,
                enabledBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  borderSide: BorderSide(color: tokens.borderSubtle),
                ),
                focusedBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  borderSide: BorderSide(color: tokens.accent),
                ),
              ),
              onSubmitted: (_) => _submit(),
            ),
            if (_error != null) ...<Widget>[
              const SizedBox(height: 6),
              Text(_error!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
            ],
          ],
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
        ),
        ElevatedButton(
          key: const Key('mach_goto_line_submit'),
          style: ElevatedButton.styleFrom(
            backgroundColor: tokens.accent,
            foregroundColor: tokens.canvasBg,
          ),
          onPressed: _submit,
          child: const Text('Go'),
        ),
      ],
    );
  }
}

/// Multi-file transactional Rename Symbol dialog (`Shift+F6` / `F2`) backed by `refactor.rename`.
class RenameSymbolDialog extends StatefulWidget {
  const RenameSymbolDialog({
    super.key,
    required this.client,
    required this.docId,
    required this.line,
    required this.col,
    required this.initialName,
  });

  final MachEngineClient client;
  final String docId;
  final int line;
  final int col;
  final String initialName;

  @override
  State<RenameSymbolDialog> createState() => _RenameSymbolDialogState();
}

class _RenameSymbolDialogState extends State<RenameSymbolDialog> {
  late final TextEditingController _controller;
  bool _applying = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(text: widget.initialName);
    _controller.selection = TextSelection(
      baseOffset: 0,
      extentOffset: _controller.text.length,
    );
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  Future<void> _applyRename() async {
    final String next = _controller.text.trim();
    if (next.isEmpty) {
      setState(() => _error = 'New symbol name is required.');
      return;
    }
    setState(() {
      _applying = true;
      _error = null;
    });
    try {
      final dynamic res = await widget.client.dispatchCommand(
        'refactor.rename',
        <String, dynamic>{
          'docId': widget.docId,
          'newName': next,
          'line': widget.line,
          'col': widget.col,
        },
      );
      if (!mounted) return;
      Navigator.of(context).pop(res);
    } catch (err) {
      if (mounted) {
        setState(() {
          _error = err.toString();
          _applying = false;
        });
      }
    }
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
      title: Row(
        children: <Widget>[
          Icon(Icons.drive_file_rename_outline, size: 18, color: tokens.accent),
          const SizedBox(width: 8),
          Text(
            'Rename Symbol',
            style: TextStyle(color: tokens.textPrimary, fontSize: 15, fontWeight: FontWeight.w600),
          ),
        ],
      ),
      content: SizedBox(
        width: 380,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            Text(
              'Multi-file atomic rename (single-step Ctrl+Z undo):',
              style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
            ),
            const SizedBox(height: 8),
            TextField(
              key: const Key('mach_rename_symbol_input'),
              controller: _controller,
              autofocus: true,
              style: TextStyle(
                color: tokens.textPrimary,
                fontFamily: kMachCodeFontFamily,
                fontSize: 13,
              ),
              decoration: InputDecoration(
                isDense: true,
                filled: true,
                fillColor: tokens.canvasBg,
                enabledBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  borderSide: BorderSide(color: tokens.borderSubtle),
                ),
                focusedBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
                  borderSide: BorderSide(color: tokens.accent),
                ),
              ),
              onSubmitted: (_) => _applyRename(),
            ),
            if (_error != null) ...<Widget>[
              const SizedBox(height: 6),
              Text(_error!, style: TextStyle(color: tokens.errorRed, fontSize: 11.5)),
            ],
          ],
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text('Cancel', style: TextStyle(color: tokens.textSecondary)),
        ),
        ElevatedButton(
          key: const Key('mach_rename_symbol_apply_btn'),
          style: ElevatedButton.styleFrom(
            backgroundColor: tokens.accent,
            foregroundColor: tokens.canvasBg,
          ),
          onPressed: _applying ? null : _applyRename,
          child: const Text('Rename'),
        ),
      ],
    );
  }
}

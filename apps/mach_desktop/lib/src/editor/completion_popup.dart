import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Inline LSP / StubIndex completion popup (`Ctrl+Space`) anchored beneath the caret.
class CompletionPopup extends StatelessWidget {
  const CompletionPopup({
    super.key,
    required this.items,
    required this.selectedIndex,
    required this.source,
    required this.lspAttached,
    required this.onSelect,
    required this.onDismiss,
    this.prefix = '',
  });

  final List<Map<String, dynamic>> items;
  final int selectedIndex;
  final String source;
  final bool lspAttached;
  final ValueChanged<int> onSelect;
  final VoidCallback onDismiss;
  final String prefix;

  TextSpan _highlightedLabel(String label, bool active, MachTokens tokens) {
    final TextStyle base = TextStyle(
      color: tokens.textPrimary,
      fontSize: 12,
      fontFamily: kMachCodeFontFamily,
      fontFeatures: kMachNoLigaturesFeatures,
      fontWeight: active ? FontWeight.w600 : FontWeight.w400,
    );
    if (prefix.isEmpty) {
      return TextSpan(text: label, style: base);
    }
    final int idx = label.toLowerCase().indexOf(prefix.toLowerCase());
    if (idx < 0) {
      return TextSpan(text: label, style: base);
    }
    return TextSpan(
      style: base,
      children: <InlineSpan>[
        if (idx > 0) TextSpan(text: label.substring(0, idx)),
        TextSpan(
          text: label.substring(idx, (idx + prefix.length).clamp(idx, label.length)),
          style: base.copyWith(color: tokens.accent, fontWeight: FontWeight.w700),
        ),
        if (idx + prefix.length < label.length)
          TextSpan(text: label.substring(idx + prefix.length)),
      ],
    );
  }

  String _kindGlyph(String kind) {
    switch (kind) {
      case 'function':
      case 'func':
        return 'F';
      case 'method':
        return 'M';
      case 'struct':
      case 'class':
        return 'C';
      case 'interface':
        return 'I';
      case 'keyword':
        return 'K';
      case 'test':
        return 'T';
      default:
        return 'S';
    }
  }

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return ExcludeFocus(
      child: Material(
        color: Colors.transparent,
        child: Container(
          key: const Key('mach_completion_popup'),
          width: 360,
          constraints: const BoxConstraints(maxHeight: 230),
        decoration: BoxDecoration(
          color: tokens.panelBg,
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          border: Border.all(color: tokens.accent),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              decoration: BoxDecoration(
                color: tokens.headerBg,
                border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Row(
                children: <Widget>[
                  Expanded(
                    child: Text(
                      'Completions · $source${lspAttached ? ' (LSP)' : ' (fallback)'}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                    ),
                  ),
                  InkWell(
                    onTap: onDismiss,
                    child: Tooltip(
                      message: 'Dismiss Completions (Esc)',
                      child: Icon(Icons.close, size: 13, color: tokens.textSecondary),
                    ),
                  ),
                ],
              ),
            ),
            if (items.isEmpty)
              Padding(
                padding: const EdgeInsets.all(10),
                child: Text(
                  'No completion candidates',
                  style: TextStyle(color: tokens.textSecondary, fontSize: 11.5),
                ),
              )
            else
              Flexible(
                child: ListView.builder(
                  shrinkWrap: true,
                  itemCount: items.length,
                  itemBuilder: (BuildContext ctx, int idx) {
                    final Map<String, dynamic> it = items[idx];
                    final bool active = idx == selectedIndex;
                    final String label = (it['label'] as String?) ?? '';
                    final String kind = (it['kind'] as String?) ?? 'symbol';
                    final String detail = (it['detail'] as String?) ?? '';
                    return InkWell(
                      onTap: () => onSelect(idx),
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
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
                                border: Border.all(color: tokens.borderSubtle),
                              ),
                              child: Text(
                                _kindGlyph(kind),
                                style: TextStyle(
                                  color: tokens.accent,
                                  fontSize: 10,
                                  fontWeight: FontWeight.w700,
                                  fontFamily: kMachCodeFontFamily,
                                ),
                              ),
                            ),
                            const SizedBox(width: 7),
                            Expanded(
                              child: Text.rich(
                                _highlightedLabel(label, active, tokens),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                            if (detail.isNotEmpty) ...<Widget>[
                              const SizedBox(width: 6),
                              Flexible(
                                flex: 0,
                                child: ConstrainedBox(
                                  constraints: const BoxConstraints(maxWidth: 130),
                                  child: Text(
                                    detail,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                                  ),
                                ),
                              ),
                            ],
                            if (active) ...<Widget>[
                              const SizedBox(width: 6),
                              Container(
                                padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
                                decoration: BoxDecoration(
                                  color: tokens.foldBadgeBg,
                                  borderRadius: BorderRadius.circular(3),
                                  border: Border.all(color: tokens.borderSubtle),
                                ),
                                child: Text(
                                  'Tab',
                                  style: TextStyle(
                                    color: tokens.accent,
                                    fontSize: 9.5,
                                    fontFamily: kMachCodeFontFamily,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                              ),
                            ],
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
    );
  }
}

/// Floating Quick Documentation & Diagnostic Hover Card (`Ctrl+Q` / `F1`).
class HoverTooltipCard extends StatelessWidget {
  const HoverTooltipCard({
    super.key,
    required this.symbol,
    required this.signature,
    required this.documentation,
    required this.source,
    required this.lspAttached,
    required this.diagnostics,
    required this.onDismiss,
  });

  final String symbol;
  final String signature;
  final String documentation;
  final String source;
  final bool lspAttached;
  final List<Map<String, dynamic>> diagnostics;
  final VoidCallback onDismiss;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    return Material(
      color: Colors.transparent,
      child: Container(
        key: const Key('mach_hover_card'),
        width: 380,
        padding: const EdgeInsets.all(10),
        decoration: BoxDecoration(
          color: tokens.panelBg,
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              children: <Widget>[
                Expanded(
                  child: Text(
                    'Quick Docs · $source${lspAttached ? ' (LSP)' : ''}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: tokens.textSecondary, fontSize: 10.5),
                  ),
                ),
                InkWell(
                  onTap: onDismiss,
                  child: Tooltip(
                    message: 'Close Quick Docs (Esc)',
                    child: Icon(Icons.close, size: 13, color: tokens.textSecondary),
                  ),
                ),
              ],
            ),
            if (signature.isNotEmpty) ...<Widget>[
              const SizedBox(height: 6),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
                decoration: BoxDecoration(
                  color: tokens.canvasBg,
                  borderRadius: BorderRadius.circular(4),
                  border: Border.all(color: tokens.borderSubtle),
                ),
                child: Text(
                  signature,
                  style: TextStyle(
                    color: tokens.syntaxFunction,
                    fontSize: 11.5,
                    fontFamily: kMachCodeFontFamily,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
            if (documentation.isNotEmpty) ...<Widget>[
              const SizedBox(height: 6),
              Text(
                documentation,
                style: TextStyle(color: tokens.textPrimary, fontSize: 11.5),
              ),
            ],
            if (diagnostics.isNotEmpty) ...<Widget>[
              const SizedBox(height: 6),
              Divider(color: tokens.borderSubtle, height: 1),
              const SizedBox(height: 6),
              for (final Map<String, dynamic> dg in diagnostics.take(3))
                Padding(
                  padding: const EdgeInsets.only(bottom: 3),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      Icon(
                        dg['severity'] == 'error'
                            ? Icons.error_outline
                            : Icons.warning_amber_outlined,
                        size: 13,
                        color: dg['severity'] == 'error'
                            ? tokens.errorRed
                            : tokens.syntaxFunction,
                      ),
                      const SizedBox(width: 5),
                      Expanded(
                        child: Text(
                          (dg['message'] as String?) ?? '',
                          style: TextStyle(color: tokens.textPrimary, fontSize: 11),
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ],
        ),
      ),
    );
  }
}

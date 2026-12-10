import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Floating **Parameter Info / Signature Help (`Ctrl+P` or auto on `(`)** popup
/// rendered directly above the active editor caret.
///
/// Highlights the active parameter in bold accent color using [MachTokens]
/// across all four themes.
class SignatureHelpPopup extends StatelessWidget {
  const SignatureHelpPopup({
    super.key,
    required this.signatures,
    required this.activeSignature,
    required this.activeParameter,
    required this.source,
    required this.lspAttached,
    required this.onDismiss,
  });

  final List<Map<String, dynamic>> signatures;
  final int activeSignature;
  final int activeParameter;
  final String source;
  final bool lspAttached;
  final VoidCallback onDismiss;

  @override
  Widget build(BuildContext context) {
    if (signatures.isEmpty) return const SizedBox.shrink();
    final MachTokens tokens = MachTokens.of(context);
    final int sigIdx = activeSignature.clamp(0, signatures.length - 1);
    final Map<String, dynamic> sig = signatures[sigIdx];
    final String label = (sig['label'] as String?) ?? '';
    final String doc = (sig['documentation'] as String?) ?? '';
    final List<Map<String, dynamic>> params =
        (sig['parameters'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<Map<String, dynamic>>()
            .toList(growable: false);

    final int clampedParam = params.isEmpty
        ? -1
        : activeParameter.clamp(0, params.length - 1);
    final String activeParamLabel = clampedParam >= 0
        ? ((params[clampedParam]['label'] as String?) ?? '')
        : '';
    final String activeParamDoc = clampedParam >= 0
        ? ((params[clampedParam]['documentation'] as String?) ?? '')
        : '';

    final List<TextSpan> labelSpans = _buildHighlightedLabel(
      label: label,
      activeParamLabel: activeParamLabel,
      tokens: tokens,
    );

    return Material(
      key: const Key('mach_signature_help_popup'),
      color: tokens.panelBg,
      elevation: 8,
      borderRadius: BorderRadius.circular(tokens.cornerRadius),
      child: Container(
        constraints: const BoxConstraints(maxWidth: 520),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(tokens.cornerRadius),
          border: Border.all(color: tokens.borderSubtle),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Flexible(
                  child: Text.rich(
                    TextSpan(children: labelSpans),
                    style: TextStyle(
                      fontFamily: kMachCodeFontFamily,
                      fontFamilyFallback: kMachCodeFontFallback,
                      fontFeatures: kMachNoLigaturesFeatures,
                      fontSize: 12,
                      color: tokens.textPrimary,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                  decoration: BoxDecoration(
                    color: tokens.foldBadgeBg,
                    borderRadius: BorderRadius.circular(3),
                  ),
                  child: Text(
                    lspAttached ? source : 'fallback',
                    style: TextStyle(
                      color: tokens.textSecondary,
                      fontSize: 9.5,
                    ),
                  ),
                ),
                const SizedBox(width: 4),
                InkWell(
                  key: const Key('mach_signature_help_close_btn'),
                  onTap: onDismiss,
                  child: Icon(
                    Icons.close,
                    size: 13,
                    color: tokens.textSecondary,
                  ),
                ),
              ],
            ),
            if (activeParamDoc.isNotEmpty) ...<Widget>[
              const SizedBox(height: 4),
              Text(
                activeParamDoc,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.accent,
                  fontSize: 11,
                ),
              ),
            ] else if (doc.isNotEmpty) ...<Widget>[
              const SizedBox(height: 4),
              Text(
                doc,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontSize: 11,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  List<TextSpan> _buildHighlightedLabel({
    required String label,
    required String activeParamLabel,
    required MachTokens tokens,
  }) {
    if (activeParamLabel.isEmpty) {
      return <TextSpan>[TextSpan(text: label)];
    }
    final int idx = label.indexOf(activeParamLabel);
    if (idx < 0) {
      return <TextSpan>[TextSpan(text: label)];
    }
    return <TextSpan>[
      if (idx > 0) TextSpan(text: label.substring(0, idx)),
      TextSpan(
        text: activeParamLabel,
        style: TextStyle(
          color: tokens.accent,
          fontWeight: FontWeight.w700,
          decoration: TextDecoration.underline,
          decorationColor: tokens.accent,
        ),
      ),
      if (idx + activeParamLabel.length < label.length)
        TextSpan(text: label.substring(idx + activeParamLabel.length)),
    ];
  }
}

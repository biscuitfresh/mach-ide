import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// A key binding shown next to its action, without a separate focus target.
class ShortcutHint extends StatelessWidget {
  const ShortcutHint(this.keys, {super.key});

  final String keys;

  @override
  Widget build(BuildContext context) {
    final tokens = MachTokens.of(context);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: tokens.foldBadgeBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Text(
        keys,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
          fontFamily: kMachCodeFontFamily,
          fontSize: 11,
          height: 1.25,
          color: tokens.textSecondary,
        ),
      ),
    );
  }
}

import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// The same visual cue follows a provider from discovery to its replies.
class AgentIcon extends StatelessWidget {
  const AgentIcon(this.kind, {super.key, this.size = 18});

  final String kind;
  final double size;

  @override
  Widget build(BuildContext context) {
    final tokens = MachTokens.of(context);
    final (icon, color) = switch (kind) {
      'claude' => (Icons.flare, tokens.syntaxKeyword),
      'codex' => (Icons.hexagon_outlined, tokens.syntaxNumber),
      'gemini' => (Icons.auto_awesome, tokens.syntaxFunction),
      'antigravity' => (Icons.change_history_rounded, tokens.syntaxType),
      'grok' => (Icons.bolt, tokens.syntaxType),
      'copilot' => (Icons.smart_toy_outlined, tokens.syntaxString),
      'opencode' => (Icons.data_object, tokens.syntaxType),
      'aider' => (Icons.edit_note, tokens.syntaxKeyword),
      _ => (Icons.terminal, tokens.textSecondary),
    };
    return Icon(icon, size: size, color: color);
  }
}

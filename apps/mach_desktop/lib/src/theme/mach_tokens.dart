import 'package:flutter/material.dart';

/// Tokenized design system for Mach Desktop (`docs/ui-design.md`).
///
/// Rule (AGENTS.md #12): Widgets MUST read colors, radii, and font metrics from
/// `MachTokens.of(context)` rather than hard-coding color literals. Every theme
/// guarantees >= 4.5:1 WCAG contrast for primary and secondary text on all
/// surfaces (`test/theme_contrast_test.dart`).
@immutable
class MachTokens extends ThemeExtension<MachTokens> {
  const MachTokens({
    required this.id,
    required this.displayName,
    required this.brightness,
    required this.canvasBg,
    required this.panelBg,
    required this.headerBg,
    required this.statusBarBg,
    required this.activeLineBg,
    required this.selectionBg,
    required this.foldBadgeBg,
    required this.borderSubtle,
    required this.accent,
    required this.runGreen,
    required this.errorRed,
    required this.textPrimary,
    required this.textSecondary,
    required this.syntaxKeyword,
    required this.syntaxType,
    required this.syntaxFunction,
    required this.syntaxString,
    required this.syntaxComment,
    required this.syntaxNumber,
    required this.cornerRadius,
  });

  final String id;
  final String displayName;
  final Brightness brightness;
  final Color canvasBg;
  final Color panelBg;
  final Color headerBg;
  final Color statusBarBg;
  final Color activeLineBg;
  final Color selectionBg;
  final Color foldBadgeBg;
  final Color borderSubtle;
  final Color accent;
  final Color runGreen;
  final Color errorRed;
  final Color textPrimary;
  final Color textSecondary;
  final Color syntaxKeyword;
  final Color syntaxType;
  final Color syntaxFunction;
  final Color syntaxString;
  final Color syntaxComment;
  final Color syntaxNumber;
  final double cornerRadius;

  static const MachTokens islandsDark = MachTokens(
    id: 'islands-dark',
    displayName: 'Islands Dark',
    brightness: Brightness.dark,
    canvasBg: Color(0xFF16181D),
    panelBg: Color(0xFF1E2028),
    headerBg: Color(0xFF13151A),
    statusBarBg: Color(0xFF13151A),
    activeLineBg: Color(0xFF232733),
    selectionBg: Color(0xFF1F365C),
    foldBadgeBg: Color(0xFF252A36),
    borderSubtle: Color(0xFF2E3340),
    accent: Color(0xFF4C8DFF),
    runGreen: Color(0xFF49C774),
    errorRed: Color(0xFFFF6B6B),
    textPrimary: Color(0xFFE6EAF2),
    textSecondary: Color(0xFFA4AEBF),
    syntaxKeyword: Color(0xFFCF8E6D),
    syntaxType: Color(0xFF6FAFBD),
    syntaxFunction: Color(0xFF56A8F5),
    syntaxString: Color(0xFF6AAB73),
    syntaxComment: Color(0xFF9AA3B2),
    syntaxNumber: Color(0xFF2AACB8),
    cornerRadius: 8.0,
  );

  static const MachTokens darcula = MachTokens(
    id: 'darcula',
    displayName: 'Darcula Classic',
    brightness: Brightness.dark,
    canvasBg: Color(0xFF1E1F22),
    panelBg: Color(0xFF2B2D30),
    headerBg: Color(0xFF232528),
    statusBarBg: Color(0xFF232528),
    activeLineBg: Color(0xFF26282E),
    selectionBg: Color(0xFF203A6B),
    foldBadgeBg: Color(0xFF30333A),
    borderSubtle: Color(0xFF393B40),
    accent: Color(0xFF3574F0),
    runGreen: Color(0xFF57965C),
    errorRed: Color(0xFFF75464),
    textPrimary: Color(0xFFDFE1E5),
    textSecondary: Color(0xFFADB2BD),
    syntaxKeyword: Color(0xFFCC7832),
    syntaxType: Color(0xFFA9B7C6),
    syntaxFunction: Color(0xFFFFC66D),
    syntaxString: Color(0xFF6A8759),
    syntaxComment: Color(0xFFA0A7B4),
    syntaxNumber: Color(0xFF6897BB),
    cornerRadius: 4.0,
  );

  static const MachTokens islandsLight = MachTokens(
    id: 'islands-light',
    displayName: 'Islands Light',
    brightness: Brightness.light,
    canvasBg: Color(0xFFFFFFFF),
    panelBg: Color(0xFFF4F6FA),
    headerBg: Color(0xFFEBEEF4),
    statusBarBg: Color(0xFFEBEEF4),
    activeLineBg: Color(0xFFF0F4FC),
    selectionBg: Color(0xFFD6E4FF),
    foldBadgeBg: Color(0xFFE3E8F2),
    borderSubtle: Color(0xFFD4DAE4),
    accent: Color(0xFF245BDB),
    runGreen: Color(0xFF1E7E3E),
    errorRed: Color(0xFFC92A2A),
    textPrimary: Color(0xFF171A21),
    textSecondary: Color(0xFF454D5E),
    syntaxKeyword: Color(0xFF0033B3),
    syntaxType: Color(0xFF00627A),
    syntaxFunction: Color(0xFF00627A),
    syntaxString: Color(0xFF067D17),
    syntaxComment: Color(0xFF555E70),
    syntaxNumber: Color(0xFF1750EB),
    cornerRadius: 8.0,
  );

  static const MachTokens highContrast = MachTokens(
    id: 'high-contrast',
    displayName: 'High Contrast',
    brightness: Brightness.dark,
    canvasBg: Color(0xFF090B0E),
    panelBg: Color(0xFF0F131A),
    headerBg: Color(0xFF06080B),
    statusBarBg: Color(0xFF06080B),
    activeLineBg: Color(0xFF182232),
    selectionBg: Color(0xFF1A3A6E),
    foldBadgeBg: Color(0xFF1B2436),
    borderSubtle: Color(0xFF7A8CA8),
    accent: Color(0xFF66B2FF),
    runGreen: Color(0xFF5CE68A),
    errorRed: Color(0xFFFF8080),
    textPrimary: Color(0xFFFFFFFF),
    textSecondary: Color(0xFFD6E2F5),
    syntaxKeyword: Color(0xFFFFB86C),
    syntaxType: Color(0xFF8BE9FD),
    syntaxFunction: Color(0xFF66B2FF),
    syntaxString: Color(0xFF50FA7B),
    syntaxComment: Color(0xFFC8D6EB),
    syntaxNumber: Color(0xFFBD93F9),
    cornerRadius: 4.0,
  );

  static const List<MachTokens> all = <MachTokens>[
    islandsDark,
    darcula,
    islandsLight,
    highContrast,
  ];

  static MachTokens byId(String id) {
    for (final t in all) {
      if (t.id == id) return t;
    }
    return islandsDark;
  }

  static MachTokens of(BuildContext context) {
    return Theme.of(context).extension<MachTokens>() ?? islandsDark;
  }

  ThemeData toThemeData() {
    return ThemeData(
      brightness: brightness,
      scaffoldBackgroundColor: headerBg,
      colorScheme: ColorScheme.fromSeed(
        seedColor: accent,
        brightness: brightness,
        surface: panelBg,
      ),
      extensions: <ThemeExtension<dynamic>>[this],
    );
  }

  @override
  MachTokens copyWith({String? id}) => this;

  @override
  MachTokens lerp(covariant ThemeExtension<MachTokens>? other, double t) {
    if (other is! MachTokens) return this;
    return t < 0.5 ? this : other;
  }
}

import 'package:flutter/material.dart';

/// Bundled monospace typeface used across Mach's code canvas, diff viewer,
/// terminal, and output panels (JetBrains Mono, Apache-2.0).
const String kMachCodeFontFamily = 'JetBrainsMono';
/// No-ligature build of [kMachCodeFontFamily] (JetBrains Mono NL). Same
/// metrics, but the font has no programming ligatures, so no per-run
/// `FontFeature.disable` settings are needed (cheaper text shaping).
const String kMachCodeFontFamilyNL = 'JetBrainsMonoNL';

/// Family for the code canvas: the NL build when ligatures are off, otherwise
/// the regular JetBrains Mono (ligatures on).
String machCodeFontFamily({bool ligatures = false}) =>
    ligatures ? kMachCodeFontFamily : kMachCodeFontFamilyNL;

const List<String> kMachCodeFontFallback = <String>['JetBrains Mono', 'monospace'];

/// Disables OpenType programming ligatures (`!=` -> `≠`, `->` -> `→`, etc.)
/// so JetBrains Mono renders literal ASCII operator glyphs by default.
const List<FontFeature> kMachNoLigaturesFeatures = <FontFeature>[
  FontFeature.disable('calt'),
  FontFeature.disable('liga'),
  FontFeature.disable('dlig'),
];

/// Returns the OpenType font feature list for code typography.
List<FontFeature>? machCodeFontFeatures({bool ligatures = false}) =>
    ligatures ? null : kMachNoLigaturesFeatures;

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
    this.brandTileBg = const Color(0xFF0B0F17),
    this.brandTileBgEnd = const Color(0xFF151C2A),
    this.brandTileBorder = const Color(0xFF2B354A),
    this.brandTileText = const Color(0xFFF3F6FC),
    this.brandTileMuted = const Color(0xFFA0AEC8),
    this.brandTileAccent = const Color(0xFF7CB4FF),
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

  /// Always-dark obsidian brand badge / banner tokens so Mach's glowing wing
  /// emblem remains crisp across both dark and light themes.
  final Color brandTileBg;
  final Color brandTileBgEnd;
  final Color brandTileBorder;
  final Color brandTileText;
  final Color brandTileMuted;
  final Color brandTileAccent;

  static const MachTokens islandsDark = MachTokens(
    id: 'islands-dark',
    displayName: 'Islands Dark',
    brightness: Brightness.dark,
    canvasBg: Color(0xFF1E1F22),
    panelBg: Color(0xFF23252A),
    headerBg: Color(0xFF191A1C),
    statusBarBg: Color(0xFF191A1C),
    activeLineBg: Color(0xFF26282E),
    selectionBg: Color(0xFF233B66),
    foldBadgeBg: Color(0xFF2B2D33),
    borderSubtle: Color(0xFF32343B),
    accent: Color(0xFF548AF7),
    runGreen: Color(0xFF59A869),
    errorRed: Color(0xFFF75464),
    textPrimary: Color(0xFFDFE1E5),
    textSecondary: Color(0xFFA7AEBC),
    syntaxKeyword: Color(0xFFCF8E6D),
    syntaxType: Color(0xFFC77DBB),
    syntaxFunction: Color(0xFF56A8F5),
    syntaxString: Color(0xFF6AAB73),
    syntaxComment: Color(0xFF8C929E),
    syntaxNumber: Color(0xFF2AACB8),
    cornerRadius: 10.0,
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
    canvasBg: Color(0xFFFAFBFD),
    panelBg: Color(0xFFEDF1F7),
    headerBg: Color(0xFFDDE3EC),
    statusBarBg: Color(0xFFDDE3EC),
    activeLineBg: Color(0xFFE4ECF9),
    selectionBg: Color(0xFFC2D7FB),
    foldBadgeBg: Color(0xFFD5DFEE),
    borderSubtle: Color(0xFFB5C0D0),
    accent: Color(0xFF1D4ED8),
    runGreen: Color(0xFF157A3D),
    errorRed: Color(0xFFC62828),
    textPrimary: Color(0xFF0F172A),
    textSecondary: Color(0xFF334155),
    syntaxKeyword: Color(0xFF7C2AE8),
    syntaxType: Color(0xFF0E7490),
    syntaxFunction: Color(0xFF1D4ED8),
    syntaxString: Color(0xFF157A3D),
    syntaxComment: Color(0xFF475569),
    syntaxNumber: Color(0xFFC2410C),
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
    final bool isLight = brightness == Brightness.light;
    final ColorScheme scheme = ColorScheme.fromSeed(
      seedColor: accent,
      brightness: brightness,
      primary: accent,
      onPrimary: isLight ? const Color(0xFFFFFFFF) : canvasBg,
      surface: panelBg,
      onSurface: textPrimary,
      error: errorRed,
      outline: borderSubtle,
    );
    return ThemeData(
      brightness: brightness,
      scaffoldBackgroundColor: headerBg,
      canvasColor: panelBg,
      cardColor: panelBg,
      dividerColor: borderSubtle,
      colorScheme: scheme,
      iconTheme: IconThemeData(color: textSecondary),
      textSelectionTheme: TextSelectionThemeData(
        selectionColor: selectionBg,
        cursorColor: accent,
        selectionHandleColor: accent,
      ),
      tooltipTheme: TooltipThemeData(
        decoration: BoxDecoration(
          color: isLight ? textPrimary : foldBadgeBg,
          borderRadius: BorderRadius.circular(5),
          border: Border.all(color: isLight ? textPrimary : borderSubtle),
        ),
        textStyle: TextStyle(
          color: isLight ? const Color(0xFFFFFFFF) : textPrimary,
          fontSize: 11.5,
        ),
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

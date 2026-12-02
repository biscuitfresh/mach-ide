import 'dart:math' as math;
import 'dart:ui';

import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/src/theme/mach_tokens.dart';

double _srgbToLinear(int channel8) {
  final double c = channel8 / 255.0;
  return c <= 0.03928 ? c / 12.92 : math.pow((c + 0.055) / 1.055, 2.4).toDouble();
}

double _relativeLuminance(Color color) {
  final int r = (color.r * 255.0).round() & 0xff;
  final int g = (color.g * 255.0).round() & 0xff;
  final int b = (color.b * 255.0).round() & 0xff;
  return 0.2126 * _srgbToLinear(r) +
      0.7152 * _srgbToLinear(g) +
      0.0722 * _srgbToLinear(b);
}

double _contrastRatio(Color fg, Color bg) {
  final double l1 = _relativeLuminance(fg);
  final double l2 = _relativeLuminance(bg);
  final double lighter = math.max(l1, l2);
  final double darker = math.min(l1, l2);
  return (lighter + 0.05) / (darker + 0.05);
}

void main() {
  test('All Mach themes hold >= 4.5:1 WCAG text contrast across every surface', () {
    for (final MachTokens theme in MachTokens.all) {
      final List<(String, Color)> surfaces = <(String, Color)>[
        ('canvasBg', theme.canvasBg),
        ('panelBg', theme.panelBg),
        ('headerBg', theme.headerBg),
        ('statusBarBg', theme.statusBarBg),
        ('activeLineBg', theme.activeLineBg),
        ('selectionBg', theme.selectionBg),
        ('foldBadgeBg', theme.foldBadgeBg),
      ];
      for (final (String surfaceName, Color surfaceColor) in surfaces) {
        final double primaryRatio = _contrastRatio(theme.textPrimary, surfaceColor);
        expect(
          primaryRatio,
          greaterThanOrEqualTo(4.5),
          reason: '${theme.id}: textPrimary on $surfaceName has contrast $primaryRatio < 4.5',
        );

        final double secondaryRatio = _contrastRatio(theme.textSecondary, surfaceColor);
        expect(
          secondaryRatio,
          greaterThanOrEqualTo(4.5),
          reason: '${theme.id}: textSecondary on $surfaceName has contrast $secondaryRatio < 4.5',
        );
      }
    }
  });
}

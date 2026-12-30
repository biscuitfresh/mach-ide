import 'dart:convert';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter/widgets.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Hit-test coordinate resolved from a pointer location inside [CodeCanvas].
class CanvasHitPosition {
  const CanvasHitPosition({
    required this.logicalLine,
    required this.col,
    required this.byteOffset,
  });

  final int logicalLine; // 0-based logical line
  final int col; // byte column within logical line
  final int byteOffset; // document byte offset
}

/// Clickable gutter target hit-tested under the mouse pointer.
class GutterHoverHit {
  const GutterHoverHit({required this.kind, required this.lineNumber});

  final String kind; // 'run' | 'fold' | 'breakpoint'
  final int lineNumber; // 1-based logical line

  @override
  bool operator ==(Object other) =>
      other is GutterHoverHit && other.kind == kind && other.lineNumber == lineNumber;

  @override
  int get hashCode => Object.hash(kind, lineNumber);
}

/// Identifier span underlined under `Ctrl+Hover` for `Ctrl+Click` Go-to-Definition.
class CtrlHoverSymbol {
  const CtrlHoverSymbol({
    required this.lineNumber,
    required this.startCol,
    required this.endCol,
    required this.symbol,
  });

  final int lineNumber; // 1-based logical line
  final int startCol; // UTF-16 char column start
  final int endCol; // UTF-16 char column end (exclusive)
  final String symbol;

  @override
  bool operator ==(Object other) =>
      other is CtrlHoverSymbol &&
      other.lineNumber == lineNumber &&
      other.startCol == startCol &&
      other.endCol == endCol &&
      other.symbol == symbol;

  @override
  int get hashCode => Object.hash(lineNumber, startCol, endCol, symbol);
}

/// Mach's custom 120 Hz virtualized code editor viewport (`UI-002` / `UI-004`).
///
/// Architectural invariant (`AGENTS.md` #7 & `docs/architecture.md`):
/// Mach NEVER uses Flutter's `TextField` or `EditableText` for source buffers.
/// `CodeCanvas` is a `LeafRenderObjectWidget` backed by `CodeCanvasRenderBox`,
/// painting only the visible rows of an immutable `EditorDisplaySnapshotDto`
/// via `ui.ParagraphBuilder` — including multi-cursor carets, rectangular
/// selection highlights, IME preedit underline, fold chevrons/badges, and soft wrap.
class CodeCanvas extends LeafRenderObjectWidget {
  const CodeCanvas({
    super.key,
    required this.snapshot,
    required this.tokens,
    this.fontSize = 13.5,
    this.fontLigatures = false,
    this.tabSize = 4,
    this.composingText = '',
    this.hasFocus = false,
    this.hoveredGutter,
    this.gutterPressed = false,
    this.gitLineChanges = const <int, String>{},
    this.suppressedDiagnosticLine,
    this.ctrlHoveredSymbol,
  });

  final EditorDisplaySnapshotDto snapshot;
  final MachTokens tokens;
  final double fontSize;
  final bool fontLigatures;
  final int tabSize;
  final String composingText;
  final bool hasFocus;
  final GutterHoverHit? hoveredGutter;
  final bool gutterPressed;
  final Map<int, String> gitLineChanges;
  final int? suppressedDiagnosticLine;
  final CtrlHoverSymbol? ctrlHoveredSymbol;

  @override
  RenderObject createRenderObject(BuildContext context) {
    return CodeCanvasRenderBox(
      snapshot: snapshot,
      tokens: tokens,
      fontSize: fontSize,
      fontLigatures: fontLigatures,
      tabSize: tabSize,
      composingText: composingText,
      hasFocus: hasFocus,
      hoveredGutter: hoveredGutter,
      gutterPressed: gutterPressed,
      gitLineChanges: gitLineChanges,
      suppressedDiagnosticLine: suppressedDiagnosticLine,
      ctrlHoveredSymbol: ctrlHoveredSymbol,
    );
  }

  @override
  void updateRenderObject(
    BuildContext context,
    covariant CodeCanvasRenderBox renderObject,
  ) {
    renderObject
      ..snapshot = snapshot
      ..tokens = tokens
      ..fontSize = fontSize
      ..fontLigatures = fontLigatures
      ..tabSize = tabSize
      ..composingText = composingText
      ..hasFocus = hasFocus
      ..hoveredGutter = hoveredGutter
      ..gutterPressed = gutterPressed
      ..gitLineChanges = gitLineChanges
      ..suppressedDiagnosticLine = suppressedDiagnosticLine
      ..ctrlHoveredSymbol = ctrlHoveredSymbol;
  }
}

// Line numbers and offsets change when scrolling or editing above a row.
// Only the text and the complete set of syntax spans affect its layout.
class _LineKey {
  const _LineKey(this.text, this.spans);

  final String text;
  final List<TokenSpanDto> spans;

  @override
  int get hashCode => text.hashCode;

  @override
  bool operator ==(Object other) {
    if (other is! _LineKey || text != other.text || spans.length != other.spans.length) {
      return false;
    }
    for (int i = 0; i < spans.length; i++) {
      final a = spans[i];
      final b = other.spans[i];
      if (a.startCol != b.startCol || a.endCol != b.endCol || a.kind != b.kind) {
        return false;
      }
    }
    return true;
  }
}

class _CachedLine {
  const _CachedLine(this.key, this.paragraph, this.isAscii, this.hasTabs, this.byteLength, this.indent);

  final _LineKey key;
  final ui.Paragraph paragraph;
  final bool isAscii;
  final bool hasTabs;
  final int byteLength;
  final int indent;
}

class CodeCanvasRenderBox extends RenderBox {
  CodeCanvasRenderBox({
    required EditorDisplaySnapshotDto snapshot,
    required MachTokens tokens,
    required double fontSize,
    bool fontLigatures = false,
    int tabSize = 4,
    String composingText = '',
    bool hasFocus = false,
    GutterHoverHit? hoveredGutter,
    bool gutterPressed = false,
    Map<int, String> gitLineChanges = const <int, String>{},
    int? suppressedDiagnosticLine,
    CtrlHoverSymbol? ctrlHoveredSymbol,
  }) {
    _snapshot = snapshot;
    _tokens = tokens;
    _fontSize = fontSize;
    _fontLigatures = fontLigatures;
    _tabSize = tabSize.clamp(1, 8);
    _composingText = composingText;
    _hasFocus = hasFocus;
    _hoveredGutter = hoveredGutter;
    _gutterPressed = gutterPressed;
    _gitLineChanges = gitLineChanges;
    _suppressedDiagnosticLine = suppressedDiagnosticLine;
    _ctrlHoveredSymbol = ctrlHoveredSymbol;
    _rebuildCachedStyles();
  }

  late EditorDisplaySnapshotDto _snapshot;
  late MachTokens _tokens;
  late double _fontSize;
  bool _fontLigatures = false;
  int _tabSize = 4;
  late String _composingText;
  late bool _hasFocus;
  GutterHoverHit? _hoveredGutter;
  CtrlHoverSymbol? _ctrlHoveredSymbol;
  bool _gutterPressed = false;
  Map<int, String> _gitLineChanges = const <int, String>{};
  int? _suppressedDiagnosticLine;
  double? _cachedCharWidth;
  String _codeFontFamily = kMachCodeFontFamilyNL;

  // Cached styles & bounded LRU paragraph cache for 120 Hz (<= 8 ms p99) painting.
  late ui.ParagraphStyle _codeParagraphStyle;
  late ui.ParagraphStyle _smallTextStyle;
  late ui.TextStyle _plainStyle;
  late ui.TextStyle _gutterActiveStyle;
  late ui.TextStyle _gutterMutedStyle;
  late Map<String, ui.TextStyle> _tokenStyles;
  late Paint _gitAddedPaint;
  late Paint _gitModifiedPaint;
  late Paint _gitDeletedPaint;
  late Paint _canvasBgPaint;
  late Paint _panelBgPaint;
  late Paint _gutterBorderPaint;
  late Paint _activeLinePaint;
  late Paint _selectionPaint;
  late Paint _caretPaint;
  late Paint _foldBadgePaint;
  late Paint _foldExpandedPaint;
  late Paint _foldCollapsedPaint;
  late Paint _indentGuidePaint;
  late Paint _activeIndentGuidePaint;
  late Paint _wordOccurPaint;
  late Paint _bracketFillPaint;
  late Paint _bracketStrokePaint;
  late Paint _errorPaint;

  static const int _maxParagraphCacheEntries = 512;
  final _codeParaCache = <_LineKey, _CachedLine>{};
  static const int _wrapGlyph = 10;
  static const int _glyphsPerStyle = _wrapGlyph + 1;
  final _gutterGlyphs = List<ui.Paragraph?>.filled(2 * _glyphsPerStyle, null);

  static const double gutterWidth = 84.0;
  static const double horizontalPadding = 12.0;
  static const double topPadding = 6.0;

  void _rebuildCachedStyles() {
    _clearParagraphCaches();
    _cachedCharWidth = null;
    final bool isLight = _tokens.brightness == Brightness.light;
    final FontWeight baseWeight = isLight ? FontWeight.w500 : FontWeight.w400;
    final FontWeight keywordWeight = isLight ? FontWeight.w600 : FontWeight.w500;
    final FontWeight gutterActiveWeight = isLight ? FontWeight.w600 : FontWeight.w500;
    // Ligatures off (default): the NL font has no ligatures, so no per-run
    // font features are needed. Ligatures on: regular font, unchanged.
    _codeFontFamily = machCodeFontFamily(ligatures: _fontLigatures);
    final String codeFamily = _codeFontFamily;
    final List<ui.FontFeature>? codeFontFeatures = null;

    _codeParagraphStyle = ui.ParagraphStyle(
      fontFamily: codeFamily,
      fontSize: _fontSize,
      fontWeight: baseWeight,
      maxLines: 1,
    );
    _smallTextStyle = ui.ParagraphStyle(
      fontFamily: codeFamily,
      fontSize: _fontSize - 1.0,
      fontWeight: baseWeight,
      textAlign: ui.TextAlign.left,
      maxLines: 1,
    );
    _plainStyle = ui.TextStyle(
      color: _tokens.textPrimary,
      fontFamily: codeFamily,
      fontFamilyFallback: kMachCodeFontFallback,
      fontWeight: baseWeight,
      fontFeatures: codeFontFeatures,
    );
    _gutterActiveStyle = ui.TextStyle(
      color: _tokens.textPrimary,
      fontFamily: codeFamily,
      fontFamilyFallback: kMachCodeFontFallback,
      fontWeight: gutterActiveWeight,
      fontFeatures: codeFontFeatures,
    );
    _gutterMutedStyle = ui.TextStyle(
      color: _tokens.textSecondary,
      fontFamily: codeFamily,
      fontFamilyFallback: kMachCodeFontFallback,
      fontWeight: baseWeight,
      fontFeatures: codeFontFeatures,
    );
    _tokenStyles = <String, ui.TextStyle>{
      'keyword': ui.TextStyle(
        color: _tokens.syntaxKeyword,
        fontFamily: codeFamily,
        fontFamilyFallback: kMachCodeFontFallback,
        fontWeight: keywordWeight,
        fontFeatures: codeFontFeatures,
      ),
      'type': ui.TextStyle(
        color: _tokens.syntaxType,
        fontFamily: codeFamily,
        fontFamilyFallback: kMachCodeFontFallback,
        fontWeight: baseWeight,
        fontFeatures: codeFontFeatures,
      ),
      'function': ui.TextStyle(
        color: _tokens.syntaxFunction,
        fontFamily: codeFamily,
        fontFamilyFallback: kMachCodeFontFallback,
        fontWeight: baseWeight,
        fontFeatures: codeFontFeatures,
      ),
      'string': ui.TextStyle(
        color: _tokens.syntaxString,
        fontFamily: codeFamily,
        fontFamilyFallback: kMachCodeFontFallback,
        fontWeight: baseWeight,
        fontFeatures: codeFontFeatures,
      ),
      'comment': ui.TextStyle(
        color: _tokens.syntaxComment,
        fontFamily: codeFamily,
        fontFamilyFallback: kMachCodeFontFallback,
        fontWeight: baseWeight,
        fontStyle: FontStyle.italic,
        fontFeatures: codeFontFeatures,
      ),
      'number': ui.TextStyle(
        color: _tokens.syntaxNumber,
        fontFamily: codeFamily,
        fontFamilyFallback: kMachCodeFontFallback,
        fontWeight: baseWeight,
        fontFeatures: codeFontFeatures,
      ),
    };
    _gitAddedPaint = Paint()..color = _tokens.runGreen.withValues(alpha: isLight ? 0.85 : 0.56);
    _gitModifiedPaint = Paint()..color = _tokens.accent.withValues(alpha: isLight ? 0.85 : 0.58);
    _gitDeletedPaint = Paint()..color = _tokens.errorRed.withValues(alpha: isLight ? 0.88 : 0.65);
    _canvasBgPaint = Paint()..color = _tokens.canvasBg;
    _panelBgPaint = Paint()..color = _tokens.panelBg;
    _gutterBorderPaint = Paint()
      ..color = _tokens.borderSubtle
      ..strokeWidth = 1.0;
    _activeLinePaint = Paint()..color = _tokens.activeLineBg;
    _selectionPaint = Paint()..color = _tokens.selectionBg;
    _caretPaint = Paint()..color = _tokens.accent;
    _foldBadgePaint = Paint()..color = _tokens.foldBadgeBg;
    _foldExpandedPaint = Paint()..color = _tokens.textSecondary;
    _foldCollapsedPaint = Paint()..color = _tokens.accent;
    _indentGuidePaint = Paint()
      ..color = _tokens.borderSubtle.withValues(alpha: isLight ? 0.65 : 0.45)
      ..strokeWidth = 1.0;
    _activeIndentGuidePaint = Paint()
      ..color = _tokens.accent.withValues(alpha: 0.45)
      ..strokeWidth = 1.2;
    _wordOccurPaint = Paint()..color = _tokens.foldBadgeBg;
    _bracketFillPaint = Paint()..color = _tokens.selectionBg;
    _bracketStrokePaint = Paint()
      ..color = _tokens.accent
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.0;
    _errorPaint = Paint()
      ..color = _tokens.errorRed
      ..strokeWidth = 1.5;
  }

  void _clearParagraphCaches() {
    for (final line in _codeParaCache.values) {
      line.paragraph.dispose();
    }
    _codeParaCache.clear();
    for (final glyph in _gutterGlyphs) {
      glyph?.dispose();
    }
    _gutterGlyphs.fillRange(0, _gutterGlyphs.length, null);
  }

  @override
  void dispose() {
    _clearParagraphCaches();
    super.dispose();
  }

  double get lineHeight => (_fontSize * 1.55).roundToDouble();

  double get charWidth {
    final double? cached = _cachedCharWidth;
    if (cached != null) return cached;
    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(_codeParagraphStyle)
      ..pushStyle(_plainStyle)
      ..addText('MMMMMMMMMM');
    final ui.Paragraph p = pb.build()..layout(const ui.ParagraphConstraints(width: 400));
    final double measured = p.longestLine > 0 ? p.longestLine / 10.0 : _fontSize * 0.60;
    p.dispose();
    _cachedCharWidth = measured;
    return measured;
  }

  EditorDisplaySnapshotDto get snapshot => _snapshot;
  set snapshot(EditorDisplaySnapshotDto value) {
    if (identical(_snapshot, value)) return;
    _snapshot = value;
    markNeedsPaint();
  }

  MachTokens get tokens => _tokens;
  set tokens(MachTokens value) {
    if (_tokens.id == value.id) return;
    _tokens = value;
    _rebuildCachedStyles();
    markNeedsPaint();
  }

  double get fontSize => _fontSize;
  set fontSize(double value) {
    if (_fontSize == value) return;
    _fontSize = value;
    _rebuildCachedStyles();
    markNeedsPaint();
  }

  bool get fontLigatures => _fontLigatures;
  set fontLigatures(bool value) {
    if (_fontLigatures == value) return;
    _fontLigatures = value;
    _rebuildCachedStyles();
    markNeedsPaint();
  }

  int get tabSize => _tabSize;
  set tabSize(int value) {
    final int clamped = value.clamp(1, 8);
    if (_tabSize == clamped) return;
    _tabSize = clamped;
    _clearParagraphCaches();
    markNeedsPaint();
  }

  String get composingText => _composingText;
  set composingText(String value) {
    if (_composingText == value) return;
    _composingText = value;
    markNeedsPaint();
  }

  bool get hasFocus => _hasFocus;
  set hasFocus(bool value) {
    if (_hasFocus == value) return;
    _hasFocus = value;
    markNeedsPaint();
  }

  set hoveredGutter(GutterHoverHit? value) {
    if (_hoveredGutter == value) return;
    _hoveredGutter = value;
    markNeedsPaint();
  }

  set ctrlHoveredSymbol(CtrlHoverSymbol? value) {
    if (_ctrlHoveredSymbol == value) return;
    _ctrlHoveredSymbol = value;
    markNeedsPaint();
  }

  /// Resolves the identifier token under [localPos] for `Ctrl+Hover` / `Ctrl+Click`.
  CtrlHoverSymbol? hitTestIdentifierSpan(Offset localPos) {
    if (localPos.dx <= gutterWidth || _snapshot.lines.isEmpty) return null;
    final int rowIdx = ((localPos.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) return null;
    final DisplayLineDto row = _snapshot.lines[rowIdx];
    final String text = row.text;
    if (text.isEmpty) return null;

    final double relX = localPos.dx - (gutterWidth + horizontalPadding);
    if (relX < 0) return null;
    final int visCol = (relX / charWidth).floor();
    final int charIdx = _visualColToLogicalIndex(text, visCol, _tabSize);
    if (charIdx < 0 || charIdx >= text.length) return null;

    bool isIdent(int codeUnit) =>
        (codeUnit >= 0x41 && codeUnit <= 0x5A) ||
        (codeUnit >= 0x61 && codeUnit <= 0x7A) ||
        (codeUnit >= 0x30 && codeUnit <= 0x39) ||
        codeUnit == 0x5F;

    if (!isIdent(text.codeUnitAt(charIdx))) return null;
    int start = charIdx;
    while (start > 0 && isIdent(text.codeUnitAt(start - 1))) {
      start--;
    }
    int end = charIdx + 1;
    while (end < text.length && isIdent(text.codeUnitAt(end))) {
      end++;
    }
    final String sym = text.substring(start, end);
    if (sym.isEmpty) return null;
    return CtrlHoverSymbol(
      lineNumber: row.lineNumber,
      startCol: start,
      endCol: end,
      symbol: sym,
    );
  }

  static int _visualColToLogicalIndex(String text, int targetVisCol, int tabSize) {
    int vis = 0;
    for (int i = 0; i < text.length; i++) {
      final int adv = text.codeUnitAt(i) == 0x09 ? (tabSize - (vis % tabSize)) : 1;
      if (targetVisCol < vis + adv) {
        return i;
      }
      vis += adv;
    }
    return text.length;
  }

  set gutterPressed(bool value) {
    if (_gutterPressed == value) return;
    _gutterPressed = value;
    markNeedsPaint();
  }

  set gitLineChanges(Map<int, String> value) {
    if (identical(_gitLineChanges, value)) return;
    _gitLineChanges = value;
    markNeedsPaint();
  }

  int? get suppressedDiagnosticLine => _suppressedDiagnosticLine;
  set suppressedDiagnosticLine(int? value) {
    if (_suppressedDiagnosticLine == value) return;
    _suppressedDiagnosticLine = value;
    markNeedsPaint();
  }

  /// Returns a [GutterHoverHit] when [localPosition] hovers over a clickable
  /// gutter control (git diff bar, run play icon, fold chevron, or breakpoint margin).
  GutterHoverHit? hitTestGutterAction(Offset localPosition) {
    final int rowIdx = ((localPosition.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) {
      return null;
    }
    final DisplayLineDto row = _snapshot.lines[rowIdx];
    if (hitTestGitGutter(localPosition) != null) {
      return GutterHoverHit(kind: 'git', lineNumber: row.lineNumber);
    }
    if (hitTestQuickFixLightbulb(localPosition) != null) {
      return GutterHoverHit(kind: 'quickfix', lineNumber: row.lineNumber);
    }
    if (hitTestRunGutter(localPosition) != null) {
      return GutterHoverHit(kind: 'run', lineNumber: row.lineNumber);
    }
    if (hitTestFoldChevron(localPosition) != null) {
      return GutterHoverHit(kind: 'fold', lineNumber: row.lineNumber);
    }
    if (hitTestBreakpointGutter(localPosition) != null) {
      return GutterHoverHit(kind: 'breakpoint', lineNumber: row.lineNumber);
    }
    return null;
  }

  String _effectiveGitKindForRow(DisplayLineDto row) {
    if (row.gitChangeKind.isNotEmpty) return row.gitChangeKind;
    if (_gitLineChanges.isEmpty) return '';
    return _gitLineChanges[row.lineNumber] ?? '';
  }

  String _effectiveGitKindForLine(int lineNumber) {
    for (final DisplayLineDto r in _snapshot.lines) {
      if (r.lineNumber == lineNumber && r.gitChangeKind.isNotEmpty) {
        return r.gitChangeKind;
      }
    }
    return _gitLineChanges[lineNumber] ?? '';
  }

  /// Returns 1-based line number if [localPosition] hits the active-line Quick-Fix Lightbulb.
  int? hitTestQuickFixLightbulb(Offset localPosition) {
    if (localPosition.dx < 14.0 || localPosition.dx > 28.0) {
      return null;
    }
    final int rowIdx = ((localPosition.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) {
      return null;
    }
    final DisplayLineDto row = _snapshot.lines[rowIdx];
    final bool isActive = (row.lineNumber - 1) == _snapshot.activeLine;
    if (!isActive || row.wrapSegment != 0) return null;
    if (!row.hasError && row.diagnostics.isEmpty) return null;
    return row.lineNumber;
  }

  /// Returns 1-based line number if [localPosition] hits a Git diff marker on the gutter edge.
  int? hitTestGitGutter(Offset localPosition) {
    if (localPosition.dx < gutterWidth - 6.0 || localPosition.dx > gutterWidth + 3.0) {
      return null;
    }
    final int rowIdx = ((localPosition.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) {
      return null;
    }
    final DisplayLineDto row = _snapshot.lines[rowIdx];
    if (row.gutterIcon.isNotEmpty && localPosition.dx < gutterWidth - 2.5) {
      return null;
    }
    if (_effectiveGitKindForRow(row).isEmpty) {
      return null;
    }
    return row.lineNumber;
  }

  /// Returns 0-based logical line if [localPosition] hits a foldable gutter chevron.
  int? hitTestFoldChevron(Offset localPosition) {
    if (localPosition.dx < gutterWidth - 31.0 || localPosition.dx > gutterWidth - 15.0) {
      return null;
    }
    final int rowIdx = ((localPosition.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) {
      return null;
    }
    final DisplayLineDto row = _snapshot.lines[rowIdx];
    if (!row.foldable && !row.folded) {
      return null;
    }
    return row.lineNumber - 1;
  }

  /// Returns (gutterIcon, gutterTarget) if [localPosition] hits an actionable Go/Flutter run icon.
  (String, String)? hitTestRunGutter(Offset localPosition) {
    if (localPosition.dx < gutterWidth - 15.0 || localPosition.dx > gutterWidth + 2.0) {
      return null;
    }
    final int rowIdx = ((localPosition.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) {
      return null;
    }
    final DisplayLineDto row = _snapshot.lines[rowIdx];
    if (row.gutterIcon.isEmpty) {
      return null;
    }
    return (row.gutterIcon, row.gutterTarget);
  }

  /// Returns 1-based line number if [localPosition] hits the left breakpoint gutter margin.
  int? hitTestBreakpointGutter(Offset localPosition) {
    if (localPosition.dx < 0 || localPosition.dx > 20.0) {
      return null;
    }
    final int rowIdx = ((localPosition.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) {
      return null;
    }
    return _snapshot.lines[rowIdx].lineNumber;
  }

  /// Returns the existing condition string for a 1-based line breakpoint (or '').
  String breakpointConditionForLine(int lineNumber) {
    for (final DisplayLineDto row in _snapshot.lines) {
      if (row.lineNumber == lineNumber && row.wrapSegment == 0) {
        return row.breakpointCondition;
      }
    }
    return '';
  }

  /// Computes local canvas coordinates immediately below the primary caret for
  /// anchoring inline Completion Popups and Hover Documentation cards.
  Offset caretLocalOffset() {
    final double rowH = lineHeight;
    final double glyphW = charWidth;
    final double codeStartX = gutterWidth + horizontalPadding;
    if (_snapshot.selections.isNotEmpty) {
      final SelectionViewDto sel = _snapshot.selections.first;
      for (int i = 0; i < _snapshot.lines.length; i++) {
        final DisplayLineDto row = _snapshot.lines[i];
        final int rowByteEnd = row.byteOffsetStart + utf8.encode(row.text).length;
        if (sel.headOffset >= row.byteOffsetStart && sel.headOffset <= rowByteEnd) {
          final int charCol = _byteColToUtf16Index(row.text, sel.headOffset - row.byteOffsetStart);
          final int visCol = row.text.contains('\t')
              ? _logicalToVisualCol(row.text, charCol, _tabSize)
              : charCol;
          return Offset(codeStartX + visCol * glyphW, topPadding + (i + 1) * rowH);
        }
      }
    }
    return Offset(codeStartX, topPadding + rowH);
  }

  void _paintDiagnosticSquiggle(Canvas canvas, double startX, double endX, double baseY, Color color) {
    final double width = math.max(charWidth, endX - startX);
    final Path wave = Path()..moveTo(startX, baseY);
    const double step = 3.0;
    bool up = true;
    for (double x = startX + step; x <= startX + width + step; x += step) {
      wave.lineTo(math.min(x, startX + width), up ? baseY - 2.0 : baseY + 0.5);
      up = !up;
    }
    canvas.drawPath(
      wave,
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.25
        ..isAntiAlias = true,
    );
  }

  /// Resolves [localPosition] inside the canvas to a logical line, byte col, and byte offset.
  CanvasHitPosition? hitTestPosition(Offset localPosition) {
    if (_snapshot.lines.isEmpty) return null;
    final int rowIdx =
        (((localPosition.dy - topPadding) / lineHeight).floor()).clamp(0, _snapshot.lines.length - 1);
    final DisplayLineDto row = _snapshot.lines[rowIdx];
    final double textStartX = gutterWidth + horizontalPadding;
    final double relX = math.max(0.0, localPosition.dx - textStartX);
    final double targetVisualCol = relX / math.max(1.0, charWidth);
    final int utf16Col = row.text.contains('\t')
        ? _visualToLogicalCol(row.text, targetVisualCol, _tabSize)
        : targetVisualCol.round().clamp(0, row.text.length);
    final int byteInRow = _utf16IndexToByteCol(row.text, utf16Col);
    return CanvasHitPosition(
      logicalLine: row.lineNumber - 1,
      col: row.colOffsetStart + byteInRow,
      byteOffset: row.byteOffsetStart + byteInRow,
    );
  }

  @override
  bool get sizedByParent => true;

  @override
  bool hitTestSelf(Offset position) => true;

  /// Returns the cached paragraph width for [lineText] (used in resize regression tests).
  double? debugCachedLineWidth(String lineText, {List<TokenSpanDto> spans = const []}) {
    return _codeParaCache[_LineKey(lineText, spans)]?.paragraph.longestLine;
  }

  /// Number of visible rows fitting in the current painted viewport height.
  int get visibleLineCount =>
      hasSize ? ((size.height - topPadding) / lineHeight).floor().clamp(1, 500) : 40;

  @override
  Size computeDryLayout(BoxConstraints constraints) => constraints.biggest;

  @override
  void performResize() {
    super.performResize();
    markNeedsPaint();
  }

  @override
  void describeSemanticsConfiguration(SemanticsConfiguration config) {
    super.describeSemanticsConfiguration(config);
    config
      ..isSemanticBoundary = true
      ..isReadOnly = false
      ..isFocused = _hasFocus
      ..textDirection = ui.TextDirection.ltr
      ..label = 'Code editor: ${_snapshot.path} (${_snapshot.language}), '
          'line ${_snapshot.activeLine + 1} of ${_snapshot.totalLines}';
  }

  @override
  void paint(PaintingContext context, Offset offset) {
    final Canvas canvas = context.canvas;
    final Rect bounds = offset & size;
    canvas.save();
    canvas.clipRect(bounds);

    // 1. Canvas & Gutter surfaces from theme tokens
    canvas.drawRect(bounds, _canvasBgPaint);
    final Rect gutterRect = Rect.fromLTWH(
      offset.dx,
      offset.dy,
      gutterWidth,
      size.height,
    );
    canvas.drawRect(gutterRect, _panelBgPaint);
    canvas.drawLine(
      Offset(offset.dx + gutterWidth, offset.dy),
      Offset(offset.dx + gutterWidth, offset.dy + size.height),
      _gutterBorderPaint,
    );

    final double rowH = lineHeight;
    final double glyphW = charWidth;
    final double codeStartX = offset.dx + gutterWidth + horizontalPadding;
    final double maxCodeWidth =
        (size.width - gutterWidth - horizontalPadding * 2).clamp(40.0, 10000.0);

    final Paint activeLinePaint = _activeLinePaint;
    final Paint selectionPaint = _selectionPaint;
    final Paint caretPaint = _caretPaint;
    final Paint foldBadgePaint = _foldBadgePaint;
    final Paint foldExpandedPaint = _foldExpandedPaint;
    final Paint foldCollapsedPaint = _foldCollapsedPaint;
    final Paint indentGuidePaint = _indentGuidePaint;
    final Paint activeIndentGuidePaint = _activeIndentGuidePaint;
    final Paint wordOccurPaint = _wordOccurPaint;
    final Paint bracketFillPaint = _bracketFillPaint;
    final Paint bracketStrokePaint = _bracketStrokePaint;
    final Paint errorPaint = _errorPaint;

    // Fast O(visible rows) bracket match, active indent level, & caret-word occurrence detection.
    final ((int, int), (int, int))? bracketPair = _findVisibleBracketPair();
    int activeIndentStop = 0;
    for (final DisplayLineDto r in _snapshot.lines) {
      if ((r.lineNumber - 1) == _snapshot.activeLine && r.wrapSegment == 0) {
        final int lead = _leadingVisualIndentCols(r.text, _tabSize);
        if (lead >= _tabSize) {
          activeIndentStop = (lead ~/ _tabSize) * _tabSize;
        }
        break;
      }
    }
    final String? caretWord = _extractCaretWord();

    for (int i = 0; i < _snapshot.lines.length; i++) {
      final double rowTop = offset.dy + i * rowH + topPadding;
      if (rowTop > offset.dy + size.height) break;

      final DisplayLineDto row = _snapshot.lines[i];
      final bool isActive = (row.lineNumber - 1) == _snapshot.activeLine;
      final line = _getTokenizedLine(row);
      final bool isAscii = line.isAscii;
      final bool hasTabs = line.hasTabs;
      final int rowByteEnd = row.byteOffsetStart + line.byteLength;

      if (row.isDebugActiveLine) {
        canvas.drawRect(
          Rect.fromLTWH(
            offset.dx + gutterWidth + 1.0,
            rowTop,
            size.width - gutterWidth - 1.0,
            rowH,
          ),
          Paint()..color = _tokens.accent.withValues(alpha: 0.18),
        );
        canvas.drawRect(
          Rect.fromLTWH(offset.dx + gutterWidth + 1.0, rowTop, 2.5, rowH),
          Paint()..color = _tokens.accent,
        );
      } else if (isActive) {
        canvas.drawRect(
          Rect.fromLTWH(
            offset.dx + gutterWidth + 1.0,
            rowTop,
            size.width - gutterWidth - 1.0,
            rowH,
          ),
          activeLinePaint,
        );
      }

      // 2. Multi-cursor / rectangular selection highlights overlapping this row
      for (final SelectionViewDto sel in _snapshot.selections) {
        if (sel.isCollapsed) continue;
        final int overlapStart = math.max(sel.lo, row.byteOffsetStart);
        final int overlapEnd = math.min(sel.hi, rowByteEnd);
        if (overlapEnd > overlapStart) {
          final int sIdx = isAscii
              ? (overlapStart - row.byteOffsetStart)
              : _byteColToUtf16Index(row.text, overlapStart - row.byteOffsetStart);
          final int eIdx = isAscii
              ? (overlapEnd - row.byteOffsetStart)
              : _byteColToUtf16Index(row.text, overlapEnd - row.byteOffsetStart);
          final int sVis = hasTabs ? _logicalToVisualCol(row.text, sIdx, _tabSize) : sIdx;
          final int eVis = hasTabs ? _logicalToVisualCol(row.text, eIdx, _tabSize) : eIdx;
          final double leftX = codeStartX + sVis * glyphW;
          final double width = math.max(glyphW * 0.5, (eVis - sVis) * glyphW);
          canvas.drawRect(
            Rect.fromLTWH(leftX, rowTop, width, rowH),
            selectionPaint,
          );
        } else if (sel.lo <= rowByteEnd && sel.hi > rowByteEnd && row.text.isEmpty) {
          canvas.drawRect(
            Rect.fromLTWH(codeStartX, rowTop, glyphW * 0.6, rowH),
            selectionPaint,
          );
        }
      }

      // 2a. Subtle vertical indent guides at each leading tab stop (active block guide highlighted)
      for (int gCol = _tabSize; gCol <= line.indent; gCol += _tabSize) {
        final double gx = codeStartX + gCol * glyphW;
        final Paint gPaint =
            gCol == activeIndentStop ? activeIndentGuidePaint : indentGuidePaint;
        canvas.drawLine(Offset(gx, rowTop), Offset(gx, rowTop + rowH), gPaint);
      }

      // 2a-ii. Subtle word occurrence highlights matching the identifier under primary caret
      if (caretWord != null && row.text.contains(caretWord)) {
        final int wLen = caretWord.length;
        int searchAt = 0;
        while (searchAt <= row.text.length - wLen) {
          final int hit = row.text.indexOf(caretWord, searchAt);
          if (hit < 0) break;
          final bool leftOk = hit == 0 || !_isIdentCharCode(row.text.codeUnitAt(hit - 1));
          final bool rightOk =
              hit + wLen == row.text.length || !_isIdentCharCode(row.text.codeUnitAt(hit + wLen));
          if (leftOk && rightOk) {
            final int sVis = hasTabs ? _logicalToVisualCol(row.text, hit, _tabSize) : hit;
            final int eVis = hasTabs ? _logicalToVisualCol(row.text, hit + wLen, _tabSize) : (hit + wLen);
            canvas.drawRRect(
              RRect.fromRectAndRadius(
                Rect.fromLTWH(codeStartX + sVis * glyphW, rowTop + 1.0, (eVis - sVis) * glyphW, rowH - 2.0),
                const Radius.circular(2.5),
              ),
              wordOccurPaint,
            );
          }
          searchAt = hit + wLen;
        }
      }

      // 2a-iii. Matching bracket highlight boxes for `( )`, `{ }`, `[ ]`
      if (bracketPair != null) {
        final (int, int) p1 = bracketPair.$1;
        final (int, int) p2 = bracketPair.$2;
        for (final (int, int) bp in <(int, int)>[p1, p2]) {
          if (bp.$1 == i && bp.$2 >= 0 && bp.$2 < row.text.length) {
            final int bVis = hasTabs ? _logicalToVisualCol(row.text, bp.$2, _tabSize) : bp.$2;
            final RRect br = RRect.fromRectAndRadius(
              Rect.fromLTWH(codeStartX + bVis * glyphW, rowTop + 1.0, glyphW, rowH - 2.0),
              const Radius.circular(2.0),
            );
            canvas.drawRRect(br, bracketFillPaint);
            canvas.drawRRect(br, bracketStrokePaint);
          }
        }
      }

      // 2b. Coverage gutter stripe (`covered` -> runGreen, `uncovered` -> errorRed)
      //     or subtle, seamlessly-joined Git gutter change bars (clickable for inline hunk popover).
      final String gitKind = _effectiveGitKindForRow(row);
      if (row.coverage.isNotEmpty && row.wrapSegment == 0) {
        final Color covColor =
            row.coverage == 'covered' ? _tokens.runGreen : _tokens.errorRed;
        canvas.drawRect(
          Rect.fromLTWH(offset.dx + 1.0, rowTop + 1.0, 3.0, rowH - 2.0),
          Paint()..color = covColor,
        );
      } else if (gitKind.isNotEmpty) {
        final bool gitHovered = _hoveredGutter?.kind == 'git' &&
            _hoveredGutter?.lineNumber == row.lineNumber;
        if (gitKind == 'deleted') {
          if (row.wrapSegment == 0) {
            final double tipX = offset.dx + gutterWidth - 0.5;
            final double baseX = tipX - (gitHovered ? 5.5 : 4.0);
            final double midY = rowTop + rowH - 2.5;
            final Path notch = Path()
              ..moveTo(baseX, midY - (gitHovered ? 3.5 : 2.5))
              ..lineTo(tipX, midY)
              ..lineTo(baseX, midY + (gitHovered ? 3.5 : 2.5))
              ..close();
            canvas.drawPath(notch, _gitDeletedPaint);
          }
        } else if (gitKind == 'added' || gitKind == 'modified') {
          final List<DisplayLineDto> visibleRows = _snapshot.lines;
          final bool prevVisibleSame = i > 0 &&
              (visibleRows[i - 1].lineNumber == row.lineNumber ||
                  (visibleRows[i - 1].lineNumber == row.lineNumber - 1 &&
                      _effectiveGitKindForRow(visibleRows[i - 1]) == gitKind));
          if (!prevVisibleSame) {
            int endIdx = i;
            while (endIdx + 1 < visibleRows.length) {
              final int curLine = visibleRows[endIdx].lineNumber;
              final int nextLine = visibleRows[endIdx + 1].lineNumber;
              if (nextLine == curLine ||
                  (nextLine == curLine + 1 && _effectiveGitKindForRow(visibleRows[endIdx + 1]) == gitKind)) {
                endIdx++;
              } else {
                break;
              }
            }
            final bool continuesAbove =
                row.wrapSegment > 0 || _effectiveGitKindForLine(row.lineNumber - 1) == gitKind;
            final int endLine = visibleRows[endIdx].lineNumber;
            final bool continuesBelow = _effectiveGitKindForLine(endLine + 1) == gitKind;
            final double barWidth = gitHovered ? 3.5 : 2.5;
            final double barLeft = offset.dx + gutterWidth - barWidth - 0.5;
            final double barRight = barLeft + barWidth;
            final double barTop = continuesAbove ? rowTop : rowTop + 2.0;
            final double endRowBottom = offset.dy + topPadding + (endIdx + 1) * rowH;
            final double barBottom = continuesBelow ? endRowBottom : endRowBottom - 2.0;
            final Paint barPaint =
                gitKind == 'added' ? _gitAddedPaint : _gitModifiedPaint;
            final Radius topR = continuesAbove ? Radius.zero : const Radius.circular(1.2);
            final Radius botR = continuesBelow ? Radius.zero : const Radius.circular(1.2);
            canvas.drawRRect(
              RRect.fromLTRBAndCorners(
                barLeft,
                barTop,
                barRight,
                barBottom,
                topLeft: topR,
                topRight: topR,
                bottomLeft: botR,
                bottomRight: botR,
              ),
              barPaint,
            );
          }
        }
      }

      // 3. Breakpoint dot, Debug execution arrow, and Bookmark ribbon in left gutter margin
      final bool bpHovered = row.wrapSegment == 0 &&
          _hoveredGutter?.kind == 'breakpoint' &&
          _hoveredGutter?.lineNumber == row.lineNumber;
      if ((row.hasBreakpoint || bpHovered) && row.wrapSegment == 0) {
        final Offset bpCenter = Offset(offset.dx + 10.0, rowTop + rowH / 2);
        if (bpHovered) {
          canvas.drawCircle(
            bpCenter,
            6.5,
            Paint()..color = _gutterPressed ? _tokens.selectionBg : _tokens.foldBadgeBg,
          );
        }
        if (row.hasBreakpoint) {
          canvas.drawCircle(bpCenter, 4.5, Paint()..color = _tokens.errorRed);
          if (row.breakpointCondition.isNotEmpty) {
            canvas.drawCircle(bpCenter, 1.8, Paint()..color = _tokens.canvasBg);
          }
        } else if (bpHovered) {
          canvas.drawCircle(
            bpCenter,
            4.0,
            Paint()..color = _tokens.errorRed.withValues(alpha: 0.45),
          );
        }
      }
      if (row.isDebugActiveLine && row.wrapSegment == 0) {
        final double ax = offset.dx + (row.hasBreakpoint ? 17.0 : 8.0);
        final double cy = rowTop + rowH / 2;
        final Path arrow = Path()
          ..moveTo(ax, cy - 4.0)
          ..lineTo(ax + 6.5, cy)
          ..lineTo(ax, cy + 4.0)
          ..close();
        canvas.drawPath(arrow, Paint()..color = _tokens.accent);
      } else if (row.hasBookmark && row.wrapSegment == 0) {
        final double bx = offset.dx + (row.hasBreakpoint ? 17.5 : 7.0);
        final double by = rowTop + (rowH - 10.0) / 2;
        final Path ribbon = Path()
          ..moveTo(bx, by)
          ..lineTo(bx + 7.0, by)
          ..lineTo(bx + 7.0, by + 10.0)
          ..lineTo(bx + 3.5, by + 7.2)
          ..lineTo(bx, by + 10.0)
          ..close();
        canvas.drawPath(ribbon, Paint()..color = _tokens.syntaxFunction);
        if (row.bookmarkMnemonic.isNotEmpty) {
          final ui.Paragraph mnemPara = _buildEphemeralLeftParagraph(
            row.bookmarkMnemonic,
            ui.TextStyle(
              color: _tokens.canvasBg,
              fontFamily: 'JetBrainsMono',
              fontSize: 7.5,
              fontWeight: FontWeight.w700,
            ),
            12.0,
          );
          canvas.drawParagraph(mnemPara, Offset(bx + 1.4, by + 0.2));
          mnemPara.dispose();
        }
      }

      // 3b. Active-line Quick-Fix Lightbulb (`Alt+Enter`) on lines with diagnostics
      final bool suppressQuickFixOnRow = _suppressedDiagnosticLine != null &&
          (row.lineNumber == _suppressedDiagnosticLine ||
              row.lineNumber == _suppressedDiagnosticLine! + 1);
      if (isActive &&
          row.wrapSegment == 0 &&
          !suppressQuickFixOnRow &&
          (row.hasError || row.diagnostics.isNotEmpty)) {
        final bool qfHovered = _hoveredGutter?.kind == 'quickfix' &&
            _hoveredGutter?.lineNumber == row.lineNumber;
        final Offset bulbCenter = Offset(offset.dx + 20.5, rowTop + rowH / 2 - 1.0);
        final Color bulbColor =
            row.hasError ? _tokens.errorRed : _tokens.syntaxFunction;
        if (qfHovered) {
          canvas.drawCircle(
            bulbCenter,
            7.0,
            Paint()..color = _tokens.foldBadgeBg,
          );
        }
        canvas.drawCircle(bulbCenter, 3.6, Paint()..color = bulbColor);
        canvas.drawRect(
          Rect.fromCenter(
            center: Offset(bulbCenter.dx, bulbCenter.dy + 4.3),
            width: 3.6,
            height: 2.0,
          ),
          Paint()..color = bulbColor.withValues(alpha: 0.85),
        );
      }

      _paintLineNumber(canvas, row, isActive, offset.dx + 4.0, rowTop + 2.0);

      // 4. Crisp vector fold chevron (`▸` collapsed / `▾` expanded) with hover/click pill
      if (row.foldable || row.folded) {
        final Offset foldCenter = Offset(offset.dx + gutterWidth - 22.0, rowTop + rowH / 2);
        final bool foldHovered = _hoveredGutter?.kind == 'fold' &&
            _hoveredGutter?.lineNumber == row.lineNumber;
        if (foldHovered) {
          final RRect pill = RRect.fromRectAndRadius(
            Rect.fromCenter(center: foldCenter, width: 15.0, height: 15.0),
            const Radius.circular(3.5),
          );
          canvas.drawRRect(
            pill,
            Paint()..color = _gutterPressed ? _tokens.selectionBg : _tokens.foldBadgeBg,
          );
          canvas.drawRRect(
            pill,
            Paint()
              ..color = _gutterPressed ? _tokens.accent : _tokens.borderSubtle
              ..style = PaintingStyle.stroke
              ..strokeWidth = 0.9,
          );
        }
        _paintFoldChevron(
          canvas,
          foldCenter,
          row.folded,
          foldHovered
              ? (Paint()..color = _tokens.textPrimary)
              : (row.folded ? foldCollapsedPaint : foldExpandedPaint),
        );
      }

      // 5. Actionable gutter icon (Go `main()` / `TestX` / `t.Run` / Flutter `Widget`) with hover/click pill
      if (row.gutterIcon.isNotEmpty) {
        final Offset runCenter = Offset(offset.dx + gutterWidth - 8.5, rowTop + rowH / 2);
        final bool runHovered = _hoveredGutter?.kind == 'run' &&
            _hoveredGutter?.lineNumber == row.lineNumber;
        if (runHovered) {
          final RRect pill = RRect.fromRectAndRadius(
            Rect.fromCenter(center: runCenter, width: 16.0, height: 16.0),
            const Radius.circular(3.5),
          );
          canvas.drawRRect(
            pill,
            Paint()..color = _gutterPressed ? _tokens.selectionBg : _tokens.foldBadgeBg,
          );
          canvas.drawRRect(
            pill,
            Paint()
              ..color = _gutterPressed ? _tokens.runGreen : _tokens.borderSubtle
              ..style = PaintingStyle.stroke
              ..strokeWidth = 0.9,
          );
        }
        _paintGutterIcon(
          canvas,
          runCenter,
          row.gutterIcon,
          highlighted: runHovered,
        );
      }

      // 6. Syntax-highlighted source line via cached ParagraphBuilder
      final ui.Paragraph codePara = line.paragraph;
      canvas.drawParagraph(codePara, Offset(codeStartX, rowTop + 2.0));

      // 6b. Live diagnostic squiggle underlines (error / warning / info)
      //     Suppressed briefly on the line being actively typed so unfinished
      //     expressions do not flash red mid-keystroke.
      final bool suppressDiagsOnRow = _suppressedDiagnosticLine != null &&
          (row.lineNumber == _suppressedDiagnosticLine ||
              row.lineNumber == _suppressedDiagnosticLine! + 1);
      if (!suppressDiagsOnRow && row.diagnostics.isNotEmpty) {
        for (final DiagnosticSpanDto dg in row.diagnostics) {
          final int sIdx = isAscii
              ? dg.startCol.clamp(0, row.text.length)
              : _byteColToUtf16Index(row.text, dg.startCol);
          final int eIdx = isAscii
              ? math.max(sIdx + 1, dg.endCol.clamp(0, row.text.length))
              : math.max(sIdx + 1, _byteColToUtf16Index(row.text, dg.endCol));
          final int sVis = hasTabs ? _logicalToVisualCol(row.text, sIdx, _tabSize) : sIdx;
          final int eVis = hasTabs ? _logicalToVisualCol(row.text, eIdx, _tabSize) : eIdx;
          final Color sqColor = dg.severity == 'error'
              ? _tokens.errorRed
              : (dg.severity == 'warning' ? _tokens.syntaxFunction : _tokens.accent);
          _paintDiagnosticSquiggle(
            canvas,
            codeStartX + sVis * glyphW,
            codeStartX + eVis * glyphW,
            rowTop + rowH - 2.5,
            sqColor,
          );
        }
      }

      // 7. Folded line badge (`… N lines`)
      if (row.folded && row.foldHiddenLines > 0) {
        final String badgeText = ' … ${row.foldHiddenLines} lines ';
        final double badgeX = codeStartX + codePara.longestLine + 8.0;
        final ui.Paragraph badgePara = _buildEphemeralLeftParagraph(
          badgeText,
          _gutterMutedStyle,
          140.0,
        );
        final RRect badgeRect = RRect.fromRectAndRadius(
          Rect.fromLTWH(badgeX, rowTop + 2.0, badgePara.longestLine + 4.0, rowH - 4.0),
          Radius.circular(_tokens.cornerRadius / 2),
        );
        canvas.drawRRect(badgeRect, foldBadgePaint);
        canvas.drawParagraph(badgePara, Offset(badgeX + 2.0, rowTop + 3.0));
        badgePara.dispose();
      }

      // 7b. Inline debug values, pprof CPU/allocation hint pill & LSP Inlay Hints
      double trailingHintX = codeStartX + codePara.longestLine + 14.0;
      if (row.debugInlineValues.isNotEmpty && row.wrapSegment == 0) {
        final String dbgText = '  ${row.debugInlineValues}  ';
        final ui.Paragraph dbgPara = _buildEphemeralLeftParagraph(
          dbgText,
          ui.TextStyle(
            color: _tokens.accent,
            fontFamily: _codeFontFamily,
            fontSize: math.max(10.0, _fontSize - 2.0),
          ),
          420.0,
        );
        final double pillW = dbgPara.longestLine + 4.0;
        if (trailingHintX + pillW < size.width - 8.0) {
          final RRect dbgRect = RRect.fromRectAndRadius(
            Rect.fromLTWH(trailingHintX, rowTop + 2.0, pillW, rowH - 4.0),
            Radius.circular(_tokens.cornerRadius / 2),
          );
          canvas.drawRRect(dbgRect, Paint()..color = _tokens.accent.withValues(alpha: 0.14));
          canvas.drawParagraph(dbgPara, Offset(trailingHintX + 2.0, rowTop + 3.0));
          trailingHintX += pillW + 8.0;
        }
        dbgPara.dispose();
      }
      if (row.inlineHint.isNotEmpty && row.wrapSegment == 0) {
        final String hintText = ' ${row.inlineHint} ';
        final ui.Paragraph hintPara = _buildEphemeralLeftParagraph(
          hintText,
          _gutterMutedStyle,
          260.0,
        );
        final RRect hintRect = RRect.fromRectAndRadius(
          Rect.fromLTWH(trailingHintX, rowTop + 2.0, hintPara.longestLine + 4.0, rowH - 4.0),
          Radius.circular(_tokens.cornerRadius / 2),
        );
        canvas.drawRRect(hintRect, foldBadgePaint);
        canvas.drawParagraph(hintPara, Offset(trailingHintX + 2.0, rowTop + 3.0));
        trailingHintX += hintPara.longestLine + 10.0;
        hintPara.dispose();
      }
      if (row.inlayHints.isNotEmpty && row.wrapSegment == 0) {
        for (final InlayHintSpanDto ih in row.inlayHints) {
          final String ihText = ' ${ih.label} ';
          final ui.Paragraph ihPara = _buildEphemeralLeftParagraph(
            ihText,
            _gutterMutedStyle,
            220.0,
          );
          final double pillW = ihPara.longestLine + 4.0;
          if (trailingHintX + pillW < size.width - 8.0) {
            final RRect ihRect = RRect.fromRectAndRadius(
              Rect.fromLTWH(trailingHintX, rowTop + 2.5, pillW, rowH - 5.0),
              Radius.circular(_tokens.cornerRadius / 2),
            );
            canvas.drawRRect(ihRect, foldBadgePaint);
            canvas.drawParagraph(ihPara, Offset(trailingHintX + 2.0, rowTop + 3.0));
            trailingHintX += pillW + 6.0;
          }
          ihPara.dispose();
        }
      }

      // 7c. Ctrl+Hover symbol underline for Ctrl+Click Go-to-Definition
      if (_ctrlHoveredSymbol != null &&
          _ctrlHoveredSymbol!.lineNumber == row.lineNumber &&
          row.wrapSegment == 0) {
        final int sCol = _ctrlHoveredSymbol!.startCol.clamp(0, row.text.length);
        final int eCol = _ctrlHoveredSymbol!.endCol.clamp(sCol, row.text.length);
        if (eCol > sCol) {
          final int visStart =
              hasTabs ? _logicalToVisualCol(row.text, sCol, _tabSize) : sCol;
          final int visEnd =
              hasTabs ? _logicalToVisualCol(row.text, eCol, _tabSize) : eCol;
          final double ux1 = codeStartX + visStart * glyphW;
          final double ux2 = codeStartX + visEnd * glyphW;
          canvas.drawLine(
            Offset(ux1, rowTop + rowH - 2.0),
            Offset(ux2, rowTop + rowH - 2.0),
            Paint()
              ..color = _tokens.accent
              ..strokeWidth = 1.5,
          );
        }
      }

      // 8. Multi-cursor carets & IME preedit underline
      for (int sIdx = 0; sIdx < _snapshot.selections.length; sIdx++) {
        final SelectionViewDto sel = _snapshot.selections[sIdx];
        if (sel.headOffset >= row.byteOffsetStart && sel.headOffset <= rowByteEnd) {
          final int charCol = isAscii
              ? (sel.headOffset - row.byteOffsetStart)
              : _byteColToUtf16Index(row.text, sel.headOffset - row.byteOffsetStart);
          final int visCol = hasTabs ? _logicalToVisualCol(row.text, charCol, _tabSize) : charCol;
          final double caretX = codeStartX + visCol * glyphW;
          canvas.drawRect(
            Rect.fromLTWH(caretX, rowTop + 2.0, _hasFocus ? 2.0 : 1.2, rowH - 4.0),
            caretPaint,
          );
          if (sIdx == 0 && _composingText.isNotEmpty) {
            final ui.Paragraph compPara = _buildEphemeralLeftParagraph(
              _composingText,
              _plainStyle,
              maxCodeWidth,
            );
            canvas.drawRect(
              Rect.fromLTWH(caretX, rowTop + 1.0, compPara.longestLine + 2.0, rowH - 2.0),
              selectionPaint,
            );
            canvas.drawParagraph(compPara, Offset(caretX + 1.0, rowTop + 2.0));
            canvas.drawLine(
              Offset(caretX, rowTop + rowH - 2.0),
              Offset(caretX + compPara.longestLine + 2.0, rowTop + rowH - 2.0),
              Paint()
                ..color = _tokens.accent
                ..strokeWidth = 1.5,
            );
            compPara.dispose();
          }
        }
      }

      if (!suppressDiagsOnRow && row.hasError) {
        canvas.drawLine(
          Offset(codeStartX, rowTop + rowH - 2.0),
          Offset(codeStartX + codePara.longestLine, rowTop + rowH - 2.0),
          errorPaint,
        );
      }
    }

    canvas.restore();
  }

  void _paintFoldChevron(Canvas canvas, Offset center, bool folded, Paint paint) {
    final Path chevron = Path();
    if (folded) {
      chevron
        ..moveTo(center.dx - 2.5, center.dy - 4.0)
        ..lineTo(center.dx + 3.0, center.dy)
        ..lineTo(center.dx - 2.5, center.dy + 4.0)
        ..close();
    } else {
      chevron
        ..moveTo(center.dx - 4.0, center.dy - 2.5)
        ..lineTo(center.dx + 4.0, center.dy - 2.5)
        ..lineTo(center.dx, center.dy + 3.0)
        ..close();
    }
    canvas.drawPath(chevron, paint);
  }

  void _paintGutterIcon(Canvas canvas, Offset center, String iconKind, {bool highlighted = false}) {
    if (iconKind == 'flutter.widget') {
      canvas.drawCircle(center, highlighted ? 4.5 : 4.0, Paint()..color = _tokens.accent);
      return;
    }
    final double s = highlighted ? 1.15 : 1.0;
    final Path play = Path()
      ..moveTo(center.dx - 3.0 * s, center.dy - 4.0 * s)
      ..lineTo(center.dx + 4.0 * s, center.dy)
      ..lineTo(center.dx - 3.0 * s, center.dy + 4.0 * s)
      ..close();
    canvas.drawPath(play, Paint()..color = _tokens.runGreen);
  }

  // Shape only the ten digits and the wrap marker in each gutter style.
  // Reuse them even when jumping to a completely new viewport.
  void _paintLineNumber(Canvas canvas, DisplayLineDto row, bool active, double x, double y) {
    const double available = gutterWidth - 40.0;
    if (row.wrapSegment != 0) {
      final glyph = _gutterGlyph(_wrapGlyph, active);
      canvas.drawParagraph(glyph, Offset(x + available - glyph.longestLine, y));
      return;
    }

    // JetBrains Mono has tabular digits. Fit wide numbers inside the
    // gutter even at large font sizes without dropping any leading digits.
    int number = row.lineNumber;
    int digits = 1;
    for (int n = number; n >= 10; n ~/= 10) {
      digits++;
    }
    final double step = _gutterGlyph(0, active).longestLine;
    final double width = digits * step;
    if (width > available) {
      canvas.save();
      canvas.translate(x, y);
      canvas.scale(available / width, 1);
      x = width;
      y = 0;
    } else {
      x += available;
    }
    do {
      x -= step;
      canvas.drawParagraph(_gutterGlyph(number % 10, active), Offset(x, y));
      number ~/= 10;
    } while (number > 0);
    if (width > available) canvas.restore();
  }

  ui.Paragraph _gutterGlyph(int digit, bool active) {
    final int index = active ? _glyphsPerStyle + digit : digit;
    final cached = _gutterGlyphs[index];
    if (cached != null) return cached;
    final pb = ui.ParagraphBuilder(_smallTextStyle)
      ..pushStyle(active ? _gutterActiveStyle : _gutterMutedStyle)
      ..addText(digit == _wrapGlyph ? '↳' : digit.toString());
    return _gutterGlyphs[index] = pb.build()
      ..layout(const ui.ParagraphConstraints(width: double.infinity));
  }

  ui.Paragraph _buildEphemeralLeftParagraph(String text, ui.TextStyle style, double width) {
    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(_smallTextStyle)
      ..pushStyle(style)
      ..addText(text);
    return pb.build()..layout(ui.ParagraphConstraints(width: width));
  }

  _CachedLine _getTokenizedLine(DisplayLineDto row) {
    final key = _LineKey(row.text, row.tokens);
    final cached = _codeParaCache.remove(key);
    if (cached != null) {
      _codeParaCache[cached.key] = cached;
      return cached;
    }
    return _buildLine(key);
  }

  _CachedLine _buildLine(_LineKey key) {
    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(_codeParagraphStyle);
    final String src = key.text;
    final bool isAscii = _isAscii(src);
    final bool hasTabs = src.contains('\t');
    int visCol = 0;
    void addSpanText(String chunk) {
      if (!hasTabs) {
        pb.addText(chunk);
        return;
      }
      final (String expanded, int nextCol) = _expandTabsSegment(chunk, visCol, _tabSize);
      visCol = nextCol;
      pb.addText(expanded);
    }

    if (src.isEmpty || key.spans.isEmpty) {
      pb.pushStyle(_plainStyle);
      addSpanText(src);
    } else {
      int cursor = 0;
      for (final TokenSpanDto tok in key.spans) {
        final int s = (isAscii ? tok.startCol : _byteColToUtf16Index(src, tok.startCol))
            .clamp(cursor, src.length);
        final int e = (isAscii ? tok.endCol : _byteColToUtf16Index(src, tok.endCol))
            .clamp(s, src.length);
        if (s > cursor) {
          pb.pushStyle(_plainStyle);
          addSpanText(src.substring(cursor, s));
          pb.pop();
        }
        if (e > s) {
          pb.pushStyle(_tokenStyles[tok.kind] ?? _plainStyle);
          addSpanText(src.substring(s, e));
          pb.pop();
        }
        cursor = e;
      }
      if (cursor < src.length) {
        pb.pushStyle(_plainStyle);
        addSpanText(src.substring(cursor));
        pb.pop();
      }
    }
    final ui.Paragraph built = pb.build()
      ..layout(const ui.ParagraphConstraints(width: double.infinity));
    // The snapshot owns its list. Keep the stored key stable across edits.
    final line = _CachedLine(
      key.spans.isEmpty ? _LineKey(src, const []) : _LineKey(src, List.of(key.spans, growable: false)),
      built,
      isAscii,
      hasTabs,
      isAscii ? src.length : utf8.encode(src).length,
      _leadingVisualIndentCols(src, _tabSize),
    );
    _codeParaCache[line.key] = line;
    if (_codeParaCache.length > _maxParagraphCacheEntries) {
      _codeParaCache.remove(_codeParaCache.keys.first)?.paragraph.dispose();
    }
    return line;
  }

  static int _logicalToVisualCol(String s, int utf16Index, int tabSize) {
    final int end = utf16Index.clamp(0, s.length);
    int col = 0;
    for (int i = 0; i < end; i++) {
      if (s.codeUnitAt(i) == 0x09) {
        col += tabSize - (col % tabSize);
      } else {
        col += 1;
      }
    }
    return col;
  }

  static int _visualToLogicalCol(String s, double targetVisualCol, int tabSize) {
    int col = 0;
    for (int i = 0; i < s.length; i++) {
      final int adv = s.codeUnitAt(i) == 0x09 ? (tabSize - (col % tabSize)) : 1;
      if (targetVisualCol < col + adv * 0.5) {
        return i;
      }
      col += adv;
    }
    return s.length;
  }

  static (String, int) _expandTabsSegment(String chunk, int startCol, int tabSize) {
    if (!chunk.contains('\t')) {
      return (chunk, startCol + chunk.length);
    }
    final StringBuffer sb = StringBuffer();
    int col = startCol;
    for (int i = 0; i < chunk.length; i++) {
      final int cu = chunk.codeUnitAt(i);
      if (cu == 0x09) {
        final int spaces = tabSize - (col % tabSize);
        sb.write(' ' * spaces);
        col += spaces;
      } else {
        sb.writeCharCode(cu);
        col += 1;
      }
    }
    return (sb.toString(), col);
  }

  static int _leadingVisualIndentCols(String s, int tabSize) {
    int col = 0;
    for (int i = 0; i < s.length; i++) {
      final int cu = s.codeUnitAt(i);
      if (cu == 0x20) {
        col += 1;
      } else if (cu == 0x09) {
        col += tabSize - (col % tabSize);
      } else {
        break;
      }
    }
    return col;
  }

  static bool _isIdentCharCode(int cu) {
    return (cu >= 0x30 && cu <= 0x39) ||
        (cu >= 0x41 && cu <= 0x5A) ||
        (cu >= 0x61 && cu <= 0x7A) ||
        cu == 0x5F;
  }

  String? _extractCaretWord() {
    if (_snapshot.selections.length != 1) return null;
    final SelectionViewDto sel = _snapshot.selections.first;
    if (!sel.isCollapsed) return null;
    for (final DisplayLineDto row in _snapshot.lines) {
      if (row.lineNumber - 1 != sel.headLine) continue;
      final int rel = sel.headOffset - row.byteOffsetStart;
      if (rel < 0 || rel > row.text.length) continue;
      int idx = rel;
      if (idx == row.text.length && idx > 0) idx--;
      if (idx < 0 || idx >= row.text.length) return null;
      if (!_isIdentCharCode(row.text.codeUnitAt(idx))) {
        if (idx > 0 && _isIdentCharCode(row.text.codeUnitAt(idx - 1))) {
          idx--;
        } else {
          return null;
        }
      }
      int lo = idx;
      int hi = idx + 1;
      while (lo > 0 && _isIdentCharCode(row.text.codeUnitAt(lo - 1))) {
        lo--;
      }
      while (hi < row.text.length && _isIdentCharCode(row.text.codeUnitAt(hi))) {
        hi++;
      }
      final String word = row.text.substring(lo, hi);
      return word.length >= 2 ? word : null;
    }
    return null;
  }

  ((int, int), (int, int))? _findVisibleBracketPair() {
    if (_snapshot.selections.length != 1 || !_snapshot.selections.first.isCollapsed) return null;
    final SelectionViewDto sel = _snapshot.selections.first;
    int anchorRow = -1;
    int anchorCol = -1;
    int bracketCu = 0;

    for (int i = 0; i < _snapshot.lines.length; i++) {
      final DisplayLineDto row = _snapshot.lines[i];
      if (row.lineNumber - 1 != sel.headLine) continue;
      final int rel = sel.headOffset - row.byteOffsetStart;
      if (rel < 0 || rel > row.text.length) continue;
      for (final int cand in <int>[rel, rel - 1]) {
        if (cand >= 0 && cand < row.text.length) {
          final int cu = row.text.codeUnitAt(cand);
          if (cu == 0x28 || cu == 0x29 || cu == 0x7B || cu == 0x7D || cu == 0x5B || cu == 0x5D) {
            anchorRow = i;
            anchorCol = cand;
            bracketCu = cu;
            break;
          }
        }
      }
      break;
    }
    if (anchorRow < 0) return null;

    final bool forward = bracketCu == 0x28 || bracketCu == 0x7B || bracketCu == 0x5B;
    final int matchCu = bracketCu == 0x28
        ? 0x29
        : (bracketCu == 0x29
            ? 0x28
            : (bracketCu == 0x7B
                ? 0x7D
                : (bracketCu == 0x7D ? 0x7B : (bracketCu == 0x5B ? 0x5D : 0x5B))));

    int depth = 0;
    if (forward) {
      for (int r = anchorRow; r < _snapshot.lines.length; r++) {
        final String txt = _snapshot.lines[r].text;
        final int startC = r == anchorRow ? anchorCol : 0;
        for (int c = startC; c < txt.length; c++) {
          final int cu = txt.codeUnitAt(c);
          if (cu == bracketCu) {
            depth++;
          } else if (cu == matchCu) {
            depth--;
            if (depth == 0) return ((anchorRow, anchorCol), (r, c));
          }
        }
      }
    } else {
      for (int r = anchorRow; r >= 0; r--) {
        final String txt = _snapshot.lines[r].text;
        final int startC = r == anchorRow ? anchorCol : txt.length - 1;
        for (int c = startC; c >= 0; c--) {
          final int cu = txt.codeUnitAt(c);
          if (cu == bracketCu) {
            depth++;
          } else if (cu == matchCu) {
            depth--;
            if (depth == 0) return ((r, c), (anchorRow, anchorCol));
          }
        }
      }
    }
    return null;
  }

  static bool _isAscii(String s) {
    for (int i = 0; i < s.length; i++) {
      if (s.codeUnitAt(i) >= 0x80) return false;
    }
    return true;
  }

  static int _byteColToUtf16Index(String s, int byteCol) {
    if (byteCol <= 0 || s.isEmpty) return 0;
    int bytes = 0;
    for (int i = 0; i < s.length; i++) {
      if (bytes >= byteCol) return i;
      final int cu = s.codeUnitAt(i);
      if (cu < 0x80) {
        bytes += 1;
      } else if (cu < 0x800) {
        bytes += 2;
      } else if (cu >= 0xD800 && cu <= 0xDBFF && i + 1 < s.length) {
        bytes += 4;
        i++; // skip low surrogate
      } else {
        bytes += 3;
      }
    }
    return s.length;
  }

  static int _utf16IndexToByteCol(String s, int utf16Index) {
    final int clamped = utf16Index.clamp(0, s.length);
    if (clamped == 0) return 0;
    if (_isAscii(s)) return clamped;
    return utf8.encode(s.substring(0, clamped)).length;
  }
}

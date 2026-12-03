import 'dart:collection';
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
    this.tabSize = 4,
    this.composingText = '',
    this.hasFocus = false,
    this.hoveredGutter,
    this.gutterPressed = false,
  });

  final EditorDisplaySnapshotDto snapshot;
  final MachTokens tokens;
  final double fontSize;
  final int tabSize;
  final String composingText;
  final bool hasFocus;
  final GutterHoverHit? hoveredGutter;
  final bool gutterPressed;

  @override
  RenderObject createRenderObject(BuildContext context) {
    return CodeCanvasRenderBox(
      snapshot: snapshot,
      tokens: tokens,
      fontSize: fontSize,
      tabSize: tabSize,
      composingText: composingText,
      hasFocus: hasFocus,
      hoveredGutter: hoveredGutter,
      gutterPressed: gutterPressed,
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
      ..tabSize = tabSize
      ..composingText = composingText
      ..hasFocus = hasFocus
      ..hoveredGutter = hoveredGutter
      ..gutterPressed = gutterPressed;
  }
}

class CodeCanvasRenderBox extends RenderBox {
  CodeCanvasRenderBox({
    required EditorDisplaySnapshotDto snapshot,
    required MachTokens tokens,
    required double fontSize,
    int tabSize = 4,
    String composingText = '',
    bool hasFocus = false,
    GutterHoverHit? hoveredGutter,
    bool gutterPressed = false,
  }) {
    _snapshot = snapshot;
    _tokens = tokens;
    _fontSize = fontSize;
    _tabSize = tabSize.clamp(1, 8);
    _composingText = composingText;
    _hasFocus = hasFocus;
    _hoveredGutter = hoveredGutter;
    _gutterPressed = gutterPressed;
    _rebuildCachedStyles();
  }

  late EditorDisplaySnapshotDto _snapshot;
  late MachTokens _tokens;
  late double _fontSize;
  int _tabSize = 4;
  late String _composingText;
  late bool _hasFocus;
  GutterHoverHit? _hoveredGutter;
  bool _gutterPressed = false;
  double? _cachedCharWidth;

  // Cached styles & bounded LRU paragraph cache for 120 Hz (<= 8 ms p99) painting.
  late ui.ParagraphStyle _codeParagraphStyle;
  late ui.ParagraphStyle _gutterRightStyle;
  late ui.ParagraphStyle _badgeLeftStyle;
  late ui.TextStyle _plainStyle;
  late ui.TextStyle _gutterActiveStyle;
  late ui.TextStyle _gutterMutedStyle;
  late Map<String, ui.TextStyle> _tokenStyles;

  static const int _maxParagraphCacheEntries = 512;
  final LinkedHashMap<String, ui.Paragraph> _codeParaCache =
      LinkedHashMap<String, ui.Paragraph>();
  final LinkedHashMap<String, ui.Paragraph> _gutterParaCache =
      LinkedHashMap<String, ui.Paragraph>();

  static const double gutterWidth = 84.0;
  static const double horizontalPadding = 12.0;
  static const double topPadding = 6.0;

  void _rebuildCachedStyles() {
    _clearParagraphCaches();
    _cachedCharWidth = null;
    _codeParagraphStyle = ui.ParagraphStyle(
      fontFamily: 'monospace',
      fontSize: _fontSize,
      maxLines: 1,
    );
    _gutterRightStyle = ui.ParagraphStyle(
      fontFamily: 'monospace',
      fontSize: _fontSize - 1.0,
      textAlign: ui.TextAlign.right,
      maxLines: 1,
    );
    _badgeLeftStyle = ui.ParagraphStyle(
      fontFamily: 'monospace',
      fontSize: _fontSize - 1.0,
      textAlign: ui.TextAlign.left,
      maxLines: 1,
    );
    _plainStyle = ui.TextStyle(color: _tokens.textPrimary, fontFamily: 'monospace');
    _gutterActiveStyle = ui.TextStyle(color: _tokens.textPrimary, fontFamily: 'monospace');
    _gutterMutedStyle = ui.TextStyle(color: _tokens.textSecondary, fontFamily: 'monospace');
    _tokenStyles = <String, ui.TextStyle>{
      'keyword': ui.TextStyle(color: _tokens.syntaxKeyword, fontFamily: 'monospace'),
      'type': ui.TextStyle(color: _tokens.syntaxType, fontFamily: 'monospace'),
      'function': ui.TextStyle(color: _tokens.syntaxFunction, fontFamily: 'monospace'),
      'string': ui.TextStyle(color: _tokens.syntaxString, fontFamily: 'monospace'),
      'comment': ui.TextStyle(color: _tokens.syntaxComment, fontFamily: 'monospace'),
      'number': ui.TextStyle(color: _tokens.syntaxNumber, fontFamily: 'monospace'),
    };
  }

  void _clearParagraphCaches() {
    for (final ui.Paragraph p in _codeParaCache.values) {
      p.dispose();
    }
    _codeParaCache.clear();
    for (final ui.Paragraph p in _gutterParaCache.values) {
      p.dispose();
    }
    _gutterParaCache.clear();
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

  set gutterPressed(bool value) {
    if (_gutterPressed == value) return;
    _gutterPressed = value;
    markNeedsPaint();
  }

  /// Returns a [GutterHoverHit] when [localPosition] hovers over a clickable
  /// gutter control (run play icon, fold chevron, or breakpoint margin).
  GutterHoverHit? hitTestGutterAction(Offset localPosition) {
    final int rowIdx = ((localPosition.dy - topPadding) / lineHeight).floor();
    if (rowIdx < 0 || rowIdx >= _snapshot.lines.length) {
      return null;
    }
    final DisplayLineDto row = _snapshot.lines[rowIdx];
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

  /// Number of visible rows fitting in the current painted viewport height.
  int get visibleLineCount =>
      hasSize ? ((size.height - topPadding) / lineHeight).floor().clamp(1, 500) : 40;

  @override
  Size computeDryLayout(BoxConstraints constraints) => constraints.biggest;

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
    canvas.drawRect(bounds, Paint()..color = _tokens.canvasBg);
    final Rect gutterRect = Rect.fromLTWH(
      offset.dx,
      offset.dy,
      gutterWidth,
      size.height,
    );
    canvas.drawRect(gutterRect, Paint()..color = _tokens.panelBg);
    canvas.drawLine(
      Offset(offset.dx + gutterWidth, offset.dy),
      Offset(offset.dx + gutterWidth, offset.dy + size.height),
      Paint()
        ..color = _tokens.borderSubtle
        ..strokeWidth = 1.0,
    );

    final double rowH = lineHeight;
    final double glyphW = charWidth;
    final double codeStartX = offset.dx + gutterWidth + horizontalPadding;
    final double maxCodeWidth =
        (size.width - gutterWidth - horizontalPadding * 2).clamp(40.0, 10000.0);

    final Paint activeLinePaint = Paint()..color = _tokens.activeLineBg;
    final Paint selectionPaint = Paint()..color = _tokens.selectionBg;
    final Paint caretPaint = Paint()..color = _tokens.accent;
    final Paint foldBadgePaint = Paint()..color = _tokens.foldBadgeBg;
    final Paint foldExpandedPaint = Paint()..color = _tokens.textSecondary;
    final Paint foldCollapsedPaint = Paint()..color = _tokens.accent;
    final Paint errorPaint = Paint()
      ..color = _tokens.errorRed
      ..strokeWidth = 1.5;

    for (int i = 0; i < _snapshot.lines.length; i++) {
      final double rowTop = offset.dy + i * rowH + topPadding;
      if (rowTop > offset.dy + size.height) break;

      final DisplayLineDto row = _snapshot.lines[i];
      final bool isActive = (row.lineNumber - 1) == _snapshot.activeLine;
      final bool isAscii = _isAscii(row.text);
      final bool hasTabs = row.text.contains('\t');
      final int rowByteLen = isAscii ? row.text.length : utf8.encode(row.text).length;
      final int rowByteEnd = row.byteOffsetStart + rowByteLen;

      if (isActive) {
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

      // 2b. Coverage gutter stripe (`covered` -> runGreen, `uncovered` -> errorRed)
      if (row.coverage.isNotEmpty && row.wrapSegment == 0) {
        final Color covColor =
            row.coverage == 'covered' ? _tokens.runGreen : _tokens.errorRed;
        canvas.drawRect(
          Rect.fromLTWH(offset.dx + 1.0, rowTop + 1.0, 3.0, rowH - 2.0),
          Paint()..color = covColor,
        );
      }

      // 3. Breakpoint dot in left gutter margin (with subtle hover ghost/ring)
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

      // 4. Line number (or wrap continuation glyph `↳`) in gutter (LRU-cached)
      final String gutterLabel =
          row.wrapSegment == 0 ? row.lineNumber.toString().padLeft(4) : '   ↳';
      final ui.Paragraph lineNumPara = _getGutterParagraph(gutterLabel, isActive);
      canvas.drawParagraph(lineNumPara, Offset(offset.dx + 4.0, rowTop + 2.0));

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
      final ui.Paragraph codePara =
          _getTokenizedLineParagraph(row, isAscii, hasTabs, maxCodeWidth);
      canvas.drawParagraph(codePara, Offset(codeStartX, rowTop + 2.0));

      // 6b. Live diagnostic squiggle underlines (error / warning / info)
      if (row.diagnostics.isNotEmpty) {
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

      // 7b. Inline pprof CPU/allocation hint pill
      if (row.inlineHint.isNotEmpty && row.wrapSegment == 0) {
        final String hintText = ' ${row.inlineHint} ';
        final double hintX = codeStartX + codePara.longestLine + 14.0;
        final ui.Paragraph hintPara = _buildEphemeralLeftParagraph(
          hintText,
          _gutterMutedStyle,
          260.0,
        );
        final RRect hintRect = RRect.fromRectAndRadius(
          Rect.fromLTWH(hintX, rowTop + 2.0, hintPara.longestLine + 4.0, rowH - 4.0),
          Radius.circular(_tokens.cornerRadius / 2),
        );
        canvas.drawRRect(hintRect, foldBadgePaint);
        canvas.drawParagraph(hintPara, Offset(hintX + 2.0, rowTop + 3.0));
        hintPara.dispose();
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

      if (row.hasError) {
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

  ui.Paragraph _getGutterParagraph(String label, bool isActive) {
    final String key = isActive ? 'A:$label' : 'M:$label';
    final ui.Paragraph? cached = _gutterParaCache.remove(key);
    if (cached != null) {
      _gutterParaCache[key] = cached;
      return cached;
    }
    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(_gutterRightStyle)
      ..pushStyle(isActive ? _gutterActiveStyle : _gutterMutedStyle)
      ..addText(label);
    final ui.Paragraph built = pb.build()
      ..layout(const ui.ParagraphConstraints(width: gutterWidth - 40.0));
    _gutterParaCache[key] = built;
    if (_gutterParaCache.length > _maxParagraphCacheEntries) {
      final String oldest = _gutterParaCache.keys.first;
      _gutterParaCache.remove(oldest)?.dispose();
    }
    return built;
  }

  ui.Paragraph _buildEphemeralLeftParagraph(String text, ui.TextStyle style, double width) {
    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(_badgeLeftStyle)
      ..pushStyle(style)
      ..addText(text);
    return pb.build()..layout(ui.ParagraphConstraints(width: width));
  }

  ui.Paragraph _getTokenizedLineParagraph(
    DisplayLineDto row,
    bool isAscii,
    bool hasTabs,
    double maxWidth,
  ) {
    final String cacheKey = row.tokens.isEmpty
        ? row.text
        : '${row.text}|${row.tokens.length}:${row.tokens.first.startCol}:${row.tokens.last.endCol}';
    final ui.Paragraph? cached = _codeParaCache.remove(cacheKey);
    if (cached != null) {
      _codeParaCache[cacheKey] = cached;
      return cached;
    }

    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(_codeParagraphStyle);
    final String src = row.text;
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

    if (src.isEmpty || row.tokens.isEmpty) {
      pb.pushStyle(_plainStyle);
      addSpanText(src);
    } else {
      int cursor = 0;
      for (final TokenSpanDto tok in row.tokens) {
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
    final ui.Paragraph built = pb.build()..layout(ui.ParagraphConstraints(width: maxWidth));
    _codeParaCache[cacheKey] = built;
    if (_codeParaCache.length > _maxParagraphCacheEntries) {
      final String oldest = _codeParaCache.keys.first;
      _codeParaCache.remove(oldest)?.dispose();
    }
    return built;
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

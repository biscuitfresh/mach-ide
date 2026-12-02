import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter/widgets.dart';

import '../rpc/daemon_client.dart';
import '../theme/mach_tokens.dart';

/// Mach's custom 120 Hz virtualized code editor viewport (`UI-002`).
///
/// Architectural invariant (`AGENTS.md` & `docs/architecture.md`):
/// Mach NEVER uses Flutter's `TextField` or `EditableText` for source buffers.
/// `CodeCanvas` is a `LeafRenderObjectWidget` backed by `CodeCanvasRenderBox`,
/// painting only the visible rows of an immutable `EditorDisplaySnapshotDto`
/// via `ui.ParagraphBuilder`.
class CodeCanvas extends LeafRenderObjectWidget {
  const CodeCanvas({
    super.key,
    required this.snapshot,
    required this.tokens,
    this.fontSize = 13.5,
  });

  final EditorDisplaySnapshotDto snapshot;
  final MachTokens tokens;
  final double fontSize;

  @override
  RenderObject createRenderObject(BuildContext context) {
    return CodeCanvasRenderBox(
      snapshot: snapshot,
      tokens: tokens,
      fontSize: fontSize,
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
      ..fontSize = fontSize;
  }
}

class CodeCanvasRenderBox extends RenderBox {
  CodeCanvasRenderBox({
    required EditorDisplaySnapshotDto snapshot,
    required MachTokens tokens,
    required double fontSize,
  }) {
    _snapshot = snapshot;
    _tokens = tokens;
    _fontSize = fontSize;
  }

  late EditorDisplaySnapshotDto _snapshot;
  late MachTokens _tokens;
  late double _fontSize;

  static const double _gutterWidth = 68.0;
  static const double _horizontalPadding = 12.0;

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
    markNeedsPaint();
  }

  double get fontSize => _fontSize;
  set fontSize(double value) {
    if (_fontSize == value) return;
    _fontSize = value;
    markNeedsPaint();
  }

  @override
  bool get sizedByParent => true;

  @override
  Size computeDryLayout(BoxConstraints constraints) => constraints.biggest;

  @override
  void describeSemanticsConfiguration(SemanticsConfiguration config) {
    super.describeSemanticsConfiguration(config);
    config
      ..isSemanticBoundary = true
      ..isReadOnly = false
      ..textDirection = ui.TextDirection.ltr
      ..label = 'Code editor: ${_snapshot.path} (${_snapshot.language})';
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
      _gutterWidth,
      size.height,
    );
    canvas.drawRect(gutterRect, Paint()..color = _tokens.panelBg);
    canvas.drawLine(
      Offset(offset.dx + _gutterWidth, offset.dy),
      Offset(offset.dx + _gutterWidth, offset.dy + size.height),
      Paint()
        ..color = _tokens.borderSubtle
        ..strokeWidth = 1.0,
    );

    final double lineHeight = (_fontSize * 1.55).roundToDouble();
    final double maxCodeWidth =
        (size.width - _gutterWidth - _horizontalPadding * 2).clamp(40.0, 10000.0);

    for (int i = 0; i < _snapshot.lines.length; i++) {
      final double rowTop = offset.dy + i * lineHeight + 6.0;
      if (rowTop > offset.dy + size.height) break;

      final DisplayLineDto row = _snapshot.lines[i];
      final bool isActive = (row.lineNumber - 1) == _snapshot.activeLine;

      if (isActive) {
        canvas.drawRect(
          Rect.fromLTWH(
            offset.dx + _gutterWidth + 1.0,
            rowTop,
            size.width - _gutterWidth - 1.0,
            lineHeight,
          ),
          Paint()..color = _tokens.activeLineBg,
        );
      }

      // 2. Line number in gutter
      final ui.Paragraph lineNumPara = _buildSingleSpanParagraph(
        row.lineNumber.toString().padLeft(4),
        isActive ? _tokens.textPrimary : _tokens.textSecondary,
        _gutterWidth - 26.0,
        ui.TextAlign.right,
      );
      canvas.drawParagraph(lineNumPara, Offset(offset.dx + 4.0, rowTop + 2.0));

      // 3. Actionable gutter icon (Go `main()` / `TestX` / `t.Run` / Flutter `Widget`)
      if (row.gutterIcon.isNotEmpty) {
        _paintGutterIcon(
          canvas,
          Offset(offset.dx + _gutterWidth - 16.0, rowTop + lineHeight / 2),
          row.gutterIcon,
        );
      }

      // 4. Syntax-highlighted source line via ParagraphBuilder
      final ui.Paragraph codePara = _buildTokenizedLineParagraph(row, maxCodeWidth);
      canvas.drawParagraph(
        codePara,
        Offset(offset.dx + _gutterWidth + _horizontalPadding, rowTop + 2.0),
      );

      if (row.hasError) {
        canvas.drawLine(
          Offset(offset.dx + _gutterWidth + _horizontalPadding, rowTop + lineHeight - 2.0),
          Offset(offset.dx + _gutterWidth + _horizontalPadding + codePara.longestLine,
              rowTop + lineHeight - 2.0),
          Paint()
            ..color = _tokens.errorRed
            ..strokeWidth = 1.5,
        );
      }
    }

    canvas.restore();
  }

  void _paintGutterIcon(Canvas canvas, Offset center, String iconKind) {
    if (iconKind == 'flutter.widget') {
      canvas.drawCircle(center, 4.5, Paint()..color = _tokens.accent);
      return;
    }
    final Path play = Path()
      ..moveTo(center.dx - 3.5, center.dy - 4.5)
      ..lineTo(center.dx + 4.5, center.dy)
      ..lineTo(center.dx - 3.5, center.dy + 4.5)
      ..close();
    canvas.drawPath(play, Paint()..color = _tokens.runGreen);
  }

  ui.Paragraph _buildSingleSpanParagraph(
    String text,
    Color color,
    double width,
    ui.TextAlign align,
  ) {
    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(
      ui.ParagraphStyle(
        fontFamily: 'monospace',
        fontSize: _fontSize - 1.0,
        textAlign: align,
        maxLines: 1,
      ),
    )
      ..pushStyle(ui.TextStyle(color: color, fontFamily: 'monospace'))
      ..addText(text);
    return pb.build()..layout(ui.ParagraphConstraints(width: width));
  }

  ui.Paragraph _buildTokenizedLineParagraph(DisplayLineDto row, double maxWidth) {
    final ui.ParagraphBuilder pb = ui.ParagraphBuilder(
      ui.ParagraphStyle(
        fontFamily: 'monospace',
        fontSize: _fontSize,
        maxLines: 1,
      ),
    );
    final String src = row.text;
    if (src.isEmpty || row.tokens.isEmpty) {
      pb.pushStyle(ui.TextStyle(color: _tokens.textPrimary, fontFamily: 'monospace'));
      pb.addText(src);
    } else {
      int cursor = 0;
      for (final TokenSpanDto tok in row.tokens) {
        final int s = tok.startCol.clamp(0, src.length);
        final int e = tok.endCol.clamp(s, src.length);
        if (s > cursor) {
          pb.pushStyle(ui.TextStyle(color: _tokens.textPrimary, fontFamily: 'monospace'));
          pb.addText(src.substring(cursor, s));
          pb.pop();
        }
        if (e > s) {
          pb.pushStyle(ui.TextStyle(color: _colorForToken(tok.kind), fontFamily: 'monospace'));
          pb.addText(src.substring(s, e));
          pb.pop();
        }
        cursor = e;
      }
      if (cursor < src.length) {
        pb.pushStyle(ui.TextStyle(color: _tokens.textPrimary, fontFamily: 'monospace'));
        pb.addText(src.substring(cursor));
        pb.pop();
      }
    }
    return pb.build()..layout(ui.ParagraphConstraints(width: maxWidth));
  }

  Color _colorForToken(String kind) {
    switch (kind) {
      case 'keyword':
        return _tokens.syntaxKeyword;
      case 'type':
        return _tokens.syntaxType;
      case 'function':
        return _tokens.syntaxFunction;
      case 'string':
        return _tokens.syntaxString;
      case 'comment':
        return _tokens.syntaxComment;
      case 'number':
        return _tokens.syntaxNumber;
      default:
        return _tokens.textPrimary;
    }
  }
}

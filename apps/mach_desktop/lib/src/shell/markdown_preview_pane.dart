import 'package:flutter/material.dart';

import '../theme/mach_tokens.dart';

/// Pure-Flutter, tokenized live side-by-side Markdown preview panel for `.md` files.
///
/// Renders headings (`#..######`), fenced code blocks, GFM tables, blockquotes,
/// bullet/numbered lists, horizontal rules, and inline bold/italic/code/links
/// using [MachTokens] across all four themes.
class MachMarkdownPreviewPane extends StatelessWidget {
  const MachMarkdownPreviewPane({
    super.key,
    required this.markdown,
    required this.fileName,
    required this.onClose,
  });

  final String markdown;
  final String fileName;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    final MachTokens tokens = MachTokens.of(context);
    final List<Widget> blocks = _parseBlocks(markdown, tokens);

    return Container(
      key: const Key('mach_markdown_preview_pane'),
      color: tokens.canvasBg,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          Container(
            height: 28,
            padding: const EdgeInsets.symmetric(horizontal: 10),
            decoration: BoxDecoration(
              color: tokens.headerBg,
              border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
            ),
            child: Row(
              children: <Widget>[
                Icon(Icons.article_outlined, size: 13, color: tokens.accent),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    'Preview · $fileName',
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.textPrimary,
                      fontSize: 11,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
                Tooltip(
                  message: 'Close Markdown Preview',
                  child: InkWell(
                    key: const Key('mach_markdown_preview_close_btn'),
                    onTap: onClose,
                    child: Icon(
                      Icons.close,
                      size: 14,
                      color: tokens.textSecondary,
                    ),
                  ),
                ),
              ],
            ),
          ),
          Expanded(
            child: SelectionArea(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(18, 14, 18, 28),
                children: blocks.isEmpty
                    ? <Widget>[
                        Text(
                          'Empty Markdown document.',
                          style: TextStyle(
                            color: tokens.textSecondary,
                            fontSize: 12,
                          ),
                        ),
                      ]
                    : blocks,
              ),
            ),
          ),
        ],
      ),
    );
  }

  List<Widget> _parseBlocks(String src, MachTokens tokens) {
    final List<String> lines = src.replaceAll('\r\n', '\n').split('\n');
    final List<Widget> out = <Widget>[];
    int i = 0;

    while (i < lines.length) {
      final String line = lines[i];
      final String trimmed = line.trim();

      if (trimmed.isEmpty) {
        i++;
        continue;
      }

      // Fenced code block ```lang
      if (trimmed.startsWith('```')) {
        final String lang = trimmed.substring(3).trim();
        final List<String> codeLines = <String>[];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith('```')) {
          codeLines.add(lines[i]);
          i++;
        }
        if (i < lines.length) i++;
        out.add(_codeBlock(codeLines.join('\n'), lang, tokens));
        continue;
      }

      // Horizontal rule
      if (trimmed == '---' || trimmed == '***' || trimmed == '___') {
        out.add(Padding(
          padding: const EdgeInsets.symmetric(vertical: 10),
          child: Divider(height: 1, color: tokens.borderSubtle),
        ));
        i++;
        continue;
      }

      // Headings (# .. ######)
      final RegExpMatch? heading = RegExp(r'^(#{1,6})\s+(.+)$').firstMatch(trimmed);
      if (heading != null) {
        final int level = heading.group(1)!.length;
        final String text = heading.group(2)!.trim();
        final double size = switch (level) {
          1 => 21.0,
          2 => 17.5,
          3 => 15.0,
          4 => 13.5,
          _ => 12.5,
        };
        out.add(Padding(
          padding: EdgeInsets.only(top: level <= 2 ? 12 : 8, bottom: 5),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text.rich(
                TextSpan(children: _parseInline(text, tokens, fontSize: size, bold: true)),
              ),
              if (level <= 2) ...<Widget>[
                const SizedBox(height: 4),
                Divider(height: 1, color: tokens.borderSubtle),
              ],
            ],
          ),
        ));
        i++;
        continue;
      }

      // GFM Table
      if (trimmed.startsWith('|') &&
          i + 1 < lines.length &&
          RegExp(r'^\|[\s:|-]+\|?$').hasMatch(lines[i + 1].trim())) {
        final List<String> headers = _splitTableRow(trimmed);
        i += 2;
        final List<List<String>> rows = <List<String>>[];
        while (i < lines.length && lines[i].trim().startsWith('|')) {
          rows.add(_splitTableRow(lines[i].trim()));
          i++;
        }
        out.add(_tableWidget(headers, rows, tokens));
        continue;
      }

      // Blockquote
      if (trimmed.startsWith('>')) {
        final List<String> quoteLines = <String>[];
        while (i < lines.length && lines[i].trim().startsWith('>')) {
          quoteLines.add(lines[i].trim().replaceFirst(RegExp(r'^>\s?'), ''));
          i++;
        }
        out.add(Container(
          margin: const EdgeInsets.symmetric(vertical: 5),
          padding: const EdgeInsets.fromLTRB(10, 6, 10, 6),
          decoration: BoxDecoration(
            color: tokens.panelBg,
            border: Border(left: BorderSide(color: tokens.accent, width: 3)),
          ),
          child: Text.rich(
            TextSpan(
              children: _parseInline(quoteLines.join(' '), tokens, fontSize: 12.5),
            ),
          ),
        ));
        continue;
      }

      // Unordered / Ordered list item
      final RegExpMatch? bullet = RegExp(r'^(\s*)([-*+]|\d+\.)\s+(.+)$').firstMatch(line);
      if (bullet != null) {
        final double indent = ((bullet.group(1)?.length ?? 0) * 6.0).clamp(0.0, 24.0);
        final String marker = bullet.group(2)!;
        final String content = bullet.group(3)!;
        out.add(Padding(
          padding: EdgeInsets.only(left: indent + 4, top: 2, bottom: 2),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Text(
                marker.endsWith('.') ? '$marker ' : '• ',
                style: TextStyle(
                  color: tokens.accent,
                  fontSize: 12.5,
                  fontWeight: FontWeight.w700,
                ),
              ),
              Expanded(
                child: Text.rich(
                  TextSpan(children: _parseInline(content, tokens, fontSize: 12.5)),
                ),
              ),
            ],
          ),
        ));
        i++;
        continue;
      }

      // Paragraph (coalesce contiguous plain lines)
      final List<String> para = <String>[trimmed];
      i++;
      while (i < lines.length) {
        final String nt = lines[i].trim();
        if (nt.isEmpty ||
            nt.startsWith('#') ||
            nt.startsWith('```') ||
            nt.startsWith('>') ||
            nt.startsWith('|') ||
            RegExp(r'^([-*+]|\d+\.)\s+').hasMatch(nt) ||
            nt == '---') {
          break;
        }
        para.add(nt);
        i++;
      }
      out.add(Padding(
        padding: const EdgeInsets.symmetric(vertical: 4),
        child: Text.rich(
          TextSpan(children: _parseInline(para.join(' '), tokens, fontSize: 12.5)),
        ),
      ));
    }

    return out;
  }

  List<String> _splitTableRow(String row) {
    String s = row.trim();
    if (s.startsWith('|')) s = s.substring(1);
    if (s.endsWith('|')) s = s.substring(0, s.length - 1);
    return s.split('|').map((String c) => c.trim()).toList(growable: false);
  }

  Widget _tableWidget(
    List<String> headers,
    List<List<String>> rows,
    MachTokens tokens,
  ) {
    final int cols = headers.length;
    if (cols == 0) return const SizedBox.shrink();
    return Container(
      margin: const EdgeInsets.symmetric(vertical: 8),
      decoration: BoxDecoration(
        border: Border.all(color: tokens.borderSubtle),
        borderRadius: BorderRadius.circular(4),
      ),
      child: Table(
        border: TableBorder.symmetric(
          inside: BorderSide(color: tokens.borderSubtle),
        ),
        children: <TableRow>[
          TableRow(
            decoration: BoxDecoration(color: tokens.panelBg),
            children: <Widget>[
              for (final String h in headers)
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                  child: Text.rich(
                    TextSpan(children: _parseInline(h, tokens, fontSize: 11.5, bold: true)),
                  ),
                ),
            ],
          ),
          for (final List<String> r in rows)
            TableRow(
              children: <Widget>[
                for (int c = 0; c < cols; c++)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                    child: Text.rich(
                      TextSpan(
                        children: _parseInline(
                          c < r.length ? r[c] : '',
                          tokens,
                          fontSize: 11.5,
                        ),
                      ),
                    ),
                  ),
              ],
            ),
        ],
      ),
    );
  }

  Widget _codeBlock(String code, String lang, MachTokens tokens) {
    return Container(
      margin: const EdgeInsets.symmetric(vertical: 6),
      decoration: BoxDecoration(
        color: tokens.panelBg,
        borderRadius: BorderRadius.circular(tokens.cornerRadius / 2),
        border: Border.all(color: tokens.borderSubtle),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          if (lang.isNotEmpty)
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 3),
              decoration: BoxDecoration(
                color: tokens.headerBg,
                border: Border(bottom: BorderSide(color: tokens.borderSubtle)),
              ),
              child: Text(
                lang,
                style: TextStyle(
                  color: tokens.textSecondary,
                  fontSize: 10,
                  fontFamily: kMachCodeFontFamily,
                  fontFamilyFallback: kMachCodeFontFallback,
                ),
              ),
            ),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.all(10),
            child: Text(
              code,
              style: TextStyle(
                color: tokens.textPrimary,
                fontSize: 11.5,
                height: 1.45,
                fontFamily: kMachCodeFontFamily,
                fontFamilyFallback: kMachCodeFontFallback,
                fontFeatures: kMachNoLigaturesFeatures,
              ),
            ),
          ),
        ],
      ),
    );
  }

  List<InlineSpan> _parseInline(
    String text,
    MachTokens tokens, {
    required double fontSize,
    bool bold = false,
  }) {
    final TextStyle baseStyle = TextStyle(
      color: tokens.textPrimary,
      fontSize: fontSize,
      height: 1.45,
      fontWeight: bold ? FontWeight.w700 : FontWeight.w400,
    );
    final RegExp tokenRe = RegExp(
      r'(`[^`]+`|\*\*[^*]+\*\*|\*[^*]+\*|\[[^\]]+\]\([^)]+\))',
    );
    final List<InlineSpan> spans = <InlineSpan>[];
    int cursor = 0;

    for (final RegExpMatch m in tokenRe.allMatches(text)) {
      if (m.start > cursor) {
        spans.add(TextSpan(text: text.substring(cursor, m.start), style: baseStyle));
      }
      final String tok = m.group(0)!;
      if (tok.startsWith('`') && tok.endsWith('`')) {
        spans.add(TextSpan(
          text: ' ${tok.substring(1, tok.length - 1)} ',
          style: baseStyle.copyWith(
            fontFamily: kMachCodeFontFamily,
            fontFamilyFallback: kMachCodeFontFallback,
            fontFeatures: kMachNoLigaturesFeatures,
            fontSize: fontSize - 1.0,
            color: tokens.accent,
            backgroundColor: tokens.foldBadgeBg,
          ),
        ));
      } else if (tok.startsWith('**') && tok.endsWith('**')) {
        spans.add(TextSpan(
          text: tok.substring(2, tok.length - 2),
          style: baseStyle.copyWith(fontWeight: FontWeight.w700),
        ));
      } else if (tok.startsWith('*') && tok.endsWith('*')) {
        spans.add(TextSpan(
          text: tok.substring(1, tok.length - 1),
          style: baseStyle.copyWith(fontStyle: FontStyle.italic),
        ));
      } else if (tok.startsWith('[')) {
        final int sep = tok.indexOf('](');
        final String label = sep > 1 ? tok.substring(1, sep) : tok;
        spans.add(TextSpan(
          text: label,
          style: baseStyle.copyWith(
            color: tokens.accent,
            decoration: TextDecoration.underline,
            decorationColor: tokens.accent,
          ),
        ));
      }
      cursor = m.end;
    }
    if (cursor < text.length) {
      spans.add(TextSpan(text: text.substring(cursor), style: baseStyle));
    }
    return spans;
  }
}

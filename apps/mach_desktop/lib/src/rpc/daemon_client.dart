import 'dart:async';
import 'dart:convert';
import 'dart:io';

/// TokenSpan inside a single virtualized [DisplayLine].
class TokenSpanDto {
  const TokenSpanDto({
    required this.startCol,
    required this.endCol,
    required this.kind,
  });

  final int startCol;
  final int endCol;
  final String kind;

  factory TokenSpanDto.fromJson(Map<String, dynamic> json) {
    return TokenSpanDto(
      startCol: (json['startCol'] as num?)?.toInt() ?? 0,
      endCol: (json['endCol'] as num?)?.toInt() ?? 0,
      kind: (json['kind'] as String?) ?? 'plain',
    );
  }
}

/// One row of a virtualized [EditorDisplaySnapshotDto].
class DisplayLineDto {
  const DisplayLineDto({
    required this.lineNumber,
    required this.text,
    this.tokens = const <TokenSpanDto>[],
    this.gutterIcon = '',
    this.gutterTarget = '',
    this.hasError = false,
  });

  final int lineNumber;
  final String text;
  final List<TokenSpanDto> tokens;
  final String gutterIcon;
  final String gutterTarget;
  final bool hasError;

  factory DisplayLineDto.fromJson(Map<String, dynamic> json) {
    final rawTokens = json['tokens'] as List<dynamic>? ?? const <dynamic>[];
    return DisplayLineDto(
      lineNumber: (json['lineNumber'] as num?)?.toInt() ?? 1,
      text: (json['text'] as String?) ?? '',
      tokens: rawTokens
          .whereType<Map<String, dynamic>>()
          .map(TokenSpanDto.fromJson)
          .toList(growable: false),
      gutterIcon: (json['gutterIcon'] as String?) ?? '',
      gutterTarget: (json['gutterTarget'] as String?) ?? '',
      hasError: (json['hasError'] as bool?) ?? false,
    );
  }
}

/// Toolkit-agnostic viewport snapshot produced by `engine/editorview`.
class EditorDisplaySnapshotDto {
  const EditorDisplaySnapshotDto({
    required this.docId,
    required this.path,
    required this.language,
    required this.revision,
    required this.dirty,
    required this.totalLines,
    required this.startLine,
    required this.activeLine,
    required this.lines,
  });

  final String docId;
  final String path;
  final String language;
  final int revision;
  final bool dirty;
  final int totalLines;
  final int startLine;
  final int activeLine;
  final List<DisplayLineDto> lines;

  factory EditorDisplaySnapshotDto.fromJson(Map<String, dynamic> json) {
    final rawLines = json['lines'] as List<dynamic>? ?? const <dynamic>[];
    return EditorDisplaySnapshotDto(
      docId: (json['docId'] as String?) ?? '',
      path: (json['path'] as String?) ?? '',
      language: (json['language'] as String?) ?? 'plaintext',
      revision: (json['revision'] as num?)?.toInt() ?? 1,
      dirty: (json['dirty'] as bool?) ?? false,
      totalLines: (json['totalLines'] as num?)?.toInt() ?? rawLines.length,
      startLine: (json['startLine'] as num?)?.toInt() ?? 0,
      activeLine: (json['activeLine'] as num?)?.toInt() ?? 0,
      lines: rawLines
          .whereType<Map<String, dynamic>>()
          .map(DisplayLineDto.fromJson)
          .toList(growable: false),
    );
  }
}

/// UI-Swap Seam client interface: Flutter panels dispatch registered commands
/// and read snapshots without holding semantic or compiler state locally.
abstract class MachEngineClient {
  bool get isConnectedToDaemon;
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params);
}

/// Connects to `mach-cli serve` over a local Unix domain socket speaking
/// newline-delimited JSON-RPC 2.0, falling back cleanly when offline.
class UnixSocketEngineClient implements MachEngineClient {
  UnixSocketEngineClient({required this.socketPath, this.token = ''});

  final String socketPath;
  final String token;
  int _nextId = 1;
  bool _connected = false;

  @override
  bool get isConnectedToDaemon => _connected;

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    Socket? sock;
    try {
      sock = await Socket.connect(
        InternetAddress(socketPath, type: InternetAddressType.unix),
        0,
        timeout: const Duration(milliseconds: 250),
      );
      _connected = true;
      final reqId = _nextId++;
      final payload = jsonEncode(<String, dynamic>{
        'jsonrpc': '2.0',
        'id': reqId,
        'method': 'command.run',
        'token': token,
        'params': <String, dynamic>{'id': id, 'params': params},
      });
      sock.add(utf8.encode('$payload\n'));
      await sock.flush();

      final line = await utf8.decoder
          .bind(sock)
          .transform(const LineSplitter())
          .first
          .timeout(const Duration(seconds: 2));
      final decoded = jsonDecode(line) as Map<String, dynamic>;
      if (decoded['error'] != null) {
        throw StateError(decoded['error'].toString());
      }
      return decoded['result'];
    } finally {
      await sock?.close();
    }
  }
}

/// Deterministic in-memory fallback client used by headless Flutter widget tests
/// and standalone UI previews before attaching to `machd`.
class FallbackPreviewEngineClient implements MachEngineClient {
  final List<String> dispatchedCommands = <String>[];

  @override
  bool get isConnectedToDaemon => false;

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    dispatchedCommands.add(id);
    if (id == 'flutter.hotReload') {
      return <String, dynamic>{
        'mode': 'hot_reload',
        'status': 'no_active_flutter_daemon_session',
        'daemonAttached': false,
      };
    }
    return <String, dynamic>{'ok': true, 'command': id};
  }

  static EditorDisplaySnapshotDto sampleSnapshot() {
    return const EditorDisplaySnapshotDto(
      docId: 'engine/session/session.go',
      path: 'engine/session/session.go',
      language: 'go',
      revision: 1,
      dirty: false,
      totalLines: 14,
      startLine: 0,
      activeLine: 5,
      lines: <DisplayLineDto>[
        DisplayLineDto(
          lineNumber: 1,
          text: '// Mach L5 Session: every GUI, CLI, and MCP action is a registered command.',
          tokens: <TokenSpanDto>[TokenSpanDto(startCol: 0, endCol: 75, kind: 'comment')],
        ),
        DisplayLineDto(
          lineNumber: 2,
          text: 'package session',
          tokens: <TokenSpanDto>[
            TokenSpanDto(startCol: 0, endCol: 7, kind: 'keyword'),
            TokenSpanDto(startCol: 8, endCol: 15, kind: 'plain'),
          ],
        ),
        DisplayLineDto(lineNumber: 3, text: ''),
        DisplayLineDto(
          lineNumber: 4,
          text: 'type Session struct {',
          tokens: <TokenSpanDto>[
            TokenSpanDto(startCol: 0, endCol: 4, kind: 'keyword'),
            TokenSpanDto(startCol: 5, endCol: 12, kind: 'type'),
            TokenSpanDto(startCol: 13, endCol: 19, kind: 'keyword'),
          ],
        ),
        DisplayLineDto(
          lineNumber: 5,
          text: '    registry  *CommandRegistry',
          tokens: <TokenSpanDto>[TokenSpanDto(startCol: 15, endCol: 30, kind: 'type')],
        ),
        DisplayLineDto(
          lineNumber: 6,
          text: '    stubIndex *index.StubIndex',
          tokens: <TokenSpanDto>[TokenSpanDto(startCol: 21, endCol: 30, kind: 'type')],
        ),
        DisplayLineDto(lineNumber: 7, text: '}'),
        DisplayLineDto(lineNumber: 8, text: ''),
        DisplayLineDto(
          lineNumber: 9,
          text: 'func TestPanicHuntSweepsEveryRegisteredCommand(t *testing.T) {',
          gutterIcon: 'run.test',
          gutterTarget: 'TestPanicHuntSweepsEveryRegisteredCommand',
          tokens: <TokenSpanDto>[
            TokenSpanDto(startCol: 0, endCol: 4, kind: 'keyword'),
            TokenSpanDto(startCol: 5, endCol: 46, kind: 'function'),
          ],
        ),
        DisplayLineDto(
          lineNumber: 10,
          text: '    t.Run("rejects hostile JSON without panicking", func(t *testing.T) {})',
          gutterIcon: 'run.test',
          gutterTarget: 'TestPanicHuntSweepsEveryRegisteredCommand/rejects hostile JSON without panicking',
          tokens: <TokenSpanDto>[
            TokenSpanDto(startCol: 6, endCol: 9, kind: 'function'),
            TokenSpanDto(startCol: 10, endCol: 50, kind: 'string'),
            TokenSpanDto(startCol: 52, endCol: 56, kind: 'keyword'),
          ],
        ),
        DisplayLineDto(lineNumber: 11, text: '}'),
      ],
    );
  }
}

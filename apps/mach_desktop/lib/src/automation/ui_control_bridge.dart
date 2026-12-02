import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter/widgets.dart';

/// Delegate implemented by [MachApp] / [MachShell] so [UiControlBridge] can
/// inspect screenshots, accessibility trees, themes, and dispatch synthetic
/// keyboard/pointer input over loopback JSON-RPC 2.0.
abstract class UiControlBridgeDelegate {
  GlobalKey get repaintBoundaryKey;
  String get activeThemeId;
  String get activeDocPath;
  String get editorSplitMode;

  Future<void> setTheme(String themeId);

  Future<Map<String, dynamic>> dispatchSyntheticKey({
    required String key,
    bool ctrl = false,
    bool shift = false,
    bool alt = false,
    bool meta = false,
    String? text,
  });

  Future<Map<String, dynamic>> dispatchSyntheticClick({
    double? x,
    double? y,
    String? tooltip,
    String? label,
  });
}

/// Local loopback JSON-RPC 2.0 bridge for `mach_desktop` (`M4`).
///
/// Exposes:
/// - `ui.ping`
/// - `ui.screenshot` (`pixelRatio`) -> offscreen PNG from root `RepaintBoundary`
/// - `ui.accessibilityTree` -> live serialized Flutter `SemanticsNode` tree
/// - `ui.key` -> synthetic key / shortcut / text dispatch
/// - `ui.click` -> synthetic pointer tap or semantic action invocation
/// - `ui.setTheme` -> switches active [MachTokens] theme immediately
///
/// Protected by constant-time bearer token verification and 16 MiB frame caps
/// when listening on `127.0.0.1`.
class UiControlBridge {
  UiControlBridge({
    this.token = '',
    this.maxFrameBytes = 16 * 1024 * 1024,
  });

  final String token;
  final int maxFrameBytes;

  UiControlBridgeDelegate? _delegate;
  ServerSocket? _server;
  SemanticsHandle? _semanticsHandle;

  int? get listeningPort => _server?.port;
  bool get isListening => _server != null;

  void attachDelegate(UiControlBridgeDelegate delegate) {
    _delegate = delegate;
  }

  void detachDelegate(UiControlBridgeDelegate delegate) {
    if (identical(_delegate, delegate)) {
      _delegate = null;
    }
  }

  /// Starts listening on `127.0.0.1:<port>` (pass `0` for an ephemeral port).
  Future<int> startLoopback({int port = 0}) async {
    if (_server != null) return _server!.port;
    _server = await ServerSocket.bind(InternetAddress.loopbackIPv4, port);
    _server!.listen(_handleClientSocket);
    return _server!.port;
  }

  /// Stops the loopback server and releases any active semantics handle.
  Future<void> close() async {
    _semanticsHandle?.dispose();
    _semanticsHandle = null;
    final ServerSocket? srv = _server;
    _server = null;
    await srv?.close();
  }

  void _handleClientSocket(Socket socket) {
    final List<int> buffer = <int>[];
    socket.listen(
      (Uint8List chunk) async {
        buffer.addAll(chunk);
        if (buffer.length > maxFrameBytes) {
          final Map<String, dynamic> errResp = _errorResponse(
            null,
            -32600,
            'frame exceeds maxFrameBytes',
          );
          socket.add(utf8.encode('${jsonEncode(errResp)}\n'));
          await socket.flush();
          await socket.close();
          return;
        }
        int nlIndex;
        while ((nlIndex = buffer.indexOf(10)) != -1) {
          final List<int> lineBytes = buffer.sublist(0, nlIndex);
          buffer.removeRange(0, nlIndex + 1);
          final String line = utf8.decode(lineBytes).trim();
          if (line.isEmpty) continue;
          final Map<String, dynamic> response = await handleRawJsonLine(line);
          socket.add(utf8.encode('${jsonEncode(response)}\n'));
          await socket.flush();
        }
      },
      onError: (_) {},
      onDone: () => socket.destroy(),
      cancelOnError: true,
    );
  }

  /// Parses and executes a single JSON-RPC 2.0 request line.
  Future<Map<String, dynamic>> handleRawJsonLine(String rawLine) async {
    dynamic decoded;
    try {
      decoded = jsonDecode(rawLine);
    } catch (_) {
      return _errorResponse(null, -32700, 'parse error');
    }
    if (decoded is! Map<String, dynamic>) {
      return _errorResponse(null, -32600, 'request must be a JSON object');
    }
    return handleRequest(decoded);
  }

  /// Executes one decoded JSON-RPC 2.0 request map.
  Future<Map<String, dynamic>> handleRequest(Map<String, dynamic> req) async {
    final dynamic id = req['id'];
    if (req['jsonrpc'] != '2.0') {
      return _errorResponse(id, -32600, 'jsonrpc must be "2.0"');
    }
    if (token.isNotEmpty) {
      final String supplied = (req['token'] as String?) ?? '';
      if (!_constantTimeEquals(supplied, token)) {
        return _errorResponse(id, -32001, 'ui_bridge: invalid or missing bearer token');
      }
    }
    final String method = (req['method'] as String?) ?? '';
    final Map<String, dynamic> params =
        req['params'] is Map<String, dynamic>
            ? req['params'] as Map<String, dynamic>
            : const <String, dynamic>{};

    final UiControlBridgeDelegate? delegate = _delegate;
    if (delegate == null) {
      return _errorResponse(id, -32603, 'ui_bridge: no UI delegate attached');
    }

    try {
      switch (method) {
        case 'ui.ping':
          return _okResponse(id, _handlePing(delegate));
        case 'ui.screenshot':
          return _okResponse(id, await _handleScreenshot(delegate, params));
        case 'ui.accessibilityTree':
          return _okResponse(id, _handleAccessibilityTree(delegate));
        case 'ui.setTheme':
          final String themeId = (params['themeId'] as String?) ?? '';
          if (themeId.isEmpty) {
            return _errorResponse(id, -32602, 'themeId is required');
          }
          await delegate.setTheme(themeId);
          return _okResponse(id, <String, dynamic>{
            'themeId': delegate.activeThemeId,
          });
        case 'ui.key':
          final String key = (params['key'] as String?) ?? '';
          if (key.isEmpty && (params['text'] as String? ?? '').isEmpty) {
            return _errorResponse(id, -32602, 'key or text is required');
          }
          final Map<String, dynamic> res = await delegate.dispatchSyntheticKey(
            key: key,
            ctrl: (params['ctrl'] as bool?) ?? false,
            shift: (params['shift'] as bool?) ?? false,
            alt: (params['alt'] as bool?) ?? false,
            meta: (params['meta'] as bool?) ?? false,
            text: params['text'] as String?,
          );
          return _okResponse(id, res);
        case 'ui.click':
          final double? x = (params['x'] as num?)?.toDouble();
          final double? y = (params['y'] as num?)?.toDouble();
          final String? tooltip = params['tooltip'] as String?;
          final String? label = params['label'] as String?;
          if (x != null && y != null && tooltip == null && label == null) {
            _emitSyntheticPointerTap(Offset(x, y));
            return _okResponse(id, <String, dynamic>{'clicked': true, 'x': x, 'y': y});
          }
          final Map<String, dynamic> res = await delegate.dispatchSyntheticClick(
            x: x,
            y: y,
            tooltip: tooltip,
            label: label,
          );
          return _okResponse(id, res);
        default:
          return _errorResponse(id, -32601, 'unknown ui bridge method "$method"');
      }
    } catch (err) {
      return _errorResponse(id, -32603, err.toString());
    }
  }

  Map<String, dynamic> _handlePing(UiControlBridgeDelegate delegate) {
    final RenderObject? ro = delegate.repaintBoundaryKey.currentContext?.findRenderObject();
    final Size logicalSize = ro is RenderBox ? ro.size : Size.zero;
    final ui.FlutterView? view = WidgetsBinding.instance.platformDispatcher.implicitView;
    final double dpr = view?.devicePixelRatio ?? 1.0;
    return <String, dynamic>{
      'bridge': 'mach_desktop',
      'status': 'ok',
      'themeId': delegate.activeThemeId,
      'activeDocPath': delegate.activeDocPath,
      'editorSplitMode': delegate.editorSplitMode,
      'logicalWidth': logicalSize.width,
      'logicalHeight': logicalSize.height,
      'devicePixelRatio': dpr,
    };
  }

  Future<Map<String, dynamic>> _handleScreenshot(
    UiControlBridgeDelegate delegate,
    Map<String, dynamic> params,
  ) async {
    final RenderObject? ro = delegate.repaintBoundaryKey.currentContext?.findRenderObject();
    if (ro is! RenderRepaintBoundary) {
      throw StateError('root RepaintBoundary is not mounted');
    }
    final ui.FlutterView? view = WidgetsBinding.instance.platformDispatcher.implicitView;
    final double defaultDpr = view?.devicePixelRatio ?? 1.0;
    final double pixelRatio =
        ((params['pixelRatio'] as num?)?.toDouble() ?? defaultDpr).clamp(0.5, 4.0);

    final ui.Image image = await ro.toImage(pixelRatio: pixelRatio);
    try {
      final ByteData? pngData = await image.toByteData(format: ui.ImageByteFormat.png);
      if (pngData == null) {
        throw StateError('failed to encode PNG screenshot');
      }
      final Uint8List bytes = pngData.buffer.asUint8List(
        pngData.offsetInBytes,
        pngData.lengthInBytes,
      );
      return <String, dynamic>{
        'width': image.width,
        'height': image.height,
        'pixelRatio': pixelRatio,
        'byteLength': bytes.length,
        'pngBase64': base64Encode(bytes),
      };
    } finally {
      image.dispose();
    }
  }

  Map<String, dynamic> _handleAccessibilityTree(UiControlBridgeDelegate delegate) {
    _semanticsHandle ??= SemanticsBinding.instance.ensureSemantics();
    final RenderObject? ro = delegate.repaintBoundaryKey.currentContext?.findRenderObject();
    final SemanticsOwner? owner =
        ro?.owner?.semanticsOwner ?? WidgetsBinding.instance.rootPipelineOwner.semanticsOwner;
    final SemanticsNode? root = owner?.rootSemanticsNode;
    if (root == null) {
      return <String, dynamic>{
        'nodeCount': 0,
        'hasCodeEditor': false,
        'textFieldCount': 0,
        'root': null,
      };
    }

    int count = 0;
    bool hasCodeEditor = false;
    int textFieldCount = 0;

    Map<String, dynamic> serialize(SemanticsNode node) {
      count++;
      final SemanticsData data = node.getSemanticsData();
      final ui.SemanticsFlags flags = data.flagsCollection;
      if (data.label.startsWith('Code editor:')) {
        hasCodeEditor = true;
      }
      if (flags.isTextField) {
        textFieldCount++;
      }
      final List<Map<String, dynamic>> children = <Map<String, dynamic>>[];
      node.visitChildren((SemanticsNode child) {
        children.add(serialize(child));
        return true;
      });
      return <String, dynamic>{
        'id': node.id,
        'label': data.label,
        'value': data.value,
        'hint': data.hint,
        'rect': <String, double>{
          'left': node.rect.left,
          'top': node.rect.top,
          'width': node.rect.width,
          'height': node.rect.height,
        },
        'isButton': flags.isButton,
        'isTextField': flags.isTextField,
        'isFocused': flags.isFocused == ui.Tristate.isTrue,
        'children': children,
      };
    }

    final Map<String, dynamic> serializedRoot = serialize(root);
    return <String, dynamic>{
      'nodeCount': count,
      'hasCodeEditor': hasCodeEditor,
      'textFieldCount': textFieldCount,
      'root': serializedRoot,
    };
  }

  void _emitSyntheticPointerTap(Offset position) {
    final WidgetsBinding binding = WidgetsBinding.instance;
    const int pointer = 99;
    binding.handlePointerEvent(
      PointerDownEvent(pointer: pointer, position: position),
    );
    binding.handlePointerEvent(
      PointerUpEvent(pointer: pointer, position: position),
    );
  }

  static bool _constantTimeEquals(String a, String b) {
    final List<int> ab = utf8.encode(a);
    final List<int> bb = utf8.encode(b);
    int diff = ab.length ^ bb.length;
    final int len = ab.length < bb.length ? ab.length : bb.length;
    for (int i = 0; i < len; i++) {
      diff |= ab[i] ^ bb[i];
    }
    return diff == 0;
  }

  static Map<String, dynamic> _okResponse(dynamic id, dynamic result) => <String, dynamic>{
        'jsonrpc': '2.0',
        'id': id,
        'result': result,
      };

  static Map<String, dynamic> _errorResponse(dynamic id, int code, String message) =>
      <String, dynamic>{
        'jsonrpc': '2.0',
        'id': id,
        'error': <String, dynamic>{'code': code, 'message': message},
      };
}

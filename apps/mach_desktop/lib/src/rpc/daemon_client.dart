import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';
import 'dart:math' as math;

import 'package:flutter/foundation.dart' show visibleForTesting;

/// TokenSpan inside a single virtualized [DisplayLineDto].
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

  Map<String, dynamic> toJson() => <String, dynamic>{
        'startCol': startCol,
        'endCol': endCol,
        'kind': kind,
      };
}

/// Multi-cursor / selection coordinate projection from `engine/editorview`.
class SelectionViewDto {
  const SelectionViewDto({
    required this.anchorLine,
    required this.anchorCol,
    required this.headLine,
    required this.headCol,
    required this.anchorOffset,
    required this.headOffset,
  });

  final int anchorLine;
  final int anchorCol;
  final int headLine;
  final int headCol;
  final int anchorOffset;
  final int headOffset;

  int get lo => math.min(anchorOffset, headOffset);
  int get hi => math.max(anchorOffset, headOffset);
  bool get isCollapsed => anchorOffset == headOffset;

  factory SelectionViewDto.fromJson(Map<String, dynamic> json) {
    return SelectionViewDto(
      anchorLine: (json['anchorLine'] as num?)?.toInt() ?? 0,
      anchorCol: (json['anchorCol'] as num?)?.toInt() ?? 0,
      headLine: (json['headLine'] as num?)?.toInt() ?? 0,
      headCol: (json['headCol'] as num?)?.toInt() ?? 0,
      anchorOffset: (json['anchorOffset'] as num?)?.toInt() ?? 0,
      headOffset: (json['headOffset'] as num?)?.toInt() ?? 0,
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'anchorLine': anchorLine,
        'anchorCol': anchorCol,
        'headLine': headLine,
        'headCol': headCol,
        'anchorOffset': anchorOffset,
        'headOffset': headOffset,
      };
}

/// Inline diagnostic span projected onto a single [DisplayLineDto] for squiggles & hover.
class DiagnosticSpanDto {
  const DiagnosticSpanDto({
    required this.startCol,
    required this.endCol,
    required this.severity,
    this.source = '',
    required this.message,
  });

  final int startCol;
  final int endCol;
  final String severity; // 'error' | 'warning' | 'info'
  final String source;
  final String message;

  factory DiagnosticSpanDto.fromJson(Map<String, dynamic> json) {
    return DiagnosticSpanDto(
      startCol: (json['startCol'] as num?)?.toInt() ?? 0,
      endCol: (json['endCol'] as num?)?.toInt() ?? 1,
      severity: (json['severity'] as String?) ?? 'error',
      source: (json['source'] as String?) ?? '',
      message: (json['message'] as String?) ?? '',
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'startCol': startCol,
        'endCol': endCol,
        'severity': severity,
        'source': source,
        'message': message,
      };
}

/// Inline parameter or inferred-type inlay hint projected onto a [DisplayLineDto].
class InlayHintSpanDto {
  const InlayHintSpanDto({
    required this.col,
    required this.label,
    this.kind = 'type',
  });

  final int col;
  final String label;
  final String kind; // 'type' | 'parameter'

  factory InlayHintSpanDto.fromJson(Map<String, dynamic> json) {
    return InlayHintSpanDto(
      col: (json['col'] as num?)?.toInt() ?? 0,
      label: (json['label'] as String?) ?? '',
      kind: (json['kind'] as String?) ?? 'type',
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'col': col,
        'label': label,
        'kind': kind,
      };
}

/// One visual row of a virtualized [EditorDisplaySnapshotDto].
class DisplayLineDto {
  const DisplayLineDto({
    required this.lineNumber,
    required this.text,
    this.wrapSegment = 0,
    this.byteOffsetStart = 0,
    this.colOffsetStart = 0,
    this.tokens = const <TokenSpanDto>[],
    this.diagnostics = const <DiagnosticSpanDto>[],
    this.gutterIcon = '',
    this.gutterTarget = '',
    this.hasError = false,
    this.hasBreakpoint = false,
    this.breakpointCondition = '',
    this.isDebugActiveLine = false,
    this.debugInlineValues = '',
    this.gitChangeKind = '',
    this.gitHunkIndex = 0,
    this.hasBookmark = false,
    this.bookmarkMnemonic = '',
    this.coverage = '',
    this.inlineHint = '',
    this.inlayHints = const <InlayHintSpanDto>[],
    this.foldable = false,
    this.folded = false,
    this.foldHiddenLines = 0,
  });

  final int lineNumber; // 1-based logical line
  final String text;
  final int wrapSegment;
  final int byteOffsetStart;
  final int colOffsetStart;
  final List<TokenSpanDto> tokens;
  final List<DiagnosticSpanDto> diagnostics;
  final String gutterIcon;
  final String gutterTarget;
  final bool hasError;
  final bool hasBreakpoint;
  final String breakpointCondition;
  final bool isDebugActiveLine;
  final String debugInlineValues;
  final String gitChangeKind;
  final int gitHunkIndex;
  final bool hasBookmark;
  final String bookmarkMnemonic;
  final String coverage;
  final String inlineHint;
  final List<InlayHintSpanDto> inlayHints;
  final bool foldable;
  final bool folded;
  final int foldHiddenLines;

  factory DisplayLineDto.fromJson(Map<String, dynamic> json) {
    final rawTokens = json['tokens'] as List<dynamic>? ?? const <dynamic>[];
    final rawDiags = json['diagnostics'] as List<dynamic>? ?? const <dynamic>[];
    final rawInlays = json['inlayHints'] as List<dynamic>? ?? const <dynamic>[];
    return DisplayLineDto(
      lineNumber: (json['lineNumber'] as num?)?.toInt() ?? 1,
      wrapSegment: (json['wrapSegment'] as num?)?.toInt() ?? 0,
      byteOffsetStart: (json['byteOffsetStart'] as num?)?.toInt() ?? 0,
      colOffsetStart: (json['colOffsetStart'] as num?)?.toInt() ?? 0,
      text: (json['text'] as String?) ?? '',
      tokens: rawTokens
          .whereType<Map<String, dynamic>>()
          .map(TokenSpanDto.fromJson)
          .toList(growable: false),
      diagnostics: rawDiags
          .whereType<Map<String, dynamic>>()
          .map(DiagnosticSpanDto.fromJson)
          .toList(growable: false),
      gutterIcon: (json['gutterIcon'] as String?) ?? '',
      gutterTarget: (json['gutterTarget'] as String?) ?? '',
      hasError: (json['hasError'] as bool?) ?? false,
      hasBreakpoint: (json['hasBreakpoint'] as bool?) ?? false,
      breakpointCondition: (json['breakpointCondition'] as String?) ?? '',
      isDebugActiveLine: (json['isDebugActiveLine'] as bool?) ?? false,
      debugInlineValues: (json['debugInlineValues'] as String?) ?? '',
      gitChangeKind: (json['gitChangeKind'] as String?) ?? '',
      gitHunkIndex: (json['gitHunkIndex'] as num?)?.toInt() ?? 0,
      hasBookmark: (json['hasBookmark'] as bool?) ?? false,
      bookmarkMnemonic: (json['bookmarkMnemonic'] as String?) ?? '',
      coverage: (json['coverage'] as String?) ?? '',
      inlineHint: (json['inlineHint'] as String?) ?? '',
      inlayHints: rawInlays
          .whereType<Map<String, dynamic>>()
          .map(InlayHintSpanDto.fromJson)
          .where((InlayHintSpanDto h) => h.label.isNotEmpty)
          .toList(growable: false),
      foldable: (json['foldable'] as bool?) ?? false,
      folded: (json['folded'] as bool?) ?? false,
      foldHiddenLines: (json['foldHiddenLines'] as num?)?.toInt() ?? 0,
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'lineNumber': lineNumber,
        'wrapSegment': wrapSegment,
        'byteOffsetStart': byteOffsetStart,
        'colOffsetStart': colOffsetStart,
        'text': text,
        'tokens': tokens.map((TokenSpanDto t) => t.toJson()).toList(growable: false),
        'diagnostics': diagnostics.map((DiagnosticSpanDto d) => d.toJson()).toList(growable: false),
        'gutterIcon': gutterIcon,
        'gutterTarget': gutterTarget,
        'hasError': hasError,
        'hasBreakpoint': hasBreakpoint,
        'breakpointCondition': breakpointCondition,
        if (isDebugActiveLine) 'isDebugActiveLine': isDebugActiveLine,
        if (debugInlineValues.isNotEmpty) 'debugInlineValues': debugInlineValues,
        if (gitChangeKind.isNotEmpty) 'gitChangeKind': gitChangeKind,
        if (gitChangeKind.isNotEmpty) 'gitHunkIndex': gitHunkIndex,
        if (hasBookmark) 'hasBookmark': hasBookmark,
        if (bookmarkMnemonic.isNotEmpty) 'bookmarkMnemonic': bookmarkMnemonic,
        'coverage': coverage,
        'inlineHint': inlineHint,
        if (inlayHints.isNotEmpty)
          'inlayHints': inlayHints.map((InlayHintSpanDto h) => h.toJson()).toList(growable: false),
        'foldable': foldable,
        'folded': folded,
        'foldHiddenLines': foldHiddenLines,
      };
}

/// One enclosing declaration header pinned at the top of the viewport during Sticky Scroll.
class StickyScopeDto {
  const StickyScopeDto({
    required this.lineNumber,
    required this.text,
    this.kind = 'scope',
  });

  final int lineNumber; // 1-based line number
  final String text;
  final String kind;

  factory StickyScopeDto.fromJson(Map<String, dynamic> json) {
    return StickyScopeDto(
      lineNumber: (json['lineNumber'] as num?)?.toInt() ?? 1,
      text: (json['text'] as String?) ?? '',
      kind: (json['kind'] as String?) ?? 'scope',
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'lineNumber': lineNumber,
        'text': text,
        'kind': kind,
      };
}

/// One marker tick on the right-edge Error & Change Stripe overview scrollbar.
class OverviewMarkerDto {
  const OverviewMarkerDto({
    required this.line,
    required this.kind,
  });

  final int line; // 1-based logical line
  final String kind; // error | warning | breakpoint | bookmark | git_added | git_modified | git_deleted | debug

  factory OverviewMarkerDto.fromJson(Map<String, dynamic> json) {
    return OverviewMarkerDto(
      line: (json['line'] as num?)?.toInt() ?? 1,
      kind: (json['kind'] as String?) ?? 'warning',
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'line': line,
        'kind': kind,
      };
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
    this.softWrapColumn = 0,
    this.selections = const <SelectionViewDto>[],
    this.stickyScopes = const <StickyScopeDto>[],
    this.overviewMarkers = const <OverviewMarkerDto>[],
  });

  final String docId;
  final String path;
  final String language;
  final int revision;
  final bool dirty;
  final int totalLines;
  final int startLine;
  final int activeLine;
  final int softWrapColumn;
  final List<SelectionViewDto> selections;
  final List<StickyScopeDto> stickyScopes;
  final List<OverviewMarkerDto> overviewMarkers;
  final List<DisplayLineDto> lines;

  factory EditorDisplaySnapshotDto.fromJson(Map<String, dynamic> json) {
    final rawLines = json['lines'] as List<dynamic>? ?? const <dynamic>[];
    final rawSels = json['selections'] as List<dynamic>? ?? const <dynamic>[];
    final rawSticky = json['stickyScopes'] as List<dynamic>? ?? const <dynamic>[];
    final rawMarkers = json['overviewMarkers'] as List<dynamic>? ?? const <dynamic>[];
    return EditorDisplaySnapshotDto(
      docId: (json['docId'] as String?) ?? '',
      path: (json['path'] as String?) ?? '',
      language: (json['language'] as String?) ?? 'plaintext',
      revision: (json['revision'] as num?)?.toInt() ?? 1,
      dirty: (json['dirty'] as bool?) ?? false,
      totalLines: (json['totalLines'] as num?)?.toInt() ?? rawLines.length,
      startLine: (json['startLine'] as num?)?.toInt() ?? 0,
      activeLine: (json['activeLine'] as num?)?.toInt() ?? 0,
      softWrapColumn: (json['softWrapColumn'] as num?)?.toInt() ?? 0,
      selections: rawSels
          .whereType<Map<String, dynamic>>()
          .map(SelectionViewDto.fromJson)
          .toList(growable: false),
      stickyScopes: rawSticky
          .whereType<Map<String, dynamic>>()
          .map(StickyScopeDto.fromJson)
          .where((StickyScopeDto s) => s.text.isNotEmpty)
          .toList(growable: false),
      overviewMarkers: rawMarkers
          .whereType<Map<String, dynamic>>()
          .map(OverviewMarkerDto.fromJson)
          .toList(growable: false),
      lines: rawLines
          .whereType<Map<String, dynamic>>()
          .map(DisplayLineDto.fromJson)
          .toList(growable: false),
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'docId': docId,
        'path': path,
        'language': language,
        'revision': revision,
        'dirty': dirty,
        'totalLines': totalLines,
        'startLine': startLine,
        'activeLine': activeLine,
        'softWrapColumn': softWrapColumn,
        'selections': selections.map((SelectionViewDto s) => s.toJson()).toList(growable: false),
        'lines': lines.map((DisplayLineDto l) => l.toJson()).toList(growable: false),
      };
}

/// Persistent tool-window dock geometry synced via `workspace.getDockLayout` /
/// `workspace.setDockLayout`.
class DockLayoutDto {
  const DockLayoutDto({
    this.showProject = true,
    this.showBottom = true,
    this.showFlutterInspector = false,
    this.leftWidth = 265.0,
    this.rightWidth = 260.0,
    this.bottomHeight = 230.0,
    this.editorSplitMode = 'single',
    this.detachedPanels = const <String>[],
  });

  final bool showProject;
  final bool showBottom;
  final bool showFlutterInspector;
  final double leftWidth;
  final double rightWidth;
  final double bottomHeight;
  final String editorSplitMode;
  final List<String> detachedPanels;

  bool isDetached(String panelId) => detachedPanels.contains(panelId);

  DockLayoutDto copyWith({
    bool? showProject,
    bool? showBottom,
    bool? showFlutterInspector,
    double? leftWidth,
    double? rightWidth,
    double? bottomHeight,
    String? editorSplitMode,
    List<String>? detachedPanels,
  }) {
    return DockLayoutDto(
      showProject: showProject ?? this.showProject,
      showBottom: showBottom ?? this.showBottom,
      showFlutterInspector: showFlutterInspector ?? this.showFlutterInspector,
      leftWidth: (leftWidth ?? this.leftWidth).clamp(140.0, 640.0),
      rightWidth: (rightWidth ?? this.rightWidth).clamp(140.0, 640.0),
      bottomHeight: (bottomHeight ?? this.bottomHeight).clamp(80.0, 4000.0),
      editorSplitMode: editorSplitMode ?? this.editorSplitMode,
      detachedPanels: detachedPanels ?? this.detachedPanels,
    );
  }

  factory DockLayoutDto.fromJson(Map<String, dynamic> json) {
    final rawDetached = json['detachedPanels'] as List<dynamic>? ?? const <dynamic>[];
    return DockLayoutDto(
      showProject: (json['showProject'] as bool?) ?? true,
      showBottom: (json['showBottom'] as bool?) ?? true,
      showFlutterInspector: (json['showFlutterInspector'] as bool?) ?? false,
      leftWidth: ((json['leftWidth'] as num?)?.toDouble() ?? 265.0).clamp(140.0, 640.0),
      rightWidth: ((json['rightWidth'] as num?)?.toDouble() ?? 260.0).clamp(140.0, 640.0),
      bottomHeight: ((json['bottomHeight'] as num?)?.toDouble() ?? 230.0).clamp(80.0, 4000.0),
      editorSplitMode: (json['editorSplitMode'] as String?) == 'vertical' ? 'vertical' : 'single',
      detachedPanels: rawDetached.whereType<String>().toList(growable: false),
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'showProject': showProject,
        'showBottom': showBottom,
        'showFlutterInspector': showFlutterInspector,
        'leftWidth': leftWidth,
        'rightWidth': rightWidth,
        'bottomHeight': bottomHeight,
        'editorSplitMode': editorSplitMode,
        'detachedPanels': detachedPanels,
      };
}

/// One effective shortcut entry returned by `keymap.get`.
class KeyBindingDto {
  const KeyBindingDto({
    required this.actionId,
    required this.label,
    required this.shortcut,
    this.custom = false,
  });

  final String actionId;
  final String label;
  final String shortcut;
  final bool custom;

  factory KeyBindingDto.fromJson(Map<String, dynamic> json) {
    return KeyBindingDto(
      actionId: (json['actionId'] as String?) ?? '',
      label: (json['label'] as String?) ?? '',
      shortcut: (json['shortcut'] as String?) ?? '',
      custom: (json['custom'] as bool?) ?? false,
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'actionId': actionId,
        'label': label,
        'shortcut': shortcut,
        'custom': custom,
      };
}

/// Shortcut collision reported by `keymap.get` / `keymap.setBinding`.
class KeymapConflictDto {
  const KeymapConflictDto({required this.shortcut, required this.actionIds});

  final String shortcut;
  final List<String> actionIds;

  factory KeymapConflictDto.fromJson(Map<String, dynamic> json) {
    final raw = json['actionIds'] as List<dynamic>? ?? const <dynamic>[];
    return KeymapConflictDto(
      shortcut: (json['shortcut'] as String?) ?? '',
      actionIds: raw.whereType<String>().toList(growable: false),
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'shortcut': shortcut,
        'actionIds': actionIds,
      };
}

/// Keymap profile returned by `keymap.get`, `keymap.setPreset`, and `keymap.setBinding`.
class KeymapProfileDto {
  const KeymapProfileDto({
    required this.preset,
    required this.overrides,
    required this.bindings,
    this.conflicts = const <KeymapConflictDto>[],
  });

  final String preset;
  final Map<String, String> overrides;
  final List<KeyBindingDto> bindings;
  final List<KeymapConflictDto> conflicts;

  factory KeymapProfileDto.fromJson(Map<String, dynamic> json) {
    final rawOv = json['overrides'] as Map<String, dynamic>? ?? const <String, dynamic>{};
    final rawBindings = json['bindings'] as List<dynamic>? ?? const <dynamic>[];
    final rawConflicts = json['conflicts'] as List<dynamic>? ?? const <dynamic>[];
    return KeymapProfileDto(
      preset: (json['preset'] as String?) ?? 'intellij',
      overrides: rawOv.map((String k, dynamic v) => MapEntry<String, String>(k, v.toString())),
      bindings: rawBindings
          .whereType<Map<String, dynamic>>()
          .map(KeyBindingDto.fromJson)
          .toList(growable: false),
      conflicts: rawConflicts
          .whereType<Map<String, dynamic>>()
          .map(KeymapConflictDto.fromJson)
          .toList(growable: false),
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'preset': preset,
        'overrides': overrides,
        'bindings': bindings.map((KeyBindingDto b) => b.toJson()).toList(growable: false),
        'conflicts': conflicts.map((KeymapConflictDto c) => c.toJson()).toList(growable: false),
      };
}

/// Background Engine job snapshot returned by `jobs.*`.
class JobInfoDto {
  const JobInfoDto({
    required this.id,
    required this.kind,
    required this.label,
    required this.status,
    this.progress = 0.0,
    this.cancelLatencyMs = 0.0,
  });

  final String id;
  final String kind;
  final String label;
  final String status;
  final double progress;
  final double cancelLatencyMs;

  bool get isActive => status == 'queued' || status == 'running';

  factory JobInfoDto.fromJson(Map<String, dynamic> json) {
    return JobInfoDto(
      id: (json['id'] as String?) ?? '',
      kind: (json['kind'] as String?) ?? '',
      label: (json['label'] as String?) ?? '',
      status: (json['status'] as String?) ?? 'completed',
      progress: (json['progress'] as num?)?.toDouble() ?? 0.0,
      cancelLatencyMs: (json['cancelLatencyMs'] as num?)?.toDouble() ?? 0.0,
    );
  }

  Map<String, dynamic> toJson() => <String, dynamic>{
        'id': id,
        'kind': kind,
        'label': label,
        'status': status,
        'progress': progress,
        'cancelLatencyMs': cancelLatencyMs,
      };
}

/// One target device returned by `flutter.devices`.
class FlutterDeviceDto {
  const FlutterDeviceDto({
    required this.id,
    required this.name,
    this.platform = '',
    this.category = '',
  });

  final String id;
  final String name;
  final String platform;
  final String category;

  factory FlutterDeviceDto.fromJson(Map<String, dynamic> json) {
    return FlutterDeviceDto(
      id: (json['id'] as String?) ?? '',
      name: (json['name'] as String?) ?? '',
      platform: (json['platform'] as String?) ?? '',
      category: (json['category'] as String?) ?? '',
    );
  }
}

/// Live widget node returned by `flutter.widgetTree` / `flutter.selectWidget`.
class WidgetInspectorNodeDto {
  const WidgetInspectorNodeDto({
    required this.id,
    required this.widgetType,
    this.sourcePath = '',
    this.line = 0,
    this.renderBox = '',
    this.children = const <WidgetInspectorNodeDto>[],
  });

  final String id;
  final String widgetType;
  final String sourcePath;
  final int line;
  final String renderBox;
  final List<WidgetInspectorNodeDto> children;

  factory WidgetInspectorNodeDto.fromJson(Map<String, dynamic> json) {
    final rawChildren = json['children'] as List<dynamic>? ?? const <dynamic>[];
    return WidgetInspectorNodeDto(
      id: (json['id'] as String?) ?? '',
      widgetType: (json['widgetType'] as String?) ?? '',
      sourcePath: (json['sourcePath'] as String?) ?? '',
      line: (json['line'] as num?)?.toInt() ?? 0,
      renderBox: (json['renderBox'] as String?) ?? '',
      children: rawChildren
          .whereType<Map<String, dynamic>>()
          .map(WidgetInspectorNodeDto.fromJson)
          .toList(growable: false),
    );
  }
}

/// UI-Swap Seam client interface: Flutter panels dispatch registered commands
/// and read snapshots without holding semantic or compiler state locally.
abstract class MachEngineClient {
  bool get isConnectedToDaemon;
  bool get supportsStreamingRun => isConnectedToDaemon;
  bool get supportsLiveFileWatch => isConnectedToDaemon;
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params);
}

/// Connects to `mach-cli serve` over a local Unix domain socket speaking
/// newline-delimited JSON-RPC 2.0, falling back cleanly when offline.
///
/// Connections are kept alive and reused (issue #4) instead of paying a
/// connect + teardown per command. `machd` answers requests on one connection
/// strictly in order, so each pooled connection carries at most one in-flight
/// request; concurrent commands borrow separate connections, which keeps the
/// daemon-side parallelism exactly as it was with one socket per command.
/// Responses are matched by JSON-RPC id, and any connection that errors,
/// times out, or is closed by the daemon is discarded rather than reused.
/// Large replies are JSON-decoded on a background isolate so they do not
/// stall the UI isolate.
class UnixSocketEngineClient implements MachEngineClient {
  UnixSocketEngineClient({
    required this.socketPath,
    this.token = '',
    this.maxIdleConnections = 4,
    this.isolateDecodeThreshold = 64 * 1024,
  });

  final String socketPath;
  final String token;

  /// Upper bound on idle sockets kept open for reuse.
  final int maxIdleConnections;

  /// Replies at least this many characters long are decoded off the UI isolate.
  final int isolateDecodeThreshold;

  static const Duration _connectTimeout = Duration(milliseconds: 250);
  static const Duration _replyTimeout = Duration(seconds: 15);

  final List<_DaemonConnection> _idle = <_DaemonConnection>[];
  final Set<_DaemonConnection> _busy = <_DaemonConnection>{};
  int _nextId = 1;
  bool _connected = false;
  bool _closed = false;

  @override
  bool get isConnectedToDaemon => _connected;

  @override
  bool get supportsStreamingRun => _connected;

  @override
  bool get supportsLiveFileWatch => _connected;

  int _connectCount = 0;

  /// Number of sockets this client has opened; exposed for tests.
  @visibleForTesting
  int get connectCount => _connectCount;

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    if (_closed) {
      throw StateError('UnixSocketEngineClient is closed');
    }
    final _DaemonConnection conn = await _acquire();
    final int reqId = _nextId++;
    final String payload = jsonEncode(<String, dynamic>{
      'jsonrpc': '2.0',
      'id': reqId,
      'method': 'command.run',
      'token': token,
      'params': <String, dynamic>{'id': id, 'params': params},
    });
    String line;
    try {
      line = await conn.request(payload).timeout(_replyTimeout);
    } catch (_) {
      // The reply may still arrive later; never reuse a connection whose
      // request/response pairing is now uncertain.
      _discard(conn);
      rethrow;
    }
    final Map<String, dynamic> decoded;
    try {
      decoded = await _decodeReply(line, isolateDecodeThreshold);
      final Object? replyId = decoded['id'];
      if (replyId != null && replyId is num && replyId.toInt() != reqId) {
        throw StateError('machd reply id $replyId does not match request $reqId');
      }
    } catch (_) {
      _discard(conn);
      rethrow;
    }
    _release(conn);
    if (decoded['error'] != null) {
      throw StateError(decoded['error'].toString());
    }
    return decoded['result'];
  }

  /// Closes every pooled connection. In-flight commands still complete or fail.
  Future<void> close() async {
    _closed = true;
    final List<_DaemonConnection> all = <_DaemonConnection>[..._idle, ..._busy];
    _idle.clear();
    _busy.clear();
    await Future.wait(all.map((c) => c.close()));
  }

  Future<_DaemonConnection> _acquire() async {
    while (_idle.isNotEmpty) {
      final _DaemonConnection conn = _idle.removeLast();
      if (conn.isOpen) {
        _busy.add(conn);
        return conn;
      }
      unawaited(conn.close());
    }
    final Socket sock;
    try {
      sock = await Socket.connect(
        InternetAddress(socketPath, type: InternetAddressType.unix),
        0,
        timeout: _connectTimeout,
      );
    } catch (_) {
      _connected = false;
      rethrow;
    }
    _connectCount++;
    _connected = true;
    final _DaemonConnection conn = _DaemonConnection(sock);
    _busy.add(conn);
    return conn;
  }

  void _release(_DaemonConnection conn) {
    _busy.remove(conn);
    if (_closed || !conn.isOpen || _idle.length >= maxIdleConnections) {
      unawaited(conn.close());
      return;
    }
    _idle.add(conn);
  }

  void _discard(_DaemonConnection conn) {
    _busy.remove(conn);
    _idle.remove(conn);
    unawaited(conn.close());
  }
}

/// Decodes one JSON-RPC reply line, moving large payloads off the UI isolate.
/// Top-level so the isolate closure captures only [line].
Future<Map<String, dynamic>> _decodeReply(String line, int isolateThreshold) async {
  if (line.length >= isolateThreshold) {
    return Isolate.run(() => jsonDecode(line) as Map<String, dynamic>);
  }
  return jsonDecode(line) as Map<String, dynamic>;
}

/// One long-lived socket to `machd` with a line-oriented reader. It tracks
/// whether the daemon closed it so idle connections are never reused stale.
class _DaemonConnection {
  _DaemonConnection(this._socket) {
    _sub = _socket
        .cast<List<int>>()
        .transform(utf8.decoder)
        .transform(const LineSplitter())
        .listen(
          _onLine,
          onError: _onError,
          onDone: () => _onError(const SocketException('machd closed the connection')),
          cancelOnError: true,
        );
  }

  final Socket _socket;
  late final StreamSubscription<String> _sub;
  Completer<String>? _pending;
  bool _open = true;

  bool get isOpen => _open;

  Future<String> request(String payload) async {
    if (!_open) {
      throw const SocketException('machd connection is closed');
    }
    if (_pending != null) {
      throw StateError('machd connection already has a request in flight');
    }
    final Completer<String> pending = Completer<String>();
    _pending = pending;
    try {
      _socket.add(utf8.encode('$payload\n'));
      await _socket.flush();
    } catch (e) {
      _fail(e);
    }
    return pending.future;
  }

  void _onLine(String line) {
    final Completer<String>? pending = _pending;
    _pending = null;
    if (pending == null) {
      // Unsolicited frame (e.g. a late reply after a timeout): the pairing is
      // broken, so stop using this connection.
      _fail(StateError('unexpected frame from machd'));
      return;
    }
    pending.complete(line);
  }

  void _onError(Object error) => _fail(error);

  void _fail(Object error) {
    _open = false;
    final Completer<String>? pending = _pending;
    _pending = null;
    if (pending != null && !pending.isCompleted) {
      pending.completeError(error);
    }
  }

  Future<void> close() async {
    _fail(const SocketException('machd connection closed by client'));
    await _sub.cancel();
    _socket.destroy();
  }
}

/// Deterministic in-memory fallback client used by headless Flutter widget tests
/// and standalone UI previews before attaching to `machd`. Supports interactive
/// multi-cursor edits, rectangular selection, folding, soft wrap, undo/redo,
/// and persistent dock layout commands matching the real Go Engine protocol.
class FallbackPreviewEngineClient implements MachEngineClient {
  FallbackPreviewEngineClient({
    this.enableStreamingRun = false,
    this.enableLiveFileWatch = false,
    this.previewUpdateInfo,
  }) {
    _buffer = _defaultSource;
  }

  final bool enableStreamingRun;
  final bool enableLiveFileWatch;
  final Map<String, dynamic>? previewUpdateInfo;
  Map<String, dynamic> _previewUpdateStatus = const <String, dynamic>{
    'updateId': '',
    'stage': 'idle',
    'running': false,
  };

  @override
  bool get supportsStreamingRun => enableStreamingRun;

  @override
  bool get supportsLiveFileWatch => enableLiveFileWatch;

  // Tier 1 preview state for external file watcher & streaming runs.
  int _previewWatchVersion = 0;
  final List<Map<String, dynamic>> _previewWatchQueue = <Map<String, dynamic>>[];
  final Map<String, String> _previewDiskContents = <String, String>{};
  int _previewStreamSeq = 0;
  final Map<String, Map<String, dynamic>> _previewStreamRuns = <String, Map<String, dynamic>>{};
  String _previewJdtlsPath = '';
  String _previewGoplsPath = '';
  String _previewDlvPath = '';
  final List<Map<String, dynamic>> _previewStashes = <Map<String, dynamic>>[];
  int _previewAgentSeq = 0;
  final List<Map<String, dynamic>> _previewAgentProviders = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': 'claude',
      'kind': 'claude',
      'name': 'Claude Code',
      'description': 'Anthropic Claude Code CLI with streaming JSON, tools, and session resume',
      'binaryPath': '/usr/local/bin/claude',
      'resolvedBin': '/usr/local/bin/claude',
      'defaultModel': '',
      'models': <String>['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5', 'claude-sonnet-4-6'],
      'modelOptions': <Map<String, dynamic>>[
        <String, dynamic>{
          'id': 'claude-opus-5-5',
          'name': 'Opus 5.5',
          'section': 'main',
          'effortLevels': <String>['low', 'medium', 'high', 'xhigh', 'max'],
          'defaultEffort': 'medium',
        },
        <String, dynamic>{
          'id': 'claude-sonnet-5-5',
          'name': 'Sonnet 5.5',
          'section': 'main',
          'effortLevels': <String>['low', 'medium', 'high', 'xhigh', 'max'],
          'defaultEffort': 'medium',
        },
        <String, dynamic>{
          'id': 'claude-haiku-5-5',
          'name': 'Haiku 5.5',
          'section': 'main',
          'effortLevels': <String>['low', 'medium', 'high'],
          'defaultEffort': 'medium',
        },
        <String, dynamic>{
          'id': 'claude-sonnet-4-6',
          'name': 'Sonnet 4.6',
          'section': 'overflow',
          'effortLevels': <String>['low', 'medium', 'high'],
          'defaultEffort': 'medium',
        },
      ],
      'permissionMode': 'default',
      'protocol': 'claude-stream-json',
      'enabled': true,
      'builtIn': true,
      'installed': true,
      'version': '2.1.346 (Claude Code)',
      'installHint': 'npm install -g @anthropic-ai/claude-code',
    },
    <String, dynamic>{
      'id': 'codex',
      'kind': 'codex',
      'name': 'Codex',
      'description': 'OpenAI Codex CLI (`codex exec --json`) with reasoning traces and session resume',
      'binaryPath': '/usr/local/bin/codex',
      'resolvedBin': '/usr/local/bin/codex',
      'defaultModel': 'gpt-6.3-astra',
      'models': <String>['gpt-6.3-astra', 'gpt-6.2-sol', 'gpt-6-astra'],
      'modelOptions': <Map<String, dynamic>>[
        <String, dynamic>{
          'id': 'gpt-6.3-astra',
          'name': 'GPT-6.3-Astra',
          'section': 'main',
          'effortLevels': <String>['low', 'medium', 'high', 'xhigh', 'max'],
          'defaultEffort': 'low',
        },
        <String, dynamic>{
          'id': 'gpt-6.2-sol',
          'name': 'GPT-6.2-Sol',
          'section': 'main',
          'effortLevels': <String>['low', 'medium', 'high', 'xhigh', 'max'],
          'defaultEffort': 'low',
        },
        <String, dynamic>{
          'id': 'gpt-6-astra',
          'name': 'GPT-6-Astra',
          'section': 'overflow',
          'effortLevels': <String>['low', 'medium', 'high'],
          'defaultEffort': 'medium',
        },
      ],
      'permissionMode': 'auto-edit',
      'protocol': 'codex-jsonl',
      'enabled': true,
      'builtIn': true,
      'installed': true,
      'version': 'codex-cli 0.177.4',
      'installHint': 'npm install -g @openai/codex',
    },
  ];
  final List<Map<String, dynamic>> _previewAgentThreads = <Map<String, dynamic>>[];

  /// Test helper: simulate an external tool (e.g. Claude Code / git) modifying files on disk.
  void simulateExternalFileChange({
    String? reloadedDocId,
    String? reloadedContent,
    String? conflictDocId,
    String? conflictDiskContent,
    bool treeChanged = false,
    bool gitChanged = true,
  }) {
    _previewWatchVersion++;
    if (reloadedDocId != null && reloadedContent != null) {
      _previewFiles[reloadedDocId] = reloadedContent;
      _previewDiskContents[reloadedDocId] = reloadedContent;
      if (_activePreviewDoc == reloadedDocId) {
        _buffer = reloadedContent;
        _revision++;
      }
    }
    if (conflictDocId != null && conflictDiskContent != null) {
      _previewDiskContents[conflictDocId] = conflictDiskContent;
    }
    _previewWatchQueue.add(<String, dynamic>{
      'version': _previewWatchVersion,
      'treeChanged': treeChanged,
      'gitChanged': gitChanged,
      'changedFiles': <String>[
        ?reloadedDocId,
        ?conflictDocId,
      ],
      'deletedFiles': const <String>[],
      'reloadedDocs': <String>[?reloadedDocId],
      'conflictDocs': <String>[?conflictDocId],
    });
  }

  static const String _defaultDocId = 'engine/session/session.go';
  static const String _defaultSource =
      '// Mach L5 Session: every GUI, CLI, and MCP action is a registered command.\n'
      'package session\n'
      '\n'
      'type Session struct {\n'
      '    registry  *CommandRegistry\n'
      '    stubIndex *index.StubIndex\n'
      '}\n'
      '\n'
      'func TestPanicHuntSweepsEveryRegisteredCommand(t *testing.T) {\n'
      '    t.Run("rejects hostile JSON without panicking", func(t *testing.T) {})\n'
      '}\n';

  final List<String> dispatchedCommands = <String>[];
  final Map<String, Map<String, dynamic>> lastCommandParams = <String, Map<String, dynamic>>{};
  late String _buffer;
  int _revision = 1;
  bool _dirty = false;
  int _softWrapColumn = 0;
  DockLayoutDto _dockLayout = const DockLayoutDto();
  String _keymapPreset = 'intellij';
  final Map<String, String> _keymapOverrides = <String, String>{};
  int _nextJobSeq = 1;
  final List<JobInfoDto> _jobs = <JobInfoDto>[];
  final Map<int, String> _breakpoints = <int, String>{}; // 1-based line -> condition
  bool _compoundActive = false;
  String _compoundConfigName = 'Full Stack: Go Engine + Flutter Desktop';
  List<Map<String, dynamic>> _compoundLogs = <Map<String, dynamic>>[];
  final List<Map<String, dynamic>> _previewRunConfigs = <Map<String, dynamic>>[
    <String, dynamic>{
      'id': 'compound:go+flutter',
      'name': 'Full Stack: Go Engine + Flutter Desktop',
      'kind': 'compound.fullstack',
      'workingDir': '',
      'target': '',
      'compoundIds': <String>['go-test:mach.dev', 'flutter-run:mach_desktop'],
    },
    <String, dynamic>{
      'id': 'go-test:mach.dev',
      'name': 'Go Tests (mach.dev) · dlv-dap',
      'kind': 'go.test',
      'workingDir': '',
      'target': './...',
      'args': <String>[],
    },
    <String, dynamic>{
      'id': 'flutter-run:mach_desktop',
      'name': 'Flutter Run (mach_desktop) · dart-dap',
      'kind': 'flutter.app',
      'workingDir': 'apps/mach_desktop',
      'target': 'lib/main.dart',
      'args': <String>[],
    },
  ];
  bool _previewConflictResolved = false;
  bool _previewCheckForUpdates = true;
  bool _previewFontLigatures = false;
  bool _previewFileStaged = false;
  bool _previewHunkRolledBack = false;
  String _previewBranch = 'main';
  final List<String> _previewWatches = <String>[];
  final List<Map<String, dynamic>> _previewNavHistory = <Map<String, dynamic>>[];
  int _previewNavIndex = -1;
  final List<Map<String, dynamic>> _previewRecentFiles = <Map<String, dynamic>>[];
  final List<Map<String, dynamic>> _previewBookmarks = <Map<String, dynamic>>[];
  String _previewDebugActivePath = '';
  int _previewDebugActiveLine = 0;
  String _previewDebugInlineValues = '';
  final List<Map<String, dynamic>> _previewRemotes = <Map<String, dynamic>>[
    <String, dynamic>{
      'name': 'origin',
      'fetchUrl': 'git@github.com:mach-dev/mach.git',
      'pushUrl': 'git@github.com:mach-dev/mach.git',
    },
  ];
  final List<Map<String, dynamic>> _previewBranches = <Map<String, dynamic>>[
    <String, dynamic>{
      'name': 'main',
      'current': true,
      'shortHash': '7581ddc',
      'subject': 'M8: Go <-> Flutter API symbol bridge',
      'remote': false,
    },
    <String, dynamic>{
      'name': 'feature/vcs-studio',
      'current': false,
      'shortHash': 'a4c910e',
      'subject': 'Add interactive diff hunks and 3-way merge studio',
      'remote': false,
    },
    <String, dynamic>{
      'name': 'release/v1.0',
      'current': false,
      'shortHash': '3d91b22',
      'subject': 'Prepare release candidate',
      'remote': false,
    },
  ];
  final List<Map<String, dynamic>> _previewCommits = <Map<String, dynamic>>[
    <String, dynamic>{
      'hash': '7581ddcaaf876842b2f0878e0f956344113cb568',
      'shortHash': '7581ddc',
      'parents': <String>['a4c910e00001', '3d91b2200002'],
      'author': 'Mach Contributor',
      'date': '2026-12-02',
      'subject': 'M8: Go <-> Flutter API symbol bridge and Compound process multiplexer',
      'refs': 'HEAD -> main',
      'lane': 0,
    },
    <String, dynamic>{
      'hash': 'a4c910e00001',
      'shortHash': 'a4c910e',
      'parents': <String>['3d91b2200002'],
      'author': 'Mach Contributor',
      'date': '2026-12-01',
      'subject': 'Add interactive diff hunks and 3-way merge studio',
      'refs': 'feature/vcs-studio',
      'lane': 1,
    },
    <String, dynamic>{
      'hash': '3d91b2200002',
      'shortHash': '3d91b22',
      'parents': <String>[],
      'author': 'Mach Contributor',
      'date': '2026-11-30',
      'subject': 'Initial Mach workspace engine',
      'refs': 'release/v1.0',
      'lane': 0,
    },
  ];
  int _previewTermSeq = 0;
  String _previewTermSessionId = '';
  final Map<String, List<Map<String, dynamic>>> _previewTermSessions =
      <String, List<Map<String, dynamic>>>{};
  final Map<int, String> _previewCoverage = <int, String>{};
  final Map<int, String> _previewProfileHints = <int, String>{};
  bool _previewVimEnabled = false;
  String _previewVimMode = 'normal';
  String _previewLocale = 'en';
  String _previewGoPath = '';
  String _previewFlutterPath = '';
  String _previewJavaHome = '';
  String _previewGradlePath = '';
  String _previewMavenPath = '';
  double _previewUiZoom = 1.35;
  String _previewTheme = 'islands-dark';
  int _previewUiFontSize = 14;
  int _previewEditorFontSize = 14;
  int _previewTabSize = 4;
  bool _previewFormatOnSave = true;
  bool _previewAutoSave = true;
  bool _previewHotReloadOnSave = true;
  final List<Map<String, dynamic>> _previewHistory = <Map<String, dynamic>>[
    <String, dynamic>{
      'sha256': 'baseline-sha256-0001',
      'label': 'baseline',
      'savedAt': '2026-12-05T00:00:00Z',
      'bytes': 312,
      'content': _defaultSource,
    },
  ];
  int _previewHistoryMaxDepth = 500;
  int _previewViewportMaxLines = 80;
  Map<String, dynamic> _previewWorkspaceState = <String, dynamic>{
    'openFiles': <Map<String, dynamic>>[],
    'activePath': '',
  };
  final Map<String, String> _previewFiles = <String, String>{
    'engine/session/session.go': _defaultSource,
    'engine/text/rope.go': 'package text\n\n// Chunked B-tree Rope for O(log n) edits.\ntype Rope struct{}\n',
    'apps/mach_desktop/lib/main.dart': 'import \'package:flutter/material.dart\';\n\nvoid main() => runApp(const SizedBox());\n',
    'go.mod': 'module mach.dev\n\ngo 1.26\n',
  };
  final Set<String> _previewDirs = <String>{
    'engine',
    'engine/session',
    'engine/text',
    'apps',
    'apps/mach_desktop',
    'apps/mach_desktop/lib',
  };
  final List<String> _previewOpenDocs = <String>['engine/session/session.go'];
  String _activePreviewDoc = 'engine/session/session.go';
  final List<Map<String, dynamic>> previewProblems = <Map<String, dynamic>>[];
  final List<Map<String, dynamic>> _previewRecentProjects = <Map<String, dynamic>>[
    <String, dynamic>{
      'path': '/projects/ide',
      'name': 'ide',
      'lastOpenedAt': '2026-12-04T08:00:00Z',
      'facets': <String>['go.module', 'flutter.app'],
    },
    <String, dynamic>{
      'path': '/projects/orders_api',
      'name': 'orders_api',
      'lastOpenedAt': '2026-12-03T18:00:00Z',
      'facets': <String>['go.module'],
    },
  ];
  List<(int, int)> _selections = <(int, int)>[(0, 0)];
  final Map<int, int> _foldedRanges = <int, int>{}; // startLine -> endLine
  final List<(String, List<(int, int)>)> _undoStack = <(String, List<(int, int)>)>[];
  final List<(String, List<(int, int)>)> _redoStack = <(String, List<(int, int)>)>[];

  @override
  bool get isConnectedToDaemon => false;

  String get currentBufferText => _buffer;

  @override
  Future<dynamic> dispatchCommand(String id, Map<String, dynamic> params) async {
    dispatchedCommands.add(id);
    lastCommandParams[id] = Map<String, dynamic>.from(params);
    switch (id) {
      case 'flutter.hotReload':
        return <String, dynamic>{
          'mode': 'hot_reload',
          'status': 'no_active_flutter_daemon_session',
          'daemonAttached': false,
        };
      case 'flutter.sdks':
        return <String, dynamic>{
          'found': true,
          'active': <String, dynamic>{
            'flutterVersion': '3.44.9',
            'dartVersion': '3.12.2',
          },
        };
      case 'flutter.lspStatus':
        return <String, dynamic>{
          'name': 'dart-lsp',
          'state': 'stopped',
          'attached': false,
        };
      case 'flutter.devices':
        return <String, dynamic>{
          'daemonAttached': false,
          'devices': const <dynamic>[],
        };
      case 'flutter.widgetTree':
        return <String, dynamic>{
          'attached': false,
          'status': <String, dynamic>{'attached': false},
        };
      case 'flutter.selectWidget':
        return <String, dynamic>{
          'attached': false,
          'status': <String, dynamic>{'attached': false},
        };
      case 'debug.startDart':
        return <String, dynamic>{
          'adapter': 'dart-dap',
          'attached': false,
          'status': 'idle',
        };
      case 'code.contextActions':
        final String applyId = (params['applyActionId'] as String?) ?? '';
        if (applyId.isNotEmpty) {
          _revision++;
          return <String, dynamic>{
            'kind': 'refactor.intention',
            'description': 'Applied $applyId',
            'applied': true,
            'fileCount': 1,
          };
        }
        return <String, dynamic>{
          'docId': _defaultDocId,
          'count': 2,
          'actions': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'go.addJsonTags',
              'title': 'Add JSON struct tags to exported fields',
              'kind': 'refactor.goAddJsonTags',
              'commandId': 'code.contextActions',
              'params': <String, dynamic>{'docId': _defaultDocId, 'applyActionId': 'go.addJsonTags'},
            },
            <String, dynamic>{
              'id': 'rename:Session',
              'title': "Rename 'Session'… (Shift+F6)",
              'kind': 'refactor.rename',
              'commandId': 'refactor.rename',
              'params': <String, dynamic>{'docId': _defaultDocId, 'newName': 'EngineSession'},
            },
          ],
        };
      case 'refactor.rename':
      case 'refactor.extractFunction':
      case 'refactor.extractFlutterWidget':
      case 'refactor.goImplementInterface':
        _revision++;
        return <String, dynamic>{
          'kind': id,
          'description': 'Applied $id',
          'applied': true,
          'fileCount': 1,
        };
      case 'code.complete':
        final int caret = _selections.isNotEmpty ? _selections.first.$2 : 0;
        final (int ln, int col) = _offsetToLineCol(caret);
        final int reqLine = (params['line'] as num?)?.toInt() ?? ln;
        final int reqCol = (params['col'] as num?)?.toInt() ?? col;
        final List<String> bufLines = _buffer.split('\n');
        final String lineText = reqLine < bufLines.length ? bufLines[reqLine] : '';
        final int safeCol = reqCol.clamp(0, lineText.length);
        int startCol = safeCol;
        while (startCol > 0 && _isWordChar(lineText.codeUnitAt(startCol - 1))) {
          startCol--;
        }
        final String prefix = lineText.substring(startCol, safeCol);
        String qualifier = '';
        if (startCol > 0 && lineText[startCol - 1] == '.') {
          int qStart = startCol - 1;
          while (qStart > 0 && _isWordChar(lineText.codeUnitAt(qStart - 1))) {
            qStart--;
          }
          qualifier = lineText.substring(qStart, startCol - 1);
        }
        final int reqOff = _lineColToOffset(reqLine, safeCol);
        final int repStart = math.max(0, reqOff - (safeCol - startCol));
        final List<Map<String, dynamic>> pool = qualifier == 'fmt'
            ? <Map<String, dynamic>>[
                <String, dynamic>{'label': 'Println', 'kind': 'function', 'detail': 'func(a ...any) (int, error)', 'insertText': 'Println'},
                <String, dynamic>{'label': 'Printf', 'kind': 'function', 'detail': 'func(format string, a ...any)', 'insertText': 'Printf'},
                <String, dynamic>{'label': 'Sprintf', 'kind': 'function', 'detail': 'func(format string, a ...any) string', 'insertText': 'Sprintf'},
                <String, dynamic>{'label': 'Errorf', 'kind': 'function', 'detail': 'func(format string, a ...any) error', 'insertText': 'Errorf'},
                <String, dynamic>{'label': 'Print', 'kind': 'function', 'detail': 'func(a ...any) (int, error)', 'insertText': 'Print'},
              ]
            : <Map<String, dynamic>>[
                <String, dynamic>{'label': 'Session', 'kind': 'struct', 'detail': 'session.go', 'insertText': 'Session'},
                <String, dynamic>{'label': 'StubIndex', 'kind': 'struct', 'detail': 'index.go', 'insertText': 'StubIndex'},
                <String, dynamic>{'label': 'CommandRegistry', 'kind': 'struct', 'detail': 'session.go', 'insertText': 'CommandRegistry'},
                <String, dynamic>{'label': 'TestPanicHuntSweepsEveryRegisteredCommand', 'kind': 'test', 'detail': 'session.go', 'insertText': 'TestPanicHuntSweepsEveryRegisteredCommand'},
                <String, dynamic>{'label': 'fmt', 'kind': 'module', 'detail': 'std · fmt', 'insertText': 'fmt'},
                <String, dynamic>{'label': 'context.Context', 'kind': 'interface', 'detail': 'stdlib context', 'insertText': 'context.Context'},
              ];
        final String lp = prefix.toLowerCase();
        final List<Map<String, dynamic>> items = pool
            .where((Map<String, dynamic> it) =>
                lp.isEmpty || (it['label'] as String).toLowerCase().contains(lp))
            .toList(growable: false);
        items.sort((Map<String, dynamic> a, Map<String, dynamic> b) {
          final String la = a['label'] as String;
          final String lb = b['label'] as String;
          final bool aExact = prefix.isNotEmpty && la.startsWith(prefix);
          final bool bExact = prefix.isNotEmpty && lb.startsWith(prefix);
          if (aExact != bExact) return aExact ? -1 : 1;
          final bool aPre = lp.isNotEmpty && la.toLowerCase().startsWith(lp);
          final bool bPre = lp.isNotEmpty && lb.toLowerCase().startsWith(lp);
          if (aPre != bPre) return aPre ? -1 : 1;
          return la.length.compareTo(lb.length);
        });
        return <String, dynamic>{
          'docId': _activePreviewDoc,
          'prefix': prefix,
          'replaceStartOffset': repStart,
          'replaceEndOffset': reqOff,
          'source': 'stub-index',
          'lspAttached': false,
          'items': items,
          'count': items.length,
        };
      case 'code.hover':
        final int caret = _selections.isNotEmpty ? _selections.first.$2 : 0;
        final (int ln, int col) = _offsetToLineCol(caret);
        final int reqLine = (params['line'] as num?)?.toInt() ?? ln;
        final int reqCol = (params['col'] as num?)?.toInt() ?? col;
        final List<String> bufLines = _buffer.split('\n');
        final String lineText = reqLine < bufLines.length ? bufLines[reqLine] : '';
        final int safeCol = reqCol.clamp(0, lineText.length);
        int sCol = safeCol;
        while (sCol > 0 && _isWordChar(lineText.codeUnitAt(sCol - 1))) {
          sCol--;
        }
        int eCol = safeCol;
        while (eCol < lineText.length && _isWordChar(lineText.codeUnitAt(eCol))) {
          eCol++;
        }
        final String sym = lineText.substring(sCol, eCol);
        final List<Map<String, dynamic>> diags = previewProblems
            .where((Map<String, dynamic> p) => ((p['line'] as num?)?.toInt() ?? 0) == reqLine + 1)
            .toList(growable: false);
        return <String, dynamic>{
          'docId': _activePreviewDoc,
          'symbol': sym.isEmpty ? 'Session' : sym,
          'signature': sym == 'CommandRegistry'
              ? 'type CommandRegistry struct'
              : 'type ${sym.isEmpty ? 'Session' : sym} struct',
          'documentation': 'Mach L5 Session symbol ($_activePreviewDoc:${reqLine + 1})',
          'path': _activePreviewDoc,
          'line': reqLine + 1,
          'source': 'stub-index',
          'lspAttached': false,
          'diagnostics': diags,
        };
      case 'workspace.problems':
        final int errs = previewProblems
            .where((Map<String, dynamic> p) => p['severity'] == 'error')
            .length;
        final int warns = previewProblems
            .where((Map<String, dynamic> p) => p['severity'] == 'warning')
            .length;
        return <String, dynamic>{
          'total': previewProblems.length,
          'errors': errs,
          'warnings': warns,
          'problems': List<Map<String, dynamic>>.from(previewProblems),
        };
      case 'polyglot.graph':
        final List<Map<String, dynamic>> edges = <Map<String, dynamic>>[
          <String, dynamic>{
            'kind': 'jsonrpc.method',
            'contract': 'session.ping',
            'goSide': <String, dynamic>{
              'language': 'go',
              'symbol': 'session.ping',
              'path': 'engine/session/session.go',
              'line': 278,
            },
            'dartSide': <String, dynamic>{
              'language': 'dart',
              'symbol': 'session.ping',
              'path': 'apps/mach_desktop/lib/src/shell/mach_shell.dart',
              'line': 102,
            },
          },
          <String, dynamic>{
            'kind': 'jsonrpc.method',
            'contract': 'workspace.open',
            'goSide': <String, dynamic>{
              'language': 'go',
              'symbol': 'workspace.open',
              'path': 'engine/session/session.go',
              'line': 298,
            },
            'dartSide': <String, dynamic>{
              'language': 'dart',
              'symbol': 'workspace.open',
              'path': 'apps/mach_desktop/lib/src/shell/mach_shell.dart',
              'line': 106,
            },
          },
        ];
        return <String, dynamic>{
          'edges': edges,
          'byKind': <String, int>{'jsonrpc.method': edges.length},
          'total': edges.length,
        };
      case 'polyglot.navigate':
        return <String, dynamic>{
          'docId': params['docId'] ?? _defaultDocId,
          'line': params['line'] ?? 0,
          'edges': const <dynamic>[],
          'targets': const <dynamic>[],
          'count': 0,
        };
      case 'run.listConfigurations':
        return _previewRunConfigs
            .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
            .toList(growable: false);
      case 'run.saveConfiguration':
        final String name = ((params['name'] as String?) ?? '').trim();
        final String kind = ((params['kind'] as String?) ?? 'go.binary').trim();
        String id = ((params['id'] as String?) ?? '').trim();
        if (id.isEmpty) {
          id = 'custom:$kind:${name.toLowerCase().replaceAll(RegExp(r'[^a-z0-9]+'), '-')}';
        }
        final Map<String, dynamic> cfg = <String, dynamic>{
          'id': id,
          'name': name,
          'kind': kind,
          'workingDir': (params['workingDir'] as String?) ?? '',
          'target': (params['target'] as String?) ?? '',
          'args': (params['args'] as List<dynamic>? ?? const <dynamic>[])
              .map((dynamic e) => e.toString())
              .toList(growable: false),
          'env': (params['env'] as List<dynamic>? ?? const <dynamic>[])
              .map((dynamic e) => e.toString())
              .toList(growable: false),
          'compoundIds': (params['compoundIds'] as List<dynamic>? ?? const <dynamic>[])
              .map((dynamic e) => e.toString())
              .toList(growable: false),
          'temporary': (params['temporary'] as bool?) ?? false,
        };
        final int idx = _previewRunConfigs.indexWhere((Map<String, dynamic> c) => c['id'] == id);
        if (idx >= 0) {
          _previewRunConfigs[idx] = cfg;
        } else {
          _previewRunConfigs.add(cfg);
        }
        return <String, dynamic>{
          'configuration': cfg,
          'configurations': _previewRunConfigs
              .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
              .toList(growable: false),
          'updated': idx >= 0,
        };
      case 'run.deleteConfiguration':
        final String delId = ((params['id'] as String?) ?? '').trim();
        final String delName = ((params['name'] as String?) ?? '').trim();
        _previewRunConfigs.removeWhere(
          (Map<String, dynamic> c) =>
              (delId.isNotEmpty && c['id'] == delId) ||
              (delId.isEmpty && delName.isNotEmpty && c['name'] == delName),
        );
        return <String, dynamic>{
          'deletedId': delId,
          'configurations': _previewRunConfigs
              .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
              .toList(growable: false),
        };
      case 'run.reorderConfigurations':
        final List<String> ids = (params['ids'] as List<dynamic>? ?? const <dynamic>[])
            .map((dynamic e) => e.toString())
            .toList(growable: false);
        final Map<String, Map<String, dynamic>> byId = <String, Map<String, dynamic>>{
          for (final Map<String, dynamic> c in _previewRunConfigs) (c['id'] as String): c,
        };
        final List<Map<String, dynamic>> next = <Map<String, dynamic>>[];
        final Set<String> used = <String>{};
        for (final String id in ids) {
          final Map<String, dynamic>? found = byId[id];
          if (found != null && used.add(id)) {
            next.add(found);
          }
        }
        for (final Map<String, dynamic> c in _previewRunConfigs) {
          if (used.add(c['id'] as String)) {
            next.add(c);
          }
        }
        _previewRunConfigs
          ..clear()
          ..addAll(next);
        return <String, dynamic>{
          'configurations': _previewRunConfigs
              .map((Map<String, dynamic> c) => Map<String, dynamic>.from(c))
              .toList(growable: false),
        };
      case 'run.startCompound':
        _compoundActive = true;
        _compoundConfigName =
            (params['configName'] as String?) ?? 'Full Stack: Go Engine + Flutter Desktop';
        _compoundLogs = <Map<String, dynamic>>[
          <String, dynamic>{
            'index': 0,
            'processId': 'go-engine',
            'name': 'Go Engine',
            'stream': 'stdout',
            'line': 'machd ready (standalone preview)',
            'stackLinks': const <dynamic>[],
          },
          <String, dynamic>{
            'index': 1,
            'processId': 'flutter-app',
            'name': 'Flutter Desktop',
            'stream': 'stdout',
            'line': 'Flutter desktop shell attached (standalone preview)',
            'stackLinks': const <dynamic>[],
          },
        ];
        return <String, dynamic>{
          'runId': 'preview-run-1',
          'configName': _compoundConfigName,
          'active': _compoundActive,
          'processes': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'go-engine',
              'name': 'Go Engine',
              'kind': 'go.binary',
              'running': true,
            },
            <String, dynamic>{
              'id': 'flutter-app',
              'name': 'Flutter Desktop',
              'kind': 'flutter.app',
              'running': true,
            },
          ],
          'logCount': _compoundLogs.length,
        };
      case 'run.logs':
        final int since = (params['since'] as num?)?.toInt() ?? 0;
        final List<Map<String, dynamic>> filtered = _compoundLogs
            .where((Map<String, dynamic> e) => ((e['index'] as num?)?.toInt() ?? 0) >= since)
            .toList(growable: false);
        return <String, dynamic>{
          'status': <String, dynamic>{
            'runId': 'preview-run-1',
            'configName': _compoundConfigName,
            'active': _compoundActive,
            'processes': const <dynamic>[],
            'logCount': _compoundLogs.length,
          },
          'logs': filtered,
          'count': filtered.length,
        };
      case 'run.stopCompound':
        _compoundActive = false;
        return <String, dynamic>{
          'runId': 'preview-run-1',
          'configName': _compoundConfigName,
          'active': false,
          'processes': const <dynamic>[],
          'logCount': _compoundLogs.length,
        };
      case 'vcs.status':
        final List<Map<String, dynamic>> files = <Map<String, dynamic>>[
          if (!_previewHunkRolledBack)
            <String, dynamic>{
              'path': 'engine/session/session.go',
              'status': 'modified',
              'staged': _previewFileStaged,
            },
          if (!_previewConflictResolved)
            <String, dynamic>{
              'path': 'config.go',
              'status': 'conflict',
              'staged': false,
            },
        ];
        return <String, dynamic>{
          'gitAvailable': true,
          'isRepo': true,
          'branch': _previewBranch,
          'files': files,
          'conflicts': _previewConflictResolved ? 0 : 1,
        };
      case 'vcs.diff':
        final String diffPath = (params['path'] as String?) ?? 'engine/session/session.go';
        final bool wantStaged = (params['staged'] as bool?) ?? false;
        final bool showSampleHunk = !_previewHunkRolledBack &&
            diffPath.endsWith('session.go') &&
            (wantStaged == _previewFileStaged);
        return <String, dynamic>{
          'path': diffPath,
          'staged': wantStaged,
          'hunks': showSampleHunk
              ? <Map<String, dynamic>>[
                  <String, dynamic>{
                    'oldStartLine': 42,
                    'oldLines': 2,
                    'newStartLine': 42,
                    'newLines': 3,
                    'patchText':
                        '@@ -42,2 +42,3 @@\n-const maxWorkers = 4\n+const maxWorkers = 8\n+const enableFastDiff = true\n',
                  },
                ]
              : const <dynamic>[],
          'gutter': showSampleHunk
              ? <Map<String, dynamic>>[
                  <String, dynamic>{'line': 42, 'kind': 'modified'},
                  <String, dynamic>{'line': 43, 'kind': 'added'},
                ]
              : const <dynamic>[],
        };
      case 'vcs.stage':
        _previewFileStaged = !((params['unstage'] as bool?) ?? false);
        return dispatchCommand('vcs.status', const <String, dynamic>{});
      case 'vcs.rollbackHunk':
        _previewHunkRolledBack = true;
        return <String, dynamic>{
          'rolledBack': true,
          'path': params['path'] ?? '',
          'diff': <String, dynamic>{
            'path': params['path'] ?? '',
            'staged': false,
            'hunks': const <dynamic>[],
            'gutter': const <dynamic>[],
          },
        };
      case 'vcs.commit':
        final String msg = ((params['message'] as String?) ?? 'commit').trim();
        final Map<String, dynamic> entry = <String, dynamic>{
          'hash': '9999aaaa0000',
          'shortHash': '9999aaa',
          'parents': _previewCommits.isNotEmpty
              ? <String>[(_previewCommits.first['hash'] as String?) ?? '']
              : const <String>[],
          'author': 'Mach Preview',
          'date': '2026-12-05',
          'subject': msg,
          'refs': 'HEAD -> $_previewBranch',
          'lane': 0,
        };
        _previewCommits.insert(0, entry);
        _previewFileStaged = false;
        return entry;
      case 'vcs.log':
        return <String, dynamic>{
          'commits': List<Map<String, dynamic>>.from(_previewCommits),
          'count': _previewCommits.length,
        };
      case 'vcs.branches':
        return <String, dynamic>{
          'current': _previewBranch,
          'merging': !_previewConflictResolved,
          'branches': _previewBranches
              .map(
                (Map<String, dynamic> b) => <String, dynamic>{
                  ...b,
                  'current': b['name'] == _previewBranch,
                },
              )
              .toList(growable: false),
        };
      case 'vcs.init':
        final String initBranch = ((params['branch'] as String?) ?? '').trim();
        _previewBranch = initBranch.isEmpty ? 'main' : initBranch;
        if (!_previewBranches.any((Map<String, dynamic> b) => b['name'] == _previewBranch)) {
          _previewBranches.insert(0, <String, dynamic>{
            'name': _previewBranch,
            'current': true,
            'shortHash': '',
            'subject': 'Initial branch $_previewBranch',
            'remote': false,
          });
        }
        return <String, dynamic>{
          'initialized': true,
          'branch': _previewBranch,
          'status': await dispatchCommand('vcs.status', const <String, dynamic>{}),
        };
      case 'vcs.checkout':
        final String nextBranch = ((params['branch'] as String?) ?? '').trim();
        final bool create = (params['create'] as bool?) ?? false;
        if (nextBranch.isNotEmpty) {
          _previewBranch = nextBranch;
          if (create && !_previewBranches.any((Map<String, dynamic> b) => b['name'] == nextBranch)) {
            _previewBranches.insert(0, <String, dynamic>{
              'name': nextBranch,
              'current': true,
              'shortHash': '7581ddc',
              'subject': 'New branch $nextBranch',
              'remote': false,
            });
          }
        }
        return <String, dynamic>{
          'branch': _previewBranch,
          'created': create,
          'status': await dispatchCommand('vcs.status', const <String, dynamic>{}),
        };
      case 'vcs.merge':
        final bool abort = (params['abort'] as bool?) ?? false;
        final String src = ((params['branch'] as String?) ?? '').trim();
        if (abort) {
          _previewConflictResolved = true;
          return <String, dynamic>{
            'result': <String, dynamic>{
              'targetBranch': _previewBranch,
              'merged': false,
              'aborted': true,
              'hasConflicts': false,
              'conflictFiles': const <String>[],
              'summary': 'Aborted in-progress merge',
            },
            'status': await dispatchCommand('vcs.status', const <String, dynamic>{}),
            'conflicts': const <dynamic>[],
          };
        }
        final bool triggersConflict = src.contains('feature');
        if (triggersConflict) {
          _previewConflictResolved = false;
        }
        final dynamic statusMap = await dispatchCommand('vcs.status', const <String, dynamic>{});
        final dynamic conflictsMap = triggersConflict
            ? await dispatchCommand('vcs.threeWayMerge', const <String, dynamic>{})
            : const <String, dynamic>{'conflicts': <dynamic>[]};
        return <String, dynamic>{
          'result': <String, dynamic>{
            'sourceBranch': src,
            'targetBranch': _previewBranch,
            'merged': !triggersConflict,
            'hasConflicts': triggersConflict,
            'conflictFiles': triggersConflict ? const <String>['config.go'] : const <String>[],
            'summary': triggersConflict
                ? 'Merge of $src into $_previewBranch has 1 conflicted file(s) ready for 3-way resolution'
                : 'Merged $src into $_previewBranch cleanly',
          },
          'status': statusMap,
          'conflicts': conflictsMap is Map<String, dynamic>
              ? (conflictsMap['conflicts'] ?? const <dynamic>[])
              : const <dynamic>[],
        };
      case 'vcs.remotes':
        final String action = ((params['action'] as String?) ?? 'list').trim().toLowerCase();
        final String name = ((params['name'] as String?) ?? '').trim();
        final String url = ((params['url'] as String?) ?? '').trim();
        if (action == 'add') {
          if (name.isEmpty || url.isEmpty) {
            throw StateError('vcs: remote name and url are required');
          }
          if (_previewRemotes.any((Map<String, dynamic> r) => r['name'] == name)) {
            throw StateError('git remote add failed: remote $name already exists');
          }
          _previewRemotes.add(<String, dynamic>{'name': name, 'fetchUrl': url, 'pushUrl': url});
        } else if (action == 'set-url' || action == 'update') {
          final int idx = _previewRemotes.indexWhere((Map<String, dynamic> r) => r['name'] == name);
          if (idx < 0) {
            throw StateError('git remote set-url failed: no such remote $name');
          }
          _previewRemotes[idx] = <String, dynamic>{'name': name, 'fetchUrl': url, 'pushUrl': url};
        } else if (action == 'remove' || action == 'delete') {
          _previewRemotes.removeWhere((Map<String, dynamic> r) => r['name'] == name);
        }
        return <String, dynamic>{
          'remotes': _previewRemotes
              .map((Map<String, dynamic> r) => Map<String, dynamic>.from(r))
              .toList(growable: false),
        };
      case 'vcs.push':
        if (_previewRemotes.isEmpty) {
          throw StateError('vcs: no Git remote configured (add one with vcs.remotes)');
        }
        final String pushRemote = ((params['remote'] as String?) ?? '').trim().isNotEmpty
            ? (params['remote'] as String).trim()
            : (_previewRemotes.first['name'] as String);
        final String pushBranch = ((params['branch'] as String?) ?? '').trim().isNotEmpty
            ? (params['branch'] as String).trim()
            : _previewBranch;
        final bool setUpstream = (params['setUpstream'] as bool?) ?? false;
        return <String, dynamic>{
          'result': <String, dynamic>{
            'action': 'push',
            'remote': pushRemote,
            'branch': pushBranch,
            'setUpstream': setUpstream,
            'summary': 'Pushed $pushBranch → $pushRemote/$pushBranch',
            'output': 'To $pushRemote\n   7581ddc..HEAD  $pushBranch -> $pushBranch',
          },
          'status': await dispatchCommand('vcs.status', const <String, dynamic>{}),
        };
      case 'vcs.pull':
        if (_previewRemotes.isEmpty) {
          throw StateError('vcs: no Git remote configured (add one with vcs.remotes)');
        }
        final String pullRemote = ((params['remote'] as String?) ?? '').trim().isNotEmpty
            ? (params['remote'] as String).trim()
            : (_previewRemotes.first['name'] as String);
        return <String, dynamic>{
          'result': <String, dynamic>{
            'action': 'pull',
            'remote': pullRemote,
            'branch': _previewBranch,
            'summary': 'Already up to date ($pullRemote)',
            'output': 'Already up to date.',
          },
          'status': await dispatchCommand('vcs.status', const <String, dynamic>{}),
        };
      case 'vcs.fetch':
        if (_previewRemotes.isEmpty) {
          throw StateError('vcs: no Git remote configured (add one with vcs.remotes)');
        }
        final String fetchRemote = ((params['remote'] as String?) ?? '').trim();
        return <String, dynamic>{
          'result': <String, dynamic>{
            'action': 'fetch',
            'remote': fetchRemote,
            'summary': 'Fetched from ${fetchRemote.isEmpty ? 'all remotes' : fetchRemote}',
            'output': '',
          },
          'status': await dispatchCommand('vcs.status', const <String, dynamic>{}),
        };
      case 'vcs.clone':
        return <String, dynamic>{
          'url': (params['url'] as String?) ?? '',
          'targetDir': (params['targetDir'] as String?) ?? '',
          'branch': 'main',
        };
      case 'vcs.threeWayMerge':
        final bool apply = (params['apply'] as bool?) ?? false;
        final Map<String, dynamic> region0 = <String, dynamic>{
          'oursText': 'const Port = 7070',
          'baseText': 'const Port = 8080',
          'theirsText': 'const Port = 9090',
          'resolved': false,
        };
        final Map<String, dynamic> doc = <String, dynamic>{
          'path': params['path'] ?? 'config.go',
          'hasConflicts': !_previewConflictResolved,
          'conflictCount': _previewConflictResolved ? 0 : 1,
          'oursLabel': 'HEAD',
          'theirsLabel': 'feature',
          'regions': _previewConflictResolved
              ? const <dynamic>[]
              : <Map<String, dynamic>>[region0],
          'segments': _previewConflictResolved
              ? const <dynamic>[]
              : <Map<String, dynamic>>[
                  <String, dynamic>{
                    'isConflict': false,
                    'text': 'package cfg\n',
                  },
                  <String, dynamic>{
                    'isConflict': true,
                    'conflictIndex': 0,
                    'region': region0,
                  },
                  <String, dynamic>{
                    'isConflict': false,
                    'text': '\nconst ServiceName = "mach"\n',
                  },
                ],
        };
        if ((params['path'] as String?) == null && (params['docId'] as String?) == null) {
          return <String, dynamic>{
            'conflicts': _previewConflictResolved ? const <dynamic>[] : <Map<String, dynamic>>[doc],
            'count': _previewConflictResolved ? 0 : 1,
          };
        }
        if (apply) {
          _previewConflictResolved = true;
          final Map<String, dynamic> resMap =
              params['resolutions'] is Map<String, dynamic>
                  ? (params['resolutions'] as Map<String, dynamic>)
                  : const <String, dynamic>{};
          final Map<String, dynamic>? r0 = resMap['0'] as Map<String, dynamic>?;
          String resolvedLine = 'const Port = 9090';
          if (r0 != null) {
            final String ch = (r0['choice'] as String?) ?? 'ours';
            if (ch == 'ours') {
              resolvedLine = 'const Port = 7070';
            } else if (ch == 'base') {
              resolvedLine = 'const Port = 8080';
            } else if (ch == 'both_ours_first') {
              resolvedLine = 'const Port = 7070\nconst Port = 9090';
            } else if (ch == 'both_theirs_first') {
              resolvedLine = 'const Port = 9090\nconst Port = 7070';
            } else if (ch == 'custom') {
              resolvedLine = (r0['customText'] as String?) ?? '';
            }
          }
          return <String, dynamic>{
            'document': doc,
            'mergedText': 'package cfg\n\n$resolvedLine\n\nconst ServiceName = "mach"\n',
            'resolvedCount': 1,
            'unresolvedCount': 0,
            'allResolved': true,
            'applied': true,
            'staged': (params['stageAfter'] as bool?) ?? false,
          };
        }
        return <String, dynamic>{'document': doc, 'applied': false};
      case 'terminal.open':
        _previewTermSeq++;
        final String sid = 'term-$_previewTermSeq';
        _previewTermSessionId = sid;
        final List<Map<String, dynamic>> initialLines = <Map<String, dynamic>>[
          <String, dynamic>{
            'index': 0,
            'stream': 'stdout',
            'text': 'Mach integrated terminal #$sid ready (standalone preview)',
            'stackLinks': const <dynamic>[],
          },
          if (_previewTermSeq == 1)
            <String, dynamic>{
              'index': 1,
              'stream': 'stderr',
              'text': 'panic: sample trace at engine/session/session.go:278:1',
              'stackLinks': <Map<String, dynamic>>[
                <String, dynamic>{
                  'startCol': 23,
                  'endCol': 54,
                  'path': 'engine/session/session.go',
                  'line': 278,
                  'col': 1,
                },
              ],
            },
        ];
        _previewTermSessions[sid] = initialLines;
        return <String, dynamic>{
          'sessionId': sid,
          'shell': 'sh',
          'cols': params['cols'] ?? 120,
          'rows': params['rows'] ?? 30,
          'running': true,
          'lineCount': initialLines.length,
        };
      case 'terminal.write':
        final String sid = (params['sessionId'] as String?) ?? _previewTermSessionId;
        final String input = ((params['input'] as String?) ?? '').trimRight();
        final List<Map<String, dynamic>> lines =
            _previewTermSessions.putIfAbsent(sid, () => <Map<String, dynamic>>[]);
        lines.add(<String, dynamic>{
          'index': lines.length,
          'stream': 'stdout',
          'text': '\$ $input',
          'stackLinks': const <dynamic>[],
        });
        return <String, dynamic>{
          'sessionId': sid,
          'writtenBytes': input.length,
        };
      case 'terminal.read':
        final String sid = (params['sessionId'] as String?) ?? _previewTermSessionId;
        final int since = (params['since'] as num?)?.toInt() ?? 0;
        final List<Map<String, dynamic>> lines =
            _previewTermSessions[sid] ?? const <Map<String, dynamic>>[];
        final List<Map<String, dynamic>> outLines = lines
            .where((Map<String, dynamic> e) => ((e['index'] as num?)?.toInt() ?? 0) >= since)
            .toList(growable: false);
        return <String, dynamic>{
          'info': <String, dynamic>{
            'sessionId': sid,
            'shell': 'sh',
            'running': true,
            'lineCount': lines.length,
          },
          'lines': outLines,
        };
      case 'terminal.resize':
        return <String, dynamic>{
          'sessionId': params['sessionId'] ?? _previewTermSessionId,
          'cols': params['cols'] ?? 120,
          'rows': params['rows'] ?? 30,
          'running': true,
        };
      case 'terminal.close':
        final String sid = (params['sessionId'] as String?) ?? _previewTermSessionId;
        _previewTermSessions.remove(sid);
        return <String, dynamic>{'sessionId': sid, 'closed': true};
      case 'terminal.resolveLink':
        return <String, dynamic>{
          'resolvedPath': params['path'] ?? '',
          'line': params['line'] ?? 1,
          'col': params['col'] ?? 1,
          'exists': true,
          'opened': true,
        };
      case 'profile.goBenchmark':
        final String bench = (params['benchmark'] as String?) ?? 'BenchmarkSessionDispatch';
        _previewProfileHints[9] = 'CPU 64.2% · alloc 512 KB';
        _previewProfileHints[10] = 'CPU 21.5%';
        return <String, dynamic>{
          'mode': params['mode'] ?? 'both',
          'package': params['package'] ?? '.',
          'benchmark': bench,
          'command': 'go test -run=^\$ -bench=$bench -benchmem -cpuprofile -memprofile',
          'cpuFlame': <String, dynamic>{
            'name': 'CPU ($bench)',
            'totalPct': 100.0,
            'children': <Map<String, dynamic>>[
              <String, dynamic>{
                'name': 'mach.dev/engine/session.(*Session).Dispatch',
                'file': _defaultDocId,
                'line': 9,
                'selfPct': 42.0,
                'totalPct': 64.2,
                'totalValue': '128ms',
              },
              <String, dynamic>{
                'name': 'mach.dev/engine/syntax.(*IncrementalTree).ApplyEdit',
                'file': 'engine/syntax/parser.go',
                'line': 44,
                'selfPct': 19.5,
                'totalPct': 28.4,
                'totalValue': '56ms',
              },
            ],
          },
          'memFlame': <String, dynamic>{
            'name': 'Alloc ($bench)',
            'totalPct': 100.0,
            'children': <Map<String, dynamic>>[
              <String, dynamic>{
                'name': 'mach.dev/engine/session.(*Session).Dispatch',
                'file': _defaultDocId,
                'line': 9,
                'selfPct': 58.0,
                'totalPct': 72.0,
                'totalValue': '512kB',
              },
            ],
          },
          'topCpu': <Map<String, dynamic>>[
            <String, dynamic>{
              'name': 'mach.dev/engine/session.(*Session).Dispatch',
              'file': _defaultDocId,
              'line': 9,
              'selfPct': 42.0,
              'totalPct': 64.2,
              'totalValue': '128ms',
            },
          ],
          'topMem': <Map<String, dynamic>>[
            <String, dynamic>{
              'name': 'mach.dev/engine/session.(*Session).Dispatch',
              'file': _defaultDocId,
              'line': 9,
              'selfPct': 58.0,
              'totalPct': 72.0,
              'totalValue': '512kB',
            },
          ],
          'annotations': <Map<String, dynamic>>[
            <String, dynamic>{
              'path': _defaultDocId,
              'line': 9,
              'function': 'TestPanicHuntSweepsEveryRegisteredCommand',
              'cpuCumPct': 64.2,
              'allocValue': '512 KB',
              'label': 'CPU 64.2% · alloc 512 KB',
            },
          ],
          'benchOutput': <String>['$bench-16  12000  9842 ns/op  4096 B/op  12 allocs/op'],
        };
      case 'coverage.run':
        _previewCoverage[9] = 'covered';
        _previewCoverage[10] = 'covered';
        _previewCoverage[11] = 'uncovered';
        return <String, dynamic>{
          'kind': params['kind'] ?? 'go',
          'mode': 'set',
          'package': params['package'] ?? './...',
          'totalStatements': 12,
          'coveredStatements': 10,
          'coveragePct': 83.3,
          'files': <Map<String, dynamic>>[
            <String, dynamic>{
              'path': _defaultDocId,
              'coveredLines': <int>[9, 10],
              'uncoveredLines': <int>[11],
              'coveragePct': 83.3,
            },
          ],
        };
      case 'profile.dartTimeline':
        return <String, dynamic>{
          'attached': false,
          'source': 'preview-trace',
          'budgetMs': 8.33,
          'frameCount': 3,
          'jankFrames': 1,
          'p50Ms': 3.4,
          'p95Ms': 11.2,
          'maxMs': 11.2,
          'frames': <Map<String, dynamic>>[
            <String, dynamic>{'frameNumber': 1, 'name': 'Frame', 'buildMs': 1.4, 'rasterMs': 1.8, 'totalMs': 3.2, 'jank': false},
            <String, dynamic>{'frameNumber': 2, 'name': 'Frame', 'buildMs': 1.6, 'rasterMs': 1.8, 'totalMs': 3.4, 'jank': false},
            <String, dynamic>{'frameNumber': 3, 'name': 'Frame', 'buildMs': 5.8, 'rasterMs': 5.4, 'totalMs': 11.2, 'jank': true},
          ],
        };
      case 'tools.runHttp':
        return <String, dynamic>{
          'requestCount': 1,
          'response': <String, dynamic>{
            'request': <String, dynamic>{'method': 'GET', 'url': 'http://127.0.0.1:8080/health'},
            'statusCode': 200,
            'status': '200 OK',
            'durationMs': 1.8,
            'headers': <String, String>{'Content-Type': 'application/json'},
            'body': '{"status":"ok","engine":"mach"}',
          },
        };
      case 'tools.dbSchema':
        return <String, dynamic>{
          'driver': 'sql-ddl',
          'attached': true,
          'source': params['path'] ?? 'schema.sql',
          'tables': <Map<String, dynamic>>[
            <String, dynamic>{
              'name': 'users',
              'columns': <Map<String, dynamic>>[
                <String, dynamic>{'name': 'id', 'type': 'INTEGER', 'primaryKey': true, 'notNull': true},
                <String, dynamic>{'name': 'email', 'type': 'TEXT', 'primaryKey': false, 'notNull': true},
              ],
              'indexes': <String>['idx_users_email'],
            },
            <String, dynamic>{
              'name': 'sessions',
              'columns': <Map<String, dynamic>>[
                <String, dynamic>{'name': 'token', 'type': 'TEXT', 'primaryKey': true, 'notNull': true},
                <String, dynamic>{'name': 'user_id', 'type': 'INTEGER', 'primaryKey': false, 'notNull': true},
              ],
              'indexes': const <String>[],
            },
          ],
        };
      case 'plugin.list':
        return <String, dynamic>{
          'count': 1,
          'limits': <String, dynamic>{
            'maxModuleBytes': 33554432,
            'maxMemoryMiB': 256,
            'maxFuel': 50000000,
            'maxWallClockSec': 30,
            'allowHostImport': false,
          },
          'plugins': <Map<String, dynamic>>[
            <String, dynamic>{
              'manifest': <String, dynamic>{
                'id': 'dev.mach.ctx-lint',
                'name': 'Missing context.Context Check',
                'version': '0.1.0',
                'kind': 'inspection',
                'author': 'Mach',
              },
              'moduleBytes': 4096,
              'reloadCount': 0,
            },
          ],
        };
      case 'plugin.install':
        return <String, dynamic>{
          'manifest': <String, dynamic>{
            'id': 'dev.mach.custom',
            'name': 'Custom Wasm Plug-in',
            'version': '0.1.0',
            'kind': 'inspection',
          },
          'moduleBytes': 2048,
          'reloadCount': 0,
        };
      case 'plugin.run':
        return <String, dynamic>{
          'pluginId': params['id'] ?? 'dev.mach.ctx-lint',
          'durationMs': 0.42,
          'trapped': false,
          'output': <String, dynamic>{
            'diagnostics': <Map<String, dynamic>>[
              <String, dynamic>{'line': 9, 'message': 'wazero sandbox check OK (0 host imports)'},
            ],
          },
        };
      case 'plugin.reload':
        return <String, dynamic>{
          'manifest': <String, dynamic>{
            'id': params['id'] ?? 'dev.mach.ctx-lint',
            'name': 'Missing context.Context Check',
            'version': '0.1.0',
            'kind': 'inspection',
          },
          'reloadCount': 1,
        };
      case 'plugin.uninstall':
        return <String, dynamic>{'id': params['id'] ?? '', 'uninstalled': true};
      case 'agent.discover':
        final Set<String> configuredKinds = _previewAgentProviders
            .map((Map<String, dynamic> p) => (p['kind'] as String?) ?? '')
            .toSet();
        final List<Map<String, dynamic>> detected = <Map<String, dynamic>>[
          <String, dynamic>{
            'kind': 'claude',
            'name': 'Claude Code',
            'description': 'Anthropic Claude Code CLI with streaming JSON, tools, and session resume',
            'installed': true,
            'binaryPath': '/usr/local/bin/claude',
            'version': '2.1.346 (Claude Code)',
            'source': 'path',
            'protocol': 'claude-stream-json',
            'defaultModel': 'sonnet',
            'suggestedModels': <String>['sonnet', 'opus', 'haiku'],
            'installHint': 'npm install -g @anthropic-ai/claude-code',
            'configured': configuredKinds.contains('claude'),
            'providerId': configuredKinds.contains('claude') ? 'claude' : '',
          },
          <String, dynamic>{
            'kind': 'codex',
            'name': 'Codex',
            'description': 'OpenAI Codex CLI (`codex exec --json`) with reasoning traces and session resume',
            'installed': true,
            'binaryPath': '/usr/local/bin/codex',
            'version': 'codex-cli 0.177.4',
            'source': 'local-bin',
            'protocol': 'codex-jsonl',
            'defaultModel': 'gpt-5.4',
            'suggestedModels': <String>['gpt-5.4', 'gpt-5.3-codex', 'o3'],
            'installHint': 'npm install -g @openai/codex',
            'configured': configuredKinds.contains('codex'),
            'providerId': configuredKinds.contains('codex') ? 'codex' : '',
          },
          <String, dynamic>{
            'kind': 'gemini',
            'name': 'Gemini CLI',
            'description': 'Google Gemini CLI with streaming JSON, tool execution, and session resume',
            'installed': true,
            'binaryPath': '/usr/local/bin/gemini',
            'version': '0.24.0',
            'source': 'path',
            'protocol': 'gemini-stream-json',
            'defaultModel': 'gemini-2.5-pro',
            'suggestedModels': <String>['gemini-2.5-pro', 'gemini-2.5-flash'],
            'installHint': 'npm install -g @google/gemini-cli',
            'configured': configuredKinds.contains('gemini'),
            'providerId': configuredKinds.contains('gemini') ? 'gemini' : '',
          },
          <String, dynamic>{
            'kind': 'antigravity',
            'name': 'Antigravity',
            'description': 'Google Antigravity CLI (agy) with streaming replies, tool calls, and conversation resume',
            'installed': true,
            'binaryPath': '/usr/local/bin/agy',
            'version': '1.5.30',
            'source': 'path',
            'protocol': 'antigravity-stream-json',
            'suggestedModels': <String>[
              'gemini-4-neon-high',
              'gemini-4-carbon-medium',
              'gemini-4-hydrogen-high',
              'claude-sonnet-5-5-medium',
              'claude-opus-5-5-medium',
            ],
            'installHint': 'curl -fsSL https://antigravity.google/cli/install.sh | bash',
            'configured': configuredKinds.contains('antigravity'),
            'providerId': configuredKinds.contains('antigravity') ? 'antigravity' : '',
          },
          <String, dynamic>{
            'kind': 'grok',
            'name': 'Grok',
            'description': 'xAI Grok CLI with streaming JSON and workspace tool execution',
            'installed': false,
            'source': 'missing',
            'protocol': 'claude-stream-json',
            'suggestedModels': <String>['grok-4', 'grok-3'],
            'installHint': 'curl -fsSL https://grok.x.ai/install.sh | sh',
            'configured': configuredKinds.contains('grok'),
            'providerId': configuredKinds.contains('grok') ? 'grok' : '',
          },
        ];
        return <String, dynamic>{
          'detected': detected,
          'installedCount': detected.where((d) => d['installed'] == true).length,
          'providers': _previewAgentProviders.map((Map<String, dynamic> p) => Map<String, dynamic>.from(p)).toList(),
          'providerCount': _previewAgentProviders.length,
        };
      case 'agent.listProviders':
        return <String, dynamic>{
          'providers': _previewAgentProviders.map((Map<String, dynamic> p) => Map<String, dynamic>.from(p)).toList(),
          'count': _previewAgentProviders.length,
        };
      case 'agent.upsertProvider':
        final String kind = ((params['kind'] as String?) ?? 'custom').trim();
        final String id = ((params['id'] as String?) ?? '').trim().isNotEmpty
            ? (params['id'] as String).trim()
            : (kind == 'custom' ? 'agent-${++_previewAgentSeq}' : kind);
        final String name = ((params['name'] as String?) ?? '').trim().isNotEmpty
            ? (params['name'] as String).trim()
            : (kind == 'gemini' ? 'Gemini CLI' : kind.toUpperCase());
        final Map<String, dynamic> entry = <String, dynamic>{
          'id': id,
          'kind': kind,
          'name': name,
          'description': (params['description'] as String?) ?? 'Configured AI coding agent',
          'binaryPath': (params['binaryPath'] as String?) ?? '/usr/local/bin/$kind',
          'resolvedBin': (params['binaryPath'] as String?) ?? '/usr/local/bin/$kind',
          'defaultModel': (params['defaultModel'] as String?) ?? '',
          'models': (params['models'] as List<dynamic>?) ??
              (kind == 'gemini' ? <String>['gemini-2.5-pro', 'gemini-2.5-flash'] : <String>[]),
          'permissionMode': (params['permissionMode'] as String?) ?? 'default',
          'protocol': (params['protocol'] as String?) ?? 'plain',
          'extraArgs': (params['extraArgs'] as List<dynamic>?) ?? <String>[],
          'enabled': (params['enabled'] as bool?) ?? true,
          'builtIn': kind != 'custom',
          'installed': true,
        };
        final int idx = _previewAgentProviders.indexWhere((Map<String, dynamic> p) => p['id'] == id);
        if (idx >= 0) {
          _previewAgentProviders[idx] = entry;
        } else {
          _previewAgentProviders.add(entry);
        }
        return <String, dynamic>{'provider': Map<String, dynamic>.from(entry)};
      case 'agent.removeProvider':
        final String remId = (params['id'] as String?) ?? '';
        _previewAgentProviders.removeWhere((Map<String, dynamic> p) => p['id'] == remId);
        return <String, dynamic>{'id': remId, 'removed': true};
      case 'agent.listThreads':
        final List<Map<String, dynamic>> summaries = _previewAgentThreads.map((Map<String, dynamic> th) {
          final List<dynamic> msgs = th['messages'] as List<dynamic>? ?? const <dynamic>[];
          String preview = '';
          if (msgs.isNotEmpty) {
            preview = ((msgs.last as Map<String, dynamic>)['content'] as String?) ?? '';
            if (preview.length > 80) preview = '${preview.substring(0, 79)}…';
          }
          return <String, dynamic>{
            'id': th['id'],
            'title': th['title'],
            'providerId': th['providerId'],
            'model': th['model'] ?? '',
            'messageCount': msgs.length,
            'lastPreview': preview,
            'running': th['running'] == true,
            'updatedAt': th['updatedAt'] ?? '',
          };
        }).toList();
        return <String, dynamic>{'threads': summaries, 'count': summaries.length};
      case 'agent.createThread':
        final String tid = 'thread-${++_previewAgentSeq}';
        final String pid = ((params['providerId'] as String?) ?? '').isNotEmpty
            ? params['providerId'] as String
            : (_previewAgentProviders.isNotEmpty ? _previewAgentProviders.first['id'] as String : '');
        final Map<String, dynamic> th = <String, dynamic>{
          'id': tid,
          'title': ((params['title'] as String?) ?? '').trim().isNotEmpty
              ? (params['title'] as String).trim()
              : 'New chat',
          'providerId': pid,
          'model': (params['model'] as String?) ?? '',
          'effort': (params['effort'] as String?) ?? '',
          'permissionMode': (params['permissionMode'] as String?) ?? 'default',
          'messages': <Map<String, dynamic>>[],
          'running': false,
          'createdAt': DateTime.now().toUtc().toIso8601String(),
          'updatedAt': DateTime.now().toUtc().toIso8601String(),
        };
        _previewAgentThreads.insert(0, th);
        return <String, dynamic>{'thread': _cloneAgentThread(th)};
      case 'agent.getThread':
        final String getTid = (params['threadId'] as String?) ?? '';
        final Map<String, dynamic> found = _previewAgentThreads.firstWhere(
          (Map<String, dynamic> t) => t['id'] == getTid,
          orElse: () => <String, dynamic>{'id': getTid, 'title': 'New chat', 'providerId': 'claude', 'messages': <dynamic>[]},
        );
        return <String, dynamic>{'thread': _cloneAgentThread(found)};
      case 'agent.updateThread':
        final String updTid = (params['threadId'] as String?) ?? '';
        final int updIdx = _previewAgentThreads.indexWhere((Map<String, dynamic> t) => t['id'] == updTid);
        if (updIdx >= 0) {
          final Map<String, dynamic> t = _previewAgentThreads[updIdx];
          if (params['title'] is String && (params['title'] as String).trim().isNotEmpty) {
            t['title'] = (params['title'] as String).trim();
          }
          if (params['providerId'] is String && (params['providerId'] as String).trim().isNotEmpty) {
            t['providerId'] = (params['providerId'] as String).trim();
          }
          if (params['model'] is String) {
            t['model'] = (params['model'] as String).trim();
          }
          if (params['effort'] is String) {
            t['effort'] = (params['effort'] as String).trim();
          }
          if (params['permissionMode'] is String && (params['permissionMode'] as String).trim().isNotEmpty) {
            t['permissionMode'] = (params['permissionMode'] as String).trim();
          }
          t['updatedAt'] = DateTime.now().toUtc().toIso8601String();
          return <String, dynamic>{'thread': _cloneAgentThread(t)};
        }
        return <String, dynamic>{'thread': <String, dynamic>{'id': updTid, 'messages': <dynamic>[]}};
      case 'agent.deleteThread':
        final String delTid = (params['threadId'] as String?) ?? '';
        _previewAgentThreads.removeWhere((Map<String, dynamic> t) => t['id'] == delTid);
        return <String, dynamic>{'threadId': delTid, 'deleted': true};
      case 'agent.send':
        final String prompt = ((params['prompt'] as String?) ?? '').trim();
        String sendTid = ((params['threadId'] as String?) ?? '').trim();
        Map<String, dynamic>? targetTh;
        if (sendTid.isNotEmpty) {
          final int idx = _previewAgentThreads.indexWhere((Map<String, dynamic> t) => t['id'] == sendTid);
          if (idx >= 0) targetTh = _previewAgentThreads[idx];
        }
        final String reqPid = ((params['providerId'] as String?) ?? '').trim();
        if (targetTh == null) {
          sendTid = 'thread-${++_previewAgentSeq}';
          targetTh = <String, dynamic>{
            'id': sendTid,
            'title': prompt.length > 48 ? '${prompt.substring(0, 47)}…' : prompt,
            'providerId': reqPid.isNotEmpty ? reqPid : (_previewAgentProviders.isNotEmpty ? _previewAgentProviders.first['id'] : 'claude'),
            'model': (params['model'] as String?) ?? '',
            'effort': (params['effort'] as String?) ?? '',
            'permissionMode': (params['permissionMode'] as String?) ?? 'default',
            'messages': <Map<String, dynamic>>[],
            'running': false,
            'createdAt': DateTime.now().toUtc().toIso8601String(),
            'updatedAt': DateTime.now().toUtc().toIso8601String(),
          };
          _previewAgentThreads.insert(0, targetTh);
        }
        if (reqPid.isNotEmpty) targetTh['providerId'] = reqPid;
        if ((params['model'] as String?)?.isNotEmpty == true) targetTh['model'] = params['model'];
        if (params['effort'] is String) targetTh['effort'] = (params['effort'] as String).trim();
        final List<dynamic> msgs = targetTh['messages'] as List<dynamic>;
        if (msgs.isEmpty && (targetTh['title'] == 'New chat' || (targetTh['title'] as String).isEmpty)) {
          targetTh['title'] = prompt.length > 48 ? '${prompt.substring(0, 47)}…' : prompt;
        }
        final Map<String, dynamic> prov = _previewAgentProviders.firstWhere(
          (Map<String, dynamic> p) => p['id'] == targetTh!['providerId'],
          orElse: () => <String, dynamic>{'id': targetTh!['providerId'], 'name': 'Claude Code'},
        );
        final String nowIso = DateTime.now().toUtc().toIso8601String();
        msgs.add(<String, dynamic>{
          'id': 'msg-${++_previewAgentSeq}',
          'role': 'user',
          'content': prompt,
          'attachments': (params['attachments'] as List<dynamic>?) ?? <dynamic>[],
          'status': 'completed',
          'createdAt': nowIso,
        });
        msgs.add(<String, dynamic>{
          'id': 'msg-${++_previewAgentSeq}',
          'role': 'assistant',
          'content': 'Reviewed your workspace request: **$prompt**.\n\n'
              'Key file inspected: `engine/session/session.go`\n\n'
              '```go\nfunc (s *Session) AgentManager() *agents.Manager\n```',
          'thinking': 'Checked workspace files and verified Mach command architecture.',
          'toolCalls': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'tc-1',
              'name': 'Read',
              'inputSummary': 'engine/session/session.go',
              'filePath': 'engine/session/session.go',
              'status': 'completed',
            },
          ],
          'status': 'completed',
          'providerId': prov['id'],
          'providerName': prov['name'],
          'model': targetTh['model'] ?? prov['defaultModel'] ?? 'sonnet',
          if ((targetTh['effort'] as String?)?.isNotEmpty == true) 'effort': targetTh['effort'],
          'durationMs': 420,
          'inputTokens': 240,
          'outputTokens': 88,
          'createdAt': nowIso,
        });
        targetTh['updatedAt'] = nowIso;
        targetTh['running'] = false;
        return <String, dynamic>{
          'thread': _cloneAgentThread(targetTh),
          'running': false,
          'runId': 'run-${++_previewAgentSeq}',
        };
      case 'agent.poll':
        final String pollTid = (params['threadId'] as String?) ?? '';
        final Map<String, dynamic> pollTh = _previewAgentThreads.firstWhere(
          (Map<String, dynamic> t) => t['id'] == pollTid,
          orElse: () => <String, dynamic>{'id': pollTid, 'title': 'New chat', 'providerId': 'claude', 'messages': <dynamic>[], 'running': false},
        );
        return <String, dynamic>{
          'thread': _cloneAgentThread(pollTh),
          'running': pollTh['running'] == true,
        };
      case 'agent.stop':
        final String stopTid = (params['threadId'] as String?) ?? '';
        final int stopIdx = _previewAgentThreads.indexWhere((Map<String, dynamic> t) => t['id'] == stopTid);
        if (stopIdx >= 0) {
          _previewAgentThreads[stopIdx]['running'] = false;
          return <String, dynamic>{
            'threadId': stopTid,
            'stopped': true,
            'thread': _cloneAgentThread(_previewAgentThreads[stopIdx]),
          };
        }
        return <String, dynamic>{'threadId': stopTid, 'stopped': true};
      case 'ai.mcpConfig':
        final String client = (params['client'] as String?) ?? 'claude-desktop';
        final String readRoot = (params['readRoot'] as String?) ?? '/path/to/workspace';
        final String writeRoot = (params['writeRoot'] as String?) ?? readRoot;
        final String rootKey = client == 'vscode' ? 'servers' : 'mcpServers';
        final String targetPath = client == 'cursor'
            ? '.cursor/mcp.json'
            : (client == 'vscode' ? '.vscode/mcp.json' : 'claude_desktop_config.json');
        final String cfgJson = '{\n'
            '  "$rootKey": {\n'
            '    "mach": {\n'
            '      "command": "mach-cli",\n'
            '      "args": ["mcp", "--automation-read-root", "$readRoot", "--automation-write-root", "$writeRoot"]\n'
            '    }\n'
            '  }\n'
            '}';
        return <String, dynamic>{
          'client': client,
          'targetConfigPath': targetPath,
          'readRoot': readRoot,
          'writeRoot': writeRoot,
          'toolCount': 110,
          'configJson': cfgJson,
        };
      case 'editor.vimToggle':
        _previewVimEnabled = (params['enabled'] as bool?) ?? !_previewVimEnabled;
        _previewVimMode = 'normal';
        return <String, dynamic>{
          'enabled': _previewVimEnabled,
          'mode': _previewVimMode,
          'lastStatus': _previewVimEnabled ? '-- NORMAL --' : '',
        };
      case 'editor.vimKey':
        final String key = (params['key'] as String?) ?? '';
        if (_previewVimEnabled) {
          if (key == 'i') _previewVimMode = 'insert';
          if (key == 'Escape') _previewVimMode = 'normal';
          if (key == 'v') _previewVimMode = 'visual';
        }
        return <String, dynamic>{
          'consumed': _previewVimEnabled,
          'state': <String, dynamic>{
            'enabled': _previewVimEnabled,
            'mode': _previewVimMode,
          },
        };
      case 'i18n.getCatalog':
        final String reqLoc = (params['locale'] as String?) ?? '';
        final bool setActive = (params['setActive'] as bool?) ?? false;
        if (reqLoc.isNotEmpty && setActive) {
          _previewLocale = reqLoc;
        }
        final String effective = reqLoc.isNotEmpty ? reqLoc : _previewLocale;
        const Map<String, Map<String, String>> bundles = <String, Map<String, String>>{
          'en': <String, String>{'dock.project': 'PROJECT', 'status.ready': 'Ready'},
          'es': <String, String>{'dock.project': 'PROYECTO — MÓDULOS POLÍGLOTAS', 'status.ready': 'Listo'},
          'de': <String, String>{'dock.project': 'PROJEKT', 'status.ready': 'Bereit'},
          'ja': <String, String>{'dock.project': 'プロジェクト — マルチ言語モジュール', 'status.ready': '準備完了'},
          'zh-Hans': <String, String>{'dock.project': '项目 — 多语言模块', 'status.ready': '就绪'},
        };
        return <String, dynamic>{
          'activeLocale': _previewLocale,
          'supportedLocales': const <String>['de', 'en', 'es', 'ja', 'zh-Hans'],
          'bundle': <String, dynamic>{
            'locale': effective,
            'displayName': effective,
            'strings': bundles[effective] ?? bundles['en'],
          },
        };
      case 'workspace.getDockLayout':
        return _dockLayout.toJson();
      case 'workspace.setDockLayout':
        _dockLayout = DockLayoutDto.fromJson(params);
        return _dockLayout.toJson();
      case 'keymap.get':
        return _buildKeymapProfile().toJson();
      case 'keymap.setPreset':
        final String preset = (params['preset'] as String?) ?? 'intellij';
        if (preset == 'intellij' || preset == 'vscode' || preset == 'macos' || preset == 'eclipse') {
          _keymapPreset = preset;
        }
        return _buildKeymapProfile().toJson();
      case 'keymap.setBinding':
        final String actionId = (params['actionId'] as String?) ?? '';
        final String shortcut = ((params['shortcut'] as String?) ?? '').trim();
        if (actionId.isNotEmpty) {
          if (shortcut.isEmpty) {
            _keymapOverrides.remove(actionId);
          } else {
            _keymapOverrides[actionId] = shortcut;
          }
        }
        return _buildKeymapProfile().toJson();
      case 'jobs.list':
        return <String, dynamic>{
          'jobs': _jobs.map((JobInfoDto j) => j.toJson()).toList(growable: false),
          'count': _jobs.length,
        };
      case 'jobs.startIndex':
        final JobInfoDto job = JobInfoDto(
          id: 'job-${_nextJobSeq++}',
          kind: 'index',
          label: 'Index workspace',
          status: 'running',
          progress: 0.4,
        );
        _jobs.insert(0, job);
        return job.toJson();
      case 'jobs.cancel':
        final String jobId = (params['jobId'] as String?) ?? '';
        for (int i = 0; i < _jobs.length; i++) {
          if (_jobs[i].id == jobId) {
            final JobInfoDto cancelled = JobInfoDto(
              id: _jobs[i].id,
              kind: _jobs[i].kind,
              label: _jobs[i].label,
              status: 'cancelled',
              progress: _jobs[i].progress,
              cancelLatencyMs: 0.8,
            );
            _jobs[i] = cancelled;
            return cancelled.toJson();
          }
        }
        return <String, dynamic>{'error': 'unknown jobId'};
      case 'debug.setBreakpoint':
        final int line = (params['line'] as num?)?.toInt() ?? 1;
        final bool remove = (params['remove'] as bool?) ?? false;
        final String cond = (params['condition'] as String?) ?? '';
        if (remove || (_breakpoints.containsKey(line) && cond.isEmpty)) {
          _breakpoints.remove(line);
        } else {
          _breakpoints[line] = cond;
        }
        return <String, dynamic>{
          'totalCount': _breakpoints.length,
          'breakpoints': _breakpoints.entries
              .map((MapEntry<int, String> e) => <String, dynamic>{
                    'line': e.key,
                    'condition': e.value,
                    'enabled': true,
                  })
              .toList(growable: false),
        };
      case 'debug.listBreakpoints':
        return <String, dynamic>{
          'count': _breakpoints.length,
          'breakpoints': _breakpoints.entries
              .map((MapEntry<int, String> e) => <String, dynamic>{
                    'line': e.key,
                    'condition': e.value,
                    'enabled': true,
                  })
              .toList(growable: false),
        };
      case 'debug.startDelve':
        return <String, dynamic>{
          'adapter': 'dlv-dap',
          'attached': false,
          'status': 'delve_not_installed',
          'installHint': 'go install github.com/go-delve/delve/cmd/dlv@latest',
        };
      case 'debug.startJava':
        return <String, dynamic>{
          'adapter': 'java-dap',
          'attached': false,
          'status': 'java_dap_not_installed',
          'installHint': 'Install java-debug-adapter (Microsoft java-debug) on PATH',
        };
      case 'debug.inspect':
        return <String, dynamic>{
          'status': <String, dynamic>{'adapter': 'dlv-dap', 'attached': false, 'status': 'idle'},
          'attached': false,
          'goroutines': const <dynamic>[],
          'frames': const <dynamic>[],
          'locals': const <dynamic>[],
          'watches': _previewWatches
              .map((String e) => <String, dynamic>{'expr': e, 'value': '<not paused>'})
              .toList(growable: false),
          'activePath': _previewDebugActivePath,
          'activeLine': _previewDebugActiveLine,
          'activeThreadId': 0,
          'activeFrameId': 0,
        };
      case 'debug.eval':
        final String evalExpr = (params['expr'] as String? ?? '').trim();
        return <String, dynamic>{
          'attached': false,
          'expr': evalExpr,
          'error': 'debugger is not attached',
        };
      case 'debug.variables':
        return <String, dynamic>{
          'attached': false,
          'variablesReference': (params['variablesReference'] as num?)?.toInt() ?? 0,
          'variables': const <dynamic>[],
        };
      case 'debug.watches':
        final String wAction = (params['action'] as String? ?? 'list').trim();
        final String wExpr = (params['expr'] as String? ?? '').trim();
        if (wAction == 'add' && wExpr.isNotEmpty && !_previewWatches.contains(wExpr)) {
          _previewWatches.add(wExpr);
        } else if (wAction == 'remove') {
          _previewWatches.remove(wExpr);
        } else if (wAction == 'clear') {
          _previewWatches.clear();
        }
        return <String, dynamic>{
          'attached': false,
          'watches': _previewWatches
              .map((String e) => <String, dynamic>{'expr': e, 'value': '<not paused>'})
              .toList(growable: false),
          'count': _previewWatches.length,
        };
      case 'debug.step':
        _previewDebugActivePath = '';
        _previewDebugActiveLine = 0;
        _previewDebugInlineValues = '';
        return <String, dynamic>{'adapter': 'dlv-dap', 'attached': false, 'status': 'idle'};
      case 'vcs.gutterDiff':
        final String gPath = (params['docId'] as String?) ??
            (params['path'] as String?) ??
            _activePreviewDoc;
        if (_previewHunkRolledBack) {
          return <String, dynamic>{
            'isRepo': true,
            'path': gPath,
            'dirty': false,
            'gutter': const <dynamic>[],
            'hunks': const <dynamic>[],
          };
        }
        return <String, dynamic>{
          'isRepo': true,
          'path': gPath,
          'dirty': false,
          'gutter': <Map<String, dynamic>>[
            <String, dynamic>{'line': 2, 'kind': 'modified', 'hunkIndex': 0},
          ],
          'hunks': <Map<String, dynamic>>[
            <String, dynamic>{
              'oldStartLine': 2,
              'oldLines': 1,
              'newStartLine': 2,
              'newLines': 1,
              'patchText': '-// old header\n+// new header\n',
            },
          ],
        };
      case 'vcs.hunkAtLine':
        final int qLine = (params['line'] as num?)?.toInt() ?? 1;
        final String hPath = (params['docId'] as String?) ??
            (params['path'] as String?) ??
            _activePreviewDoc;
        if (_previewHunkRolledBack || qLine != 2) {
          return <String, dynamic>{'found': false, 'isRepo': true, 'path': hPath, 'line': qLine};
        }
        return <String, dynamic>{
          'found': true,
          'isRepo': true,
          'path': hPath,
          'line': qLine,
          'hunkIndex': 0,
          'kind': 'modified',
          'header': '@@ -2,1 +2,1 @@',
          'oldStartLine': 2,
          'oldLines': 1,
          'newStartLine': 2,
          'newLines': 1,
          'removedLines': <String>['// old header'],
          'addedLines': <String>['// new header'],
          'oldText': '// old header',
          'patchText': '-// old header\n+// new header\n',
          'dirty': false,
          'canStage': true,
          'canRollback': true,
        };
      case 'navigate.record':
        final String rPath = (params['path'] as String?) ??
            (params['docId'] as String?) ??
            _activePreviewDoc;
        final int rLine = (params['line'] as num?)?.toInt() ?? 1;
        final int rCol = (params['col'] as num?)?.toInt() ?? 0;
        final String rLabel = (params['label'] as String?) ?? '';
        if (_previewNavIndex >= 0 && _previewNavIndex < _previewNavHistory.length - 1) {
          _previewNavHistory.removeRange(_previewNavIndex + 1, _previewNavHistory.length);
        }
        _previewNavHistory.add(<String, dynamic>{
          'path': rPath,
          'relPath': rPath,
          'line': rLine,
          'col': rCol,
          'label': rLabel,
        });
        _previewNavIndex = _previewNavHistory.length - 1;
        _previewRecentFiles.removeWhere((Map<String, dynamic> e) => e['path'] == rPath);
        _previewRecentFiles.insert(0, <String, dynamic>{
          'path': rPath,
          'relPath': rPath,
          'name': rPath.split('/').last,
          'language': rPath.endsWith('.dart') ? 'dart' : (rPath.endsWith('.java') ? 'java' : 'go'),
          'line': rLine,
          'col': rCol,
        });
        return <String, dynamic>{
          'index': _previewNavIndex,
          'count': _previewNavHistory.length,
          'canGoBack': _previewNavIndex > 0,
          'canGoForward': false,
        };
      case 'navigate.back':
        if (_previewNavIndex <= 0) {
          return <String, dynamic>{
            'moved': false,
            'canGoBack': false,
            'canGoForward': _previewNavIndex >= 0 && _previewNavIndex < _previewNavHistory.length - 1,
            'index': _previewNavIndex,
            'count': _previewNavHistory.length,
          };
        }
        _previewNavIndex--;
        final Map<String, dynamic> backLoc = _previewNavHistory[_previewNavIndex];
        return <String, dynamic>{
          'moved': true,
          'docId': backLoc['path'],
          'location': backLoc,
          'canGoBack': _previewNavIndex > 0,
          'canGoForward': _previewNavIndex < _previewNavHistory.length - 1,
          'index': _previewNavIndex,
          'count': _previewNavHistory.length,
        };
      case 'navigate.forward':
        if (_previewNavIndex < 0 || _previewNavIndex >= _previewNavHistory.length - 1) {
          return <String, dynamic>{
            'moved': false,
            'canGoBack': _previewNavIndex > 0,
            'canGoForward': false,
            'index': _previewNavIndex,
            'count': _previewNavHistory.length,
          };
        }
        _previewNavIndex++;
        final Map<String, dynamic> fwdLoc = _previewNavHistory[_previewNavIndex];
        return <String, dynamic>{
          'moved': true,
          'docId': fwdLoc['path'],
          'location': fwdLoc,
          'canGoBack': _previewNavIndex > 0,
          'canGoForward': _previewNavIndex < _previewNavHistory.length - 1,
          'index': _previewNavIndex,
          'count': _previewNavHistory.length,
        };
      case 'navigate.history':
        return <String, dynamic>{
          'entries': List<Map<String, dynamic>>.from(_previewNavHistory),
          'index': _previewNavIndex,
          'count': _previewNavHistory.length,
          'canGoBack': _previewNavIndex > 0,
          'canGoForward': _previewNavIndex >= 0 && _previewNavIndex < _previewNavHistory.length - 1,
        };
      case 'navigate.recentFiles':
        final String rq = (params['query'] as String? ?? '').trim().toLowerCase();
        final List<Map<String, dynamic>> rfSrc = _previewRecentFiles.isNotEmpty
            ? _previewRecentFiles
            : _previewOpenDocs
                .map((String k) => <String, dynamic>{
                      'path': k,
                      'relPath': k,
                      'name': k.split('/').last,
                      'language': k.endsWith('.dart') ? 'dart' : (k.endsWith('.java') ? 'java' : 'go'),
                      'line': 1,
                      'col': 0,
                    })
                .toList(growable: false);
        final List<Map<String, dynamic>> rfFiltered = rq.isEmpty
            ? rfSrc
            : rfSrc
                .where((Map<String, dynamic> e) =>
                    (e['name'] as String).toLowerCase().contains(rq) ||
                    (e['relPath'] as String).toLowerCase().contains(rq))
                .toList(growable: false);
        return <String, dynamic>{'files': rfFiltered, 'count': rfFiltered.length};
      case 'navigate.toggleBookmark':
        final String bPath = (params['docId'] as String?) ??
            (params['path'] as String?) ??
            _activePreviewDoc;
        final int bLine = (params['line'] as num?)?.toInt() ?? 1;
        final String bMnem = (params['mnemonic'] as String? ?? '').trim().toUpperCase();
        final String bDesc = (params['description'] as String? ?? '').trim();
        final bool bRemove = (params['remove'] as bool?) ?? false;
        final int bIdx = _previewBookmarks.indexWhere(
            (Map<String, dynamic> b) => b['path'] == bPath && b['line'] == bLine);
        String bAction = 'added';
        if (bRemove || (bIdx >= 0 && bMnem.isEmpty && bDesc.isEmpty)) {
          if (bIdx >= 0) _previewBookmarks.removeAt(bIdx);
          bAction = 'removed';
        } else {
          final Map<String, dynamic> entry = <String, dynamic>{
            'id': '${bPath.split('/').last}:$bLine',
            'path': bPath,
            'relPath': bPath,
            'line': bLine,
            'mnemonic': bMnem,
            'description': bDesc,
          };
          if (bIdx >= 0) {
            _previewBookmarks[bIdx] = entry;
            bAction = 'updated';
          } else {
            _previewBookmarks.add(entry);
          }
        }
        return <String, dynamic>{
          'action': bAction,
          'path': bPath,
          'line': bLine,
          'bookmarks': List<Map<String, dynamic>>.from(_previewBookmarks),
          'count': _previewBookmarks.length,
        };
      case 'navigate.listBookmarks':
        return <String, dynamic>{
          'bookmarks': List<Map<String, dynamic>>.from(_previewBookmarks),
          'count': _previewBookmarks.length,
        };
      case 'navigate.gotoBookmark':
        final String gm = (params['mnemonic'] as String? ?? '').trim().toUpperCase();
        final String gid = (params['id'] as String? ?? '').trim();
        final Map<String, dynamic>? hit = _previewBookmarks.cast<Map<String, dynamic>?>().firstWhere(
              (Map<String, dynamic>? b) =>
                  b != null && ((gm.isNotEmpty && b['mnemonic'] == gm) || (gid.isNotEmpty && b['id'] == gid)),
              orElse: () => null,
            );
        if (hit == null) return <String, dynamic>{'found': false};
        return <String, dynamic>{'found': true, 'docId': hit['path'], 'bookmark': hit};
      case 'navigate.clearBookmarks':
        final int cleared = _previewBookmarks.length;
        _previewBookmarks.clear();
        return <String, dynamic>{'cleared': cleared};
      case 'doc.getText':
        return <String, dynamic>{
          'docId': _activePreviewDoc,
          'path': _activePreviewDoc,
          'revision': _revision,
          'dirty': _dirty,
          'text': _buffer,
          'truncated': false,
        };
      case 'session.checkUpdate':
        final String cur = (params['currentVersion'] as String?) ?? '1.10.0';
        if (previewUpdateInfo != null) {
          return <String, dynamic>{
            'enabled': _previewCheckForUpdates,
            'checked': true,
            'currentVersion': cur,
            ...previewUpdateInfo!,
          };
        }
        return <String, dynamic>{
          'enabled': _previewCheckForUpdates,
          'checked': false,
          'currentVersion': cur,
          'latestVersion': cur,
          'updateAvailable': false,
          'canAutoInstall': false,
          'installStrategy': 'manual',
          'releaseUrl': 'https://github.com/biscuitfresh/mach-ide/releases',
        };
      case 'session.installUpdate':
        if (params['approved'] != true) {
          throw Exception('explicit user approval (approved: true) is required');
        }
        final String ver = (params['version'] as String?) ?? '1.10.0';
        final String assetName = (params['assetName'] as String?) ?? 'mach-ide_${ver}_amd64.deb';
        final String strategy = (params['strategy'] as String?) ?? 'deb-pkexec';
        final int assetSize = (params['assetSize'] as num?)?.toInt() ?? 42000000;
        _previewUpdateStatus = <String, dynamic>{
          'updateId': 'upd-preview-1',
          'stage': 'ready_to_restart',
          'running': false,
          'version': ver,
          'assetName': assetName,
          'strategy': strategy,
          'downloadedBytes': assetSize,
          'totalBytes': assetSize,
          'progressPct': 100.0,
          'sha256': 'a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2',
          'checksumVerified': true,
          'downloadedPath': '/tmp/mach-updates/$ver/$assetName',
          'installCommand': 'sudo apt install "/tmp/mach-updates/$ver/$assetName"',
          'message': 'Mach IDE v$ver installed! Restart Mach IDE to launch the new version.',
          'needsRestart': true,
        };
        return Map<String, dynamic>.from(_previewUpdateStatus);
      case 'session.updateStatus':
        return Map<String, dynamic>.from(_previewUpdateStatus);
      case 'code.signatureHelp':
        return <String, dynamic>{
          'signatures': <Map<String, dynamic>>[
            <String, dynamic>{
              'label': 'func Printf(format string, a ...any) (n int, err error)',
              'documentation': 'Formats according to a format specifier and writes to standard output.',
              'parameters': <Map<String, dynamic>>[
                <String, dynamic>{'label': 'format string'},
                <String, dynamic>{'label': 'a ...any'},
              ],
            },
          ],
          'activeSignature': 0,
          'activeParameter': 0,
          'callee': 'fmt.Printf',
          'source': 'stub-index',
          'lspAttached': false,
        };
      case 'editor.selectNextOccurrence':
        final bool collapse = (params['collapse'] as bool?) ?? false;
        if (collapse && _selections.length > 1) {
          _selections = <(int, int)>[_selections.first];
          return <String, dynamic>{'count': _selections.length, 'added': false};
        }
        final (int, int) lastSel = _selections.isNotEmpty ? _selections.last : (0, 0);
        final int lo = math.min(lastSel.$1, lastSel.$2).clamp(0, _buffer.length);
        final int hi = math.max(lastSel.$1, lastSel.$2).clamp(0, _buffer.length);
        if (lo == hi) {
          int wLo = lo;
          int wHi = hi;
          final RegExp wRe = RegExp(r'[A-Za-z0-9_]');
          while (wLo > 0 && wRe.hasMatch(_buffer[wLo - 1])) {
            wLo--;
          }
          while (wHi < _buffer.length && wRe.hasMatch(_buffer[wHi])) {
            wHi++;
          }
          if (wHi > wLo) {
            _selections = List<(int, int)>.from(_selections);
            _selections[_selections.length - 1] = (wLo, wHi);
            return <String, dynamic>{
              'count': _selections.length,
              'needle': _buffer.substring(wLo, wHi),
              'added': true,
            };
          }
          return <String, dynamic>{'count': _selections.length, 'added': false};
        }
        final String needle = _buffer.substring(lo, hi);
        int nextIdx = _buffer.indexOf(needle, hi);
        if (nextIdx < 0) {
          nextIdx = _buffer.indexOf(needle, 0);
        }
        if (nextIdx >= 0 &&
            !_selections.any(((int, int) s) =>
                math.min(s.$1, s.$2) == nextIdx &&
                math.max(s.$1, s.$2) == nextIdx + needle.length)) {
          _selections = <(int, int)>[..._selections, (nextIdx, nextIdx + needle.length)];
          return <String, dynamic>{
            'count': _selections.length,
            'needle': needle,
            'added': true,
          };
        }
        return <String, dynamic>{'count': _selections.length, 'needle': needle, 'added': false};
      case 'go.toolchains':
        return <String, dynamic>{
          'active': <String, dynamic>{'goBinary': 'go', 'version': 'go1.26.5'},
          'goplsFound': false,
          'delveFound': false,
        };
      case 'java.toolchains':
        return <String, dynamic>{
          'active': <String, dynamic>{
            'javaBinary': '/usr/lib/jvm/java-21/bin/java',
            'version': '21',
            'gradlePath': _previewGradlePath,
            'mavenPath': _previewMavenPath,
          },
          'jdkFound': true,
          'javacFound': true,
          'mavenFound': _previewMavenPath.isNotEmpty,
          'gradleFound': _previewGradlePath.isNotEmpty,
          'jdtlsFound': false,
        };
      case 'java.discoverTargets':
        return <String, dynamic>{
          'targets': <Map<String, dynamic>>[
            <String, dynamic>{
              'name': 'com.example.Main',
              'kind': 'main',
              'path': _activePreviewDoc,
              'line': 3,
            },
          ],
          'count': 1,
        };
      case 'java.gradleTasks':
        return <String, dynamic>{
          'project': <String, dynamic>{
            'rootDir': '/projects/java_app',
            'rootName': 'java_app',
            'javaVersion': '21',
            'wrapperFound': true,
            'plugins': <String>['java', 'application'],
            'subprojects': const <String>[],
            'dependencies': <Map<String, dynamic>>[
              <String, dynamic>{
                'configuration': 'testImplementation',
                'notation': 'org.junit.jupiter:junit-jupiter:5.11.3',
              },
            ],
            'tasks': <Map<String, dynamic>>[
              <String, dynamic>{
                'name': 'run',
                'group': 'application',
                'description': 'Runs this project as a JVM application',
              },
              <String, dynamic>{
                'name': 'build',
                'group': 'build',
                'description': 'Assembles and tests this project',
              },
              <String, dynamic>{
                'name': 'test',
                'group': 'verification',
                'description': 'Runs the unit tests',
              },
              <String, dynamic>{
                'name': 'clean',
                'group': 'build',
                'description': 'Deletes the build directory',
              },
            ],
          },
          'count': 4,
        };
      case 'java.runGradleTask':
        final String task = ((params['task'] as String?) ?? 'build').trim();
        return <String, dynamic>{
          'task': task,
          'result': <String, dynamic>{
            'passed': true,
            'output': '> Task :$task\nBUILD SUCCESSFUL in 1s',
          },
        };
      case 'go.lspStatus':
        return <String, dynamic>{
          'name': 'gopls',
          'state': 'stopped',
          'attached': false,
          'installHint': 'go install golang.org/x/tools/gopls@latest',
        };
      case 'go.runTarget':
        final String targetName = ((params['target'] as String?) ?? 'TestAll').trim();
        final String targetKind = ((params['kind'] as String?) ?? 'go.test').trim();
        final String wd = ((params['workingDir'] as String?) ?? '').trim();
        final String pkg = ((params['package'] as String?) ?? '.').trim();
        final bool isMain = targetKind == 'go.main';
        final String cfgId = 'gutter:$targetKind:${wd.isEmpty ? 'ws' : wd}:$targetName';
        final String cfgName = isMain
            ? 'Go Run (${wd.isEmpty ? targetName : wd.split(Platform.pathSeparator).last})'
            : (targetKind == 'go.benchmark' ? 'Go Bench ($targetName)' : 'Go Test ($targetName)');
        final Map<String, dynamic> autoCfg = <String, dynamic>{
          'id': cfgId,
          'name': cfgName,
          'kind': isMain ? 'go.binary' : 'go.test',
          'workingDir': wd,
          'target': pkg.isEmpty ? '.' : pkg,
          'args': isMain
              ? <String>[]
              : <String>['-v', if (targetName.isNotEmpty) ...<String>['-run', '^$targetName\$']],
          'temporary': true,
        };
        final int existingIdx = _previewRunConfigs.indexWhere((Map<String, dynamic> c) => c['id'] == cfgId);
        if (existingIdx >= 0) {
          _previewRunConfigs[existingIdx] = autoCfg;
        } else {
          _previewRunConfigs.add(autoCfg);
        }
        return <String, dynamic>{
          'passed': true,
          'exitCode': 0,
          'command': isMain ? 'go run .' : 'go test -v -json -run ^$targetName\$',
          'outputLines': <String>[
            '=== RUN   $targetName',
            '--- PASS: $targetName (0.00s)',
          ],
        };
      case 'navigate.goToDeclaration':
      case 'navigate.goToImplementation':
        return <String, dynamic>{
          'source': 'go/ast',
          'goplsAttached': false,
          'locations': <Map<String, dynamic>>[
            <String, dynamic>{'path': _defaultDocId, 'line': 3, 'col': 5},
          ],
        };
      case 'prefs.get':
        return <String, dynamic>{
          'theme': _previewTheme,
          'uiFontSize': _previewUiFontSize,
          'uiZoom': _previewUiZoom,
          'editorFontSize': _previewEditorFontSize,
          'fontLigatures': _previewFontLigatures,
          'tabSize': _previewTabSize,
          'softWrapColumn': _softWrapColumn,
          'formatOnSave': _previewFormatOnSave,
          'autoSave': _previewAutoSave,
          'hotReloadOnSave': _previewHotReloadOnSave,
          'checkForUpdates': _previewCheckForUpdates,
          'historyMaxDepth': _previewHistoryMaxDepth,
          'viewportMaxLines': _previewViewportMaxLines,
          'vimMode': _previewVimEnabled,
          'locale': _previewLocale,
          'goPath': _previewGoPath,
          'flutterPath': _previewFlutterPath,
          'javaHome': _previewJavaHome,
          'gradlePath': _previewGradlePath,
          'mavenPath': _previewMavenPath,
        };
      case 'toolchains.inspect':
        return _previewToolchainsPayload();
      case 'toolchains.install':
        final String tool = ((params['tool'] as String?) ?? '').trim().toLowerCase();
        if (tool != 'gradle' &&
            tool != 'maven' &&
            tool != 'java' &&
            tool != 'jdtls' &&
            tool != 'gopls' &&
            tool != 'dlv') {
          throw Exception('tool must be one of gradle, maven, java, jdtls, gopls, dlv');
        }
        final String ver = switch (tool) {
          'gradle' => '8.12.1',
          'maven' => '3.9.9',
          'java' => '21',
          'jdtls' => '1.43.0',
          _ => 'latest',
        };
        final String home = switch (tool) {
          'gradle' => '/managed/mach/tools/gradle-$ver',
          'maven' => '/managed/mach/tools/apache-maven-$ver',
          'java' => '/managed/mach/tools/jdk-$ver',
          'jdtls' => '/managed/mach/tools/jdtls-$ver',
          _ => '/managed/mach/tools/bin',
        };
        final String bin = switch (tool) {
          'gradle' => '$home/bin/gradle',
          'maven' => '$home/bin/mvn',
          'java' => '$home/bin/java',
          'jdtls' => '$home/bin/jdtls',
          'gopls' => '$home/gopls',
          _ => '$home/dlv',
        };
        if (tool == 'gradle') _previewGradlePath = home;
        if (tool == 'maven') _previewMavenPath = home;
        if (tool == 'java') _previewJavaHome = home;
        if (tool == 'jdtls') _previewJdtlsPath = bin;
        if (tool == 'gopls') _previewGoplsPath = bin;
        if (tool == 'dlv') _previewDlvPath = bin;
        final Map<String, dynamic> inspected = _previewToolchainsPayload();
        return <String, dynamic>{
          'installed': <String, dynamic>{
            'tool': tool,
            'version': ver,
            'homeDir': home,
            'binaryPath': bin,
          },
          'managedDir': inspected['managedDir'],
          'toolchains': inspected['toolchains'],
          'preferences': <String, dynamic>{
            'theme': _previewTheme,
            'uiFontSize': _previewUiFontSize,
            'uiZoom': _previewUiZoom,
            'editorFontSize': _previewEditorFontSize,
            'tabSize': _previewTabSize,
            'softWrapColumn': _softWrapColumn,
            'formatOnSave': _previewFormatOnSave,
            'autoSave': _previewAutoSave,
            'hotReloadOnSave': _previewHotReloadOnSave,
            'historyMaxDepth': _previewHistoryMaxDepth,
            'viewportMaxLines': _previewViewportMaxLines,
            'vimMode': _previewVimEnabled,
            'locale': _previewLocale,
            'goPath': _previewGoPath,
            'flutterPath': _previewFlutterPath,
            'javaHome': _previewJavaHome,
            'gradlePath': _previewGradlePath,
            'mavenPath': _previewMavenPath,
          },
        };
      case 'workspace.getState':
        return Map<String, dynamic>.from(_previewWorkspaceState);
      case 'workspace.saveState':
        _previewWorkspaceState = <String, dynamic>{
          'openFiles': (params['openFiles'] as List<dynamic>? ?? const <dynamic>[])
              .whereType<Map<String, dynamic>>()
              .map((Map<String, dynamic> e) => Map<String, dynamic>.from(e))
              .toList(growable: false),
          'activePath': (params['activePath'] as String?) ?? '',
        };
        return Map<String, dynamic>.from(_previewWorkspaceState);
      case 'navigate.replaceInFiles':
        final String rQuery = (params['query'] as String?) ?? '';
        final String rReplacement = (params['replacement'] as String?) ?? '';
        final bool rCase = (params['caseSensitive'] as bool?) ?? false;
        final bool rWord = (params['wholeWord'] as bool?) ?? false;
        final bool rRegex = (params['regex'] as bool?) ?? false;
        final bool rPreview = (params['previewOnly'] as bool?) ?? false;
        final Set<String> allow =
            (params['paths'] as List<dynamic>? ?? const <dynamic>[]).whereType<String>().toSet();
        _previewFiles[_activePreviewDoc] = _buffer;
        final String pat = rWord
            ? '\\b(?:${rRegex ? rQuery : RegExp.escape(rQuery)})\\b'
            : (rRegex ? rQuery : RegExp.escape(rQuery));
        final RegExp re = RegExp(pat, caseSensitive: rCase);
        final List<Map<String, dynamic>> filesOut = <Map<String, dynamic>>[];
        int totalReps = 0;
        for (final MapEntry<String, String> entry in _previewFiles.entries.toList()) {
          if (allow.isNotEmpty && !allow.contains(entry.key)) continue;
          final List<String> lines = entry.value.split('\n');
          final List<Map<String, dynamic>> fMatches = <Map<String, dynamic>>[];
          final List<String> nextLines = <String>[];
          bool changed = false;
          for (int i = 0; i < lines.length; i++) {
            final String line = lines[i];
            final List<RegExpMatch> hits = re.allMatches(line).toList();
            if (hits.isEmpty) {
              nextLines.add(line);
              continue;
            }
            final String after = rRegex
                ? line.replaceAllMapped(re, (Match m) {
                    String out = rReplacement;
                    for (int g = 1; g <= m.groupCount; g++) {
                      out = out.replaceAll('\$$g', m.group(g) ?? '');
                    }
                    return out;
                  })
                : line.replaceAll(re, rReplacement);
            if (after != line) changed = true;
            nextLines.add(after);
            totalReps += hits.length;
            fMatches.add(<String, dynamic>{
              'line': i + 1,
              'column': hits.first.start + 1,
              'matchText': hits.first.group(0) ?? '',
              'beforeLine': line,
              'afterLine': after,
            });
          }
          if (fMatches.isNotEmpty) {
            filesOut.add(<String, dynamic>{
              'path': entry.key,
              'relPath': entry.key,
              'matchCount': fMatches.length,
              'matches': fMatches,
            });
            if (!rPreview && changed) {
              final String nextText = nextLines.join('\n');
              _previewFiles[entry.key] = nextText;
              if (entry.key == _activePreviewDoc) {
                _undoStack.add((_buffer, List<(int, int)>.from(_selections)));
                _buffer = nextText;
                _revision++;
              }
            }
          }
        }
        return <String, dynamic>{
          'query': rQuery,
          'replacement': rReplacement,
          'previewOnly': rPreview,
          'applied': !rPreview && totalReps > 0,
          'fileCount': filesOut.length,
          'replacementCount': totalReps,
          'files': filesOut,
        };
      case 'navigate.findUsages':
        _previewFiles[_activePreviewDoc] = _buffer;
        String sym = ((params['symbol'] as String?) ?? '').trim();
        if (sym.isEmpty) {
          sym = 'Session';
        }
        final RegExp symRe = RegExp('\\b${RegExp.escape(sym)}\\b');
        final List<Map<String, dynamic>> usages = <Map<String, dynamic>>[];
        final List<Map<String, dynamic>> groups = <Map<String, dynamic>>[];
        for (final MapEntry<String, String> entry in _previewFiles.entries) {
          final List<String> lines = entry.value.split('\n');
          final List<Map<String, dynamic>> fileUsages = <Map<String, dynamic>>[];
          for (int i = 0; i < lines.length; i++) {
            final RegExpMatch? m = symRe.firstMatch(lines[i]);
            if (m != null) {
              final bool isDef = lines[i].contains('type $sym') || lines[i].contains('func $sym');
              final Map<String, dynamic> u = <String, dynamic>{
                'path': entry.key,
                'relPath': entry.key,
                'line': i + 1,
                'column': m.start + 1,
                'preview': lines[i].trim(),
                'kind': isDef ? 'definition' : 'usage',
                'source': 'stub-index',
              };
              usages.add(u);
              fileUsages.add(u);
            }
          }
          if (fileUsages.isNotEmpty) {
            groups.add(<String, dynamic>{
              'path': entry.key,
              'relPath': entry.key,
              'count': fileUsages.length,
              'usages': fileUsages,
            });
          }
        }
        return <String, dynamic>{
          'symbol': sym,
          'source': 'stub-index',
          'count': usages.length,
          'fileCount': groups.length,
          'usages': usages,
          'fileGroups': groups,
        };
      case 'vcs.stashList':
        return <String, dynamic>{
          'stashes': List<Map<String, dynamic>>.from(_previewStashes),
          'count': _previewStashes.length,
        };
      case 'vcs.stashSave':
        final String msg = ((params['message'] as String?) ?? '').trim();
        _previewStashes.insert(0, <String, dynamic>{
          'ref': 'stash@{0}',
          'index': 0,
          'branch': _previewBranch,
          'message': msg.isNotEmpty ? 'On $_previewBranch: $msg' : 'WIP on $_previewBranch',
          'date': '2026-12-09',
        });
        for (int i = 0; i < _previewStashes.length; i++) {
          _previewStashes[i]['index'] = i;
          _previewStashes[i]['ref'] = 'stash@{$i}';
        }
        return <String, dynamic>{
          'saved': true,
          'output': 'Saved working directory and index state',
          'stashes': List<Map<String, dynamic>>.from(_previewStashes),
          'count': _previewStashes.length,
        };
      case 'vcs.stashPop':
        if (_previewStashes.isNotEmpty) {
          _previewStashes.removeAt(0);
        }
        return <String, dynamic>{
          'popped': true,
          'output': 'Dropped refs/stash@{0}',
          'stashes': List<Map<String, dynamic>>.from(_previewStashes),
          'count': _previewStashes.length,
        };
      case 'vcs.stashDrop':
        if (_previewStashes.isNotEmpty) {
          _previewStashes.removeAt(0);
        }
        return <String, dynamic>{
          'dropped': true,
          'output': 'Dropped stash@{0}',
          'stashes': List<Map<String, dynamic>>.from(_previewStashes),
          'count': _previewStashes.length,
        };
      case 'vcs.blame':
        final String blamePath = (params['path'] as String?) ?? _activePreviewDoc;
        final List<String> bLines = (_previewFiles[blamePath] ?? _buffer).split('\n');
        final List<Map<String, dynamic>> blameEntries = <Map<String, dynamic>>[
          for (int i = 0; i < bLines.length; i++)
            <String, dynamic>{
              'line': i + 1,
              'hash': '9b861e8000000000000000000000000000000000',
              'shortHash': '9b861e8',
              'author': 'Mach Maintainer',
              'date': '2026-12-09',
              'summary': 'Tier 1 daily-driver upgrades',
              'committed': true,
            },
        ];
        return <String, dynamic>{
          'path': blamePath,
          'lines': blameEntries,
          'count': blameEntries.length,
        };
      case 'vcs.sideBySideDiff':
        final String sbsPath = (params['path'] as String?) ?? 'engine/session/session.go';
        final bool sbsStaged = (params['staged'] as bool?) ?? false;
        return <String, dynamic>{
          'path': sbsPath,
          'staged': sbsStaged,
          'leftLabel': sbsStaged ? 'HEAD' : 'HEAD / Index',
          'rightLabel': sbsStaged ? 'Staged (Index)' : 'Working Tree',
          'rows': <Map<String, dynamic>>[
            <String, dynamic>{
              'leftLine': 1,
              'rightLine': 1,
              'leftText': 'package session',
              'rightText': 'package session',
              'kind': 'equal',
            },
            <String, dynamic>{
              'leftLine': 2,
              'rightLine': 2,
              'leftText': 'const timeout = 15',
              'rightText': 'const timeout = 30',
              'kind': 'modified',
            },
            <String, dynamic>{
              'leftLine': 0,
              'rightLine': 3,
              'leftText': '',
              'rightText': '// added side-by-side preview line',
              'kind': 'added',
            },
          ],
          'hunks': <Map<String, dynamic>>[
            <String, dynamic>{
              'oldStartLine': 1,
              'oldLines': 2,
              'newStartLine': 1,
              'newLines': 3,
              'patchText': '@@ -1,2 +1,3 @@\n package session\n-const timeout = 15\n+const timeout = 30\n+// added side-by-side preview line\n',
            },
          ],
        };
      case 'navigate.findInFiles':
        final String query = ((params['query'] as String?) ?? '').trim();
        final bool caseSensitive = (params['caseSensitive'] as bool?) ?? false;
        final int limit = ((params['limit'] as num?)?.toInt() ?? 100).clamp(1, 500);
        final List<Map<String, dynamic>> matches = <Map<String, dynamic>>[];
        if (query.isNotEmpty) {
          _previewFiles[_activePreviewDoc] = _buffer;
          final String needle = caseSensitive ? query : query.toLowerCase();
          for (final MapEntry<String, String> entry in _previewFiles.entries) {
            final List<String> lines = entry.value.split('\n');
            for (int i = 0; i < lines.length && matches.length < limit; i++) {
              final String hay = caseSensitive ? lines[i] : lines[i].toLowerCase();
              final int colIdx = hay.indexOf(needle);
              if (colIdx >= 0) {
                matches.add(<String, dynamic>{
                  'path': entry.key,
                  'line': i + 1,
                  'col': colIdx + 1,
                  'lineText': lines[i],
                });
              }
            }
          }
        }
        return <String, dynamic>{
          'query': query,
          'matches': matches,
          'count': matches.length,
        };
      case 'prefs.setZoom':
        final double z = ((params['zoom'] as num?)?.toDouble() ?? 1.35).clamp(0.8, 2.2);
        _previewUiZoom = (z * 100).round() / 100.0;
        return <String, dynamic>{
          'uiZoom': _previewUiZoom,
          'appearance': <String, dynamic>{'uiZoom': _previewUiZoom},
        };
      case 'doc.open':
        final String path = (params['path'] as String?) ?? _defaultDocId;
        _previewFiles[_activePreviewDoc] = _buffer;
        _activePreviewDoc = path;
        if (!_previewOpenDocs.contains(path)) {
          _previewOpenDocs.add(path);
        }
        _buffer = _previewFiles[path] ?? _defaultSource;
        _selections = <(int, int)>[(0, 0)];
        return <String, dynamic>{
          'docId': path,
          'language': path.endsWith('.dart') ? 'dart' : (path.endsWith('.go') ? 'go' : 'text'),
          'lines': _buffer.split('\n').length,
        };
      case 'doc.list':
        return <String, dynamic>{
          'count': _previewOpenDocs.length,
          'docs': _previewOpenDocs
              .map((String p) => <String, dynamic>{
                    'docId': p,
                    'path': p,
                    'name': p.split('/').last,
                    'language': p.endsWith('.dart') ? 'dart' : (p.endsWith('.go') ? 'go' : 'text'),
                    'dirty': p == _activePreviewDoc && _dirty,
                    'revision': _revision,
                    'lines': (_previewFiles[p] ?? _buffer).split('\n').length,
                  })
              .toList(growable: false),
        };
      case 'doc.close':
        final String docId = (params['docId'] as String?) ?? '';
        _previewOpenDocs.remove(docId);
        if (_activePreviewDoc == docId && _previewOpenDocs.isNotEmpty) {
          _activePreviewDoc = _previewOpenDocs.last;
          _buffer = _previewFiles[_activePreviewDoc] ?? _defaultSource;
        }
        return <String, dynamic>{
          'closedDocId': docId,
          'remainingIds': List<String>.from(_previewOpenDocs),
          'openCount': _previewOpenDocs.length,
        };
      case 'workspace.open':
        final String rootDir = ((params['rootDir'] as String?) ?? '').trim();
        if (rootDir.isNotEmpty) {
          final String projName = rootDir.split('/').where((String s) => s.isNotEmpty).last;
          _previewRecentProjects.removeWhere((Map<String, dynamic> p) => p['path'] == rootDir);
          _previewRecentProjects.insert(0, <String, dynamic>{
            'path': rootDir,
            'name': projName,
            'lastOpenedAt': DateTime.now().toUtc().toIso8601String(),
            'facets': const <String>['go.module'],
          });
        }
        return <String, dynamic>{
          'indexedSymbols': 12,
          'runConfigurations': <Map<String, dynamic>>[
            <String, dynamic>{'name': 'Run ${rootDir.split('/').last}'},
          ],
        };
      case 'workspace.recentProjects':
        final String action = ((params['action'] as String?) ?? 'list').trim();
        if (action == 'remove') {
          final String p = ((params['path'] as String?) ?? '').trim();
          _previewRecentProjects.removeWhere((Map<String, dynamic> it) => it['path'] == p);
        } else if (action == 'clear') {
          _previewRecentProjects.clear();
        }
        return <String, dynamic>{
          'projects': List<Map<String, dynamic>>.from(_previewRecentProjects),
          'count': _previewRecentProjects.length,
        };
      case 'workspace.browseDirs':
        final String reqDir = ((params['dir'] as String?) ?? '/projects').trim();
        final String cur = reqDir.isEmpty ? '/projects' : reqDir;
        final List<String> parts = cur.split('/').where((String s) => s.isNotEmpty).toList();
        final String parent = parts.length <= 1 ? '/' : '/${parts.sublist(0, parts.length - 1).join('/')}';
        final List<Map<String, dynamic>> dirs = cur == '/projects'
            ? <Map<String, dynamic>>[
                <String, dynamic>{'name': 'ide', 'path': '/projects/ide', 'isProject': true, 'projectBadge': 'Go + Flutter'},
                <String, dynamic>{'name': 'orders_api', 'path': '/projects/orders_api', 'isProject': true, 'projectBadge': 'Go'},
                <String, dynamic>{'name': 'mobile_app', 'path': '/projects/mobile_app', 'isProject': true, 'projectBadge': 'Flutter'},
              ]
            : <Map<String, dynamic>>[
                <String, dynamic>{'name': 'src', 'path': '$cur/src', 'isProject': false, 'projectBadge': ''},
              ];
        return <String, dynamic>{
          'currentDir': cur,
          'parentDir': parent,
          'quickRoots': <Map<String, String>>[
            <String, String>{'label': 'Home', 'path': '/projects'},
            <String, String>{'label': 'Root', 'path': '/'},
          ],
          'dirs': dirs,
          'count': dirs.length,
        };
      case 'workspace.listTemplates':
        return <String, dynamic>{
          'count': 7,
          'templates': <Map<String, dynamic>>[
            <String, dynamic>{
              'id': 'go-cli',
              'name': 'Go Application',
              'category': 'Go',
              'description': 'Pure Go module with runnable main.go, table-driven unit test, and .gitignore',
              'entryFile': 'main.go',
              'files': <String>['go.mod', 'main.go', 'main_test.go', '.gitignore'],
            },
            <String, dynamic>{
              'id': 'go-service',
              'name': 'Go HTTP Service',
              'category': 'Go',
              'description': 'Go net/http JSON API server with /health handler, httptest suite, and .http file',
              'entryFile': 'main.go',
              'files': <String>['go.mod', 'main.go', 'main_test.go', 'requests.http', '.gitignore'],
            },
            <String, dynamic>{
              'id': 'flutter-app',
              'name': 'Flutter App',
              'category': 'Flutter',
              'description': 'Flutter application with Material 3 app scaffold, widget test, and pubspec.yaml',
              'entryFile': 'lib/main.dart',
              'files': <String>['pubspec.yaml', 'lib/main.dart', 'test/widget_test.dart', '.gitignore'],
            },
            <String, dynamic>{
              'id': 'polyglot-fullstack',
              'name': 'Full-Stack Go + Flutter',
              'category': 'Full-Stack',
              'description': 'Connected Go JSON API backend + Flutter frontend with go.work and Compound Run config',
              'entryFile': 'backend/main.go',
              'files': <String>['go.work', 'backend/go.mod', 'backend/main.go', 'frontend/pubspec.yaml', 'frontend/lib/main.dart'],
            },
            <String, dynamic>{
              'id': 'java-cli',
              'name': 'Java Application (Maven)',
              'category': 'Java',
              'description': 'Java 21 Maven project with Main.java, JUnit 5 test suite, pom.xml, and .gitignore',
              'entryFile': 'src/main/java/com/example/Main.java',
              'files': <String>['pom.xml', 'src/main/java/com/example/Main.java', 'src/test/java/com/example/MainTest.java', '.gitignore'],
            },
            <String, dynamic>{
              'id': 'java-gradle',
              'name': 'Java Application (Gradle)',
              'category': 'Java',
              'description': 'Java 21 Gradle Kotlin DSL project with build.gradle.kts, settings.gradle.kts, Main.java, and JUnit 5 tests',
              'entryFile': 'src/main/java/com/example/Main.java',
              'files': <String>['settings.gradle.kts', 'build.gradle.kts', 'src/main/java/com/example/Main.java', 'src/test/java/com/example/MainTest.java', '.gitignore'],
            },
            <String, dynamic>{
              'id': 'empty',
              'name': 'Empty Project',
              'category': 'General',
              'description': 'Minimal empty workspace with README.md and .gitignore',
              'entryFile': 'README.md',
              'files': <String>['README.md', '.gitignore'],
            },
          ],
        };
      case 'workspace.createProject':
        final String parentDir = ((params['parentDir'] as String?) ?? '/projects').trim();
        final String name = ((params['name'] as String?) ?? '').trim();
        final String template = ((params['template'] as String?) ?? 'go-cli').trim();
        final List<String> platforms = (params['platforms'] as List<dynamic>? ?? const <dynamic>[])
            .whereType<String>()
            .toList(growable: false);
        if (name.isEmpty) {
          throw Exception('project name is required');
        }
        final String rootDir = '$parentDir/$name';
        final String entryRel = template == 'flutter-app'
            ? 'lib/main.dart'
            : (template == 'polyglot-fullstack'
                ? 'backend/main.go'
                : (template == 'empty' ? 'README.md' : 'main.go'));
        final String entryAbs = '$rootDir/$entryRel';
        _previewFiles
          ..clear()
          ..[entryAbs] = template == 'flutter-app'
              ? "import 'package:flutter/material.dart';\n\nvoid main() => runApp(const App());\n"
              : 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println("Hello from $name!")\n}\n';
        _previewDirs.clear();
        for (final String plat in platforms) {
          _previewDirs.add(
            template == 'polyglot-fullstack' ? '$rootDir/frontend/$plat' : '$rootDir/$plat',
          );
        }
        _previewOpenDocs
          ..clear()
          ..add(entryAbs);
        _activePreviewDoc = entryAbs;
        _buffer = _previewFiles[entryAbs]!;
        _selections = <(int, int)>[(0, 0)];
        _revision++;
        return <String, dynamic>{
          'rootDir': rootDir,
          'name': name,
          'template': template,
          'entryFile': entryAbs,
          'entryRel': entryRel,
          'files': <String>[entryRel],
          'flutterPlatforms': platforms,
          'flutterCreateRan': platforms.isNotEmpty,
          'opened': true,
          'workspace': <String, dynamic>{
            'indexedSymbols': 2,
            'runConfigurations': <Map<String, dynamic>>[
              <String, dynamic>{'name': 'Run $name ($template)'},
            ],
          },
        };
      case 'workspace.listTree':
        final Set<String> dirs = <String>{..._previewDirs};
        for (final String f in _previewFiles.keys) {
          final List<String> parts = f.split('/');
          for (int i = 1; i < parts.length; i++) {
            dirs.add(parts.sublist(0, i).join('/'));
          }
        }
        final List<Map<String, dynamic>> entries = <Map<String, dynamic>>[];
        void emitDir(String parent, int depth) {
          final List<String> childDirs = dirs
              .where((String d) =>
                  parent.isEmpty ? !d.contains('/') : (d.startsWith('$parent/') && !d.substring(parent.length + 1).contains('/')))
              .toList()
            ..sort();
          final List<String> childFiles = _previewFiles.keys
              .where((String f) =>
                  parent.isEmpty ? !f.contains('/') : (f.startsWith('$parent/') && !f.substring(parent.length + 1).contains('/')))
              .toList()
            ..sort();
          for (final String d in childDirs) {
            entries.add(<String, dynamic>{
              'path': d,
              'relPath': d,
              'name': d.split('/').last,
              'isDir': true,
              'depth': depth,
            });
            emitDir(d, depth + 1);
          }
          for (final String f in childFiles) {
            entries.add(<String, dynamic>{
              'path': f,
              'relPath': f,
              'name': f.split('/').last,
              'isDir': false,
              'depth': depth,
            });
          }
        }
        emitDir('', 0);
        return <String, dynamic>{
          'rootDir': '',
          'entries': entries,
          'count': entries.length,
        };
      case 'workspace.createFile':
        final String path = ((params['path'] as String?) ?? '').trim();
        final bool isDir = (params['isDir'] as bool?) ?? false;
        final String content = (params['content'] as String?) ?? '';
        if (isDir) {
          _previewDirs.add(path);
        } else {
          _previewFiles[path] = content;
        }
        return <String, dynamic>{'path': path, 'relPath': path, 'isDir': isDir};
      case 'workspace.renameFile':
        final String oldPath = ((params['oldPath'] as String?) ?? '').trim();
        final String newPath = ((params['newPath'] as String?) ?? '').trim();
        int updatedDocs = 0;
        if (oldPath == newPath) {
          return <String, dynamic>{
            'oldPath': oldPath,
            'newPath': newPath,
            'oldRelPath': oldPath,
            'newRelPath': newPath,
            'updatedDocs': 0,
          };
        }
        if (newPath.startsWith('$oldPath/')) {
          throw StateError('cannot move $oldPath into itself ($newPath)');
        }
        if (_previewFiles.containsKey(newPath) || _previewDirs.contains(newPath)) {
          throw StateError('destination $newPath already exists');
        }
        if (_previewFiles.containsKey(oldPath)) {
          _previewFiles[newPath] = _previewFiles.remove(oldPath)!;
          final int idx = _previewOpenDocs.indexOf(oldPath);
          if (idx >= 0) {
            _previewOpenDocs[idx] = newPath;
            updatedDocs++;
          }
          if (_activePreviewDoc == oldPath) _activePreviewDoc = newPath;
        }
        final String oldPrefix = '$oldPath/';
        final bool movedDir = _previewDirs.remove(oldPath);
        if (movedDir) {
          _previewDirs.add(newPath);
        }
        final List<String> subDirs = _previewDirs
            .where((String d) => d.startsWith(oldPrefix))
            .toList(growable: false);
        for (final String d in subDirs) {
          _previewDirs.remove(d);
          _previewDirs.add('$newPath/${d.substring(oldPrefix.length)}');
        }
        final List<String> subFiles = _previewFiles.keys
            .where((String k) => k.startsWith(oldPrefix))
            .toList(growable: false);
        for (final String k in subFiles) {
          final String dst = '$newPath/${k.substring(oldPrefix.length)}';
          _previewFiles[dst] = _previewFiles.remove(k)!;
          final int idx = _previewOpenDocs.indexOf(k);
          if (idx >= 0) {
            _previewOpenDocs[idx] = dst;
            updatedDocs++;
          }
          if (_activePreviewDoc == k) _activePreviewDoc = dst;
        }
        return <String, dynamic>{
          'oldPath': oldPath,
          'newPath': newPath,
          'oldRelPath': oldPath,
          'newRelPath': newPath,
          'updatedDocs': updatedDocs,
        };
      case 'workspace.copyFile':
        final String srcPath = ((params['sourcePath'] as String?) ?? '').trim();
        final String dstPath = ((params['destPath'] as String?) ?? '').trim();
        if (srcPath.isEmpty || dstPath.isEmpty || srcPath == dstPath) {
          throw StateError('invalid copy paths: $srcPath -> $dstPath');
        }
        if (dstPath.startsWith('$srcPath/')) {
          throw StateError('cannot copy $srcPath into itself ($dstPath)');
        }
        if (_previewFiles.containsKey(dstPath) || _previewDirs.contains(dstPath)) {
          throw StateError('destination $dstPath already exists');
        }
        final List<String> copied = <String>[];
        bool isDir = false;
        if (_previewFiles.containsKey(srcPath)) {
          _previewFiles[dstPath] = _previewFiles[srcPath]!;
          copied.add(dstPath);
        } else {
          final String srcPrefix = '$srcPath/';
          final bool hadDir = _previewDirs.contains(srcPath) ||
              _previewFiles.keys.any((String k) => k.startsWith(srcPrefix));
          if (!hadDir) {
            throw StateError('source $srcPath not found');
          }
          isDir = true;
          _previewDirs.add(dstPath);
          final List<String> subDirs = _previewDirs
              .where((String d) => d.startsWith(srcPrefix))
              .toList(growable: false);
          for (final String d in subDirs) {
            _previewDirs.add('$dstPath/${d.substring(srcPrefix.length)}');
          }
          final List<String> subFiles = _previewFiles.keys
              .where((String k) => k.startsWith(srcPrefix))
              .toList(growable: false);
          for (final String k in subFiles) {
            final String target = '$dstPath/${k.substring(srcPrefix.length)}';
            _previewFiles[target] = _previewFiles[k]!;
            copied.add(target);
          }
        }
        return <String, dynamic>{
          'sourcePath': srcPath,
          'destPath': dstPath,
          'sourceRelPath': srcPath,
          'destRelPath': dstPath,
          'isDir': isDir,
          'copiedFiles': copied,
          'adaptedJavaFiles': dstPath.endsWith('.java') ? 1 : 0,
        };
      case 'workspace.deleteFile':
        final String path = ((params['path'] as String?) ?? '').trim();
        _previewFiles.remove(path);
        _previewDirs.remove(path);
        _previewOpenDocs.remove(path);
        return <String, dynamic>{'deletedPath': path, 'closedDocs': 1};
      case 'editor.findInDoc':
        final String query = (params['query'] as String?) ?? '';
        final bool cs = (params['caseSensitive'] as bool?) ?? false;
        final bool useRe = (params['regex'] as bool?) ?? false;
        final bool wholeWord = (params['wholeWord'] as bool?) ?? false;
        if (query.isEmpty) {
          return <String, dynamic>{'docId': _activePreviewDoc, 'query': query, 'matches': const <dynamic>[], 'count': 0};
        }
        final String pat = useRe ? query : RegExp.escape(query);
        final RegExp re = RegExp(wholeWord ? r'\b' + pat + r'\b' : pat, caseSensitive: cs);
        final List<Map<String, dynamic>> matches = <Map<String, dynamic>>[];
        final List<String> bufLines = _buffer.split('\n');
        for (final RegExpMatch m in re.allMatches(_buffer)) {
          final int start = m.start;
          final int end = m.end;
          final (int ln, int col) = _offsetToLineCol(start);
          matches.add(<String, dynamic>{
            'startOffset': start,
            'endOffset': end,
            'line': ln,
            'col': col,
            'text': _buffer.substring(start, end),
            'lineText': ln < bufLines.length ? bufLines[ln] : '',
          });
        }
        return <String, dynamic>{
          'docId': _activePreviewDoc,
          'query': query,
          'matches': matches,
          'count': matches.length,
        };
      case 'editor.replaceInDoc':
        final String query = (params['query'] as String?) ?? '';
        final String rep = (params['replacement'] as String?) ?? '';
        final bool cs = (params['caseSensitive'] as bool?) ?? false;
        final bool useRe = (params['regex'] as bool?) ?? false;
        final bool wholeWord = (params['wholeWord'] as bool?) ?? false;
        final bool replaceAll = (params['replaceAll'] as bool?) ?? false;
        final int matchIndex = (params['matchIndex'] as num?)?.toInt() ?? 0;
        if (query.isEmpty) {
          return <String, dynamic>{'docId': _activePreviewDoc, 'replacedCount': 0, 'revision': _revision};
        }
        final String pat = useRe ? query : RegExp.escape(query);
        final RegExp re = RegExp(wholeWord ? r'\b' + pat + r'\b' : pat, caseSensitive: cs);
        final List<RegExpMatch> all = re.allMatches(_buffer).toList(growable: false);
        if (all.isEmpty) {
          return <String, dynamic>{'docId': _activePreviewDoc, 'replacedCount': 0, 'revision': _revision};
        }
        _undoStack.add((_buffer, List<(int, int)>.from(_selections)));
        _redoStack.clear();
        final List<RegExpMatch> targets = replaceAll
            ? all
            : <RegExpMatch>[all[matchIndex.clamp(0, all.length - 1)]];
        final StringBuffer sb = StringBuffer();
        int cur = 0;
        int lastEnd = 0;
        for (final RegExpMatch m in targets) {
          sb.write(_buffer.substring(cur, m.start));
          sb.write(rep);
          lastEnd = sb.length;
          cur = m.end;
        }
        sb.write(_buffer.substring(cur));
        _buffer = sb.toString();
        _previewFiles[_activePreviewDoc] = _buffer;
        _revision++;
        _dirty = true;
        _selections = <(int, int)>[(math.max(0, lastEnd - rep.length), lastEnd)];
        return <String, dynamic>{
          'docId': _activePreviewDoc,
          'replacedCount': targets.length,
          'revision': _revision,
          'bytes': _buffer.length,
        };
      case 'prefs.set':
        if (params['theme'] is String) _previewTheme = params['theme'] as String;
        if (params['uiFontSize'] is num) _previewUiFontSize = (params['uiFontSize'] as num).toInt();
        if (params['uiZoom'] is num) _previewUiZoom = (params['uiZoom'] as num).toDouble();
        if (params['editorFontSize'] is num) {
          _previewEditorFontSize = (params['editorFontSize'] as num).toInt();
        }
        if (params['tabSize'] is num) _previewTabSize = (params['tabSize'] as num).toInt();
        if (params['fontLigatures'] is bool) {
          _previewFontLigatures = params['fontLigatures'] as bool;
        }
        final int? sw = (params['softWrapColumn'] as num?)?.toInt();
        if (sw != null && (sw == 0 || (sw >= 40 && sw <= 240))) {
          _softWrapColumn = sw;
        }
        if (params['formatOnSave'] is bool) _previewFormatOnSave = params['formatOnSave'] as bool;
        if (params['autoSave'] is bool) _previewAutoSave = params['autoSave'] as bool;
        if (params['hotReloadOnSave'] is bool) {
          _previewHotReloadOnSave = params['hotReloadOnSave'] as bool;
        }
        if (params['checkForUpdates'] is bool) {
          _previewCheckForUpdates = params['checkForUpdates'] as bool;
        }
        if (params['historyMaxDepth'] is num) {
          _previewHistoryMaxDepth = (params['historyMaxDepth'] as num).toInt();
        }
        if (params['viewportMaxLines'] is num) {
          _previewViewportMaxLines = (params['viewportMaxLines'] as num).toInt();
        }
        if (params['vimMode'] is bool) _previewVimEnabled = params['vimMode'] as bool;
        if (params['locale'] is String) _previewLocale = params['locale'] as String;
        if (params['goPath'] is String) _previewGoPath = params['goPath'] as String;
        if (params['flutterPath'] is String) _previewFlutterPath = params['flutterPath'] as String;
        if (params['javaHome'] is String) _previewJavaHome = params['javaHome'] as String;
        if (params['gradlePath'] is String) _previewGradlePath = params['gradlePath'] as String;
        if (params['mavenPath'] is String) _previewMavenPath = params['mavenPath'] as String;
        return <String, dynamic>{
          'theme': _previewTheme,
          'uiFontSize': _previewUiFontSize,
          'uiZoom': _previewUiZoom,
          'editorFontSize': _previewEditorFontSize,
          'fontLigatures': _previewFontLigatures,
          'tabSize': _previewTabSize,
          'softWrapColumn': _softWrapColumn,
          'formatOnSave': _previewFormatOnSave,
          'autoSave': _previewAutoSave,
          'hotReloadOnSave': _previewHotReloadOnSave,
          'checkForUpdates': _previewCheckForUpdates,
          'historyMaxDepth': _previewHistoryMaxDepth,
          'viewportMaxLines': _previewViewportMaxLines,
          'vimMode': _previewVimEnabled,
          'locale': _previewLocale,
          'goPath': _previewGoPath,
          'flutterPath': _previewFlutterPath,
          'javaHome': _previewJavaHome,
          'gradlePath': _previewGradlePath,
          'mavenPath': _previewMavenPath,
        };
      case 'vcs.localHistory':
        return _previewHistory
            .map((Map<String, dynamic> e) => <String, dynamic>{
                  'sha256': e['sha256'],
                  'label': e['label'],
                  'savedAt': e['savedAt'],
                  'bytes': e['bytes'],
                })
            .toList(growable: false);
      case 'vcs.localHistoryDiff':
        final String sha = (params['sha256'] as String?) ?? '';
        final Map<String, dynamic>? rec = _previewHistory.cast<Map<String, dynamic>?>().firstWhere(
              (Map<String, dynamic>? e) => e?['sha256'] == sha,
              orElse: () => null,
            );
        final String oldText = (rec?['content'] as String?) ?? _defaultSource;
        final String patch = oldText == _buffer
            ? '@@ no differences @@'
            : '@@ -1 +1 @@\n-${oldText.split('\n').first}\n+${_buffer.split('\n').first}';
        return <String, dynamic>{
          'path': (params['path'] as String?) ?? _activePreviewDoc,
          'sha256': sha,
          'hunks': <Map<String, dynamic>>[
            <String, dynamic>{'patchText': patch},
          ],
        };
      case 'vcs.restoreHistory':
        final String sha = (params['sha256'] as String?) ?? '';
        final Map<String, dynamic>? rec = _previewHistory.cast<Map<String, dynamic>?>().firstWhere(
              (Map<String, dynamic>? e) => e?['sha256'] == sha,
              orElse: () => null,
            );
        if (rec != null) {
          _undoStack.add((_buffer, List<(int, int)>.from(_selections)));
          _buffer = (rec['content'] as String?) ?? _buffer;
          _previewFiles[_activePreviewDoc] = _buffer;
          _revision++;
          _dirty = false;
        }
        return <String, dynamic>{
          'path': (params['path'] as String?) ?? _activePreviewDoc,
          'reloadedOpenDoc': true,
        };
      case 'editor.setSelections':
        final raw = params['selections'] as List<dynamic>? ?? const <dynamic>[];
        final next = <(int, int)>[];
        for (final dynamic item in raw) {
          if (item is Map<String, dynamic>) {
            final int a = ((item['anchorOffset'] as num?)?.toInt() ?? 0).clamp(0, _buffer.length);
            final int h = ((item['headOffset'] as num?)?.toInt() ?? 0).clamp(0, _buffer.length);
            next.add((a, h));
          }
        }
        if (next.isNotEmpty) {
          _selections = _dedupSorted(next);
        }
        return <String, dynamic>{'count': _selections.length};
      case 'editor.addCursor':
        int off = 0;
        if (params['offset'] != null) {
          off = ((params['offset'] as num).toInt()).clamp(0, _buffer.length);
        } else {
          final int line = (params['line'] as num?)?.toInt() ?? 0;
          final int col = (params['col'] as num?)?.toInt() ?? 0;
          off = _lineColToOffset(line, col);
        }
        _selections = _dedupSorted(<(int, int)>[..._selections, (off, off)]);
        return <String, dynamic>{'count': _selections.length};
      case 'editor.rectangularSelect':
        final int sLine = (params['startLine'] as num?)?.toInt() ?? 0;
        final int eLine = (params['endLine'] as num?)?.toInt() ?? 0;
        final int sCol = (params['startCol'] as num?)?.toInt() ?? 0;
        final int eCol = (params['endCol'] as num?)?.toInt() ?? 0;
        final List<String> lines = _buffer.split('\n');
        final int loL = math.min(sLine, eLine).clamp(0, lines.length - 1);
        final int hiL = math.max(sLine, eLine).clamp(0, lines.length - 1);
        final List<(int, int)> rect = <(int, int)>[];
        for (int ln = loL; ln <= hiL; ln++) {
          rect.add((_lineColToOffset(ln, sCol), _lineColToOffset(ln, eCol)));
        }
        _selections = rect;
        return <String, dynamic>{'count': _selections.length};
      case 'editor.typeText':
        final String text = (params['text'] as String?) ?? '';
        _applyMultiReplace(text);
        return <String, dynamic>{'revision': _revision, 'bytes': _buffer.length};
      case 'editor.backspace':
        final List<(int, int)> ranges = _selections.map(((int, int) sel) {
          final int lo = math.min(sel.$1, sel.$2);
          final int hi = math.max(sel.$1, sel.$2);
          if (lo == hi && lo > 0) {
            return (lo - 1, hi);
          }
          return (lo, hi);
        }).toList(growable: false);
        _selections = ranges;
        _applyMultiReplace('');
        return <String, dynamic>{'revision': _revision, 'bytes': _buffer.length};
      case 'editor.deleteForward':
        final List<(int, int)> fwdRanges = _selections.map(((int, int) sel) {
          final int lo = math.min(sel.$1, sel.$2);
          final int hi = math.max(sel.$1, sel.$2);
          if (lo == hi && hi < _buffer.length) {
            return (lo, hi + 1);
          }
          return (lo, hi);
        }).toList(growable: false);
        _selections = fwdRanges;
        _applyMultiReplace('');
        return <String, dynamic>{'revision': _revision, 'bytes': _buffer.length};
      case 'editor.deleteWordBackward':
        final List<(int, int)> wbRanges = _selections.map(((int, int) sel) {
          final int lo = math.min(sel.$1, sel.$2);
          final int hi = math.max(sel.$1, sel.$2);
          if (lo == hi && lo > 0) {
            return (_prevWordOffset(lo), hi);
          }
          return (lo, hi);
        }).toList(growable: false);
        _selections = wbRanges;
        _applyMultiReplace('');
        return <String, dynamic>{'revision': _revision, 'bytes': _buffer.length};
      case 'editor.deleteWordForward':
        final List<(int, int)> wfRanges = _selections.map(((int, int) sel) {
          final int lo = math.min(sel.$1, sel.$2);
          final int hi = math.max(sel.$1, sel.$2);
          if (lo == hi && hi < _buffer.length) {
            return (lo, _nextWordOffset(hi));
          }
          return (lo, hi);
        }).toList(growable: false);
        _selections = wfRanges;
        _applyMultiReplace('');
        return <String, dynamic>{'revision': _revision, 'bytes': _buffer.length};
      case 'editor.selectAll':
        _selections = <(int, int)>[(0, _buffer.length)];
        return <String, dynamic>{'count': 1};
      case 'editor.selectWord':
        final int off = ((params['offset'] as num?)?.toInt() ?? 0).clamp(0, _buffer.length);
        final int lo = _prevWordOffset(math.min(_buffer.length, off + 1));
        final int hi = _nextWordOffset(off);
        _selections = <(int, int)>[(lo, hi)];
        return <String, dynamic>{'text': _buffer.substring(lo, hi)};
      case 'editor.selectLine':
        final int ln = (params['line'] as num?)?.toInt() ?? 0;
        final List<String> lines = _buffer.split('\n');
        final int clamped = ln.clamp(0, lines.length - 1);
        final int lo = _lineColToOffset(clamped, 0);
        final int hi = math.min(_buffer.length, lo + lines[clamped].length + 1);
        _selections = <(int, int)>[(lo, hi)];
        return <String, dynamic>{'count': 1};
      case 'editor.getSelectedText':
        final (int a, int h) = _selections.first;
        final int lo = math.min(a, h);
        final int hi = math.max(a, h);
        if (lo != hi) {
          return <String, dynamic>{'text': _buffer.substring(lo, hi), 'usedLineFallback': false};
        }
        final (int ln, _) = _offsetToLineCol(lo);
        final List<String> lines = _buffer.split('\n');
        return <String, dynamic>{'text': '${lines[ln]}\n', 'usedLineFallback': true};
      case 'editor.duplicateLine':
        final (int a, int h) = _selections.first;
        final (int ln, int col) = _offsetToLineCol(h);
        final List<String> lines = _buffer.split('\n');
        final int endOff = _lineColToOffset(ln, lines[ln].length);
        _selections = <(int, int)>[(endOff, endOff)];
        _applyMultiReplace('\n${lines[ln]}');
        final int nextCaret = _lineColToOffset(ln + 1, col);
        _selections = <(int, int)>[(nextCaret, nextCaret)];
        return <String, dynamic>{'revision': _revision};
      case 'editor.deleteLine':
        final (int ln, _) = _offsetToLineCol(_selections.first.$2);
        final List<String> lines = _buffer.split('\n');
        final int lo = _lineColToOffset(ln, 0);
        final int hi = math.min(_buffer.length, lo + lines[ln].length + 1);
        _selections = <(int, int)>[(lo, hi)];
        _applyMultiReplace('');
        return <String, dynamic>{'revision': _revision};
      case 'editor.toggleComment':
        final (int ln, _) = _offsetToLineCol(_selections.first.$2);
        final List<String> lines = _buffer.split('\n');
        final int lStart = _lineColToOffset(ln, 0);
        if (lines[ln].trimLeft().startsWith('// ')) {
          final int idx = lines[ln].indexOf('// ');
          _selections = <(int, int)>[(lStart + idx, lStart + idx + 3)];
          _applyMultiReplace('');
        } else {
          _selections = <(int, int)>[(lStart, lStart)];
          _applyMultiReplace('// ');
        }
        return <String, dynamic>{'revision': _revision};
      case 'editor.moveLine':
        final String dir = (params['direction'] as String?) ?? 'up';
        final (int ln, int col) = _offsetToLineCol(_selections.first.$2);
        final List<String> lines = _buffer.split('\n');
        final int target = dir == 'down' ? ln + 1 : ln - 1;
        if (target >= 0 && target < lines.length) {
          final String tmp = lines[ln];
          lines[ln] = lines[target];
          lines[target] = tmp;
          _buffer = lines.join('\n');
          _revision++;
          final int c = _lineColToOffset(target, col);
          _selections = <(int, int)>[(c, c)];
        }
        return <String, dynamic>{'revision': _revision};
      case 'editor.newlineIndent':
        final String mode = (params['mode'] as String?) ?? 'inline';
        final (int ln, int col) = _offsetToLineCol(_selections.first.$2);
        final List<String> lines = _buffer.split('\n');
        final String curLine = lines[ln];
        int ws = 0;
        while (ws < curLine.length && (curLine[ws] == ' ' || curLine[ws] == '\t')) {
          ws++;
        }
        if (mode == 'below') {
          String indent = curLine.substring(0, ws);
          if (curLine.trimRight().endsWith('{') || curLine.trimRight().endsWith('(')) {
            indent += _activePreviewDoc.endsWith('.go') ? '\t' : '    ';
          }
          final int lineEnd = _lineColToOffset(ln, curLine.length);
          _selections = <(int, int)>[(lineEnd, lineEnd)];
          _applyMultiReplace('\n$indent');
          return <String, dynamic>{'revision': _revision};
        }
        if (mode == 'above') {
          final String indent = curLine.substring(0, ws);
          final int lineStart = _lineColToOffset(ln, 0);
          _selections = <(int, int)>[(lineStart, lineStart)];
          _applyMultiReplace('$indent\n');
          final int caret = lineStart + indent.length;
          _selections = <(int, int)>[(caret, caret)];
          return <String, dynamic>{'revision': _revision};
        }
        String indent = curLine.substring(0, math.min(ws, col));
        if (curLine.substring(0, math.min(col, curLine.length)).trimRight().endsWith('{')) {
          indent += _activePreviewDoc.endsWith('.go') ? '\t' : '    ';
        }
        _applyMultiReplace('\n$indent');
        return <String, dynamic>{'revision': _revision};
      case 'editor.indent':
        final String dir = (params['direction'] as String?) ?? 'indent';
        final String unit = _activePreviewDoc.endsWith('.go') ? '\t' : '    ';
        final bool allCollapsed = _selections.every(((int, int) s) => s.$1 == s.$2);
        if (dir == 'indent' && allCollapsed) {
          _applyMultiReplace(unit);
          return <String, dynamic>{'revision': _revision};
        }
        _undoStack.add((_buffer, List<(int, int)>.from(_selections)));
        _redoStack.clear();
        final List<String> lines = _buffer.split('\n');
        final (int sLn, _) = _offsetToLineCol(math.min(_selections.first.$1, _selections.first.$2));
        final (int eLn, _) = _offsetToLineCol(math.max(_selections.first.$1, _selections.first.$2));
        for (int i = sLn; i <= eLn && i < lines.length; i++) {
          if (dir == 'indent') {
            lines[i] = '$unit${lines[i]}';
          } else {
            if (lines[i].startsWith('\t')) {
              lines[i] = lines[i].substring(1);
            } else {
              int rm = 0;
              while (rm < 4 && rm < lines[i].length && lines[i][rm] == ' ') {
                rm++;
              }
              lines[i] = lines[i].substring(rm);
            }
          }
        }
        _buffer = lines.join('\n');
        _revision++;
        _dirty = true;
        final int clampedCaret = _selections.first.$2.clamp(0, _buffer.length);
        _selections = <(int, int)>[(clampedCaret, clampedCaret)];
        return <String, dynamic>{'revision': _revision};
      case 'editor.format':
        final String before = _buffer;
        if (_activePreviewDoc.endsWith('.go')) {
          final List<String> lines = _buffer.split('\n');
          for (int i = 0; i < lines.length; i++) {
            if (lines[i].startsWith('    ')) {
              lines[i] = '\t${lines[i].substring(4)}';
            }
          }
          _buffer = lines.join('\n');
        }
        final bool changed = _buffer != before;
        if (changed) {
          _undoStack.add((before, List<(int, int)>.from(_selections)));
          _redoStack.clear();
          _revision++;
          _dirty = true;
        }
        return <String, dynamic>{'revision': _revision, 'changed': changed};
      case 'editor.moveCursor':
        final String dir = (params['direction'] as String?) ?? 'right';
        final bool extend = (params['extend'] as bool?) ?? false;
        final int pageLines = (params['pageLines'] as num?)?.toInt() ?? 30;
        _moveCursors(dir, extend, pageLines);
        return <String, dynamic>{'count': _selections.length};
      case 'editor.toggleFold':
        final int line = (params['line'] as num?)?.toInt() ?? 0;
        if (_foldedRanges.containsKey(line)) {
          _foldedRanges.remove(line);
          return <String, dynamic>{'folded': false};
        }
        final int? endLine = _findFoldEnd(line);
        if (endLine != null && endLine > line) {
          _foldedRanges[line] = endLine;
          return <String, dynamic>{'folded': true};
        }
        return <String, dynamic>{'folded': false, 'foldable': false};
      case 'edit.undo':
        if (_undoStack.isNotEmpty) {
          _redoStack.add((_buffer, List<(int, int)>.from(_selections)));
          final prev = _undoStack.removeLast();
          _buffer = prev.$1;
          _selections = prev.$2;
          _revision++;
        }
        return <String, dynamic>{'revision': _revision};
      case 'edit.redo':
        if (_redoStack.isNotEmpty) {
          _undoStack.add((_buffer, List<(int, int)>.from(_selections)));
          final next = _redoStack.removeLast();
          _buffer = next.$1;
          _selections = next.$2;
          _revision++;
        }
        return <String, dynamic>{'revision': _revision};
      case 'doc.save':
        bool formatted = false;
        final bool skipFmt = (params['skipFormat'] as bool?) ?? false;
        if (!skipFmt && _previewFormatOnSave && _activePreviewDoc.endsWith('.go')) {
          final String before = _buffer;
          final List<String> lines = _buffer.split('\n');
          for (int i = 0; i < lines.length; i++) {
            if (lines[i].startsWith('    ')) {
              lines[i] = '\t${lines[i].substring(4)}';
            }
          }
          final String next = lines.join('\n');
          if (next != before) {
            _undoStack.add((before, List<(int, int)>.from(_selections)));
            _buffer = next;
            _revision++;
            formatted = true;
          }
        }
        _dirty = false;
        _previewFiles[_activePreviewDoc] = _buffer;
        _previewHistory.add(<String, dynamic>{
          'sha256': 'rev-${_previewHistory.length + 1}-$_revision',
          'label': (params['reason'] as String?) ?? 'doc.save',
          'savedAt': DateTime.now().toUtc().toIso8601String(),
          'bytes': _buffer.length,
          'content': _buffer,
        });
        return <String, dynamic>{'saved': true, 'formatted': formatted, 'revision': _revision};
      case 'doc.saveAll':
        final String reason = (params['reason'] as String?) ?? 'doc.saveAll';
        if (reason == 'autosave' && !_previewAutoSave) {
          return <String, dynamic>{'savedCount': 0, 'savedIds': <String>[], 'autoSaveEnabled': false};
        }
        final int count = _dirty ? 1 : 0;
        if (_dirty) {
          _dirty = false;
          _previewFiles[_activePreviewDoc] = _buffer;
          _previewHistory.add(<String, dynamic>{
            'sha256': 'rev-${_previewHistory.length + 1}-$_revision',
            'label': reason,
            'savedAt': DateTime.now().toUtc().toIso8601String(),
            'bytes': _buffer.length,
            'content': _buffer,
          });
        }
        return <String, dynamic>{
          'savedCount': count,
          'savedIds': count > 0 ? <String>[_activePreviewDoc] : <String>[],
          'autoSaveEnabled': _previewAutoSave,
        };
      case 'editor.applyAndSnapshot':
        final String innerCmd = ((params['command'] as String?) ?? '').trim();
        if (innerCmd.isEmpty || innerCmd == 'editor.applyAndSnapshot') {
          throw StateError('editor.applyAndSnapshot requires a valid non-recursive command');
        }
        final Map<String, dynamic> innerParams =
            params['params'] is Map<String, dynamic>
                ? Map<String, dynamic>.from(params['params'] as Map<String, dynamic>)
                : <String, dynamic>{};
        final dynamic innerRes = await dispatchCommand(innerCmd, innerParams);
        String targetDocId = ((params['docId'] as String?) ?? '').trim();
        if (targetDocId.isEmpty && innerRes is Map<String, dynamic>) {
          targetDocId = ((innerRes['docId'] as String?) ?? '').trim();
        }
        int startLine = (params['startLine'] as num?)?.toInt() ?? 0;
        final int maxLines = (params['maxLines'] as num?)?.toInt() ?? 120;
        final int visibleLines = (params['visibleLines'] as num?)?.toInt() ?? 40;
        final bool ensureCaret = params['ensureCaretVisible'] == true;
        dynamic snapRaw = await dispatchCommand(
          'editor.displaySnapshot',
          <String, dynamic>{
            'docId': targetDocId.isEmpty ? _activePreviewDoc : targetDocId,
            'startLine': startLine,
            'maxLines': maxLines,
          },
        );
        if (ensureCaret && snapRaw is Map<String, dynamic>) {
          final int active = (snapRaw['activeLine'] as num?)?.toInt() ?? 0;
          final int total = (snapRaw['totalLines'] as num?)?.toInt() ?? 1;
          int adjusted = startLine;
          if (active < startLine) {
            adjusted = math.max(0, active - 2);
          } else if (active >= startLine + math.max(1, visibleLines - 2)) {
            adjusted = math.max(0, active - visibleLines + 4);
          }
          adjusted = adjusted.clamp(0, math.max(0, total - 1));
          if (adjusted != startLine) {
            snapRaw = await dispatchCommand(
              'editor.displaySnapshot',
              <String, dynamic>{
                'docId': targetDocId.isEmpty ? _activePreviewDoc : targetDocId,
                'startLine': adjusted,
                'maxLines': maxLines,
              },
            );
          }
        }
        return <String, dynamic>{
          'result': innerRes,
          'snapshot': snapRaw,
        };
      case 'workspace.pollChanges':
        final int since = (params['since'] as num?)?.toInt() ?? 0;
        final List<Map<String, dynamic>> matching = _previewWatchQueue
            .where((Map<String, dynamic> e) => ((e['version'] as num?)?.toInt() ?? 0) > since)
            .toList(growable: false);
        bool treeChanged = false;
        bool gitChanged = false;
        final Set<String> changedFiles = <String>{};
        final Set<String> deletedFiles = <String>{};
        final Set<String> reloadedDocs = <String>{};
        final Set<String> conflictDocs = <String>{};
        for (final Map<String, dynamic> ev in matching) {
          if (ev['treeChanged'] == true) treeChanged = true;
          if (ev['gitChanged'] == true) gitChanged = true;
          changedFiles.addAll((ev['changedFiles'] as List<dynamic>? ?? const <dynamic>[]).cast<String>());
          deletedFiles.addAll((ev['deletedFiles'] as List<dynamic>? ?? const <dynamic>[]).cast<String>());
          reloadedDocs.addAll((ev['reloadedDocs'] as List<dynamic>? ?? const <dynamic>[]).cast<String>());
          conflictDocs.addAll((ev['conflictDocs'] as List<dynamic>? ?? const <dynamic>[]).cast<String>());
        }
        return <String, dynamic>{
          'version': _previewWatchVersion,
          'hasChanges': matching.isNotEmpty,
          'treeChanged': treeChanged,
          'gitChanged': gitChanged,
          'changedFiles': changedFiles.toList(growable: false),
          'deletedFiles': deletedFiles.toList(growable: false),
          'reloadedDocs': reloadedDocs.toList(growable: false),
          'conflictDocs': conflictDocs.toList(growable: false),
        };
      case 'doc.reload':
        final String reloadId = (params['docId'] as String?) ?? _activePreviewDoc;
        final String? diskText = _previewDiskContents[reloadId];
        if (diskText != null) {
          _previewFiles[reloadId] = diskText;
          if (_activePreviewDoc == reloadId) {
            _buffer = diskText;
          }
        }
        _dirty = false;
        _revision++;
        return <String, dynamic>{
          'docId': reloadId,
          'path': reloadId,
          'revision': _revision,
          'reloaded': true,
        };
      case 'run.start':
        _previewStreamSeq++;
        final String runId = 'preview-stream-$_previewStreamSeq';
        final String kind = (params['kind'] as String?) ?? 'go.test';
        final String target = (params['target'] as String?) ?? '';
        final String task = (params['task'] as String?) ?? '';
        final String title = kind == 'java.gradle'
            ? 'Gradle :${task.isNotEmpty ? task : 'build'}'
            : (target.isNotEmpty ? 'Test $target' : 'Live Run ($kind)');
        final bool isTest = kind.contains('test') || task.toLowerCase().contains('test');
        final bool isRerunSingle = target.contains('fail_case');
        final List<Map<String, dynamic>> tests = !isTest
            ? <Map<String, dynamic>>[]
            : (isRerunSingle
                ? <Map<String, dynamic>>[
                    <String, dynamic>{
                      'id': 'mach.dev/engine/session::TestMath/fail_case',
                      'name': 'fail_case',
                      'parentId': 'mach.dev/engine/session::TestMath',
                      'package': 'mach.dev/engine/session',
                      'status': 'passed',
                      'durationMs': 12,
                      'output': '=== RUN   TestMath/fail_case\n--- PASS: TestMath/fail_case (0.01s)\n',
                    },
                  ]
                : <Map<String, dynamic>>[
                    <String, dynamic>{
                      'id': 'mach.dev/engine/session::TestMath',
                      'name': 'TestMath',
                      'package': 'mach.dev/engine/session',
                      'status': 'failed',
                      'durationMs': 42,
                      'output': '=== RUN   TestMath\n--- FAIL: TestMath (0.04s)\n',
                    },
                    <String, dynamic>{
                      'id': 'mach.dev/engine/session::TestMath/add',
                      'name': 'add',
                      'parentId': 'mach.dev/engine/session::TestMath',
                      'package': 'mach.dev/engine/session',
                      'status': 'passed',
                      'durationMs': 10,
                      'output': '=== RUN   TestMath/add\n--- PASS: TestMath/add (0.01s)\n',
                    },
                    <String, dynamic>{
                      'id': 'mach.dev/engine/session::TestMath/fail_case',
                      'name': 'fail_case',
                      'parentId': 'mach.dev/engine/session::TestMath',
                      'package': 'mach.dev/engine/session',
                      'status': 'failed',
                      'durationMs': 32,
                      'output': '    engine/session/session.go:8: expected 4, got 5\n',
                    },
                  ]);
        final List<Map<String, dynamic>> lines = <Map<String, dynamic>>[
          <String, dynamic>{
            'index': 0,
            'stream': 'stdout',
            'text': '=== RUN   $title',
            'stackLinks': const <dynamic>[],
          },
          <String, dynamic>{
            'index': 1,
            'stream': isTest && !isRerunSingle ? 'stderr' : 'stdout',
            'text': isTest && !isRerunSingle
                ? '    engine/session/session.go:8: expected 4, got 5'
                : 'BUILD SUCCESSFUL in 42ms',
            'stackLinks': isTest && !isRerunSingle
                ? <Map<String, dynamic>>[
                    <String, dynamic>{
                      'path': 'engine/session/session.go',
                      'line': 8,
                      'column': 1,
                      'raw': 'engine/session/session.go:8',
                    },
                  ]
                : const <dynamic>[],
          },
        ];
        final Map<String, dynamic> state = <String, dynamic>{
          'runId': runId,
          'title': title,
          'kind': kind,
          'command': '$kind ${target.isNotEmpty ? target : task}'.trim(),
          'workingDir': (params['dir'] as String?) ?? '',
          'running': true,
          'passed': !isTest || isRerunSingle,
          'stopped': false,
          'exitCode': isTest && !isRerunSingle ? 1 : 0,
          'durationMs': 42,
          'pollCount': 0,
          'allLines': lines,
          'testResults': tests,
        };
        _previewStreamRuns[runId] = state;
        return <String, dynamic>{
          'runId': runId,
          'title': title,
          'kind': kind,
          'command': state['command'],
          'workingDir': state['workingDir'],
          'running': true,
          'passed': false,
          'stopped': false,
          'exitCode': 0,
          'durationMs': 1,
          'lineCount': 1,
          'lines': lines.take(1).toList(growable: false),
          'testResults': tests
              .map((Map<String, dynamic> t) => <String, dynamic>{...t, 'status': 'running'})
              .toList(growable: false),
          'summary': <String, dynamic>{
            'total': tests.length,
            'passed': 0,
            'failed': 0,
            'skipped': 0,
            'running': tests.length,
          },
        };
      case 'run.poll':
        final String runId = (params['runId'] as String?) ?? '';
        final int since = (params['since'] as num?)?.toInt() ?? 0;
        final Map<String, dynamic>? st = _previewStreamRuns[runId];
        if (st == null) {
          throw StateError('unknown runId: $runId');
        }
        final int polls = ((st['pollCount'] as num?)?.toInt() ?? 0) + 1;
        st['pollCount'] = polls;
        if (polls >= 1) {
          st['running'] = false;
        }
        final List<Map<String, dynamic>> allLines =
            (st['allLines'] as List<dynamic>).cast<Map<String, dynamic>>();
        final List<Map<String, dynamic>> deltaLines = allLines
            .where((Map<String, dynamic> ln) => ((ln['index'] as num?)?.toInt() ?? 0) >= since)
            .toList(growable: false);
        final List<Map<String, dynamic>> tests =
            (st['testResults'] as List<dynamic>).cast<Map<String, dynamic>>();
        final int passedCnt = tests.where((Map<String, dynamic> t) => t['status'] == 'passed').length;
        final int failedCnt = tests.where((Map<String, dynamic> t) => t['status'] == 'failed').length;
        final int skippedCnt = tests.where((Map<String, dynamic> t) => t['status'] == 'skipped').length;
        return <String, dynamic>{
          'runId': runId,
          'title': st['title'],
          'kind': st['kind'],
          'command': st['command'],
          'workingDir': st['workingDir'],
          'running': st['running'],
          'passed': st['stopped'] == true ? false : st['passed'],
          'stopped': st['stopped'],
          'exitCode': st['exitCode'],
          'durationMs': st['durationMs'],
          'lineCount': allLines.length,
          'lines': deltaLines,
          'testResults': tests,
          'summary': <String, dynamic>{
            'total': tests.length,
            'passed': passedCnt,
            'failed': failedCnt,
            'skipped': skippedCnt,
            'running': st['running'] == true ? tests.length : 0,
          },
        };
      case 'run.stop':
        final String runId = (params['runId'] as String?) ?? '';
        final Map<String, dynamic>? st = _previewStreamRuns[runId];
        if (st != null) {
          st['running'] = false;
          st['stopped'] = true;
          st['passed'] = false;
          final List<Map<String, dynamic>> allLines =
              (st['allLines'] as List<dynamic>).cast<Map<String, dynamic>>();
          allLines.add(<String, dynamic>{
            'index': allLines.length,
            'stream': 'system',
            'text': 'Run cancelled by user',
            'stackLinks': const <dynamic>[],
          });
        }
        return <String, dynamic>{
          'runId': runId,
          'title': st?['title'] ?? 'Run',
          'kind': st?['kind'] ?? 'go.test',
          'command': st?['command'] ?? '',
          'workingDir': st?['workingDir'] ?? '',
          'running': false,
          'passed': false,
          'stopped': true,
          'exitCode': -1,
          'durationMs': 15,
          'lineCount': ((st?['allLines'] as List<dynamic>?)?.length ?? 0),
          'lines': st?['allLines'] ?? const <dynamic>[],
          'testResults': st?['testResults'] ?? const <dynamic>[],
          'summary': const <String, dynamic>{
            'total': 0,
            'passed': 0,
            'failed': 0,
            'skipped': 0,
            'running': 0,
          },
        };
      case 'editor.expandTemplate':
        final int caret = _selections.isNotEmpty ? _selections.first.$2.clamp(0, _buffer.length) : 0;
        final int lineStart = _buffer.lastIndexOf('\n', math.max(0, caret - 1)) + 1;
        final String beforeCaret = _buffer.substring(lineStart, caret);
        final RegExpMatch? wordM = RegExp(r'([A-Za-z_][A-Za-z0-9_]*)$').firstMatch(beforeCaret);
        final String trig = (params['trigger'] as String?) ?? (wordM?.group(1) ?? '');
        final Map<String, (String, int)> tpls = <String, (String, int)>{
          'iferr': ('if err != nil {\n\treturn err\n}', 24),
          'psvm': ('public static void main(String[] args) {\n    \n}', 45),
          'sout': ('System.out.println();', 19),
          'fori': ('for (int i = 0; i < ; i++) {\n    \n}', 20),
          'stless': (
            'class MyWidget extends StatelessWidget {\n  const MyWidget({super.key});\n\n  @override\n  Widget build(BuildContext context) {\n    return const SizedBox();\n  }\n}',
            6,
          ),
          'stful': (
            'class MyWidget extends StatefulWidget {\n  const MyWidget({super.key});\n\n  @override\n  State<MyWidget> createState() => _MyWidgetState();\n}',
            6,
          ),
        };
        final (String, int)? match = tpls[trig];
        if (match == null || wordM == null) {
          return <String, dynamic>{'expanded': false};
        }
        final int startOff = caret - trig.length;
        _undoStack.add((_buffer, List<(int, int)>.from(_selections)));
        _redoStack.clear();
        _buffer = _buffer.substring(0, startOff) + match.$1 + _buffer.substring(caret);
        final int nextCaret = startOff + match.$2;
        _selections = <(int, int)>[(nextCaret, nextCaret)];
        _revision++;
        _dirty = true;
        return <String, dynamic>{
          'expanded': true,
          'docId': _activePreviewDoc,
          'trigger': trig,
          'revision': _revision,
          'caretOffset': nextCaret,
        };
      case 'code.inlayHints':
        final List<String> lines = _buffer.split('\n');
        final List<Map<String, dynamic>> hints = <Map<String, dynamic>>[];
        for (int i = 0; i < lines.length; i++) {
          final RegExpMatch? m = RegExp(r'^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*:=\s*(.+)$').firstMatch(lines[i]);
          if (m != null) {
            final String rhs = (m.group(2) ?? '').trim();
            final String typ = rhs.startsWith('"') ? ': string' : (RegExp(r'^\d+$').hasMatch(rhs) ? ': int' : '');
            if (typ.isNotEmpty) {
              hints.add(<String, dynamic>{
                'line': i + 1,
                'col': lines[i].indexOf(m.group(1)!) + m.group(1)!.length,
                'label': typ,
                'kind': 'type',
              });
            }
          }
        }
        return <String, dynamic>{
          'docId': _activePreviewDoc,
          'source': 'inferred',
          'hints': hints,
          'count': hints.length,
        };
      case 'editor.displaySnapshot':
        final String reqDoc = (params['docId'] as String?) ?? '';
        if (reqDoc.isNotEmpty && reqDoc != _activePreviewDoc && _previewFiles.containsKey(reqDoc)) {
          _previewFiles[_activePreviewDoc] = _buffer;
          _activePreviewDoc = reqDoc;
          _buffer = _previewFiles[reqDoc]!;
        }
        final int startLine = (params['startLine'] as num?)?.toInt() ?? 0;
        final int maxLines = (params['maxLines'] as num?)?.toInt() ?? 80;
        return buildSnapshot(startLine: startLine, maxLines: maxLines).toJson();
      default:
        return <String, dynamic>{'ok': true, 'command': id};
    }
  }

  void _applyMultiReplace(String replacement) {
    _undoStack.add((_buffer, List<(int, int)>.from(_selections)));
    _redoStack.clear();

    final List<(int, int)> spans = _selections
        .map(((int, int) s) => (math.min(s.$1, s.$2).clamp(0, _buffer.length), math.max(s.$1, s.$2).clamp(0, _buffer.length)))
        .toList()
      ..sort(((int, int) a, (int, int) b) => a.$1 != b.$1 ? a.$1.compareTo(b.$1) : a.$2.compareTo(b.$2));

    String buf = _buffer;
    for (int i = spans.length - 1; i >= 0; i--) {
      final (int lo, int hi) = spans[i];
      buf = buf.substring(0, lo) + replacement + buf.substring(hi);
    }
    int delta = 0;
    final List<(int, int)> nextSels = <(int, int)>[];
    for (final (int lo, int hi) in spans) {
      final int caret = lo + delta + replacement.length;
      nextSels.add((caret, caret));
      delta += replacement.length - (hi - lo);
    }
    _buffer = buf;
    _selections = nextSels.isEmpty ? <(int, int)>[(0, 0)] : nextSels;
    _revision++;
    _dirty = true;
  }

  void _moveCursors(String dir, bool extend, int pageLines) {
    final List<String> lines = _buffer.split('\n');
    final List<(int, int)> next = <(int, int)>[];
    for (final (int a, int h) in _selections) {
      int nh = h;
      switch (dir) {
        case 'left':
          nh = (!extend && a != h) ? math.min(a, h) : math.max(0, h - 1);
        case 'right':
          nh = (!extend && a != h) ? math.max(a, h) : math.min(_buffer.length, h + 1);
        case 'wordLeft':
          nh = _prevWordOffset(h);
        case 'wordRight':
          nh = _nextWordOffset(h);
        case 'up':
          final (int ln, int col) = _offsetToLineCol(h);
          nh = ln > 0 ? _lineColToOffset(ln - 1, col) : 0;
        case 'down':
          final (int ln, int col) = _offsetToLineCol(h);
          nh = ln + 1 < lines.length ? _lineColToOffset(ln + 1, col) : _buffer.length;
        case 'pageUp':
          final (int ln, int col) = _offsetToLineCol(h);
          nh = _lineColToOffset(math.max(0, ln - pageLines), col);
        case 'pageDown':
          final (int ln, int col) = _offsetToLineCol(h);
          nh = _lineColToOffset(math.min(lines.length - 1, ln + pageLines), col);
        case 'home':
          final (int ln, _) = _offsetToLineCol(h);
          nh = _lineColToOffset(ln, 0);
        case 'end':
          final (int ln, _) = _offsetToLineCol(h);
          nh = _lineColToOffset(ln, lines[ln].length);
        case 'docStart':
          nh = 0;
        case 'docEnd':
          nh = _buffer.length;
      }
      next.add((extend ? a : nh, nh));
    }
    _selections = _dedupSorted(next);
  }

  static bool _isWordChar(int c) =>
      (c >= 65 && c <= 90) || (c >= 97 && c <= 122) || (c >= 48 && c <= 57) || c == 95;

  int _prevWordOffset(int offset) {
    int pos = offset.clamp(0, _buffer.length);
    if (pos == 0) return 0;
    if (_buffer.codeUnitAt(pos - 1) == 10) return pos - 1;
    while (pos > 0 && (_buffer.codeUnitAt(pos - 1) == 32 || _buffer.codeUnitAt(pos - 1) == 9)) {
      pos--;
    }
    if (pos == 0 || _buffer.codeUnitAt(pos - 1) == 10) return pos;
    final bool word = _isWordChar(_buffer.codeUnitAt(pos - 1));
    while (pos > 0) {
      final int c = _buffer.codeUnitAt(pos - 1);
      if (c == 10 || c == 32 || c == 9 || _isWordChar(c) != word) break;
      pos--;
    }
    return pos;
  }

  int _nextWordOffset(int offset) {
    int pos = offset.clamp(0, _buffer.length);
    if (pos >= _buffer.length) return _buffer.length;
    final int first = _buffer.codeUnitAt(pos);
    if (first == 10) return pos + 1;
    if (first == 32 || first == 9) {
      while (pos < _buffer.length && (_buffer.codeUnitAt(pos) == 32 || _buffer.codeUnitAt(pos) == 9)) {
        pos++;
      }
      return pos;
    }
    final bool word = _isWordChar(first);
    while (pos < _buffer.length) {
      final int c = _buffer.codeUnitAt(pos);
      if (c == 10 || c == 32 || c == 9 || _isWordChar(c) != word) break;
      pos++;
    }
    return pos;
  }

  List<(int, int)> _dedupSorted(List<(int, int)> list) {
    final copy = List<(int, int)>.from(list)
      ..sort(((int, int) a, (int, int) b) {
        final int la = math.min(a.$1, a.$2);
        final int lb = math.min(b.$1, b.$2);
        return la != lb ? la.compareTo(lb) : a.$2.compareTo(b.$2);
      });
    final out = <(int, int)>[];
    for (final item in copy) {
      if (out.isEmpty || out.last != item) {
        out.add(item);
      }
    }
    return out;
  }

  int _lineColToOffset(int line, int col) {
    final List<String> lines = _buffer.split('\n');
    final int clampedLine = line.clamp(0, lines.length - 1);
    int off = 0;
    for (int i = 0; i < clampedLine; i++) {
      off += lines[i].length + 1;
    }
    return off + col.clamp(0, lines[clampedLine].length);
  }

  (int, int) _offsetToLineCol(int offset) {
    final int clamped = offset.clamp(0, _buffer.length);
    int line = 0;
    int lineStart = 0;
    for (int i = 0; i < clamped; i++) {
      if (_buffer.codeUnitAt(i) == 10) {
        line++;
        lineStart = i + 1;
      }
    }
    return (line, clamped - lineStart);
  }

  int? _findFoldEnd(int startLine) {
    final List<String> lines = _buffer.split('\n');
    if (startLine < 0 || startLine >= lines.length) return null;
    if (!lines[startLine].contains('{')) return null;
    int depth = 0;
    for (int ln = startLine; ln < lines.length; ln++) {
      for (int i = 0; i < lines[ln].length; i++) {
        final int ch = lines[ln].codeUnitAt(i);
        if (ch == 123) depth++; // '{'
        if (ch == 125) {
          depth--;
          if (depth <= 0 && ln > startLine) return ln;
        }
      }
    }
    return null;
  }

  EditorDisplaySnapshotDto buildSnapshot({int startLine = 0, int maxLines = 80}) {
    final List<String> rawLines = _buffer.split('\n');
    final int clampedStart = startLine.clamp(0, math.max(0, rawLines.length - 1));
    final List<SelectionViewDto> selViews = _selections.map(((int, int) s) {
      final (int al, int ac) = _offsetToLineCol(s.$1);
      final (int hl, int hc) = _offsetToLineCol(s.$2);
      return SelectionViewDto(
        anchorLine: al,
        anchorCol: ac,
        headLine: hl,
        headCol: hc,
        anchorOffset: s.$1,
        headOffset: s.$2,
      );
    }).toList(growable: false);
    final int activeLine = selViews.isNotEmpty ? selViews.first.headLine : 0;

    final List<DisplayLineDto> out = <DisplayLineDto>[];
    int byteCursor = 0;
    for (int i = 0; i < clampedStart; i++) {
      byteCursor += rawLines[i].length + 1;
    }

    for (int ln = clampedStart; ln < rawLines.length && out.length < maxLines; ln++) {
      final int rowByteStart = byteCursor;
      final String txt = rawLines[ln];
      byteCursor += txt.length + 1;

      bool hidden = false;
      for (final MapEntry<int, int> fr in _foldedRanges.entries) {
        if (ln > fr.key && ln <= fr.value) {
          hidden = true;
          break;
        }
      }
      if (hidden) continue;

      final int? foldEnd = _findFoldEnd(ln);
      final bool foldable = foldEnd != null && foldEnd > ln;
      final bool folded = _foldedRanges.containsKey(ln);
      final int hiddenCount = folded ? (_foldedRanges[ln]! - ln) : 0;
      String gutterIcon = '';
      String gutterTarget = '';
      if (txt.startsWith('func main(')) {
        gutterIcon = 'run.main';
        gutterTarget = 'main';
      } else if (txt.startsWith('func Test')) {
        gutterIcon = 'run.test';
        gutterTarget = 'TestPanicHuntSweepsEveryRegisteredCommand';
      } else if (txt.contains('t.Run(')) {
        gutterIcon = 'run.test';
        gutterTarget = 'TestPanicHuntSweepsEveryRegisteredCommand/rejects hostile JSON without panicking';
      }
      final bool hasBP = _breakpoints.containsKey(ln + 1);
      final String bpCond = _breakpoints[ln + 1] ?? '';
      final String covState = _previewCoverage[ln + 1] ?? '';
      final String profHint = _previewProfileHints[ln + 1] ?? '';
      final List<DiagnosticSpanDto> rowDiags = previewProblems
          .where((Map<String, dynamic> p) =>
              ((p['line'] as num?)?.toInt() ?? 0) == ln + 1 &&
              ((p['path'] as String? ?? _activePreviewDoc) == _activePreviewDoc))
          .map((Map<String, dynamic> p) {
            final int c = math.max(0, ((p['col'] as num?)?.toInt() ?? 1) - 1);
            return DiagnosticSpanDto(
              startCol: c,
              endCol: math.max(c + 1, math.min(txt.length, c + 8)),
              severity: (p['severity'] as String?) ?? 'error',
              source: (p['source'] as String?) ?? 'go/parser',
              message: (p['message'] as String?) ?? '',
            );
          })
          .toList(growable: false);

      final List<InlayHintSpanDto> rowInlays = <InlayHintSpanDto>[];
      final RegExpMatch? goHintM =
          RegExp(r'^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*:=\s*(.+)$').firstMatch(txt);
      if (goHintM != null) {
        final String ident = goHintM.group(1) ?? '';
        final String rhs = (goHintM.group(2) ?? '').trim();
        final String inferred = rhs.startsWith('"')
            ? ': string'
            : (RegExp(r'^\d+$').hasMatch(rhs) ? ': int' : '');
        if (ident.isNotEmpty && inferred.isNotEmpty) {
          rowInlays.add(InlayHintSpanDto(
            col: txt.indexOf(ident) + ident.length,
            label: inferred,
            kind: 'type',
          ));
        }
      }
      final bool isDebugLine =
          _previewDebugActivePath == _activePreviewDoc && _previewDebugActiveLine == ln + 1;
      final Map<String, dynamic>? bmHit = _previewBookmarks.cast<Map<String, dynamic>?>().firstWhere(
            (Map<String, dynamic>? b) =>
                b != null && b['path'] == _activePreviewDoc && b['line'] == ln + 1,
            orElse: () => null,
          );
      if (_softWrapColumn <= 0 || txt.length <= _softWrapColumn) {
        out.add(DisplayLineDto(
          lineNumber: ln + 1,
          byteOffsetStart: rowByteStart,
          text: txt,
          tokens: _quickTokens(txt),
          diagnostics: rowDiags,
          hasError: rowDiags.any((DiagnosticSpanDto d) => d.severity == 'error'),
          gutterIcon: gutterIcon,
          gutterTarget: gutterTarget,
          hasBreakpoint: hasBP,
          breakpointCondition: bpCond,
          isDebugActiveLine: isDebugLine,
          debugInlineValues: isDebugLine ? _previewDebugInlineValues : '',
          hasBookmark: bmHit != null,
          bookmarkMnemonic: (bmHit?['mnemonic'] as String?) ?? '',
          coverage: covState,
          inlineHint: profHint,
          inlayHints: rowInlays,
          foldable: foldable,
          folded: folded,
          foldHiddenLines: hiddenCount,
        ));
      } else {
        int segIdx = 0;
        for (int col = 0; col < txt.length && out.length < maxLines; col += _softWrapColumn) {
          final int end = math.min(txt.length, col + _softWrapColumn);
          final String seg = txt.substring(col, end);
          out.add(DisplayLineDto(
            lineNumber: ln + 1,
            wrapSegment: segIdx,
            byteOffsetStart: rowByteStart + col,
            colOffsetStart: col,
            text: seg,
            tokens: _quickTokens(seg),
            gutterIcon: segIdx == 0 ? gutterIcon : '',
            gutterTarget: segIdx == 0 ? gutterTarget : '',
            hasBreakpoint: segIdx == 0 && hasBP,
            breakpointCondition: segIdx == 0 ? bpCond : '',
            coverage: segIdx == 0 ? covState : '',
            inlineHint: segIdx == 0 ? profHint : '',
            foldable: segIdx == 0 && foldable,
            folded: segIdx == 0 && folded,
            foldHiddenLines: segIdx == 0 ? hiddenCount : 0,
          ));
          segIdx++;
        }
      }
    }

    final List<StickyScopeDto> sticky = <StickyScopeDto>[];
    if (clampedStart > 0) {
      for (int ln = clampedStart - 1; ln >= 0; ln--) {
        final String trimmed = rawLines[ln].trim();
        if (trimmed.startsWith('func ') ||
            trimmed.startsWith('class ') ||
            trimmed.startsWith('type ')) {
          sticky.add(StickyScopeDto(
            lineNumber: ln + 1,
            text: trimmed,
            kind: trimmed.startsWith('func ') ? 'func' : 'class',
          ));
          break;
        }
      }
    }
    final List<OverviewMarkerDto> overview = <OverviewMarkerDto>[];
    if (!_previewHunkRolledBack) {
      overview.add(const OverviewMarkerDto(line: 2, kind: 'git_modified'));
    }
    for (final int bpLine in _breakpoints.keys) {
      overview.add(OverviewMarkerDto(line: bpLine, kind: 'breakpoint'));
    }
    for (final Map<String, dynamic> bm in _previewBookmarks) {
      if (bm['path'] == _activePreviewDoc) {
        overview.add(OverviewMarkerDto(
          line: (bm['line'] as num?)?.toInt() ?? 1,
          kind: 'bookmark',
        ));
      }
    }

    return EditorDisplaySnapshotDto(
      docId: _activePreviewDoc,
      path: _activePreviewDoc,
      language: _activePreviewDoc.endsWith('.dart') ? 'dart' : (_activePreviewDoc.endsWith('.go') ? 'go' : 'text'),
      revision: _revision,
      dirty: _dirty,
      totalLines: rawLines.length,
      startLine: clampedStart,
      activeLine: activeLine,
      softWrapColumn: _softWrapColumn,
      selections: selViews,
      stickyScopes: sticky,
      overviewMarkers: overview,
      lines: out,
    );
  }

  static List<TokenSpanDto> _quickTokens(String line) {
    final String trimmed = line.trimLeft();
    if (trimmed.startsWith('//')) {
      return <TokenSpanDto>[TokenSpanDto(startCol: 0, endCol: line.length, kind: 'comment')];
    }
    const Set<String> keywords = <String>{'package', 'type', 'struct', 'func', 'return', 'import'};
    final List<TokenSpanDto> spans = <TokenSpanDto>[];
    int i = 0;
    while (i < line.length) {
      final int ch = line.codeUnitAt(i);
      if (ch == 34) {
        final int start = i++;
        while (i < line.length && line.codeUnitAt(i) != 34) {
          i++;
        }
        if (i < line.length) i++;
        spans.add(TokenSpanDto(startCol: start, endCol: i, kind: 'string'));
        continue;
      }
      if ((ch >= 65 && ch <= 90) || (ch >= 97 && ch <= 122) || ch == 95) {
        final int start = i++;
        while (i < line.length) {
          final int c = line.codeUnitAt(i);
          if ((c >= 65 && c <= 90) || (c >= 97 && c <= 122) || (c >= 48 && c <= 57) || c == 95) {
            i++;
          } else {
            break;
          }
        }
        final String word = line.substring(start, i);
        if (keywords.contains(word)) {
          spans.add(TokenSpanDto(startCol: start, endCol: i, kind: 'keyword'));
        } else if (word.isNotEmpty && word.codeUnitAt(0) >= 65 && word.codeUnitAt(0) <= 90) {
          spans.add(TokenSpanDto(startCol: start, endCol: i, kind: 'type'));
        }
        continue;
      }
      i++;
    }
    return spans;
  }

  static EditorDisplaySnapshotDto sampleSnapshot() {
    return FallbackPreviewEngineClient().buildSnapshot();
  }

  KeymapProfileDto _buildKeymapProfile() {
    const List<(String, String, String, String, String, String)> defaults =
        <(String, String, String, String, String, String)>[
      ('navigate.searchEverywhere', 'Search Everywhere', 'Ctrl+Shift+A', 'Ctrl+Shift+P', 'Meta+Shift+A', 'Ctrl+3'),
      ('navigate.findInFiles', 'Find in Files', 'Ctrl+Shift+F', 'Ctrl+Shift+F', 'Meta+Shift+F', 'Ctrl+H'),
      ('navigate.goToDeclaration', 'Go to Declaration', 'Ctrl+B', 'F12', 'Meta+B', 'F3'),
      ('code.contextActions', 'Quick Fix / Context Actions', 'Alt+Enter', 'Ctrl+.', 'Alt+Enter', 'Ctrl+1'),
      ('refactor.rename', 'Rename Symbol', 'Shift+F6', 'F2', 'Shift+F6', 'Alt+Shift+R'),
      ('doc.save', 'Save File', 'Ctrl+S', 'Ctrl+S', 'Meta+S', 'Ctrl+S'),
      ('doc.close', 'Close Editor Tab', 'Ctrl+F4', 'Ctrl+W', 'Meta+W', 'Ctrl+W'),
      ('edit.undo', 'Undo', 'Ctrl+Z', 'Ctrl+Z', 'Meta+Z', 'Ctrl+Z'),
      ('edit.redo', 'Redo', 'Ctrl+Shift+Z', 'Ctrl+Y', 'Meta+Shift+Z', 'Ctrl+Y'),
      ('editor.deleteLine', 'Delete Line', 'Ctrl+Y', 'Ctrl+Shift+K', 'Meta+Backspace', 'Ctrl+D'),
      ('editor.duplicateLine', 'Duplicate Line', 'Ctrl+D', 'Alt+Shift+Down', 'Meta+D', 'Ctrl+Alt+Down'),
      ('editor.moveLine', 'Move Line Up / Down', 'Alt+Shift+Up', 'Alt+Up', 'Alt+Shift+Up', 'Alt+Up'),
      ('editor.toggleComment', 'Toggle Line Comment', 'Ctrl+/', 'Ctrl+/', 'Meta+/', 'Ctrl+/'),
      ('edit.expandSelection', 'Extend Selection', 'Ctrl+W', 'Alt+Shift+Right', 'Alt+Up', 'Alt+Shift+Up'),
      ('edit.shrinkSelection', 'Shrink Selection', 'Ctrl+Shift+W', 'Alt+Shift+Left', 'Alt+Down', 'Alt+Shift+Down'),
      ('editor.toggleFold', 'Toggle Code Fold', 'Ctrl+.', 'Ctrl+Shift+[', 'Meta+.', 'Ctrl+Shift+/'),
      ('flutter.hotReload', 'Flutter Stateful Hot Reload', 'Ctrl+\\', 'Ctrl+F5', 'Meta+\\', 'Ctrl+\\'),
      ('window.splitEditorVertical', 'Split Editor Vertically', 'Ctrl+Shift+\\', 'Ctrl+Alt+\\', 'Meta+Shift+\\', 'Ctrl+Shift+['),
      ('window.toggleProjectDock', 'Toggle Project Tool Window', 'Alt+1', 'Ctrl+B', 'Meta+1', 'Alt+1'),
      ('window.toggleRunDock', 'Toggle Run Tool Window', 'Alt+4', 'Ctrl+J', 'Meta+4', 'Alt+4'),
      ('window.openKeymap', 'Open Keymap Editor', 'Ctrl+Alt+K', 'Ctrl+Alt+K', 'Meta+Alt+K', 'Ctrl+Shift+L'),
    ];
    final List<KeyBindingDto> bindings = <KeyBindingDto>[];
    for (final (String id, String label, String ij, String vsc, String mac, String ecl) in defaults) {
      String sc = switch (_keymapPreset) {
        'vscode' => vsc,
        'macos' => mac,
        'eclipse' => ecl,
        _ => ij,
      };
      bool custom = false;
      if (_keymapOverrides.containsKey(id)) {
        sc = _keymapOverrides[id]!;
        custom = true;
      }
      bindings.add(KeyBindingDto(actionId: id, label: label, shortcut: sc, custom: custom));
    }
    final Map<String, List<String>> byShortcut = <String, List<String>>{};
    for (final KeyBindingDto b in bindings) {
      final String norm = b.shortcut.toLowerCase();
      byShortcut.putIfAbsent(norm, () => <String>[]).add(b.actionId);
    }
    final List<KeymapConflictDto> conflicts = <KeymapConflictDto>[];
    for (final KeyBindingDto b in bindings) {
      final String norm = b.shortcut.toLowerCase();
      final List<String>? ids = byShortcut.remove(norm);
      if (ids != null && ids.length > 1) {
        conflicts.add(KeymapConflictDto(shortcut: b.shortcut, actionIds: ids));
      }
    }
    return KeymapProfileDto(
      preset: _keymapPreset,
      overrides: Map<String, String>.from(_keymapOverrides),
      bindings: bindings,
      conflicts: conflicts,
    );
  }

  Map<String, dynamic> _previewToolchainsPayload() {
    return <String, dynamic>{
      'managedDir': '/managed/mach/tools',
      'toolchains': <Map<String, dynamic>>[
        <String, dynamic>{
          'id': 'java',
          'label': 'Java JDK (JAVA_HOME)',
          'configuredPath': _previewJavaHome,
          'resolvedPath': _previewJavaHome.isNotEmpty
              ? '$_previewJavaHome/bin/java'
              : '/usr/lib/jvm/java-21/bin/java',
          'homeDir': _previewJavaHome.isNotEmpty ? _previewJavaHome : '/usr/lib/jvm/java-21',
          'version': '21',
          'found': true,
          'source': _previewJavaHome.isNotEmpty ? 'configured' : 'system',
          'canDownload': true,
          'defaultVersion': '21',
          'downloadLabel': 'Download JDK 21',
        },
        <String, dynamic>{
          'id': 'gradle',
          'label': 'Gradle',
          'configuredPath': _previewGradlePath,
          'resolvedPath': _previewGradlePath.isNotEmpty ? '$_previewGradlePath/bin/gradle' : '',
          'homeDir': _previewGradlePath,
          'version': _previewGradlePath.isNotEmpty ? '8.12.1' : '',
          'found': _previewGradlePath.isNotEmpty,
          'source': _previewGradlePath.isNotEmpty ? 'configured' : 'missing',
          'canDownload': true,
          'defaultVersion': '8.12.1',
          'downloadLabel': 'Download Gradle 8.12.1',
        },
        <String, dynamic>{
          'id': 'maven',
          'label': 'Maven',
          'configuredPath': _previewMavenPath,
          'resolvedPath': _previewMavenPath.isNotEmpty ? '$_previewMavenPath/bin/mvn' : '',
          'homeDir': _previewMavenPath,
          'version': _previewMavenPath.isNotEmpty ? '3.9.9' : '',
          'found': _previewMavenPath.isNotEmpty,
          'source': _previewMavenPath.isNotEmpty ? 'configured' : 'missing',
          'canDownload': true,
          'defaultVersion': '3.9.9',
          'downloadLabel': 'Download Maven 3.9.9',
        },
        <String, dynamic>{
          'id': 'go',
          'label': 'Go SDK',
          'configuredPath': _previewGoPath,
          'resolvedPath': _previewGoPath.isNotEmpty ? '$_previewGoPath/bin/go' : '/usr/local/go/bin/go',
          'homeDir': _previewGoPath.isNotEmpty ? _previewGoPath : '/usr/local/go',
          'version': 'go1.26.0',
          'found': true,
          'source': _previewGoPath.isNotEmpty ? 'configured' : 'system',
          'canDownload': false,
        },
        <String, dynamic>{
          'id': 'flutter',
          'label': 'Flutter SDK',
          'configuredPath': _previewFlutterPath,
          'resolvedPath':
              _previewFlutterPath.isNotEmpty ? '$_previewFlutterPath/bin/flutter' : '/opt/flutter/bin/flutter',
          'homeDir': _previewFlutterPath.isNotEmpty ? _previewFlutterPath : '/opt/flutter',
          'version': '3.44.9',
          'found': true,
          'source': _previewFlutterPath.isNotEmpty ? 'configured' : 'system',
          'canDownload': false,
        },
        <String, dynamic>{
          'id': 'jdtls',
          'label': 'Java Language Server (jdtls)',
          'configuredPath': '',
          'resolvedPath': _previewJdtlsPath,
          'homeDir': _previewJdtlsPath.isNotEmpty ? '/managed/mach/tools/jdtls-1.43.0' : '',
          'version': _previewJdtlsPath.isNotEmpty ? '1.43.0' : '',
          'found': _previewJdtlsPath.isNotEmpty,
          'source': _previewJdtlsPath.isNotEmpty ? 'managed' : 'missing',
          'canDownload': true,
          'defaultVersion': '1.43.0',
          'downloadLabel': 'Download jdtls 1.43',
        },
        <String, dynamic>{
          'id': 'gopls',
          'label': 'Go Language Server (gopls)',
          'configuredPath': '',
          'resolvedPath': _previewGoplsPath,
          'homeDir': _previewGoplsPath.isNotEmpty ? '/managed/mach/tools/bin' : '',
          'version': _previewGoplsPath.isNotEmpty ? 'latest' : '',
          'found': _previewGoplsPath.isNotEmpty,
          'source': _previewGoplsPath.isNotEmpty ? 'managed' : 'missing',
          'canDownload': true,
          'defaultVersion': 'latest',
          'downloadLabel': 'Install gopls',
        },
        <String, dynamic>{
          'id': 'dlv',
          'label': 'Go Debugger (Delve / dlv)',
          'configuredPath': '',
          'resolvedPath': _previewDlvPath,
          'homeDir': _previewDlvPath.isNotEmpty ? '/managed/mach/tools/bin' : '',
          'version': _previewDlvPath.isNotEmpty ? 'latest' : '',
          'found': _previewDlvPath.isNotEmpty,
          'source': _previewDlvPath.isNotEmpty ? 'managed' : 'missing',
          'canDownload': true,
          'defaultVersion': 'latest',
          'downloadLabel': 'Install Delve (dlv)',
        },
      ],
      'preferences': <String, dynamic>{
        'javaHome': _previewJavaHome,
        'gradlePath': _previewGradlePath,
        'mavenPath': _previewMavenPath,
        'goPath': _previewGoPath,
        'flutterPath': _previewFlutterPath,
      },
    };
  }

  Map<String, dynamic> _cloneAgentThread(Map<String, dynamic> src) {
    return jsonDecode(jsonEncode(src)) as Map<String, dynamic>;
  }
}

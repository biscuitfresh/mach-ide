// The fake machd binds a Unix domain socket, which dart:io supports only on
// Linux, macOS and Android.
@TestOn('!windows')
library;

import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:mach_desktop/src/rpc/daemon_client.dart';

/// Minimal newline-delimited JSON-RPC server mimicking `machd`: one request
/// at a time per connection, replies in order.
class _FakeDaemon {
  _FakeDaemon._(this._server, this.path);

  final ServerSocket _server;
  final String path;
  final List<Socket> conns = <Socket>[];
  int accepted = 0;
  Duration delay = Duration.zero;
  bool echoWrongId = false;

  static Future<_FakeDaemon> start(Directory dir) async {
    final String path = '${dir.path}/machd.sock';
    final ServerSocket server = await ServerSocket.bind(InternetAddress(path, type: InternetAddressType.unix), 0);
    final _FakeDaemon d = _FakeDaemon._(server, path);
    server.listen(d._serve);
    return d;
  }

  void _serve(Socket sock) {
    accepted++;
    conns.add(sock);
    Future<void> chain = Future<void>.value();
    sock
        .cast<List<int>>()
        .transform(utf8.decoder)
        .transform(const LineSplitter())
        .listen(
          (String line) {
            chain = chain.then((_) async {
              final Map<String, dynamic> req = jsonDecode(line) as Map<String, dynamic>;
              final Map<String, dynamic> call = req['params'] as Map<String, dynamic>;
              final String cmd = call['id'] as String;
              if (delay > Duration.zero) {
                await Future<void>.delayed(delay);
              }
              final Object? id = echoWrongId ? 999999 : req['id'];
              final Map<String, dynamic> reply;
              if (cmd == 'fail') {
                reply = <String, dynamic>{
                  'jsonrpc': '2.0',
                  'id': id,
                  'error': <String, dynamic>{'code': -32602, 'message': 'boom'},
                };
              } else if (cmd == 'big') {
                reply = <String, dynamic>{
                  'jsonrpc': '2.0',
                  'id': id,
                  'result': <String, dynamic>{'blob': 'x' * 200000},
                };
              } else {
                reply = <String, dynamic>{
                  'jsonrpc': '2.0',
                  'id': id,
                  'result': <String, dynamic>{'echo': cmd, 'params': call['params']},
                };
              }
              sock.add(utf8.encode('${jsonEncode(reply)}\n'));
            });
          },
          onError: (_) {},
          cancelOnError: true,
        );
  }

  Future<void> dropAllConnections() async {
    for (final Socket s in conns) {
      s.destroy();
    }
    conns.clear();
  }

  Future<void> close() async {
    await dropAllConnections();
    await _server.close();
  }
}

void main() {
  late Directory dir;
  late _FakeDaemon daemon;
  late UnixSocketEngineClient client;

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('machd_sock_test');
    daemon = await _FakeDaemon.start(dir);
    client = UnixSocketEngineClient(socketPath: daemon.path, isolateDecodeThreshold: 1024);
  });

  tearDown(() async {
    await client.close();
    await daemon.close();
    await dir.delete(recursive: true);
  });

  test('sequential commands reuse one persistent socket', () async {
    for (int i = 0; i < 20; i++) {
      final dynamic res = await client.dispatchCommand('doc.insert', <String, dynamic>{'n': i});
      expect(res['echo'], 'doc.insert');
      expect(res['params']['n'], i);
    }
    expect(client.connectCount, 1);
    expect(daemon.accepted, 1);
    expect(client.isConnectedToDaemon, isTrue);
  });

  test('concurrent commands use separate sockets and get their own replies', () async {
    daemon.delay = const Duration(milliseconds: 20);
    final List<dynamic> results = await Future.wait(<Future<dynamic>>[
      for (int i = 0; i < 3; i++) client.dispatchCommand('cmd$i', <String, dynamic>{'n': i}),
    ]);
    for (int i = 0; i < 3; i++) {
      expect(results[i]['echo'], 'cmd$i');
    }
    expect(client.connectCount, 3);
    // Idle sockets are reused afterwards rather than reconnecting.
    await client.dispatchCommand('again', <String, dynamic>{});
    expect(client.connectCount, 3);
  });

  test('error replies propagate and keep the socket usable', () async {
    await expectLater(client.dispatchCommand('fail', <String, dynamic>{}), throwsA(isA<StateError>()));
    final dynamic res = await client.dispatchCommand('ok', <String, dynamic>{});
    expect(res['echo'], 'ok');
    expect(client.connectCount, 1);
  });

  test('reconnects when the daemon drops an idle connection', () async {
    await client.dispatchCommand('first', <String, dynamic>{});
    await daemon.dropAllConnections();
    await Future<void>.delayed(const Duration(milliseconds: 50));
    final dynamic res = await client.dispatchCommand('second', <String, dynamic>{});
    expect(res['echo'], 'second');
    expect(client.connectCount, 2);
  });

  test('mismatched reply id is rejected and the socket is discarded', () async {
    daemon.echoWrongId = true;
    await expectLater(client.dispatchCommand('x', <String, dynamic>{}), throwsA(isA<StateError>()));
    daemon.echoWrongId = false;
    final dynamic res = await client.dispatchCommand('y', <String, dynamic>{});
    expect(res['echo'], 'y');
    expect(client.connectCount, 2);
  });

  test('large replies decode off the UI isolate', () async {
    final dynamic res = await client.dispatchCommand('big', <String, dynamic>{});
    expect((res['blob'] as String).length, 200000);
  });

  test('offline daemon reports not connected', () async {
    final UnixSocketEngineClient offline = UnixSocketEngineClient(socketPath: '${dir.path}/missing.sock');
    await expectLater(offline.dispatchCommand('x', <String, dynamic>{}), throwsA(anything));
    expect(offline.isConnectedToDaemon, isFalse);
    await offline.close();
  });
}

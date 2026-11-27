import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';

const native = MethodChannel('handuff/windows');

typedef Json = Map<String, dynamic>;

class HanduffClient {
  HanduffClient(this.executable);
  final String executable;
  final _daemons = <String, Future<WorkspaceDaemon>>{};

  Future<Json> settings({Json? patch, bool reset = false}) async {
    final process = await Process.start(executable, [
      'settings',
      '--json',
      if (patch != null) '--apply',
      if (reset) '--reset',
    ]);
    final output = process.stdout.transform(utf8.decoder).join();
    final errors = process.stderr.transform(utf8.decoder).join();
    try {
      if (patch != null) process.stdin.write(jsonEncode(patch));
      await process.stdin.close();
      final code = await process.exitCode.timeout(const Duration(seconds: 15));
      if (code != 0) throw StateError((await errors).trim());
      return jsonDecode(await output) as Json;
    } catch (_) {
      process.kill();
      rethrow;
    }
  }

  Future<WorkspaceDaemon> workspace(String directory) {
    final key = Directory(directory).absolute.path.toLowerCase();
    final existing = _daemons[key];
    if (existing != null) return existing;
    late final Future<WorkspaceDaemon> starting;
    void forget() {
      if (identical(_daemons[key], starting)) _daemons.remove(key);
    }

    starting = () async {
      try {
        return await WorkspaceDaemon.start(executable, directory, forget);
      } catch (_) {
        forget();
        rethrow;
      }
    }();
    _daemons[key] = starting;
    return starting;
  }

  Future<void> stopAll() async {
    final daemons = _daemons.values.toList();
    _daemons.clear();
    await Future.wait(
      daemons.map((start) async {
        try {
          await (await start).close();
        } catch (_) {
          // A failed startup already disposed its process.
        }
      }),
    );
  }

  Future<void> restartAll() async {
    final directories = <String>[];
    for (final pending in _daemons.values.toList()) {
      try {
        directories.add((await pending).directory);
      } catch (_) {
        // Startup failures are already reported to the requesting view.
      }
    }
    await stopAll();
    await Future.wait(directories.map(workspace));
  }
}

class WorkspaceDaemon {
  WorkspaceDaemon._(this.process, this.url, this.directory);

  final Process process;
  final Uri url;
  final String directory;
  final _http = HttpClient()
    ..connectionTimeout = const Duration(seconds: 5)
    ..findProxy = ((_) => 'DIRECT');
  final _events = StreamController<void>.broadcast();
  bool _closed = false;

  Stream<void> get changes => _events.stream;

  static Future<WorkspaceDaemon> start(
    String executable,
    String directory,
    void Function() ended,
  ) async {
    final process = await Process.start(executable, [
      'serve',
      '--port',
      '0',
    ], workingDirectory: directory);
    final address = Completer<Uri>();
    // Attach an error listener before any awaited native calls.
    unawaited(address.future.then<void>((_) {}, onError: (Object _) {}));
    final output = process.stdout
        .transform(utf8.decoder)
        .transform(const LineSplitter())
        .listen(
          (line) {
            final match = RegExp(r'http://127\.0\.0\.1:[0-9]+/')
                .firstMatch(line);
            if (!address.isCompleted && match != null) {
              address.complete(Uri.parse(match.group(0)!));
            }
          },
          onDone: () {
            if (!address.isCompleted) {
              address.completeError(
                StateError(
                  'Handuff exited before reporting its loopback address.',
                ),
              );
            }
          },
        );
    final errors = process.stderr.drain<void>();
    WorkspaceDaemon? daemon;
    try {
      final owned = await native.invokeMethod<bool>('ownProcess', process.pid);
      if (owned != true) {
        throw StateError('Windows could not supervise the Handuff daemon.');
      }
      daemon = WorkspaceDaemon._(
        process,
        await address.future.timeout(const Duration(seconds: 8)),
        directory,
      );
      final health = await daemon.request('/health');
      final resolved = health['workspace'] as String;
      if (Directory(resolved).absolute.path.toLowerCase() !=
          Directory(directory).absolute.path.toLowerCase()) {
        throw StateError('The daemon reported a different workspace.');
      }
      final instance = daemon;
      unawaited(
        process.exitCode.then((_) async {
          ended();
          await output.cancel();
          await errors;
          await instance._dispose();
        }),
      );
      unawaited(daemon._watch());
      return daemon;
    } catch (_) {
      process.kill();
      await output.cancel();
      await daemon?._dispose();
      rethrow;
    }
  }

  Future<Json> request(String path, {Json? body}) async {
    final req = await _http.openUrl(
      body == null ? 'GET' : 'POST',
      url.resolve(path),
    );
    if (body != null) {
      req.headers.contentType = ContentType.json;
      req.write(jsonEncode(body));
    }
    final response = await req.close().timeout(
      const Duration(seconds: 20),
      onTimeout: () {
        req.abort();
        throw TimeoutException('Handuff did not respond in time.');
      },
    );
    final data = jsonDecode(
      await response
          .transform(utf8.decoder)
          .join()
          .timeout(const Duration(seconds: 20)),
    ) as Json;
    if (response.statusCode != 200) {
      throw StateError(data['error'] as String? ?? 'Handuff request failed.');
    }
    return data;
  }

  Future<Json> handoff(String source, Json options) async {
    final status = await request('/api/status');
    if ((status['active_session'] as Json?)?['harness'] != source) {
      throw StateError(
        'The linked agent is not active in this workspace. Check the linked window and try again.',
      );
    }
    final brief = await request('/api/handoff', body: options);
    if (brief['source_harness'] != source) {
      throw StateError(
        'The active agent changed before the handoff was ready. Try again.',
      );
    }
    return brief;
  }

  Future<void> _watch() async {
    while (!_closed) {
      try {
        final request = await _http.getUrl(url.resolve('/api/events'));
        final response = await request.close();
        if (response.statusCode == 200) {
          await for (final line
              in response
                  .transform(utf8.decoder)
                  .transform(const LineSplitter())) {
            if (line.startsWith('data: ') && !_closed) _events.add(null);
          }
        } else {
          await response.drain<void>();
        }
      } catch (_) {
        // Retry a disconnected stream while the daemon is alive.
      }
      if (!_closed) await Future<void>.delayed(const Duration(seconds: 2));
    }
  }

  Future<void> _dispose() async {
    if (_closed) return;
    _closed = true;
    _http.close(force: true);
    await _events.close();
  }

  Future<void> close() async {
    await _dispose();
    process.kill();
    await process.exitCode;
  }
}

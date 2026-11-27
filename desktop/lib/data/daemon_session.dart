import 'dart:async';
import 'dart:convert';
import 'dart:io';

import '../model/companion_models.dart';
import 'handuff_repository.dart';
import 'wire_codec.dart';

typedef ProcessSupervisor = Future<bool> Function(int pid);

class DaemonSession implements WorkspaceSession {
  DaemonSession._(this.process, this.url, this.directory);

  final Process process;
  final Uri url;
  final String directory;
  final _http = HttpClient()
    ..connectionTimeout = const Duration(seconds: 5)
    ..findProxy = ((_) => 'DIRECT');
  final _events = StreamController<void>.broadcast();
  bool _closed = false;

  @override
  Stream<void> get changes => _events.stream;

  static Future<DaemonSession> start(
    String executable,
    String directory,
    ProcessSupervisor superviseProcess,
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
    DaemonSession? daemon;
    try {
      final owned = await superviseProcess(process.pid);
      if (!owned) {
        throw StateError('Windows could not supervise the Handuff daemon.');
      }
      daemon = DaemonSession._(
        process,
        await address.future.timeout(const Duration(seconds: 8)),
        directory,
      );
      final health = await daemon._request('/health');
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

  Future<Json> _request(String path, {Json? body}) async {
    final req = await _http.openUrl(
      body == null ? 'GET' : 'POST',
      url.resolve(path),
    );
    req.followRedirects = false;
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

  @override
  Future<WorkspaceStatus> status() async {
    final data = await _request('/api/status');
    return decodeWorkspaceStatus(data);
  }

  @override
  Future<Handoff> handoff(Agent source, HandoffOptions options) async {
    final snapshot = await status();
    if (snapshot.active != source) {
      throw StateError(
        'The linked agent is not active in this workspace. Check the linked window and try again.',
      );
    }
    final brief = await _request(
      '/api/handoff',
      body: {
        'target_agent': options.target.name,
        'workflow': options.workflow.id,
        'include_diff': options.includeDiff,
      },
    );
    if (Agent.parse(brief['source_harness']) != source) {
      throw StateError(
        'The active agent changed before the handoff was ready. Try again.',
      );
    }
    return Handoff(
      markdown: brief['brief_markdown'] as String,
      target: brief['target_agent'] as String,
    );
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

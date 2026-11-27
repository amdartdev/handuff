import 'dart:convert';
import 'dart:io';

import '../model/companion_models.dart';
import 'daemon_session.dart';
import 'handuff_repository.dart';
import 'wire_codec.dart';

class LocalHanduffRepository implements HanduffRepository {
  LocalHanduffRepository(this.executable, this._superviseProcess);
  final String executable;
  final ProcessSupervisor _superviseProcess;
  bool _closed = false;
  final _daemons = <String, Future<DaemonSession>>{};

  @override
  Future<Preferences> readPreferences() => _settings();

  @override
  Future<Preferences> updatePreference(PreferenceUpdate update) {
    final (key, value) = switch (update.field) {
      Preference.target => ('target_agent', (update.value as Agent?)?.name),
      Preference.workflow => ('workflow', (update.value as Workflow?)?.id),
      Preference.includeDiff => ('include_diff', update.value),
      Preference.recordUsage => ('record_usage', update.value),
    };
    return _settings(patch: {key: value});
  }

  @override
  Future<Preferences> resetPreferences() => _settings(reset: true);

  Future<Preferences> _settings({Json? patch, bool reset = false}) async {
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
      final data = jsonDecode(await output) as Json;
      return Preferences(
        target: Agent.parse(data['target_agent']),
        workflow: Workflow.parse(data['workflow']),
        includeDiff: data['include_diff'] as bool?,
        recordUsage: data['record_usage'] as bool?,
      );
    } catch (_) {
      process.kill();
      rethrow;
    }
  }

  @override
  Future<WorkspaceSession> workspace(String directory) {
    if (_closed) return Future.error(StateError('Handuff is shutting down.'));
    final key = Directory(directory).absolute.path.toLowerCase();
    final existing = _daemons[key];
    if (existing != null) return existing;
    late final Future<DaemonSession> starting;
    void forget() {
      if (identical(_daemons[key], starting)) _daemons.remove(key);
    }

    starting = () async {
      try {
        return await DaemonSession.start(
          executable,
          directory,
          _superviseProcess,
          forget,
        );
      } catch (_) {
        forget();
        rethrow;
      }
    }();
    _daemons[key] = starting;
    return starting;
  }

  Future<void> _stopAll() async {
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

  @override
  Future<void> restartWorkspaces() async {
    final directories = <String>[];
    for (final pending in _daemons.values.toList()) {
      try {
        directories.add((await pending).directory);
      } catch (_) {
        // Startup failures are already reported to the requesting view.
      }
    }
    await _stopAll();
    if (_closed) return;
    await Future.wait(directories.map(workspace));
  }

  @override
  Future<void> close() async {
    _closed = true;
    await _stopAll();
  }
}

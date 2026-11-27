import 'dart:async';

import 'package:handuff_desktop/data/handuff_repository.dart';
import 'package:handuff_desktop/model/companion_models.dart';
import 'package:handuff_desktop/platform/desktop_platform.dart';

class TestRepository implements HanduffRepository {
  final session = TestSession();
  Preferences preferences = const Preferences();
  int restarts = 0;
  bool closed = false;

  @override
  Future<Preferences> readPreferences() async => preferences;
  @override
  Future<Preferences> resetPreferences() async =>
      preferences = const Preferences();
  @override
  Future<Preferences> updatePreference(PreferenceUpdate update) async {
    final saved = preferences;
    return preferences = Preferences(
      target: update.field == Preference.target
          ? update.value as Agent?
          : saved.target,
      workflow: update.field == Preference.workflow
          ? update.value as Workflow?
          : saved.workflow,
      includeDiff: update.field == Preference.includeDiff
          ? update.value as bool?
          : saved.includeDiff,
      recordUsage: update.field == Preference.recordUsage
          ? update.value as bool
          : saved.recordUsage,
    );
  }

  @override
  Future<WorkspaceSession> workspace(String directory) async => session;
  @override
  Future<void> restartWorkspaces() async => restarts++;
  @override
  Future<void> close() async => closed = true;
}

class TestSession implements WorkspaceSession {
  final events = StreamController<void>.broadcast();
  HandoffOptions? requested;
  Agent? requestedSource;
  Completer<Handoff>? pending;
  Object? error;

  @override
  Stream<void> get changes => events.stream;
  @override
  Future<WorkspaceStatus> status() async =>
      WorkspaceStatus(active: Agent.codex);
  @override
  Future<Handoff> handoff(Agent source, HandoffOptions options) async {
    requested = options;
    requestedSource = source;
    if (error case final failure?) throw failure;
    if (pending case final response?) return response.future;
    return Handoff(markdown: 'Fixture brief', target: options.target.name);
  }
}

class TestPlatform implements DesktopPlatform {
  static const window = AgentWindow(
    handle: 5,
    processId: 6,
    title: 'Workspace',
    agent: Agent.codex,
  );
  final notifications = <String>[];
  final messages = StreamController<DesktopEvent>.broadcast();
  final String folder;
  bool overlay = false, quitRequested = false;
  String? clipboard;
  TestPlatform(this.folder);

  @override
  Stream<DesktopEvent> get events => messages.stream;
  @override
  Future<List<AgentWindow>> listWindows() async => [window];
  @override
  Future<bool> restoreFloatingCompanion() async => overlay;
  @override
  Future<void> setFloatingCompanion(bool enabled) async => overlay = enabled;
  @override
  Future<String?> chooseFolder() async => folder;
  @override
  Future<int> linkWindow(AgentWindow window, String directory) async => 7;
  @override
  Future<void> copy(String text) async => clipboard = text;
  @override
  Future<void> notify(String message) async => notifications.add(message);
  @override
  Future<void> quit() async => quitRequested = true;
  @override
  Future<void> close() async {}
}

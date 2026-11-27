import 'dart:async';

import 'package:flutter/foundation.dart';

import '../data/handuff_repository.dart';
import '../model/companion_models.dart';
import '../platform/desktop_platform.dart';

enum CompanionSection { handoff, quota, settings }

class CompanionViewModel extends ChangeNotifier {
  CompanionViewModel(this._repository, this._platform);

  final HanduffRepository _repository;
  final DesktopPlatform _platform;
  final _links = <int, WindowLink>{};
  StreamSubscription<DesktopEvent>? _nativeEvents;
  StreamSubscription<void>? _workspaceEvents;
  WorkspaceStatus? _status;
  Preferences _preferences = const Preferences();
  List<AgentWindow> _windows = const [];
  WindowLink? _selected;
  AgentWindow? _candidate;
  String? _folder;
  Agent? _targetOverride;
  Workflow? _workflowOverride;
  bool? _diffOverride;
  String _brief = '', _feedback = '';
  bool _overlay = false,
      _paused = false,
      _busy = false,
      _quitting = false,
      _disposed = false;
  int _selectionVersion = 0;
  CompanionSection _section = CompanionSection.handoff;

  List<WindowLink> get links => List.unmodifiable(_links.values);
  List<AgentWindow> get windows => _windows;
  WindowLink? get selected => _selected;
  AgentWindow? get candidate => _candidate;
  String? get folder => _folder;
  Preferences get preferences => _preferences;
  Agent? get target =>
      _targetOverride ?? _preferences.target ?? _selected?.agent.alternate;
  Workflow get workflow =>
      _workflowOverride ?? _preferences.workflow ?? Workflow.general;
  bool get includeDiff => _diffOverride ?? _preferences.includeDiff ?? true;
  String get brief => _brief;
  String get feedback => _feedback;
  bool get overlay => _overlay;
  bool get paused => _paused;
  bool get busy => _busy || _quitting;
  CompanionSection get section => _section;
  List<QuotaWindow> get quota => _status?.quota[_selected?.agent] ?? const [];

  Future<void> initialize() {
    _nativeEvents ??= _platform.events.listen(_onDesktopEvent);
    return _run(() async {
      _overlay = await _platform.restoreFloatingCompanion();
      _preferences = await _repository.readPreferences();
      await _refreshWindows();
    });
  }

  Future<void> _run(
    Future<void> Function() operation, {
    bool notify = false,
  }) async {
    if (busy || _disposed) return;
    _busy = true;
    _feedback = '';
    _publish();
    try {
      await operation();
    } catch (error) {
      _feedback = error is StateError ? error.message : error.toString();
      if (notify && !_disposed && !_quitting) {
        try {
          await _platform.notify(_feedback);
        } catch (_) {
          // Feedback is still available in the main window.
        }
      }
    } finally {
      _busy = false;
      _publish();
    }
  }

  void _publish() {
    if (!_disposed) notifyListeners();
  }

  Future<void> _onDesktopEvent(DesktopEvent event) async {
    if (_disposed || _quitting) return;
    switch (event) {
      case QuitRequested():
        _quitting = true;
        _selectionVersion++;
        try {
          await _workspaceEvents?.cancel();
          await _repository.close();
        } finally {
          await _platform.quit();
        }
      case PauseChanged(:final paused):
        _paused = paused;
        _publish();
      case WindowUnlinked(:final id):
        _links.remove(id);
        if (_selected?.id == id) {
          _selected = null;
          _status = null;
          _brief = '';
          _selectionVersion++;
          await _workspaceEvents?.cancel();
        }
        _publish();
      case LinkActionRequested(:final id, :final action):
        final link = _links[id];
        if (link == null) return;
        if (action == LinkAction.copy) {
          await _run(() => _quickCopy(link), notify: true);
        } else {
          await _run(() async {
            _section = action == LinkAction.quota
                ? CompanionSection.quota
                : CompanionSection.handoff;
            await _select(link);
            if (action == LinkAction.preview && _selected?.id == id) {
              await _generate();
            }
          });
        }
    }
  }

  void showSection(CompanionSection value) {
    _section = value;
    _publish();
  }

  void selectCandidate(AgentWindow? value) {
    _candidate = value;
    _publish();
  }

  void changeTarget(Agent? value) {
    _targetOverride = value;
    _invalidateBrief();
  }

  void changeWorkflow(Workflow? value) {
    _workflowOverride = value;
    _invalidateBrief();
  }

  void changeDiff(bool? value) {
    _diffOverride = value;
    _invalidateBrief();
  }

  void _invalidateBrief() {
    _brief = '';
    _publish();
  }

  Future<void> findWindows() => _run(_refreshWindows);
  Future<void> _refreshWindows() async {
    _windows = List.unmodifiable(await _platform.listWindows());
    _candidate = null;
  }

  Future<void> chooseFolder() => _run(() async {
    final folder = await _platform.chooseFolder();
    if (folder != null) _folder = folder;
  });

  Future<void> linkWindow() => _run(() async {
    final window = _candidate;
    final folder = _folder;
    if (window == null || folder == null) return;
    final id = await _platform.linkWindow(window, folder);
    final link = WindowLink(id, window, folder);
    _links[id] = link;
    await _select(link);
  });

  Future<void> selectLink(int? id) => _run(() async {
    final link = _links[id];
    if (link != null) await _select(link);
  });

  Future<void> refreshQuota() => _run(() async {
    if (_selected case final link?) await _select(link, resetChoices: false);
  });

  bool _current(int version) =>
      !_disposed && !_quitting && version == _selectionVersion;

  Future<void> _select(WindowLink link, {bool resetChoices = true}) async {
    final version = ++_selectionVersion;
    await _workspaceEvents?.cancel();
    if (!_current(version) || !_links.containsKey(link.id)) return;
    _selected = link;
    _status = null;
    _brief = '';
    if (resetChoices) {
      _targetOverride = null;
      _workflowOverride = null;
      _diffOverride = null;
    }
    _publish();
    final session = await _repository.workspace(link.workspace);
    if (!_current(version)) return;
    var refreshing = false;
    Future<void> refresh() async {
      if (refreshing || !_current(version)) return;
      refreshing = true;
      try {
        final status = await session.status();
        if (_current(version)) {
          _status = status;
          _publish();
        }
      } finally {
        refreshing = false;
      }
    }

    _workspaceEvents = session.changes.listen((_) {
      unawaited(
        refresh().catchError((Object error) {
          if (_current(version)) {
            _feedback = error.toString();
            _publish();
          }
        }),
      );
    });
    await refresh();
  }

  Future<void> generate() => _run(_generate);
  Future<void> _generate() async {
    final link = _selected;
    if (link == null) return;
    final version = _selectionVersion;
    _brief = '';
    _preferences = await _repository.readPreferences();
    if (!_current(version)) return;
    final session = await _repository.workspace(link.workspace);
    final handoff = await session.handoff(
      link.agent,
      HandoffOptions(
        target: target ?? link.agent.alternate,
        workflow: workflow,
        includeDiff: includeDiff,
      ),
    );
    if (_current(version)) _brief = handoff.markdown;
  }

  Future<void> copyPreview() => _run(() async {
    if (_brief.isEmpty) return;
    await _platform.copy(_brief);
    _feedback = 'Handoff copied.';
  });

  Future<void> quickCopy() => _run(() async {
    if (_selected case final link?) await _quickCopy(link);
  }, notify: true);

  Future<void> _quickCopy(WindowLink link) async {
    final defaults = await _repository.readPreferences();
    final target = defaults.target;
    final session = await _repository.workspace(link.workspace);
    final handoff = await session.handoff(
      link.agent,
      HandoffOptions(
        target: target == null || target == link.agent
            ? link.agent.alternate
            : target,
        workflow: defaults.workflow ?? Workflow.general,
        includeDiff: defaults.includeDiff ?? false,
      ),
    );
    if (_quitting || _disposed || !_links.containsKey(link.id)) return;
    await _platform.copy(handoff.markdown);
    final name = Agent.parse(handoff.target)?.label ?? handoff.target;
    await _platform.notify('Handoff copied for $name.');
  }

  Future<void> setOverlay(bool enabled) => _run(() async {
    await _platform.setFloatingCompanion(enabled);
    _overlay = enabled;
    _paused = false;
  });

  Future<void> updatePreference(PreferenceUpdate update) =>
      _run(() => _savePreferences(() => _repository.updatePreference(update)));
  Future<void> resetPreferences() =>
      _run(() => _savePreferences(_repository.resetPreferences, reset: true));

  Future<void> _savePreferences(
    Future<Preferences> Function() save, {
    bool reset = false,
  }) async {
    final before = _preferences;
    final after = await save();
    _preferences = after;
    _brief = '';
    if ((before.recordUsage ?? false) != (after.recordUsage ?? false)) {
      _selectionVersion++;
      await _workspaceEvents?.cancel();
      await _repository.restartWorkspaces();
    }
    if (_selected case final link?) await _select(link);
    _feedback = reset ? 'Defaults restored.' : 'Settings saved.';
  }

  @override
  void dispose() {
    _disposed = true;
    unawaited(_nativeEvents?.cancel());
    unawaited(_workspaceEvents?.cancel());
    unawaited(_repository.close());
    unawaited(_platform.close());
    super.dispose();
  }
}

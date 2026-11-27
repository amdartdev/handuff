import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:handuff_desktop/model/companion_models.dart';
import 'package:handuff_desktop/platform/desktop_platform.dart';
import 'package:handuff_desktop/ui/companion_view_model.dart';

import 'test_fakes.dart';

void main() {
  late TestPlatform platform;
  late TestRepository repository;
  late CompanionViewModel model;

  setUp(() async {
    platform = TestPlatform(Directory.current.path);
    repository = TestRepository();
    model = CompanionViewModel(repository, platform);
    await model.initialize();
    await model.chooseFolder();
    model.selectCandidate(TestPlatform.window);
    await model.linkWindow();
  });

  tearDown(() async {
    model.dispose();
    await platform.messages.close();
    await repository.session.events.close();
  });

  test(
    'preview honors manual choices and loads fresh remaining defaults',
    () async {
      model.changeTarget(Agent.claude);
      repository.preferences = const Preferences(
        target: Agent.cursor,
        workflow: Workflow.review,
        includeDiff: false,
      );
      await model.generate();
      final options = repository.session.requested!;
      expect(options.target, Agent.claude);
      expect(options.workflow, Workflow.review);
      expect(options.includeDiff, false);
      expect(model.brief, 'Fixture brief');
    },
  );

  test(
    'quick copy avoids self-handoff and preserves clipboard on failure',
    () async {
      repository.preferences = const Preferences(
        target: Agent.codex,
        workflow: Workflow.investigate,
      );
      await model.quickCopy();
      expect(repository.session.requestedSource, Agent.codex);
      expect(repository.session.requested!.target, Agent.antigravity);
      expect(repository.session.requested!.includeDiff, false);
      expect(platform.clipboard, 'Fixture brief');
      repository.session.error = StateError('Agent changed.');
      platform.clipboard = 'Existing clipboard';
      await model.quickCopy();
      expect(platform.clipboard, 'Existing clipboard');
      expect(platform.notifications.last, 'Agent changed.');
    },
  );

  test('an unlinked window invalidates an in-flight preview', () async {
    final pending = repository.session.pending = Completer<Handoff>();
    final command = model.generate();
    await Future<void>.delayed(Duration.zero);
    platform.messages.add(const WindowUnlinked(7));
    await Future<void>.delayed(Duration.zero);
    pending.complete(const Handoff(markdown: 'Stale brief', target: 'cursor'));
    await command;
    expect(model.selected, isNull);
    expect(model.brief, isEmpty);
  });

  test(
    'changing recording restarts workspaces and quit closes resources',
    () async {
      await model.updatePreference(const PreferenceUpdate.recordUsage(true));
      expect(repository.restarts, 1);
      expect(model.selected?.id, 7);
      await model.updatePreference(
        const PreferenceUpdate.workflow(Workflow.review),
      );
      expect(repository.restarts, 1);
      platform.messages.add(const QuitRequested());
      await Future<void>.delayed(Duration.zero);
      expect(repository.closed, true);
      expect(platform.quitRequested, true);
    },
  );
}

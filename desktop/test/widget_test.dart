import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:handuff_desktop/ui/companion_app.dart';
import 'package:handuff_desktop/ui/companion_view_model.dart';

import 'test_fakes.dart';

void main() {
  testWidgets('compact layout keeps linking and preview accessible', (
    tester,
  ) async {
    await tester.binding.setSurfaceSize(const Size(650, 650));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    final repository = TestRepository();
    final platform = TestPlatform('.');
    addTearDown(platform.messages.close);
    addTearDown(repository.session.events.close);
    final model = CompanionViewModel(repository, platform);
    await tester.pumpWidget(CompanionApp(viewModel: model));
    await tester.pumpAndSettle();
    expect(find.byType(NavigationBar), findsOneWidget);
    expect(find.text('Link an agent window'), findsOneWidget);
    await model.chooseFolder();
    model.selectCandidate(TestPlatform.window);
    await model.linkWindow();
    await tester.pumpAndSettle();
    expect(find.text('Linked workspace'), findsOneWidget);
    expect(find.text('Link another window'), findsOneWidget);
    expect(find.text('Window to link'), findsNothing);
    await model.generate();
    await tester.pumpAndSettle();
    expect(find.text('Fixture brief'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Settings and reset flow through injected dependencies', (
    tester,
  ) async {
    final repository = TestRepository();
    final platform = TestPlatform('.');
    addTearDown(platform.messages.close);
    addTearDown(repository.session.events.close);
    await tester.pumpWidget(
      CompanionApp(viewModel: CompanionViewModel(repository, platform)),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Settings'));
    await tester.pumpAndSettle();
    final recording = find.widgetWithText(
      SwitchListTile,
      'Record usage history',
    );
    await tester.ensureVisible(recording);
    await tester.tap(recording);
    await tester.pumpAndSettle();
    expect(repository.preferences.recordUsage, true);
    expect(repository.restarts, 1);
    await tester.ensureVisible(find.text('Reset Handuff defaults'));
    await tester.tap(find.text('Reset Handuff defaults'));
    await tester.pumpAndSettle();
    expect(repository.preferences.recordUsage, isNull);
    expect(find.text('Defaults restored.'), findsOneWidget);
  });
}

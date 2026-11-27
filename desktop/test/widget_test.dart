import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:handuff_desktop/ui/companion_app.dart';
import 'package:handuff_desktop/ui/companion_view_model.dart';

import 'test_fakes.dart';

void main() {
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
    await tester.tap(
      find.widgetWithText(SwitchListTile, 'Record usage history'),
    );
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

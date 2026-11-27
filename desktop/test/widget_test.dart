import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:handuff_desktop/handuff_client.dart';
import 'package:handuff_desktop/main.dart';

class MemoryClient extends HanduffClient {
  MemoryClient() : super('test');
  Json saved = {};
  @override
  Future<Json> settings({Json? patch, bool reset = false}) async {
    if (reset) saved.clear();
    if (patch != null) saved.addAll(patch);
    return Map.of(saved);
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('Settings persist choices through the backend client and reset', (
    tester,
  ) async {
    final client = MemoryClient();
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(
      native,
      (call) async => switch (call.method) {
        'savedEnabled' => false,
        'windows' => <Object>[],
        _ => null,
      },
    );
    await tester.pumpWidget(HanduffApp(client: client));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Settings'));
    await tester.pumpAndSettle();
    await tester.tap(
      find.widgetWithText(SwitchListTile, 'Record usage history'),
    );
    await tester.pumpAndSettle();
    expect(client.saved['record_usage'], true);
    await tester.ensureVisible(find.text('Reset Handuff defaults'));
    await tester.tap(find.text('Reset Handuff defaults'));
    await tester.pumpAndSettle();
    expect(client.saved, isEmpty);
    expect(find.text('Defaults restored.'), findsOneWidget);
    messenger.setMockMethodCallHandler(native, null);
  });
}

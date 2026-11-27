import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:handuff_desktop/model/companion_models.dart';
import 'package:handuff_desktop/platform/desktop_platform.dart';
import 'package:handuff_desktop/platform/windows_platform.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const channel = MethodChannel('handuff/test-windows');

  test(
    'native adapter converts supported windows and emits typed events',
    () async {
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(
        channel,
        (call) async => switch (call.method) {
          'windows' => [
            {'handle': 4, 'pid': 12, 'title': 'Fixture', 'agent': 'cursor'},
            {'handle': 8, 'pid': 20, 'title': 'Other', 'agent': 'unknown'},
          ],
          'savedEnabled' => true,
          _ => null,
        },
      );
      final platform = WindowsPlatform(channel);
      addTearDown(() async {
        await platform.close();
        messenger.setMockMethodCallHandler(channel, null);
      });

      expect(await platform.restoreFloatingCompanion(), true);
      final window = (await platform.listWindows()).single;
      expect(window.agent, Agent.cursor);
      expect(window.handle, 4);
      final event = platform.events.first;
      await messenger.handlePlatformMessage(
        channel.name,
        const StandardMethodCodec().encodeMethodCall(
          const MethodCall('action', {'id': 8, 'action': 'quota'}),
        ),
        (_) {},
      );
      expect(
        await event,
        isA<LinkActionRequested>()
            .having((event) => event.id, 'link id', 8)
            .having((event) => event.action, 'action', LinkAction.quota),
      );
    },
  );
}

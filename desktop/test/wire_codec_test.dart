import 'package:flutter_test/flutter_test.dart';
import 'package:handuff_desktop/data/wire_codec.dart';
import 'package:handuff_desktop/model/companion_models.dart';

void main() {
  test('status decoding keeps observed zero and ignores unknown agents', () {
    final status = decodeWorkspaceStatus({
      'active_session': {'harness': 'codex'},
      'agents': [
        {'harness': 'future_agent', 'usage_limits': []},
        {
          'harness': 'codex',
          'usage_limits': [
            {
              'bucket': 'primary',
              'window': 'hour',
              'used_percent': 0,
              'observed_at': '2026-11-27T00:00:00Z',
              'resets_at': '2026-11-27T01:00:00Z',
            },
            {
              'bucket': 'invalid',
              'window': 'hour',
              'used_percent': 50,
              'observed_at': 'invalid',
            },
          ],
        },
      ],
    });
    expect(status.active, Agent.codex);
    expect(status.quota.keys, [Agent.codex]);
    final quota = status.quota[Agent.codex]!.single;
    expect(quota.percent, 0);
    expect(quota.expiredAt(DateTime.utc(2026, 11, 27, 2)), true);
    expect(() => status.quota[Agent.codex]!.clear(), throwsUnsupportedError);
  });

  test('an absent active session and missing quota are valid', () {
    final status = decodeWorkspaceStatus({});
    expect(status.active, isNull);
    expect(status.quota, isEmpty);
  });
}

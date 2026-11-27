import '../model/companion_models.dart';

typedef Json = Map<String, dynamic>;

WorkspaceStatus decodeWorkspaceStatus(Json data) {
  final active = data['active_session'];
  final groups = <Agent, List<QuotaWindow>>{};
  for (final row in data['agents'] as List? ?? const []) {
    if (row case {
      'harness': final String id,
      'usage_limits': final List limits,
    }) {
      final agent = Agent.parse(id);
      if (agent == null) continue;
      groups[agent] = [
        for (final limit in limits)
          if (limit case {
            'bucket': final String bucket,
            'window': final String window,
            'used_percent': final num percent,
            'observed_at': final String observed,
          })
            if (DateTime.tryParse(observed) case final date?)
              QuotaWindow(
                bucket: bucket,
                window: window,
                percent: percent,
                observedAt: date,
                resetsAt: limit['resets_at'] is String
                    ? DateTime.tryParse(limit['resets_at'] as String)
                    : null,
              ),
      ];
    }
  }
  return WorkspaceStatus(
    active: Agent.parse(active is Map ? active['harness'] : null),
    quota: groups,
  );
}

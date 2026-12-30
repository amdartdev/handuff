enum Agent {
  antigravity('Antigravity'),
  claude('Claude Code'),
  codex('Codex'),
  copilot('GitHub Copilot'),
  cursor('Cursor'),
  geminiCli('Gemini CLI', 'gemini-cli'),
  opencode('OpenCode');

  const Agent(this.label, [this._identifier]);
  final String label;
  final String? _identifier;
  String get id => _identifier ?? name;

  Agent get alternate => switch (this) {
    antigravity => codex,
    codex => antigravity,
    claude => cursor,
    cursor => claude,
    copilot => claude,
    geminiCli => codex,
    opencode => claude,
  };

  static Agent? parse(Object? value) {
    for (final agent in values) {
      if (agent.id == value) return agent;
    }
    return null;
  }
}

enum Workflow {
  general('General handoff'),
  continueWork('Continue implementation', 'continue'),
  review('Review changes'),
  investigate('Investigate a failure');

  const Workflow(this.label, [this._identifier]);
  final String label;
  final String? _identifier;
  String get id => _identifier ?? name;

  static Workflow? parse(Object? value) {
    for (final workflow in values) {
      if (workflow.id == value) return workflow;
    }
    return null;
  }
}

class Preferences {
  const Preferences({
    this.target,
    this.workflow,
    this.includeDiff,
    this.recordUsage,
  });
  final Agent? target;
  final Workflow? workflow;
  final bool? includeDiff, recordUsage;
}

enum Preference { target, workflow, includeDiff, recordUsage }

class PreferenceUpdate {
  const PreferenceUpdate.target(Agent? this.value) : field = Preference.target;
  const PreferenceUpdate.workflow(Workflow? this.value)
    : field = Preference.workflow;
  const PreferenceUpdate.includeDiff(bool? this.value)
    : field = Preference.includeDiff;
  const PreferenceUpdate.recordUsage(bool this.value)
    : field = Preference.recordUsage;
  final Preference field;
  final Object? value;
}

class AgentWindow {
  const AgentWindow({
    required this.handle,
    required this.processId,
    required this.title,
    required this.agent,
  });
  final int handle, processId;
  final String title;
  final Agent agent;
}

class WindowLink {
  const WindowLink(this.id, this.window, this.workspace);
  final int id;
  final AgentWindow window;
  final String workspace;
  Agent get agent => window.agent;
  String get title => window.title;
}

class HandoffOptions {
  const HandoffOptions({
    required this.target,
    required this.workflow,
    required this.includeDiff,
  });
  final Agent target;
  final Workflow workflow;
  final bool includeDiff;
}

class Handoff {
  const Handoff({required this.markdown, required this.target});
  final String markdown;
  final String target;
}

class QuotaWindow {
  const QuotaWindow({
    required this.bucket,
    required this.window,
    required this.percent,
    required this.observedAt,
    this.resetsAt,
  });
  final String bucket, window;
  final num percent;
  final DateTime observedAt;
  final DateTime? resetsAt;

  bool expiredAt(DateTime now) => resetsAt?.isBefore(now) ?? false;
}

class WorkspaceStatus {
  WorkspaceStatus({this.active, Map<Agent, List<QuotaWindow>> quota = const {}})
    : quota = Map<Agent, List<QuotaWindow>>.unmodifiable({
        for (final entry in quota.entries)
          entry.key: List<QuotaWindow>.unmodifiable(entry.value),
      });
  final Agent? active;
  final Map<Agent, List<QuotaWindow>> quota;
}

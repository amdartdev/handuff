import 'package:flutter/material.dart';

import '../model/companion_models.dart';
import 'companion_view_model.dart';

class CompanionView extends StatelessWidget {
  const CompanionView({super.key, required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: model,
    builder: (context, _) => Scaffold(
      appBar: AppBar(
        title: const Text('Handuff'),
        backgroundColor: Colors.white,
        actions: [
          Padding(
            padding: const EdgeInsets.only(right: 22),
            child: Center(
              child: Text(
                model.overlay && !model.paused
                    ? 'Floating companion on'
                    : 'Floating companion off',
              ),
            ),
          ),
        ],
      ),
      body: Row(
        children: [
          NavigationRail(
            selectedIndex: model.section.index,
            onDestinationSelected: (index) =>
                model.showSection(CompanionSection.values[index]),
            labelType: NavigationRailLabelType.all,
            destinations: const [
              NavigationRailDestination(
                icon: Icon(Icons.swap_horiz),
                label: Text('Handoff'),
              ),
              NavigationRailDestination(
                icon: Icon(Icons.speed),
                label: Text('Quota'),
              ),
              NavigationRailDestination(
                icon: Icon(Icons.settings_outlined),
                label: Text('Settings'),
              ),
            ],
          ),
          const VerticalDivider(width: 1),
          Expanded(
            child: SingleChildScrollView(
              key: PageStorageKey(model.section),
              padding: const EdgeInsets.all(28),
              child: Align(
                alignment: Alignment.topCenter,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 920),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Text(
                        switch (model.section) {
                          CompanionSection.handoff => 'Workspace handoff',
                          CompanionSection.quota => 'Workspace quota',
                          CompanionSection.settings => 'Settings',
                        },
                        style: Theme.of(context).textTheme.headlineMedium
                            ?.copyWith(fontWeight: FontWeight.w700),
                      ),
                      const SizedBox(height: 16),
                      if (model.busy) const LinearProgressIndicator(),
                      if (model.feedback.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.symmetric(vertical: 12),
                          child: Semantics(
                            liveRegion: true,
                            child: SelectableText(model.feedback),
                          ),
                        ),
                      if (model.section == CompanionSection.settings)
                        SettingsPanel(model: model)
                      else ...[
                        _WorkspacePanel(model: model),
                        const SizedBox(height: 16),
                        if (model.section == CompanionSection.handoff)
                          _HandoffPanel(model: model)
                        else
                          _QuotaPanel(model: model),
                      ],
                    ],
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    ),
  );
}

class _WorkspacePanel extends StatelessWidget {
  const _WorkspacePanel({required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) => _Panel(
    title: 'Linked windows',
    children: [
      if (model.links.isNotEmpty)
        _Choice<int>(
          label: 'Current link',
          value: model.selected?.id,
          items: {for (final link in model.links) link.id: link.title},
          onChanged: model.busy ? null : model.selectLink,
        ),
      if (model.selected case final link?)
        SelectableText('${link.agent.label} · ${link.workspace}'),
      _Choice<AgentWindow>(
        label: 'Window to link',
        value: model.candidate,
        items: {
          for (final window in model.windows)
            window: '${window.agent.label} · ${window.title}',
        },
        onChanged: model.busy ? null : model.selectCandidate,
      ),
      if (model.folder case final folder?) SelectableText(folder),
      const SizedBox(height: 8),
      Wrap(
        spacing: 8,
        runSpacing: 8,
        children: [
          OutlinedButton(
            onPressed: model.busy ? null : model.findWindows,
            child: const Text('Refresh windows'),
          ),
          OutlinedButton(
            onPressed: model.busy ? null : model.chooseFolder,
            child: const Text('Choose workspace'),
          ),
          FilledButton(
            onPressed:
                model.busy || model.candidate == null || model.folder == null
                ? null
                : model.linkWindow,
            child: const Text('Link window'),
          ),
        ],
      ),
    ],
  );
}

class _HandoffPanel extends StatelessWidget {
  const _HandoffPanel({required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) {
    final ready = !model.busy && model.selected != null;
    return _Panel(
      title: 'Handoff preview',
      children: [
        _Choice<Agent>(
          label: 'Receiving agent',
          value: model.target,
          items: {for (final agent in Agent.values) agent: agent.label},
          onChanged: ready ? model.changeTarget : null,
        ),
        _Choice<Workflow>(
          label: 'Workflow',
          value: model.workflow,
          items: {for (final flow in Workflow.values) flow: flow.label},
          onChanged: ready ? model.changeWorkflow : null,
        ),
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('Include Git diff'),
          value: model.includeDiff,
          onChanged: ready ? model.changeDiff : null,
        ),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            FilledButton(
              onPressed: ready ? model.generate : null,
              child: const Text('Generate preview'),
            ),
            OutlinedButton(
              onPressed: !model.busy && model.brief.isNotEmpty
                  ? model.copyPreview
                  : null,
              child: const Text('Copy preview'),
            ),
            OutlinedButton(
              onPressed: ready ? model.quickCopy : null,
              child: const Text('Quick copy'),
            ),
          ],
        ),
        if (model.brief.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 14),
            child: DecoratedBox(
              decoration: BoxDecoration(
                color: const Color(0xffeef3ed),
                borderRadius: BorderRadius.circular(8),
              ),
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: SelectableText(
                  model.brief,
                  style: const TextStyle(fontFamily: 'Consolas'),
                ),
              ),
            ),
          ),
      ],
    );
  }
}

class _QuotaPanel extends StatelessWidget {
  const _QuotaPanel({required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) {
    final now = DateTime.now();
    return _Panel(
      title: 'Observed quota',
      children: [
        if (model.quota.isEmpty) const Text('Quota unavailable'),
        for (final limit in model.quota)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(
              '${limit.bucket} · ${limit.window} · ${limit.percent}% used',
            ),
            subtitle: Text(
              [
                'Observed ${limit.observedAt}',
                if (limit.resetsAt != null) 'Reset ${limit.resetsAt}',
                if (limit.expiredAt(now)) 'Reset passed. Awaiting fresh data.',
              ].join('\n'),
            ),
          ),
        Align(
          alignment: Alignment.centerLeft,
          child: OutlinedButton(
            onPressed: model.busy || model.selected == null
                ? null
                : model.refreshQuota,
            child: const Text('Refresh quota'),
          ),
        ),
      ],
    );
  }
}

class SettingsPanel extends StatelessWidget {
  const SettingsPanel({super.key, required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) {
    final preferences = model.preferences;
    return _Panel(
      children: [
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('Floating companion'),
          value: model.overlay,
          subtitle: Text(
            model.paused
                ? 'Paused from the tray'
                : 'Show the quick menu button over linked windows',
          ),
          onChanged: model.busy ? null : model.setOverlay,
        ),
        const Divider(),
        _Choice<String>(
          label: 'Default receiving agent',
          value: preferences.target?.name ?? '',
          items: {
            '': 'Use application default',
            for (final agent in Agent.values) agent.name: agent.label,
          },
          onChanged: model.busy
              ? null
              : (value) => model.updatePreference(
                  PreferenceUpdate.target(Agent.parse(value)),
                ),
        ),
        _Choice<String>(
          label: 'Default workflow',
          value: preferences.workflow?.id ?? '',
          items: {
            '': 'Use application default',
            for (final flow in Workflow.values) flow.id: flow.label,
          },
          onChanged: model.busy
              ? null
              : (value) => model.updatePreference(
                  PreferenceUpdate.workflow(Workflow.parse(value)),
                ),
        ),
        _Choice<String>(
          label: 'Include Git diff',
          items: const {
            '': 'Use application default',
            'yes': 'Always include by default',
            'no': 'Omit by default',
          },
          value: switch (preferences.includeDiff) {
            null => '',
            true => 'yes',
            false => 'no',
          },
          onChanged: model.busy
              ? null
              : (value) => model.updatePreference(
                  PreferenceUpdate.includeDiff(switch (value) {
                    'yes' => true,
                    'no' => false,
                    _ => null,
                  }),
                ),
        ),
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('Record usage history'),
          subtitle: const Text(
            'Save observed usage locally while a Handuff daemon is running',
          ),
          value: preferences.recordUsage ?? false,
          onChanged: model.busy
              ? null
              : (value) =>
                    model.updatePreference(PreferenceUpdate.recordUsage(value)),
        ),
        Align(
          alignment: Alignment.centerLeft,
          child: OutlinedButton(
            onPressed: model.busy ? null : model.resetPreferences,
            child: const Text('Reset Handuff defaults'),
          ),
        ),
      ],
    );
  }
}

class _Panel extends StatelessWidget {
  const _Panel({this.title, required this.children});
  final String? title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Card(
    child: Padding(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (title case final heading?) ...[
            Text(heading, style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 12),
          ],
          ...children,
        ],
      ),
    ),
  );
}

class _Choice<T> extends StatelessWidget {
  const _Choice({
    required this.label,
    required this.items,
    this.value,
    this.onChanged,
  });
  final String label;
  final Map<T, String> items;
  final T? value;
  final ValueChanged<T?>? onChanged;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 10),
    child: DropdownButtonFormField<T>(
      key: ValueKey((label, value)),
      initialValue: items.containsKey(value) ? value : null,
      decoration: InputDecoration(labelText: label),
      isExpanded: true,
      items: [
        for (final entry in items.entries)
          DropdownMenuItem(
            value: entry.key,
            child: Text(entry.value, overflow: TextOverflow.ellipsis),
          ),
      ],
      onChanged: items.isEmpty ? null : onChanged,
    ),
  );
}

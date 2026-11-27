import 'package:flutter/material.dart';

import '../model/companion_models.dart';
import 'companion_theme.dart';
import 'companion_view_model.dart';

const _sections = [
  (label: 'Handoff', icon: Icons.swap_horiz_rounded),
  (label: 'Quota', icon: Icons.speed_rounded),
  (label: 'Settings', icon: Icons.tune_rounded),
];

class CompanionView extends StatelessWidget {
  const CompanionView({super.key, required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: model,
    builder: (context, _) => LayoutBuilder(
      builder: (context, viewport) {
        final compact = viewport.maxWidth < 760 || viewport.maxHeight < 410;
        return Scaffold(
          bottomNavigationBar: compact
              ? NavigationBar(
                  selectedIndex: model.section.index,
                  onDestinationSelected: _navigate,
                  destinations: [
                    for (final section in _sections)
                      NavigationDestination(
                        icon: Icon(section.icon),
                        label: section.label,
                      ),
                  ],
                )
              : null,
          body: Row(
            children: [
              if (!compact) _Sidebar(model: model, onNavigate: _navigate),
              Expanded(
                child: Column(
                  children: [
                    _TopBar(model: model, compact: compact),
                    SizedBox(
                      height: 2,
                      child: model.busy
                          ? const LinearProgressIndicator(
                              semanticsLabel: 'Handuff is working',
                            )
                          : const ColoredBox(color: line),
                    ),
                    Expanded(
                      child: SingleChildScrollView(
                        key: PageStorageKey(model.section),
                        padding: EdgeInsets.fromLTRB(
                          compact ? 16 : 34,
                          28,
                          compact ? 16 : 34,
                          32,
                        ),
                        child: Center(
                          child: ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 1160),
                            child: _Content(model: model),
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        );
      },
    ),
  );

  void _navigate(int index) =>
      model.showSection(CompanionSection.values[index]);
}

class _Sidebar extends StatelessWidget {
  const _Sidebar({required this.model, required this.onNavigate});
  final CompanionViewModel model;
  final ValueChanged<int> onNavigate;

  @override
  Widget build(BuildContext context) => Container(
    width: 202,
    color: sidebar,
    padding: const EdgeInsets.fromLTRB(16, 24, 16, 20),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const Row(
          children: [
            _BrandMark(),
            SizedBox(width: 11),
            Flexible(
              child: Text(
                'Handuff',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: Colors.white,
                  fontSize: 22,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 34),
        for (final (index, section) in _sections.indexed)
          Padding(
            padding: const EdgeInsets.only(bottom: 6),
            child: Semantics(
              selected: model.section.index == index,
              child: TextButton.icon(
                onPressed: () => onNavigate(index),
                icon: Icon(section.icon, size: 20),
                label: Text(section.label),
                style: TextButton.styleFrom(
                  alignment: Alignment.centerLeft,
                  padding: const EdgeInsets.symmetric(horizontal: 13),
                  minimumSize: const Size(0, 44),
                  foregroundColor: model.section.index == index
                      ? Colors.white
                      : const Color(0xffd7cee4),
                  backgroundColor: model.section.index == index
                      ? const Color(0xff443459)
                      : Colors.transparent,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(9),
                  ),
                ),
              ),
            ),
          ),
      ],
    ),
  );
}

class _BrandMark extends StatelessWidget {
  const _BrandMark();

  @override
  Widget build(BuildContext context) => Container(
    width: 37,
    height: 37,
    decoration: BoxDecoration(
      color: const Color(0xffb998fa),
      borderRadius: BorderRadius.circular(10),
    ),
    child: const Icon(Icons.swap_horiz_rounded, color: sidebar, size: 26),
  );
}

class _TopBar extends StatelessWidget {
  const _TopBar({required this.model, required this.compact});
  final CompanionViewModel model;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final on = model.overlay && !model.paused;
    final status = model.paused
        ? 'Overlay paused'
        : on
        ? 'Overlay on'
        : 'Overlay off';
    return Container(
      height: 60,
      padding: EdgeInsets.symmetric(horizontal: compact ? 16 : 34),
      color: Colors.white,
      child: Row(
        children: [
          if (compact)
            const _BrandMark()
          else
            const Icon(Icons.folder_open_rounded, color: muted, size: 21),
          const SizedBox(width: 9),
          Expanded(
            child: Text(
              compact
                  ? 'Handuff'
                  : (model.selected?.title ?? 'No workspace linked'),
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(color: ink, fontWeight: FontWeight.w600),
            ),
          ),
          const SizedBox(width: 8),
          Tooltip(
            message: 'Open floating companion settings',
            child: TextButton.icon(
              onPressed: () => model.showSection(CompanionSection.settings),
              icon: Icon(
                on ? Icons.layers_outlined : Icons.layers_clear_outlined,
                size: 17,
              ),
              label: Text(status),
              style: TextButton.styleFrom(
                foregroundColor: on ? const Color(0xff285d44) : muted,
                backgroundColor: on ? const Color(0xffe4f3ea) : canvas,
                padding: const EdgeInsets.symmetric(horizontal: 11),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _Content extends StatelessWidget {
  const _Content({required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) {
    final (title, description) = switch (model.section) {
      CompanionSection.handoff => (
        'Workspace handoff',
        'Prepare a brief before switching coding agents.',
      ),
      CompanionSection.quota => (
        'Workspace quota',
        'See the latest quota observations for the linked agent.',
      ),
      CompanionSection.settings => (
        'Settings',
        'Manage the floating companion and shared Handuff defaults.',
      ),
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(title, style: Theme.of(context).textTheme.headlineLarge),
        const SizedBox(height: 5),
        Text(description, style: const TextStyle(color: muted)),
        const SizedBox(height: 22),
        if (model.feedback.isNotEmpty) ...[
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
            decoration: BoxDecoration(
              color: lavender,
              borderRadius: BorderRadius.circular(10),
            ),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Icon(Icons.info_outline_rounded, color: accent, size: 19),
                const SizedBox(width: 9),
                Expanded(
                  child: Semantics(
                    liveRegion: true,
                    child: SelectableText(model.feedback),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 14),
        ],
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
    );
  }
}

class _WorkspacePanel extends StatelessWidget {
  const _WorkspacePanel({required this.model});
  final CompanionViewModel model;

  @override
  Widget build(BuildContext context) {
    final link = model.selected;
    return _Panel(
      title: link == null ? 'Link an agent window' : 'Linked workspace',
      children: [
        if (link != null) ...[
          if (model.links.length > 1)
            _Choice<int>(
              label: 'Current link',
              value: link.id,
              items: {for (final item in model.links) item.id: item.title},
              onChanged: model.busy ? null : model.selectLink,
            )
          else
            Text(
              link.title,
              style: const TextStyle(fontWeight: FontWeight.w600),
            ),
          const SizedBox(height: 4),
          SelectableText(
            '${link.agent.label} · ${link.workspace}',
            style: const TextStyle(color: muted),
          ),
          const Divider(height: 22),
          ExpansionTile(
            key: const PageStorageKey('link-editor'),
            title: const Text('Link another window'),
            leading: const Icon(Icons.add_link),
            tilePadding: EdgeInsets.zero,
            childrenPadding: const EdgeInsets.only(top: 8),
            children: [_LinkEditor(model: model)],
          ),
        ] else ...[
          const Text(
            'Choose a running agent window and the folder it belongs to.',
            style: TextStyle(color: muted),
          ),
          const SizedBox(height: 14),
          _LinkEditor(model: model),
        ],
      ],
    );
  }
}

class _LinkEditor extends StatelessWidget {
  const _LinkEditor({required this.model});
  final CompanionViewModel model;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      _Choice<AgentWindow>(
        label: 'Window to link',
        value: model.candidate,
        items: {
          for (final window in model.windows)
            window: '${window.agent.label} · ${window.title}',
        },
        onChanged: model.busy ? null : model.selectCandidate,
      ),
      if (model.windows.isEmpty && !model.busy)
        const Padding(
          padding: EdgeInsets.only(bottom: 10),
          child: Text(
            'Open a supported agent window, then refresh the list.',
            style: TextStyle(color: muted),
          ),
        ),
      if (model.folder case final folder?)
        Padding(
          padding: const EdgeInsets.only(bottom: 10),
          child: SelectableText(folder, style: const TextStyle(color: muted)),
        ),
      Wrap(
        spacing: 8,
        runSpacing: 8,
        children: [
          FilledButton.icon(
            onPressed:
                model.busy || model.candidate == null || model.folder == null
                ? null
                : model.linkWindow,
            icon: const Icon(Icons.link, size: 18),
            label: const Text('Link window'),
          ),
          OutlinedButton.icon(
            onPressed: model.busy ? null : model.chooseFolder,
            icon: const Icon(Icons.folder_open_outlined, size: 18),
            label: const Text('Choose workspace'),
          ),
          TextButton.icon(
            onPressed: model.busy ? null : model.findWindows,
            icon: const Icon(Icons.refresh, size: 18),
            label: const Text('Refresh windows'),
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
    final options = _Panel(
      title: 'Prepare brief',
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
            FilledButton.icon(
              onPressed: ready ? model.generate : null,
              icon: const Icon(Icons.article_outlined, size: 18),
              label: const Text('Generate preview'),
            ),
            OutlinedButton(
              onPressed: ready ? model.quickCopy : null,
              child: const Text('Quick copy'),
            ),
          ],
        ),
      ],
    );
    final preview = _Panel(
      title: 'Handoff preview',
      action: Tooltip(
        message: 'Copy preview',
        child: IconButton(
          onPressed: !model.busy && model.brief.isNotEmpty
              ? model.copyPreview
              : null,
          icon: const Icon(Icons.copy_rounded, size: 19),
        ),
      ),
      children: [
        if (model.brief.isEmpty)
          Container(
            constraints: const BoxConstraints(minHeight: 164),
            width: double.infinity,
            padding: const EdgeInsets.all(20),
            decoration: BoxDecoration(
              color: canvas,
              borderRadius: BorderRadius.circular(11),
            ),
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                const Icon(Icons.notes_rounded, size: 29, color: accent),
                const SizedBox(height: 10),
                Text(
                  model.selected == null
                      ? 'Link a window to get started'
                      : 'No brief generated yet',
                  textAlign: TextAlign.center,
                  style: const TextStyle(fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 3),
                const Text(
                  'Your Markdown brief will appear here.',
                  textAlign: TextAlign.center,
                  style: TextStyle(color: muted),
                ),
              ],
            ),
          )
        else
          Container(
            width: double.infinity,
            padding: const EdgeInsets.all(14),
            decoration: BoxDecoration(
              color: canvas,
              borderRadius: BorderRadius.circular(10),
            ),
            child: SelectableText(
              model.brief,
              style: const TextStyle(
                fontFamily: 'Consolas',
                fontSize: 13,
                height: 1.5,
              ),
            ),
          ),
      ],
    );
    return LayoutBuilder(
      builder: (context, constraints) {
        if (constraints.maxWidth < 720) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [options, const SizedBox(height: 16), preview],
          );
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(flex: 4, child: options),
            const SizedBox(width: 16),
            Expanded(flex: 6, child: preview),
          ],
        );
      },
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
        if (model.quota.isEmpty)
          Text(
            model.selected == null ? 'Link a workspace to check its quota.' : 'This agent has no quota observations for the linked workspace.',
          ),
        for (final limit in model.quota)
          Padding(
            padding: const EdgeInsets.only(bottom: 18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(
                  '${limit.bucket} · ${limit.window} · ${limit.percent}% used',
                  style: const TextStyle(fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 9),
                LinearProgressIndicator(
                  value: (limit.percent / 100).clamp(0.0, 1.0),
                  color: limit.expiredAt(now) ? muted : accent,
                  borderRadius: BorderRadius.circular(8),
                  minHeight: 8,
                  semanticsLabel: '${limit.bucket} ${limit.window} quota',
                ),
                const SizedBox(height: 8),
                Text(
                  [
                    'Observed ${limit.observedAt.toLocal()}',
                    if (limit.resetsAt case final resets?)
                      'Reset ${resets.toLocal()}',
                    if (limit.expiredAt(now))
                      'Reset passed. Awaiting fresh data.',
                  ].join(' · '),
                  style: const TextStyle(color: muted),
                ),
              ],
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
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _Panel(
          title: 'This device',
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
          ],
        ),
        const SizedBox(height: 16),
        _Panel(
          title: 'Shared Handuff defaults',
          children: [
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
                  : (value) => model.updatePreference(
                      PreferenceUpdate.recordUsage(value),
                    ),
            ),
            Align(
              alignment: Alignment.centerLeft,
              child: OutlinedButton(
                onPressed: model.busy ? null : model.resetPreferences,
                child: const Text('Reset Handuff defaults'),
              ),
            ),
          ],
        ),
      ],
    );
  }
}

class _Panel extends StatelessWidget {
  const _Panel({this.title, this.action, required this.children});
  final String? title;
  final Widget? action;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Card(
    child: Padding(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (title case final heading?) ...[
            Row(
              children: [
                Expanded(
                  child: Text(
                    heading,
                    style: Theme.of(context).textTheme.titleLarge,
                  ),
                ),
                ?action,
              ],
            ),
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

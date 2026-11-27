import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'handuff_client.dart';

void main(List<String> args) {
  final directory = File(Platform.resolvedExecutable).parent.path;
  final executable = args.isEmpty
      ? '$directory${Platform.pathSeparator}handuff.exe'
      : File(args.first).absolute.path;
  runApp(HanduffApp(client: HanduffClient(executable)));
}

const agentNames = {
  'antigravity': 'Antigravity',
  'codex': 'Codex',
  'claude': 'Claude Code',
  'cursor': 'Cursor',
};
const alternateAgents = {
  'antigravity': 'codex',
  'codex': 'antigravity',
  'claude': 'cursor',
  'cursor': 'claude',
};
const workflows = {
  'general': 'General handoff',
  'continue': 'Continue implementation',
  'review': 'Review changes',
  'investigate': 'Investigate a failure',
};

class HanduffApp extends StatelessWidget {
  const HanduffApp({super.key, required this.client});
  final HanduffClient client;

  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'Handuff Companion',
    debugShowCheckedModeBanner: false,
    theme: ThemeData(
      colorScheme: ColorScheme.fromSeed(seedColor: const Color(0xff22684f)),
      scaffoldBackgroundColor: const Color(0xfff4f6f1),
      useMaterial3: true,
      cardTheme: const CardThemeData(
        color: Colors.white,
        margin: EdgeInsets.zero,
      ),
    ),
    home: CompanionPage(client: client),
  );
}

class LinkedWindow {
  const LinkedWindow(this.id, this.title, this.agent, this.workspace);
  final int id;
  final String title, agent, workspace;
}

class CompanionPage extends StatefulWidget {
  const CompanionPage({super.key, required this.client});
  final HanduffClient client;

  @override
  State<CompanionPage> createState() => _CompanionPageState();
}

class _CompanionPageState extends State<CompanionPage> {
  final _links = <int, LinkedWindow>{};
  LinkedWindow? _selected;
  StreamSubscription<void>? _events;
  Json? _status;
  Json _settings = {};
  List<Json> _windows = [];
  Json? _candidate;
  String? _folder;
  String? _target, _workflow;
  bool? _diff;
  final _manualChoices = <String>{};
  String _brief = '', _feedback = '';
  bool _overlay = false, _paused = false, _busy = false, _quitting = false;
  int _page = 0, _statusGeneration = 0;

  @override
  void initState() {
    super.initState();
    native.setMethodCallHandler(_nativeEvent);
    unawaited(
      _action(() async {
        final enabled =
            await native.invokeMethod<bool>('savedEnabled') ?? false;
        if (mounted) setState(() => _overlay = enabled);
        await _loadSettings();
        await _findWindows();
      }),
    );
  }

  @override
  void dispose() {
    native.setMethodCallHandler(null);
    unawaited(_events?.cancel());
    super.dispose();
  }

  Future<void> _action(
    Future<void> Function() work, {
    bool notify = false,
  }) async {
    if (_busy || _quitting) return;
    setState(() {
      _busy = true;
      _feedback = '';
    });
    try {
      await work();
    } catch (error) {
      if (mounted) setState(() => _feedback = error.toString());
      if (notify) await native.invokeMethod<void>('notify', _feedback);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _nativeEvent(MethodCall event) async {
    if (!mounted) return;
    switch (event.method) {
      case 'quit':
        setState(() => _quitting = true);
        try {
          await _events?.cancel();
          await widget.client.stopAll();
        } finally {
          await native.invokeMethod<void>('quitNow');
        }
      case 'paused':
        setState(() => _paused = event.arguments as bool);
      case 'unlinked':
        final id = event.arguments as int;
        setState(() {
          _links.remove(id);
          if (_selected?.id == id) {
            _selected = null;
            _status = null;
            _brief = '';
            _statusGeneration++;
            unawaited(_events?.cancel());
          }
        });
      case 'action':
        final args = event.arguments as Map;
        final link = _links[args['id']];
        if (link == null) return;
        final action = args['action'];
        if (action == 'copy') {
          await _action(() => _quickCopy(link), notify: true);
        } else {
          await _action(() async {
            await _select(link);
            if (!mounted) return;
            setState(() => _page = action == 'quota' ? 1 : 0);
            if (action == 'preview') await _generate();
          });
        }
    }
  }

  Future<void> _loadSettings() async {
    final settings = await widget.client.settings();
    if (mounted) setState(() => _settings = settings);
  }

  Future<void> _findWindows() async {
    final windows = (await native.invokeListMethod<dynamic>('windows') ?? [])
        .map((item) => Json.from(item as Map))
        .toList();
    if (!mounted) return;
    setState(() {
      _windows = windows;
      _candidate = null;
    });
  }

  Future<void> _link() async {
    final candidate = _candidate;
    final folder = _folder;
    if (candidate == null || folder == null) return;
    if (!await Directory(folder).exists()) {
      throw StateError('The selected workspace folder is unavailable.');
    }
    final id = await native.invokeMethod<int>('link', {
      ...candidate,
      'workspace': folder,
    });
    final link = LinkedWindow(
      id!,
      candidate['title'] as String,
      candidate['agent'] as String,
      folder,
    );
    if (!mounted) return;
    setState(() => _links[link.id] = link);
    await _select(link);
  }

  Future<void> _select(LinkedWindow link, {bool resetChoices = true}) async {
    final generation = ++_statusGeneration;
    await _events?.cancel();
    if (!mounted || generation != _statusGeneration) return;
    setState(() {
      _selected = link;
      _status = null;
      _brief = '';
      if (resetChoices) {
        _manualChoices.clear();
        final target = _settings['target_agent'] as String?;
        _target = target ?? alternateAgents[link.agent];
        _workflow = _settings['workflow'] as String? ?? 'general';
        _diff = _settings['include_diff'] as bool? ?? true;
      }
    });
    final daemon = await widget.client.workspace(link.workspace);
    if (!mounted || generation != _statusGeneration) return;
    var refreshing = false;
    Future<void> refresh() async {
      if (refreshing) return;
      refreshing = true;
      try {
        final status = await daemon.request('/api/status');
        if (mounted && generation == _statusGeneration) {
          setState(() => _status = status);
        }
      } finally {
        refreshing = false;
      }
    }

    _events = daemon.changes.listen((_) {
      unawaited(
        refresh().catchError((Object error) {
          if (mounted && generation == _statusGeneration) {
            setState(() => _feedback = '$error');
          }
        }),
      );
    });
    await refresh();
  }

  Future<void> _generate() async {
    final link = _selected;
    if (link == null) return;
    final generation = _statusGeneration;
    setState(() => _brief = '');
    final settings = await widget.client.settings();
    if (!mounted || generation != _statusGeneration) return;
    setState(() {
      _settings = settings;
      if (!_manualChoices.contains('target')) {
        _target =
            settings['target_agent'] as String? ?? alternateAgents[link.agent];
      }
      if (!_manualChoices.contains('workflow')) {
        _workflow = settings['workflow'] as String? ?? 'general';
      }
      if (!_manualChoices.contains('diff')) {
        _diff = settings['include_diff'] as bool? ?? true;
      }
    });
    final daemon = await widget.client.workspace(link.workspace);
    final response = await daemon.handoff(link.agent, {
      'target_agent': _target,
      'workflow': _workflow,
      'include_diff': _diff,
    });
    if (mounted && generation == _statusGeneration) {
      setState(() => _brief = response['brief_markdown'] as String);
    }
  }

  Future<void> _quickCopy(LinkedWindow link) async {
    final settings = await widget.client.settings();
    final savedTarget = settings['target_agent'] as String?;
    final daemon = await widget.client.workspace(link.workspace);
    final response = await daemon.handoff(link.agent, {
      'target_agent': savedTarget == null || savedTarget == link.agent
          ? alternateAgents[link.agent]
          : savedTarget,
      'workflow': settings['workflow'] ?? 'general',
      'include_diff': settings['include_diff'] ?? false,
    });
    if (_quitting || !_links.containsKey(link.id)) return;
    await Clipboard.setData(
      ClipboardData(text: response['brief_markdown'] as String),
    );
    await native.invokeMethod<void>(
      'notify',
      'Handoff copied for ${agentNames[response['target_agent']] ?? response['target_agent']}.',
    );
  }

  Future<void> _saveSettings({Json? patch, bool reset = false}) async {
    final next = await widget.client.settings(patch: patch, reset: reset);
    final recordingChanged =
        (_settings['record_usage'] ?? false) != (next['record_usage'] ?? false);
    if (!mounted) return;
    setState(() {
      _settings = next;
      _brief = '';
    });
    if (recordingChanged) {
      await _events?.cancel();
      await widget.client.restartAll();
    }
    final link = _selected;
    if (link != null) await _select(link);
    if (mounted) {
      setState(
        () => _feedback = reset ? 'Defaults restored.' : 'Settings saved.',
      );
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('Handuff'),
      backgroundColor: Colors.white,
      actions: [
        Padding(
          padding: const EdgeInsets.only(right: 22),
          child: Center(
            child: Text(
              _overlay && !_paused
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
          selectedIndex: _page,
          onDestinationSelected: (page) => setState(() => _page = page),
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
            padding: const EdgeInsets.all(28),
            child: Align(
              alignment: Alignment.topCenter,
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 920),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Text(
                      [
                        'Workspace handoff',
                        'Workspace quota',
                        'Settings',
                      ][_page],
                      style: Theme.of(context).textTheme.headlineMedium
                          ?.copyWith(fontWeight: FontWeight.w700),
                    ),
                    const SizedBox(height: 16),
                    if (_busy) const LinearProgressIndicator(),
                    if (_feedback.isNotEmpty)
                      Padding(
                        padding: const EdgeInsets.symmetric(vertical: 12),
                        child: SelectableText(_feedback),
                      ),
                    if (_page == 2)
                      _settingsPanel()
                    else ...[
                      _workspacePanel(),
                      const SizedBox(height: 16),
                      if (_page == 0) _handoffPanel() else _quotaPanel(),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ),
      ],
    ),
  );

  Widget _card(List<Widget> children) => Card(
    child: Padding(
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: children,
      ),
    ),
  );

  Widget _workspacePanel() => _card([
    Text('Linked windows', style: Theme.of(context).textTheme.titleMedium),
    const SizedBox(height: 12),
    if (_links.isNotEmpty)
      DropdownButtonFormField<int>(
        key: ValueKey(_selected?.id),
        initialValue: _selected?.id,
        decoration: const InputDecoration(labelText: 'Current link'),
        isExpanded: true,
        items: _links.values
            .map(
              (link) => DropdownMenuItem(
                value: link.id,
                child: Text(link.title, overflow: TextOverflow.ellipsis),
              ),
            )
            .toList(),
        onChanged: _busy ? null : (id) => _action(() => _select(_links[id]!)),
      ),
    if (_selected case final link?) ...[
      const SizedBox(height: 8),
      SelectableText('${agentNames[link.agent]} · ${link.workspace}'),
    ],
    const SizedBox(height: 12),
    DropdownButtonFormField<Json>(
      key: ValueKey(_windows),
      initialValue: _candidate,
      decoration: const InputDecoration(labelText: 'Window to link'),
      isExpanded: true,
      items: _windows
          .map(
            (window) => DropdownMenuItem(
              value: window,
              child: Text(
                '${agentNames[window['agent']]} · ${window['title']}',
                overflow: TextOverflow.ellipsis,
              ),
            ),
          )
          .toList(),
      onChanged: _busy ? null : (window) => setState(() => _candidate = window),
    ),
    if (_folder != null)
      Padding(
        padding: const EdgeInsets.only(top: 8),
        child: SelectableText(_folder!),
      ),
    const SizedBox(height: 12),
    Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        OutlinedButton(
          onPressed: _busy ? null : () => _action(_findWindows),
          child: const Text('Refresh windows'),
        ),
        OutlinedButton(
          onPressed: _busy
              ? null
              : () => _action(() async {
                  final folder = await native.invokeMethod<String>(
                    'chooseFolder',
                  );
                  if (folder != null && mounted) {
                    setState(() => _folder = folder);
                  }
                }),
          child: const Text('Choose workspace'),
        ),
        FilledButton(
          onPressed: _busy || _candidate == null || _folder == null
              ? null
              : () => _action(_link),
          child: const Text('Link window'),
        ),
      ],
    ),
  ]);

  Widget _handoffPanel() => _card([
    Text('Handoff preview', style: Theme.of(context).textTheme.titleMedium),
    const SizedBox(height: 12),
    _choice(
      'Receiving agent',
      agentNames,
      _target,
      _busy || _selected == null
          ? null
          : (value) {
              setState(() {
                _target = value;
                _manualChoices.add('target');
                _brief = '';
              });
            },
    ),
    _choice(
      'Workflow',
      workflows,
      _workflow,
      _busy || _selected == null
          ? null
          : (value) {
              setState(() {
                _workflow = value;
                _manualChoices.add('workflow');
                _brief = '';
              });
            },
    ),
    CheckboxListTile(
      contentPadding: EdgeInsets.zero,
      title: const Text('Include Git diff'),
      value: _diff ?? true,
      onChanged: _busy || _selected == null
          ? null
          : (value) {
              setState(() {
                _diff = value;
                _manualChoices.add('diff');
                _brief = '';
              });
            },
    ),
    Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        FilledButton(
          onPressed: _busy || _selected == null
              ? null
              : () => _action(_generate),
          child: const Text('Generate preview'),
        ),
        OutlinedButton(
          onPressed: _brief.isEmpty || _busy
              ? null
              : () => _action(() async {
                  await Clipboard.setData(ClipboardData(text: _brief));
                  if (mounted) setState(() => _feedback = 'Handoff copied.');
                }),
          child: const Text('Copy preview'),
        ),
        OutlinedButton(
          onPressed: _selected == null || _busy
              ? null
              : () => _action(() => _quickCopy(_selected!), notify: true),
          child: const Text('Quick copy'),
        ),
      ],
    ),
    if (_brief.isNotEmpty) ...[
      const SizedBox(height: 14),
      DecoratedBox(
        decoration: BoxDecoration(
          color: const Color(0xffeef3ed),
          borderRadius: BorderRadius.circular(8),
        ),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: SelectableText(
            _brief,
            style: const TextStyle(fontFamily: 'Consolas'),
          ),
        ),
      ),
    ],
  ]);

  Widget _quotaPanel() {
    final agents = (_status?['agents'] as List?) ?? [];
    final limits = agents
        .whereType<Map>()
        .where((agent) => agent['harness'] == _selected?.agent)
        .expand((agent) => (agent['usage_limits'] as List?) ?? [])
        .whereType<Map>()
        .toList();
    return _card([
      Text('Observed quota', style: Theme.of(context).textTheme.titleMedium),
      const SizedBox(height: 10),
      if (limits.isEmpty) const Text('Quota unavailable'),
      for (final limit in limits)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(
            '${limit['bucket']} · ${limit['window']} · ${limit['used_percent']}% used',
          ),
          subtitle: Text(
            [
              'Observed ${limit['observed_at']}',
              if (limit['resets_at'] != null) 'Reset ${limit['resets_at']}',
              if (DateTime.tryParse('${limit['resets_at']}')
                      ?.isBefore(DateTime.now()) ??
                  false)
                'Reset passed. Awaiting fresh data.',
            ].join('\n'),
          ),
        ),
      Align(
        alignment: Alignment.centerLeft,
        child: OutlinedButton(
          onPressed: _busy || _selected == null
              ? null
              : () => _action(() => _select(_selected!, resetChoices: false)),
          child: const Text('Refresh quota'),
        ),
      ),
    ]);
  }

  Widget _settingsPanel() => _card([
    SwitchListTile(
      contentPadding: EdgeInsets.zero,
      title: const Text('Floating companion'),
      value: _overlay,
      subtitle: Text(
        _paused
            ? 'Paused from the tray'
            : 'Show the quick menu button over linked windows',
      ),
      onChanged: _busy
          ? null
          : (enabled) => _action(() async {
              await native.invokeMethod<void>('enabled', enabled);
              if (mounted) {
                setState(() {
                  _overlay = enabled;
                  _paused = false;
                });
              }
            }),
    ),
    const Divider(),
    _choice(
      'Default receiving agent',
      {'': 'Use application default', ...agentNames},
      _settings['target_agent'] as String? ?? '',
      _busy
          ? null
          : (value) => _action(
              () => _saveSettings(
                patch: {'target_agent': value == '' ? null : value},
              ),
            ),
    ),
    _choice(
      'Default workflow',
      {'': 'Use application default', ...workflows},
      _settings['workflow'] as String? ?? '',
      _busy
          ? null
          : (value) => _action(
              () => _saveSettings(
                patch: {'workflow': value == '' ? null : value},
              ),
            ),
    ),
    _choice(
      'Include Git diff',
      const {
        '': 'Use application default',
        'yes': 'Always include by default',
        'no': 'Omit by default',
      },
      _settings['include_diff'] == null
          ? ''
          : _settings['include_diff'] == true
          ? 'yes'
          : 'no',
      _busy
          ? null
          : (value) => _action(
              () => _saveSettings(
                patch: {'include_diff': value == '' ? null : value == 'yes'},
              ),
            ),
    ),
    SwitchListTile(
      contentPadding: EdgeInsets.zero,
      title: const Text('Record usage history'),
      subtitle: const Text(
        'Save observed usage locally while a Handuff daemon is running',
      ),
      value: _settings['record_usage'] as bool? ?? false,
      onChanged: _busy
          ? null
          : (value) =>
                _action(() => _saveSettings(patch: {'record_usage': value})),
    ),
    Align(
      alignment: Alignment.centerLeft,
      child: OutlinedButton(
        onPressed: _busy
            ? null
            : () => _action(() => _saveSettings(reset: true)),
        child: const Text('Reset Handuff defaults'),
      ),
    ),
  ]);

  Widget _choice(
    String label,
    Map<String, String> options,
    String? value,
    ValueChanged<String?>? onChanged,
  ) => Padding(
    padding: const EdgeInsets.only(bottom: 10),
    child: DropdownButtonFormField<String>(
      key: ValueKey((label, value)),
      initialValue: options.containsKey(value) ? value : null,
      decoration: InputDecoration(labelText: label),
      items: options.entries
          .map(
            (entry) =>
                DropdownMenuItem(value: entry.key, child: Text(entry.value)),
          )
          .toList(),
      onChanged: onChanged,
    ),
  );
}

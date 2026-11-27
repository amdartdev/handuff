import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';

import '../model/companion_models.dart';
import 'desktop_platform.dart';

class WindowsPlatform implements DesktopPlatform {
  WindowsPlatform([this._channel = const MethodChannel('handuff/windows')]) {
    _channel.setMethodCallHandler(_handleEvent);
  }
  final MethodChannel _channel;
  final _events = StreamController<DesktopEvent>.broadcast();

  @override
  Stream<DesktopEvent> get events => _events.stream;

  Future<void> _handleEvent(MethodCall call) async {
    switch (call.method) {
      case 'quit':
        _events.add(const QuitRequested());
      case 'paused':
        if (call.arguments case final bool paused) {
          _events.add(PauseChanged(paused));
        }
      case 'unlinked':
        if (call.arguments case final int id) _events.add(WindowUnlinked(id));
      case 'action':
        if (call.arguments case {
          'id': final int id,
          'action': final String action,
        }) {
          for (final kind in LinkAction.values) {
            if (kind.name == action) _events.add(LinkActionRequested(id, kind));
          }
        }
    }
  }

  @override
  Future<bool> restoreFloatingCompanion() async =>
      await _channel.invokeMethod<bool>('savedEnabled') ?? false;

  @override
  Future<void> setFloatingCompanion(bool enabled) =>
      _channel.invokeMethod<void>('enabled', enabled);

  @override
  Future<List<AgentWindow>> listWindows() async {
    final windows = await _channel.invokeListMethod<Object?>('windows') ?? [];
    return List<AgentWindow>.unmodifiable([
      for (final window in windows)
        if (window case {
          'handle': final int handle,
          'pid': final int pid,
          'title': final String title,
          'agent': final String id,
        })
          if (Agent.parse(id) case final agent?)
            AgentWindow(
              handle: handle,
              processId: pid,
              title: title,
              agent: agent,
            ),
    ]);
  }

  @override
  Future<String?> chooseFolder() =>
      _channel.invokeMethod<String>('chooseFolder');

  @override
  Future<int> linkWindow(AgentWindow window, String directory) async {
    if (!await Directory(directory).exists()) {
      throw StateError('The selected workspace folder is unavailable.');
    }
    final id = await _channel.invokeMethod<int>('link', {
      'handle': window.handle,
      'pid': window.processId,
      'agent': window.agent.name,
      'workspace': directory,
    });
    if (id == null) throw StateError('Windows did not confirm the link.');
    return id;
  }

  Future<bool> superviseProcess(int pid) async =>
      await _channel.invokeMethod<bool>('ownProcess', pid) ?? false;

  @override
  Future<void> copy(String text) =>
      Clipboard.setData(ClipboardData(text: text));

  @override
  Future<void> notify(String message) =>
      _channel.invokeMethod<void>('notify', message);

  @override
  Future<void> quit() => _channel.invokeMethod<void>('quitNow');

  @override
  Future<void> close() async {
    _channel.setMethodCallHandler(null);
    await _events.close();
  }
}

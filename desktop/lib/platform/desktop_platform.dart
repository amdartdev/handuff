import '../model/companion_models.dart';

sealed class DesktopEvent {
  const DesktopEvent();
}

class QuitRequested extends DesktopEvent {
  const QuitRequested();
}

class PauseChanged extends DesktopEvent {
  const PauseChanged(this.paused);
  final bool paused;
}

class WindowUnlinked extends DesktopEvent {
  const WindowUnlinked(this.id);
  final int id;
}

enum LinkAction { preview, copy, quota }

class LinkActionRequested extends DesktopEvent {
  const LinkActionRequested(this.id, this.action);
  final int id;
  final LinkAction action;
}

abstract interface class DesktopPlatform {
  Stream<DesktopEvent> get events;
  Future<bool> restoreFloatingCompanion();
  Future<void> setFloatingCompanion(bool enabled);
  Future<List<AgentWindow>> listWindows();
  Future<String?> chooseFolder();
  Future<int> linkWindow(AgentWindow window, String directory);
  Future<void> copy(String text);
  Future<void> notify(String message);
  Future<void> quit();
  Future<void> close();
}

import '../model/companion_models.dart';

abstract interface class HanduffRepository {
  Future<Preferences> readPreferences();
  Future<Preferences> updatePreference(PreferenceUpdate update);
  Future<Preferences> resetPreferences();
  Future<WorkspaceSession> workspace(String directory);
  Future<void> restartWorkspaces();
  Future<void> close();
}

abstract interface class WorkspaceSession {
  Stream<void> get changes;
  Future<WorkspaceStatus> status();
  Future<Handoff> handoff(Agent source, HandoffOptions options);
}

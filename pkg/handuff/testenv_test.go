package handuff

import "testing"

// isolateUserConfig points the per-user config directory at a temp dir so tests
// never read or write the developer's real Handuff settings.
func isolateUserConfig(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("HOME", root)
}

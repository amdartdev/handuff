package handuff

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"handuff/internal/harvester"
)

func TestSharedSettings(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", root)
	case "darwin":
		t.Skip("this platform locates user configuration through the login home")
	default:
		t.Setenv("XDG_CONFIG_HOME", root)
	}
	path := filepath.Join(root, "handuff", "settings.sqlite")
	if initial, err := ReadSettings(ctx); err != nil || initial.TargetAgent != nil || initial.IncludeDiff != nil {
		t.Fatalf("default settings: %+v (%v)", initial, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("read created storage")
	}
	apply := func(raw string) (Settings, error) {
		var patch map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &patch); err != nil {
			t.Fatal(err)
		}
		return ApplySettings(ctx, patch, false)
	}
	if _, err := apply(`{"target_agent":"cursor","workflow":"review","include_diff":false,"record_usage":true}`); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(`{"workflow":"invalid","target_agent":"codex"}`); err == nil {
		t.Fatal("invalid settings accepted")
	}
	updated, err := apply(`{"record_usage":false}`)
	if err != nil || updated.TargetAgent == nil || *updated.TargetAgent != "cursor" ||
		updated.IncludeDiff == nil || *updated.IncludeDiff ||
		updated.RecordUsage == nil || *updated.RecordUsage {
		t.Fatalf("partial update: %+v (%v)", updated, err)
	}
	db, err := openLocalSQLite(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER reject_update BEFORE UPDATE ON preferences BEGIN SELECT RAISE(ABORT,'test write failure'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(`{"target_agent":"codex"}`); err == nil {
		t.Fatal("failed write was reported as successful")
	}
	if saved, err := ReadSettings(ctx); err != nil || saved.TargetAgent == nil || *saved.TargetAgent != "cursor" {
		t.Fatalf("failed write did not preserve prior settings: %+v (%v)", saved, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_update"); err != nil {
		t.Fatal(err)
	}

	service := NewService()
	dir := t.TempDir()
	service.harvesters = []harvester.Harvester{availabilityHarvester{"codex", func(context.Context, string) (*harvester.SessionState, error) {
		return &harvester.SessionState{SourceHarness: "codex", WorkspaceDir: dir, LastUpdated: time.Now()}, nil
	}}}
	brief, err := service.GenerateHandoff(ctx, &HandoffRequest{WorkspaceDir: dir})
	if err != nil || brief.TargetAgent != "cursor" || brief.Workflow != WorkflowReview {
		t.Fatalf("saved defaults: %+v (%v)", brief, err)
	}
	brief, err = service.GenerateHandoff(ctx, &HandoffRequest{WorkspaceDir: dir, TargetAgent: "antigravity", Workflow: WorkflowGeneral, IncludeDiff: true})
	if err != nil || brief.TargetAgent != "antigravity" || brief.Workflow != WorkflowGeneral {
		t.Fatalf("explicit overrides: %+v (%v)", brief, err)
	}

	reset, err := ApplySettings(ctx, nil, true)
	reloaded, readErr := ReadSettings(ctx)
	if err != nil || readErr != nil || reset != (Settings{}) || reloaded != (Settings{}) {
		t.Fatalf("reset: %+v %+v (%v, %v)", reset, reloaded, err, readErr)
	}
}

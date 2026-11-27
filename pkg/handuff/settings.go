package handuff

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Settings stores only explicitly selected preferences. Null clears an override.
type Settings struct {
	TargetAgent *string          `json:"target_agent"`
	Workflow    *HandoffWorkflow `json:"workflow"`
	IncludeDiff *bool            `json:"include_diff"`
	RecordUsage *bool            `json:"record_usage"`
}

func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "handuff", "settings.sqlite"), err
}

func ReadSettings(ctx context.Context) (Settings, error) {
	var settings Settings
	path, err := settingsPath()
	if err != nil {
		return settings, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return settings, nil
	} else if err != nil {
		return settings, err
	}
	db, err := openLocalSQLite(path, false)
	if err != nil {
		return settings, err
	}
	defer db.Close()
	return readSettings(ctx, db)
}

type settingsReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readSettings(ctx context.Context, reader settingsReader) (Settings, error) {
	var settings Settings
	var raw []byte
	err := reader.QueryRowContext(ctx, "SELECT value FROM preferences WHERE id=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	err = json.Unmarshal(raw, &settings)
	return settings, err
}

func ApplySettings(ctx context.Context, patch map[string]json.RawMessage, reset bool) (Settings, error) {
	var empty Settings
	if !reset && patch == nil {
		return empty, errors.New("expected a JSON settings object")
	}
	// Validate before creating a new store.
	if err := updateSettings(&empty, patch); err != nil {
		return Settings{}, err
	}
	path, err := settingsPath()
	if err != nil {
		return Settings{}, err
	}
	db, err := openLocalSQLite(path, true)
	if err != nil {
		return Settings{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS preferences (id INTEGER PRIMARY KEY CHECK (id=1), value TEXT NOT NULL)"); err != nil {
		return Settings{}, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO preferences VALUES (1, '{}')"); err != nil {
		return Settings{}, err
	}
	settings := Settings{}
	if !reset {
		settings, err = readSettings(ctx, tx)
		if err != nil {
			return Settings{}, err
		}
	}
	if err := updateSettings(&settings, patch); err != nil {
		return Settings{}, err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return Settings{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE preferences SET value=? WHERE id=1", string(raw)); err != nil {
		return Settings{}, err
	}
	return settings, tx.Commit()
}

func updateSettings(settings *Settings, patch map[string]json.RawMessage) error {
	for key, raw := range patch {
		var destination any
		switch key {
		case "target_agent":
			destination = &settings.TargetAgent
		case "workflow":
			destination = &settings.Workflow
		case "include_diff":
			destination = &settings.IncludeDiff
		case "record_usage":
			destination = &settings.RecordUsage
		default:
			return fmt.Errorf("unknown setting %q", key)
		}
		if err := json.Unmarshal(raw, destination); err != nil {
			return fmt.Errorf("invalid %s: %w", key, err)
		}
	}
	if target := settings.TargetAgent; target != nil {
		switch *target {
		case "antigravity", "claude", "codex", "cursor":
		default:
			return errors.New("target_agent must be antigravity, claude, codex, cursor, or null")
		}
	}
	if workflow := settings.Workflow; workflow != nil {
		if *workflow == "" {
			return errors.New("workflow must be general, continue, review, investigate, or null")
		}
		return workflow.Validate()
	}
	return nil
}

package harvester

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type CursorHarvester struct{}

func (CursorHarvester) Name() string { return "cursor" }

func cursorUserDir() (string, error) {
	if override := os.Getenv("HANDUFF_CURSOR_USER_DIR"); override != "" {
		return filepath.Abs(override)
	}
	base, err := os.UserConfigDir()
	return filepath.Join(base, "Cursor", "User"), err
}

type cursorComposerHead struct {
	ID          string `json:"composerId"`
	CreatedAt   int64  `json:"createdAt"`
	LastUpdated int64  `json:"lastUpdatedAt"`
}

type cursorBubble struct {
	ID   string `json:"bubbleId"`
	Type int    `json:"type"`
	Text string `json:"text"`
}

func (h CursorHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
	userDir, err := cursorUserDir()
	if err != nil {
		return nil, err
	}
	storage := filepath.Join(userDir, "workspaceStorage")
	entries, err := os.ReadDir(storage)
	if os.IsNotExist(err) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	global, err := openSessionDB(filepath.Join(userDir, "globalStorage", "state.vscdb"))
	if err != nil {
		return nil, err
	}
	defer global.Close()
	var latest *SessionState
	var scanErr error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(storage, entry.Name())
		metadata, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
		if err != nil {
			if !os.IsNotExist(err) {
				scanErr = err
			}
			continue
		}
		if !cursorWorkspaceMatches(metadata, workspaceDir) {
			continue
		}
		workspace, err := openSessionDB(filepath.Join(dir, "state.vscdb"))
		if err != nil {
			scanErr = err
			continue
		}
		latest, err = readCursorWorkspace(ctx, workspace, global, workspaceDir, latest)
		workspace.Close()
		if err != nil {
			scanErr = err
		}
	}
	if latest == nil {
		if scanErr != nil {
			return nil, scanErr
		}
		return nil, ErrNoSession
	}
	return latest, nil
}

func cursorWorkspaceMatches(metadata []byte, workspaceDir string) bool {
	var record struct {
		Folder    string `json:"folder"`
		Workspace string `json:"workspace"`
	}
	if json.Unmarshal(metadata, &record) != nil {
		return false
	}
	if workspaceMatches(fileURIPath(record.Folder), workspaceDir) {
		return true
	}
	path := fileURIPath(record.Workspace)
	if path == "" || !strings.EqualFold(filepath.Ext(path), ".code-workspace") {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var config struct {
		Folders []struct{ Path, URI string }
	}
	if json.Unmarshal(data, &config) != nil {
		return false
	}
	for _, folder := range config.Folders {
		root := fileURIPath(folder.URI)
		if folder.Path != "" {
			root = folder.Path
			if !filepath.IsAbs(root) && (runtime.GOOS != "windows" || filepath.VolumeName(root) == "") {
				root = filepath.Join(filepath.Dir(path), root)
			}
		}
		if workspaceMatches(root, workspaceDir) {
			return true
		}
	}
	return false
}

func readCursorWorkspace(ctx context.Context, workspace, global *sql.DB, workspaceDir string, latest *SessionState) (*SessionState, error) {
	var raw []byte
	if err := workspace.QueryRowContext(ctx, `SELECT value FROM ItemTable WHERE key = 'composer.composerData'`).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return latest, nil
		}
		return latest, err
	}
	var index struct {
		AllComposers []cursorComposerHead `json:"allComposers"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return latest, err
	}
	for _, head := range index.AllComposers {
		if err := ctx.Err(); err != nil {
			return latest, err
		}
		if head.ID == "" {
			continue
		}
		var composer struct {
			cursorComposerHead
			Headers      []cursorBubble `json:"fullConversationHeadersOnly"`
			Conversation []cursorBubble `json:"conversation"`
		}
		if !readCursorValue(ctx, global, workspace, "composerData:"+head.ID, &composer) {
			continue
		}
		updated := max(head.LastUpdated, composer.LastUpdated, head.CreatedAt, composer.CreatedAt)
		lastActive := time.UnixMilli(updated)
		if latest != nil && !lastActive.After(latest.LastUpdated) {
			continue
		}
		state := &SessionState{SessionID: head.ID, SourceHarness: "cursor", WorkspaceDir: workspaceDir, LastUpdated: lastActive}
		bubbles := composer.Headers
		if len(bubbles) == 0 {
			bubbles = composer.Conversation
		}
		for _, bubble := range bubbles {
			if err := ctx.Err(); err != nil {
				return latest, err
			}
			if bubble.Type != 1 && bubble.Type != 0 {
				continue
			}
			if bubble.Text == "" && bubble.ID != "" {
				readCursorValue(ctx, global, workspace, "bubbleId:"+head.ID+":"+bubble.ID, &bubble)
			}
			if prompt := strings.TrimSpace(bubble.Text); bubble.Type == 1 && prompt != "" {
				if state.Goal == "" {
					state.Goal = prompt
				}
				state.LastUserRequest = prompt
			}
		}
		if state.Goal != "" {
			latest = state
		}
	}
	return latest, nil
}

func readCursorValue(ctx context.Context, global, workspace *sql.DB, key string, value any) bool {
	for _, db := range []*sql.DB{global, workspace} {
		var raw []byte
		if err := db.QueryRowContext(ctx, `SELECT value FROM cursorDiskKV WHERE key = ?`, key).Scan(&raw); err == nil {
			return json.Unmarshal(raw, value) == nil
		}
	}
	return false
}

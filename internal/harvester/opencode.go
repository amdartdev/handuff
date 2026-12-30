package harvester

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func init() {
	Register(ProviderRegistration{
		Descriptor: ProviderDescriptor{
			ID:                "opencode",
			DisplayName:       "OpenCode",
			Kind:              "cli",
			DefaultAlternate:  "claude",
			TokenSource:       "opencode_message_tokens",
			StorageFormat:     "sqlite+json",
			EnvOverrides:      []string{"HANDUFF_OPENCODE_DATA_DIR", "XDG_DATA_HOME"},
			WindowExecutables: []string{"opencode.exe"},
			Capabilities: ProviderCapabilities{
				SessionHistory: true,
				TokenUsage:     true,
				ErrorTracking:  true,
			},
		},
		New: func() Harvester { return OpenCodeHarvester{} },
	})
}

// OpenCodeHarvester reads local session state from OpenCode's SQLite database
// (opencode.db) or legacy JSON storage layout.
type OpenCodeHarvester struct{}

func (OpenCodeHarvester) Name() string { return "opencode" }

func opencodeDataDirs() []string {
	if override := strings.TrimSpace(os.Getenv("HANDUFF_OPENCODE_DATA_DIR")); override != "" {
		if abs, err := filepath.Abs(override); err == nil {
			return []string{abs}
		}
		return []string{override}
	}
	var dirs []string
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "opencode"))
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if home != "" {
			dirs = append(dirs, filepath.Join(home, ".local", "share", "opencode"))
		}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			dirs = append(dirs, filepath.Join(local, "opencode"))
		}
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			dirs = append(dirs, filepath.Join(appdata, "opencode"))
		}
	case "darwin":
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, "Library", "Application Support", "opencode"),
				filepath.Join(home, ".local", "share", "opencode"),
			)
		}
	default:
		if home != "" {
			dirs = append(dirs, filepath.Join(home, ".local", "share", "opencode"))
		}
	}
	return dedupePaths(dirs)
}

func dedupePaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		clean := filepath.Clean(p)
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(clean)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	return out
}

func (h OpenCodeHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
	var latest *SessionState
	var scanErr error

	for _, dir := range opencodeDataDirs() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dbPath := filepath.Join(dir, "opencode.db")
		if _, err := os.Stat(dbPath); err == nil {
			state, err := readOpenCodeSQLite(ctx, dbPath, workspaceDir)
			if err != nil {
				scanErr = err
			} else if state != nil && (latest == nil || state.LastUpdated.After(latest.LastUpdated)) {
				latest = state
			}
		}
		// Fallback to legacy JSON storage if present
		legacyState, err := readOpenCodeLegacyJSON(ctx, dir, workspaceDir)
		if err != nil {
			scanErr = err
		} else if legacyState != nil && (latest == nil || legacyState.LastUpdated.After(latest.LastUpdated)) {
			latest = legacyState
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

func readOpenCodeSQLite(ctx context.Context, dbPath, workspaceDir string) (*SessionState, error) {
	db, err := openSessionDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	matchedProjects := make(map[string]bool)
	if rows, err := db.QueryContext(ctx, `SELECT id, worktree FROM project`); err == nil {
		for rows.Next() {
			var id, worktree string
			if rows.Scan(&id, &worktree) == nil && workspaceMatches(worktree, workspaceDir) {
				matchedProjects[id] = true
			}
		}
		rows.Close()
	}
	if rows, err := db.QueryContext(ctx, `SELECT project_id, directory FROM worktree`); err == nil {
		for rows.Next() {
			var projectID, directory string
			if rows.Scan(&projectID, &directory) == nil && workspaceMatches(directory, workspaceDir) {
				matchedProjects[projectID] = true
			}
		}
		rows.Close()
	}

	tables := sqliteTableSet(ctx, db)
	var latest *SessionState
	var queryErr error

	if tables["session_v2"] {
		state, err := readOpenCodeSQLiteV2(ctx, db, matchedProjects, workspaceDir)
		if err != nil {
			queryErr = err
		} else if state != nil && (latest == nil || state.LastUpdated.After(latest.LastUpdated)) {
			latest = state
		}
	}
	if tables["session"] {
		state, err := readOpenCodeSQLiteV1(ctx, db, matchedProjects, workspaceDir)
		if err != nil {
			queryErr = err
		} else if state != nil && (latest == nil || state.LastUpdated.After(latest.LastUpdated)) {
			latest = state
		}
	}

	if latest != nil {
		return latest, nil
	}
	return nil, queryErr
}

func sqliteTableSet(ctx context.Context, db *sql.DB) map[string]bool {
	tables := make(map[string]bool)
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return tables
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			tables[name] = true
		}
	}
	return tables
}

func readOpenCodeSQLiteV2(ctx context.Context, db *sql.DB, matchedProjects map[string]bool, workspaceDir string) (*SessionState, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, project_id, COALESCE(title, ''), directory, COALESCE(path, ''),
		COALESCE(cost, 0), COALESCE(tokens_input, 0), COALESCE(tokens_output, 0), COALESCE(tokens_reasoning, 0),
		COALESCE(tokens_cache_read, 0), COALESCE(tokens_cache_write, 0), time_updated
		FROM session_v2 ORDER BY time_updated DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessionID, title string
	var sessionCost float64
	var tokIn, tokOut, tokReason, tokCacheRead, tokCacheWrite, updatedMS int64
	for rows.Next() {
		var id, projectID, sTitle, directory, path string
		var cost float64
		var ti, to, tr, tcr, tcw, ts int64
		if err := rows.Scan(&id, &projectID, &sTitle, &directory, &path, &cost, &ti, &to, &tr, &tcr, &tcw, &ts); err != nil {
			continue
		}
		if matchedProjects[projectID] || workspaceMatches(directory, workspaceDir) || workspaceMatches(path, workspaceDir) {
			sessionID = id
			title = strings.TrimSpace(sTitle)
			sessionCost = cost
			tokIn, tokOut, tokReason, tokCacheRead, tokCacheWrite = ti, to, tr, tcr, tcw
			updatedMS = ts
			break
		}
	}
	if sessionID == "" {
		return nil, nil
	}

	state := &SessionState{
		SessionID:     sessionID,
		SourceHarness: "opencode",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   opencodeTimestamp(updatedMS),
	}
	if sessionCost > 0 {
		state.EstimatedCost = sessionCost
	}

	userMsgIDs := make(map[string]bool)
	if msgRows, err := db.QueryContext(ctx, `SELECT id, type, data, time_created FROM session_message WHERE session_id = ? ORDER BY seq ASC, time_created ASC`, sessionID); err == nil {
		for msgRows.Next() {
			var msgID, msgType string
			var raw []byte
			var createdMS int64
			if msgRows.Scan(&msgID, &msgType, &raw, &createdMS) != nil {
				continue
			}
			role := applyOpenCodeMessageData(raw, msgType, createdMS, state)
			if role == "user" {
				userMsgIDs[msgID] = true
			}
		}
		msgRows.Close()
	}

	if partRows, err := db.QueryContext(ctx, `SELECT message_id, type, data FROM session_part WHERE session_id = ? ORDER BY time_created ASC, ordinal ASC`, sessionID); err == nil {
		for partRows.Next() {
			var msgID, partType string
			var raw []byte
			if partRows.Scan(&msgID, &partType, &raw) != nil {
				continue
			}
			applyOpenCodePartData(raw, partType, userMsgIDs[msgID], state)
		}
		partRows.Close()
	}

	sessionTokens := int(tokIn + tokOut + tokReason + tokCacheRead + tokCacheWrite)
	if sessionTokens > 0 && (!state.TokensKnown || sessionTokens > state.TokensBurned) {
		state.TokensKnown = true
		state.TokensBurned = sessionTokens
		if state.TokenObservedAt.IsZero() && !state.LastUpdated.IsZero() {
			state.TokenObservedAt = state.LastUpdated.UTC()
		}
	}

	if state.Goal == "" && title != "" {
		state.Goal = title
	}
	if state.Goal == "" {
		return nil, nil
	}
	return state, nil
}

func readOpenCodeSQLiteV1(ctx context.Context, db *sql.DB, matchedProjects map[string]bool, workspaceDir string) (*SessionState, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, project_id, COALESCE(title, ''), directory, time_updated FROM session ORDER BY time_updated DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessionID, title string
	var updatedMS int64
	for rows.Next() {
		var id, projectID, sTitle, directory string
		var ts int64
		if err := rows.Scan(&id, &projectID, &sTitle, &directory, &ts); err != nil {
			continue
		}
		if matchedProjects[projectID] || workspaceMatches(directory, workspaceDir) {
			sessionID = id
			title = strings.TrimSpace(sTitle)
			updatedMS = ts
			break
		}
	}
	if sessionID == "" {
		return nil, nil
	}

	state := &SessionState{
		SessionID:     sessionID,
		SourceHarness: "opencode",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   opencodeTimestamp(updatedMS),
	}

	userMsgIDs := make(map[string]bool)
	if msgRows, err := db.QueryContext(ctx, `SELECT id, data, time_created FROM message WHERE session_id = ? ORDER BY time_created ASC`, sessionID); err == nil {
		for msgRows.Next() {
			var msgID string
			var raw []byte
			var createdMS int64
			if msgRows.Scan(&msgID, &raw, &createdMS) != nil {
				continue
			}
			role := applyOpenCodeMessageData(raw, "", createdMS, state)
			if role == "user" {
				userMsgIDs[msgID] = true
			}
		}
		msgRows.Close()
	}

	if partRows, err := db.QueryContext(ctx, `SELECT message_id, data FROM part WHERE session_id = ? ORDER BY time_created ASC`, sessionID); err == nil {
		for partRows.Next() {
			var msgID string
			var raw []byte
			if partRows.Scan(&msgID, &raw) != nil {
				continue
			}
			applyOpenCodePartData(raw, "", userMsgIDs[msgID], state)
		}
		partRows.Close()
	}

	if state.Goal == "" && title != "" {
		state.Goal = title
	}
	if state.Goal == "" {
		return nil, nil
	}
	return state, nil
}

func opencodeTimestamp(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	// OpenCode stores epoch milliseconds (values > 1e12); handle seconds defensively.
	if v > 1_000_000_000_000 {
		return time.UnixMilli(v)
	}
	return time.Unix(v, 0)
}

func applyOpenCodeMessageData(raw []byte, msgType string, createdMS int64, state *SessionState) string {
	var msg struct {
		Role     string          `json:"role"`
		Text     string          `json:"text"`
		Error    json.RawMessage `json:"error"`
		Metadata *struct {
			DisplayText string `json:"displayText"`
		} `json:"metadata"`
		Tokens *struct {
			Input     int `json:"input"`
			Output    int `json:"output"`
			Reasoning int `json:"reasoning"`
			Cache     *struct {
				Read  int `json:"read"`
				Write int `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return strings.ToLower(strings.TrimSpace(msgType))
	}
	role := strings.ToLower(strings.TrimSpace(msg.Role))
	if role == "" {
		role = strings.ToLower(strings.TrimSpace(msgType))
	}
	if role == "user" {
		text := strings.TrimSpace(msg.Text)
		if text == "" && msg.Metadata != nil {
			text = strings.TrimSpace(msg.Metadata.DisplayText)
		}
		if text != "" {
			if state.Goal == "" {
				state.Goal = text
			}
			state.LastUserRequest = text
		}
	}
	if errMsg := extractOpenCodeError(msg.Error); errMsg != "" {
		state.LastErrors = appendRecentError(state.LastErrors, errMsg)
	}
	if msg.Tokens != nil {
		total := msg.Tokens.Input + msg.Tokens.Output + msg.Tokens.Reasoning
		if msg.Tokens.Cache != nil {
			total += msg.Tokens.Cache.Read + msg.Tokens.Cache.Write
		}
		if total >= 0 {
			state.TokensKnown = true
			state.TokensBurned += total
			if ts := opencodeTimestamp(createdMS); !ts.IsZero() {
				state.TokenObservedAt = ts.UTC()
			}
		}
	}
	return role
}

func applyOpenCodePartData(raw []byte, partType string, isUser bool, state *SessionState) {
	var part struct {
		Type  string `json:"type"`
		Text  string `json:"text"`
		State *struct {
			Status string          `json:"status"`
			Error  json.RawMessage `json:"error"`
		} `json:"state"`
	}
	if json.Unmarshal(raw, &part) != nil {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(part.Type))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(partType))
	}
	switch kind {
	case "text":
		if isUser {
			if text := strings.TrimSpace(part.Text); text != "" {
				if state.Goal == "" {
					state.Goal = text
				}
				state.LastUserRequest = text
			}
		}
	case "tool":
		if part.State != nil {
			errMsg := extractOpenCodeError(part.State.Error)
			if strings.EqualFold(part.State.Status, "error") || errMsg != "" {
				if errMsg != "" {
					state.LastErrors = appendRecentError(state.LastErrors, errMsg)
				}
			}
		}
	}
}

func extractOpenCodeError(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var obj struct {
		Message string `json:"message"`
		Error   string `json:"error"`
		Name    string `json:"name"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if m := strings.TrimSpace(obj.Message); m != "" {
			return m
		}
		if e := strings.TrimSpace(obj.Error); e != "" {
			return e
		}
		return strings.TrimSpace(obj.Name)
	}
	return ""
}

func readOpenCodeLegacyJSON(ctx context.Context, dataDir, workspaceDir string) (*SessionState, error) {
	sessionInfoDir := filepath.Join(dataDir, "storage", "session", "info")
	entries, err := os.ReadDir(sessionInfoDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var latest *SessionState
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(sessionInfoDir, entry.Name()))
		if err != nil {
			continue
		}
		var info struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Directory string `json:"directory"`
			Time      struct {
				Updated int64 `json:"updated"`
				Created int64 `json:"created"`
			} `json:"time"`
		}
		if json.Unmarshal(raw, &info) != nil || !workspaceMatches(info.Directory, workspaceDir) {
			continue
		}
		ts := opencodeTimestamp(max(info.Time.Updated, info.Time.Created))
		if latest != nil && !ts.After(latest.LastUpdated) {
			continue
		}
		state := &SessionState{
			SessionID:     info.ID,
			SourceHarness: "opencode",
			WorkspaceDir:  workspaceDir,
			LastUpdated:   ts,
		}
		msgDir := filepath.Join(dataDir, "storage", "message", info.ID)
		if msgs, err := os.ReadDir(msgDir); err == nil {
			for _, m := range msgs {
				if !m.Type().IsRegular() || filepath.Ext(m.Name()) != ".json" {
					continue
				}
				mRaw, err := os.ReadFile(filepath.Join(msgDir, m.Name()))
				if err != nil {
					continue
				}
				var mMeta struct {
					ID   string `json:"id"`
					Time struct {
						Created int64 `json:"created"`
					} `json:"time"`
				}
				_ = json.Unmarshal(mRaw, &mMeta)
				role := applyOpenCodeMessageData(mRaw, "", mMeta.Time.Created, state)
				if mMeta.ID != "" {
					partDir := filepath.Join(dataDir, "storage", "part", mMeta.ID)
					if parts, err := os.ReadDir(partDir); err == nil {
						for _, p := range parts {
							if pRaw, err := os.ReadFile(filepath.Join(partDir, p.Name())); err == nil {
								applyOpenCodePartData(pRaw, "", role == "user", state)
							}
						}
					}
				}
			}
		}
		if state.Goal == "" && strings.TrimSpace(info.Title) != "" {
			state.Goal = strings.TrimSpace(info.Title)
		}
		if state.Goal != "" {
			latest = state
		}
	}
	return latest, nil
}

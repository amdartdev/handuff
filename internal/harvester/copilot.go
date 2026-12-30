package harvester

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	Register(ProviderRegistration{
		Descriptor: ProviderDescriptor{
			ID:                "copilot",
			DisplayName:       "GitHub Copilot",
			Kind:              "extension",
			DefaultAlternate:  "claude",
			TokenSource:       "copilot_usage_record",
			StorageFormat:     "json+jsonl",
			EnvOverrides:      []string{"HANDUFF_COPILOT_DIR", "COPILOT_HOME", "HANDUFF_VSCODE_USER_DIR"},
			WindowExecutables: []string{"code.exe", "code - insiders.exe", "copilot.exe", "github.exe"},
			Capabilities: ProviderCapabilities{
				SessionHistory: true,
				TokenUsage:     true,
				ErrorTracking:  true,
			},
		},
		New: func() Harvester { return CopilotHarvester{} },
	})
}

// CopilotHarvester reads local sessions from both:
//  1. GitHub Copilot CLI / Desktop (~/.copilot/session-state/<id>/workspace.yaml + events.jsonl)
//  2. VS Code / VS Code Insiders Copilot Chat (<User>/workspaceStorage/<hash>/chatSessions/)
type CopilotHarvester struct{}

func (CopilotHarvester) Name() string { return "copilot" }

func copilotStateDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("HANDUFF_COPILOT_DIR")); override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", err
		}
		nested := filepath.Join(abs, "session-state")
		if info, statErr := os.Stat(nested); statErr == nil && info.IsDir() {
			return nested, nil
		}
		return abs, nil
	}
	if home := strings.TrimSpace(os.Getenv("COPILOT_HOME")); home != "" {
		abs, err := filepath.Abs(home)
		if err != nil {
			return "", err
		}
		return filepath.Join(abs, "session-state"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".copilot", "session-state"), nil
}

func vscodeUserDirs() ([]string, error) {
	if override := strings.TrimSpace(os.Getenv("HANDUFF_VSCODE_USER_DIR")); override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return nil, err
		}
		return []string{abs}, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return []string{
		filepath.Join(base, "Code", "User"),
		filepath.Join(base, "Code - Insiders", "User"),
	}, nil
}

func (h CopilotHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
	var latest *SessionState
	var scanErr error

	// 1. Scan GitHub Copilot CLI / Desktop sessions (~/.copilot/session-state/)
	if stateDir, err := copilotStateDir(); err == nil {
		cliLatest, cliErr := harvestCopilotCLI(ctx, stateDir, workspaceDir, latest)
		if cliErr != nil {
			scanErr = cliErr
		}
		if cliLatest != nil {
			latest = cliLatest
		}
	}

	// 2. Scan VS Code / VS Code Insiders Copilot Chat sessions
	if userDirs, err := vscodeUserDirs(); err == nil {
		for _, userDir := range userDirs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			storage := filepath.Join(userDir, "workspaceStorage")
			entries, err := os.ReadDir(storage)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				scanErr = err
				continue
			}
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
				if !vscodeWorkspaceMatches(metadata, workspaceDir) {
					continue
				}
				latest, err = readCopilotChatSessions(ctx, filepath.Join(dir, "chatSessions"), workspaceDir, latest)
				if err != nil {
					scanErr = err
				}
			}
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

type copilotWorkspaceMeta struct {
	ID        string
	CWD       string
	GitRoot   string
	Name      string
	UpdatedAt time.Time
}

func parseCopilotWorkspaceYAML(path string) (copilotWorkspaceMeta, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return copilotWorkspaceMeta{}, err
	}
	var meta copilotWorkspaceMeta
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		switch strings.TrimSpace(key) {
		case "id":
			meta.ID = val
		case "cwd":
			meta.CWD = stripWindowsExtendedPrefix(val)
		case "git_root":
			meta.GitRoot = stripWindowsExtendedPrefix(val)
		case "name":
			meta.Name = val
		case "updated_at":
			if ts, err := time.Parse(time.RFC3339Nano, val); err == nil {
				meta.UpdatedAt = ts
			}
		}
	}
	return meta, nil
}

func harvestCopilotCLI(ctx context.Context, stateDir, workspaceDir string, latest *SessionState) (*SessionState, error) {
	entries, err := os.ReadDir(stateDir)
	if os.IsNotExist(err) {
		return latest, nil
	}
	if err != nil {
		return latest, err
	}
	var scanErr error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return latest, err
		}
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		sessionDir := filepath.Join(stateDir, entry.Name())
		eventsPath := filepath.Join(sessionDir, "events.jsonl")
		evInfo, evErr := os.Stat(eventsPath)
		if evErr != nil || evInfo.IsDir() {
			continue
		}
		meta, _ := parseCopilotWorkspaceYAML(filepath.Join(sessionDir, "workspace.yaml"))
		directMatch := workspaceMatches(meta.CWD, workspaceDir) || workspaceMatches(meta.GitRoot, workspaceDir)
		// Copilot chats started outside a repo (e.g. ~/.copilot/chats/...) can attach a workspace folder inside events.jsonl.
		chatsRoot := strings.ToLower(filepath.ToSlash(filepath.Join(filepath.Dir(stateDir), "chats")))
		cwdSlash := strings.ToLower(filepath.ToSlash(meta.CWD))
		isScratchChat := !directMatch && (meta.CWD == "" || strings.HasPrefix(cwdSlash, chatsRoot+"/") || strings.Contains(cwdSlash, "/.copilot/chats/"))
		if !directMatch && !isScratchChat {
			continue
		}

		candidateTime := evInfo.ModTime()
		if meta.UpdatedAt.After(candidateTime) {
			candidateTime = meta.UpdatedAt
		}
		if latest != nil && !candidateTime.After(latest.LastUpdated) {
			continue
		}

		state, matched, err := readCopilotCLIEvents(ctx, eventsPath, entry.Name(), meta, workspaceDir, candidateTime, directMatch)
		if err != nil {
			scanErr = err
			continue
		}
		if matched && state != nil && state.Goal != "" && (latest == nil || state.LastUpdated.After(latest.LastUpdated)) {
			latest = state
		}
	}
	return latest, scanErr
}

func readCopilotCLIEvents(ctx context.Context, path, fallbackID string, meta copilotWorkspaceMeta, workspaceDir string, modTime time.Time, matched bool) (*SessionState, bool, error) {
	sessionID := meta.ID
	if sessionID == "" {
		sessionID = fallbackID
	}
	state := &SessionState{
		SessionID:     sessionID,
		SourceHarness: "copilot",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   modTime,
	}

	err := readJSONLines(ctx, path, func(line []byte) bool {
		var ev struct {
			Type      string          `json:"type"`
			Timestamp string          `json:"timestamp"`
			Data      json.RawMessage `json:"data"`
		}
		if json.Unmarshal(line, &ev) != nil {
			return true
		}
		var evTime time.Time
		if ev.Timestamp != "" {
			if ts, err := time.Parse(time.RFC3339Nano, ev.Timestamp); err == nil {
				evTime = ts
				if ts.After(state.LastUpdated) {
					state.LastUpdated = ts
				}
			}
		}

		switch ev.Type {
		case "session.start":
			var start struct {
				SessionID string `json:"sessionId"`
				Context   *struct {
					CWD string `json:"cwd"`
				} `json:"context"`
			}
			if json.Unmarshal(ev.Data, &start) == nil {
				if start.SessionID != "" {
					state.SessionID = start.SessionID
				}
				if !matched && start.Context != nil && workspaceMatches(start.Context.CWD, workspaceDir) {
					matched = true
				}
			}

		case "user.message":
			var msg struct {
				Content            string `json:"content"`
				TransformedContent string `json:"transformedContent"`
				Attachments        []struct {
					Type string `json:"type"`
					Path string `json:"path"`
				} `json:"attachments"`
			}
			if json.Unmarshal(ev.Data, &msg) == nil {
				if !matched {
					for _, att := range msg.Attachments {
						if att.Path != "" && workspaceMatches(att.Path, workspaceDir) {
							matched = true
							break
						}
					}
				}
				text := strings.TrimSpace(msg.Content)
				if text != "" {
					if state.Goal == "" {
						state.Goal = text
					}
					state.LastUserRequest = text
				}
			}

		case "session.usage_record":
			var rec struct {
				Usage *struct {
					InputTokens      int `json:"inputTokens"`
					OutputTokens     int `json:"outputTokens"`
					CacheReadTokens  int `json:"cacheReadTokens"`
					CacheWriteTokens int `json:"cacheWriteTokens"`
					ReasoningTokens  int `json:"reasoningTokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(ev.Data, &rec) == nil && rec.Usage != nil {
				total := rec.Usage.InputTokens + rec.Usage.OutputTokens +
					rec.Usage.CacheReadTokens + rec.Usage.CacheWriteTokens + rec.Usage.ReasoningTokens
				if total >= 0 {
					state.TokensKnown = true
					state.TokensBurned += total
					if !evTime.IsZero() {
						state.TokenObservedAt = evTime.UTC()
					}
				}
			}

		case "tool.execution_complete":
			var tool struct {
				Success *bool  `json:"success"`
				Error   string `json:"error"`
				Result  *struct {
					Content string `json:"content"`
				} `json:"result"`
			}
			if json.Unmarshal(ev.Data, &tool) == nil && tool.Success != nil && !*tool.Success {
				errMsg := strings.TrimSpace(tool.Error)
				if errMsg == "" && tool.Result != nil {
					errMsg = strings.TrimSpace(tool.Result.Content)
				}
				if errMsg != "" {
					state.LastErrors = appendRecentError(state.LastErrors, errMsg)
				}
			}
		}
		return true
	})

	if state.Goal == "" && meta.Name != "" {
		state.Goal = meta.Name
	}
	return state, matched, err
}

type copilotRequest struct {
	Timestamp int64 `json:"timestamp"`
	Message   struct {
		Text string `json:"text"`
	} `json:"message"`
	Result *struct {
		ErrorDetails *struct {
			Message string `json:"message"`
		} `json:"errorDetails"`
	} `json:"result"`
}

type copilotSessionDoc struct {
	SessionID       string           `json:"sessionId"`
	CreationDate    int64            `json:"creationDate"`
	LastMessageDate int64            `json:"lastMessageDate"`
	Requests        []copilotRequest `json:"requests"`
}

func readCopilotChatSessions(ctx context.Context, sessionsDir, workspaceDir string, latest *SessionState) (*SessionState, error) {
	files, err := os.ReadDir(sessionsDir)
	if os.IsNotExist(err) {
		return latest, nil
	}
	if err != nil {
		return latest, err
	}
	var scanErr error
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return latest, err
		}
		if !file.Type().IsRegular() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(file.Name()))
		if ext != ".json" && ext != ".jsonl" {
			continue
		}
		info, err := file.Info()
		if err != nil || (latest != nil && !info.ModTime().After(latest.LastUpdated)) {
			continue
		}
		fullPath := filepath.Join(sessionsDir, file.Name())
		var doc copilotSessionDoc
		if ext == ".jsonl" {
			doc, err = readCopilotJSONL(ctx, fullPath)
		} else {
			doc, err = readCopilotJSON(fullPath)
		}
		if err != nil {
			scanErr = err
			continue
		}
		state := buildCopilotState(doc, strings.TrimSuffix(file.Name(), ext), workspaceDir, info.ModTime())
		if state != nil && state.Goal != "" && (latest == nil || state.LastUpdated.After(latest.LastUpdated)) {
			latest = state
		}
	}
	return latest, scanErr
}

func readCopilotJSON(path string) (copilotSessionDoc, error) {
	var doc copilotSessionDoc
	raw, err := os.ReadFile(path)
	if err != nil {
		return doc, err
	}
	err = json.Unmarshal(raw, &doc)
	return doc, err
}

func readCopilotJSONL(ctx context.Context, path string) (copilotSessionDoc, error) {
	var doc copilotSessionDoc
	err := readJSONLines(ctx, path, func(line []byte) bool {
		var entry struct {
			Kind int             `json:"kind"`
			K    json.RawMessage `json:"k"`
			V    json.RawMessage `json:"v"`
		}
		if json.Unmarshal(line, &entry) != nil {
			return true
		}
		if entry.Kind == 0 {
			_ = json.Unmarshal(entry.V, &doc)
			return true
		}
		key := copilotMutationKey(entry.K)
		switch key {
		case "requests":
			var reqs []copilotRequest
			if json.Unmarshal(entry.V, &reqs) == nil && len(reqs) > 0 {
				doc.Requests = append(doc.Requests, reqs...)
			} else {
				var single copilotRequest
				if json.Unmarshal(entry.V, &single) == nil && strings.TrimSpace(single.Message.Text) != "" {
					doc.Requests = append(doc.Requests, single)
				}
			}
		case "lastMessageDate":
			var ts int64
			if json.Unmarshal(entry.V, &ts) == nil && ts > doc.LastMessageDate {
				doc.LastMessageDate = ts
			}
		}
		return true
	})
	return doc, err
}

func copilotMutationKey(raw json.RawMessage) string {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain
	}
	var path []any
	if json.Unmarshal(raw, &path) == nil && len(path) > 0 {
		if first, ok := path[0].(string); ok {
			return first
		}
	}
	return ""
}

func buildCopilotState(doc copilotSessionDoc, fallbackID, workspaceDir string, modTime time.Time) *SessionState {
	sessionID := strings.TrimSpace(doc.SessionID)
	if sessionID == "" {
		sessionID = fallbackID
	}
	latestMS := max(doc.LastMessageDate, doc.CreationDate)
	state := &SessionState{
		SessionID:     sessionID,
		SourceHarness: "copilot",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   modTime,
	}
	for _, req := range doc.Requests {
		if req.Timestamp > latestMS {
			latestMS = req.Timestamp
		}
		if text := strings.TrimSpace(req.Message.Text); text != "" {
			if state.Goal == "" {
				state.Goal = text
			}
			state.LastUserRequest = text
		}
		if req.Result != nil && req.Result.ErrorDetails != nil {
			if msg := strings.TrimSpace(req.Result.ErrorDetails.Message); msg != "" {
				state.LastErrors = appendRecentError(state.LastErrors, msg)
			}
		}
	}
	if latestMS > 0 {
		if ts := time.UnixMilli(latestMS); ts.After(state.LastUpdated) {
			state.LastUpdated = ts
		}
	}
	return state
}

package harvester

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
			ID:                "gemini-cli",
			DisplayName:       "Gemini CLI",
			Kind:              "cli",
			DefaultAlternate:  "codex",
			TokenSource:       "gemini_chat_tokens",
			StorageFormat:     "json+jsonl",
			EnvOverrides:      []string{"HANDUFF_GEMINI_CLI_DIR", "GEMINI_CLI_HOME"},
			WindowExecutables: []string{"gemini.exe"},
			Capabilities: ProviderCapabilities{
				SessionHistory: true,
				TokenUsage:     true,
				ErrorTracking:  true,
			},
		},
		New: func() Harvester { return GeminiCLIHarvester{} },
	})
}

// GeminiCLIHarvester reads local session histories stored by Google's Gemini CLI
// under ~/.gemini/tmp/<project_hash>/chats/ (and logs.json fallback).
type GeminiCLIHarvester struct{}

func (GeminiCLIHarvester) Name() string { return "gemini-cli" }

func geminiCLITmpDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("HANDUFF_GEMINI_CLI_DIR")); override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", err
		}
		tmp := filepath.Join(abs, "tmp")
		if info, statErr := os.Stat(tmp); statErr == nil && info.IsDir() {
			return tmp, nil
		}
		return abs, nil
	}
	if cliHome := strings.TrimSpace(os.Getenv("GEMINI_CLI_HOME")); cliHome != "" {
		abs, err := filepath.Abs(cliHome)
		if err != nil {
			return "", err
		}
		nested := filepath.Join(abs, ".gemini", "tmp")
		if info, statErr := os.Stat(nested); statErr == nil && info.IsDir() {
			return nested, nil
		}
		return filepath.Join(abs, "tmp"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gemini", "tmp"), nil
}

func (h GeminiCLIHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
	tmpDir, err := geminiCLITmpDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(tmpDir)
	if os.IsNotExist(err) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}

	hashes := workspaceHashes(workspaceDir)
	var latest *SessionState
	var scanErr error

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		projectDir := filepath.Join(tmpDir, entry.Name())
		if !geminiProjectMatches(projectDir, entry.Name(), workspaceDir, hashes) {
			continue
		}
		state, err := readGeminiProject(ctx, projectDir, workspaceDir, latest)
		if err != nil {
			scanErr = err
			continue
		}
		if state != nil {
			latest = state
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

func workspaceHashes(workspaceDir string) map[string]bool {
	out := make(map[string]bool)
	add := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		for _, candidate := range []string{clean, filepath.ToSlash(clean)} {
			sum := sha256.Sum256([]byte(candidate))
			out[hex.EncodeToString(sum[:])] = true
			if runtime.GOOS == "windows" {
				lowerSum := sha256.Sum256([]byte(strings.ToLower(candidate)))
				out[hex.EncodeToString(lowerSum[:])] = true
			}
		}
	}
	add(workspaceDir)
	if root := findGitRoot(workspaceDir); root != "" {
		add(root)
	}
	return out
}

func geminiProjectMatches(projectDir, dirName, workspaceDir string, hashes map[string]bool) bool {
	if raw, err := os.ReadFile(filepath.Join(projectDir, ".project_root")); err == nil {
		if root := strings.TrimSpace(string(raw)); root != "" {
			return workspaceMatches(root, workspaceDir)
		}
	}
	return hashes[strings.ToLower(dirName)]
}

func readGeminiProject(ctx context.Context, projectDir, workspaceDir string, latest *SessionState) (*SessionState, error) {
	var scanErr error
	chatsDir := filepath.Join(projectDir, "chats")
	if files, err := os.ReadDir(chatsDir); err == nil {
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
			fullPath := filepath.Join(chatsDir, file.Name())
			var state *SessionState
			if ext == ".jsonl" {
				state, err = readGeminiJSONLSession(ctx, fullPath, file.Name(), workspaceDir, info.ModTime())
			} else {
				state, err = readGeminiJSONSession(fullPath, file.Name(), workspaceDir, info.ModTime())
			}
			if err != nil {
				scanErr = err
				continue
			}
			if state != nil && state.Goal != "" && (latest == nil || state.LastUpdated.After(latest.LastUpdated)) {
				latest = state
			}
		}
	}

	if latest == nil {
		if logState, err := readGeminiLogsJSON(filepath.Join(projectDir, "logs.json"), workspaceDir); err == nil && logState != nil {
			latest = logState
		}
	}
	if latest == nil && scanErr != nil {
		return nil, scanErr
	}
	return latest, nil
}

type geminiTokens struct {
	Input    int `json:"input"`
	Output   int `json:"output"`
	Cached   int `json:"cached"`
	Thoughts int `json:"thoughts"`
	Tool     int `json:"tool"`
	Total    int `json:"total"`
}

func (t *geminiTokens) sum() int {
	if t == nil {
		return 0
	}
	if t.Total > 0 {
		return t.Total
	}
	return t.Input + t.Output + t.Cached + t.Thoughts + t.Tool
}

type geminiToolCall struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

type geminiMessage struct {
	Type      string           `json:"type"` // "user", "gemini", "error"
	Role      string           `json:"role"` // checkpoint format: "user", "model"
	Timestamp string           `json:"timestamp"`
	Content   json.RawMessage  `json:"content"`
	Parts     []geminiTextPart `json:"parts"`
	Tokens    *geminiTokens    `json:"tokens"`
	ToolCalls []geminiToolCall `json:"toolCalls"`
}

type geminiTextPart struct {
	Text string `json:"text"`
}

func extractGeminiContent(content json.RawMessage, parts []geminiTextPart) string {
	var plain string
	if len(content) > 0 && json.Unmarshal(content, &plain) == nil {
		return strings.TrimSpace(plain)
	}
	var contentParts []geminiTextPart
	if len(content) > 0 && json.Unmarshal(content, &contentParts) == nil && len(contentParts) > 0 {
		parts = contentParts
	}
	var texts []string
	for _, p := range parts {
		if t := strings.TrimSpace(p.Text); t != "" {
			texts = append(texts, t)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

func applyGeminiMessage(msg geminiMessage, state *SessionState) {
	role := strings.ToLower(strings.TrimSpace(msg.Type))
	if role == "" {
		role = strings.ToLower(strings.TrimSpace(msg.Role))
	}
	text := extractGeminiContent(msg.Content, msg.Parts)
	switch role {
	case "user":
		if text != "" {
			if state.Goal == "" {
				state.Goal = text
			}
			state.LastUserRequest = text
		}
	case "error":
		if text != "" {
			state.LastErrors = appendRecentError(state.LastErrors, text)
		}
	}
	if msg.Tokens != nil {
		if total := msg.Tokens.sum(); total >= 0 {
			state.TokensKnown = true
			state.TokensBurned += total
			if ts, err := time.Parse(time.RFC3339Nano, msg.Timestamp); err == nil {
				state.TokenObservedAt = ts.UTC()
			}
		}
	}
	for _, tc := range msg.ToolCalls {
		if strings.EqualFold(tc.Status, "error") || strings.EqualFold(tc.Status, "failed") || tc.Error != "" {
			errMsg := strings.TrimSpace(tc.Error)
			if errMsg == "" {
				errMsg = tc.Name + " failed"
			}
			state.LastErrors = appendRecentError(state.LastErrors, errMsg)
		}
	}
}

func readGeminiJSONSession(path, fallbackID, workspaceDir string, modTime time.Time) (*SessionState, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		SessionID   string          `json:"sessionId"`
		LastUpdated string          `json:"lastUpdated"`
		Messages    []geminiMessage `json:"messages"`
		History     []geminiMessage `json:"history"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(doc.SessionID)
	if sessionID == "" {
		sessionID = strings.TrimSuffix(fallbackID, filepath.Ext(fallbackID))
	}
	lastUpdated := modTime
	if ts, err := time.Parse(time.RFC3339Nano, doc.LastUpdated); err == nil && ts.After(lastUpdated) {
		lastUpdated = ts
	}
	state := &SessionState{
		SessionID:     sessionID,
		SourceHarness: "gemini-cli",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   lastUpdated,
	}
	msgs := doc.Messages
	if len(msgs) == 0 {
		msgs = doc.History
	}
	for _, msg := range msgs {
		applyGeminiMessage(msg, state)
	}
	return state, nil
}

func readGeminiJSONLSession(ctx context.Context, path, fallbackID, workspaceDir string, modTime time.Time) (*SessionState, error) {
	state := &SessionState{
		SessionID:     strings.TrimSuffix(fallbackID, filepath.Ext(fallbackID)),
		SourceHarness: "gemini-cli",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   modTime,
	}
	err := readJSONLines(ctx, path, func(line []byte) bool {
		var record struct {
			SessionID string `json:"sessionId"`
			geminiMessage
		}
		if json.Unmarshal(line, &record) != nil {
			return true
		}
		if record.SessionID != "" {
			state.SessionID = record.SessionID
		}
		applyGeminiMessage(record.geminiMessage, state)
		return true
	})
	return state, err
}

func readGeminiLogsJSON(path, workspaceDir string) (*SessionState, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		SessionID string `json:"sessionId"`
		Timestamp any    `json:"timestamp"`
		Type      string `json:"type"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil || len(entries) == 0 {
		return nil, err
	}
	latestSession := ""
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].SessionID != "" {
			latestSession = entries[i].SessionID
			break
		}
	}
	state := &SessionState{
		SessionID:     latestSession,
		SourceHarness: "gemini-cli",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   info.ModTime(),
	}
	for _, entry := range entries {
		if latestSession != "" && entry.SessionID != latestSession {
			continue
		}
		if strings.EqualFold(entry.Type, "user") {
			if text := strings.TrimSpace(entry.Message); text != "" {
				if state.Goal == "" {
					state.Goal = text
				}
				state.LastUserRequest = text
			}
		}
	}
	if state.Goal == "" {
		return nil, nil
	}
	return state, nil
}

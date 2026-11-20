package harvester

import (
	"database/sql"
	"encoding/json"
	"fmt"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// TranscriptLine represents a single step in Antigravity's transcript.jsonl.
type TranscriptLine struct {
	StepIndex       int        `json:"step_index"`
	Source          string     `json:"source"`
	Type            string     `json:"type"`
	Status          string     `json:"status"`
	CreatedAt       string     `json:"created_at"`
	Model           string     `json:"model,omitempty"`
	InputTokens     int        `json:"input_tokens,omitempty"`
	OutputTokens    int        `json:"output_tokens,omitempty"`
	CacheReadTokens int        `json:"cache_read_tokens,omitempty"`
	Content         string     `json:"content,omitempty"`
	Thinking        string     `json:"thinking,omitempty"`
	ToolCalls       []ToolCall `json:"tool_calls,omitempty"`
}

type AntigravityHarvester struct{}

func NewAntigravityHarvester() *AntigravityHarvester {
	return &AntigravityHarvester{}
}

func (a *AntigravityHarvester) Name() string {
	return "antigravity"
}

func (a *AntigravityHarvester) Harvest(workspaceDir string) (*SessionState, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, ".gemini", "antigravity")
	database := filepath.Join(root, "conversation_summaries.db")
	if _, err := os.Stat(database); err != nil {
		return nil, err
	}
	path := filepath.ToSlash(database)
	if runtime.GOOS == "windows" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT conversation_id, workspace_uris FROM conversation_summaries
  ORDER BY last_modified_time DESC, conversation_id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, workspaces string
		if err := rows.Scan(&id, &workspaces); err != nil {
			return nil, err
		}
		if !filepath.IsLocal(id) || filepath.Base(id) != id || !matchesWorkspaceURI(workspaces, workspaceDir) {
			continue
		}
		transcript := filepath.Join(root, "brain", id, ".system_generated", "logs", "transcript.jsonl")
		state, err := readAntigravity(transcript, workspaceDir)
		if os.IsNotExist(err) {
			continue
		}
		return state, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("no transcript with matching workspace metadata")
}

func matchesWorkspaceURI(raw, workspaceDir string) bool {
	var uris []string
	if json.Unmarshal([]byte(raw), &uris) != nil {
		return false
	}
	for _, value := range uris {
		uri, err := url.Parse(value)
		if err != nil || uri.Scheme != "file" {
			continue
		}
		path := uri.Path
		if uri.Host != "" && !strings.EqualFold(uri.Host, "localhost") {
			if runtime.GOOS != "windows" {
				continue
			}
			path = "//" + uri.Host + path
		} else if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		if sameWorkspace(filepath.FromSlash(path), workspaceDir) {
			return true
		}
	}
	return false
}

func readAntigravity(path, workspaceDir string) (*SessionState, error) {
	state := &SessionState{SourceHarness: "antigravity", WorkspaceDir: workspaceDir}
	var lastUserPrompt string
	err := readJSONLines(path, func(line []byte) bool {
		var entry TranscriptLine
		if json.Unmarshal(line, &entry) != nil {
			return true
		}
		if timestamp, err := time.Parse(time.RFC3339Nano, entry.CreatedAt); err == nil && timestamp.After(state.LastUpdated) {
			state.LastUpdated = timestamp
		}
		state.TokensBurned += entry.InputTokens + entry.OutputTokens
		if entry.Type == "USER_INPUT" {
			if prompt := cleanUserRequest(entry.Content); prompt != "" {
				lastUserPrompt = prompt
				if state.Goal == "" {
					state.Goal = prompt
				}
			}
		}
		if entry.Status == "ERROR" && strings.TrimSpace(entry.Content) != "" {
			state.LastErrors = appendRecentError(state.LastErrors, entry.Content)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if state.LastUpdated.IsZero() {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		state.LastUpdated = info.ModTime()
	}
	state.NextAction = nextAction(lastUserPrompt)
	state.EstimatedCost = float64(state.TokensBurned) * 0.003 / 1000
	return state, nil
}
func cleanUserRequest(raw string) string {
	start := strings.Index(raw, "<USER_REQUEST>")
	end := strings.Index(raw, "</USER_REQUEST>")
	if start != -1 && end != -1 && end > start {
		return strings.TrimSpace(raw[start+len("<USER_REQUEST>") : end])
	}
	return strings.TrimSpace(raw)
}

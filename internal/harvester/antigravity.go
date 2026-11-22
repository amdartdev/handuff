package harvester

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

func (a *AntigravityHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, ".gemini", "antigravity")
	database := filepath.Join(root, "conversation_summaries.db")
	if _, err := os.Stat(database); err == nil {
		if state, err := a.harvestFromDB(ctx, database, root, workspaceDir); err == nil && state != nil {
			return state, nil
		}
	}
	return a.harvestFromBrainTranscripts(ctx, root, workspaceDir)
}

func (a *AntigravityHarvester) harvestFromDB(ctx context.Context, database, root, workspaceDir string) (*SessionState, error) {
	db, err := openSessionDB(database)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT conversation_id, workspace_uris FROM conversation_summaries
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
		state, err := readAntigravity(ctx, transcript, workspaceDir)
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

func (a *AntigravityHarvester) harvestFromBrainTranscripts(ctx context.Context, root, workspaceDir string) (*SessionState, error) {
	brainPath := filepath.Join(root, "brain")
	entries, err := os.ReadDir(brainPath)
	if err != nil {
		return nil, err
	}
	type dirInfo struct {
		name    string
		modTime time.Time
	}
	var dirs []dirInfo
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "tempmediaStorage" {
			info, err := entry.Info()
			if err == nil {
				dirs = append(dirs, dirInfo{name: entry.Name(), modTime: info.ModTime()})
			}
		}
	}
	slices.SortFunc(dirs, func(a, b dirInfo) int {
		if a.modTime.After(b.modTime) {
			return -1
		}
		if a.modTime.Before(b.modTime) {
			return 1
		}
		return 0
	})

	limit := min(len(dirs), 10)
	for _, d := range dirs[:limit] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		transcript := filepath.Join(brainPath, d.name, ".system_generated", "logs", "transcript.jsonl")
		if transcriptTouchesWorkspace(ctx, transcript, workspaceDir) {
			return readAntigravity(ctx, transcript, workspaceDir)
		}
	}
	return nil, fmt.Errorf("no transcript with matching workspace metadata")
}

func transcriptTouchesWorkspace(ctx context.Context, transcriptPath, workspaceDir string) bool {
	workspaceDir = filepath.Clean(workspaceDir)
	slashPath := filepath.ToSlash(workspaceDir)
	lowerWorkspace := strings.ToLower(workspaceDir)
	lowerSlash := strings.ToLower(slashPath)
	gitRoot := findGitRoot(workspaceDir)
	var lowerGitRoot, lowerGitSlash string
	if gitRoot != "" {
		lowerGitRoot = strings.ToLower(gitRoot)
		lowerGitSlash = strings.ToLower(filepath.ToSlash(gitRoot))
	}

	var matched bool
	linesScanned := 0
	_ = readJSONLines(ctx, transcriptPath, func(line []byte) bool {
		linesScanned++
		if linesScanned > 200 {
			return false
		}
		lowerLine := strings.ToLower(string(line))
		if strings.Contains(lowerLine, lowerWorkspace) || strings.Contains(lowerLine, lowerSlash) {
			matched = true
			return false
		}
		if gitRoot != "" && (strings.Contains(lowerLine, lowerGitRoot) || strings.Contains(lowerLine, lowerGitSlash)) {
			matched = true
			return false
		}
		return true
	})
	return matched
}

func matchesWorkspaceURI(raw, workspaceDir string) bool {
	var uris []string
	if json.Unmarshal([]byte(raw), &uris) != nil {
		return false
	}
	for _, value := range uris {
		p := fileURIPath(value)
		if p != "" && workspaceMatches(p, workspaceDir) {
			return true
		}
	}
	return false
}

func readAntigravity(ctx context.Context, path, workspaceDir string) (*SessionState, error) {
	state := &SessionState{SourceHarness: "antigravity", WorkspaceDir: workspaceDir}
	var lastUserPrompt string
	err := readJSONLines(ctx, path, func(line []byte) bool {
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
	state.LastUserRequest = lastUserPrompt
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

package harvester

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ClaudeHarvester struct{}

func (ClaudeHarvester) Name() string { return "claude" }

func (h ClaudeHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
	configDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		configDir = filepath.Join(home, ".claude")
	}
	projects := filepath.Join(configDir, "projects")
	dirs, err := os.ReadDir(projects)
	if err != nil {
		return nil, err
	}
	var latest *SessionState
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !dir.IsDir() {
			continue
		}
		project := filepath.Join(projects, dir.Name())
		files, err := os.ReadDir(project)
		if err != nil {
			continue
		}
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".jsonl" {
				continue
			}
			info, err := file.Info()
			if err != nil || (latest != nil && !info.ModTime().After(latest.LastUpdated)) {
				continue
			}
			state := &SessionState{SourceHarness: h.Name(), WorkspaceDir: workspaceDir, LastUpdated: info.ModTime()}
			if err := readClaudeSession(ctx, filepath.Join(project, file.Name()), state); err == nil && state.Goal != "" {
				latest = state
			}
		}
	}
	if latest == nil {
		return nil, fmt.Errorf("no transcript with a user prompt and matching workspace metadata")
	}
	return latest, nil
}

type claudeBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"is_error"`
}

func claudeBlocks(content json.RawMessage) []claudeBlock {
	var plain string
	if json.Unmarshal(content, &plain) == nil {
		return []claudeBlock{{Type: "text", Text: plain}}
	}
	var blocks []claudeBlock
	_ = json.Unmarshal(content, &blocks)
	return blocks
}

func readClaudeSession(ctx context.Context, path string, state *SessionState) error {
	var workspaceMatched bool
	usageByMessage := make(map[string]int)
	return readJSONLines(ctx, path, func(line []byte) bool {
		var record struct {
			Type        string `json:"type"`
			CWD         string `json:"cwd"`
			IsSidechain bool   `json:"isSidechain"`
			IsMeta      bool   `json:"isMeta"`
			Message     struct {
				ID      string          `json:"id"`
				Content json.RawMessage `json:"content"`
				Usage   struct {
					Input         int `json:"input_tokens"`
					Output        int `json:"output_tokens"`
					CacheRead     int `json:"cache_read_input_tokens"`
					CacheCreation int `json:"cache_creation_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &record) != nil || record.IsSidechain || record.IsMeta || (record.Type != "user" && record.Type != "assistant") {
			return true
		}
		if !workspaceMatched {
			if record.CWD == "" {
				return true
			}
			workspaceMatched = workspaceMatches(record.CWD, state.WorkspaceDir)
			if !workspaceMatched {
				return false
			}
		}
		if record.Type == "assistant" {
			usage := record.Message.Usage
			total := usage.Input + usage.Output + usage.CacheRead + usage.CacheCreation
			if id := record.Message.ID; id != "" && total > usageByMessage[id] {
				state.TokensBurned += total - usageByMessage[id]
				usageByMessage[id] = total
			}
			return true
		}
		var parts []string
		var toolResult bool
		for _, block := range claudeBlocks(record.Message.Content) {
			switch block.Type {
			case "text":
				parts = append(parts, block.Text)
			case "tool_result":
				toolResult = true
				if !block.IsError {
					continue
				}
				for _, result := range claudeBlocks(block.Content) {
					if message := strings.TrimSpace(result.Text); result.Type == "text" && message != "" {
						state.LastErrors = appendRecentError(state.LastErrors, message)
					}
				}
			}
		}
		if prompt := strings.TrimSpace(strings.Join(parts, "\n")); !toolResult && prompt != "" {
			if state.Goal == "" {
				state.Goal = prompt
			}
			state.LastUserRequest = prompt
		}
		return true
	})
}

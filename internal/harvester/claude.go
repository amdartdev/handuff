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
			ID:                "claude",
			DisplayName:       "Claude Code",
			Kind:              "cli",
			DefaultAlternate:  "cursor",
			TokenSource:       "transcript_message_usage",
			StorageFormat:     "jsonl",
			EnvOverrides:      []string{"CLAUDE_CONFIG_DIR"},
			WindowExecutables: []string{"claude.exe", "wt.exe", "windowsterminal.exe", "alacritty.exe"},
			Capabilities: ProviderCapabilities{
				SessionHistory: true,
				TokenUsage:     true,
				ErrorTracking:  true,
			},
		},
		New: func() Harvester { return ClaudeHarvester{} },
	})
}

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
	if os.IsNotExist(err) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	var latest *SessionState
	var scanErr error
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
			scanErr = err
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
			state := &SessionState{SessionID: file.Name(), SourceHarness: h.Name(), WorkspaceDir: workspaceDir, LastUpdated: info.ModTime()}
			if err := readClaudeSession(ctx, filepath.Join(project, file.Name()), state); err != nil {
				scanErr = err
			} else if state.Goal != "" {
				latest = state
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
			Timestamp   string `json:"timestamp"`
			CWD         string `json:"cwd"`
			IsSidechain bool   `json:"isSidechain"`
			IsMeta      bool   `json:"isMeta"`
			Message     struct {
				ID      string          `json:"id"`
				Content json.RawMessage `json:"content"`
				Usage   *struct {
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
			if usage == nil || record.Message.ID == "" {
				return true
			}
			total := usage.Input + usage.Output + usage.CacheRead + usage.CacheCreation
			state.TokensKnown = state.TokensKnown || total >= 0
			if id := record.Message.ID; total > usageByMessage[id] {
				state.TokensBurned += total - usageByMessage[id]
				usageByMessage[id] = total
				if ts, err := time.Parse(time.RFC3339Nano, record.Timestamp); err == nil {
					state.TokenObservedAt = ts.UTC()
				}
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

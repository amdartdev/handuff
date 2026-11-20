package harvester

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type CodexHarvester struct{}

func (CodexHarvester) Name() string { return "codex" }

type codexEntry struct {
	Type    string
	Payload struct {
		Type    string
		CWD     string
		Role    string
		Message string
		Content []struct {
			Type string
			Text string
		}
		Info struct {
			TotalUsage struct {
				Tokens int `json:"total_tokens"`
			} `json:"total_token_usage"`
		}
	}
}

func (CodexHarvester) Harvest(workspaceDir string) (*SessionState, error) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		home = filepath.Join(userHome, ".codex")
	}
	var selected string
	var latest time.Time
	err := filepath.WalkDir(filepath.Join(home, "sessions"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), "rollout-") || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.ModTime().After(latest) {
			return nil
		}
		var matches bool
		err = readJSONLines(path, func(line []byte) bool {
			var record codexEntry
			if json.Unmarshal(line, &record) != nil {
				return true
			}
			matches = record.Type == "session_meta" && sameWorkspace(record.Payload.CWD, workspaceDir)
			return false
		})
		if err == nil && matches {
			selected, latest = path, info.ModTime()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if selected == "" {
		return nil, fmt.Errorf("no rollout with matching workspace metadata")
	}
	state := &SessionState{SourceHarness: "codex", WorkspaceDir: workspaceDir, LastUpdated: latest}
	var lastEventPrompt, lastResponsePrompt string
	var firstResponsePrompt string
	err = readJSONLines(selected, func(line []byte) bool {
		var record codexEntry
		if json.Unmarshal(line, &record) != nil {
			return true
		}
		payload := record.Payload
		switch {
		case record.Type == "event_msg" && payload.Type == "user_message":
			if prompt := strings.TrimSpace(payload.Message); prompt != "" {
				if state.Goal == "" {
					state.Goal = prompt
				}
				lastEventPrompt = prompt
			}
		case record.Type == "response_item" && payload.Type == "message" && payload.Role == "user":
			var parts []string
			for _, part := range payload.Content {
				if part.Type == "input_text" && part.Text != "" && !strings.HasPrefix(strings.TrimSpace(part.Text), "<environment_context>") && !strings.HasPrefix(strings.TrimSpace(part.Text), "# AGENTS.md instructions") {
					parts = append(parts, part.Text)
				}
			}
			if prompt := strings.TrimSpace(strings.Join(parts, "\n")); prompt != "" {
				if firstResponsePrompt == "" {
					firstResponsePrompt = prompt
				}
				lastResponsePrompt = prompt
			}
		case record.Type == "event_msg" && payload.Type == "token_count":
			if payload.Info.TotalUsage.Tokens > 0 {
				state.TokensBurned = payload.Info.TotalUsage.Tokens
			}
		case record.Type == "event_msg" && payload.Type == "error":
			if payload.Message != "" {
				state.LastErrors = appendRecentError(state.LastErrors, payload.Message)
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if state.Goal == "" {
		state.Goal, lastEventPrompt = firstResponsePrompt, lastResponsePrompt
	}
	state.NextAction = nextAction(lastEventPrompt)
	return state, nil
}

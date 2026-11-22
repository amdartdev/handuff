package harvester

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type CodexHarvester struct{}

func (CodexHarvester) Name() string { return "codex" }

type codexEntry struct {
	Type      string
	Timestamp string
	Payload   struct {
		Type       string
		CWD        string
		Role       string
		Message    string
		RateLimits struct {
			ID        string `json:"limit_id"`
			Primary   *codexLimitWindow
			Secondary *codexLimitWindow
		} `json:"rate_limits"`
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

type codexLimitWindow struct {
	UsedPercent   *float64 `json:"used_percent"`
	WindowMinutes int64    `json:"window_minutes"`
	ResetsAt      int64    `json:"resets_at"`
}

func (CodexHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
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
		if ctx.Err() != nil {
			return ctx.Err()
		}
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
		err = readJSONLines(ctx, path, func(line []byte) bool {
			var record codexEntry
			if json.Unmarshal(line, &record) != nil {
				return true
			}
			matches = record.Type == "session_meta" && workspaceMatches(record.Payload.CWD, workspaceDir)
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
	limitsByBucket := make(map[string][]UsageLimit)
	err = readJSONLines(ctx, selected, func(line []byte) bool {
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
			snapshot := payload.RateLimits
			observedAt, _ := time.Parse(time.RFC3339Nano, record.Timestamp)
			bucket := snapshot.ID
			if bucket == "" {
				bucket = "codex"
			}
			var windows []UsageLimit
			for _, window := range []struct {
				name string
				data *codexLimitWindow
			}{{"primary", snapshot.Primary}, {"secondary", snapshot.Secondary}} {
				if window.data == nil || window.data.UsedPercent == nil || *window.data.UsedPercent < 0 {
					continue
				}
				limit := UsageLimit{
					Bucket: bucket, Window: window.name, UsedPercent: *window.data.UsedPercent,
					WindowMinutes: window.data.WindowMinutes, ObservedAt: observedAt,
				}
				if window.data.ResetsAt > 0 {
					limit.ResetsAt = time.Unix(window.data.ResetsAt, 0).UTC()
				}
				windows = append(windows, limit)
			}
			if len(windows) > 0 && !observedAt.IsZero() {
				previous := limitsByBucket[bucket]
				if len(previous) == 0 || !observedAt.Before(previous[0].ObservedAt) {
					limitsByBucket[bucket] = windows
				}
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
	state.LastUserRequest = lastEventPrompt
	for _, windows := range limitsByBucket {
		state.UsageLimits = append(state.UsageLimits, windows...)
	}
	slices.SortFunc(state.UsageLimits, func(a, b UsageLimit) int {
		if order := strings.Compare(a.Bucket, b.Bucket); order != 0 {
			return order
		}
		return strings.Compare(a.Window, b.Window)
	})
	return state, nil
}

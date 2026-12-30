package harvester

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func init() {
	Register(ProviderRegistration{
		Descriptor: ProviderDescriptor{
			ID:                "codex",
			DisplayName:       "Codex",
			Kind:              "cli",
			DefaultAlternate:  "antigravity",
			TokenSource:       "rollout_total_token_usage",
			QuotaSource:       "rollout_rate_limits",
			StorageFormat:     "jsonl",
			EnvOverrides:      []string{"CODEX_HOME"},
			WindowExecutables: []string{"codex.exe"},
			Capabilities: ProviderCapabilities{
				SessionHistory: true,
				TokenUsage:     true,
				QuotaLimits:    true,
				ErrorTracking:  true,
			},
		},
		New: func() Harvester { return CodexHarvester{} },
	})
}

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
				Tokens *int `json:"total_tokens"`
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
	var scanErr error
	var latest time.Time
	root := filepath.Join(home, "sessions")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == root && os.IsNotExist(err) {
				return ErrNoSession
			}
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
			if record.Type != "session_meta" {
				return true
			}
			matches = record.Type == "session_meta" && workspaceMatches(record.Payload.CWD, workspaceDir)
			return false
		})
		if err == nil && matches {
			selected, latest = path, info.ModTime()
		} else if err != nil {
			scanErr = err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if selected == "" {
		if scanErr != nil {
			return nil, scanErr
		}
		return nil, ErrNoSession
	}
	state := &SessionState{SessionID: strings.TrimSuffix(filepath.Base(selected), ".jsonl"), SourceHarness: "codex", WorkspaceDir: workspaceDir, LastUpdated: latest}
	var lastEventPrompt, lastResponsePrompt string
	var firstResponsePrompt string
	limitsByWindow := make(map[[2]string]UsageLimit)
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
			if tokens := payload.Info.TotalUsage.Tokens; tokens != nil && *tokens >= 0 {
				state.TokensBurned = *tokens
				state.TokensKnown = true
				state.TokenObservedAt, _ = time.Parse(time.RFC3339Nano, record.Timestamp)
			}
			snapshot := payload.RateLimits
			observedAt, _ := time.Parse(time.RFC3339Nano, record.Timestamp)
			bucket := snapshot.ID
			if bucket == "" {
				bucket = "codex"
			}
			for _, window := range []struct {
				name string
				data *codexLimitWindow
			}{{"primary", snapshot.Primary}, {"secondary", snapshot.Secondary}} {
				if observedAt.IsZero() || window.data == nil || window.data.UsedPercent == nil || *window.data.UsedPercent < 0 {
					continue
				}
				limit := UsageLimit{
					Bucket: bucket, Window: window.name, UsedPercent: *window.data.UsedPercent,
					WindowMinutes: window.data.WindowMinutes, ObservedAt: observedAt,
				}
				if window.data.ResetsAt > 0 {
					limit.ResetsAt = time.Unix(window.data.ResetsAt, 0).UTC()
				}
				key := [2]string{bucket, window.name}
				if !observedAt.Before(limitsByWindow[key].ObservedAt) {
					limitsByWindow[key] = limit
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
	for _, limit := range limitsByWindow {
		state.UsageLimits = append(state.UsageLimits, limit)
	}
	slices.SortFunc(state.UsageLimits, func(a, b UsageLimit) int {
		if order := strings.Compare(a.Bucket, b.Bucket); order != 0 {
			return order
		}
		return strings.Compare(a.Window, b.Window)
	})
	return state, nil
}

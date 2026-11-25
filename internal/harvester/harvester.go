package harvester

import (
	"context"
	"errors"
	"time"
)

var ErrNoSession = errors.New("no matching agent session")

// ToolCall represents a tool action performed by an agent.
type ToolCall struct {
	ToolName string         `json:"tool_name"`
	Args     map[string]any `json:"args,omitempty"`
	Status   string         `json:"status,omitempty"` // "DONE", "ERROR"
	Output   string         `json:"output,omitempty"`
}

// SessionState encapsulates the recovered working memory of an active agent session.
type SessionState struct {
	SessionID     string
	SourceHarness string    `json:"source_harness"` // "antigravity", "codex", "claude", "cursor"
	WorkspaceDir  string    `json:"workspace_dir"`
	LastUpdated   time.Time `json:"last_updated"`

	// Task Understanding
	Goal            string   `json:"goal"`
	Decisions       []string `json:"decisions"`
	LastErrors      []string `json:"last_errors"`
	LastUserRequest string   `json:"last_user_request"`

	// Working Set
	ActiveFiles []string `json:"active_files"`
	GitDiff     string   `json:"git_diff,omitempty"`
	GitBranch   string
	GitCommit   string

	// Metrics
	TokensBurned    int `json:"tokens_burned,omitempty"`
	TokensKnown     bool
	TokenObservedAt time.Time
	EstimatedCost   float64      `json:"estimated_cost,omitempty"`
	UsageLimits     []UsageLimit `json:"usage_limits,omitempty"`
}

type UsageLimit struct {
	Bucket, Window       string
	UsedPercent          float64
	WindowMinutes        int64
	ObservedAt, ResetsAt time.Time
}

// Harvester defines the contract for reading session traces of a specific agent harness.
type Harvester interface {
	Name() string
	Harvest(ctx context.Context, workspaceDir string) (*SessionState, error)
}

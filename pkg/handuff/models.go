package handuff

import (
	"fmt"
	"time"
)

// SessionSummary provides metadata about a detected session.
type SessionSummary struct {
	SessionID      string    `json:"session_id"`
	Harness        string    `json:"harness"` // "antigravity", "codex", "claude", "cursor"
	Workspace      string    `json:"workspace"`
	LastActive     time.Time `json:"last_active"`
	TokenBurn      int       `json:"token_burn"`
	TokenBurnKnown bool      `json:"token_burn_known"`
	CostEstUSD     float64   `json:"cost_est_usd"`
}

// SessionStatus is the full runtime state returned to any UI.
type SessionStatus struct {
	Workspace     string              `json:"workspace"`
	Agents        []AgentAvailability `json:"agents"`
	ActiveSession *SessionSummary     `json:"active_session,omitempty"`
	Goal          string              `json:"goal,omitempty"`
	ActiveFiles   []string            `json:"active_files"`
	GitBranch     string              `json:"git_branch,omitempty"`
	DirtyCount    int                 `json:"dirty_count"`
	LastErrors    []string            `json:"last_errors,omitempty"`
	NextAction    string              `json:"next_action,omitempty"`
	UsageLimits   []UsageLimit        `json:"usage_limits"`
}

// AgentScanResult describes discovery in the requested workspace.
type AgentScanResult string

const (
	AgentMatched         AgentScanResult = "matched"
	AgentNoSession       AgentScanResult = "no_session"
	AgentScanUnavailable AgentScanResult = "scan_unavailable"
)

// AgentAvailability describes the latest discovered session and its observed quota.
type AgentAvailability struct {
	Harness     string          `json:"harness"`
	Result      AgentScanResult `json:"result"`
	LastActive  time.Time       `json:"last_active,omitzero"`
	Active      bool            `json:"active"`
	UsageLimits []UsageLimit    `json:"usage_limits"`
}

// UsageLimit is an observed provider quota window. An empty usage_limits array
// indicates that Handuff has no quota sample for the selected session.
type UsageLimit struct {
	Bucket        string    `json:"bucket"`
	Window        string    `json:"window"`
	UsedPercent   float64   `json:"used_percent"`
	WindowMinutes int64     `json:"window_minutes,omitempty"`
	ObservedAt    time.Time `json:"observed_at"`
	ResetsAt      time.Time `json:"resets_at,omitzero"`
}

// HandoffWorkflow selects the receiving agent's task and the ordering of brief context.
type HandoffWorkflow string

const (
	WorkflowGeneral     HandoffWorkflow = "general"
	WorkflowContinue    HandoffWorkflow = "continue"
	WorkflowReview      HandoffWorkflow = "review"
	WorkflowInvestigate HandoffWorkflow = "investigate"
)

// Validate accepts the supported workflow IDs, including an omitted workflow.
func (w HandoffWorkflow) Validate() error {
	switch w {
	case "", WorkflowGeneral, WorkflowContinue, WorkflowReview, WorkflowInvestigate:
		return nil
	default:
		return fmt.Errorf("invalid workflow %q: use general, continue, review, or investigate", w)
	}
}

// HandoffRequest specifies parameters for brief generation.
type HandoffRequest struct {
	Workflow     HandoffWorkflow `json:"workflow,omitempty"`
	WorkspaceDir string          `json:"workspace_dir"`
	TargetAgent  string          `json:"target_agent"` // e.g. "codex", "claude", "cursor"
	IncludeDiff  bool            `json:"include_diff"` // Legacy field. Go callers include the diff by default.
	OmitDiff     bool            `json:"-"`            // Go callers can opt out explicitly.
	MaxDiffLines int             `json:"max_diff_lines"`
}

// HandoffResponse contains the generated brief and metadata.
type HandoffResponse struct {
	Workflow      HandoffWorkflow `json:"workflow"`
	CapturedAt    time.Time       `json:"captured_at"`
	GitBranch     string          `json:"git_branch,omitempty"`
	GitCommit     string          `json:"git_commit,omitempty"`
	BriefMarkdown string          `json:"brief_markdown"`
	TokenEstimate int             `json:"token_estimate"`
	SourceHarness string          `json:"source_harness"`
	TargetAgent   string          `json:"target_agent"`
	Session       *SessionSummary `json:"session"`
}

// EventType defines real-time event categories for reactive UIs.
type EventType string

const (
	EventSessionUpdated       EventType = "SESSION_UPDATED"
	EventTokenBurnSpike       EventType = "TOKEN_BURN_SPIKE"
	EventRateLimitApproaching EventType = "RATE_LIMIT_APPROACHING"
	EventFileModified         EventType = "FILE_MODIFIED"
)

// Event is pushed over SSE / WebSocket / Channel to keep any UI reactive.
type Event struct {
	Type      EventType `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   any       `json:"payload"`
}

// RateLimitAlertSeverity defines the urgency of a rate-limit alert.
type RateLimitAlertSeverity string

const (
	SeverityWarning  RateLimitAlertSeverity = "warning"  // >= 80% used
	SeverityCritical RateLimitAlertSeverity = "critical" // >= 90% used
)

// RateLimitAlertPayload contains details for RATE_LIMIT_APPROACHING events.
type RateLimitAlertPayload struct {
	Harness    string                 `json:"harness"`
	Workspace  string                 `json:"workspace"`
	UsageLimit UsageLimit             `json:"usage_limit"`
	Severity   RateLimitAlertSeverity `json:"severity"`
	Message    string                 `json:"message"`
}

// TokenBurnSpikePayload contains details for TOKEN_BURN_SPIKE events.
type TokenBurnSpikePayload struct {
	Harness     string  `json:"harness"`
	Workspace   string  `json:"workspace"`
	DeltaTokens int     `json:"delta_tokens"`
	TotalTokens int     `json:"total_tokens"`
	CostEstUSD  float64 `json:"cost_est_usd"`
	Message     string  `json:"message"`
}

// IsApproaching returns true if usage is >= 80% and the reset window is still in the future.
func (u UsageLimit) IsApproaching() bool {
	return u.UsedPercent >= 80.0 && (u.ResetsAt.IsZero() || time.Now().Before(u.ResetsAt))
}

// IsCritical returns true if usage is >= 90% and the reset window is still in the future.
func (u UsageLimit) IsCritical() bool {
	return u.UsedPercent >= 90.0 && (u.ResetsAt.IsZero() || time.Now().Before(u.ResetsAt))
}

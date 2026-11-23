package handuff

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"handuff/internal/distill"
	"handuff/internal/harvester"
)

// Service defines the universal core API for Handuff.
// Any UI (CLI, Web, Desktop/Wails, Tauri, Electron, VS Code extension) consumes this interface.
type Service interface {
	GetStatus(ctx context.Context, workspaceDir string) (*SessionStatus, error)
	GenerateHandoff(ctx context.Context, req *HandoffRequest) (*HandoffResponse, error)
	Subscribe(ctx context.Context, workspaceDir string) (<-chan Event, error)
}

// DefaultService implements the core Handuff domain logic without any UI bias.
type DefaultService struct {
	harvesters []harvester.Harvester
	subMu      sync.RWMutex
	subs       map[string][]chan Event
	stateMu    sync.Mutex
	states     map[string]*workspaceState
}

type workspaceState struct {
	lastHarness   string
	lastTokens    int
	warnedBuckets map[string]RateLimitAlertSeverity
}

// NewService initializes a new instance of the core Handuff service.
func NewService() *DefaultService {
	return &DefaultService{
		harvesters: []harvester.Harvester{
			harvester.NewAntigravityHarvester(),
			harvester.CodexHarvester{},
			harvester.ClaudeHarvester{},
			harvester.CursorHarvester{},
		},
		subs:   make(map[string][]chan Event),
		states: make(map[string]*workspaceState),
	}
}

// GetStatus returns the current active session state and working memory.
func (s *DefaultService) GetStatus(ctx context.Context, workspaceDir string) (*SessionStatus, error) {
	state, hName, err := s.harvestActive(ctx, workspaceDir, false)
	if err != nil {
		return nil, err
	}

	status := &SessionStatus{
		ActiveSession: &SessionSummary{
			SessionID:  state.WorkspaceDir,
			Harness:    hName,
			Workspace:  state.WorkspaceDir,
			LastActive: state.LastUpdated,
			TokenBurn:  state.TokensBurned,
			CostEstUSD: state.EstimatedCost,
		},
		Goal:        state.Goal,
		ActiveFiles: state.ActiveFiles,
		DirtyCount:  len(state.ActiveFiles),
		LastErrors:  state.LastErrors,
		UsageLimits: make([]UsageLimit, 0, len(state.UsageLimits)),
	}
	for _, limit := range state.UsageLimits {
		status.UsageLimits = append(status.UsageLimits, UsageLimit(limit))
	}
	if state.LastUserRequest != "" {
		status.NextAction = "Continue working on: " + state.LastUserRequest
	}

	s.checkPredictiveAlerts(workspaceDir, status)

	return status, nil
}

// GenerateHandoff creates a compressed, structured brief ready for the target agent.
func (s *DefaultService) GenerateHandoff(ctx context.Context, req *HandoffRequest) (*HandoffResponse, error) {
	if req.TargetAgent == "" {
		req.TargetAgent = "codex"
	}

	state, hName, err := s.harvestActive(ctx, req.WorkspaceDir, true)
	if err != nil {
		return nil, err
	}

	brief := distill.GenerateHandoffBrief(state, req.TargetAgent)
	tokenEst := len(strings.Fields(brief)) * 4 / 3 // Standard token approximation

	return &HandoffResponse{
		BriefMarkdown: brief,
		TokenEstimate: tokenEst,
		SourceHarness: hName,
		TargetAgent:   req.TargetAgent,
		Session: &SessionSummary{
			SessionID:  state.WorkspaceDir,
			Harness:    hName,
			Workspace:  state.WorkspaceDir,
			LastActive: state.LastUpdated,
			TokenBurn:  state.TokensBurned,
			CostEstUSD: state.EstimatedCost,
		},
	}, nil
}

// Subscribe returns an event channel for reactive UIs (SSE, WebSockets, or TUI tickers).
func (s *DefaultService) Subscribe(ctx context.Context, workspaceDir string) (<-chan Event, error) {
	ch := make(chan Event, 20)
	s.subMu.Lock()
	s.subs[workspaceDir] = append(s.subs[workspaceDir], ch)
	s.subMu.Unlock()

	// Initial welcome event
	go func() {
		ch <- Event{
			Type:      EventSessionUpdated,
			Timestamp: time.Now(),
			Payload:   map[string]string{"message": "Subscribed to workspace events", "workspace": workspaceDir},
		}
	}()

	// Cleanup channel on context cancellation
	go func() {
		<-ctx.Done()
		s.subMu.Lock()
		defer s.subMu.Unlock()
		curr := s.subs[workspaceDir]
		for i, c := range curr {
			if c == ch {
				s.subs[workspaceDir] = append(curr[:i], curr[i+1:]...)
				break
			}
		}
	}()

	return ch, nil
}

// Publish broadcasts an event to all active subscribers for the given workspace.
func (s *DefaultService) Publish(workspaceDir string, ev Event) {
	s.subMu.RLock()
	chans := append([]chan Event(nil), s.subs[workspaceDir]...)
	s.subMu.RUnlock()

	for _, ch := range chans {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *DefaultService) checkPredictiveAlerts(workspaceDir string, status *SessionStatus) {
	now := time.Now()
	s.stateMu.Lock()
	defer s.stateMu.Unlock()

	ws, ok := s.states[workspaceDir]
	if !ok {
		ws = &workspaceState{warnedBuckets: make(map[string]RateLimitAlertSeverity)}
		s.states[workspaceDir] = ws
	}

	harness := ""
	tokens := 0
	cost := 0.0
	if status.ActiveSession != nil {
		harness = status.ActiveSession.Harness
		tokens = status.ActiveSession.TokenBurn
		cost = status.ActiveSession.CostEstUSD
	}

	// 1. Check for token burn spike (delta >= 50,000 tokens)
	if ws.lastTokens > 0 && tokens > ws.lastTokens {
		delta := tokens - ws.lastTokens
		if delta >= 50000 {
			displayHarness := harness
			if len(displayHarness) > 0 {
				displayHarness = strings.ToUpper(displayHarness[:1]) + displayHarness[1:]
			}
			msg := fmt.Sprintf("%s burned %d tokens rapidly (total: %d, ~$%.3f)", displayHarness, delta, tokens, cost)
			s.Publish(workspaceDir, Event{
				Type:      EventTokenBurnSpike,
				Timestamp: now,
				Payload: TokenBurnSpikePayload{
					Harness:     harness,
					Workspace:   workspaceDir,
					DeltaTokens: delta,
					TotalTokens: tokens,
					CostEstUSD:  cost,
					Message:     msg,
				},
			})
		}
	}
	ws.lastTokens = tokens

	// 2. Check for AI takeover / session update
	if ws.lastHarness != "" && harness != "" && harness != ws.lastHarness {
		s.Publish(workspaceDir, Event{
			Type:      EventSessionUpdated,
			Timestamp: now,
			Payload: map[string]string{
				"previous_harness": ws.lastHarness,
				"active_harness":   harness,
				"workspace":        workspaceDir,
			},
		})
	}
	if harness != "" {
		ws.lastHarness = harness
	}

	// 3. Check for predictive rate-limit alerts (>=80% warning, >=90% critical)
	for _, limit := range status.UsageLimits {
		if !limit.ResetsAt.IsZero() && now.After(limit.ResetsAt) {
			delete(ws.warnedBuckets, limit.Bucket)
			continue
		}
		prevSeverity := ws.warnedBuckets[limit.Bucket]
		if limit.UsedPercent >= 90.0 {
			if prevSeverity != SeverityCritical {
				ws.warnedBuckets[limit.Bucket] = SeverityCritical
				msg := fmt.Sprintf("CRITICAL: %s %s quota is at %.1f%% used. Rate limit approaching!", harness, limit.Window, limit.UsedPercent)
				s.Publish(workspaceDir, Event{
					Type:      EventRateLimitApproaching,
					Timestamp: now,
					Payload: RateLimitAlertPayload{
						Harness:    harness,
						Workspace:  workspaceDir,
						UsageLimit: limit,
						Severity:   SeverityCritical,
						Message:    msg,
					},
				})
			}
		} else if limit.UsedPercent >= 80.0 {
			if prevSeverity == "" {
				ws.warnedBuckets[limit.Bucket] = SeverityWarning
				msg := fmt.Sprintf("WARNING: %s %s quota is at %.1f%% used.", harness, limit.Window, limit.UsedPercent)
				s.Publish(workspaceDir, Event{
					Type:      EventRateLimitApproaching,
					Timestamp: now,
					Payload: RateLimitAlertPayload{
						Harness:    harness,
						Workspace:  workspaceDir,
						UsageLimit: limit,
						Severity:   SeverityWarning,
						Message:    msg,
					},
				})
			}
		} else {
			delete(ws.warnedBuckets, limit.Bucket)
		}
	}
}

func (s *DefaultService) harvestActive(ctx context.Context, workspaceDir string, includeDiff bool) (*harvester.SessionState, string, error) {
	scanCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var latest *harvester.SessionState
	var failures []error
	for _, h := range s.harvesters {
		if err := scanCtx.Err(); err != nil {
			return nil, "", fmt.Errorf("scan agent sessions: %w", err)
		}
		state, err := h.Harvest(scanCtx, workspaceDir)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", h.Name(), err))
			continue
		}
		if latest == nil || state.LastUpdated.After(latest.LastUpdated) {
			latest = state
		}
	}
	if err := scanCtx.Err(); err != nil {
		return nil, "", fmt.Errorf("scan agent sessions: %w", err)
	}
	if latest == nil {
		return nil, "", fmt.Errorf("no matching agent session for workspace %q: %w", workspaceDir, errors.Join(failures...))
	}
	gitCtx, cancelGit := context.WithTimeout(ctx, 2*time.Second)
	defer cancelGit()
	gitState, gitErr := harvester.InspectGit(gitCtx, workspaceDir, includeDiff)
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if gitState != nil {
		latest.ActiveFiles = gitState.DirtyFiles
		latest.GitDiff = gitState.Diff
	}
	if gitErr != nil && gitCtx.Err() != nil {
		latest.LastErrors = append(latest.LastErrors, "Git inspection timed out; working tree details may be incomplete.")
	}
	return latest, latest.SourceHarness, nil
}

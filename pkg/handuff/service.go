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
		subs: make(map[string][]chan Event),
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
	ch := make(chan Event, 10)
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

	return ch, nil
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

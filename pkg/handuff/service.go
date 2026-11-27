package handuff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	watches    map[string]context.CancelFunc
}

type workspaceState struct {
	lastHarness     string
	lastSession     string
	lastActive      time.Time
	lastTokens      int
	lastTokensKnown bool
	warnedBuckets   map[[2]string]quotaWarning
}

type quotaWarning struct {
	severity RateLimitAlertSeverity
	reset    time.Time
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
		subs:    make(map[string][]chan Event),
		watches: make(map[string]context.CancelFunc),
	}
}

// GetStatus returns the current active session state and working memory.
func (s *DefaultService) GetStatus(ctx context.Context, workspaceDir string) (*SessionStatus, error) {
	workspaceDir, err := filepath.Abs(workspaceDir)
	if err != nil {
		return nil, err
	}
	dirInfo, err := os.Stat(workspaceDir)
	if err != nil {
		return nil, err
	}
	if !dirInfo.IsDir() {
		return nil, fmt.Errorf("workspace %q is not a directory", workspaceDir)
	}
	scans, state, _ := s.scanAgents(ctx, workspaceDir)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	status := &SessionStatus{
		Workspace:   workspaceDir,
		Agents:      make([]AgentAvailability, 0, len(scans)),
		ActiveFiles: []string{},
		UsageLimits: []UsageLimit{},
	}
	for _, scan := range scans {
		agent := AgentAvailability{Harness: scan.harness, UsageLimits: []UsageLimit{}}
		switch {
		case scan.err == nil && scan.state != nil:
			agent.Result = AgentMatched
			agent.LastActive = scan.state.LastUpdated
			agent.Active = scan.state == state
			for _, limit := range scan.state.UsageLimits {
				agent.UsageLimits = append(agent.UsageLimits, UsageLimit(limit))
			}
			if agent.Active {
				status.UsageLimits = agent.UsageLimits
			}
		case errors.Is(scan.err, harvester.ErrNoSession):
			agent.Result = AgentNoSession
		default:
			agent.Result = AgentScanUnavailable
		}
		status.Agents = append(status.Agents, agent)
	}
	git, gitErr := inspectGit(ctx, workspaceDir, false)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if git != nil {
		status.ActiveFiles = append(status.ActiveFiles, git.DirtyFiles...)
		status.DirtyCount = len(git.DirtyFiles)
		status.GitBranch = git.Branch
	}
	if state != nil {
		status.ActiveSession = summarizeSession(state)
		status.Goal = state.Goal
		status.LastErrors = state.LastErrors
		if state.LastUserRequest != "" {
			status.NextAction = "Continue working on: " + state.LastUserRequest
		}
	}
	if errors.Is(gitErr, context.DeadlineExceeded) {
		status.LastErrors = append(status.LastErrors, gitTimeoutMessage)
	}
	return status, nil
}

func summarizeSession(state *harvester.SessionState) *SessionSummary {
	return &SessionSummary{
		SessionID: state.SessionID, Harness: state.SourceHarness, Workspace: state.WorkspaceDir,
		LastActive: state.LastUpdated, TokenBurn: state.TokensBurned,
		TokenBurnKnown: state.TokensKnown, CostEstUSD: state.EstimatedCost,
	}
}

// GenerateHandoff creates a compressed, structured brief ready for the target agent.
func (s *DefaultService) GenerateHandoff(ctx context.Context, req *HandoffRequest) (*HandoffResponse, error) {
	if req == nil || req.MaxDiffLines < 0 {
		return nil, errors.New("expected a handoff request with a non-negative diff line limit")
	}
	settings, err := ReadSettings(ctx)
	if err != nil {
		// Preferences are optional; an unreadable settings store must not block a handoff.
		settings = Settings{}
	}
	workflow := req.Workflow
	if workflow == "" && settings.Workflow != nil {
		workflow = *settings.Workflow
	}
	if err := workflow.Validate(); err != nil {
		return nil, err
	}
	if workflow == "" {
		workflow = WorkflowGeneral
	}
	target := req.TargetAgent
	if target == "" && settings.TargetAgent != nil {
		target = *settings.TargetAgent
	}
	if target == "" {
		target = "codex"
	}
	dir, err := filepath.Abs(req.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	includeDiff := !req.OmitDiff
	if !req.IncludeDiff && !req.OmitDiff && settings.IncludeDiff != nil {
		includeDiff = *settings.IncludeDiff
	}
	state, hName, err := s.harvestActive(ctx, dir, includeDiff)
	if err != nil {
		return nil, err
	}

	if req.MaxDiffLines > 0 {
		lines := strings.SplitAfter(state.GitDiff, "\n")
		if len(lines)-1 > req.MaxDiffLines {
			state.GitDiff = strings.Join(lines[:req.MaxDiffLines], "") + "... [diff truncated by handuff]\n"
		}
	}
	brief := distill.GenerateHandoffBrief(state, target, workflowTask(workflow))
	tokenEst := len(strings.Fields(brief)) * 4 / 3 // Standard token approximation

	return &HandoffResponse{
		Workflow:      workflow,
		CapturedAt:    time.Now().UTC(),
		GitBranch:     state.GitBranch,
		GitCommit:     state.GitCommit,
		BriefMarkdown: brief,
		TokenEstimate: tokenEst,
		SourceHarness: hName,
		TargetAgent:   target,
		Session:       summarizeSession(state),
	}, nil
}

func workflowTask(workflow HandoffWorkflow) distill.BriefTask {
	switch workflow {
	case WorkflowContinue:
		return distill.BriefTask{Instruction: "Continue implementation. Check the original goal and latest request against the current working tree. Identify what is already complete, resume the next unfinished step, and verify the affected behavior."}
	case WorkflowReview:
		return distill.BriefTask{
			Instruction:    "Review the current changes for correctness, regressions, and missing tests. Use the working set and patch when available, inspect relevant files for context, and report actionable findings with file references.",
			PrioritizeDiff: true,
		}
	case WorkflowInvestigate:
		return distill.BriefTask{
			Instruction:      "Investigate the failure. Start with the latest recorded errors and relevant files, check which prior attempts are evidenced in the brief, and identify the most likely cause and the next diagnostic step.",
			PrioritizeErrors: true,
		}
	default:
		return distill.BriefTask{}
	}
}

// Subscribe returns an event channel for reactive UIs (SSE, WebSockets, or TUI tickers).
func (s *DefaultService) Subscribe(ctx context.Context, workspaceDir string) (<-chan Event, error) {
	workspaceDir, err := filepath.Abs(workspaceDir)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan Event, 20)
	ch <- Event{
		Type: EventSessionUpdated, Timestamp: time.Now(),
		Payload: map[string]string{"message": "Subscribed to workspace events", "workspace": workspaceDir},
	}
	s.subMu.Lock()
	s.subs[workspaceDir] = append(s.subs[workspaceDir], ch)
	if s.watches[workspaceDir] == nil {
		watchCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		s.watches[workspaceDir] = cancel
		go s.watchWorkspace(watchCtx, workspaceDir)
	}
	s.subMu.Unlock()

	go func() {
		<-ctx.Done()
		s.subMu.Lock()
		defer s.subMu.Unlock()
		curr := s.subs[workspaceDir]
		for i, c := range curr {
			if c == ch {
				if len(curr) == 1 {
					s.watches[workspaceDir]()
					delete(s.watches, workspaceDir)
					delete(s.subs, workspaceDir)
				} else {
					copy(curr[i:], curr[i+1:])
					curr[len(curr)-1] = nil
					s.subs[workspaceDir] = curr[:len(curr)-1]
				}
				close(ch)
				break
			}
		}
	}()

	return ch, nil
}

func (s *DefaultService) watchWorkspace(ctx context.Context, dir string) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	state := &workspaceState{warnedBuckets: make(map[[2]string]quotaWarning)}
	for {
		status, err := s.GetStatus(ctx, dir)
		if err == nil && ctx.Err() == nil {
			s.publishStatusChanges(dir, state, status, time.Now())
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Publish broadcasts an event to all active subscribers for the given workspace.
func (s *DefaultService) Publish(workspaceDir string, ev Event) {
	s.subMu.RLock()
	defer s.subMu.RUnlock()

	for _, ch := range s.subs[workspaceDir] {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *DefaultService) publishStatusChanges(workspaceDir string, ws *workspaceState, status *SessionStatus, now time.Time) {
	harness := ""
	session := ""
	var lastActive time.Time
	tokens := 0
	tokensKnown := false
	cost := 0.0
	if status.ActiveSession != nil {
		harness = status.ActiveSession.Harness
		session = status.ActiveSession.SessionID
		lastActive = status.ActiveSession.LastActive
		tokens = status.ActiveSession.TokenBurn
		tokensKnown = status.ActiveSession.TokenBurnKnown
		cost = status.ActiveSession.CostEstUSD
	}

	// 1. Check for token burn spike (delta >= 50,000 tokens)
	if harness == ws.lastHarness && session == ws.lastSession && tokensKnown && ws.lastTokensKnown && tokens > ws.lastTokens {
		delta := tokens - ws.lastTokens
		if delta >= 50000 {
			displayHarness := harness
			if len(displayHarness) > 0 {
				displayHarness = strings.ToUpper(displayHarness[:1]) + displayHarness[1:]
			}
			msg := fmt.Sprintf("%s used %d more tokens (total: %d)", displayHarness, delta, tokens)
			if cost > 0 {
				msg += fmt.Sprintf(", blended cost illustration ~$%.3f", cost)
			}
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
	ws.lastTokensKnown = tokensKnown

	// 2. Check for AI takeover / session update
	if harness != "" && (harness != ws.lastHarness || session != ws.lastSession || !lastActive.Equal(ws.lastActive)) {
		s.Publish(workspaceDir, Event{
			Type:      EventSessionUpdated,
			Timestamp: now,
			Payload: map[string]string{
				"previous_harness": ws.lastHarness,
				"active_harness":   harness,
				"session_id":       session,
				"workspace":        workspaceDir,
			},
		})
	}
	if harness != "" {
		ws.lastHarness = harness
		ws.lastSession = session
		ws.lastActive = lastActive
	}

	// Check each quota window independently so a warning can rearm at reset.
	for _, limit := range status.UsageLimits {
		key := [2]string{limit.Bucket, limit.Window}
		if !limit.ResetsAt.IsZero() && !now.Before(limit.ResetsAt) {
			delete(ws.warnedBuckets, key)
			continue
		}
		previous := ws.warnedBuckets[key]
		prevSeverity := previous.severity
		if !previous.reset.Equal(limit.ResetsAt) {
			prevSeverity = ""
		}
		if limit.UsedPercent >= 90.0 {
			if prevSeverity != SeverityCritical {
				ws.warnedBuckets[key] = quotaWarning{severity: SeverityCritical, reset: limit.ResetsAt}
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
				ws.warnedBuckets[key] = quotaWarning{severity: SeverityWarning, reset: limit.ResetsAt}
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
			delete(ws.warnedBuckets, key)
		}
	}
}

type agentScan struct {
	harness string
	state   *harvester.SessionState
	err     error
}

func (s *DefaultService) scanAgents(ctx context.Context, workspaceDir string) ([]agentScan, *harvester.SessionState, error) {
	scanCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	scans := make([]agentScan, 0, len(s.harvesters))
	var latest *harvester.SessionState
	for _, h := range s.harvesters {
		scan := agentScan{harness: h.Name(), err: scanCtx.Err()}
		if scan.err == nil {
			scan.state, scan.err = h.Harvest(scanCtx, workspaceDir)
		}
		if scan.err == nil && scan.state != nil && (latest == nil || scan.state.LastUpdated.After(latest.LastUpdated)) {
			latest = scan.state
		}
		scans = append(scans, scan)
	}
	return scans, latest, scanCtx.Err()
}

const gitTimeoutMessage = "Git inspection timed out; working tree details may be incomplete."

func inspectGit(ctx context.Context, workspaceDir string, includeDiff bool) (*harvester.GitState, error) {
	gitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	state, err := harvester.InspectGit(gitCtx, workspaceDir, includeDiff)
	if gitCtx.Err() != nil {
		return state, gitCtx.Err()
	}
	return state, err
}

func (s *DefaultService) harvestActive(ctx context.Context, workspaceDir string, includeDiff bool) (*harvester.SessionState, string, error) {
	scans, latest, err := s.scanAgents(ctx, workspaceDir)
	if err != nil {
		return nil, "", fmt.Errorf("scan agent sessions: %w", err)
	}
	if latest == nil {
		failures := make([]error, 0, len(scans))
		for _, scan := range scans {
			if scan.err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", scan.harness, scan.err))
			}
		}
		return nil, "", fmt.Errorf("no matching agent session for workspace %q: %w", workspaceDir, errors.Join(failures...))
	}
	gitState, gitErr := inspectGit(ctx, workspaceDir, includeDiff)
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if gitState != nil {
		latest.ActiveFiles = gitState.DirtyFiles
		latest.GitDiff = gitState.Diff
		latest.GitBranch = gitState.Branch
		latest.GitCommit = gitState.Commit
	}
	if errors.Is(gitErr, context.DeadlineExceeded) {
		latest.LastErrors = append(latest.LastErrors, gitTimeoutMessage)
	}
	return latest, latest.SourceHarness, nil
}

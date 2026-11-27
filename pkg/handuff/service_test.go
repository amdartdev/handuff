package handuff

import (
	"context"
	"errors"
	"testing"
	"time"

	"handuff/internal/harvester"
)

type availabilityHarvester struct {
	name string
	run  func(ctx context.Context, dir string) (*harvester.SessionState, error)
}

func (h availabilityHarvester) Name() string { return h.name }
func (h availabilityHarvester) Harvest(ctx context.Context, dir string) (*harvester.SessionState, error) {
	return h.run(ctx, dir)
}

func TestAvailabilityRetainsSuccessfulProviders(t *testing.T) {
	isolateUserConfig(t)
	service := NewService()
	service.harvesters = []harvester.Harvester{
		availabilityHarvester{"antigravity", func(context.Context, string) (*harvester.SessionState, error) {
			return nil, errors.New("fixture database unreadable")
		}},
		availabilityHarvester{"codex", func(_ context.Context, dir string) (*harvester.SessionState, error) {
			return &harvester.SessionState{SourceHarness: "codex", WorkspaceDir: dir, LastUpdated: time.Now()}, nil
		}},
		availabilityHarvester{"claude", func(context.Context, string) (*harvester.SessionState, error) {
			return nil, context.DeadlineExceeded
		}},
		availabilityHarvester{"cursor", func(context.Context, string) (*harvester.SessionState, error) {
			return nil, harvester.ErrNoSession
		}},
	}
	dir := t.TempDir()
	status, err := service.GetStatus(context.Background(), dir)
	if err != nil || status.ActiveSession == nil || status.ActiveSession.Harness != "codex" || len(status.Agents) != 4 {
		t.Fatalf("unexpected partial status: %+v (%v)", status, err)
	}
	for i, want := range []AgentScanResult{AgentScanUnavailable, AgentMatched, AgentScanUnavailable, AgentNoSession} {
		if got := status.Agents[i]; got.Result != want || got.Active != (want == AgentMatched) {
			t.Errorf("agent %d = %+v, want %s", i, got, want)
		}
	}
	handoff, err := service.GenerateHandoff(context.Background(), &HandoffRequest{WorkspaceDir: dir, OmitDiff: true})
	if err != nil || handoff.SourceHarness != status.ActiveSession.Harness {
		t.Fatalf("handoff did not use active session: %+v (%v)", handoff, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.GetStatus(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("status ignored cancellation: %v", err)
	}
}

func TestQuotaAlertWindows(t *testing.T) {
	isolateUserConfig(t)
	service := NewService()
	dir := t.TempDir()
	events := make(chan Event, 20)
	service.subs[dir] = []chan Event{events}
	state := &workspaceState{
		lastHarness:   "codex",
		warnedBuckets: make(map[[2]string]quotaWarning),
	}
	now := time.Now()
	reset := now.Add(time.Hour)
	status := &SessionStatus{
		ActiveSession: &SessionSummary{Harness: "codex"},
		UsageLimits: []UsageLimit{
			{Bucket: "codex", Window: "primary", UsedPercent: 80, ResetsAt: reset},
			{Bucket: "codex", Window: "secondary", UsedPercent: 85, ResetsAt: reset},
		},
	}
	check := func(at time.Time, want ...RateLimitAlertSeverity) {
		t.Helper()
		service.publishStatusChanges(dir, state, status, at)
		if len(events) != len(want) {
			t.Fatalf("got %d alerts, want %v", len(events), want)
		}
		for _, severity := range want {
			event := <-events
			alert, ok := event.Payload.(RateLimitAlertPayload)
			if !ok || alert.Severity != severity {
				t.Fatalf("got %+v, want %s", event, severity)
			}
		}
	}
	check(now, SeverityWarning, SeverityWarning)
	check(now)
	status.UsageLimits[0].UsedPercent = 90
	check(now, SeverityCritical)
	check(now)
	status.UsageLimits[0].ResetsAt = reset.Add(time.Hour)
	check(reset, SeverityCritical)
	status.UsageLimits[0].UsedPercent = 70
	check(reset)
	status.UsageLimits[0].UsedPercent = 80
	check(reset, SeverityWarning)
}

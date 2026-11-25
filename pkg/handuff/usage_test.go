package handuff

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageHistoryReadOnlyAndRecording(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "usage.sqlite")
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	query, err := ParseUsageQuery("codex", "", "", 2, 0, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	store := NewUsageStore(path)
	empty, err := store.History(ctx, dir, query)
	if err != nil || len(empty.Observations) != 0 {
		t.Fatalf("empty history: %v %v", empty, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("reading created storage: %v", err)
	}

	record := func(at time.Time, session string, value int) {
		t.Helper()
		item := UsageObservation{Harness: "codex", SessionID: session, ObservedAt: at, Kind: "session_tokens", Tokens: &value}
		if err := store.record(ctx, dir, at, true, []UsageObservation{item}); err != nil {
			t.Fatal(err)
		}
	}
	record(now, "first", 0)
	store = NewUsageStore(path)
	record(now.Add(time.Minute), "first", 0)
	record(now.Add(2*time.Minute), "first", 120)
	record(now.Add(3*time.Minute), "first", 10)
	record(now.Add(4*time.Minute), "second", 5)
	if err := store.record(ctx, dir, now.Add(5*time.Minute), false, nil); err != nil {
		t.Fatal(err)
	}

	first, err := store.History(ctx, dir, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Observations) != 2 || first.NextBeforeID == 0 || !first.Observations[0].Baseline ||
		!first.Observations[1].Baseline || *first.Observations[1].Tokens != 10 ||
		!first.StartedAt.Equal(now) || !first.LastSuccessAt.Equal(now.Add(4*time.Minute)) ||
		first.EstimatedUSD != nil || first.ActualUSD != nil {
		t.Fatalf("unexpected first page: %+v", first)
	}
	query.BeforeID = first.NextBeforeID
	second, err := store.History(ctx, dir, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Observations) != 2 || second.NextBeforeID != 0 || second.Observations[0].Baseline ||
		!second.Observations[1].Baseline || *second.Observations[1].Tokens != 0 {
		t.Fatalf("unexpected second page: %+v", second)
	}
	query.BeforeID = 0
	query.From = now.Add(2 * time.Minute)
	query.To = now.Add(3 * time.Minute)
	bounded, err := store.History(ctx, dir, query)
	if err != nil || len(bounded.Observations) != 1 || *bounded.Observations[0].Tokens != 120 {
		t.Fatalf("time range did not include start and exclude end: %+v (%v)", bounded, err)
	}
	other, err := store.History(ctx, t.TempDir(), query)
	if err != nil || len(other.Observations) != 0 || !other.StartedAt.IsZero() {
		t.Fatalf("workspace isolation: %+v (%v)", other, err)
	}
}

func TestUsageQueryRejectsInvalidFilters(t *testing.T) {
	for _, input := range []struct {
		agent, from, to string
		limit           int
	}{
		{agent: "other"}, {from: "yesterday"}, {limit: -1}, {limit: 1001},
		{from: "2026-11-25T00:00:00Z", to: "2026-11-24T00:00:00Z"},
	} {
		if _, err := ParseUsageQuery(input.agent, input.from, input.to, input.limit, 0, time.Now()); err == nil {
			t.Errorf("accepted %+v", input)
		}
	}
}

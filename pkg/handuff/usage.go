package handuff

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"handuff/internal/harvester"
)

type UsageObservation struct {
	ID         int64       `json:"id"`
	Harness    string      `json:"harness"`
	SessionID  string      `json:"session_id"`
	ObservedAt time.Time   `json:"observed_at"`
	SourceAt   time.Time   `json:"source_at,omitzero"`
	Source     string      `json:"source"`
	Kind       string      `json:"kind"`
	Tokens     *int        `json:"tokens,omitempty"`
	Baseline   bool        `json:"baseline,omitempty"`
	Quota      *UsageLimit `json:"quota,omitempty"`
}

type UsageHistory struct {
	Workspace     string             `json:"workspace"`
	From          time.Time          `json:"from"`
	To            time.Time          `json:"to"`
	Recording     bool               `json:"recording"`
	StartedAt     time.Time          `json:"started_at,omitzero"`
	LastSuccessAt time.Time          `json:"last_success_at,omitzero"`
	EstimatedUSD  *float64           `json:"api_equivalent_estimated_usd"`
	ActualUSD     *float64           `json:"actual_charges_usd"`
	Observations  []UsageObservation `json:"observations"`
	NextBeforeID  int64              `json:"next_before_id,omitempty"`
}

type UsageQuery struct {
	Agent    string
	From, To time.Time
	Limit    int
	BeforeID int64
}

// ParseUsageQuery is shared by the HTTP and CLI adapters.
func ParseUsageQuery(agent, from, to string, limit int, beforeID int64, now time.Time) (UsageQuery, error) {
	query := UsageQuery{Agent: agent, Limit: limit, BeforeID: beforeID, To: now.UTC()}
	switch agent {
	case "", "antigravity", "codex", "claude", "cursor":
	default:
		return query, fmt.Errorf("unknown agent %q", agent)
	}
	for _, bound := range []struct {
		label, raw string
		dest       *time.Time
	}{
		{"from", from, &query.From}, {"to", to, &query.To},
	} {
		if bound.raw != "" {
			value, err := time.Parse(time.RFC3339Nano, bound.raw)
			if err != nil {
				return query, fmt.Errorf("%s must be an RFC3339 timestamp", bound.label)
			}
			*bound.dest = value.UTC()
		}
	}
	if query.From.IsZero() {
		query.From = query.To.Add(-7 * 24 * time.Hour)
	}
	if limit == 0 {
		query.Limit = 200
	}
	if !query.From.Before(query.To) || limit < 0 || limit > 1000 || beforeID < 0 {
		return query, errors.New("use an increasing time range, limit of 1–1000, and a nonnegative before_id")
	}
	return query, nil
}

// UsageStore persists local metric observations. Reading a new store creates no files.
type UsageStore struct{ path string }

func NewUsageStore(path string) *UsageStore { return &UsageStore{path: path} }

func LocalUsageStore() (*UsageStore, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return NewUsageStore(filepath.Join(dir, "handuff", "usage.sqlite")), nil
}

func (s *UsageStore) open(write bool) (*sql.DB, error) {
	return openLocalSQLite(s.path, write)
}

func openLocalSQLite(filename string, write bool) (*sql.DB, error) {
	path := filepath.ToSlash(filename)
	mode := "ro"
	if write {
		mode = "rwc"
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			return nil, err
		}
		file, err := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		if err := file.Close(); err != nil {
			return nil, err
		}
	}
	if runtime.GOOS == "windows" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + "&_pragma=busy_timeout(5000)"}
	return sql.Open("sqlite", dsn.String())
}

func usageWorkspace(dir string) string {
	dir = filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	return dir
}

const usageSchema = `
CREATE TABLE IF NOT EXISTS coverage (
  workspace TEXT PRIMARY KEY, started INTEGER NOT NULL, last_success INTEGER
);
CREATE TABLE IF NOT EXISTS observations (
  id INTEGER PRIMARY KEY, workspace TEXT NOT NULL, agent TEXT NOT NULL, session TEXT NOT NULL,
  metric TEXT NOT NULL, observed INTEGER NOT NULL, value TEXT NOT NULL, payload TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS usage_series ON observations(workspace,agent,session,metric,id);
CREATE INDEX IF NOT EXISTS usage_history ON observations(workspace,observed DESC,id DESC);`

// RecordUsage stores one scan of the workspace. An unavailable provider never erases prior observations.
func (s *DefaultService) RecordUsage(ctx context.Context, store *UsageStore, dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	scans, _, _ := s.scanAgents(ctx, dir)
	if err := ctx.Err(); err != nil {
		return err
	}
	now := time.Now().UTC()
	var readings []UsageObservation
	success := false
	for _, scan := range scans {
		success = success || scan.err == nil || errors.Is(scan.err, harvester.ErrNoSession)
		if scan.err != nil || scan.state == nil || scan.state.SessionID == "" {
			continue
		}
		state := scan.state
		sample := UsageObservation{Harness: scan.harness, SessionID: state.SessionID, ObservedAt: now}
		if state.TokensKnown {
			tokens := sample
			tokens.Kind = "session_tokens"
			tokens.Source = map[string]string{"antigravity": "transcript_tokens", "codex": "rollout_total_token_usage", "claude": "transcript_message_usage"}[scan.harness]
			tokens.Tokens = &state.TokensBurned
			tokens.SourceAt = state.TokenObservedAt
			readings = append(readings, tokens)
		}
		for _, window := range state.UsageLimits {
			quota := sample
			quota.Kind, quota.Source = "quota", "rollout_rate_limits"
			limit := UsageLimit(window)
			quota.Quota, quota.SourceAt = &limit, limit.ObservedAt
			readings = append(readings, quota)
		}
	}
	return store.record(ctx, dir, now, success, readings)
}

func (s *UsageStore) record(ctx context.Context, dir string, now time.Time, success bool, readings []UsageObservation) error {
	db, err := s.open(true)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, usageSchema); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	key := usageWorkspace(dir)
	var completed any
	if success {
		completed = now.UnixMicro()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO coverage VALUES(?,?,?) ON CONFLICT(workspace)
		DO UPDATE SET last_success=COALESCE(MAX(coverage.last_success, excluded.last_success),excluded.last_success,coverage.last_success)`,
		key, now.UnixMicro(), completed); err != nil {
		return err
	}
	for _, reading := range readings {
		if err := saveObservation(ctx, tx, key, reading); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func saveObservation(ctx context.Context, tx *sql.Tx, key string, reading UsageObservation) error {
	metric := reading.Kind
	var value string
	if reading.Tokens != nil {
		value = fmt.Sprint(*reading.Tokens)
	} else if reading.Quota != nil {
		metric += ":" + reading.Quota.Bucket + ":" + reading.Quota.Window
		// A new source observation with the same readings is still meaningful because it establishes freshness.
		value = fmt.Sprintf("%g/%d/%s/%s", reading.Quota.UsedPercent, reading.Quota.WindowMinutes, reading.Quota.ResetsAt, reading.SourceAt)
	}
	var priorValue, priorPayload string
	err := tx.QueryRowContext(ctx, `SELECT value,payload FROM observations
		WHERE workspace=? AND agent=? AND metric=? AND (? OR session=?) ORDER BY id DESC LIMIT 1`,
		key, reading.Harness, metric, reading.Quota != nil, reading.SessionID).Scan(&priorValue, &priorPayload)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		var previous UsageObservation
		if err := json.Unmarshal([]byte(priorPayload), &previous); err != nil {
			return err
		}
		if priorValue == value || reading.ObservedAt.Before(previous.ObservedAt) ||
			(!reading.SourceAt.IsZero() && reading.SourceAt.Before(previous.SourceAt)) {
			return nil
		}
		reading.Baseline = reading.Tokens != nil && previous.Tokens != nil && *reading.Tokens < *previous.Tokens
	} else {
		reading.Baseline = reading.Tokens != nil
	}
	payload, err := json.Marshal(reading)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO observations(workspace,agent,session,metric,observed,value,payload) VALUES(?,?,?,?,?,?,?)`,
		key, reading.Harness, reading.SessionID, metric, reading.ObservedAt.UnixMicro(), value, string(payload))
	return err
}

func (s *UsageStore) History(ctx context.Context, dir string, query UsageQuery) (*UsageHistory, error) {
	if query.Limit == 0 {
		query.Limit = 200
	}
	if query.Limit < 0 || query.Limit > 1000 || query.BeforeID < 0 || !query.From.Before(query.To) {
		return nil, errors.New("invalid usage history query")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	history := &UsageHistory{Workspace: dir, From: query.From, To: query.To, Observations: []UsageObservation{}}
	if _, err := os.Stat(s.path); os.IsNotExist(err) {
		return history, nil
	} else if err != nil {
		return nil, err
	}
	db, err := s.open(false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	key := usageWorkspace(dir)
	var started int64
	var last sql.NullInt64
	err = db.QueryRowContext(ctx, "SELECT started,last_success FROM coverage WHERE workspace=?", key).Scan(&started, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return history, nil
	}
	if err != nil {
		return nil, err
	}
	history.StartedAt = time.UnixMicro(started).UTC()
	if last.Valid {
		history.LastSuccessAt = time.UnixMicro(last.Int64).UTC()
	}
	rows, err := db.QueryContext(ctx, `SELECT id,payload FROM observations WHERE workspace=?
		AND observed>=? AND observed<? AND (?='' OR agent=?)
		AND (?=0 OR (observed,id)<(SELECT observed,id FROM observations WHERE workspace=? AND id=?))
		ORDER BY observed DESC,id DESC LIMIT ?`,
		key, query.From.UnixMicro(), query.To.UnixMicro(), query.Agent, query.Agent, query.BeforeID, key, query.BeforeID, query.Limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var payload []byte
		if err := rows.Scan(&id, &payload); err != nil {
			return nil, err
		}
		if len(history.Observations) == query.Limit {
			history.NextBeforeID = history.Observations[len(history.Observations)-1].ID
			break
		}
		var observation UsageObservation
		if err := json.Unmarshal(payload, &observation); err != nil {
			return nil, err
		}
		observation.ID = id
		history.Observations = append(history.Observations, observation)
	}
	return history, rows.Err()
}

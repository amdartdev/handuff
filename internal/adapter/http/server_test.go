package httpadapter

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handuff/pkg/handuff"
)

type fixtureService struct {
	events  chan handuff.Event
	request *handuff.HandoffRequest
}

func (s *fixtureService) GetStatus(_ context.Context, dir string) (*handuff.SessionStatus, error) {
	return &handuff.SessionStatus{Goal: dir}, nil
}

func (s *fixtureService) GenerateHandoff(_ context.Context, req *handuff.HandoffRequest) (*handuff.HandoffResponse, error) {
	s.request = req
	return &handuff.HandoffResponse{BriefMarkdown: "# Brief\n"}, nil
}

func (s *fixtureService) Subscribe(context.Context, string) (<-chan handuff.Event, error) {
	return s.events, nil
}

func TestRoutes(t *testing.T) {
	service := &fixtureService{}
	handler := NewServer(service, 0).handler()
	for _, tc := range []struct {
		method, path, body, origin string
		status                     int
		contains                   string
	}{
		{"GET", "/", "", "", 200, "Prepare a handoff"},
		{"GET", "/dashboard.css", "", "", 200, ".dashboard"},
		{"GET", "/dashboard.js", "", "", 200, "/api/handoff"},
		{"GET", "/missing", "", "", 404, "404"},
		{"GET", "/health", "", "http://127.0.0.1:4321", 200, "workspace"},
		{"GET", "/api/providers", "", "", 200, "gemini-cli"},
		{"POST", "/api/providers", "", "", 405, "method not allowed"},
		{"GET", "/api/status?dir=fixture", "", "", 200, "fixture"},
		{"GET", "/api/status", "", "https://example.invalid", 403, "cross-origin"},
		{"POST", "/api/status", "", "", 405, "method not allowed"},
		{"GET", "/api/handoff", "", "", 405, "method not allowed"},
		{"POST", "/api/handoff", "null", "", 400, "expected one"},
		{"POST", "/api/handoff", "{} {}", "", 400, "expected one"},
		{"POST", "/api/handoff", strings.Repeat(" ", 17<<10) + "{}", "", 413, "16 KiB"},
		{"POST", "/api/handoff", `{"workflow":"invalid"}`, "", 400, "invalid workflow"},
		{"POST", "/api/handoff", `{"workspace_dir":"fixture","include_diff":false,"workflow":"review"}`, "", 200, "Brief"},
	} {
		req := httptest.NewRequest(tc.method, "http://127.0.0.1:4321"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Origin", tc.origin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.contains) {
			t.Errorf("%s %s got %d %q, want %d containing %q", tc.method, tc.path, rec.Code, rec.Body.String(), tc.status, tc.contains)
		}
		if strings.HasPrefix(tc.path, "/api/") && !json.Valid(rec.Body.Bytes()) {
			t.Errorf("%s %s did not return JSON", tc.method, tc.path)
		}
	}
	if service.request == nil || !service.request.OmitDiff || service.request.Workflow != handuff.WorkflowReview {
		t.Fatal("handoff request did not preserve the supplied workflow and diff preference")
	}
}

func TestEventsFlushAndClose(t *testing.T) {
	events := make(chan handuff.Event, 1)
	server := httptest.NewServer(NewServer(&fixtureService{events: events}, 0).handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("event stream did not flush its headers: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected event response: %s %v", resp.Status, resp.Header)
	}
	events <- handuff.Event{Type: handuff.EventSessionUpdated}
	close(events)
	scanner := bufio.NewScanner(resp.Body)
	if !scanner.Scan() || !strings.Contains(scanner.Text(), string(handuff.EventSessionUpdated)) {
		t.Fatalf("event missing: %q (%v)", scanner.Text(), scanner.Err())
	}
	if !scanner.Scan() || scanner.Text() != "" || scanner.Scan() || scanner.Err() != nil {
		t.Fatalf("unexpected event framing or stream closure: %q (%v)", scanner.Text(), scanner.Err())
	}
}

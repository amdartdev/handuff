package httpadapter

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"handuff/pkg/handuff"
)

//go:embed dashboard/*
var dashboard embed.FS

type Server struct {
	svc           handuff.Service
	port          int
	checkpointDir string
	usageStore    *handuff.UsageStore
	recordUsage   bool
	usageStoreErr error
}

func NewServer(svc handuff.Service, port int) *Server {
	store, err := handuff.LocalUsageStore()
	return &Server{svc: svc, port: port, usageStore: store, usageStoreErr: err}
}

func (s *Server) EnableUsageRecording() { s.recordUsage = true }

func (s *Server) Start() error {
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", s.port))
	if err != nil {
		return err
	}
	fmt.Printf("🚀 Handuff daemon listening on http://%s/\n", listener.Addr())
	if s.recordUsage {
		recorder, ok := s.svc.(interface {
			RecordUsage(context.Context, *handuff.UsageStore, string) error
		})
		dir, dirErr := os.Getwd()
		if s.usageStoreErr != nil || dirErr != nil || !ok {
			fmt.Fprintln(os.Stderr, "Usage recording unavailable")
		} else {
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			defer func() { cancel(); <-done }()
			go func() {
				defer close(done)
				ticker := time.NewTicker(15 * time.Second)
				defer ticker.Stop()
				for {
					if err := recorder.RecordUsage(ctx, s.usageStore, dir); err != nil && ctx.Err() == nil {
						fmt.Fprintln(os.Stderr, "Could not record usage:", err)
					}
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
					}
				}
			}()
		}
	}
	server := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second}
	return server.Serve(listener)
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	for route, asset := range map[string]struct{ filename, contentType string }{
		"GET /{$}":           {"index.html", "text/html; charset=utf-8"},
		"GET /dashboard.css": {"dashboard.css", "text/css; charset=utf-8"},
		"GET /dashboard.js":  {"dashboard.js", "text/javascript; charset=utf-8"},
	} {
		content, err := dashboard.ReadFile("dashboard/" + asset.filename)
		if err != nil {
			panic(err)
		}
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", asset.contentType)
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
			_, _ = w.Write(content)
		})
	}
	mux.HandleFunc("/health", endpoint(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		dir, ok := workspace(w, "")
		if ok {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "workspace": dir})
		}
	}))
	mux.HandleFunc("/api/status", endpoint(http.MethodGet, s.handleStatus))
	mux.HandleFunc("/api/providers", endpoint(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, handuff.SupportedProviders())
	}))
	mux.HandleFunc("/api/settings", endpoint(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		settings, err := handuff.ReadSettings(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read Handuff settings")
			return
		}
		writeJSON(w, http.StatusOK, settings)
	}))
	mux.HandleFunc("/api/handoff", endpoint(http.MethodPost, s.handleHandoff))
	mux.HandleFunc("/api/events", endpoint(http.MethodGet, s.handleSSE))
	mux.HandleFunc("/api/checkpoints", s.handleCheckpoints)
	mux.HandleFunc("/api/checkpoints/{id}", endpoint(http.MethodGet, s.openCheckpoint))
	mux.HandleFunc("/api/usage/history", endpoint(http.MethodGet, s.handleUsageHistory))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
			writeError(w, http.StatusForbidden, "loopback host required")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
				writeError(w, http.StatusForbidden, "cross-origin requests are disabled")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) handleUsageHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	params := r.URL.Query()
	limit, limitErr := strconv.Atoi(params.Get("limit"))
	cursor, cursorErr := strconv.ParseInt(params.Get("before_id"), 10, 64)
	if params.Has("limit") && limitErr != nil || params.Has("before_id") && cursorErr != nil {
		writeError(w, http.StatusBadRequest, "limit and before_id must be integers")
		return
	}
	query, err := handuff.ParseUsageQuery(params.Get("agent"), params.Get("from"), params.Get("to"), limit, cursor, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dir, ok := workspace(w, "")
	if !ok {
		return
	}
	if s.usageStoreErr != nil {
		writeError(w, http.StatusInternalServerError, "could not locate local usage history")
		return
	}
	history, err := s.usageStore.History(r.Context(), dir, query)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read local usage history")
		return
	}
	history.Recording = s.recordUsage
	writeJSON(w, http.StatusOK, history)
}

func endpoint(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func workspace(w http.ResponseWriter, dir string) (string, bool) {
	if dir != "" {
		return dir, true
	}
	dir, err := os.Getwd()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return "", false
	}
	return dir, true
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	dir, ok := workspace(w, r.URL.Query().Get("dir"))
	if !ok {
		return
	}
	status, err := s.svc.GetStatus(r.Context(), dir)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleHandoff(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	var input *struct {
		handuff.HandoffRequest
		IncludeDiff *bool `json:"include_diff"`
	}
	err := decoder.Decode(&input)
	if err == nil {
		err = decoder.Decode(new(json.RawMessage))
		if err == nil {
			err = errors.New("expected one JSON object")
		} else if err == io.EOF {
			err = nil
		}
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "handoff request exceeds 16 KiB")
		return
	case err != nil || input == nil || input.MaxDiffLines < 0:
		writeError(w, http.StatusBadRequest, "expected one handoff object with a non-negative max_diff_lines")
		return
	}
	req := input.HandoffRequest
	if err := req.Workflow.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.OmitDiff = input.IncludeDiff != nil && !*input.IncludeDiff
	req.IncludeDiff = input.IncludeDiff != nil && *input.IncludeDiff
	dir, ok := workspace(w, req.WorkspaceDir)
	if !ok {
		return
	}
	req.WorkspaceDir = dir
	res, err := s.svc.GenerateHandoff(r.Context(), &req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	dir, ok := workspace(w, r.URL.Query().Get("dir"))
	if !ok {
		return
	}
	events, err := s.svc.Subscribe(r.Context(), dir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	controller := http.NewResponseController(w)
	if controller.Flush() != nil {
		return
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-events:
			if !open {
				return
			}
			data, err := json.Marshal(ev)
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
		case <-keepalive.C:
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
		}
		if controller.Flush() != nil {
			return
		}
	}
}

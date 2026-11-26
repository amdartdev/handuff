package httpadapter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"handuff/pkg/handuff"
)

func TestCheckpointSaveAndReopen(t *testing.T) {
	dir := t.TempDir()
	// Git marks object files read-only; Windows cannot delete them until writable.
	t.Cleanup(func() {
		_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err == nil {
				_ = os.Chmod(path, 0o777)
			}
			return nil
		})
	})
	t.Chdir(dir)
	storage := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "initial")
	git("-c", "user.name=Handuff Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "before")
	commit := git("rev-parse", "HEAD")

	server := NewServer(nil, 0)
	server.checkpointDir = storage
	handler := server.handler()
	call := func(method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:4321"+path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want || !json.Valid(rec.Body.Bytes()) {
			t.Fatalf("%s %s = %d %q, want JSON status %d", method, path, rec.Code, rec.Body.String(), want)
		}
		return rec.Body.String()
	}
	if got := strings.TrimSpace(call("GET", "/api/checkpoints", "", 200)); got != "[]" {
		t.Fatalf("empty list = %s", got)
	}
	captured := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	brief := "# 🔄 Handoff\n\nKeep this exact preview.\n"
	snapshot := func(workspace string) string {
		data, err := json.Marshal(map[string]any{
			"name": "Before the migration",
			"handoff": handuff.HandoffResponse{
				CapturedAt: captured, GitBranch: "initial", GitCommit: commit, BriefMarkdown: brief,
				Session: &handuff.SessionSummary{Workspace: workspace},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	call("POST", "/api/checkpoints", "null", 400)
	call("POST", "/api/checkpoints", strings.Repeat(" ", 129<<10)+"{}", 413)
	call("POST", "/api/checkpoints", snapshot(filepath.Join(dir, "another-workspace")), 400)
	body := call("POST", "/api/checkpoints", snapshot(dir), 201)
	var saved checkpointSummary
	if err := json.Unmarshal([]byte(body), &saved); err != nil || saved.ID == "" ||
		saved.Name != "Before the migration" || saved.Workspace != dir ||
		saved.Branch != "initial" || saved.Commit != commit || !saved.CapturedAt.Equal(captured) {
		t.Fatalf("unexpected checkpoint metadata: %s (%v)", body, err)
	}
	// A fresh daemon can load the saved preview without an agent-session service.
	restarted := NewServer(nil, 0)
	restarted.checkpointDir = storage
	handler = restarted.handler()
	list := call("GET", "/api/checkpoints", "", 200)
	if !strings.Contains(list, saved.ID) || strings.Contains(list, "brief_markdown") {
		t.Fatalf("unexpected checkpoint list: %s", list)
	}
	path := "/api/checkpoints/" + saved.ID
	checkOpen := func(want string) {
		t.Helper()
		body := call("GET", path, "", 200)
		var reopened openedCheckpoint
		if err := json.Unmarshal([]byte(body), &reopened); err != nil || reopened.Brief != brief ||
			reopened.RevisionStatus != want || !reopened.CapturedAt.Equal(captured) {
			t.Fatalf("unexpected reopened checkpoint: %s (%v)", body, err)
		}
	}
	checkOpen("unchanged")
	git("switch", "-qc", "other")
	checkOpen("changed")
	git("switch", "-q", "initial")
	git("-c", "user.name=Handuff Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "after")
	checkOpen("changed")

	otherWorkspace := filepath.Join(dir, "other-workspace")
	if err := os.Mkdir(otherWorkspace, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(otherWorkspace)
	call(http.MethodGet, path, "", http.StatusNotFound)
}

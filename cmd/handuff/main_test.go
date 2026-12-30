package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"handuff/pkg/handuff"
)

func TestHandoffCLI(t *testing.T) {
	if args := os.Getenv("HANDUFF_TEST_CLI"); args != "" {
		os.Args = append([]string{"handuff"}, strings.Fields(args)...)
		main()
		os.Exit(0)
	}
	root := t.TempDir()
	t.Cleanup(func() {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err == nil {
				_ = os.Chmod(path, 0777)
			}
			return nil
		})
	})
	workspace := filepath.Join(root, "target workspace")
	mkdir(t, workspace)
	home := filepath.Join(root, "home")
	codexHome := filepath.Join(root, "codex")
	claudeHome := filepath.Join(root, "claude")
	cursorUser := filepath.Join(root, "Cursor User")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeHome)
	t.Setenv("HANDUFF_CURSOR_USER_DIR", cursorUser)
	t.Setenv("HANDUFF_GEMINI_CLI_DIR", filepath.Join(root, "gemini-cli"))
	t.Setenv("HANDUFF_OPENCODE_DATA_DIR", filepath.Join(root, "opencode"))
	t.Setenv("HANDUFF_COPILOT_DIR", filepath.Join(root, "copilot"))
	t.Setenv("HANDUFF_VSCODE_USER_DIR", filepath.Join(root, "vscode"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "unused-gitconfig"))

	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = workspace
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	writeFixture(t, filepath.Join(workspace, "work.txt"), "original\n")
	git("add", "work.txt")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "commit", "-qm", "initial")
	writeFixture(t, filepath.Join(workspace, "work.txt"), "staged value\n")
	git("add", "work.txt")
	writeFixture(t, filepath.Join(workspace, "work.txt"), "unstaged value\n"+strings.Repeat("界", 4000)+"\n")
	writeFixture(t, filepath.Join(workspace, "untracked.txt"), "")

	ag := filepath.Join(home, ".gemini", "antigravity")
	mkdir(t, ag)
	db, err := sql.Open("sqlite", filepath.Join(ag, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE conversation_summaries (conversation_id TEXT, workspace_uris TEXT, last_modified_time TEXT)"); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct{ id, dir, goal, date string }{
		{"other", workspace + "-other", "Wrong Antigravity goal", "2026-02-03"},
		{"older", workspace, "Older Antigravity goal", "2026-02-01"},
		{"target", workspace, "Correct Antigravity goal", "2026-02-02"},
	} {
		path := filepath.ToSlash(fixture.dir)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		uri := url.URL{Scheme: "file", Path: path}
		workspaces, err := json.Marshal([]string{uri.String()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO conversation_summaries VALUES (?, ?, ?)", fixture.id, string(workspaces), fixture.date); err != nil {
			t.Fatal(err)
		}
		row, err := json.Marshal(map[string]string{"type": "USER_INPUT", "content": fixture.goal, "created_at": fixture.date + "T00:00:00Z"})
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(ag, "brain", fixture.id, ".system_generated", "logs", "transcript.jsonl"), string(row)+"\n"+`{"type":`)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	run := func(dir, args string) (string, string, error) {
		t.Helper()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestHandoffCLI$")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HANDUFF_TEST_CLI="+args)
		var summary strings.Builder
		cmd.Stderr = &summary
		out, err := cmd.Output()
		return string(out), summary.String(), err
	}
	verify := func(expectedGoal, excludedGoal string) {
		t.Helper()
		out, summary, err := run(workspace, "--print")
		if err != nil {
			t.Fatalf("handoff: %v\n%s", err, summary)
		}
		if strings.TrimSpace(summary) != "Workspace: "+workspace || strings.Contains(out, "Workspace: "+workspace) {
			t.Errorf("unexpected workspace summary: %q", summary)
		}
		for _, want := range []string{expectedGoal, "work.txt", "untracked.txt", "+staged value", "+unstaged value", "diff truncated"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q from handoff:\n%s", want, out)
			}
		}
		if strings.Contains(out, excludedGoal) || len(out) > 6500 || !utf8.ValidString(out) {
			t.Errorf("unexpected handoff:\n%s", out)
		}
		if strings.Contains(out, "Continue working on:") || !strings.Contains(out, "The prior session may already have completed its work.") {
			t.Errorf("expected an on-demand handoff without an instruction to resume:\n%s", out)
		}
	}
	verify("Correct Antigravity goal", "Wrong Antigravity goal")
	for _, args := range []string{"unknown", "status extra", "status --print", "--print --json", "serve --port 65536", "--workflow invalid", "status --workflow review"} {
		out, diagnostic, err := run(workspace, args)
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 2 || out != "" || diagnostic == "" {
			t.Fatalf("%q: expected usage error on stderr, got %q, %q, %v", args, out, diagnostic, err)
		}
	}
	outFile := filepath.Join(root, "handoff.md")
	// The subprocess fixture splits argument strings on spaces, so use a relative path.
	if _, diagnostic, err := run(workspace, "--out ../handoff.md"); err != nil || diagnostic != "" {
		t.Fatalf("file handoff: %v (%s)", err, diagnostic)
	}
	fileBrief, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	printedBrief, _, err := run(workspace, "-p")
	if err != nil || printedBrief != string(fileBrief) {
		t.Fatalf("file and stdout briefs differ: %v", err)
	}
	jsonBrief, diagnostic, err := run(workspace, "--json")
	var handoff handuff.HandoffResponse
	if err != nil || diagnostic != "" || json.Unmarshal([]byte(jsonBrief), &handoff) != nil || handoff.BriefMarkdown != printedBrief {
		t.Fatalf("JSON and stdout briefs differ: %v (%s)", err, diagnostic)
	}
	if handoff.Workflow != handuff.WorkflowGeneral {
		t.Fatalf("default workflow = %q", handoff.Workflow)
	}
	for workflow, instruction := range map[string]string{
		"continue": "Continue implementation.", "review": "Review the current changes", "investigate": "Investigate the failure.",
	} {
		out, diagnostic, err := run(workspace, "--workflow "+workflow+" --json")
		var result handuff.HandoffResponse
		if err != nil || diagnostic != "" || json.Unmarshal([]byte(out), &result) != nil ||
			result.Workflow != handuff.HandoffWorkflow(workflow) || result.Session == nil || result.Session.Workspace != workspace ||
			result.SourceHarness != handoff.SourceHarness || !strings.Contains(result.BriefMarkdown, instruction) {
			t.Fatalf("unexpected %s handoff: %v (%s)\n%s", workflow, err, diagnostic, out)
		}
		if workflow == "review" {
			patch := strings.Index(result.BriefMarkdown, "+staged value")
			if patch < 0 || patch >= strings.Index(result.BriefMarkdown, "Original User Request") {
				t.Fatal("review should put the patch before earlier requests")
			}
		}
	}

	for _, fixture := range []struct {
		id, dir, goal string
		hour          int
	}{
		{"target", workspace, "Correct Codex goal", 1},
		{"other", root, "Wrong Codex goal", 2},
		{"older", workspace, "Older Codex goal", 0},
	} {
		path := filepath.Join(codexHome, "sessions", "2026", "02", "04", "rollout-"+fixture.id+".jsonl")
		metadata, err := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"cwd": fixture.dir}})
		if err != nil {
			t.Fatal(err)
		}
		message, err := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "user_message", "message": fixture.goal}})
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, path, string(metadata)+"\n"+string(message)+"\n"+
			`{"timestamp":"2026-02-04T00:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":90}}}}`+"\n"+
			`{"timestamp":"2026-02-04T00:01:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":0,"window_minutes":300,"resets_at":1770199200},"secondary":{"used_percent":42.5,"window_minutes":10080}}}}`+"\n"+
			`{"timestamp":"2026-02-04T00:02:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":0}},"rate_limits":null}}`+"\n"+
			`{"timestamp":"2026-02-04T00:03:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"secondary":{"used_percent":43,"window_minutes":10080}}}}`+"\n"+
			`{"type":"event_msg","payload":`)
		stamp := time.Date(2026, 2, 4, fixture.hour, 0, 0, 0, time.UTC)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	verify("Correct Codex goal", "Wrong Codex goal")
	out, summary, err := run(workspace, "status --json")
	if err != nil {
		t.Fatalf("Codex status: %v\n%s", err, summary)
	}
	var quota struct {
		ActiveSession *handuff.SessionSummary `json:"active_session"`
		UsageLimits   []struct {
			UsedPercent *float64  `json:"used_percent"`
			ObservedAt  time.Time `json:"observed_at"`
			ResetsAt    time.Time `json:"resets_at"`
		} `json:"usage_limits"`
	}
	if err := json.Unmarshal([]byte(out), &quota); err != nil || len(quota.UsageLimits) != 2 {
		t.Fatalf("expected two quota windows: %v\n%s", err, out)
	}
	if quota.ActiveSession == nil || !quota.ActiveSession.TokenBurnKnown || quota.ActiveSession.TokenBurn != 0 {
		t.Fatalf("expected an observed zero token count: %s", out)
	}
	primary, secondary := quota.UsageLimits[0], quota.UsageLimits[1]
	if primary.UsedPercent == nil || *primary.UsedPercent != 0 || primary.ObservedAt.Format(time.RFC3339) != "2026-02-04T00:01:00Z" || primary.ResetsAt.Unix() != 1770199200 ||
		secondary.UsedPercent == nil || *secondary.UsedPercent != 43 {
		t.Fatalf("unexpected quota values:\n%s", out)
	}

	for _, fixture := range []struct {
		name, cwd, goal string
		hour            int
	}{
		{"target", workspace, "Correct Claude goal", 1},
		{"other", root, "Wrong Claude goal", 2},
		{"older", workspace, "Older Claude goal", 0},
	} {
		path := filepath.Join(claudeHome, "projects", "encoded-project", fixture.name+".jsonl")
		cwd, err := json.Marshal(fixture.cwd)
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, path, `{"type":"user","cwd":`+string(cwd)+`,"message":{"content":"`+fixture.goal+`"}}
{"type":"assistant","message":{"id":"msg_1","usage":{"input_tokens":3,"output_tokens":2}}}
{"type":"assistant","message":{"id":"msg_1","usage":{"input_tokens":3,"output_tokens":5,"cache_read_input_tokens":10}}}
{"type":"user","message":{"content":[{"type":"tool_result","is_error":true,"content":[{"type":"text","text":"fixture tool failed"}]}]}}
{"type":"user","message":{"content":[{"type":"text","text":"Finish Claude follow-up"}]}}
`+`{"type":"assistant","message":`)
		stamp := time.Date(2026, 2, 5, fixture.hour, 0, 0, 0, time.UTC)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	verify("Correct Claude goal", "Wrong Claude goal")
	if out, summary, err := run(workspace, "--print"); err != nil || !strings.Contains(out, "Finish Claude follow-up") || !strings.Contains(out, "fixture tool failed") {
		t.Fatalf("Claude handoff: %v\n%s\n%s", err, summary, out)
	}
	if out, summary, err := run(workspace, "--workflow investigate --print"); err != nil ||
		!strings.Contains(out, "fixture tool failed") || strings.Index(out, "fixture tool failed") >= strings.Index(out, "Original User Request") {
		t.Fatalf("investigation should lead with recorded errors: %v (%s)\n%s", err, summary, out)
	}
	if out, summary, err := run(workspace, "status"); err != nil || !strings.Contains(out, "Active Harness: claude") || !strings.Contains(out, "Tokens Burned: 18") || !strings.Contains(out, "Quota unavailable") || strings.Contains(out, "Estimated Cost") {
		t.Fatalf("Claude status: %v\n%s\n%s", err, summary, out)
	}

	global := openCursorFixtureDB(t, filepath.Join(cursorUser, "globalStorage"), "cursorDiskKV")
	for key, value := range map[string]string{
		"composerData:target":   `{"fullConversationHeadersOnly":[{"bubbleId":"first","type":1},{"bubbleId":"reply","type":2},{"bubbleId":"last","type":1}]}`,
		"bubbleId:target:first": `{"type":1,"text":"Correct Cursor goal"}`,
		"bubbleId:target:reply": `{"type":2,"text":"Cursor assistant reply"}`,
		"bubbleId:target:last":  `{"type":1,"text":"Finish Cursor follow-up"}`,
		"composerData:other":    `{"conversation":[{"type":1,"text":"Wrong Cursor goal"}]}`,
		"composerData:older":    `{"conversation":[{"type":1,"text":"Older Cursor goal"}]}`,
		"composerData:broken":   `{"conversation":`,
	} {
		if _, err := global.Exec(`INSERT INTO cursorDiskKV VALUES (?, ?)`, key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := global.Close(); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		id, dir string
		hour    int
	}{{"target", workspace, 1}, {"other", root, 2}} {
		dir := filepath.Join(cursorUser, "workspaceStorage", fixture.id)
		path := filepath.ToSlash(fixture.dir)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		uri := url.URL{Scheme: "file", Path: path}
		metadata, err := json.Marshal(map[string]string{"folder": uri.String()})
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(dir, "workspace.json"), string(metadata))
		db := openCursorFixtureDB(t, dir, "ItemTable")
		stamp := time.Date(2026, 2, 6, fixture.hour, 0, 0, 0, time.UTC).UnixMilli()
		heads := []map[string]any{{"composerId": fixture.id, "lastUpdatedAt": stamp}}
		if fixture.id == "target" {
			heads = append(heads, map[string]any{"composerId": "older", "lastUpdatedAt": stamp - 1})
			heads = append(heads, map[string]any{"composerId": "broken", "lastUpdatedAt": stamp + 1})
		}
		index, err := json.Marshal(map[string]any{"allComposers": heads})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO ItemTable VALUES ('composer.composerData', ?)`, index); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	verify("Correct Cursor goal", "Wrong Cursor goal")
	if out, summary, err := run(workspace, "--print"); err != nil || !strings.Contains(out, "Finish Cursor follow-up") || strings.Contains(out, "Cursor assistant reply") {
		t.Fatalf("Cursor handoff: %v\n%s\n%s", err, summary, out)
	}
	if out, summary, err := run(workspace, "status"); err != nil || !strings.Contains(out, "Active Harness: cursor") || !strings.Contains(out, "Tokens Burned: unavailable") || strings.Contains(out, "Estimated Cost") {
		t.Fatalf("Cursor status: %v\n%s\n%s", err, summary, out)
	}
	report, summary, err := run(workspace, "status --json")
	var status handuff.SessionStatus
	if err != nil || summary != "" || json.Unmarshal([]byte(report), &status) != nil || len(status.Agents) != len(handuff.SupportedProviders()) ||
		status.Workspace != workspace || status.ActiveSession == nil || status.ActiveSession.Harness != "cursor" {
		t.Fatalf("expected mixed-agent status, got %v (%s)\n%s", err, summary, report)
	}
	fixtureAgents := map[string]bool{"antigravity": true, "claude": true, "codex": true, "cursor": true}
	for _, agent := range status.Agents {
		if fixtureAgents[agent.Harness] {
			if agent.Result != handuff.AgentMatched || agent.LastActive.IsZero() || agent.Active != (agent.Harness == "cursor") {
				t.Errorf("unexpected availability for %s: %+v", agent.Harness, agent)
			}
		} else if agent.Result != handuff.AgentNoSession || agent.Active {
			t.Errorf("expected no_session for unconfigured provider %s: %+v", agent.Harness, agent)
		}
		if agent.Harness == "codex" {
			if len(agent.UsageLimits) != 2 || agent.UsageLimits[0].UsedPercent != 0 || agent.UsageLimits[0].ResetsAt.IsZero() {
				t.Errorf("expected Codex observed zero quota with a reset time: %+v", agent.UsageLimits)
			}
		} else if len(agent.UsageLimits) != 0 {
			t.Errorf("unexpected quota for %s: %+v", agent.Harness, agent.UsageLimits)
		}
	}
	if out, summary, err := run(workspace, "providers --json"); err != nil || summary != "" ||
		!strings.Contains(out, `"gemini-cli"`) || !strings.Contains(out, `"opencode"`) || !strings.Contains(out, `"copilot"`) {
		t.Fatalf("expected providers JSON to include new providers: %v (%s)\n%s", err, summary, out)
	}
	if out, summary, err := run(workspace, "status"); err != nil || summary != "" ||
		!strings.Contains(out, "0.0% used") || !strings.Contains(out, "reset passed, awaiting fresh sample") {
		t.Fatalf("expected observed and expired quota in CLI status: %v (%s)\n%s", err, summary, out)
	}

	unmatched := filepath.Join(root, "unmatched")
	mkdir(t, unmatched)
	if out, summary, err := run(unmatched, "workspace"); err != nil || strings.TrimSpace(out) != unmatched || summary != "" {
		t.Fatalf("expected workspace %q, got %q with stderr %q and error %v", unmatched, out, summary, err)
	}
	if _, summary, err := run(unmatched, "--print"); err == nil || !strings.Contains(summary, "no matching agent session") {
		t.Fatalf("expected a clear workspace error, got %v\n%s", err, summary)
	}
	report, summary, err = run(unmatched, "status --json")
	var empty handuff.SessionStatus
	if err != nil || summary != "" || json.Unmarshal([]byte(report), &empty) != nil || empty.ActiveSession != nil || len(empty.Agents) != len(handuff.SupportedProviders()) {
		t.Fatalf("expected status without an active session: %v (%s)\n%s", err, summary, report)
	}
	for _, agent := range empty.Agents {
		if agent.Result != handuff.AgentNoSession || agent.Active {
			t.Errorf("unexpected availability in unmatched workspace: %+v", agent)
		}
	}
}

func openCursorFixtureDB(t *testing.T, dir, table string) *sql.DB {
	t.Helper()
	mkdir(t, dir)
	db, err := sql.Open("sqlite", filepath.Join(dir, "state.vscdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("CREATE TABLE " + table + " (key TEXT PRIMARY KEY, value BLOB)"); err != nil {
		t.Fatal(err)
	}
	return db
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestBrainTranscriptFallback(t *testing.T) {
	root := t.TempDir()
	t.Cleanup(func() {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err == nil {
				_ = os.Chmod(path, 0777)
			}
			return nil
		})
	})
	workspace := filepath.Join(root, "handuff-repo")
	mkdir(t, workspace)
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "unused-gitconfig"))

	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = workspace
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	brainDir := filepath.Join(home, ".gemini", "antigravity", "brain", "fallback-session", ".system_generated", "logs")
	mkdir(t, brainDir)
	transcript := filepath.Join(brainDir, "transcript.jsonl")
	writeFixture(t, transcript, `{"type":"USER_INPUT","content":"<USER_REQUEST>Fix brain fallback</USER_REQUEST>","created_at":"2026-02-10T12:00:00Z"}
{"type":"PLANNER_RESPONSE","content":"Editing file `+filepath.ToSlash(filepath.Join(workspace, "main.go"))+`","created_at":"2026-02-10T12:01:00Z"}
`)

	svc := handuff.NewService()
	status, err := svc.GetStatus(context.Background(), workspace)
	if err != nil {
		t.Fatalf("expected successful harvest via brain fallback, got error: %v", err)
	}
	if status.ActiveSession == nil || status.ActiveSession.Harness != "antigravity" {
		t.Fatalf("expected active harness 'antigravity', got: %v", status.ActiveSession)
	}
	if !strings.Contains(status.Goal, "Fix brain fallback") {
		t.Fatalf("expected goal to contain 'Fix brain fallback', got: %q", status.Goal)
	}

	subDir := filepath.Join(workspace, "cmd", "sub")
	mkdir(t, subDir)
	subStatus, err := svc.GetStatus(context.Background(), subDir)
	if err != nil {
		t.Fatalf("expected subdirectory to resolve via git root, got: %v", err)
	}
	if subStatus.ActiveSession == nil || subStatus.ActiveSession.Harness != "antigravity" {
		t.Fatalf("expected active harness 'antigravity' from subdir, got: %v", subStatus.ActiveSession)
	}
	neighbor := filepath.Join(root, "handuff")
	mkdir(t, neighbor)
	if status, err := svc.GetStatus(context.Background(), neighbor); err != nil || status.ActiveSession != nil {
		t.Fatal("a sibling with a shared path prefix matched the transcript")
	}
}

func TestUsageLimitAlertLines(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	future := now.Add(2 * time.Hour)

	limits := []handuff.UsageLimit{
		{
			Bucket:      "primary",
			Window:      "5h",
			UsedPercent: 82.5,
			ObservedAt:  now,
			ResetsAt:    future,
		},
		{
			Bucket:      "secondary",
			Window:      "1d",
			UsedPercent: 93.1,
			ObservedAt:  now,
			ResetsAt:    future,
		},
	}

	lines := usageLimitLines(limits, now)
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	if !strings.Contains(lines[0], "WARNING (approaching limit)") {
		t.Errorf("expected line 0 to have WARNING, got: %s", lines[0])
	}
	if !strings.Contains(lines[1], "CRITICAL (approaching limit)") {
		t.Errorf("expected line 1 to have CRITICAL, got: %s", lines[1])
	}
}

func TestPredictiveEventsSubscription(t *testing.T) {
	svc := handuff.NewService()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ws := t.TempDir()
	events, err := svc.Subscribe(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}

	// Read initial welcome event
	select {
	case ev := <-events:
		if ev.Type != handuff.EventSessionUpdated {
			t.Errorf("expected EventSessionUpdated, got %s", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for welcome event")
	}

	// Publish test rate limit alert
	svc.Publish(ws, handuff.Event{
		Type:      handuff.EventRateLimitApproaching,
		Timestamp: time.Now(),
		Payload: handuff.RateLimitAlertPayload{
			Harness:   "codex",
			Workspace: ws,
			Severity:  handuff.SeverityWarning,
			Message:   "Test warning",
		},
	})

	select {
	case ev := <-events:
		if ev.Type != handuff.EventRateLimitApproaching {
			t.Errorf("expected EventRateLimitApproaching, got %s", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for rate limit event")
	}
	cancel()
	select {
	case _, open := <-events:
		if open {
			t.Fatal("expected subscription to close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("subscription did not close after cancellation")
	}
}

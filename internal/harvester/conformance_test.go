package harvester

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// HarvesterConformanceCase defines the fixtures and expectations for verifying
// any Handuff provider harvester. Community contributors should add a test
// calling RunConformanceSuite for every new provider.
type HarvesterConformanceCase struct {
	ProviderID string
	Harvester  Harvester

	// SetupEmpty isolates the provider's storage env vars to an empty temp dir.
	SetupEmpty func(t *testing.T, emptyRoot string)

	// SetupFixtures populates isolated provider storage with:
	//   - an active session in targetWorkspace (newest),
	//   - an older session in targetWorkspace, and
	//   - a newer session in otherWorkspace (must be ignored).
	SetupFixtures func(t *testing.T, root, targetWorkspace, otherWorkspace string)

	WantGoal            string
	WantLastUserRequest string
	WantTokens          int
	WantTokensKnown     bool
	WantErrorSubstring  string
}

// RunConformanceSuite verifies that a Harvester obeys the Handuff provider contract.
func RunConformanceSuite(t *testing.T, tc HarvesterConformanceCase) {
	t.Helper()

	t.Run("registry_metadata", func(t *testing.T) {
		if tc.Harvester.Name() != tc.ProviderID {
			t.Fatalf("Harvester.Name() = %q, want %q", tc.Harvester.Name(), tc.ProviderID)
		}
		desc, ok := LookupProvider(tc.ProviderID)
		if !ok {
			t.Fatalf("provider %q is not registered via harvester.Register", tc.ProviderID)
		}
		if desc.DisplayName == "" {
			t.Fatalf("provider %q missing DisplayName", tc.ProviderID)
		}
		if !slices.Contains([]string{"cli", "ide", "extension"}, desc.Kind) {
			t.Fatalf("provider %q has invalid Kind %q", tc.ProviderID, desc.Kind)
		}
		if desc.DefaultAlternate == "" || !IsKnownProvider(desc.DefaultAlternate) {
			t.Fatalf("provider %q has unknown DefaultAlternate %q", tc.ProviderID, desc.DefaultAlternate)
		}
	})

	t.Run("empty_storage_returns_ErrNoSession", func(t *testing.T) {
		root := t.TempDir()
		workspace := filepath.Join(root, "workspace")
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			t.Fatal(err)
		}
		tc.SetupEmpty(t, filepath.Join(root, "empty-storage"))
		state, err := tc.Harvester.Harvest(context.Background(), workspace)
		if !errors.Is(err, ErrNoSession) {
			t.Fatalf("expected ErrNoSession for empty storage, got state=%+v err=%v", state, err)
		}
	})

	t.Run("workspace_isolation_and_extraction", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "target-workspace")
		other := filepath.Join(root, "other-workspace")
		unmatched := filepath.Join(root, "unmatched-workspace")
		for _, dir := range []string{target, other, unmatched} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		tc.SetupFixtures(t, root, target, other)

		// Unmatched workspace must return ErrNoSession.
		if state, err := tc.Harvester.Harvest(context.Background(), unmatched); !errors.Is(err, ErrNoSession) {
			t.Fatalf("expected ErrNoSession for unmatched workspace, got state=%+v err=%v", state, err)
		}

		// Target workspace must pick the newest target session and ignore other workspace.
		state, err := tc.Harvester.Harvest(context.Background(), target)
		if err != nil {
			t.Fatalf("Harvest(target) error: %v", err)
		}
		if state.SourceHarness != tc.ProviderID {
			t.Fatalf("SourceHarness = %q, want %q", state.SourceHarness, tc.ProviderID)
		}
		if state.Goal != tc.WantGoal {
			t.Fatalf("Goal = %q, want %q", state.Goal, tc.WantGoal)
		}
		if tc.WantLastUserRequest != "" && state.LastUserRequest != tc.WantLastUserRequest {
			t.Fatalf("LastUserRequest = %q, want %q", state.LastUserRequest, tc.WantLastUserRequest)
		}
		if tc.WantTokensKnown {
			if !state.TokensKnown || state.TokensBurned != tc.WantTokens {
				t.Fatalf("Tokens = (%v, %d), want (true, %d)", state.TokensKnown, state.TokensBurned, tc.WantTokens)
			}
		}
		if tc.WantErrorSubstring != "" {
			found := false
			for _, e := range state.LastErrors {
				if strings.Contains(e, tc.WantErrorSubstring) {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("LastErrors = %v, want substring %q", state.LastErrors, tc.WantErrorSubstring)
			}
		}
	})

	t.Run("cancelled_context", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "target")
		other := filepath.Join(root, "other")
		_ = os.MkdirAll(target, 0o755)
		_ = os.MkdirAll(other, 0o755)
		tc.SetupFixtures(t, root, target, other)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := tc.Harvester.Harvest(ctx, target)
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrNoSession) {
			t.Fatalf("unexpected error on cancelled context: %v", err)
		}
	})
}

func TestProviderRegistryIntegrity(t *testing.T) {
	providers := RegisteredProviders()
	if len(providers) < 7 {
		t.Fatalf("expected at least 7 registered providers, got %d", len(providers))
	}
	wantIDs := []string{"antigravity", "claude", "codex", "copilot", "cursor", "gemini-cli", "opencode"}
	gotIDs := make([]string, len(providers))
	for i, p := range providers {
		gotIDs[i] = p.ID
		if !IsKnownProvider(p.DefaultAlternate) {
			t.Errorf("provider %q has unknown DefaultAlternate %q", p.ID, p.DefaultAlternate)
		}
		if p.DefaultAlternate == p.ID {
			t.Errorf("provider %q should not set DefaultAlternate to itself", p.ID)
		}
	}
	for _, want := range wantIDs {
		if !slices.Contains(gotIDs, want) {
			t.Errorf("missing expected provider %q in %v", want, gotIDs)
		}
	}
	if !slices.IsSorted(gotIDs) {
		t.Errorf("RegisteredProviders() not sorted by ID: %v", gotIDs)
	}
}

func TestGeminiCLIConformance(t *testing.T) {
	RunConformanceSuite(t, HarvesterConformanceCase{
		ProviderID: "gemini-cli",
		Harvester:  GeminiCLIHarvester{},
		SetupEmpty: func(t *testing.T, emptyRoot string) {
			t.Setenv("HANDUFF_GEMINI_CLI_DIR", emptyRoot)
		},
		SetupFixtures: func(t *testing.T, root, target, other string) {
			base := filepath.Join(root, "gemini-cli")
			t.Setenv("HANDUFF_GEMINI_CLI_DIR", base)

			// Project 1: matched via .project_root
			targetHash := sha256Hex(target)
			targetChats := filepath.Join(base, "tmp", targetHash, "chats")
			if err := os.MkdirAll(targetChats, 0o755); err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(base, "tmp", targetHash, ".project_root"), []byte(target+"\n"), 0o644)

			olderFile := filepath.Join(targetChats, "session-older.json")
			_ = os.WriteFile(olderFile, []byte(`{"sessionId":"older","messages":[{"type":"user","content":"Older Gemini goal"}]}`), 0o644)
			olderTime := time.Now().Add(-2 * time.Hour)
			_ = os.Chtimes(olderFile, olderTime, olderTime)

			newerFile := filepath.Join(targetChats, "session-newer.json")
			_ = os.WriteFile(newerFile, []byte(`{
				"sessionId": "gem-123",
				"messages": [
					{"type":"user","content":"Add provider registry"},
					{"type":"gemini","timestamp":"2026-03-01T10:00:00Z","content":"Working on it","tokens":{"input":100,"output":50,"cached":25},"toolCalls":[{"name":"run_tests","status":"error","error":"go test failed"}]},
					{"type":"user","content":"Fix the failing test"}
				]
			}`), 0o644)

			// Project 2: other workspace (must be ignored even though newer)
			otherHash := sha256Hex(other)
			otherChats := filepath.Join(base, "tmp", otherHash, "chats")
			_ = os.MkdirAll(otherChats, 0o755)
			_ = os.WriteFile(filepath.Join(otherChats, "session-other.json"), []byte(`{"sessionId":"other","messages":[{"type":"user","content":"Wrong workspace goal"}]}`), 0o644)
		},
		WantGoal:            "Add provider registry",
		WantLastUserRequest: "Fix the failing test",
		WantTokensKnown:     true,
		WantTokens:          175,
		WantErrorSubstring:  "go test failed",
	})
}

func TestOpenCodeSQLiteConformance(t *testing.T) {
	RunConformanceSuite(t, HarvesterConformanceCase{
		ProviderID: "opencode",
		Harvester:  OpenCodeHarvester{},
		SetupEmpty: func(t *testing.T, emptyRoot string) {
			t.Setenv("HANDUFF_OPENCODE_DATA_DIR", emptyRoot)
		},
		SetupFixtures: func(t *testing.T, root, target, other string) {
			dataDir := filepath.Join(root, "opencode-data")
			if err := os.MkdirAll(dataDir, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HANDUFF_OPENCODE_DATA_DIR", dataDir)

			dbPath := filepath.Join(dataDir, "opencode.db")
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			schema := `
				CREATE TABLE project (id TEXT PRIMARY KEY, worktree TEXT NOT NULL);
				CREATE TABLE session (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, title TEXT, directory TEXT NOT NULL, time_updated INTEGER NOT NULL);
				CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, data TEXT NOT NULL, time_created INTEGER NOT NULL);
				CREATE TABLE part (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, session_id TEXT NOT NULL, data TEXT NOT NULL, time_created INTEGER NOT NULL);
			`
			if _, err := db.Exec(schema); err != nil {
				t.Fatal(err)
			}

			now := time.Now().UnixMilli()
			_, _ = db.Exec(`INSERT INTO project VALUES ('p-target', ?), ('p-other', ?)`, target, other)
			_, _ = db.Exec(`INSERT INTO session VALUES ('s-old', 'p-target', 'Old', ?, ?), ('s-new', 'p-target', 'New', ?, ?), ('s-other', 'p-other', 'Other', ?, ?)`,
				target, now-60_000, target, now-1_000, other, now)

			_, _ = db.Exec(`INSERT INTO message VALUES ('m1', 's-new', '{"role":"user"}', ?), ('m2', 's-new', '{"role":"assistant","tokens":{"input":80,"output":40,"reasoning":10,"cache":{"read":20,"write":5}}}', ?), ('m3', 's-new', '{"role":"user"}', ?)`,
				now-5_000, now-3_000, now-1_000)
			_, _ = db.Exec(`INSERT INTO part VALUES ('pt1', 'm1', 's-new', '{"type":"text","text":"Implement OpenCode harvester"}', ?), ('pt2', 'm2', 's-new', '{"type":"tool","state":{"status":"error","error":"sqlite table missing"}}', ?), ('pt3', 'm3', 's-new', '{"type":"text","text":"Add legacy JSON fallback"}', ?)`,
				now-5_000, now-3_000, now-1_000)
		},
		WantGoal:            "Implement OpenCode harvester",
		WantLastUserRequest: "Add legacy JSON fallback",
		WantTokensKnown:     true,
		WantTokens:          155,
		WantErrorSubstring:  "sqlite table missing",
	})
}

func TestOpenCodeSQLiteV2Conformance(t *testing.T) {
	RunConformanceSuite(t, HarvesterConformanceCase{
		ProviderID: "opencode",
		Harvester:  OpenCodeHarvester{},
		SetupEmpty: func(t *testing.T, emptyRoot string) {
			t.Setenv("HANDUFF_OPENCODE_DATA_DIR", emptyRoot)
		},
		SetupFixtures: func(t *testing.T, root, target, other string) {
			dataDir := filepath.Join(root, "opencode-v2-data")
			if err := os.MkdirAll(dataDir, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HANDUFF_OPENCODE_DATA_DIR", dataDir)

			dbPath := filepath.Join(dataDir, "opencode.db")
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			schema := `
				CREATE TABLE project (id TEXT PRIMARY KEY, worktree TEXT NOT NULL);
				CREATE TABLE session_v2 (
					id TEXT PRIMARY KEY,
					project_id TEXT NOT NULL,
					title TEXT,
					directory TEXT NOT NULL,
					path TEXT,
					cost REAL DEFAULT 0 NOT NULL,
					tokens_input INTEGER DEFAULT 0 NOT NULL,
					tokens_output INTEGER DEFAULT 0 NOT NULL,
					tokens_reasoning INTEGER DEFAULT 0 NOT NULL,
					tokens_cache_read INTEGER DEFAULT 0 NOT NULL,
					tokens_cache_write INTEGER DEFAULT 0 NOT NULL,
					time_updated INTEGER NOT NULL
				);
				CREATE TABLE session_message (
					id TEXT PRIMARY KEY,
					session_id TEXT NOT NULL,
					type TEXT NOT NULL,
					seq INTEGER NOT NULL,
					time_created INTEGER NOT NULL,
					data TEXT NOT NULL
				);
				CREATE TABLE session_part (
					message_id TEXT NOT NULL,
					session_id TEXT NOT NULL,
					ordinal INTEGER NOT NULL,
					type TEXT NOT NULL,
					time_created INTEGER NOT NULL,
					data TEXT NOT NULL,
					PRIMARY KEY (message_id, ordinal)
				);
			`
			if _, err := db.Exec(schema); err != nil {
				t.Fatal(err)
			}

			now := time.Now().UnixMilli()
			targetSlash := filepath.ToSlash(target)
			otherSlash := filepath.ToSlash(other)
			_, _ = db.Exec(`INSERT INTO project VALUES ('p-target', ?), ('p-other', ?)`, targetSlash, otherSlash)
			_, _ = db.Exec(`INSERT INTO session_v2 VALUES
				('s-old', 'p-target', 'Old v2', ?, '', 0, 10, 5, 0, 0, 0, ?),
				('s-new', 'p-target', 'New v2', ?, '', 0.12, 100, 50, 20, 30, 5, ?),
				('s-other', 'p-other', 'Other v2', ?, '', 0, 10, 5, 0, 0, 0, ?)`,
				targetSlash, now-60_000, targetSlash, now-1_000, otherSlash, now)

			_, _ = db.Exec(`INSERT INTO session_message VALUES
				('m1', 's-new', 'user', 1, ?, '{"text":"Migrate OpenCode harvester to v2"}'),
				('m2', 's-new', 'assistant', 2, ?, '{"tokens":{"input":100,"output":50,"reasoning":20,"cache":{"read":30,"write":5}}}'),
				('m3', 's-new', 'user', 3, ?, '{"text":"Verify active harness detection"}')`,
				now-5_000, now-3_000, now-1_000)
			_, _ = db.Exec(`INSERT INTO session_part VALUES
				('m2', 's-new', 0, 'tool', ?, '{"type":"tool","state":{"status":"error","error":{"message":"tool execution failed"}}}')`,
				now-3_000)
		},
		WantGoal:            "Migrate OpenCode harvester to v2",
		WantLastUserRequest: "Verify active harness detection",
		WantTokensKnown:     true,
		WantTokens:          205,
		WantErrorSubstring:  "tool execution failed",
	})
}

func TestOpenCodeDataDirsIncludesXDGDefault(t *testing.T) {
	t.Setenv("HANDUFF_OPENCODE_DATA_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no user home directory")
	}
	want := filepath.Join(home, ".local", "share", "opencode")
	dirs := opencodeDataDirs()
	found := false
	for _, d := range dirs {
		if sameWorkspace(d, want) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("opencodeDataDirs() = %v, expected %q to be included", dirs, want)
	}
}

func TestCopilotConformance(t *testing.T) {
	RunConformanceSuite(t, HarvesterConformanceCase{
		ProviderID: "copilot",
		Harvester:  CopilotHarvester{},
		SetupEmpty: func(t *testing.T, emptyRoot string) {
			t.Setenv("HANDUFF_VSCODE_USER_DIR", emptyRoot)
			t.Setenv("HANDUFF_COPILOT_DIR", filepath.Join(emptyRoot, "copilot"))
		},
		SetupFixtures: func(t *testing.T, root, target, other string) {
			userDir := filepath.Join(root, "vscode-user")
			t.Setenv("HANDUFF_VSCODE_USER_DIR", userDir)
			t.Setenv("HANDUFF_COPILOT_DIR", filepath.Join(root, "empty-copilot"))

			writeWorkspace := func(hash, dir string) string {
				wsDir := filepath.Join(userDir, "workspaceStorage", hash)
				sessionsDir := filepath.Join(wsDir, "chatSessions")
				if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
					t.Fatal(err)
				}
				uri := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(dir), "/")}).String()
				meta := fmt.Sprintf(`{"folder":%q}`, uri)
				if err := os.WriteFile(filepath.Join(wsDir, "workspace.json"), []byte(meta), 0o644); err != nil {
					t.Fatal(err)
				}
				return sessionsDir
			}

			targetSessions := writeWorkspace("ws-target", target)
			otherSessions := writeWorkspace("ws-other", other)

			// Older .json session
			older := filepath.Join(targetSessions, "old.json")
			_ = os.WriteFile(older, []byte(`{"sessionId":"old","creationDate":1700000000000,"requests":[{"message":{"text":"Old Copilot goal"}}]}`), 0o644)
			oldTime := time.Now().Add(-2 * time.Hour)
			_ = os.Chtimes(older, oldTime, oldTime)

			// Newer .jsonl mutation-log session
			nowMS := time.Now().UnixMilli()
			jsonl := strings.Join([]string{
				fmt.Sprintf(`{"kind":0,"v":{"sessionId":"cop-1","creationDate":%d,"requests":[{"timestamp":%d,"message":{"text":"Refactor auth middleware"}}]}}`, nowMS-5000, nowMS-5000),
				fmt.Sprintf(`{"kind":2,"k":["requests"],"v":[{"timestamp":%d,"message":{"text":"Verify token refresh edge case"},"result":{"errorDetails":{"message":"refresh token expired"}}}]}`, nowMS-1000),
			}, "\n")
			_ = os.WriteFile(filepath.Join(targetSessions, "new.jsonl"), []byte(jsonl), 0o644)

			// Other workspace session (must be ignored)
			_ = os.WriteFile(filepath.Join(otherSessions, "other.json"), []byte(`{"sessionId":"other","creationDate":1799999999000,"requests":[{"message":{"text":"Wrong Copilot workspace"}}]}`), 0o644)
		},
		WantGoal:            "Refactor auth middleware",
		WantLastUserRequest: "Verify token refresh edge case",
		WantErrorSubstring:  "refresh token expired",
	})
}

func TestCopilotCLIConformance(t *testing.T) {
	RunConformanceSuite(t, HarvesterConformanceCase{
		ProviderID: "copilot",
		Harvester:  CopilotHarvester{},
		SetupEmpty: func(t *testing.T, emptyRoot string) {
			t.Setenv("HANDUFF_COPILOT_DIR", emptyRoot)
			t.Setenv("HANDUFF_VSCODE_USER_DIR", filepath.Join(emptyRoot, "vscode"))
		},
		SetupFixtures: func(t *testing.T, root, target, other string) {
			copilotDir := filepath.Join(root, "copilot-home")
			t.Setenv("HANDUFF_COPILOT_DIR", copilotDir)
			t.Setenv("HANDUFF_VSCODE_USER_DIR", filepath.Join(root, "empty-vscode"))

			writeSession := func(id, cwd, events string, mod time.Time) {
				sDir := filepath.Join(copilotDir, "session-state", id)
				if err := os.MkdirAll(sDir, 0o755); err != nil {
					t.Fatal(err)
				}
				yaml := fmt.Sprintf("id: %s\ncwd: %s\nupdated_at: %s\n", id, cwd, mod.UTC().Format(time.RFC3339Nano))
				_ = os.WriteFile(filepath.Join(sDir, "workspace.yaml"), []byte(yaml), 0o644)
				evPath := filepath.Join(sDir, "events.jsonl")
				_ = os.WriteFile(evPath, []byte(events), 0o644)
				_ = os.Chtimes(evPath, mod, mod)
			}

			now := time.Now()
			writeSession("old-id", target, `{"type":"user.message","data":{"content":"Older Copilot CLI goal"}}`+"\n", now.Add(-2*time.Hour))

			// Active session using attached folder from ~/.copilot/chats/
			targetJSON, _ := jsonString(target)
			activeEvents := strings.Join([]string{
				`{"type":"session.start","data":{"sessionId":"cli-1","context":{"cwd":"` + filepath.ToSlash(filepath.Join(copilotDir, "chats", "2026-12-08", "scratch")) + `"}},"timestamp":"` + now.Add(-10*time.Second).UTC().Format(time.RFC3339Nano) + `"}`,
				`{"type":"user.message","data":{"content":"Handoff to GitHub Copilot CLI","attachments":[{"type":"directory","path":` + targetJSON + `}]},"timestamp":"` + now.Add(-8*time.Second).UTC().Format(time.RFC3339Nano) + `"}`,
				`{"type":"session.usage_record","data":{"usage":{"inputTokens":200,"outputTokens":50,"cacheReadTokens":10,"cacheWriteTokens":20,"reasoningTokens":15}},"timestamp":"` + now.Add(-5*time.Second).UTC().Format(time.RFC3339Nano) + `"}`,
				`{"type":"tool.execution_complete","data":{"success":false,"result":{"content":"copilot tool timed out"}},"timestamp":"` + now.Add(-3*time.Second).UTC().Format(time.RFC3339Nano) + `"}`,
				`{"type":"user.message","data":{"content":"Check tray takeover status"},"timestamp":"` + now.Add(-1*time.Second).UTC().Format(time.RFC3339Nano) + `"}`,
			}, "\n")
			writeSession("cli-1", filepath.Join(copilotDir, "chats", "2026-12-08", "scratch"), activeEvents, now.Add(-1*time.Second))

			// Other workspace session (must be ignored)
			writeSession("other-id", other, `{"type":"user.message","data":{"content":"Wrong Copilot CLI workspace"}}`+"\n", now)
		},
		WantGoal:            "Handoff to GitHub Copilot CLI",
		WantLastUserRequest: "Check tray takeover status",
		WantTokensKnown:     true,
		WantTokens:          295,
		WantErrorSubstring:  "copilot tool timed out",
	})
}

func TestClaudeConformance(t *testing.T) {
	RunConformanceSuite(t, HarvesterConformanceCase{
		ProviderID: "claude",
		Harvester:  ClaudeHarvester{},
		SetupEmpty: func(t *testing.T, emptyRoot string) {
			t.Setenv("CLAUDE_CONFIG_DIR", emptyRoot)
		},
		SetupFixtures: func(t *testing.T, root, target, other string) {
			cfgDir := filepath.Join(root, "claude-config")
			t.Setenv("CLAUDE_CONFIG_DIR", cfgDir)
			proj := filepath.Join(cfgDir, "projects", "encoded")
			if err := os.MkdirAll(proj, 0o755); err != nil {
				t.Fatal(err)
			}
			targetJSON, _ := jsonString(target)
			otherJSON, _ := jsonString(other)

			older := filepath.Join(proj, "older.jsonl")
			_ = os.WriteFile(older, []byte(`{"type":"user","cwd":`+targetJSON+`,"message":{"content":"Old Claude goal"}}`+"\n"), 0o644)
			oldTime := time.Now().Add(-2 * time.Hour)
			_ = os.Chtimes(older, oldTime, oldTime)

			newer := filepath.Join(proj, "newer.jsonl")
			lines := []string{
				`{"type":"user","cwd":` + targetJSON + `,"message":{"content":"Audit Claude session harvester"}}`,
				`{"type":"assistant","timestamp":"2026-03-01T12:00:00Z","cwd":` + targetJSON + `,"message":{"id":"msg_1","usage":{"input_tokens":50,"output_tokens":20,"cache_read_input_tokens":10,"cache_creation_input_tokens":5}}}`,
				`{"type":"user","cwd":` + targetJSON + `,"message":{"content":[{"type":"tool_result","is_error":true,"content":[{"type":"text","text":"build failed on windows"}]}]}}`,
				`{"type":"user","cwd":` + targetJSON + `,"message":{"content":"Ensure conformance test passes"}}`,
			}
			_ = os.WriteFile(newer, []byte(strings.Join(lines, "\n")+"\n"), 0o644)

			otherFile := filepath.Join(proj, "other.jsonl")
			_ = os.WriteFile(otherFile, []byte(`{"type":"user","cwd":`+otherJSON+`,"message":{"content":"Wrong Claude workspace"}}`+"\n"), 0o644)
		},
		WantGoal:            "Audit Claude session harvester",
		WantLastUserRequest: "Ensure conformance test passes",
		WantTokensKnown:     true,
		WantTokens:          85,
		WantErrorSubstring:  "build failed on windows",
	})
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(s)))
	return hex.EncodeToString(sum[:])
}

func jsonString(s string) (string, error) {
	return fmt.Sprintf("%q", s), nil
}

# Contributing an AI Provider to Handuff

Handuff uses a self-registering provider architecture so adding support for a new AI coding agent requires **one harvester file** and **one conformance test** — no hardcoded switches in the CLI, HTTP daemon, settings validator, usage history, or embedded web dashboard.

Once registered, your provider automatically appears in:

- `handuff providers` and `handuff providers --json`
- `GET /api/providers`
- `handuff status`, `handuff --target <id>`, `handuff usage --agent <id>`, and `handuff settings`
- The embedded web dashboard (`handuff serve`) target selector, agent status list, and usage history filter
- System tray / menu bar alternate-agent selection

---

## Quick Start (3 Steps)

### 1. Create `internal/harvester/<provider>.go`

Register your provider in an `init()` function and implement the `Harvester` interface:

```go
package harvester

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	Register(ProviderRegistration{
		Descriptor: ProviderDescriptor{
			ID:                "my-agent",          // Lowercase [a-z0-9-], stable API ID
			DisplayName:       "My Agent",          // Shown in CLI & dashboard
			Kind:              "cli",               // "cli", "ide", or "extension"
			DefaultAlternate:  "codex",             // Must be another registered provider ID
			TokenSource:       "my_agent_tokens",   // Optional: usage history source label
			QuotaSource:       "my_agent_quota",    // Optional: quota history source label
			StorageFormat:     "jsonl",             // e.g. "jsonl", "sqlite", "json+jsonl"
			EnvOverrides:      []string{"HANDUFF_MY_AGENT_DIR"},
			WindowExecutables: []string{"my-agent.exe"},
			Capabilities: ProviderCapabilities{
				SessionHistory: true,
				TokenUsage:     true,
				QuotaLimits:    false,
				CostEstimate:   false,
				ErrorTracking:  true,
			},
		},
		New: func() Harvester { return MyAgentHarvester{} },
	})
}

type MyAgentHarvester struct{}

func (MyAgentHarvester) Name() string { return "my-agent" }

func (h MyAgentHarvester) Harvest(ctx context.Context, workspaceDir string) (*SessionState, error) {
	// 1. Resolve local storage path (honor EnvOverrides first for testability & custom setups).
	// 2. If storage does not exist, return nil, ErrNoSession.
	// 3. Match sessions to workspaceDir using workspaceMatches(sessionDir, workspaceDir).
	// 4. Return the most recently updated matching *SessionState, or nil, ErrNoSession.
	return nil, ErrNoSession
}
```

### 2. Add Conformance Tests in `internal/harvester/<provider>_test.go`

Use `RunConformanceSuite` (from `internal/harvester/conformance_test.go`) to verify registry metadata, empty-storage handling, workspace isolation, newest-session selection, field extraction, and context cancellation:

```go
package harvester

import "testing"

func TestMyAgentConformance(t *testing.T) {
	RunConformanceSuite(t, HarvesterConformanceCase{
		ProviderID: "my-agent",
		Harvester:  MyAgentHarvester{},
		SetupEmpty: func(t *testing.T, emptyRoot string) {
			t.Setenv("HANDUFF_MY_AGENT_DIR", emptyRoot)
		},
		SetupFixtures: func(t *testing.T, root, target, other string) {
			// Populate temp fixtures with:
			// - an older session for target
			// - a newer active session for target
			// - an even newer session for other (must be ignored)
		},
		WantGoal:            "Initial user prompt",
		WantLastUserRequest: "Latest follow-up prompt",
		WantTokensKnown:     true,
		WantTokens:          120,
		WantErrorSubstring:  "test failed",
	})
}
```

Run tests:

```sh
go test -v ./internal/harvester/...
go test ./...
```

### 3. Optional: Desktop Companion Window Linking

The Go backend and web dashboard discover new providers automatically. If you also want the native **Windows Desktop Companion** (`desktop/`) to detect and link the provider's desktop window:

1. Add the enum entry to `Agent` in `desktop/lib/model/companion_models.dart` (with its exact registry `id` if it contains a hyphen, e.g. `myAgent('My Agent', 'my-agent')`).
2. Map its Windows executable name(s) in `desktop/windows/runner/companion.cpp`.
3. Run `flutter analyze` and `flutter test` inside `desktop/`.

---

## Harvester Contract & Best Practices

Follow these rules so every provider behaves predictably across macOS, Linux, and Windows:

| Requirement | Details |
| :--- | :--- |
| **Read-only access** | Never modify or create files inside a provider's storage directory. Open SQLite databases with `openSessionDB(path)` (opens with `mode=ro`). |
| **Missing storage** | If the provider is not installed or has no sessions for `workspaceDir`, return `(nil, ErrNoSession)`. Reserve non-`ErrNoSession` errors for genuine I/O or corrupt-data failures (`scan_unavailable`). |
| **Workspace matching** | Always use `workspaceMatches(sessionDir, workspaceDir)` (from `internal/harvester/session.go`). It handles OS path normalization, Windows case-insensitivity, and Git repository root resolution. |
| **Context cancellation** | Check `ctx.Err()` inside directory and file loops so slow disks or large histories abort promptly within Handuff's 8-second scan budget. |
| **Skip stale files early** | Compare file `ModTime()` against `latest.LastUpdated` before reading large transcripts when timestamps allow. |
| **Token & quota honesty** | Only set `TokensKnown = true` when a real token count was observed (including `0`). Leave `UsageLimits` empty when the provider does not expose quota windows locally — never fabricate percentages or dollar costs. |
| **Environment overrides** | Support a `HANDUFF_<PROVIDER>_DIR` (and any upstream env var like `CODEX_HOME` or `CLAUDE_CONFIG_DIR`) so users with custom setups and automated tests can isolate storage cleanly. |

---

## Reusable Helpers in `internal/harvester/session.go`

- `workspaceMatches(sessionDir, targetDir string) bool` — matches exact paths and shared Git roots across Windows/macOS/Linux.
- `openSessionDB(path string) (*sql.DB, error)` — opens a local SQLite database strictly in read-only mode (`mode=ro`).
- `readJSONLines(ctx context.Context, path string, visit func([]byte) bool) error` — streams large `.jsonl` files (up to 16 MiB lines) with context cancellation.
- `vscodeWorkspaceMatches(metadata []byte, workspaceDir string) bool` — matches VS Code / Cursor `workspace.json` (`folder` URI and `.code-workspace` multi-root files).
- `fileURIPath(value string) string` — converts `file://` URIs into OS-native paths.
- `appendRecentError(errs []string, message string) []string` — keeps a bounded ring of the 3 most recent errors.

---

## Built-In Providers Reference

| ID | Display Name | Kind | Storage Format | Env Overrides |
| :--- | :--- | :--- | :--- | :--- |
| `antigravity` | Antigravity | IDE | SQLite + JSONL | — |
| `claude` | Claude Code | CLI | JSONL | `CLAUDE_CONFIG_DIR` |
| `codex` | Codex | CLI | JSONL | `CODEX_HOME` |
| `copilot` | GitHub Copilot | Extension | JSON + JSONL | `HANDUFF_COPILOT_DIR`, `COPILOT_HOME`, `HANDUFF_VSCODE_USER_DIR` |
| `cursor` | Cursor | IDE | SQLite | `HANDUFF_CURSOR_USER_DIR` |
| `gemini-cli` | Gemini CLI | CLI | JSON + JSONL | `HANDUFF_GEMINI_CLI_DIR`, `GEMINI_CLI_HOME` |
| `opencode` | OpenCode | CLI | SQLite + JSON | `HANDUFF_OPENCODE_DATA_DIR`, `XDG_DATA_HOME` |

---

## Submitting Your Provider PR

1. Branch off `dev`: `git checkout dev && git checkout -b feat/provider-<name>`
2. Verify all tests pass: `go test ./...`
3. Open a pull request targeting `dev` (never `main`).

# Handuff Architecture & UI-Agnostic Design

Handuff features use a shared backend with documented, machine-readable interfaces. New workflows should be available to independently built frontends through the Go service, local HTTP/SSE, or CLI JSON. The embedded dashboard consumes the public daemon API.

Handuff is architected around **Hexagonal / Ports & Adapters Architecture**. The core domain logic is completely divorced from the terminal, stdin/stdout, and filesystem side-effects, making it trivial to pair with **any UI layer**:

1. **Native Desktop Apps**: [Wails](https://wails.io) (Go + React/Vue/Svelte), [Tauri](https://tauri.app) (Rust/Web frontend invoking `handuff`), Fyne.
2. **Menu Bar / System Tray**: macOS / Windows tray app (via `getlantern/systray` or Tauri background tray).
3. **Local Web UI**: Single-page dashboard (React/Svelte/Vanilla) connected over local REST/SSE daemon (`handuff serve`).
4. **Terminal TUIs**: [Bubble Tea](https://github.com/charmbracelet/bubbletea) / Lip Gloss.
5. **IDE Extensions / MCP**: VS Code extension or Model Context Protocol server communicating via JSON over stdin/stdout or HTTP.
6. **Command-Line Interface (CLI)**: Fast, scriptable binary (`handuff`).

---

## 1. Architectural Layers

```
                ┌───────────────────────────────────────────────────────────────┐
                │                         UI LAYERS                             │
                ├──────────────┬──────────────┬─────────────────┬───────────────┤
                │     CLI      │   Web / SSE  │ Desktop/Tray    │  IDE / MCP    │
                │(cmd/handuff) │(handuff serve│(Flutter / Tauri)│(JSON-RPC / SSE│
                └───────┬──────┴──────┬───────┴───────┬─────────┴───────┬───────┘
                        │             │               │                 │
                        ▼             ▼               ▼                 ▼
           ┌──────────────────────────────────────────────────────────────────────┐
           │                  INGRESS ADAPTERS & SERIALIZERS                      │
           │        • Terminal Formatter  • HTTP/SSE Server  • JSON DTOs          │
           └──────────────────────────────────┬───────────────────────────────────┘
                                              │
                                              ▼
           ┌──────────────────────────────────────────────────────────────────────┐
           │                     CORE SERVICE: pkg/handuff                        │
           │                                                                      │
           │  • GetStatus(ctx, dir) (*SessionStatus, error)                       │
           │  • GenerateHandoff(ctx, req) (*HandoffResponse, error)               │
           │  • Subscribe(ctx, dir) (<-chan Event, error) [Reactive SSE/Sockets]  │
           └──────────────────┬───────────────────────────────┬───────────────────┘
                              │                               │
                              ▼                               ▼
               ┌─────────────────────────────┐ ┌─────────────────────────────┐
               │      HARVESTER PORTS        │ │    DISTILLATION ENGINE      │
               │  • AntigravityHarvester     │ │  • Noise Filtering          │
               │  • CodexHarvester           │ │  • Working Set Deduplication│
               │  • ClaudeCodeHarvester      │ │  • Markdown Brief Template  │
               │  • GitStateInspector        │ └─────────────────────────────┘
               └─────────────────────────────┘
```

---

## 2. The 3 Ways to Pair Handuff with Any UI

### Option A: The Universal HTTP & SSE Daemon (`handuff serve`)
Any web-based UI (React, Svelte, Vue, Electron, or Tauri) connects to Handuff running as a lightweight local daemon on `127.0.0.1:4321`:

- `GET /` serves the embedded workspace dashboard. `GET /health` returns daemon health and its default workspace.
- `GET /api/providers` returns the registered AI provider descriptors (`id`, `display_name`, `kind`, `default_alternate`, `storage_format`, `env_overrides`, `capabilities`). The CLI exposes the same list via `handuff providers --json`. See [docs/CONTRIBUTING_PROVIDERS.md](docs/CONTRIBUTING_PROVIDERS.md) to add a new provider.
- `GET /api/status?dir=<workspacePath>` returns the resolved `workspace`, active session, Git status, and an `agents` array. It shares the schema of `handuff status --json`.
- `POST /api/handoff` accepts a JSON object such as `{"workspace_dir":"...","target_agent":"codex"}` and returns the generated brief. The default includes a bounded Git diff. Set `include_diff` to false to omit it or `max_diff_lines` to a positive integer to further cap it. Request bodies are limited to 16 KiB.
  Set `workflow` to `general`, `continue`, `review`, or `investigate`. Omitting it selects `general`. The response echoes the selected workflow and an unsupported ID returns HTTP 400. CLI clients use `--workflow` with the same IDs and can read the result through `--json`.
- `GET /api/events?dir=<workspacePath>` opens a Server-Sent Events stream. The daemon refreshes each subscribed workspace in the background and sends session changes, token increases, and observed quota threshold alerts.
- `GET /api/checkpoints` lists saved checkpoint metadata for the daemon workspace. `POST /api/checkpoints` saves a name and the generated handoff response as `{"name":"Before the migration","handoff":{…}}`. `GET /api/checkpoints/{id}` opens the saved Markdown and reports whether the current Git revision changed.

The workspace defaults to the daemon's working directory. HTTP access is loopback-only, and browser requests must use the same origin as the daemon. API errors use an `error` string in a JSON object.

### Shared settings

`GET /api/settings` and `handuff settings --json` return the stored overrides for `target_agent`, `workflow`, `include_diff`, and `record_usage`. A null field uses the entry point's built-in default. Send a partial JSON object on stdin to `handuff settings --apply --json`. Omitted fields keep their values, null clears a field, and false is an explicit override. Use `handuff settings --reset --json` to clear all overrides.

Explicit request fields or CLI flags take precedence over saved preferences. Use `--include-diff=false` to omit a patch, or `handuff serve --record-usage=false` to override saved recording for that daemon. Handoff requests read preferences when they run. Recording preferences take effect when a daemon starts.

### Usage history for custom frontends

`GET /api/usage/history` and `handuff usage --json` share a response schema. The daemon scopes history to its startup directory, and the CLI uses its working directory. Launch with `handuff serve --record-usage` to record locally without a browser. A first scan starts immediately, with subsequent scans about every 15 seconds. Read-only queries leave the local store untouched. The database is `handuff/usage.sqlite` under the user configuration directory.

- Filters are `agent`, `from` (inclusive), `to` (exclusive), and `limit` (default 200, maximum 1000). Dates use RFC3339 and default to the seven days ending at the request time. Pass the response's `from`, `to`, and `next_before_id` as the same bounds and `before_id` to retrieve older rows. CLI flags use the same names with `--before-id` for the cursor.
- The response contains `workspace`, `from`, `to`, `started_at`, `last_success_at`, and `observations` in reverse collection order. `recording` describes whether the responding daemon was launched with recording enabled. The standalone CLI reports false and can read an active daemon's recent observations.
- Each observation includes `harness`, `session_id`, `kind`, `source`, and `observed_at` (the local collection time). `source_at` is the source observation time when available. A `session_tokens` sample has cumulative `tokens`, including observed zero, and may have `baseline: true` for the first reading or a counter decrease. A `quota` sample contains the observed window and reset information in `quota`.
- Consumers should display missing readings as unavailable. Both `api_equivalent_estimated_usd` and `actual_charges_usd` are null in this version. Existing `cost_est_usd` values in session status are legacy blended illustrations. History reports local observations from collection onward.

Each entry in `agents` has a `harness` ID, a `result` of `matched`, `no_session`, or `scan_unavailable`, an `active` boolean, and a `usage_limits` array. Matched sessions include `last_active` when known. An empty quota array means no observation, and a recorded `used_percent` of zero is a valid reading. Use `resets_at` when present to display expiry. A valid workspace with zero matches returns HTTP 200 with `active_session` omitted. A partial scan includes successful matches and flags unchecked or failed agents. The top-level quota remains scoped to the active session.

A native frontend can launch `handuff serve --port 0` in its selected workspace and use the loopback address printed at startup. Fetch status on connection and after session events, and poll if the UI needs to pick up activity changes for non-active agents. Browser frontends need to share the daemon origin or use a native bridge that calls the loopback API.

### Option B: Direct Go Library Import (`pkg/handuff`)
For Go-based desktop GUI frameworks like **Wails** or **Fyne**:
```go
import "handuff/pkg/handuff"

svc := handuff.NewService()
status, err := svc.GetStatus(context.Background(), "/path/to/project")
// Direct memory call — zero IPC overhead, zero network sockets needed
```

### Option C: Machine-Readable JSON Subprocess (`--json`)
For shell scripts, Alfred workflows, Raycast extensions, or lightweight wrapper apps:
```bash
$ handuff status --json
$ handuff --target codex --json
```
Returns structured JSON on `stdout` without user-facing terminal banners or ANSI color codes.

---

## 3. Real-Time Reactive Event Stream

To prevent UIs from polling on intervals, `pkg/handuff` exposes typed event channels:

```go
type Event struct {
    Type      EventType   `json:"type"`      // SESSION_UPDATED, TOKEN_BURN_SPIKE, RATE_LIMIT_APPROACHING
    Timestamp time.Time   `json:"timestamp"`
    Payload   any         `json:"payload"`
}
```

Clients can subscribe over Go channels or SSE (`/api/events`). Quota alerts are based on observed usage at 80% and 90%, and each quota window is tracked independently.

---

## 4. Git Workflow & Branching Governance (`dev` as Source of Truth)

To ensure stability across multi-agent handoffs and continuous development, all contributors and AI agents must strictly follow the `dev`-centric branching model:

```
[feat/* / fix/*] ───► PR / Merge ───► [dev] (Integration / Source of Truth)
                                         │
                                         ▼ (Release PR only)
                                      [main] (Production / Stable)
```

### Architectural Rules for Git Operations:
1. **`dev` is the Single Source of Truth**:
   - All ongoing development, integration, and feature staging happens on the `dev` branch.
   - All new feature branches (`feat/...`) or bugfix branches (`fix/...`) **must branch off `dev`**.
2. **`main` is Protected / Production Only**:
   - Direct commits or direct pushes from feature branches to `main` are strictly prohibited.
   - `main` receives updates exclusively through pull requests merged from `dev` after verification.
3. **Agent Protocol**:
   - Any AI agent (Antigravity, Codex, Claude Code, Cursor) starting a new task must verify it is branching from `dev` (`git checkout dev && git pull && git checkout -b feat/<name>`).
   - When a task is complete and tests pass, the branch is merged into `dev`.


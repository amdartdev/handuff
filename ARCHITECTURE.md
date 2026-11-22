# Handuff Architecture & UI-Agnostic Design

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

- `GET /api/status?dir=<workspacePath>`: Retrieves active session metrics, token burn, and git status.
- `POST /api/handoff`: Body: `{"workspace_dir": "...", "target_agent": "codex"}` -> Returns generated brief.
- `GET /api/events?dir=<workspacePath>`: Real-time **Server-Sent Events (SSE)** stream. Automatically pushes `TOKEN_BURN_SPIKE`, `RATE_LIMIT_APPROACHING`, and `SESSION_UPDATED` events to your frontend.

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

Any UI can subscribe to this stream over Go channels or SSE (`/api/events`) to show real-time burn gauges and trigger rate-limit warning banners before the model hits its quota wall.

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


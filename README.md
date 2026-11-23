# Handuff 🪓

**Handuff** is a local Go CLI that turns Antigravity, Codex, Claude Code, or Cursor session context and Git changes into a compact brief so you can switch coding agents at any time.

---

## 💡 The Problem & The Wedge

Heavy AI-assisted developers spend $60–$200+/mo across multiple subscriptions (Google Antigravity, OpenAI Codex/ChatGPT, Anthropic Claude Code, Cursor).

You might switch agents to get a second opinion, use a different tool for the next stage of a task, or keep working after hitting a rate limit. In each case, a fresh chat needs the current goal, recent changes, and enough context to pick up where you left off. Handuff gathers that context into a Markdown brief you can pass to the agent you choose.

---

## 🎯 Target User & Persona

- **Profile**: Software engineers who switch between coding agents during a project.
- **Pain Level**: 4 / 5
- **Willingness to Pay**: 4 / 5 ($29 one-time Pro or $12/mo team/sync)
- **Ease to Build**: 4 / 5

---

## ⚡ CLI Ergonomics

```bash
# 1. Default: Inspects current project, extracts active session,
#    formats brief, and copies straight to clipboard:
$ handuff

# 2. Inspect active session, token usage, and changed files:
$ handuff status

# 3. Pipe directly into the next agent's CLI:
$ handuff --print | codex -
$ handuff --print | claude --prompt-file -
$ handuff --print | aider

# 4. Save handover brief to local markdown file:
$ handuff --out .handuff.md
```

On Windows, run `handuff tray` (or `handuff tray [workspace]`) from the command line whenever you want the tray companion running. You don't need to specify a target agent; Handuff acts as an ambient monitor tracking active AI sessions, token burn, and quota limits in real time. If you do decide to copy a handoff brief, it intelligently defaults the target to your alternate agent (or you can override it with `handuff --target cursor tray`). Open the hidden-icons area if the icon is tucked away. Choose **Exit** from the menu to stop the companion.

On macOS, build from the repository with Go and Apple's Command Line Tools, then launch from a signed-in desktop session:

```sh
CGO_ENABLED=1 go build -o ./handuff ./cmd/handuff
./handuff tray
```

Open **Handuff** in the menu bar to see the active agent and recorded quota, copy a brief, or choose **Quit Handuff**. To watch a different project, run `./handuff tray /path/to/workspace`. Use `./handuff --target cursor tray` to choose the receiving agent.

`handuff status`, `handuff status --json`, and the Windows tray menu show the latest quota windows recorded by the active agent. Frontends can read the same `usage_limits` array through the Go service or the daemon's `GET /api/status?dir=<workspacePath>`. Each window includes the used percentage, observation time, and reset time when provided. The tray automatically stays updated in the background without requiring manual clicks.

Quota observations currently come from the matching Codex session's local rollout. The array is empty when the selected session has no quota sample, including Claude Code, Cursor, and Antigravity sessions. The observations update as Codex records new samples.

Run Handuff from the workspace directory recorded by the source agent. You can generate a handoff while its session is still active and has usage left. If multiple agents have matching sessions, Handuff uses the most recently active one. The completion summary shows Antigravity's approximate cost at a fixed blended rate of $3 USD per million tokens. For Codex and Claude Code, the summary shows token counts when available and omits the dollar amount.

Run `handuff workspace` to see the absolute path Handuff will use. The handoff summary also shows this path. With `--print`, the workspace line goes to stderr so stdout contains only the Markdown brief.

For example, to switch to Cursor for a review, run `handuff --target cursor` and paste the clipboard brief into a new Cursor chat. Tell Cursor what you want it to review.

---

## 🛠️ Architecture Overview

- **Engine**: Go binary with an embedded SQLite driver for reading the Antigravity index. Git must be available on your PATH to capture working changes.
- **Trace Harvesters**:
  - **Antigravity**: Matches the workspace through `conversation_summaries.db` and parses local session traces at `~/.gemini/antigravity/brain/<id>/.system_generated/logs/transcript.jsonl`.
  - **Codex**: Parses local rollout files in `~/.codex/sessions/` or `$CODEX_HOME/sessions/` and matches the recorded working directory.
  - **Claude Code**: Parses local session transcripts in `~/.claude/projects/` or `$CLAUDE_CONFIG_DIR/projects/` and matches the recorded working directory.
  - **Cursor**: Reads the desktop app's local SQLite chat history in read-only mode and matches the workspace metadata. Set `HANDUFF_CURSOR_USER_DIR` to the Cursor `User` directory if it is outside the default OS config location. Cursor usage and billing data are unavailable in this integration.
  - **Claude Code and Cursor**: Planned session sources.
  - **Git Engine**: Collects changed files plus bounded staged and unstaged patch previews.
- **Distiller**: Summarizes prior requests, constraints, modified files, and recent errors for the receiving agent. Include what you want the agent to do when you share the brief.
- **Output**: Native system clipboard (`atotto/clipboard`), `stdout`, or `.handuff.md`.

---

## 🗺️ Roadmap & Phases

- [x] **Phase 1 (Day 1 - Core Wedge)**:
  - [x] Go CLI scaffold.
  - [x] Antigravity transcript parser + Git diff inspector.
  - [x] Structured Markdown brief generator.
  - [x] Cross-platform clipboard output (`handuff`).
- [x] **Phase 2 (Day 2 - Multi-Agent & Status)**:
  - [x] Codex rollout parser.
  - [x] Token and spend counter (`handuff status`).
  - [x] STDOUT piping (`handuff --print | codex`).
- [ ] **Phase 3 (Expansion)**:
  - [x] Claude Code session transcript parser.
  - [x] Cursor session parser.
  - [x] Windows system tray companion.
  - [x] macOS menu-bar companion implementation.
  - [ ] When a Mac is available, build with cgo enabled and test the menu-bar companion. Confirm that the menu shows the active agent and available quota, that a copied brief pastes correctly, and that **Quit Handuff** removes the menu item.
  - [x] Predictive rate-limit alerts (native tray notifications + SSE events).

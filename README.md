# Handuff 🪓

**Handuff** is a local Go CLI that turns Antigravity, Claude Code, Codex, Cursor, Gemini CLI, GitHub Copilot, or OpenCode session context and Git changes into a compact brief so you can switch coding agents at any time.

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

`handuff status` and the workspace dashboard show the latest matching session and observed quota for each supported agent. `handuff status --json` and `GET /api/status?dir=<workspacePath>` expose the same `agents` array. The top-level `usage_limits` still represents the active session and is also used by the tray. Each quota window includes the used percentage, observation time, and reset time when provided.

Quota observations currently come from matching Codex rollouts. A missing sample leaves the agent's quota array empty. Status reports distinguish missing sessions from unavailable scans.

Quota alerts warn at 80% and become critical at 90% of an observed window. Expired observations stop triggering alerts. In JSON, `token_burn_known` distinguishes an observed zero from a missing token count.

Run `handuff serve` from your project and open the printed loopback URL for the workspace dashboard. It shows the active session, Git branch, and available usage. Choose a receiving agent and whether to include the Git diff, then generate and copy the Markdown preview. Use `handuff serve --port 4322` to select another port. The dashboard is bundled with the executable.

The Windows desktop companion adds an opt-in floating menu over linked agent windows. The main window stays available from the tray when closed. Its Settings screen manages shared defaults for the receiving agent, workflow, Git diff, and usage recording. See [Windows companion setup](desktop/README.md).

Choose **Continue implementation**, **Review changes**, or **Investigate a failure** when you want the brief to give the receiving agent a specific task. The CLI accepts the same workflows as `--workflow continue`, `--workflow review`, and `--workflow investigate`. For example, run `handuff --target cursor --workflow review --print`. The default is a general handoff.

To keep a brief for later, generate a preview, enter a checkpoint name, and select **Save checkpoint**. Reopen it under **Saved checkpoints**, even after the source session ends. Handuff shows the branch, commit, and capture time and tells you if the current branch or commit differs. Checkpoints are stored as local JSON under `handuff/checkpoints` in your user configuration directory. A saved checkpoint includes the exact preview, including any Git diff you chose to include.

Run `handuff serve --record-usage` to save usage readings from the current workspace while the daemon runs. The dashboard shows the last seven days, and `handuff usage --json` reads the same locally stored history. Add `--agent codex`, `--from`, or `--to` to filter the report. Readings record cumulative session tokens or observed quota. API-equivalent estimates and actual charges are unavailable in this release.

Run Handuff from the workspace directory recorded by the source agent. You can generate a handoff while its session is still active and has usage left. If multiple agents have matching sessions, Handuff uses the most recently active one. The completion summary shows Antigravity's approximate cost at a fixed blended rate of $3 USD per million tokens. For Codex and Claude Code, the summary shows token counts when available and omits the dollar amount.

Run `handuff workspace` to see the absolute path Handuff will use. The handoff summary also shows this path. With `--print`, the workspace line goes to stderr so stdout contains only the Markdown brief.

For example, to switch to Cursor for a review, run `handuff --target cursor` and paste the clipboard brief into a new Cursor chat. Tell Cursor what you want it to review.

---

## 🛠️ Architecture Overview

- **Engine**: Go binary with an embedded SQLite driver for reading the Antigravity index. Git must be available on your PATH to capture working changes.
- **Trace Harvesters** (self-registering via `internal/harvester/registry.go`; run `handuff providers` to inspect capabilities and env overrides):
  - **Antigravity** (`antigravity`): Matches the workspace through `conversation_summaries.db` and parses local session traces at `~/.gemini/antigravity/brain/<id>/.system_generated/logs/transcript.jsonl`.
  - **Claude Code** (`claude`): Parses local session transcripts in `~/.claude/projects/` or `$CLAUDE_CONFIG_DIR/projects/` and matches the recorded working directory.
  - **Codex** (`codex`): Parses local rollout files in `~/.codex/sessions/` or `$CODEX_HOME/sessions/` and matches the recorded working directory, including observed quota windows.
  - **Cursor** (`cursor`): Reads the desktop app's local SQLite chat history in read-only mode and matches the workspace metadata. Set `HANDUFF_CURSOR_USER_DIR` to override the Cursor `User` directory.
  - **Gemini CLI** (`gemini-cli`): Reads project-scoped chat sessions (`chats/*.json`, `chats/*.jsonl`, and `logs.json`) under `~/.gemini/tmp/<project_hash>/`. Set `HANDUFF_GEMINI_CLI_DIR` or `GEMINI_CLI_HOME` to override.
  - **GitHub Copilot** (`copilot`): Reads both GitHub Copilot CLI/Desktop sessions (`~/.copilot/session-state/<id>/workspace.yaml` + `events.jsonl`, including token usage and attached folders) and VS Code / VS Code Insiders Copilot Chat sessions (`workspaceStorage/<hash>/chatSessions/`). Set `HANDUFF_COPILOT_DIR`, `COPILOT_HOME`, or `HANDUFF_VSCODE_USER_DIR` to override.
  - **OpenCode** (`opencode`): Reads OpenCode's local SQLite database (`opencode.db`) in read-only mode, with fallback to legacy JSON storage. Set `HANDUFF_OPENCODE_DATA_DIR` or `XDG_DATA_HOME` to override.
  - **Community Providers**: Want to add another AI coding agent? See [Contributing an AI Provider](docs/CONTRIBUTING_PROVIDERS.md) for the single-file registration pattern and conformance test suite.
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
  - [x] Threshold-based quota alerts (Windows tray notifications and SSE events).

### Next milestones

- [x] **Local workspace dashboard.** Serve the dashboard from `handuff serve`. Show the resolved workspace path, branch, active agent, last activity, and available usage. Handle missing sessions and daemon disconnects. Let users choose a target, preview the brief with or without the Git diff, and copy it.
- [x] **Local checkpoints.** Save and reopen named handoff snapshots after the source session moves on. Store the workspace, branch, commit, and capture time with each snapshot. Show when the current branch or commit differs from the saved one.
- [x] **Agent availability.** List supported agents with matching sessions in the selected workspace and show when each was last active. Display observed quota and reset times where present, flag expired observations, and show “quota unavailable” when the integration has no data.
- [x] **Handoff workflows.** Support continuing implementation, reviewing changes, and investigating a failure in the CLI and daemon. Use the same source session and workspace for each workflow. Give the recipient a specific task and emphasize next steps, the diff, or recent errors according to the chosen workflow.
- [x] **Local usage history.** Record observed tokens and quota on opt-in, with agent, session, source, and time filters. API-equivalent estimates and actual charges display as unavailable until their inputs are supported.

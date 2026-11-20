# Handuff 🪓

> **"Don't let rate limits cuff your workflow. Handuff your agent."**

**Handuff** is a local Go CLI that turns Antigravity, Codex, Claude Code, or Cursor session context and Git changes into a compact handoff brief when you need to switch coding agents.

---

## 💡 The Problem & The Wedge

Heavy AI-assisted developers spend $60–$200+/mo across multiple subscriptions (Google Antigravity, OpenAI Codex/ChatGPT, Anthropic Claude Code, Cursor).

When an agent hits a rolling rate limit or context compaction wipes key decisions mid-sprint:
1. **Flow is completely broken**: Rebuilding working memory manually takes 10–20 minutes.
2. **Tokens are wasted**: You burn fresh tokens re-explaining architecture, constraints, and project history to a secondary agent.
3. **Implicit decisions vanish**: Subtle decisions ("don't touch auth", "we tried approach Y and it threw error Z") are lost, leading the next model to repeat the same dead ends.

**Handuff solves this by turning active agent traces and git state into a high-density, 1.5k-token handover brief formatted for immediate injection into your backup agent.**

---

## 🎯 Target User & Persona

- **Profile**: Multi-agent software engineers who actively alternate between primary (e.g. paid Antigravity / Claude Code) and secondary/backup (e.g. Codex, Aider, Cursor) tools.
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

# 3. Pipe directly into a secondary agent CLI:
$ handuff --print | codex -
$ handuff --print | claude --prompt-file -
$ handuff --print | aider

# 4. Save handover brief to local markdown file:
$ handuff --out .handuff.md
```

Run Handuff from the workspace directory recorded by the source agent. If multiple agents have matching sessions, Handuff uses the most recently active one. The completion summary shows Antigravity's approximate cost at a fixed blended rate of $3 USD per million tokens. For Codex and Claude Code, the summary shows token counts when available and omits the dollar amount.

Run `handuff workspace` to see the absolute path Handuff will use. The handoff summary also shows this path. With `--print`, the workspace line goes to stderr so stdout contains only the Markdown brief.

To hand off to Antigravity, run `handuff --target antigravity` and paste the clipboard brief into a new Antigravity chat.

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
- **Distiller**: Extracts user goals, constraints, modified working files, last error outputs, and next actionable steps into an LLM-optimized prompt.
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
  - System tray / menu-bar companion for macOS & Windows.
  - Predictive rate-limit alerts.

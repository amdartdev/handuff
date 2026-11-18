# Handuff 🪓

> **"Don't let rate limits cuff your workflow. Handuff your agent."**

**Handuff** is a fast, local Go CLI companion that monitors session context and subscription burn across AI coding agents (Antigravity, Codex, Claude Code, Cursor) and generates 1-click compressed handoff briefs when you hit a rate limit or context wall mid-refactor.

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

# 2. Inspect active burn rate, tokens used, and estimated cost:
$ handuff status

# 3. Pipe directly into a secondary agent CLI:
$ handuff | codex -
$ handuff | claude --prompt-file -
$ handuff | aider

# 4. Save handover brief to local markdown file:
$ handuff --out .handuff.md

# 5. Background watcher (alerts before rate limit caps your session):
$ handuff watch
```

---

## 🛠️ Architecture Overview

- **Engine**: Single static binary written in **Go** (sub-50ms execution, zero runtime dependencies).
- **Trace Harvesters**:
  - **Antigravity**: Parses local session traces at `~/.gemini/antigravity/brain/<id>/.system_generated/logs/transcript.jsonl`.
  - **Codex / Copilot**: Parses local session files (`~/.codex/sessions/`).
  - **Claude Code**: Parses `~/.claude/projects/` session history.
  - **Git Engine**: Ingests `git status -s`, `git diff`, and recent commits as ground truth.
- **Distiller**: Extracts user goals, constraints, modified working files, last error outputs, and next actionable steps into an LLM-optimized prompt.
- **Output**: Native system clipboard (`atotto/clipboard`), `stdout`, or `.handuff.md`.

---

## 🗺️ Roadmap & Phases

- [ ] **Phase 1 (Day 1 - Core Wedge)**:
  - Go CLI scaffold.
  - Antigravity transcript parser + Git diff inspector.
  - Structured Markdown brief generator.
  - Cross-platform clipboard output (`handuff`).
- [ ] **Phase 2 (Day 2 - Multi-Agent & Status)**:
  - Codex / Copilot trace parser.
  - Token and spend counter (`handuff status`).
  - STDOUT piping (`handuff | codex`).
- [ ] **Phase 3 (Expansion)**:
  - Claude Code & Cursor state SQLite parsers.
  - System tray / menu-bar companion for macOS & Windows.
  - Predictive rate-limit alerts.

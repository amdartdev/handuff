# Handuff Architecture & Technical Specification

## 1. System Pipeline

```
[Local Environment]
   ├── Antigravity Session Logs (~/.gemini/antigravity/brain/<id>/.../transcript.jsonl)
   ├── Codex / Copilot CLI Traces (~/.codex/sessions/)
   ├── Claude Code Traces (~/.claude/projects/)
   └── Git Working Tree (.git/, git status, git diff)
               │
               ▼
     [Harvester Layer]
       - Finds active session for workspace
       - Ingests tool calls, errors, user constraints
       - Ingests dirty hunks & untracked files
               │
               ▼
     [Distillation Engine]
       - Deduplicates working files
       - Filters conversational filler & noise
       - Identifies last blocker & failed hypothesis
       - Formats into targeted ~1k-1.5k token brief
               │
               ▼
       [Output Layer]
       ├── Native System Clipboard (Default)
       ├── STDOUT (Piping into target CLI)
       └── File (.handuff.md)
```

---

## 2. On-Disk Trace Schemas & Discovery

### A. Antigravity Harvester
- **Directory**: `%USERPROFILE%\.gemini\antigravity\brain\`
- **Resolution**:
  1. Iterate subdirectories under `brain/` sorted by `LastWriteTime` descending.
  2. Inspect `.system_generated\logs\transcript.jsonl`.
  3. Verify that the transcript references paths in the current working directory or matches recent timestamps (< 2 hours).
- **Extracted Fields**:
  - `Goal`: The first user prompt or the latest major milestone instruction.
  - `ToolCalls`: Calls to `edit_file`, `write_file`, `run_command`.
  - `LastErrors`: Any `run_command` with non-zero exit codes or stderr output.
  - `Decisions`: User turns containing keywords like "don't use", "instead of", "revert", "make sure".

### B. Git Engine (Ground Truth)
- Commands executed:
  - `git status --porcelain` -> Working set files (staged & unstaged).
  - `git diff` -> Uncommitted active code modifications.
  - `git log -n 3 --oneline` -> Context of recently landed commits.

---

## 3. Distillation Engine Template

The distilled output adheres to a strict information hierarchy:

```markdown
# 🔄 HANDUFF: AGENT SESSION TRANSFER
- Source: <SourceHarness> -> Target: <TargetHarness>
- Project: <ProjectName>
- Timestamp: <ISO8601>

## 🎯 Active Goal & Intent
<Extracted user goal and task definition>

## 🛡️ Ground Rules & Invariants
- <Key architectural decisions, constraints, or banned patterns>

## 📂 Active Working Set
- `<file-path>` (<MODIFIED / CREATED / ERROR>)

## ⚠️ Last Blockers & Failed Attempts
- <Last failing command, test failure, or compiler error>
- <Approaches tried that failed>

## ⏩ Next Immediate Action
- <Next actionable instruction to resume flow without asking questions>
```

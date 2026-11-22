# Agent Operating Rules & Branching Protocol

## Mandatory Git Branching Workflow
1. **Source of Truth is `dev`**:
   - The `dev` branch is the primary integration branch and source of truth for all active work.
   - All new feature branches (`feat/...`) and bugfix branches (`fix/...`) **MUST branch off `dev`**.
   - Always start a task by checking out `dev`:
     ```bash
     git checkout dev
     git checkout -b feat/<feature-name>
     ```

2. **No Direct Pushes to `main`**:
   - The `main` branch is protected and contains stable releases only.
   - Pushing or merging directly from feature branches into `main` is strictly prohibited.
   - `main` only receives updates via pull requests / merges from `dev`.

3. **Multi-Agent Handoff Compliance**:
   - When transferring session context via Handuff, ensure all working diffs and commits originate from a branch derived from `dev`.
   - When a feature is completed, verified with `go test ./...`, and signed off, merge the branch into `dev`.

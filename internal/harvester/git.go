package harvester

import (
	"bytes"
	"os/exec"
	"strings"
)

// GitState holds the active git status and diff for the workspace.
type GitState struct {
	DirtyFiles []string
	Diff       string
	Branch     string
}

// InspectGit gathers uncommitted files and diff from the workspace.
func InspectGit(workspaceDir string) (*GitState, error) {
	state := &GitState{}

	// 1. Get branch
	branchCmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	branchCmd.Dir = workspaceDir
	if out, err := branchCmd.Output(); err == nil {
		state.Branch = strings.TrimSpace(string(out))
	}

	// 2. Get dirty files (status -s)
	statusCmd := exec.Command("git", "status", "-s")
	statusCmd.Dir = workspaceDir
	if out, err := statusCmd.Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				state.DirtyFiles = append(state.DirtyFiles, trimmed)
			}
		}
	}

	// 3. Get git diff (limit to 300 lines to avoid blowing token budget)
	diffCmd := exec.Command("git", "diff")
	diffCmd.Dir = workspaceDir
	var diffOut bytes.Buffer
	diffCmd.Stdout = &diffOut
	if err := diffCmd.Run(); err == nil {
		diffStr := diffOut.String()
		lines := strings.Split(diffStr, "\n")
		if len(lines) > 300 {
			diffStr = strings.Join(lines[:300], "\n") + "\n... [diff truncated by handuff]"
		}
		state.Diff = diffStr
	}

	return state, nil
}

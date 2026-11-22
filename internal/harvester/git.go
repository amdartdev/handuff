package harvester

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// GitState holds the active git status and diff for the workspace.
type GitState struct {
	DirtyFiles []string
	Diff       string
	Branch     string
}

// InspectGit gathers uncommitted files and diff from the workspace.
func InspectGit(ctx context.Context, workspaceDir string, includeDiff bool) (*GitState, error) {
	state := &GitState{}
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false"}, args...)...)
		cmd.Dir = workspaceDir
		cmd.WaitDelay = 250 * time.Millisecond
		return cmd
	}

	// 1. Get branch
	branchCmd := command("rev-parse", "--abbrev-ref", "HEAD")
	if out, err := branchCmd.Output(); err == nil {
		state.Branch = strings.TrimSpace(string(out))
	}

	// 2. Get dirty files (status -s)
	statusCmd := command("status", "-s")
	if out, err := statusCmd.Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				state.DirtyFiles = append(state.DirtyFiles, trimmed)
			}
		}
	}
	if ctx.Err() != nil || !includeDiff {
		return state, ctx.Err()
	}

	// Keep the patches separate so changes that cancel out still appear.
	for _, patch := range []struct {
		label string
		args  []string
	}{
		{"Staged changes", []string{"diff", "--no-ext-diff", "--no-textconv", "--cached"}},
		{"Unstaged changes", []string{"diff", "--no-ext-diff", "--no-textconv"}},
	} {
		cmd := command(patch.args...)
		var output patchPreview
		cmd.Stdout = &output
		if err := cmd.Run(); err != nil {
			return state, fmt.Errorf("read %s: %w", patch.label, err)
		}
		if output.text.Len() > 0 {
			state.Diff += "# " + patch.label + "\n" + output.String() + "\n"
		}
	}

	return state, nil
}

type patchPreview struct {
	text      strings.Builder
	truncated bool
}

func (p *patchPreview) Write(data []byte) (int, error) {
	const maxBytes = 1300
	remaining := maxBytes - p.text.Len()
	p.truncated = p.truncated || len(data) > remaining
	p.text.Write(data[:min(len(data), remaining)])
	return len(data), nil
}

func (p *patchPreview) String() string {
	text := strings.ToValidUTF8(p.text.String(), "")
	if p.truncated {
		return text + "\n... [diff truncated by handuff]\n"
	}
	return text
}

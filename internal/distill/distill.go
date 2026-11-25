package distill

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"handuff/internal/harvester"
)

// BriefTask supplies the receiving agent's instruction and the most relevant context.
type BriefTask struct {
	Instruction      string
	PrioritizeDiff   bool
	PrioritizeErrors bool
}

// GenerateHandoffBrief produces the Markdown brief for the receiving agent.
func GenerateHandoffBrief(state *harvester.SessionState, targetAgent string, task BriefTask) string {
	projectName := filepath.Base(state.WorkspaceDir)
	if projectName == "." || projectName == "/" || projectName == "\\" {
		projectName = "Current Project"
	}

	var sb strings.Builder

	sb.WriteString("# 🔄 HANDUFF: AGENT SESSION TRANSFER\n")
	sb.WriteString(fmt.Sprintf("- Source: %s ➔ Target: %s\n", strings.ToUpper(state.SourceHarness), strings.ToUpper(bounded(targetAgent, 50))))
	sb.WriteString(fmt.Sprintf("- Project: %s\n", bounded(projectName, 200)))
	sb.WriteString(fmt.Sprintf("- Timestamp: %s\n", state.LastUpdated.Format(time.RFC822)))
	sb.WriteString("\n")

	if task.Instruction != "" {
		fmt.Fprintf(&sb, "## Task for the Receiving Agent\n%s\n\n", task.Instruction)
	}
	if task.PrioritizeDiff {
		writeDiff(&sb, state.GitDiff)
	}
	if task.PrioritizeErrors {
		writeErrors(&sb, state.LastErrors)
	}

	if state.Goal != "" {
		writePreviousRequest(&sb, "Original User Request", state.Goal, 700)
	}
	if state.LastUserRequest != "" && state.LastUserRequest != state.Goal {
		writePreviousRequest(&sb, "Latest User Request in the Prior Session", state.LastUserRequest, 500)
	}

	if len(state.Decisions) > 0 {
		sb.WriteString("## 🛡️ Ground Rules & Invariants\n")
		for _, dec := range state.Decisions[:min(len(state.Decisions), 3)] {
			sb.WriteString(fmt.Sprintf("- %s\n", bounded(dec, 200)))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## 📂 Active Working Set\n")
	if len(state.ActiveFiles) > 0 {
		for _, file := range state.ActiveFiles[:min(len(state.ActiveFiles), 6)] {
			sb.WriteString(fmt.Sprintf("- `%s`\n", bounded(file, 120)))
		}
		if len(state.ActiveFiles) > 6 {
			fmt.Fprintf(&sb, "- ... and %d more changed files\n", len(state.ActiveFiles)-6)
		}
	} else {
		sb.WriteString("- No uncommitted modified files in git status.\n")
	}
	sb.WriteString("\n")

	if !task.PrioritizeErrors {
		writeErrors(&sb, state.LastErrors)
	}
	if !task.PrioritizeDiff {
		writeDiff(&sb, state.GitDiff)
	}

	if task.Instruction == "" {
		sb.WriteString("## Next Step\n")
		sb.WriteString("The prior session may already have completed its work. Use this brief as context for the user's current request. If they haven't given one, ask what they'd like to do next.\n")
	}

	return sb.String()
}

func writeErrors(sb *strings.Builder, recent []string) {
	if len(recent) == 0 {
		return
	}
	sb.WriteString("## ⚠️ Last Blockers / Errors\n")
	for _, errStr := range recent[max(0, len(recent)-3):] {
		fmt.Fprintf(sb, "- %s\n", bounded(errStr, 200))
	}
	sb.WriteString("\n")
}

func writeDiff(sb *strings.Builder, diff string) {
	if diff != "" {
		fmt.Fprintf(sb, "## 📝 Uncommitted Working Diff (Truncated)\n```diff\n%s\n```\n\n", diff)
	}
}

func writePreviousRequest(sb *strings.Builder, heading, request string, maxBytes int) {
	fmt.Fprintf(sb, "## %s\n", heading)
	for _, line := range strings.Split(bounded(request, maxBytes), "\n") {
		fmt.Fprintf(sb, "> %s\n", line)
	}
	sb.WriteString("\n")
}

func bounded(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	return strings.ToValidUTF8(value[:maxBytes], "") + "..."
}

package distill

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"handuff/internal/harvester"
)

// GenerateHandoffBrief produces the markdown payload ready for injection into a secondary agent.
func GenerateHandoffBrief(state *harvester.SessionState, targetAgent string) string {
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

	sb.WriteString("## 🎯 Active Goal\n")
	if state.Goal != "" {
		sb.WriteString(bounded(state.Goal, 700) + "\n\n")
	} else {
		sb.WriteString("Resume and complete the active task in this workspace.\n\n")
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

	if len(state.LastErrors) > 0 {
		sb.WriteString("## ⚠️ Last Blockers / Errors\n")
		for _, errStr := range state.LastErrors[max(0, len(state.LastErrors)-3):] {
			sb.WriteString(fmt.Sprintf("- %s\n", bounded(errStr, 200)))
		}
		sb.WriteString("\n")
	}

	if state.GitDiff != "" {
		sb.WriteString("## 📝 Uncommitted Working Diff (Truncated)\n")
		sb.WriteString("```diff\n")
		sb.WriteString(state.GitDiff)
		sb.WriteString("\n```\n\n")
	}

	sb.WriteString("## ⏩ Next Immediate Action\n")
	if state.NextAction != "" {
		sb.WriteString(bounded(state.NextAction, 500) + "\n")
	} else {
		sb.WriteString("Review the working set files and diff above, then continue implementation.\n")
	}

	return sb.String()
}

func bounded(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	return strings.ToValidUTF8(value[:maxBytes], "") + "..."
}

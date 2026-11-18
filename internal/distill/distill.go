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
	sb.WriteString(fmt.Sprintf("- Source: %s ➔ Target: %s\n", strings.ToUpper(state.SourceHarness), strings.ToUpper(targetAgent)))
	sb.WriteString(fmt.Sprintf("- Project: %s\n", projectName))
	sb.WriteString(fmt.Sprintf("- Timestamp: %s\n", state.LastUpdated.Format(time.RFC822)))
	sb.WriteString("\n")

	sb.WriteString("## 🎯 Active Goal\n")
	if state.Goal != "" {
		sb.WriteString(state.Goal + "\n\n")
	} else {
		sb.WriteString("Resume and complete the active task in this workspace.\n\n")
	}

	if len(state.Decisions) > 0 {
		sb.WriteString("## 🛡️ Ground Rules & Invariants\n")
		for _, dec := range state.Decisions {
			sb.WriteString(fmt.Sprintf("- %s\n", dec))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## 📂 Active Working Set\n")
	if len(state.ActiveFiles) > 0 {
		for _, file := range state.ActiveFiles {
			sb.WriteString(fmt.Sprintf("- `%s`\n", file))
		}
	} else {
		sb.WriteString("- No uncommitted modified files in git status.\n")
	}
	sb.WriteString("\n")

	if len(state.LastErrors) > 0 {
		sb.WriteString("## ⚠️ Last Blockers / Errors\n")
		for _, errStr := range state.LastErrors {
			sb.WriteString(fmt.Sprintf("- %s\n", errStr))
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
		sb.WriteString(state.NextAction + "\n")
	} else {
		sb.WriteString("Review the working set files and diff above, then continue implementation.\n")
	}

	return sb.String()
}

package main

import (
	"strings"

	"handuff/pkg/handuff"
)

func resolveTrayTarget(target string, status *handuff.SessionStatus) string {
	if target != "" {
		return target
	}
	if status != nil && status.ActiveSession != nil {
		switch strings.ToLower(status.ActiveSession.Harness) {
		case "codex":
			return "antigravity"
		case "claude":
			return "cursor"
		case "cursor":
			return "claude"
		}
	}
	return "codex"
}

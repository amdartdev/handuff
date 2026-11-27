package main

import (
	"context"
	"strings"

	"handuff/pkg/handuff"
)

func resolveTrayTarget(target string, status *handuff.SessionStatus) string {
	if target != "" {
		return target
	}
	if settings, err := handuff.ReadSettings(context.Background()); err == nil && settings.TargetAgent != nil {
		return *settings.TargetAgent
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

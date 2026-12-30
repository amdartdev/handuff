package main

import (
	"context"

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
		return handuff.DefaultAlternateProvider(status.ActiveSession.Harness)
	}
	return "codex"
}

func trayProviderLabel(id string) string {
	if info, ok := handuff.LookupProvider(id); ok && info.DisplayName != "" {
		return info.DisplayName
	}
	return id
}

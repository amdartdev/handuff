package harvester

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TranscriptLine represents a single step in Antigravity's transcript.jsonl.
type TranscriptLine struct {
	StepIndex        int        `json:"step_index"`
	Source           string     `json:"source"`
	Type             string     `json:"type"`
	Status           string     `json:"status"`
	CreatedAt        string     `json:"created_at"`
	Model            string     `json:"model,omitempty"`
	InputTokens      int        `json:"input_tokens,omitempty"`
	OutputTokens     int        `json:"output_tokens,omitempty"`
	CacheReadTokens  int        `json:"cache_read_tokens,omitempty"`
	Content          string     `json:"content,omitempty"`
	Thinking         string     `json:"thinking,omitempty"`
	ToolCalls        []ToolCall `json:"tool_calls,omitempty"`
}

type AntigravityHarvester struct{}

func NewAntigravityHarvester() *AntigravityHarvester {
	return &AntigravityHarvester{}
}

func (a *AntigravityHarvester) Name() string {
	return "antigravity"
}

// getBrainPath returns the path to ~/.gemini/antigravity/brain
func (a *AntigravityHarvester) getBrainPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	brainPath := filepath.Join(home, ".gemini", "antigravity", "brain")
	if _, err := os.Stat(brainPath); os.IsNotExist(err) {
		return "", fmt.Errorf("antigravity brain directory not found at %s", brainPath)
	}
	return brainPath, nil
}

// Detect checks if recent readable Antigravity transcripts exist.
func (a *AntigravityHarvester) Detect(workspaceDir string) (bool, string, error) {
	brainPath, err := a.getBrainPath()
	if err != nil {
		return false, "", err
	}

	entries, err := os.ReadDir(brainPath)
	if err != nil {
		return false, "", err
	}

	// Sort directories by modification time (most recent first)
	type dirWithTime struct {
		name    string
		modTime time.Time
	}
	var dirs []dirWithTime
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "tempmediaStorage" {
			info, err := entry.Info()
			if err == nil {
				dirs = append(dirs, dirWithTime{name: entry.Name(), modTime: info.ModTime()})
			}
		}
	}

	sort.Slice(dirs, func(i, j int) bool {
		return dirs[i].modTime.After(dirs[j].modTime)
	})

	for _, d := range dirs {
		candidate := filepath.Join(brainPath, d.name, ".system_generated", "logs", "transcript.jsonl")
		f, err := os.Open(candidate)
		if err == nil {
			f.Close()
			return true, d.name, nil
		}
	}

	return false, "", nil
}

// Harvest reads the most recent Antigravity transcript and distills the session state.
func (a *AntigravityHarvester) Harvest(workspaceDir string) (*SessionState, error) {
	brainPath, err := a.getBrainPath()
	if err != nil {
		return nil, err
	}

	found, latestSessionID, err := a.Detect(workspaceDir)
	if err != nil || !found {
		return nil, fmt.Errorf("no active Antigravity session found")
	}

	transcriptPath := filepath.Join(brainPath, latestSessionID, ".system_generated", "logs", "transcript.jsonl")
	file, err := os.Open(transcriptPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open transcript at %s: %w", transcriptPath, err)
	}
	defer file.Close()

	state := &SessionState{
		SourceHarness: "antigravity",
		WorkspaceDir:  workspaceDir,
		LastUpdated:   time.Now(),
	}

	scanner := bufio.NewScanner(file)
	// Buffer up to 1MB per line for long prompt turns
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 1024*1024)

	var lastUserPrompt string
	totalTokens := 0

	for scanner.Scan() {
		lineBytes := scanner.Bytes()
		var tLine TranscriptLine
		if err := json.Unmarshal(lineBytes, &tLine); err != nil {
			continue
		}

		totalTokens += tLine.InputTokens + tLine.OutputTokens

		if tLine.Type == "USER_INPUT" && tLine.Content != "" {
			cleanPrompt := cleanUserRequest(tLine.Content)
			if cleanPrompt != "" {
				lastUserPrompt = cleanPrompt
				if state.Goal == "" {
					state.Goal = cleanPrompt
				}
			}
		}

		if tLine.Status == "ERROR" {
			state.LastErrors = append(state.LastErrors, tLine.Content)
		}
	}

	if lastUserPrompt != "" {
		state.NextAction = "Continue working on: " + truncate(lastUserPrompt, 120)
	}

	state.TokensBurned = totalTokens
	// Estimated cost for Gemini / Claude tier (~$0.003 / 1k tokens blended approx)
	state.EstimatedCost = (float64(totalTokens) / 1000.0) * 0.003

	// Enrich with Git State
	if gitState, err := InspectGit(workspaceDir); err == nil {
		state.ActiveFiles = gitState.DirtyFiles
		state.GitDiff = gitState.Diff
	}

	return state, nil
}

func cleanUserRequest(raw string) string {
	start := strings.Index(raw, "<USER_REQUEST>")
	end := strings.Index(raw, "</USER_REQUEST>")
	if start != -1 && end != -1 && end > start {
		return strings.TrimSpace(raw[start+len("<USER_REQUEST>") : end])
	}
	return strings.TrimSpace(raw)
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

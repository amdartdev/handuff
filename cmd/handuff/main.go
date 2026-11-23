package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	httpadapter "handuff/internal/adapter/http"
	"handuff/internal/clipboard"
	"handuff/pkg/handuff"
)

func main() {
	targetFlag := flag.String("target", "", "Agent receiving the handoff (e.g. codex, antigravity, claude, cursor; defaults to auto)")
	printFlag := flag.Bool("print", false, "Print handoff brief to stdout instead of copying to clipboard")
	jsonFlag := flag.Bool("json", false, "Output results in JSON format (ideal for UI wrappers)")
	outFlag := flag.String("out", "", "Write handoff brief to file instead of clipboard")
	portFlag := flag.Int("port", 4321, "Port for daemon mode ('handuff serve')")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: handuff [flags] [workspace|status|serve|tray]")
		flag.PrintDefaults()
	}
	flag.Parse()

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting working directory: %v\n", err)
		os.Exit(1)
	}

	// Support flags placed after subcommands (e.g. `handuff status --json`)
	for _, a := range os.Args[1:] {
		if a == "--json" || a == "-json" {
			*jsonFlag = true
		}
		if a == "--print" || a == "-p" {
			*printFlag = true
		}
	}

	svc := handuff.NewService()
	args := flag.Args()

	if len(args) > 0 {
		switch args[0] {
		case "workspace":
			if *jsonFlag {
				json.NewEncoder(os.Stdout).Encode(map[string]string{"workspace": cwd})
			} else {
				fmt.Println(cwd)
			}
			return

		case "serve":
			server := httpadapter.NewServer(svc, *portFlag)
			if err := server.Start(); err != nil {
				fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
				os.Exit(1)
			}
			return

		case "status":
			runStatus(svc, cwd, *jsonFlag)
			return
		case "tray":
			target := *targetFlag
			if len(args) > 1 {
				cwd = args[1]
			}
			if err := runTray(svc, cwd, target); err != nil {
				fmt.Fprintf(os.Stderr, "Tray error: %v\n", err)
				os.Exit(1)
			}
			return
		}
	}

	target := *targetFlag
	if target == "" {
		target = "codex"
	}
	runHandoff(svc, cwd, target, *printFlag, *jsonFlag, *outFlag)
}

func runHandoff(svc handuff.Service, cwd, targetAgent string, printToStdout, jsonOutput bool, outFile string) {
	ctx := context.Background()
	req := &handuff.HandoffRequest{
		WorkspaceDir: cwd,
		TargetAgent:  targetAgent,
	}

	res, err := svc.GenerateHandoff(ctx, req)
	if err != nil {
		if jsonOutput {
			json.NewEncoder(os.Stderr).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "❌ Failed to generate handoff: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOutput {
		json.NewEncoder(os.Stdout).Encode(res)
		return
	}

	if outFile != "" {
		if err := os.WriteFile(outFile, []byte(res.BriefMarkdown), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "❌ Failed to write to %s: %v\n", outFile, err)
			os.Exit(1)
		}
		fmt.Printf("✔ Handoff brief saved to %s\n", outFile)
		fmt.Printf("• Workspace: %s\n", res.Session.Workspace)
		return
	}

	if printToStdout {
		fmt.Println(res.BriefMarkdown)
		fmt.Fprintf(os.Stderr, "Workspace: %s\n", res.Session.Workspace)
		return
	}

	// Default: Copy to system clipboard
	if err := clipboard.WriteAll(res.BriefMarkdown); err != nil {
		fmt.Fprintf(os.Stderr, "Workspace: %s\n", res.Session.Workspace)
		fmt.Fprintf(os.Stderr, "⚠️  Failed to copy to clipboard (%v). Printing to stdout:\n\n%s\n", err, res.BriefMarkdown)
		return
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("🎉 Handuff complete! Ready for %s.\n", targetAgent)
	fmt.Printf("• Workspace: %s\n", res.Session.Workspace)
	fmt.Printf("• Source: %s\n", res.SourceHarness)
	fmt.Printf("• Estimated brief tokens: %d\n", res.TokenEstimate)
	if res.Session.CostEstUSD > 0 {
		fmt.Printf("• Total session tokens: %d (~$%.3f)\n", res.Session.TokenBurn, res.Session.CostEstUSD)
	} else {
		fmt.Printf("• Total session tokens: %d\n", res.Session.TokenBurn)
	}
	fmt.Println("📋 Handoff brief copied. Paste it into your next agent's chat.")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
}

func runStatus(svc handuff.Service, cwd string, jsonOutput bool) {
	ctx := context.Background()
	status, err := svc.GetStatus(ctx, cwd)
	if err != nil {
		if jsonOutput {
			json.NewEncoder(os.Stderr).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "❌ Error: %v\n", err)
		}
		os.Exit(1)
	}

	if jsonOutput {
		json.NewEncoder(os.Stdout).Encode(status)
		return
	}

	projectName := filepath.Base(cwd)
	fmt.Println("📊 HANDUFF AGENT SESSION STATUS")
	fmt.Printf("• Project: %s\n", projectName)
	if status.ActiveSession != nil {
		fmt.Printf("• Active Harness: %s\n", status.ActiveSession.Harness)
		if status.ActiveSession.Harness == "cursor" && status.ActiveSession.TokenBurn == 0 {
			fmt.Println("• Tokens Burned: unavailable")
		} else {
			fmt.Printf("• Tokens Burned: %d\n", status.ActiveSession.TokenBurn)
		}
		if status.ActiveSession.CostEstUSD > 0 {
			fmt.Printf("• Estimated Cost: $%.4f\n", status.ActiveSession.CostEstUSD)
		}
	}
	for _, line := range usageLimitLines(status.UsageLimits, time.Now()) {
		fmt.Println("• " + line)
	}
	fmt.Printf("• Dirty Files: %d\n", status.DirtyCount)
	for _, f := range status.ActiveFiles {
		fmt.Printf("   - %s\n", f)
	}
}

func usageLimitLines(limits []handuff.UsageLimit, now time.Time) []string {
	if len(limits) == 0 {
		return []string{"Usage limits: unavailable"}
	}
	var lines []string
	for _, limit := range limits {
		window := limit.Window
		if limit.WindowMinutes > 0 {
			window = fmt.Sprintf("%d min %s", limit.WindowMinutes, window)
		}
		const format = "Jan 2 15:04 MST"
		line := fmt.Sprintf("%s %s: %.1f%% used (as of %s)", limit.Bucket, window,
			limit.UsedPercent, limit.ObservedAt.Local().Format(format))
		if !limit.ResetsAt.IsZero() {
			if now.Before(limit.ResetsAt) {
				line += " · resets " + limit.ResetsAt.Local().Format(format)
			} else {
				line += " · reset passed, awaiting fresh sample"
			}
		}
		if limit.IsCritical() {
			line += " · 🚨 CRITICAL (approaching limit)"
		} else if limit.IsApproaching() {
			line += " · ⚠️ WARNING (approaching limit)"
		}
		lines = append(lines, line)
	}
	return lines
}

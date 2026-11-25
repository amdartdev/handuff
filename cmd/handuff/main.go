package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	httpadapter "handuff/internal/adapter/http"
	"handuff/internal/clipboard"
	"handuff/pkg/handuff"
)

func main() {
	cli := flag.NewFlagSet("handuff", flag.ExitOnError)
	targetFlag := cli.String("target", "", "Receiving agent (default: codex for handoff, automatic for tray)")
	workflowFlag := cli.String("workflow", "general", "Handoff workflow: general, continue, review, or investigate")
	printFlag := cli.Bool("print", false, "Print handoff brief to stdout instead of copying to clipboard")
	cli.BoolVar(printFlag, "p", false, "Alias for --print")
	jsonFlag := cli.Bool("json", false, "Output results in JSON format (ideal for UI wrappers)")
	outFlag := cli.String("out", "", "Write handoff brief to file instead of clipboard")
	portFlag := cli.Int("port", 4321, "Port for daemon mode ('handuff serve')")
	recordUsage := cli.Bool("record-usage", false, "Record local usage history while the daemon runs")
	agent := cli.String("agent", "", "Filter usage history by agent ID")
	from := cli.String("from", "", "Usage history start (RFC3339, inclusive)")
	to := cli.String("to", "", "Usage history end (RFC3339, exclusive)")
	limit := cli.Int("limit", 0, "Maximum usage observations per page (default 200)")
	beforeID := cli.Int64("before-id", 0, "Usage history cursor from next_before_id")
	cli.Usage = func() {
		fmt.Fprintln(cli.Output(), "Usage: handuff [flags] [workspace|status|serve|tray|usage]")
		cli.PrintDefaults()
	}
	_ = cli.Parse(os.Args[1:])

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting working directory: %v\n", err)
		os.Exit(1)
	}

	args := cli.Args()
	command := ""
	if len(args) > 0 {
		command = args[0]
		_ = cli.Parse(args[1:])
		args = cli.Args()
	}
	usageError := func(message string) {
		if *jsonFlag {
			_ = json.NewEncoder(os.Stderr).Encode(map[string]string{"error": message})
		} else {
			fmt.Fprintln(os.Stderr, message)
			cli.Usage()
		}
		os.Exit(2)
	}
	allowed := map[string][]string{
		"": {"target", "workflow", "print", "p", "json", "out"}, "workspace": {"json"}, "status": {"json"},
		"serve": {"port", "record-usage"}, "tray": {"target"},
		"usage": {"agent", "from", "to", "limit", "before-id", "json"},
	}
	flags, known := allowed[command]
	if !known {
		usageError(fmt.Sprintf("unknown command %q", command))
	}
	cli.Visit(func(f *flag.Flag) {
		if !slices.Contains(flags, f.Name) {
			name := command
			if name == "" {
				name = "handoff"
			}
			usageError(fmt.Sprintf("--%s is unsupported for %s", f.Name, name))
		}
	})
	if len(args) > 1 || len(args) == 1 && command != "tray" {
		usageError("unexpected positional argument")
	}
	if *portFlag < 0 || *portFlag > 65535 {
		usageError("port must be between 0 and 65535")
	}
	if (*printFlag && *jsonFlag) || (*outFlag != "" && (*printFlag || *jsonFlag)) {
		usageError("--print, --json, and --out are mutually exclusive")
	}

	svc := handuff.NewService()
	if command != "" {
		switch command {
		case "workspace":
			if *jsonFlag {
				json.NewEncoder(os.Stdout).Encode(map[string]string{"workspace": cwd})
			} else {
				fmt.Println(cwd)
			}
			return

		case "serve":
			server := httpadapter.NewServer(svc, *portFlag)
			if *recordUsage {
				server.EnableUsageRecording()
			}
			if err := server.Start(); err != nil {
				fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
				os.Exit(1)
			}
			return

		case "usage":
			query, err := handuff.ParseUsageQuery(*agent, *from, *to, *limit, *beforeID, time.Now())
			if err != nil {
				usageError(err.Error())
			}
			store, err := handuff.LocalUsageStore()
			if err == nil {
				var history *handuff.UsageHistory
				history, err = store.History(context.Background(), cwd, query)
				if err == nil {
					err = json.NewEncoder(os.Stdout).Encode(history)
				}
			}
			if err != nil {
				_ = json.NewEncoder(os.Stderr).Encode(map[string]string{"error": err.Error()})
				os.Exit(1)
			}
			return

		case "status":
			runStatus(svc, cwd, *jsonFlag)
			return
		case "tray":
			target := *targetFlag
			if len(args) == 1 {
				cwd, err = filepath.Abs(args[0])
				if err != nil {
					usageError(err.Error())
				}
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
	workflow := handuff.HandoffWorkflow(*workflowFlag)
	if err := workflow.Validate(); err != nil {
		usageError(err.Error())
	}
	runHandoff(svc, cwd, target, workflow, *printFlag, *jsonFlag, *outFlag)
}

func runHandoff(svc handuff.Service, cwd, targetAgent string, workflow handuff.HandoffWorkflow, printToStdout, jsonOutput bool, outFile string) {
	ctx := context.Background()
	req := &handuff.HandoffRequest{
		WorkspaceDir: cwd,
		TargetAgent:  targetAgent,
		Workflow:     workflow,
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
		fmt.Print(res.BriefMarkdown)
		fmt.Fprintf(os.Stderr, "Workspace: %s\n", res.Session.Workspace)
		return
	}

	// Default: Copy to system clipboard
	if err := clipboard.WriteAll(res.BriefMarkdown); err != nil {
		fmt.Fprintf(os.Stderr, "Workspace: %s\n", res.Session.Workspace)
		fmt.Fprintf(os.Stderr, "⚠️  Failed to copy to clipboard (%v). Printing to stdout.\n", err)
		fmt.Print(res.BriefMarkdown)
		return
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("🎉 Handuff complete! Ready for %s.\n", targetAgent)
	fmt.Printf("• Workspace: %s\n", res.Session.Workspace)
	fmt.Printf("• Source: %s\n", res.SourceHarness)
	fmt.Printf("• Estimated brief tokens: %d\n", res.TokenEstimate)
	if res.Session.CostEstUSD > 0 {
		fmt.Printf("• Total session tokens: %d (~$%.3f at a fixed blended rate)\n", res.Session.TokenBurn, res.Session.CostEstUSD)
	} else if res.Session.TokenBurnKnown {
		fmt.Printf("• Total session tokens: %d\n", res.Session.TokenBurn)
	} else {
		fmt.Println("• Total session tokens: unavailable")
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
		if !status.ActiveSession.TokenBurnKnown {
			fmt.Println("• Tokens Burned: unavailable")
		} else {
			fmt.Printf("• Tokens Burned: %d\n", status.ActiveSession.TokenBurn)
		}
		if status.ActiveSession.CostEstUSD > 0 {
			fmt.Printf("• Blended cost illustration: ~$%.4f\n", status.ActiveSession.CostEstUSD)
		}
	} else {
		fmt.Println("• No matching agent session")
	}
	if len(status.Agents) > 0 {
		fmt.Println("Agents in this workspace")
		now := time.Now()
		for _, agent := range status.Agents {
			label := string(agent.Result)
			switch agent.Result {
			case handuff.AgentMatched:
				label = "last active " + agent.LastActive.Local().Format("Jan 2 15:04 MST")
				if agent.Active {
					label = "active · " + label
				}
			case handuff.AgentNoSession:
				label = "no matching session"
			case handuff.AgentScanUnavailable:
				label = "scan unavailable"
			}
			fmt.Printf("• %s · %s\n", agent.Harness, label)
			if len(agent.UsageLimits) == 0 {
				fmt.Println("   Quota unavailable")
			} else {
				for _, line := range usageLimitLines(agent.UsageLimits, now) {
					fmt.Println("   " + line)
				}
			}
		}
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
		current := limit.ResetsAt.IsZero() || now.Before(limit.ResetsAt)
		if current && limit.UsedPercent >= 90 {
			line += " · 🚨 CRITICAL (approaching limit)"
		} else if current && limit.UsedPercent >= 80 {
			line += " · ⚠️ WARNING (approaching limit)"
		}
		lines = append(lines, line)
	}
	return lines
}

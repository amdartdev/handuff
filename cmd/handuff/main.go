package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	httpadapter "handuff/internal/adapter/http"
	"handuff/internal/clipboard"
	"handuff/pkg/handuff"
)

func main() {
	targetFlag := flag.String("target", "codex", "Target backup agent (e.g. codex, claude, cursor)")
	printFlag := flag.Bool("print", false, "Print handoff brief to stdout instead of copying to clipboard")
	jsonFlag := flag.Bool("json", false, "Output results in JSON format (ideal for UI wrappers)")
	outFlag := flag.String("out", "", "Write handoff brief to file instead of clipboard")
	portFlag := flag.Int("port", 4321, "Port for daemon mode ('handuff serve')")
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
		}
	}

	runHandoff(svc, cwd, *targetFlag, *printFlag, *jsonFlag, *outFlag)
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
		return
	}

	if printToStdout {
		fmt.Println(res.BriefMarkdown)
		return
	}

	// Default: Copy to system clipboard
	if err := clipboard.WriteAll(res.BriefMarkdown); err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Failed to copy to clipboard (%v). Printing to stdout:\n\n%s\n", err, res.BriefMarkdown)
		return
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("🎉 Handuff complete! Ready for %s.\n", targetAgent)
	fmt.Printf("• Source: %s\n", res.SourceHarness)
	fmt.Printf("• Estimated brief tokens: %d\n", res.TokenEstimate)
	fmt.Printf("• Total session tokens: %d (~$%.3f)\n", res.Session.TokenBurn, res.Session.CostEstUSD)
	fmt.Println("📋 Brief copied to clipboard! Paste directly into your backup agent.")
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
		fmt.Printf("• Tokens Burned: %d\n", status.ActiveSession.TokenBurn)
		fmt.Printf("• Estimated Cost: $%.4f\n", status.ActiveSession.CostEstUSD)
	}
	fmt.Printf("• Dirty Files: %d\n", status.DirtyCount)
	for _, f := range status.ActiveFiles {
		fmt.Printf("   - %s\n", f)
	}
}

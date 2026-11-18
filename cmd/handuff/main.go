package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"handuff/internal/clipboard"
	"handuff/internal/distill"
	"handuff/internal/harvester"
)

func main() {
	targetFlag := flag.String("target", "codex", "Target backup agent (e.g. codex, claude, cursor)")
	printFlag := flag.Bool("print", false, "Print handoff brief to stdout instead of copying to clipboard")
	outFlag := flag.String("out", "", "Write handoff brief to file instead of clipboard")
	flag.Parse()

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting working directory: %v\n", err)
		os.Exit(1)
	}

	args := flag.Args()
	if len(args) > 0 && args[0] == "status" {
		runStatus(cwd)
		return
	}

	runHandoff(cwd, *targetFlag, *printFlag, *outFlag)
}

func runHandoff(cwd, targetAgent string, printToStdout bool, outFile string) {
	fmt.Println("🔍 Scanning for active agent sessions...")

	agHarvester := harvester.NewAntigravityHarvester()
	detected, sessionID, err := agHarvester.Detect(cwd)
	if err != nil || !detected {
		fmt.Fprintf(os.Stderr, "❌ No active Antigravity session found in %s\n", cwd)
		os.Exit(1)
	}

	fmt.Printf("✔ Discovered active Antigravity session (%s)\n", sessionID)

	state, err := agHarvester.Harvest(cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Failed to extract session state: %v\n", err)
		os.Exit(1)
	}

	brief := distill.GenerateHandoffBrief(state, targetAgent)

	if outFile != "" {
		if err := os.WriteFile(outFile, []byte(brief), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "❌ Failed to write to %s: %v\n", outFile, err)
			os.Exit(1)
		}
		fmt.Printf("✔ Handoff brief saved to %s\n", outFile)
		return
	}

	if printToStdout {
		fmt.Println(brief)
		return
	}

	// Copy to clipboard
	if err := clipboard.WriteAll(brief); err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  Failed to copy to clipboard (%v). Printing to stdout:\n\n%s\n", err, brief)
		return
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("🎉 Handuff complete! Ready for %s.\n", targetAgent)
	fmt.Printf("• Source: Antigravity\n")
	fmt.Printf("• Active files: %d\n", len(state.ActiveFiles))
	fmt.Printf("• Burned tokens: %d (~$%.3f)\n", state.TokensBurned, state.EstimatedCost)
	fmt.Println("📋 Brief copied to clipboard! Paste directly into your backup agent.")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
}

func runStatus(cwd string) {
	agHarvester := harvester.NewAntigravityHarvester()
	detected, sessionID, err := agHarvester.Detect(cwd)
	if err != nil || !detected {
		fmt.Println("Harness: None active")
		return
	}

	state, err := agHarvester.Harvest(cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error harvesting session: %v\n", err)
		return
	}

	projectName := filepath.Base(cwd)
	fmt.Println("📊 HANDUFF AGENT SESSION STATUS")
	fmt.Printf("• Project: %s\n", projectName)
	fmt.Printf("• Active Harness: Antigravity (%s)\n", sessionID)
	fmt.Printf("• Tokens Burned: %d\n", state.TokensBurned)
	fmt.Printf("• Estimated Cost: $%.4f\n", state.EstimatedCost)
	fmt.Printf("• Dirty Files: %d\n", len(state.ActiveFiles))
	for _, f := range state.ActiveFiles {
		fmt.Printf("   - %s\n", f)
	}
}

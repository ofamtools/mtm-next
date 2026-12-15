package main

import (
	"context"
	"io"
	"os"

	"ofam.dev/mtm-next/ext/clipboard"
)

type cliCommand struct {
	name        string
	description string
	run         func([]string) error
}

// topLevelCommands supplies both dispatch and the root command's help.
func topLevelCommands(ctx context.Context, stdout io.Writer) []cliCommand {
	return []cliCommand{
		{"db", "Inspect, sync, cut over, or switch databases", func(args []string) error { return runDatabase(ctx, args, stdout) }},
		{"launch", "Pick a worktree or trial build and run it in a sandbox", func(args []string) error { return runLaunch(ctx, args, stdout, os.Stderr) }},
		{"daemon", "Manage the Matomeru daemon", func(args []string) error { return runDaemon(ctx, args, stdout) }},
		{"mcp", "Serve the Model Context Protocol gateway", func(args []string) error { return runMCP(ctx, args, os.Stdin, stdout) }},
		{"prime", "Print the agent startup instructions", func(args []string) error { return runPrime(args, stdout) }},
		{"clip", "Copy or read clipboard entries", func(args []string) error { return runClip(args, os.Stdin, stdout, clipboard.New()) }},
		{"skill", "Find and read bundled skills", func(args []string) error { return runSkill(args, stdout) }},
		{"setup", "Manage Matomeru setup files", func(args []string) error { return runSetup(args, stdout) }},
	}
}

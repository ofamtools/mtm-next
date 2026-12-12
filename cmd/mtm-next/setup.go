package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"ofam.dev/mtm-next/setup"
)

func runSetup(args []string, stdout io.Writer) error {
	sub := "sync"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = strings.ToLower(args[0]), args[1:]
	}
	if sub != "sync" && sub != "check" && sub != "purge" {
		return fmt.Errorf("unknown setup subcommand %q (want sync, check, or purge)", sub)
	}
	fs := flag.NewFlagSet("mtm-next setup "+sub, flag.ContinueOnError)
	fs.SetOutput(stdout)
	dryRun := fs.Bool("dry-run", false, "preview changes without writing")
	transport := fs.String("transport", setup.MCPTransportHTTP, "MCP transport: http or stdio")
	mcpURL := fs.String("mcp-url", "", "HTTP MCP endpoint URL (default "+setup.DefaultMCPURL+")")
	mcpCmd := fs.String("mcp-cmd", "", "stdio MCP binary command (default "+setup.DefaultMCPCmd+")")
	only := fs.String("only", "", "comma-separated components: rules,skills,mcp,hooks")
	fullRules := fs.Bool("full-rules", false, "install full ofam-rules.md instead of the concise prime pointer")
	home := fs.String("home", "", "override home directory")
	asJSON := fs.Bool("json", false, "emit JSON output")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	opts := setup.Options{
		Home:      *home,
		Transport: *transport,
		MCPURL:    *mcpURL,
		MCPCmd:    *mcpCmd,
		FullRules: *fullRules,
		DryRun:    *dryRun,
	}
	if strings.TrimSpace(*only) != "" {
		opts.Only = []string{*only}
	}
	var (
		rep setup.Report
		err error
	)
	switch sub {
	case "sync":
		rep, err = setup.Sync(opts)
	case "check":
		rep, err = setup.Check(opts)
	case "purge":
		rep, err = setup.Purge(opts)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	for _, a := range rep.Actions {
		detail := ""
		if a.Detail != "" {
			detail = " (" + a.Detail + ")"
		}
		if _, err := fmt.Fprintf(stdout, "%-7s %-14s %-12s %s%s\n", a.Component, a.Target, a.Status, a.Path, detail); err != nil {
			return err
		}
	}
	if sub == "check" {
		state := "ok"
		if !rep.OK {
			state = "drift detected"
		}
		_, err = fmt.Fprintf(stdout, "setup check: %s (%d targets)\n", state, len(rep.Actions))
		return err
	}
	return nil
}

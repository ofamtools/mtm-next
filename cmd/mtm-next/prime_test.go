package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/mtm-next/setup"
)

func TestPrimeSkillAndSetupCLI(t *testing.T) {
	t.Setenv("MTM_PANE_ID", "pane-42")
	t.Setenv("MTM_TASK_ID", "task-7")
	t.Setenv("MTM_MCP_URL", "http://127.0.0.1:4388/mcp")

	t.Run("prime text", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"prime"}, &buf); err != nil {
			t.Fatalf("prime: %v", err)
		}
		out := buf.String()
		for _, want := range []string{"pane-42", "task-7", "MCP Tools", "data.query", "mtm-data"} {
			if !strings.Contains(out, want) {
				t.Errorf("prime output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("prime json and modes", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"prime", "--json"}, &buf); err != nil {
			t.Fatalf("prime --json: %v", err)
		}
		var rep setup.PrimeReport
		if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal prime json: %v\n%s", err, buf.String())
		}
		if rep.ToolCount == 0 || len(rep.Skills) == 0 || rep.Env["MTM_PANE_ID"] != "pane-42" {
			t.Fatalf("unexpected prime report: %+v", rep)
		}

		buf.Reset()
		if err := run(context.Background(), []string{"prime", "--mode", "cli", "--json"}, &buf); err != nil {
			t.Fatalf("prime --mode cli: %v", err)
		}
		var cliRep setup.PrimeReport
		if err := json.Unmarshal(buf.Bytes(), &cliRep); err != nil {
			t.Fatal(err)
		}
		if cliRep.Mode != "cli" || cliRep.ToolCount != 0 || len(cliRep.CLICommands) == 0 {
			t.Fatalf("unexpected cli mode report: %+v", cliRep)
		}
	})

	t.Run("skill subcommand and top-level flag", func(t *testing.T) {
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"skill", "--list"}, &buf); err != nil {
			t.Fatalf("skill --list: %v", err)
		}
		if !strings.Contains(buf.String(), "mtm-data") || !strings.Contains(buf.String(), "mtm-lanes") {
			t.Fatalf("skill --list missing expected skills:\n%s", buf.String())
		}

		buf.Reset()
		if err := run(context.Background(), []string{"skill", "mtm-data"}, &buf); err != nil {
			t.Fatalf("skill mtm-data: %v", err)
		}
		if !strings.Contains(buf.String(), "# mtm-data") {
			t.Fatalf("unexpected skill mtm-data output:\n%s", buf.String())
		}

		buf.Reset()
		if err := run(context.Background(), []string{"--skill", "mtm-lanes"}, &buf); err != nil {
			t.Fatalf("--skill mtm-lanes: %v", err)
		}
		if !strings.Contains(buf.String(), "mtm-lanes") {
			t.Fatalf("unexpected --skill mtm-lanes output:\n%s", buf.String())
		}

		buf.Reset()
		if err := run(context.Background(), []string{"--skill=mtm-ui"}, &buf); err != nil {
			t.Fatalf("--skill=mtm-ui: %v", err)
		}
		if !strings.Contains(buf.String(), "mtm-ui") {
			t.Fatalf("unexpected --skill=mtm-ui output:\n%s", buf.String())
		}

		buf.Reset()
		if err := run(context.Background(), []string{"--skill"}, &buf); err != nil {
			t.Fatalf("--skill: %v", err)
		}
		if !strings.Contains(buf.String(), "mtm-data") {
			t.Fatalf("--skill with no topic should list skills:\n%s", buf.String())
		}
	})

	t.Run("setup check sync purge cli", func(t *testing.T) {
		home := t.TempDir()
		var buf bytes.Buffer
		if err := run(context.Background(), []string{"setup", "check", "--home", home, "--json"}, &buf); err != nil {
			t.Fatalf("setup check: %v", err)
		}
		var rep setup.Report
		if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal check json: %v", err)
		}
		if rep.OK {
			t.Fatalf("expected check OK=false on empty home")
		}

		buf.Reset()
		if err := run(context.Background(), []string{"setup", "sync", "--home", home}, &buf); err != nil {
			t.Fatalf("setup sync: %v", err)
		}

		buf.Reset()
		if err := run(context.Background(), []string{"setup", "check", "--home", home, "--json"}, &buf); err != nil {
			t.Fatalf("setup check after sync: %v", err)
		}
		rep = setup.Report{}
		if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		if !rep.OK {
			t.Fatalf("expected check OK=true after sync: %+v", rep)
		}

		buf.Reset()
		if err := run(context.Background(), []string{"setup", "purge", "--home", home}, &buf); err != nil {
			t.Fatalf("setup purge: %v", err)
		}
		buf.Reset()
		if err := run(context.Background(), []string{"setup", "check", "--home", home, "--json"}, &buf); err != nil {
			t.Fatalf("setup check after purge: %v", err)
		}
		rep = setup.Report{}
		if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		if rep.OK {
			t.Fatalf("expected check OK=false after purge")
		}
	})
}

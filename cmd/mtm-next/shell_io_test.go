package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// TestShellEffectRunsOffTheUIThread drives the host round trip with the real
// shell: the step only emits the effect, and the command's result arrives as
// an ordinary message that stores the run.
func TestShellEffectRunsOffTheUIThread(t *testing.T) {
	t.Parallel()
	m := startupModel(t, map[string]any{"startup.page": "outline"}, subsystems.WithAsyncHost())
	m = drainCmds(m, m.Init())
	next, cmd := m.step(values.CommandEvent{Command: values.Command{Verb: "shell.run", Args: values.Args{
		"command": "tr a-z A-Z", "input": "from the host\n", "yank": true,
	}}}, "")
	m = next.(model)
	runs := func() []values.Record {
		set, err := m.proto.Records().Query(values.QuerySpec{Kind: "run"})
		if err != nil {
			t.Fatal(err)
		}
		return set.Items()
	}
	if len(runs()) != 0 {
		t.Fatal("the step ran the command before the host did")
	}
	m = drainCmds(m, cmd)
	if got := runs(); len(got) != 1 || got[0].Field("output").DisplayText() != "FROM THE HOST\n" {
		t.Fatalf("runs = %v", got)
	}
}

// TestMCPServePipesShellRun pipes a request into `mtm-next mcp serve` and
// reads the command's stdout back out of the reply.
func TestMCPServePipesShellRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stdin := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"shell.run","arguments":{"command":"tr a-z A-Z","input":"piped in\n"}}}` + "\n")
	var stdout bytes.Buffer
	err := runMCPServe(context.Background(), []string{"--db", filepath.Join(dir, "m.db"), "--config-dir", dir}, stdin, &stdout)
	if err != nil {
		t.Fatal(err)
	}
	if out := stdout.String(); !strings.Contains(out, `PIPED IN\\n`) || !strings.Contains(out, `\"kind\":\"run\"`) || strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Fatalf("reply = %s", out)
	}
}

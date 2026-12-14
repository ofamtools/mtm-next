package aitools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPaneSpawnerTransportsModelAndEnvironment(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "mtm")
	capture := filepath.Join(dir, "call.json")
	t.Setenv("MTM_TEST_CAPTURE", capture)
	t.Setenv("MTM_TASK_ID", "ai-task")
	if err := os.WriteFile(cli, []byte(`#!/bin/sh
set -eu
[ "$1 $2 $3" = "mcp call pane.spawn" ]
printf '%s' "$4" > "$MTM_TEST_CAPTURE"
printf '{"pane":{"id":"test-pane"}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	spawner := paneSpawner{mtm: cli}
	pane, err := spawner.Spawn(Launch{
		RunID: "run", Harness: "omp", Model: "model:omp-deepseek", Env: map[string]string{"PROVIDER_SETTING": "value"},
		useConfiguredCommand: true,
	})
	if err != nil || pane != "test-pane" {
		t.Fatalf("spawn pane = %q, %v", pane, err)
	}
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	var args struct {
		Title   string
		Harness string
		Model   string
		Task    string
		Cmd     string
		Env     map[string]string
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	if args.Title != "AI Run run" || args.Harness != "omp" || args.Model != "model:omp-deepseek" || args.Task != "ai-task" || args.Cmd != "" || args.Env["PROVIDER_SETTING"] != "value" {
		t.Fatalf("spawn arguments = %+v", args)
	}
	if err := (handlerRunner{mtm: cli}).RunInteractive([]string{"./viewer", "with space"}); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	if args.Title != "viewer" || args.Harness != "zsh" || args.Cmd != "'./viewer' 'with space'" {
		t.Fatalf("handler arguments = %+v", args)
	}
}

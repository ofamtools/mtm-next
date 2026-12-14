package aitools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"ofam.dev/mtm-next/ext/exec"
)

// spawnPane starts the argv in a Matomeru pane and submits prompt through Matomeru.
func spawnPane(mtm, title string, launch Launch) (string, error) {
	args := map[string]any{
		"title": title, "harness": launch.Harness, "model": launch.Model,
		"cwd": launch.Cwd, "prompt": launch.Prompt,
		"task": os.Getenv("MTM_TASK_ID"), "project": os.Getenv("MTM_PROJECT_ID"),
	}
	if len(launch.Env) > 0 {
		args["env"] = launch.Env
	}
	if !launch.useConfiguredCommand {
		args["cmd"] = shellCommand(launch.Argv)
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	raw, err := runProcess([]string{mtm, "mcp", "call", "pane.spawn", string(payload)})
	if err != nil {
		return "", err
	}
	var reply struct {
		Pane struct {
			ID string `json:"id"`
		} `json:"pane"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return "", fmt.Errorf("read spawned pane: %w", err)
	}
	if reply.Pane.ID == "" {
		return "", fmt.Errorf("Matomeru did not return a pane ID")
	}
	return reply.Pane.ID, nil
}

func runProcess(argv []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return exec.RunContext(ctx, argv)
}

// The pane API takes a shell command. Quote each argument as a literal.
func shellCommand(argv []string) string {
	parts := make([]string, len(argv))
	for n, arg := range argv {
		parts[n] = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	return strings.Join(parts, " ")
}

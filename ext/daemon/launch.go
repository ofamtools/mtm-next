package daemon

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"strings"

	mtmdaemon "ofam.dev/mtm-next/daemon"
)

// Launch starts a command, configured harness, or default shell in the existing
// daemon. An already launched ID represents the same pane after exit as well.
func (c *Client) Launch(ctx context.Context, id, harnessID, cwd, prompt string, env map[string]string, argv ...string) error {
	panes, err := c.client.List(ctx)
	if err != nil {
		return err
	}
	for _, pane := range panes {
		if pane.ID == id {
			return nil
		}
	}

	req := mtmdaemon.OpenRequest{ID: id, Cwd: cwd, Cols: 120, Rows: 36, Env: env}
	if len(argv) != 0 {
		return c.client.OpenCommand(ctx, req, argv)
	}
	cmd, launchEnv, err := c.launchCommand(ctx, id, harnessID, prompt)
	if err != nil {
		return err
	}
	if launchEnv == nil {
		launchEnv = make(map[string]string, len(env))
	}
	for name, value := range env {
		launchEnv[name] = value
	}
	req.Cmd, req.Env = cmd, launchEnv
	return c.client.Open(ctx, req)
}

func (c *Client) launchCommand(ctx context.Context, id, harnessID, prompt string) (string, map[string]string, error) {
	if strings.TrimSpace(harnessID) == "" {
		// The PTY host resolves its shell when Open receives an empty command.
		return "", nil, nil
	}
	status, err := c.client.Status(ctx)
	if err != nil {
		return "", nil, err
	}
	mcpURL := ""
	if status.MCPURL != "" {
		mcpURL = status.MCPURL + "/mcp/" + url.PathEscape(id)
	}
	config := mtmdaemon.DefaultConfigDir()
	cmd, launchEnv, _, err := mtmdaemon.ResolveHarnessLaunchWithPrompt(config, harnessID, mcpURL, id, "", prompt)
	if err != nil {
		return "", nil, err
	}
	// A bare executable from the resolver's fallback is one program name.
	// Preserve that meaning when the PTY host passes it through its shell.
	if cmd == strings.ToLower(strings.TrimSpace(harnessID)) {
		path, err := exec.LookPath(cmd)
		if err != nil {
			return "", nil, fmt.Errorf("launch harness %q: %w", harnessID, err)
		}
		cmd = "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
	}
	return cmd, launchEnv, nil
}

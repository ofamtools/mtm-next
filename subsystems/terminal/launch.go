package terminal

import (
	"context"
	"slices"

	"ofam.dev/mtm-next/ext/daemon"
	"ofam.dev/mtm-next/subsystems/values"
)

// PaneLaunch describes a pane to open with a command, configured harness, or
// the daemon's default shell.
type PaneLaunch struct {
	ID      string
	Harness string
	Cwd     string
	Prompt  string
	Env     map[string]string
	argv    []string
}

// WithCommand supplies the exact executable and arguments for the pane.
func (s PaneLaunch) WithCommand(argv []string) PaneLaunch {
	s.argv = slices.Clone(argv)
	return s
}

// PaneLauncher starts panes in an existing daemon.
type PaneLauncher struct {
	client  *daemon.Client
	records values.GraphReader
}

// NewPaneLauncher targets the same daemon as NewDaemonClient.
func NewPaneLauncher(socket string) *PaneLauncher {
	return &PaneLauncher{client: daemon.Connect(socket)}
}

// WithPaneRecords associates launches with their records in the app store.
func (l *PaneLauncher) WithPaneRecords(reader values.GraphReader) *PaneLauncher {
	copy := *l
	copy.records = reader
	return &copy
}

// Launch opens the pane or reuses the daemon's pane with the same ID.
func (l *PaneLauncher) Launch(spec PaneLaunch) error {
	if err := l.client.Launch(context.Background(), spec.ID, spec.Harness, spec.Cwd, spec.Prompt, spec.Env, spec.argv...); err != nil {
		return err
	}
	if l.records != nil {
		client := daemonClient{client: l.client}
		// The remote launch succeeded. If status or the local record is
		// temporarily unavailable, a later attach can save its PID.
		if status, found, err := client.Status(spec.ID); err == nil && found {
			_ = recordPanePID(l.records, status)
		}
	}
	return nil
}

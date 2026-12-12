package terminal

import (
	"strconv"

	"ofam.dev/mtm-next/ext/daemon"
	"ofam.dev/mtm-next/subsystems/values"
)

// ProcessProbe returns executable metadata and whether the PID exists.
type ProcessProbe func(pid int) (comm, args string, exists bool)

var defaultProcessProbe ProcessProbe = daemon.ProbeProcess

// WithProcessProbe supplies the process inspection boundary.
func WithProcessProbe(probe ProcessProbe) Option {
	return func(e *engine) { e.probe = probe }
}

// PaneProcessLive verifies an unowned PID against the recorded launch identity.
func (t *Terminal) PaneProcessLive(pid int, command, harness string) bool {
	return t.engine.paneProcessLive(pid, command, harness)
}

func (e *engine) paneProcessLive(pid int, command, harness string) bool {
	if pid <= 0 || e.probe == nil {
		return false
	}
	comm, args, exists := e.probe(pid)
	if !exists {
		return false
	}
	if command == "" && harness != "" {
		command = daemon.HarnessCommand(harness)
	}
	return daemon.ProcessMatchesCommand(comm, args, command, harness)
}

func recordPanePID(reader values.GraphReader, status PaneStatus) error {
	if reader == nil || status.PID <= 0 {
		return nil
	}
	pane, err := reader.Load(values.Ref{Kind: "pane", ID: status.PaneID})
	if err != nil {
		// A daemon can also host panes without a corresponding local record.
		return nil
	}
	if pane.Field("pid").DisplayText() == strconv.Itoa(status.PID) {
		return nil
	}
	_, err = pane.Set("pid", status.PID)
	return err
}

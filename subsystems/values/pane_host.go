package values

import "strconv"

// PaneHostState is what a terminal host knows about one pane.
type PaneHostState int

const (
	PaneHostUnknown PaneHostState = iota // host unreachable or not attached
	PaneHostAbsent                       // host is reachable and does not hold this pane
	PaneHostExited                       // host holds this pane and its process exited
	PaneHostRunning                      // host holds this pane and its process is running
)

// PaneHostObserver reports a host's knowledge of a pane, telling a reachable
// host that does not hold the pane apart from a host that cannot answer.
type PaneHostObserver interface {
	PaneHostState(paneID string) PaneHostState
}

// PaneLiveness reports whether a pane runs in its host. A host that cannot
// say returns known=false.
type PaneLiveness interface {
	PaneLive(paneID string) (live, known bool)
}

// PaneProcessLiveness verifies an observed PID against its launch identity.
type PaneProcessLiveness interface {
	PaneProcessLive(pid int, command, harness string) bool
}

// PaneHostStateOf asks host for paneID's state. A host that only answers
// PaneLive holds every pane it knows: what it does not know is unknown.
func PaneHostStateOf(host any, paneID string) PaneHostState {
	switch host := host.(type) {
	case PaneHostObserver:
		return host.PaneHostState(paneID)
	case PaneLiveness:
		switch live, known := host.PaneLive(paneID); {
		case !known:
			return PaneHostUnknown
		case live:
			return PaneHostRunning
		default:
			return PaneHostExited
		}
	}
	return PaneHostUnknown
}

// ObservePaneProcess checks the host's own session first: a pane it holds is
// running or exited on its word alone. A pane it does not hold, or a host
// that cannot answer, leaves the recorded PID to verify. Without a PID, a
// reachable host that does not hold the pane settles that it is gone; an
// unreachable one settles nothing.
func ObservePaneProcess(paneID string, reader GraphReader, load func() Record) (live, known bool) {
	state := PaneHostStateOf(reader, paneID)
	switch state {
	case PaneHostRunning:
		return true, true
	case PaneHostExited:
		return false, true
	}
	pane := load()
	pid, _ := strconv.Atoi(pane.Field("pid").DisplayText())
	if pid > 0 {
		if host, ok := reader.(PaneProcessLiveness); ok {
			return host.PaneProcessLive(pid, pane.Field("command").DisplayText(), pane.Field("harness").DisplayText()), true
		}
	}
	return false, state == PaneHostAbsent
}

package daemon

import (
	"context"
	"strconv"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/ptyhost"
	"ofam.dev/ochazuke/core"
)

// paneExitUnknown is the exit code recorded when a pane ends without a
// reported status (closed, reaped, or found gone).
const paneExitUnknown = -1

// paneRecordEnded reports whether a pane record already says its process is
// gone ("dead", or the legacy spelling "exited").
func paneRecordEnded(rec *data.Record) bool {
	st := rec.Text("runStatus")
	return st == "dead" || st == "exited"
}

// isPersistedHookState reports whether a telemetry state is one pane.runStatus
// records: the four states an agent's hooks report.
func isPersistedHookState(state string) bool {
	switch state {
	case StateRunning, StateNeedsYou, StateIdle, StateDone:
		return true
	}
	return false
}

// effectiveState is paneID's agent state as the owner should see it:
// needs_you while an approval is pending, else the last hook state. It is ""
// for a pane with no telemetry.
func (ts *telemetryStore) effectiveState(paneID string) string {
	if paneID == "" {
		return ""
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.hasPendingForPaneLocked(paneID) {
		return StateNeedsYou
	}
	if pt := ts.panes[paneID]; pt != nil {
		return pt.State
	}
	return ""
}

// stateChanged tells onState that paneID's effective state may have moved.
// Call it without ts.mu held.
func (ts *telemetryStore) stateChanged(paneID string) {
	if paneID == "" {
		return
	}
	ts.mu.Lock()
	fn := ts.onState
	ts.mu.Unlock()
	if fn != nil {
		fn(paneID)
	}
}

// persistPaneState writes paneID's effective agent state to pane.runStatus.
// It writes nothing when there is no store, no record, no persisted state, the
// pane is archived or already ended, or the record already holds the state.
func (s *Server) persistPaneState(paneID string) {
	if s.cfg.Store == nil || paneID == "" {
		return
	}
	state := s.telemetry.effectiveState(paneID)
	if !isPersistedHookState(state) {
		return
	}
	ref := core.Ref{Kind: data.KindPane, ID: paneID}
	rec, err := s.cfg.Store.Get(ref)
	if err != nil || rec.IsArchived() || paneRecordEnded(rec) || rec.Text("runStatus") == state {
		return
	}
	_, _, _ = s.cfg.Store.Patch(data.PatchInput{
		Ref:     ref,
		Fields:  map[string]any{"runStatus": state},
		Summary: "pane agent state: " + state,
	}, daemonActor)
}

// markPaneDead records the exit. Closing also clears an observed PID.
func (s *Server) markPaneDead(paneID string, exitCode int, closed bool) {
	if s.cfg.Store == nil || paneID == "" {
		return
	}
	ref := core.Ref{Kind: data.KindPane, ID: paneID}
	rec, err := s.cfg.Store.Get(ref)
	if err != nil {
		return
	}
	fields := map[string]any{}
	if !paneRecordEnded(rec) {
		fields["runStatus"] = "dead"
		fields["exitCode"] = exitCode
	}
	if pid := rec.Text("pid"); closed && pid != "" && pid != "0" {
		fields["pid"] = 0
	}
	if len(fields) != 0 {
		_, _, _ = s.cfg.Store.Patch(data.PatchInput{
			Ref: ref, Fields: fields, Summary: "pane process exited",
		}, daemonActor)
	}
}

// markPaneStarted records the PID of a daemon launch, including launches from
// clients outside the TUI. Active records resume hook tracking on reopen.
func (s *Server) markPaneStarted(paneID string, frame ptyhost.Frame) {
	if s.cfg.Store == nil || paneID == "" {
		return
	}
	ref := core.Ref{Kind: data.KindPane, ID: paneID}
	rec, err := s.cfg.Store.Get(ref)
	if err != nil {
		return
	}
	fields := map[string]any{}
	if frame.PID > 0 && rec.Text("pid") != strconv.Itoa(frame.PID) {
		fields["pid"] = frame.PID
	}
	if !frame.Exited && !rec.IsArchived() && paneRecordEnded(rec) {
		fields["runStatus"] = "unknown"
	}
	if len(fields) != 0 {
		_, _, _ = s.cfg.Store.Patch(data.PatchInput{
			Ref: ref, Fields: fields, Summary: "pane process started",
		}, daemonActor)
	}
}

// endPane closes paneID's session and forgets its daemon state. A successful
// close also records the process end in the store.
func (s *Server) endPane(paneID string) error {
	err := s.host.Close(paneID)
	s.mu.Lock()
	delete(s.panes, paneID)
	s.mu.Unlock()
	s.telemetry.clearPane(paneID)
	s.forgetPaneHooks(paneID)
	s.budget.forget(paneID)
	if err == nil {
		s.markPaneDead(paneID, paneExitUnknown, true)
	}
	s.notifyPaneChanged(paneID)
	return err
}

// notePaneExit handles a session change: when paneID's process has exited, its
// telemetry is dropped (an ended pane has no live hook) and the record is
// marked dead with the exit code.
func (s *Server) notePaneExit(paneID string) {
	exited, code, ok := s.host.ExitStatus(paneID)
	if !ok || !exited {
		return
	}
	s.telemetry.clearPane(paneID)
	s.markPaneDead(paneID, code, false)
}

// staleUnheldPaneGrace keeps a pane record that has no PID yet from being
// marked dead while its spawn/open handshake is still in flight.
const staleUnheldPaneGrace = 30 * time.Second

// reconcilePaneStates refreshes process state for sessions the daemon holds.
// Archiving a record is independent of the daemon's process lifecycle.
func (s *Server) reconcilePaneStates() {
	if s.cfg.Store == nil {
		return
	}
	s.mu.Lock()
	live := make(map[string]bool, len(s.panes))
	for id := range s.panes {
		live[id] = true
	}
	s.mu.Unlock()

	// One read of every pane record serves the whole pass.
	res, err := s.cfg.Store.Query(data.Query{Kind: data.KindPane, IncludeArchived: true})
	if err != nil {
		return
	}
	for i := range res.Items {
		rec := &res.Items[i]
		switch {
		case !live[rec.ID]:
			continue
		case s.paneExited(rec.ID):
			s.notePaneExit(rec.ID)
		case s.paneStateDrifted(rec):
			s.persistPaneState(rec.ID)
		}
	}
}

func (s *Server) reconcileUnheldPanes(grace time.Duration, summary string) {
	if s.cfg.Store == nil {
		return
	}
	s.mu.Lock()
	live := make(map[string]bool, len(s.panes))
	for id := range s.panes {
		live[id] = true
	}
	s.mu.Unlock()

	res, err := s.cfg.Store.Query(data.Query{Kind: data.KindPane, IncludeArchived: false})
	if err != nil {
		return
	}
	now := time.Now()
	for i := range res.Items {
		rec := &res.Items[i]
		if live[rec.ID] {
			continue
		}
		s.reconcileUnheldPane(rec, now, grace, summary)
	}
}

func (s *Server) reconcileUnheldPane(rec *data.Record, now time.Time, grace time.Duration, summary string) {
	if rec.IsArchived() || !paneRecordLooksLive(rec) {
		return
	}
	pid, _ := strconv.Atoi(rec.Text("pid"))
	if pid > 0 {
		if s.paneProcessRuns(rec, pid) {
			return
		}
	} else if grace > 0 && !rec.UpdatedAt.IsZero() && now.Sub(rec.UpdatedAt) < grace {
		return
	}
	fields := map[string]any{"runStatus": "dead"}
	if pid > 0 {
		fields["pid"] = 0
	}
	_, _, _ = s.cfg.Store.Patch(data.PatchInput{
		Ref:     core.Ref{Kind: data.KindPane, ID: rec.ID},
		Fields:  fields,
		Summary: summary,
	}, daemonActor)
}

// paneRecordLooksLive reports whether a pane record claims a process that is
// still there: the hook states plus the legacy live spellings. An empty,
// ended or unknown status makes no such claim.
func paneRecordLooksLive(rec *data.Record) bool {
	switch rec.Text("runStatus") {
	case StateRunning, StateIdle, StateNeedsYou, StateDone, "waiting", "busy", "starting", "active":
		return true
	}
	return false
}

// processProbe inspects pid with the configured probe.
func (s *Server) processProbe(pid int) (comm, args string, exists bool) {
	if s.cfg.ProcessProbe != nil {
		return s.cfg.ProcessProbe(pid)
	}
	return ProbeProcess(pid)
}

// paneProcessRuns reports whether rec's recorded PID is still the process the
// record launched: it exists and its executable matches the recorded command,
// or the recorded harness's launch command.
func (s *Server) paneProcessRuns(rec *data.Record, pid int) bool {
	comm, args, exists := s.processProbe(pid)
	if !exists {
		return false
	}
	command, harness := rec.Text("command"), rec.Text("harness")
	if command == "" && harness != "" {
		command = HarnessCommand(s.cfg.ConfigDir, harness)
	}
	return ProcessMatchesCommand(comm, args, command, harness)
}

// reconcileStalePanesOnBoot marks dead every active pane record that still
// claims a live process this freshly started daemon does not hold, such as
// the panes of a daemon that ended with the machine. A record whose PID is
// still its own running process is left alone, and so is every archived pane.
func (s *Server) reconcileStalePanesOnBoot() {
	s.reconcileUnheldPanes(0, "pane process gone before daemon start")
}

// paneExited reports whether paneID's session is held and its process exited.
func (s *Server) paneExited(paneID string) bool {
	exited, _, ok := s.host.ExitStatus(paneID)
	return ok && exited
}

// paneStateDrifted reports whether an active, running pane's record holds a
// different agent state than its telemetry reports.
func (s *Server) paneStateDrifted(rec *data.Record) bool {
	state := s.telemetry.effectiveState(rec.ID)
	return isPersistedHookState(state) && !paneRecordEnded(rec) && rec.Text("runStatus") != state
}

// afterSchedulerTick is the daemon's polled work, once per scheduler tick:
// pane state first, so queue dispatch reads true run states.
func (s *Server) afterSchedulerTick(ctx context.Context, now time.Time) {
	s.reconcilePaneStates()
	s.reconcileUnheldPanes(staleUnheldPaneGrace, "pane process no longer running")
	s.queueWatch.pollScheduled(ctx, now)
	s.pollArchivedPurge(ctx, now)
	s.pollWALCheckpoint(ctx, now)
}

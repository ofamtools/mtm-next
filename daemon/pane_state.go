package daemon

import (
	"context"
	"time"

	"ofam.dev/mtm-next/data"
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

// markPaneDead records the exit and any requested archive in one patch.
func (s *Server) markPaneDead(paneID string, exitCode int, archive bool) {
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
	if archive && !rec.IsArchived() {
		fields["archiveStatus"] = data.ArchiveArchived
	}
	if len(fields) == 0 {
		return
	}
	_, _, _ = s.cfg.Store.Patch(data.PatchInput{
		Ref:     ref,
		Fields:  fields,
		Summary: "pane process exited",
	}, daemonActor)
}

// markPaneReopened records that a session was opened for a pane whose record
// said its process was gone: an active record leaves "dead" for "unknown" (a
// live process no hook has reported on yet), so its agent state is tracked
// again. An archived record is left to reconcilePaneStates, which closes it.
func (s *Server) markPaneReopened(paneID string) {
	if s.cfg.Store == nil || paneID == "" {
		return
	}
	ref := core.Ref{Kind: data.KindPane, ID: paneID}
	rec, err := s.cfg.Store.Get(ref)
	if err != nil || rec.IsArchived() || !paneRecordEnded(rec) {
		return
	}
	_, _, _ = s.cfg.Store.Patch(data.PatchInput{
		Ref:     ref,
		Fields:  map[string]any{"runStatus": "unknown"},
		Summary: "pane process started",
	}, daemonActor)
}

// endPane stops a held session on request. A process that already exited
// follows the same policy as an exit notification.
func (s *Server) endPane(paneID string) error {
	s.paneMu.Lock()
	defer s.paneMu.Unlock()
	exited, code, _ := s.host.ExitStatus(paneID)
	if exited {
		return s.finishPane(paneID, code, s.autoClosePaneOnExit())
	}
	return s.finishPane(paneID, paneExitUnknown, false)
}

// finishPane releases the PTY and its live state, then updates the record and
// subscribers. The caller holds paneMu across this transition.
func (s *Server) finishPane(paneID string, exitCode int, archive bool) error {
	err := s.host.Close(paneID)
	s.mu.Lock()
	delete(s.panes, paneID)
	s.mu.Unlock()
	s.telemetry.clearPane(paneID)
	s.forgetPaneHooks(paneID)
	s.budget.forget(paneID)
	s.markPaneDead(paneID, exitCode, archive)
	s.notifyPaneChanged(paneID)
	return err
}

// closeAllPaneSessions removes all held sessions. The caller holds paneMu.
func (s *Server) closeAllPaneSessions() []string {
	s.mu.Lock()
	ids := make([]string, 0, len(s.panes))
	for id := range s.panes {
		ids = append(ids, id)
	}
	clear(s.panes)
	s.mu.Unlock()
	s.host.CloseAll()
	return ids
}

// notePaneExit releases a session whose root process has already exited.
func (s *Server) notePaneExit(paneID string) {
	s.paneMu.Lock()
	defer s.paneMu.Unlock()
	exited, code, ok := s.host.ExitStatus(paneID)
	if !ok || !exited {
		return
	}
	_ = s.finishPane(paneID, code, s.autoClosePaneOnExit())
}

func (s *Server) autoClosePaneOnExit() bool {
	if s.cfg.Store == nil {
		return true
	}
	const key = "pane.autoCloseOnExit"
	if rec, err := s.cfg.Store.Get(core.Ref{Kind: "setting", ID: key}); err == nil {
		return rec.Text("value") != "false"
	}
	// Settings created directly in the store may have a generated ID.
	res, err := s.cfg.Store.Query(data.Query{Kind: "setting", FilterField: "key", Query: key, SortField: "updatedAt", SortDesc: true})
	if err == nil {
		for _, rec := range res.Items {
			if rec.Text("key") == key {
				return rec.Text("value") != "false"
			}
		}
	}
	return true
}

// reconcilePaneStates releases exited sessions and makes held sessions agree
// with persisted pane records. In particular, a store archive ends a live
// session whichever client made the change.
func (s *Server) reconcilePaneStates() {
	s.mu.Lock()
	live := make(map[string]bool, len(s.panes))
	for id := range s.panes {
		live[id] = true
	}
	s.mu.Unlock()
	for id := range live {
		if s.paneExited(id) {
			s.notePaneExit(id)
			delete(live, id)
		}
	}

	if s.cfg.Store == nil {
		return
	}
	res, err := s.cfg.Store.Query(data.Query{Kind: data.KindPane, IncludeArchived: true})
	if err != nil {
		return
	}
	for i := range res.Items {
		rec := &res.Items[i]
		switch {
		case !live[rec.ID]:
			if rec.IsArchived() && !paneRecordEnded(rec) {
				s.markPaneDead(rec.ID, paneExitUnknown, false)
			}
		case rec.IsArchived():
			_ = s.endPane(rec.ID)
		case s.paneStateDrifted(rec):
			s.persistPaneState(rec.ID)
		}
	}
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
	s.queueWatch.pollScheduled(ctx, now)
}

package daemon

import (
	"cmp"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// recordSubagentRun persists the lifecycle observed by the hook. Serialize
// the lookup and write so repeated or concurrent starts share the active run.
func (s *Server) recordSubagentRun(ev HookEvent) {
	paneID, subagentID := strings.TrimSpace(ev.PaneID), strings.TrimSpace(ev.SubagentID)
	if ev.Kind != HookKindSubagent || paneID == "" || subagentID == "" {
		return
	}
	s.subagentRuns.Lock()
	defer s.subagentRuns.Unlock()

	paneRef := core.Ref{Kind: data.KindPane, ID: paneID}
	run, err := s.findSubagentRun(paneRef, subagentID)
	if err != nil {
		return
	}

	actor := turnActor(ev)
	now := s.clock().UTC()
	if ev.SubagentAction == SubagentStop {
		if run == nil {
			return
		}
		fields := map[string]any{"runStatus": "done", "finishedAt": now.Format(time.RFC3339Nano)}
		if started, err := time.Parse(time.RFC3339, run.Text("startedAt")); err == nil {
			fields["durationMs"] = max(int64(0), now.Sub(started).Milliseconds())
		}
		_, _, _ = s.cfg.Store.Patch(data.PatchInput{Ref: run.Ref(), Fields: fields, Summary: "finish subagent run"}, actor)
		return
	}

	if run != nil {
		if turn, ok := run.RefField("turn"); ok {
			_ = data.LinkToTurn(s.cfg.Store, run.Ref(), turn.ID, actor)
		}
		return
	}
	fields := map[string]any{
		"title":      cmp.Or(sanitizeTurnText(ev.Summary), "Subagent "+subagentID),
		"runKind":    "subagent",
		"runStatus":  "running",
		"pane":       paneRef,
		"subagentId": subagentID,
		"startedAt":  now.Format(time.RFC3339Nano),
	}
	turnID := s.ActiveTurn(paneID)
	if turnID != "" {
		fields["turn"] = core.Ref{Kind: data.KindTurn, ID: turnID}
	}
	if pane, err := s.cfg.Store.Get(paneRef); err == nil {
		if task, ok := pane.RefField("task"); ok {
			fields["task"] = task
		}
	}
	created, _, err := s.cfg.Store.Create(data.CreateInput{Kind: data.KindRun, Fields: fields}, actor)
	if err == nil {
		_ = data.LinkToTurn(s.cfg.Store, created.Ref(), turnID, actor)
	}
}

func (s *Server) findSubagentRun(pane core.Ref, subagentID string) (*data.Record, error) {
	res, err := s.cfg.Store.Query(data.Query{
		Kind: data.KindRun, Parent: &pane, ParentField: "pane", IncludeArchived: true,
	})
	if err != nil {
		return nil, err
	}
	for _, run := range res.Items {
		if run.Text("runKind") == "subagent" && run.Text("runStatus") == "running" && run.Text("subagentId") == subagentID {
			return &run, nil
		}
	}
	return nil, nil
}

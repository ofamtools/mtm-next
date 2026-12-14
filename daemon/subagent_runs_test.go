package daemon

import (
	"sync"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

func TestSubagentRunHookLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC)
	s := newTurnSummaryTestServer(t, Config{Clock: func() time.Time { return now }}, `{"turns.summary.enabled":false}`)
	task := createTurnSummaryTestRecord(t, s, data.KindTask, map[string]any{"title": "Live panes"})
	pane := createTurnSummaryTestRecord(t, s, data.KindPane, map[string]any{"title": "Worker", "task": task.Ref()})
	send := func(req Request) {
		t.Helper()
		req.Op, req.PaneID = OpHookEvent, pane.ID
		if r, _ := s.handleRequest(req); !r.OK {
			t.Errorf("hook failed: %+v", r)
		}
	}
	send(Request{Kind: HookKindState, State: StateRunning, Prompt: "Work on live panes"})
	turn := core.Ref{Kind: data.KindTurn, ID: s.ActiveTurn(pane.ID)}

	start := Request{Kind: HookKindSubagent, SubagentAction: SubagentStart, SubagentID: "helper", Summary: "Inspect schema"}
	var hooks sync.WaitGroup
	for range 2 {
		hooks.Go(func() { send(start) })
	}
	hooks.Wait()

	runs, err := s.cfg.Store.RelatedRecords(pane.Ref(), "pane", data.Incoming)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs for pane = %+v, %v", runs, err)
	}
	run := runs[0]
	if run.Kind != data.KindRun || run.Text("title") != "Inspect schema" ||
		run.Text("runKind") != "subagent" || run.Text("runStatus") != "running" ||
		run.Text("subagentId") != "helper" || run.Text("startedAt") != now.Format(time.RFC3339) {
		t.Fatalf("subagent run = %+v", run)
	}
	for field, want := range map[string]core.Ref{"pane": pane.Ref(), "turn": turn, "task": task.Ref()} {
		if ref, ok := run.RefField(field); !ok || ref != want {
			t.Errorf("%s = %v, want %v", field, ref, want)
		}
	}
	for _, relation := range []string{"turn", data.RelSpawnedBy} {
		links, err := s.cfg.Store.RelatedRecords(run.Ref(), relation, data.Outgoing)
		if err != nil || len(links) != 1 || links[0].Ref() != turn {
			t.Fatalf("%s = %+v, %v; want %v", relation, links, err, turn)
		}
	}

	now = now.Add(1550 * time.Millisecond)
	stop := Request{Kind: HookKindSubagent, SubagentAction: SubagentStop, SubagentID: "helper"}
	send(stop)
	now = now.Add(time.Second)
	send(stop)
	done, err := s.cfg.Store.Get(run.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if done.Text("runStatus") != "done" || done.Text("durationMs") != "1550" || done.Text("finishedAt") != now.Add(-time.Second).Format(time.RFC3339Nano) {
		t.Fatalf("completed run = %+v", done.Fields)
	}
}

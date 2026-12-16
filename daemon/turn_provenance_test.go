package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// A prompt makes a running turn record wired to its pane, task and claiming
// lane; what the hooks index during it links to it; done closes it; a new
// prompt over a running turn interrupts it.
func TestHookTurnLifecycleAndProvenance(t *testing.T) {
	t.Setenv(EnvDisableTitleSummarizer, "1")
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	owner := core.Actor{Kind: "user", ID: "owner"}
	mk := func(kind string, fields map[string]any) *data.Record {
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, owner)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	task := mk(data.KindTask, map[string]any{"title": "ship turns"})
	pane := mk(data.KindPane, map[string]any{"title": "worker", "harness": "claude", "task": task.Ref()})
	lane := mk(data.KindLane, map[string]any{"title": "H2", "laneStatus": "running"})
	if _, _, err := store.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelClaim, To: pane.Ref()}, owner); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Config{Store: store, DisableMCP: true, SchedulerInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	hook := func(req Request) {
		t.Helper()
		req.Op, req.PaneID, req.Harness = OpHookEvent, pane.ID, "claude"
		if req.Kind == "" {
			req.Kind = HookKindState
		}
		if resp, _ := srv.handleRequest(req); !resp.OK {
			t.Fatalf("hook_event: %+v", resp)
		}
	}
	turnOf := func(id string) *data.Record {
		t.Helper()
		rec, err := store.Get(core.Ref{Kind: data.KindTurn, ID: id})
		if err != nil {
			t.Fatalf("turn %s: %v", id, err)
		}
		return rec
	}

	hook(Request{State: StateRunning, Prompt: "Please add a turn noun to matomeru\nwith details", Payload: map[string]any{"session_id": "s-1"}})
	firstID := srv.ActiveTurn(pane.ID)
	if firstID == "" {
		t.Fatal("no active turn after a prompt")
	}
	hook(Request{State: StateRunning, Prompt: "Please add a turn noun to matomeru\nwith details"})
	if got := srv.ActiveTurn(pane.ID); got != firstID {
		t.Fatalf("repeated prompt started turn %s, want %s", got, firstID)
	}
	first := turnOf(firstID)
	if first.Text("turnStatus") != "running" || first.Text("sequence") != "1" || first.Text("sessionId") != "s-1" || first.Text("harness") != "claude" {
		t.Fatalf("first turn fields = %+v", first.Fields)
	}
	for field, want := range map[string]core.Ref{"pane": pane.Ref(), "task": task.Ref(), "lane": lane.Ref()} {
		if got, ok := first.RefField(field); !ok || got != want {
			t.Fatalf("turn %s = %v, want %v", field, got, want)
		}
	}

	doc := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(doc, []byte("# Turn plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hook(Request{State: StateDone, Files: []string{doc}, FinalResponse: "Done, see https://example.com/turns", Summary: "added turns"})
	if got := srv.ActiveTurn(pane.ID); got != "" {
		t.Fatalf("active turn after done = %q", got)
	}
	first = turnOf(firstID)
	if first.Text("turnStatus") != "done" || first.Text("response") == "" || first.Text("summary") != "added turns" || first.Text("endedAt") == "" {
		t.Fatalf("done turn fields = %+v", first.Fields)
	}
	spawned, err := store.Related(first.Ref(), data.RelSpawnedBy, data.Incoming)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, rel := range spawned {
		kinds[rel.From.Kind] = true
		if rel.From.Kind == "link" {
			link, err := store.Get(rel.From)
			if err != nil {
				t.Fatal(err)
			}
			if ref, ok := link.RefField("turn"); !ok || ref != first.Ref() {
				t.Fatalf("link turn = %v, want %v", ref, first.Ref())
			}
		}
	}
	if !kinds[data.KindDocument] || !kinds["link"] {
		t.Fatalf("spawnedBy sources = %+v, want a document and link", spawned)
	}

	hook(Request{State: StateRunning, Prompt: "second prompt for the pane"})
	secondID := srv.ActiveTurn(pane.ID)
	if turnOf(secondID).Text("sequence") != "2" {
		t.Fatalf("second turn sequence = %q", turnOf(secondID).Text("sequence"))
	}
	hook(Request{State: StateNeedsYou})
	if st := turnOf(secondID).Text("turnStatus"); st != "needs_input" {
		t.Fatalf("waiting turn status = %q", st)
	}
	hook(Request{State: StateRunning, Prompt: "third prompt replaces the second"})
	if st := turnOf(secondID).Text("turnStatus"); st != "interrupted" {
		t.Fatalf("replaced turn status = %q", st)
	}
	if turnOf(srv.ActiveTurn(pane.ID)).Text("sequence") != "3" {
		t.Fatal("third turn is not sequence 3")
	}
}

// The active turn survives a daemon upgrade's telemetry handoff.
func TestActiveTurnSurvivesUpgradeHandoff(t *testing.T) {
	t.Parallel()
	ts := newTelemetryStore()
	ts.setActiveTurn("p1", "turn-1", "do it")
	tel, _ := ts.snapshot("")
	raw, err := json.Marshal(tel)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]*PaneTelemetry
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	next := newTelemetryStore()
	next.restore(back)
	if id, prompt := next.activeTurnPrompt("p1"); id != "turn-1" || prompt != "do it" {
		t.Fatalf("restored active turn = %q %q", id, prompt)
	}
}

// An open question the owner pushed to a pane is claimed by the turn whose
// prompt carries it and answered with that turn's final response; a question
// asked elsewhere or already answered is left alone.
func TestHookTurnAnswersPushedQuestion(t *testing.T) {
	t.Setenv(EnvDisableTitleSummarizer, "1")
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	owner := core.Actor{Kind: "user", ID: "owner"}
	mk := func(kind string, fields map[string]any) *data.Record {
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, owner)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	pane := mk(data.KindPane, map[string]any{"title": "worker", "harness": "claude"})
	other := mk(data.KindPane, map[string]any{"title": "other", "harness": "claude"})
	asked := mk(data.KindQuestion, map[string]any{"prompt": "Why is the cache cold?", "status": "open", "pane": pane.Ref()})
	elsewhere := mk(data.KindQuestion, map[string]any{"prompt": "Why is the cache cold?", "status": "open", "pane": other.Ref()})
	srv, err := New(Config{Store: store, DisableMCP: true, SchedulerInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	hook := func(req Request) {
		t.Helper()
		req.Op, req.PaneID, req.Harness, req.Kind = OpHookEvent, pane.ID, "claude", HookKindState
		if resp, _ := srv.handleRequest(req); !resp.OK {
			t.Fatalf("hook_event: %+v", resp)
		}
	}
	hook(Request{State: StateRunning, Prompt: "Task context…\n\nWhy is the cache cold?"})
	turnRef := core.Ref{Kind: data.KindTurn, ID: srv.ActiveTurn(pane.ID)}
	q, _ := store.Get(asked.Ref())
	if got, _ := q.RefField("turn"); got != turnRef || q.Text("status") != "open" {
		t.Fatalf("question after begin = %+v", q.Fields)
	}
	if rels, _ := store.Related(asked.Ref(), data.RelSpawnedBy, data.Outgoing); len(rels) != 1 || rels[0].To != turnRef {
		t.Fatalf("spawnedBy = %+v", rels)
	}
	hook(Request{State: StateDone, FinalResponse: "The TTL expired."})
	q, _ = store.Get(asked.Ref())
	if q.Text("status") != "answered" || q.Text("answer") != "The TTL expired." || q.Text("answeredAt") == "" {
		t.Fatalf("question after end = %+v", q.Fields)
	}
	if o, _ := store.Get(elsewhere.Ref()); o.Text("status") != "open" {
		t.Fatalf("question on another pane changed: %+v", o.Fields)
	}
	hook(Request{State: StateRunning, Prompt: "Why is the cache cold?"})
	hook(Request{State: StateDone, FinalResponse: "Second answer"})
	if q, _ = store.Get(asked.Ref()); q.Text("answer") != "The TTL expired." {
		t.Fatalf("answered question rewritten: %+v", q.Fields)
	}
}

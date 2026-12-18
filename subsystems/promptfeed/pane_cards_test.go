package promptfeed

import (
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestGroupByPaneCollapsesThreePanesAndCountsTurns(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	paneA := makeRecord("pane", "pane-a", values.Map{"title": "Architect"})
	paneB := makeRecord("pane", "pane-b", values.Map{"title": "Builder"})
	paneC := makeRecord("pane", "pane-c", values.Map{"title": "Critic"})
	reader.add(paneA)
	reader.add(paneB)
	reader.add(paneC)

	turns := []values.Record{
		makeRecord("turn", "ta1", values.Map{"prompt": "A1", "response": "R1", "pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T10:00:00Z"}),
		makeRecord("turn", "ta2", values.Map{"prompt": "A2", "response": "R2", "pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T11:00:00Z"}),
		makeRecord("turn", "ta3", values.Map{"prompt": "A3", "response": "R3", "pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T12:00:00Z"}),
		makeRecord("turn", "tb1", values.Map{"prompt": "B1", "response": "R1", "pane": paneB.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T09:00:00Z"}),
		makeRecord("turn", "tb2", values.Map{"prompt": "B2", "response": "R2", "pane": paneB.Ref(), "turnStatus": "needs_input", "createdAt": "2026-12-18T13:00:00Z"}),
		makeRecord("turn", "tc1", values.Map{"prompt": "C1", "response": "R1", "pane": paneC.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T10:30:00Z"}),
	}
	for _, rec := range turns {
		reader.add(rec)
	}

	svc := NewService(reader)

	// Panes mode collapses 6 turns across 3 panes into 3 live cards (newest turn per pane).
	got, err := svc.QueryTurns(QueryFilterSpec{GroupByPane: true, DedupeTurns: true})
	if err != nil {
		t.Fatalf("QueryTurns GroupByPane: %v", err)
	}
	assertTurnIDs(t, got, "tb2", "ta3", "tc1")
	if got.TotalItems() != 3 {
		t.Fatalf("TotalItems = %d, want 3", got.TotalItems())
	}

	wantCounts := map[string]int{"tb2": 2, "ta3": 3, "tc1": 1}
	for _, rec := range got.Items() {
		id := rec.Ref().ID
		cnt := values.Args(rec.Raw()).Int("paneTurnCount", 0)
		if cnt != wantCounts[id] {
			t.Errorf("turn %s paneTurnCount = %d, want %d", id, cnt, wantCounts[id])
		}
	}

	// CountTurns agrees with Panes mode and does not collide in cache with Turns mode.
	paneTotal, _, _, err := svc.CountTurns(QueryFilterSpec{GroupByPane: true, DedupeTurns: true})
	if err != nil {
		t.Fatalf("CountTurns GroupByPane: %v", err)
	}
	if paneTotal != 3 {
		t.Fatalf("CountTurns(GroupByPane=true) = %d, want 3", paneTotal)
	}
	turnTotal, _, _, err := svc.CountTurns(QueryFilterSpec{GroupByPane: false, DedupeTurns: true})
	if err != nil {
		t.Fatalf("CountTurns Turns mode: %v", err)
	}
	if turnTotal != 6 {
		t.Fatalf("CountTurns(GroupByPane=false) = %d, want 6", turnTotal)
	}
}

func TestGroupByPaneMultiPaneSelectionReturnsSelectedPanesSimultaneously(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	paneA := makeRecord("pane", "pane-a", values.Map{"title": "Alpha"})
	paneB := makeRecord("pane", "pane-b", values.Map{"title": "Beta"})
	paneC := makeRecord("pane", "pane-c", values.Map{"title": "Gamma"})
	reader.add(paneA)
	reader.add(paneB)
	reader.add(paneC)

	reader.add(makeRecord("turn", "ta1", values.Map{"prompt": "A1", "pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T10:00:00Z"}))
	reader.add(makeRecord("turn", "ta2", values.Map{"prompt": "A2", "pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T12:00:00Z"}))
	reader.add(makeRecord("turn", "tb1", values.Map{"prompt": "B1", "pane": paneB.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T14:00:00Z"}))
	reader.add(makeRecord("turn", "tc1", values.Map{"prompt": "C1", "pane": paneC.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T11:00:00Z"}))
	reader.add(makeRecord("turn", "tc2", values.Map{"prompt": "C2", "pane": paneC.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T13:00:00Z"}))

	svc := NewService(reader)
	got, err := svc.QueryTurns(QueryFilterSpec{
		GroupByPane: true,
		Panes:       []string{"pane-a", "pane-c"},
	})
	if err != nil {
		t.Fatalf("QueryTurns multi-pane: %v", err)
	}
	// Both selected panes appear simultaneously; unselected pane-b is excluded.
	assertTurnIDs(t, got, "tc2", "ta2")
	for _, rec := range got.Items() {
		if cnt := values.Args(rec.Raw()).Int("paneTurnCount", 0); cnt != 2 {
			t.Errorf("turn %s paneTurnCount = %d, want 2 (no duplication across pushdown queries)", rec.Ref().ID, cnt)
		}
	}
	if hits := reader.queryHits[turnKind]; hits != 2 {
		t.Errorf("multi-pane pushdown issued %d turn queries, want 2 (one per selected pane)", hits)
	}
}

func TestGroupByPaneWorkingTurnPriorityAndCompletionTransition(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	paneA := makeRecord("pane", "pane-a", values.Map{"title": "Worker A"})
	reader.add(paneA)

	// Earlier duplicate with same prompt has a response, while the newest turn is actively running.
	tOldDone := makeRecord("turn", "t-old", values.Map{
		"prompt":     "Deploy release",
		"response":   "Previous run finished",
		"pane":       paneA.Ref(),
		"turnStatus": "done",
		"createdAt":  "2026-12-18T12:00:00Z",
		"startedAt":  "2026-12-18T12:00:00Z",
		"endedAt":    "2026-12-18T12:02:00Z",
	})
	tRunning := makeRecord("turn", "t-run", values.Map{
		"prompt":     "Deploy release",
		"response":   "",
		"pane":       paneA.Ref(),
		"turnStatus": "running",
		"createdAt":  "2026-12-18T12:05:00Z",
		"startedAt":  "2026-12-18T12:05:00Z",
	})
	reader.add(tOldDone)
	reader.add(tRunning)

	fixedNow := time.Date(2026, 12, 18, 12, 6, 0, 0, time.UTC)
	svc := NewService(reader).withClock(func() time.Time { return fixedNow })

	// Working newest turn MUST win even when DedupeTurns=true and an earlier duplicate has a response.
	got, err := svc.QueryTurns(QueryFilterSpec{GroupByPane: true, DedupeTurns: true})
	if err != nil {
		t.Fatalf("QueryTurns running: %v", err)
	}
	assertTurnIDs(t, got, "t-run")
	if status := got.Items()[0].Field("turnStatus").DisplayText(); status != "running" {
		t.Fatalf("winner turnStatus = %q, want running", status)
	}
	// With DedupeTurns=true, duplicate consecutive prompts collapse into 1 logical pageable turn.
	if cnt := values.Args(got.Items()[0].Raw()).Int("paneTurnCount", 0); cnt != 1 {
		t.Fatalf("paneTurnCount = %d, want 1 (collapsed duplicate burst)", cnt)
	}

	// Once the turn finishes with a deliverable dot and rev increments, the card updates to done + dot.
	doc := makeRecord("document", "doc-release", values.Map{
		"title":     "Release Checklist",
		"filePath":  "/tmp/release.md",
		"createdAt": "2026-12-18T12:07:00Z",
	})
	tFinished := makeRecord("turn", "t-run", values.Map{
		"prompt":     "Deploy release",
		"response":   "Deployed cleanly to production.",
		"pane":       paneA.Ref(),
		"turnStatus": "done",
		"createdAt":  "2026-12-18T12:05:00Z",
		"startedAt":  "2026-12-18T12:05:00Z",
		"endedAt":    "2026-12-18T12:08:00Z",
	})
	reader.records[tFinished.Ref()] = tFinished
	reader.byKind[turnKind] = []values.Record{tOldDone, tFinished}
	reader.add(doc)
	reader.link(tFinished.Ref(), "spawnedBy", doc)
	reader.rev++

	gotDone, err := svc.QueryTurns(QueryFilterSpec{GroupByPane: true, DedupeTurns: true})
	if err != nil {
		t.Fatalf("QueryTurns finished: %v", err)
	}
	assertTurnIDs(t, gotDone, "t-run")
	if status := gotDone.Items()[0].Field("turnStatus").DisplayText(); status != "done" {
		t.Fatalf("finished winner turnStatus = %q, want done", status)
	}
	dots := values.RecordTurnDots(gotDone.Items()[0])
	if len(dots) != 1 || dots[0].Title != "Release Checklist" {
		t.Fatalf("finished winner dots = %+v, want [Release Checklist]", dots)
	}
}

func TestGroupByPaneSortingModes(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	paneA := makeRecord("pane", "p-a", values.Map{"title": "Charlie"})
	paneB := makeRecord("pane", "p-b", values.Map{"title": "Alpha"})
	paneC := makeRecord("pane", "p-c", values.Map{"title": "Bravo"})
	reader.add(paneA)
	reader.add(paneB)
	reader.add(paneC)

	reader.add(makeRecord("turn", "t-charlie", values.Map{"prompt": "C", "pane": paneA.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T12:00:00Z"}))
	reader.add(makeRecord("turn", "t-alpha", values.Map{"prompt": "A", "pane": paneB.Ref(), "turnStatus": "running", "createdAt": "2026-12-18T10:00:00Z"}))
	reader.add(makeRecord("turn", "t-bravo", values.Map{"prompt": "B", "pane": paneC.Ref(), "turnStatus": "needs_input", "createdAt": "2026-12-18T11:00:00Z"}))

	svc := NewService(reader)

	// createdAt desc (default): Charlie (12:00), Bravo (11:00), Alpha (10:00).
	got, err := svc.QueryTurns(QueryFilterSpec{GroupByPane: true, Sort: "createdAt desc"})
	if err != nil {
		t.Fatalf("createdAt desc: %v", err)
	}
	assertTurnIDs(t, got, "t-charlie", "t-bravo", "t-alpha")

	// createdAt asc: Alpha (10:00), Bravo (11:00), Charlie (12:00).
	got, err = svc.QueryTurns(QueryFilterSpec{GroupByPane: true, Sort: "createdAt asc"})
	if err != nil {
		t.Fatalf("createdAt asc: %v", err)
	}
	assertTurnIDs(t, got, "t-alpha", "t-bravo", "t-charlie")

	// paneTitle asc: Alpha, Bravo, Charlie.
	got, err = svc.QueryTurns(QueryFilterSpec{GroupByPane: true, Sort: "paneTitle asc"})
	if err != nil {
		t.Fatalf("paneTitle asc: %v", err)
	}
	assertTurnIDs(t, got, "t-alpha", "t-bravo", "t-charlie")
}

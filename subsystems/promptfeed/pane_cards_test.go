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

func TestActivePanesOnlyReturnsNonEmptyPanesSortedAndCached(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	// Give Beta a newer prompt than Alpha (even though Alpha is alphabetically first)
	// to verify sorting by last prompt (most recent to oldest).
	paneBeta := makeRecord("pane", "p-a-beta", values.Map{"title": "Beta"})
	paneEmpty := makeRecord("pane", "p-empty", values.Map{"title": "Empty"})
	paneAlpha := makeRecord("pane", "p-z-alpha", values.Map{"title": "Alpha"})
	paneArchived := makeRecord("pane", "p-arch", values.Map{"title": "ArchivedOnly"})
	reader.add(paneBeta)
	reader.add(paneEmpty)
	reader.add(paneAlpha)
	reader.add(paneArchived)

	reader.add(makeRecord("turn", "ta1", values.Map{"prompt": "A1", "pane": paneAlpha.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T10:00:00Z"}))
	reader.add(makeRecord("turn", "ta2", values.Map{"prompt": "A2", "pane": paneAlpha.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T11:00:00Z"}))
	reader.add(makeRecord("turn", "tb1", values.Map{"prompt": "B1", "pane": paneBeta.Ref(), "turnStatus": "running", "createdAt": "2026-12-18T12:00:00Z"}))
	reader.add(makeRecord("turn", "tarch", values.Map{"prompt": "Old", "pane": paneArchived.Ref(), "archiveStatus": "archived", "createdAt": "2026-12-18T15:00:00Z"}))
	reader.add(makeRecord("turn", "tnopane", values.Map{"prompt": "Orphan", "createdAt": "2026-12-18T16:00:00Z"}))

	svc := NewService(reader)

	got, err := svc.ActivePanes()
	if err != nil {
		t.Fatalf("ActivePanes: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ActivePanes len = %d, want 2: %+v", len(got), got)
	}
	if got[0].Ref().ID != "p-a-beta" || got[0].Field("title").DisplayText() != "Beta" || values.Args(got[0].Raw()).Int("turnCount", 0) != 1 {
		t.Errorf("got[0] = (id=%s, title=%q, turnCount=%d), want (p-a-beta, Beta, 1)",
			got[0].Ref().ID, got[0].Field("title").DisplayText(), values.Args(got[0].Raw()).Int("turnCount", 0))
	}
	if got[1].Ref().ID != "p-z-alpha" || got[1].Field("title").DisplayText() != "Alpha" || values.Args(got[1].Raw()).Int("turnCount", 0) != 2 {
		t.Errorf("got[1] = (id=%s, title=%q, turnCount=%d), want (p-z-alpha, Alpha, 2)",
			got[1].Ref().ID, got[1].Field("title").DisplayText(), values.Args(got[1].Raw()).Int("turnCount", 0))
	}

	// Second call at same rev must hit cache with zero additional turn queries.
	hitsBefore := reader.queryHits[turnKind]
	got[0] = values.Record{} // mutate returned slice to verify clone protection
	cached, err := svc.ActivePanes()
	if err != nil {
		t.Fatalf("ActivePanes cached: %v", err)
	}
	if reader.queryHits[turnKind] != hitsBefore {
		t.Fatalf("ActivePanes re-queried store on warm cache: before=%d after=%d", hitsBefore, reader.queryHits[turnKind])
	}
	if len(cached) != 2 || cached[0].Ref().ID != "p-a-beta" || cached[1].Ref().ID != "p-z-alpha" {
		t.Fatalf("cached ActivePanes corrupted or mismatched: %+v", cached)
	}

	// Bumping rev invalidates cache and picks up newly active Empty pane at the top (newest prompt).
	reader.add(makeRecord("turn", "te1", values.Map{"prompt": "E1", "pane": paneEmpty.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T13:00:00Z"}))
	reader.rev++
	refreshed, err := svc.ActivePanes()
	if err != nil {
		t.Fatalf("ActivePanes after rev bump: %v", err)
	}
	if reader.queryHits[turnKind] != hitsBefore+1 {
		t.Fatalf("ActivePanes did not re-query after rev bump: before=%d after=%d", hitsBefore, reader.queryHits[turnKind])
	}
	if len(refreshed) != 3 {
		t.Fatalf("refreshed ActivePanes len = %d, want 3", len(refreshed))
	}
	wantTitles := []string{"Empty", "Beta", "Alpha"}
	wantCounts := []int{1, 1, 2}
	for i := range wantTitles {
		if title := refreshed[i].Field("title").DisplayText(); title != wantTitles[i] {
			t.Errorf("refreshed[%d].title = %q, want %q", i, title, wantTitles[i])
		}
		if cnt := values.Args(refreshed[i].Raw()).Int("turnCount", 0); cnt != wantCounts[i] {
			t.Errorf("refreshed[%d].turnCount = %d, want %d", i, cnt, wantCounts[i])
		}
	}
}

package promptfeed

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

type edgeStubReader struct {
	*stubReader
	edges map[values.Ref][]values.RelativeRelation
}

func newEdgeStubReader() *edgeStubReader {
	return &edgeStubReader{
		stubReader: newStubReader(),
		edges:      map[values.Ref][]values.RelativeRelation{},
	}
}

func (r *edgeStubReader) addEdge(from, to values.Ref, kind string) {
	r.edges[from] = append(r.edges[from], values.RelativeRelation{Target: to, Kind: kind})
	r.edges[to] = append(r.edges[to], values.RelativeRelation{Target: from, Kind: kind})
}

func (r *edgeStubReader) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	return slices.Clone(r.edges[ref]), nil
}

func TestActiveRootTasksRollsUpSubtasksExcludesEmptyAndCaches(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	rootZeta := makeRecord("task", "t-root-z", values.Map{"title": "Zeta Project"})
	subZeta := makeRecord("task", "t-sub-z", values.Map{"title": "Sub Zeta", "parent": rootZeta.Ref()})
	grandZeta := makeRecord("task", "t-grand-z", values.Map{"title": "Grand Zeta", "parent": subZeta.Ref()})

	rootAlpha := makeRecord("task", "t-root-a", values.Map{"title": "Alpha Project"})
	subAlpha := makeRecord("task", "t-sub-a", values.Map{"title": "Sub Alpha", "parent": rootAlpha.Ref()})

	emptyRoot := makeRecord("task", "t-empty", values.Map{"title": "Empty Project"})
	archivedRoot := makeRecord("task", "t-arch", values.Map{"title": "Archived Project", "archiveStatus": "archived"})

	paneAlpha := makeRecord("pane", "p-alpha", values.Map{"title": "Alpha Pane", "task": subAlpha.Ref()})
	paneZeta := makeRecord("pane", "p-zeta", values.Map{"title": "Zeta Pane"})

	turnZeta := makeRecord("turn", "turn-z", values.Map{
		"title":      "Grandchild turn",
		"task":       grandZeta.Ref(),
		"pane":       paneZeta.Ref(),
		"turnStatus": "done",
	})
	turnAlphaViaPane := makeRecord("turn", "turn-a", values.Map{
		"title":      "Pane-linked turn",
		"pane":       paneAlpha.Ref(),
		"turnStatus": "running",
	})
	turnOnArchivedTask := makeRecord("turn", "turn-arch", values.Map{
		"title":      "Archived task turn",
		"task":       archivedRoot.Ref(),
		"turnStatus": "done",
	})

	for _, rec := range []values.Record{
		rootZeta, subZeta, grandZeta, rootAlpha, subAlpha, emptyRoot, archivedRoot,
		paneAlpha, paneZeta, turnZeta, turnAlphaViaPane, turnOnArchivedTask,
	} {
		reader.add(rec)
	}

	svc := NewService(reader)
	got, err := svc.ActiveRootTasks()
	if err != nil {
		t.Fatalf("ActiveRootTasks: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ActiveRootTasks len = %d, want 2: %+v", len(got), got)
	}
	if got[0].Ref().ID != "t-root-a" || fieldText(got[0], "title") != "Alpha Project" {
		t.Errorf("got[0] = %s (%q), want t-root-a (Alpha Project)", got[0].Ref().ID, fieldText(got[0], "title"))
	}
	if got[1].Ref().ID != "t-root-z" || fieldText(got[1], "title") != "Zeta Project" {
		t.Errorf("got[1] = %s (%q), want t-root-z (Zeta Project)", got[1].Ref().ID, fieldText(got[1], "title"))
	}

	// Warm cache avoids re-querying turns on same rev.
	hitsBefore := reader.queryHits[turnKind]
	cached, err := svc.ActiveRootTasks()
	if err != nil {
		t.Fatalf("ActiveRootTasks cached: %v", err)
	}
	if reader.queryHits[turnKind] != hitsBefore || len(cached) != 2 {
		t.Errorf("expected cache hit (hits %d -> %d, len=%d)", hitsBefore, reader.queryHits[turnKind], len(cached))
	}

	// Rev bump invalidates cache and picks up newly active root task.
	reader.add(makeRecord("turn", "turn-empty", values.Map{"title": "Now active", "task": emptyRoot.Ref(), "turnStatus": "done"}))
	reader.rev++
	refreshed, err := svc.ActiveRootTasks()
	if err != nil {
		t.Fatalf("ActiveRootTasks refreshed: %v", err)
	}
	if len(refreshed) != 3 {
		t.Fatalf("refreshed ActiveRootTasks len = %d, want 3", len(refreshed))
	}

	// Cycle guard: cyclic task parent chain terminates cleanly.
	cycA := makeRecord("task", "t-cyc-a", values.Map{"title": "Cycle A", "parent": values.Ref{Kind: "task", ID: "t-cyc-b"}})
	cycB := makeRecord("task", "t-cyc-b", values.Map{"title": "Cycle B", "parent": values.Ref{Kind: "task", ID: "t-cyc-a"}})
	reader.add(cycA)
	reader.add(cycB)
	cache := newPaneTitleCache()
	if root := cache.resolveRootTaskID(reader, "t-cyc-a"); root == "" {
		t.Errorf("expected non-empty root for cyclic task chain")
	}
}

func TestActiveTagsIncludesTurnAndPaneTagsExcludesUnused(t *testing.T) {
	t.Parallel()

	// 1. relationEdgeReader path + QueryTurns tag filtering on pane-tagged turns.
	edgeReader := newEdgeStubReader()
	tagTurn := makeRecord("tag", "tag-turn", values.Map{"title": "Backend"})
	tagPane := makeRecord("tag", "tag-pane", values.Map{"title": "AlphaTag"})
	tagUnused := makeRecord("tag", "tag-unused", values.Map{"title": "Unused"})
	tagTaskOnly := makeRecord("tag", "tag-task", values.Map{"title": "TaskOnly"})
	tagArchived := makeRecord("tag", "tag-arch", values.Map{"title": "Archived", "archiveStatus": "archived"})
	pane1 := makeRecord("pane", "p1", values.Map{"title": "Pane 1"})
	pane2 := makeRecord("pane", "p2", values.Map{"title": "Pane 2"})
	turn1 := makeRecord("turn", "t1", values.Map{"title": "T1", "pane": pane1.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T10:00:00Z"})
	turn2 := makeRecord("turn", "t2", values.Map{"title": "T2", "pane": pane2.Ref(), "turnStatus": "done", "createdAt": "2026-12-18T11:00:00Z"})
	task1 := makeRecord("task", "tk1", values.Map{"title": "Task 1"})

	for _, rec := range []values.Record{tagTurn, tagPane, tagUnused, tagTaskOnly, tagArchived, pane1, pane2, turn1, turn2, task1} {
		edgeReader.add(rec)
	}
	edgeReader.addEdge(tagTurn.Ref(), turn1.Ref(), "tag")
	edgeReader.addEdge(tagPane.Ref(), pane2.Ref(), "tag")
	edgeReader.addEdge(tagTaskOnly.Ref(), task1.Ref(), "tag")
	edgeReader.addEdge(tagArchived.Ref(), turn1.Ref(), "tag")

	svc := NewService(edgeReader)
	tags, err := svc.ActiveTags()
	if err != nil {
		t.Fatalf("ActiveTags (edgeReader): %v", err)
	}
	if len(tags) != 2 {
		t.Fatalf("ActiveTags len = %d, want 2: %+v", len(tags), tags)
	}
	if tags[0].Ref().ID != "tag-pane" || tags[1].Ref().ID != "tag-turn" {
		t.Errorf("ActiveTags order = [%s, %s], want [tag-pane, tag-turn]", tags[0].Ref().ID, tags[1].Ref().ID)
	}

	// Filtering turns by a tag attached to a pane matches that pane's turns!
	gotPaneTagged, err := svc.QueryTurns(QueryFilterSpec{Tags: []string{"AlphaTag"}})
	if err != nil {
		t.Fatalf("QueryTurns pane-tagged (edgeReader): %v", err)
	}
	assertTurnIDs(t, gotPaneTagged, "t2")

	// 2. Fallback stubReader path (Related(tag, turnKind) + Related(tag, paneKind)) and matchesTags.
	stub := newStubReader()
	for _, rec := range []values.Record{tagTurn, tagPane, tagUnused, pane1, pane2, turn1, turn2} {
		stub.add(rec)
	}
	stub.link(tagTurn.Ref(), turnKind, turn1)
	stub.link(tagPane.Ref(), paneKind, pane2)
	stub.link(pane2.Ref(), tagKind, tagPane)

	svcStub := NewService(stub)
	stubTags, err := svcStub.ActiveTags()
	if err != nil {
		t.Fatalf("ActiveTags (stub): %v", err)
	}
	if len(stubTags) != 2 || stubTags[0].Ref().ID != "tag-pane" || stubTags[1].Ref().ID != "tag-turn" {
		t.Fatalf("ActiveTags (stub) = %+v, want [tag-pane, tag-turn]", stubTags)
	}
	gotStubPaneTagged, err := svcStub.QueryTurns(QueryFilterSpec{Tags: []string{"AlphaTag"}})
	if err != nil {
		t.Fatalf("QueryTurns pane-tagged (stub): %v", err)
	}
	assertTurnIDs(t, gotStubPaneTagged, "t2")
}

func TestActiveHarnessesAndStatuses(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	reader.add(makeRecord("harness", "claude-fable", values.Map{"label": "Claude Fable"}))
	reader.add(makeRecord("harness", "unused-harness", values.Map{"label": "Unused Harness"}))

	reader.add(makeRecord("turn", "t1", values.Map{"harness": "codex-sol", "turnStatus": "interrupted"}))
	reader.add(makeRecord("turn", "t2", values.Map{"harness": "claude-fable", "turnStatus": "done"}))
	reader.add(makeRecord("turn", "t3", values.Map{"harness": "claude-fable", "turnStatus": "running"}))
	reader.add(makeRecord("turn", "t4", values.Map{"harness": "archived-h", "turnStatus": "needs_input", "archiveStatus": "archived"}))

	svc := NewService(reader)

	harnesses, err := svc.ActiveHarnesses()
	if err != nil {
		t.Fatalf("ActiveHarnesses: %v", err)
	}
	if len(harnesses) != 2 {
		t.Fatalf("ActiveHarnesses len = %d, want 2: %+v", len(harnesses), harnesses)
	}
	if harnesses[0].Ref().ID != "claude-fable" || fieldText(harnesses[0], "title") != "Claude Fable" {
		t.Errorf("harnesses[0] = %s (%q), want claude-fable (Claude Fable)", harnesses[0].Ref().ID, fieldText(harnesses[0], "title"))
	}
	if harnesses[1].Ref().ID != "codex-sol" || fieldText(harnesses[1], "title") != "codex-sol" {
		t.Errorf("harnesses[1] = %s (%q), want codex-sol (codex-sol)", harnesses[1].Ref().ID, fieldText(harnesses[1], "title"))
	}

	statuses, err := svc.ActiveStatuses()
	if err != nil {
		t.Fatalf("ActiveStatuses: %v", err)
	}
	if len(statuses) != 3 {
		t.Fatalf("ActiveStatuses len = %d, want 3: %+v", len(statuses), statuses)
	}
	wantIDs := []string{"running", "done", "interrupted"}
	wantLabels := []string{"Running", "Done", "Interrupted"}
	for i := range wantIDs {
		if statuses[i].Ref().ID != wantIDs[i] || fieldText(statuses[i], "title") != wantLabels[i] {
			t.Errorf("statuses[%d] = %s (%q), want %s (%q)", i, statuses[i].Ref().ID, fieldText(statuses[i], "title"), wantIDs[i], wantLabels[i])
		}
	}
}

func TestMatchesTaskFilterMatchesSubtasksViaRootTaskID(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	root := makeRecord("task", "root-1", values.Map{"title": "Root"})
	sub := makeRecord("task", "sub-1", values.Map{"title": "Sub", "parent": root.Ref()})
	grand := makeRecord("task", "grand-1", values.Map{"title": "Grand", "parent": sub.Ref()})
	otherRoot := makeRecord("task", "root-2", values.Map{"title": "Other"})
	paneOnSub := makeRecord("pane", "p-sub", values.Map{"title": "Pane on Sub", "task": sub.Ref()})

	tRoot := makeRecord("turn", "t-root", values.Map{"task": root.Ref(), "createdAt": "2026-12-18T12:00:00Z"})
	tGrand := makeRecord("turn", "t-grand", values.Map{"task": grand.Ref(), "createdAt": "2026-12-18T11:00:00Z"})
	tPaneSub := makeRecord("turn", "t-pane-sub", values.Map{"pane": paneOnSub.Ref(), "createdAt": "2026-12-18T10:00:00Z"})
	tOther := makeRecord("turn", "t-other", values.Map{"task": otherRoot.Ref(), "createdAt": "2026-12-18T09:00:00Z"})

	for _, rec := range []values.Record{root, sub, grand, otherRoot, paneOnSub, tRoot, tGrand, tPaneSub, tOther} {
		reader.add(rec)
	}

	svc := NewService(reader)
	got, err := svc.QueryTurns(QueryFilterSpec{Tasks: []string{"root-1"}})
	if err != nil {
		t.Fatalf("QueryTurns by root task: %v", err)
	}
	assertTurnIDs(t, got, "t-root", "t-grand", "t-pane-sub")
}

func TestDotsPropagateReadStateFromTurnReadDotsAndCandidateReadStatus(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	docReadByTurn := makeRecord("document", "d-1", values.Map{"title": "Spec"})
	docReadBySelf := makeRecord("document", "d-2", values.Map{"title": "Notes", "readStatus": "read"})
	docUnread := makeRecord("document", "d-3", values.Map{"title": "Draft"})
	turn := makeRecord("turn", "t-read-dots", values.Map{
		"title":      "Check read dots",
		"turnStatus": "done",
		"readDots":   []string{"document:d-1"},
	})
	for _, rec := range []values.Record{docReadByTurn, docReadBySelf, docUnread, turn} {
		reader.add(rec)
	}
	reader.link(turn.Ref(), "", docReadByTurn)
	reader.link(turn.Ref(), "", docReadBySelf)
	reader.link(turn.Ref(), "", docUnread)

	svc := NewService(reader)
	dots, err := svc.DotsForTurn(turn.Ref())
	if err != nil {
		t.Fatalf("DotsForTurn: %v", err)
	}
	byID := map[string]values.TurnDot{}
	for _, d := range dots {
		byID[d.ID] = d
	}
	if !byID["document:d-1"].Read {
		t.Errorf("expected document:d-1 to be marked Read via turn.readDots")
	}
	if !byID["document:d-2"].Read {
		t.Errorf("expected document:d-2 to be marked Read via candidate readStatus")
	}
	if byID["document:d-3"].Read {
		t.Errorf("expected document:d-3 to stay unread")
	}
}

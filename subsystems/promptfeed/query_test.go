package promptfeed

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestQueryTurnsFilteringAndSorting(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	paneA := makeRecord("pane", "p1", values.Map{"title": "Alpha Pane"})
	paneB := makeRecord("pane", "p2", values.Map{"title": "Beta Pane"})
	tagUrgent := makeRecord("tag", "tag-1", values.Map{"title": "Urgent"})
	tagDocs := makeRecord("tag", "tag-2", values.Map{"title": "Docs"})
	reader.add(paneA)
	reader.add(paneB)
	reader.add(tagUrgent)
	reader.add(tagDocs)

	t1 := makeRecord("turn", "t1", values.Map{
		"title":      "Old setup",
		"prompt":     "Configure database",
		"response":   "Done configuring SQLite",
		"summary":    "SQLite setup",
		"pane":       paneB.Ref(),
		"harness":    "codex",
		"turnStatus": "done",
		"createdAt":  "2026-12-01T10:00:00Z",
	})
	t2 := makeRecord("turn", "t2", values.Map{
		"title":      "Prompt feed design",
		"prompt":     "Build feed query subsystem",
		"response":   "Added dots and lazy pagination",
		"summary":    "Feed subsystem",
		"pane":       paneA.Ref(),
		"harness":    "claude",
		"turnStatus": "running",
		"createdAt":  "2026-12-15T18:30:00Z",
	})
	t3 := makeRecord("turn", "t3", values.Map{
		"title":      "Need decision",
		"prompt":     "Check release notes",
		"response":   "Waiting for approval",
		"summary":    "Release check",
		"pane":       paneA.Ref(),
		"harness":    "claude",
		"turnStatus": "needs_input",
		"createdAt":  "2026-12-18T22:15:00Z",
	})
	reader.add(t1)
	reader.add(t2)
	reader.add(t3)
	reader.link(t2.Ref(), "tag", tagUrgent)
	reader.link(t3.Ref(), "tag", tagDocs)

	fixedNow := time.Date(2026, 12, 18, 23, 0, 0, 0, time.UTC)
	svc := NewService(reader).withClock(func() time.Time { return fixedNow })

	// Default sort is createdAt desc (newest first).
	got, err := svc.QueryTurns(QueryFilterSpec{})
	if err != nil {
		t.Fatalf("QueryTurns default: %v", err)
	}
	assertTurnIDs(t, got, "t3", "t2", "t1")

	// Sort ascending.
	got, err = svc.QueryTurns(QueryFilterSpec{Sort: "createdAt asc"})
	if err != nil {
		t.Fatalf("QueryTurns asc: %v", err)
	}
	assertTurnIDs(t, got, "t1", "t2", "t3")

	// Sort by turnStatus asc: done, needs_input, running.
	got, err = svc.QueryTurns(QueryFilterSpec{Sort: "turnStatus asc"})
	if err != nil {
		t.Fatalf("QueryTurns turnStatus asc: %v", err)
	}
	assertTurnIDs(t, got, "t1", "t3", "t2")

	// Sort by paneTitle asc: Alpha Pane (t3, t2) then Beta Pane (t1).
	got, err = svc.QueryTurns(QueryFilterSpec{Sort: "paneTitle asc"})
	if err != nil {
		t.Fatalf("QueryTurns paneTitle asc: %v", err)
	}
	assertTurnIDs(t, got, "t3", "t2", "t1")

	// Search matches resolved paneTitle (case-insensitive).
	got, err = svc.QueryTurns(QueryFilterSpec{Search: "beta pane"})
	if err != nil {
		t.Fatalf("QueryTurns search paneTitle: %v", err)
	}
	assertTurnIDs(t, got, "t1")

	// Search matches response text.
	got, err = svc.QueryTurns(QueryFilterSpec{Search: "LAZY PAGINATION"})
	if err != nil {
		t.Fatalf("QueryTurns search response: %v", err)
	}
	assertTurnIDs(t, got, "t2")

	// Filter by pane ID (with or without prefix), harness, and status.
	got, err = svc.QueryTurns(QueryFilterSpec{
		Panes:     []string{"pane:p1"},
		Harnesses: []string{"claude"},
		Statuses:  []string{"running"},
	})
	if err != nil {
		t.Fatalf("QueryTurns facets: %v", err)
	}
	assertTurnIDs(t, got, "t2")

	// Filter by tag title.
	got, err = svc.QueryTurns(QueryFilterSpec{Tags: []string{"urgent"}})
	if err != nil {
		t.Fatalf("QueryTurns tags title: %v", err)
	}
	assertTurnIDs(t, got, "t2")

	// Filter by tag ID.
	got, err = svc.QueryTurns(QueryFilterSpec{Tags: []string{"tag-2"}})
	if err != nil {
		t.Fatalf("QueryTurns tags id: %v", err)
	}
	assertTurnIDs(t, got, "t3")

	// Date-only ToDate must include turns through the end of that day (22:15Z on 2026-12-18).
	got, err = svc.QueryTurns(QueryFilterSpec{FromDate: "2026-12-15", ToDate: "2026-12-18"})
	if err != nil {
		t.Fatalf("QueryTurns date range: %v", err)
	}
	assertTurnIDs(t, got, "t3", "t2")

	// Relative date offset -7d from 2026-12-18T23:00Z -> >= 2026-12-11T23:00Z.
	got, err = svc.QueryTurns(QueryFilterSpec{FromDate: "-7d"})
	if err != nil {
		t.Fatalf("QueryTurns relative -7d: %v", err)
	}
	assertTurnIDs(t, got, "t3", "t2")

	// Relative keyword today -> only 2026-12-18.
	got, err = svc.QueryTurns(QueryFilterSpec{FromDate: "today", ToDate: "today"})
	if err != nil {
		t.Fatalf("QueryTurns today: %v", err)
	}
	assertTurnIDs(t, got, "t3")

	// Hydrated turnTags on returned turns.
	if tags := values.RecordTurnTags(got.Items()[0]); !slices.Equal(tags, []string{"Docs"}) {
		t.Fatalf("t3 hydrated turnTags = %v, want [Docs]", tags)
	}
}

func TestQueryTurnsFilterByTaskDirectAndPaneInherited(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	taskA := values.Ref{Kind: "task", ID: "task-alpha"}
	taskB := values.Ref{Kind: "task", ID: "task-beta"}
	paneWithTask := makeRecord("pane", "p-task", values.Map{"title": "Alpha Pane", "task": taskA})
	panePlain := makeRecord("pane", "p-plain", values.Map{"title": "Plain Pane"})
	reader.add(paneWithTask)
	reader.add(panePlain)

	tInherited := makeRecord("turn", "t-inh", values.Map{
		"title":     "Inherited from pane",
		"pane":      paneWithTask.Ref(),
		"createdAt": "2026-12-18T12:00:00Z",
	})
	tDirect := makeRecord("turn", "t-dir", values.Map{
		"title":     "Direct task on turn",
		"pane":      panePlain.Ref(),
		"task":      taskB,
		"createdAt": "2026-12-18T11:00:00Z",
	})
	tUnrelated := makeRecord("turn", "t-other", values.Map{
		"title":     "No task",
		"pane":      panePlain.Ref(),
		"createdAt": "2026-12-18T10:00:00Z",
	})
	for _, rec := range []values.Record{tInherited, tDirect, tUnrelated} {
		reader.add(rec)
	}

	svc := NewService(reader)

	// Match inherited pane.task via prefixed task ref.
	got, err := svc.QueryTurns(QueryFilterSpec{Tasks: []string{"task:task-alpha"}})
	if err != nil {
		t.Fatalf("QueryTurns task-alpha: %v", err)
	}
	assertTurnIDs(t, got, "t-inh")

	// Match direct turn.task via bare ID.
	got, err = svc.QueryTurns(QueryFilterSpec{Tasks: []string{"task-beta"}})
	if err != nil {
		t.Fatalf("QueryTurns task-beta: %v", err)
	}
	assertTurnIDs(t, got, "t-dir")

	// Match either task in slice.
	got, err = svc.QueryTurns(QueryFilterSpec{Tasks: []string{"task-alpha", "task:task-beta"}})
	if err != nil {
		t.Fatalf("QueryTurns both tasks: %v", err)
	}
	assertTurnIDs(t, got, "t-inh", "t-dir")
}

func TestQueryTurnsCachesDotIndexAcrossPage(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	pane := makeRecord("pane", "p-hist", values.Map{"title": "History Pane"})
	reader.add(pane)

	base := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("t%02d", i)
		start := base.Add(time.Duration(i) * 10 * time.Minute)
		end := start.Add(1 * time.Minute)
		turn := makeRecord("turn", id, values.Map{
			"title":      "Turn " + id,
			"pane":       pane.Ref(),
			"turnStatus": "done",
			"startedAt":  start.Format(time.RFC3339),
			"endedAt":    end.Format(time.RFC3339),
			"createdAt":  start.Format(time.RFC3339),
		})
		reader.add(turn)
		// Historical question created inside this turn's window with no spawnedBy link.
		qa := makeRecord("question", "q-"+id, values.Map{
			"prompt":    "Question " + id,
			"answer":    "Answer " + id,
			"pane":      pane.Ref(),
			"createdAt": start.Add(30 * time.Second).Format(time.RFC3339),
		})
		reader.add(qa)
	}

	svc := NewService(reader)
	page1, err := svc.QueryTurns(QueryFilterSpec{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("QueryTurns: %v", err)
	}
	if page1.Len() != 10 {
		t.Fatalf("page1 len = %d, want 10", page1.Len())
	}

	// Candidate deliverable kinds must be queried AT MOST ONCE across the entire 10-turn page.
	for _, kind := range []string{runKind, documentKind, pageKind, contextKind, decisionKind, questionKind} {
		if hits := reader.queryHits[kind]; hits != 1 {
			t.Errorf("Query(%q) called %d times for 10-turn page, want 1", kind, hits)
		}
	}

	// Each turn must receive only its own temporal-window Q&A dot.
	for _, rec := range page1.Items() {
		dots := values.RecordTurnDots(rec)
		wantID := "q-" + rec.Ref().ID
		if len(dots) != 1 || dots[0].Ref.ID != wantID {
			t.Errorf("turn %s dots = %+v, want single dot %s", rec.Ref().ID, dots, wantID)
		}
	}
}

func TestQueryTurnsLazyPerPageHydration(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	pane := makeRecord("pane", "p1", values.Map{"title": "Main Pane"})
	reader.add(pane)

	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 25; i++ {
		id := fmt.Sprintf("t%02d", i)
		turn := makeRecord("turn", id, values.Map{
			"title":     fmt.Sprintf("Turn %02d", i),
			"pane":      pane.Ref(),
			"createdAt": base.Add(time.Duration(i) * time.Hour).Format(time.RFC3339),
		})
		reader.add(turn)
		doc := makeRecord("document", "doc-"+id, values.Map{"title": "Doc " + id, "filePath": "/tmp/" + id + ".md"})
		reader.add(doc)
		reader.link(turn.Ref(), "spawnedBy", doc)
	}

	svc := NewService(reader)
	page1, err := svc.QueryTurns(QueryFilterSpec{Page: 1})
	if err != nil {
		t.Fatalf("QueryTurns page 1: %v", err)
	}
	if page1.PageNumber() != 1 || page1.PageSize() != 10 || page1.TotalItems() != 25 || page1.TotalPages() != 3 {
		t.Fatalf("unexpected pagination: page=%d size=%d total=%d pages=%d",
			page1.PageNumber(), page1.PageSize(), page1.TotalItems(), page1.TotalPages())
	}
	if !page1.HasNext() || page1.HasPrev() {
		t.Fatalf("unexpected nav flags: hasNext=%v hasPrev=%v", page1.HasNext(), page1.HasPrev())
	}
	if page1.Len() != 10 {
		t.Fatalf("page 1 len = %d, want 10", page1.Len())
	}

	// Only turns t25..t16 (page 1) should have had Related called for dot hydration.
	for i := 1; i <= 15; i++ {
		ref := values.Ref{Kind: "turn", ID: fmt.Sprintf("t%02d", i)}
		if hits := reader.relatedHits[ref]; hits != 0 {
			t.Errorf("turn %s is not on page 1, expected 0 Related calls, got %d", ref, hits)
		}
	}
	for _, rec := range page1.Items() {
		if got := rec.Field(values.TurnPaneTitleField).DisplayText(); got != "Main Pane" {
			t.Errorf("turn %s paneTitle = %q, want Main Pane", rec.Ref(), got)
		}
		if dots := values.RecordTurnDots(rec); len(dots) != 1 {
			t.Errorf("turn %s expected 1 hydrated dot, got %d", rec.Ref(), len(dots))
		}
	}
}

type archivedPaneReader struct {
	*stubReader
	archived        map[values.Ref]values.Record
	archivedQueries int
}

func (r *archivedPaneReader) Load(ref values.Ref) (values.Record, error) {
	if _, hidden := r.archived[ref]; hidden {
		return values.Record{}, nil
	}
	return r.stubReader.Load(ref)
}

func (r *archivedPaneReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	set, err := r.stubReader.Query(spec)
	if err != nil {
		return set, err
	}
	if spec.Kind != paneKind {
		return set, nil
	}
	items := set.Items()
	if spec.IncludeArchived {
		r.archivedQueries++
		for _, rec := range r.archived {
			items = append(items, rec)
		}
	}
	return values.NewRecordSet(items, r), nil
}

func TestQueryTurnsArchivedPaneTitleFallbackAndNoiseSummary(t *testing.T) {
	t.Parallel()

	base := newStubReader()
	archivedPane := makeRecord("pane", "arch12345678", values.Map{"title": "Archived Architect", "archiveStatus": "archived"})
	reader := &archivedPaneReader{
		stubReader: base,
		archived:   map[values.Ref]values.Record{archivedPane.Ref(): archivedPane},
	}

	tArchived1 := makeRecord("turn", "t-arch-1", values.Map{
		"prompt":    "Historical task 1",
		"summary":   "NO_TOOL_CALL",
		"pane":      archivedPane.Ref(),
		"harness":   "claude-fable",
		"createdAt": "2026-12-18T12:00:00Z",
	})
	tArchived2 := makeRecord("turn", "t-arch-2", values.Map{
		"prompt":    "Historical task 2",
		"summary":   "  no_tool_call  ",
		"pane":      archivedPane.Ref(),
		"harness":   "claude-fable",
		"createdAt": "2026-12-18T11:00:00Z",
	})
	tMissingWithHarness := makeRecord("turn", "t-miss-h", values.Map{
		"prompt":    "Snapshot turn with harness",
		"summary":   "Real summary",
		"pane":      values.Ref{Kind: "pane", ID: "abcdef123456"},
		"harness":   "codex-sol",
		"createdAt": "2026-12-18T10:00:00Z",
	})
	tMissingNoHarness := makeRecord("turn", "t-miss-n", values.Map{
		"prompt":    "Snapshot turn without harness",
		"summary":   "Another summary",
		"pane":      values.Ref{Kind: "pane", ID: "987654fedcba"},
		"createdAt": "2026-12-18T09:00:00Z",
	})
	for _, rec := range []values.Record{tArchived1, tArchived2, tMissingWithHarness, tMissingNoHarness} {
		base.add(rec)
	}

	svc := NewService(reader)

	// Searching for NO_TOOL_CALL must not match noise summaries.
	noiseRes, err := svc.QueryTurns(QueryFilterSpec{Search: "NO_TOOL_CALL"})
	if err != nil {
		t.Fatalf("QueryTurns noise search: %v", err)
	}
	if noiseRes.Len() != 0 {
		t.Fatalf("NO_TOOL_CALL search matched %d turns, want 0", noiseRes.Len())
	}

	// Reset archived query counter and run a full QueryTurns pass.
	reader.archivedQueries = 0
	got, err := svc.QueryTurns(QueryFilterSpec{})
	if err != nil {
		t.Fatalf("QueryTurns: %v", err)
	}
	if reader.archivedQueries != 1 {
		t.Fatalf("expected archived pane Query to be cached once per QueryTurns, got %d", reader.archivedQueries)
	}

	byID := map[string]values.Record{}
	for _, rec := range got.Items() {
		byID[rec.Ref().ID] = rec
	}

	if title := byID["t-arch-1"].Field(values.TurnPaneTitleField).DisplayText(); title != "Archived Architect" {
		t.Errorf("archived pane title = %q, want Archived Architect", title)
	}
	if summary := byID["t-arch-1"].Field("summary").DisplayText(); summary != "" {
		t.Errorf("NO_TOOL_CALL summary was not stripped: %q", summary)
	}
	if summary := byID["t-arch-2"].Field("summary").DisplayText(); summary != "" {
		t.Errorf("lowercase no_tool_call summary was not stripped: %q", summary)
	}
	if title := byID["t-miss-h"].Field(values.TurnPaneTitleField).DisplayText(); title != "codex-sol · abcdef" {
		t.Errorf("missing pane with harness title = %q, want %q", title, "codex-sol · abcdef")
	}
	if title := byID["t-miss-n"].Field(values.TurnPaneTitleField).DisplayText(); title != "Pane 987654" {
		t.Errorf("missing pane without harness title = %q, want %q", title, "Pane 987654")
	}
	if summary := byID["t-miss-h"].Field("summary").DisplayText(); summary != "Real summary" {
		t.Errorf("real summary altered: %q", summary)
	}
}

func assertTurnIDs(t *testing.T, set values.RecordSet, want ...string) {
	t.Helper()
	items := set.Items()
	if len(items) != len(want) {
		got := make([]string, len(items))
		for i, r := range items {
			got[i] = r.Ref().ID
		}
		t.Fatalf("got turns %v, want %v", got, want)
	}
	for i, w := range want {
		if items[i].Ref().ID != w {
			t.Fatalf("turn[%d] = %s, want %s", i, items[i].Ref().ID, w)
		}
	}
}

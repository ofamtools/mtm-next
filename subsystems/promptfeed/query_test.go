package promptfeed

import (
	"fmt"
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

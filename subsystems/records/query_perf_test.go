package records

import (
	"fmt"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestRefinedQueryCachePaginationAndInvalidation(t *testing.T) {
	t.Parallel()

	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	recs := New(store)
	const (
		total    = 60
		active   = total * 3 / 4 // 45 active tasks -> 4 pages of 12 (12, 12, 12, 9)
		pageSize = 12
	)
	for i := range total {
		status := "active"
		if i%4 == 0 {
			status = "paused"
		}
		if _, err := recs.Create("task", values.Map{
			"title":      fmt.Sprintf("Task %03d", total-i),
			"workStatus": status,
		}); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	filter := values.FilterSpec{Query: "workStatus:active"}
	baseSpec := values.QuerySpec{
		Kind:   "task",
		Filter: &filter,
		SortBy: "title",
	}

	// Ground truth unpaged result (60 * 3/4 = 45 active tasks sorted by title).
	unpaged, err := recs.Query(baseSpec)
	if err != nil {
		t.Fatalf("unpaged query: %v", err)
	}
	if unpaged.Len() != active {
		t.Fatalf("unpaged len=%d, want %d", unpaged.Len(), active)
	}

	// Page 1 -> cache miss (1 miss, 0 hits).
	p1Spec := baseSpec
	p1Spec.Page = values.NewPagination(1, pageSize)
	p1, err := recs.Query(p1Spec)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if hits, misses := recs.engine.queryCache.stats(); hits != 0 || misses != 1 {
		t.Fatalf("after page 1: hits=%d misses=%d, want 0 and 1", hits, misses)
	}
	if !p1.IsPaged() || p1.TotalItems() != active || p1.Len() != pageSize {
		t.Fatalf("page 1 metadata mismatch: paged=%v total=%d len=%d", p1.IsPaged(), p1.TotalItems(), p1.Len())
	}

	// Page 1 -> Page 2 -> Page 3 -> Page 2 must all hit the refined-query cache.
	p2, err := p1.NextPage()
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	p3, err := p2.NextPage()
	if err != nil {
		t.Fatalf("page 3: %v", err)
	}
	p2Back, err := p3.PrevPage()
	if err != nil {
		t.Fatalf("page 2 back: %v", err)
	}
	if hits, misses := recs.engine.queryCache.stats(); hits != 3 || misses != 1 {
		t.Fatalf("after page flips: hits=%d misses=%d, want 3 and 1", hits, misses)
	}

	wantSlice := unpaged.Items()
	for idx, tc := range []struct {
		name  string
		set   values.RecordSet
		start int
		end   int
	}{
		{"page 1", p1, 0, pageSize},
		{"page 2", p2, pageSize, 2 * pageSize},
		{"page 3", p3, 2 * pageSize, 3 * pageSize},
		{"page 2 back", p2Back, pageSize, 2 * pageSize},
	} {
		got := tc.set.Items()
		want := wantSlice[tc.start:tc.end]
		if len(got) != len(want) {
			t.Fatalf("%s (#%d) len=%d, want %d", tc.name, idx, len(got), len(want))
		}
		for i := range want {
			if got[i].Ref() != want[i].Ref() {
				t.Fatalf("%s idx=%d got %s, want %s", tc.name, i, got[i].Ref(), want[i].Ref())
			}
		}
	}

	// Mutating a record bumps store revision and invalidates the cache so fresh data appears.
	target, _ := p2.First()
	if _, err := target.Set("title", "Task 999 mutated"); err != nil {
		t.Fatalf("patch %s: %v", target.Ref(), err)
	}
	p2Fresh, err := p1.NextPage()
	if err != nil {
		t.Fatalf("page 2 after mutation: %v", err)
	}
	if hits, misses := recs.engine.queryCache.stats(); hits != 3 || misses != 2 {
		t.Fatalf("after mutation: hits=%d misses=%d, want 3 and 2", hits, misses)
	}
	if first, _ := p2Fresh.First(); first.Ref() == target.Ref() {
		t.Fatalf("stale cached page returned mutated record %s in old sort position", target.Ref())
	}
	lastPage, err := p2Fresh.LastPage()
	if err != nil {
		t.Fatalf("last page: %v", err)
	}
	if last, _ := lastPage.At(lastPage.Len() - 1); last.Ref() != target.Ref() || last.Title() != "Task 999 mutated" {
		t.Fatalf("mutated record not at end after re-sort: got %s (%q)", last.Ref(), last.Title())
	}
}

func TestRefinedQueryCacheTracksLinkedKinds(t *testing.T) {
	t.Parallel()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	create := func(kind, title string) *data.Record {
		t.Helper()
		record, _, err := store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": title}}, DefaultActor)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	task, context := create("task", "Root"), create("context", "Before")
	recs := New(store)
	spec := values.QuerySpec{Kind: "task", Hops: []string{"evidence"}, Page: values.NewPagination(1, 5)}
	query := func(wantTitle string, hits, misses int64) {
		t.Helper()
		got, err := recs.Query(spec)
		if err != nil {
			t.Fatal(err)
		}
		row, _ := got.First()
		if wantTitle == "" && !got.Empty() || wantTitle != "" && row.Title() != wantTitle {
			t.Fatalf("linked query returned %+v, want %q", got.Items(), wantTitle)
		}
		if h, m := recs.engine.queryCache.stats(); h != hits || m != misses {
			t.Fatalf("cache hits/misses = %d/%d, want %d/%d", h, m, hits, misses)
		}
	}
	query("", 0, 1)
	link, _, err := store.Relate(data.RelateInput{From: task.Ref(), Kind: "evidence", To: context.Ref()}, DefaultActor)
	if err != nil {
		t.Fatal(err)
	}
	query("Before", 0, 2)
	create("note", "Unrelated")
	query("Before", 1, 2)
	if _, _, err := store.Patch(data.PatchInput{Ref: context.Ref(), Fields: map[string]any{"title": "After"}}, DefaultActor); err != nil {
		t.Fatal(err)
	}
	query("After", 1, 3)
	if _, err := store.Unrelate(link.From, link.Kind, link.To, DefaultActor); err != nil {
		t.Fatal(err)
	}
	query("", 1, 4)
}

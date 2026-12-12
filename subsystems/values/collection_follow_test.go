package values

import (
	"fmt"
	"slices"
	"testing"
)

type followTestReader struct {
	rev     int64
	records map[string][]Record
}

func (r *followTestReader) Load(ref Ref) (Record, error) {
	for _, list := range r.records {
		for _, rec := range list {
			if rec.Ref() == ref {
				return rec, nil
			}
		}
	}
	return Record{}, fmt.Errorf("not found: %s", ref)
}

func (r *followTestReader) Query(spec QuerySpec) (RecordSet, error) {
	return NewRecordSet(r.records[spec.Kind], r), nil
}

func (r *followTestReader) Related(Ref, string) ([]Record, error) { return nil, nil }
func (r *followTestReader) Schema(string) (Schema, bool)          { return Schema{}, false }
func (r *followTestReader) Rev() int64                            { return r.rev }

func TestFollowerCachesScopedNavWithoutScopeFromAndBoundsCapacity(t *testing.T) {
	t.Parallel()
	reader := &followTestReader{
		rev: 1,
		records: map[string][]Record{
			"context": {
				NewRecord(Ref{Kind: "context", ID: "c1"}, Schema{}, Map{"title": "Alpha keep", "group": "g1"}, nil, nil),
				NewRecord(Ref{Kind: "context", ID: "c2"}, Schema{}, Map{"title": "Zeta keep", "group": "g2"}, nil, nil),
				NewRecord(Ref{Kind: "context", ID: "c3"}, Schema{}, Map{"title": "Drop"}, nil, nil),
			},
			"task": {
				NewRecord(Ref{Kind: "task", ID: "t1"}, Schema{}, Map{"title": "Task one"}, nil, nil),
			},
		},
	}

	nouns := make([]Record, 0, maxScopedNavs+4)
	nouns = append(nouns,
		NewRecord(Ref{Kind: "noun", ID: "context"}, Schema{}, Map{"name": "context", "kind": "context"}, reader, nil),
		NewRecord(Ref{Kind: "noun", ID: "task"}, Schema{}, Map{"name": "task", "kind": "task"}, reader, nil),
	)
	for i := range maxScopedNavs + 2 {
		kind := fmt.Sprintf("extra_%02d", i)
		nouns = append(nouns, NewRecord(Ref{Kind: "noun", ID: kind}, Schema{}, Map{"name": kind, "kind": kind}, reader, nil))
	}

	follower := NewRegion(RegionSpec{
		ID:      "preview",
		Title:   "Preview",
		Kind:    RegionList,
		Follows: "nouns",
		Source:  SourceConfig{From: SourceQuery},
	})
	var err error
	follower, err = follower.followCollection(nouns[0], Route{View: "explorer"}, reader, reader.Rev())
	if err != nil {
		t.Fatal(err)
	}
	follower.nav = follower.nav.
		WithFilter(FilterSpec{Query: "keep"}).
		SortBy("title", true).
		GroupBy("group")
	follower.nav.hiddenColumns = []string{"kind"}

	// Switch to task, then back to context -> filter, sort, group, hidden columns restored.
	follower, err = follower.followCollection(nouns[1], Route{View: "explorer"}, reader, reader.Rev())
	if err != nil {
		t.Fatal(err)
	}
	follower, err = follower.followCollection(nouns[0], Route{View: "explorer"}, reader, reader.Rev())
	if err != nil {
		t.Fatal(err)
	}
	if follower.nav.Filter().Query != "keep" || follower.nav.GroupField() != "group" ||
		!slices.Equal(follower.nav.HiddenColumns(), []string{"kind"}) ||
		len(follower.nav.SortRules()) != 1 || !follower.nav.SortRules()[0].Desc {
		t.Fatalf("restored nav lost query state: filter=%+v sort=%+v group=%q hidden=%v",
			follower.nav.Filter(), follower.nav.SortRules(), follower.nav.GroupField(), follower.nav.HiddenColumns())
	}

	// Visit more than maxScopedNavs nouns and confirm cache remains bounded.
	for i := 2; i < len(nouns); i++ {
		follower, err = follower.followCollection(nouns[i], Route{View: "explorer"}, reader, reader.Rev())
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(follower.scopedNav) > maxScopedNavs {
		t.Fatalf("scopedNav len = %d, want <= %d", len(follower.scopedNav), maxScopedNavs)
	}
}

func TestScreenTabForRouteMatchesByRouteKey(t *testing.T) {
	t.Parallel()
	tasks := NewPage(PageSpec{ID: "outline", Route: Route{View: "outline", Params: Map{"kind": "task"}}})
	explorer := NewPage(PageSpec{ID: "explorer", Route: Route{View: "explorer"}})
	screen := NewScreen(tasks, "default", Size{Width: 80, Height: 24}).OpenTab(explorer)

	if got, ok := screen.TabForRoute(Route{View: "outline", Params: Map{"kind": "task"}}); !ok || got.ID() != "outline" {
		t.Fatalf("TabForRoute(outline:task) = (%q, %t), want (outline, true)", got.ID(), ok)
	}
	if _, ok := screen.TabForRoute(Route{View: "index", Params: Map{"kind": "task"}}); ok {
		t.Fatal("TabForRoute(index:task) unexpectedly matched outline:task")
	}
	if _, ok := screen.TabForRoute(Route{}); ok {
		t.Fatal("TabForRoute(empty) unexpectedly matched")
	}
}

type queryDeltaTestReader struct {
	followTestReader
	queries  int
	changed  string
	complete bool
}

func (r *queryDeltaTestReader) Query(spec QuerySpec) (RecordSet, error) {
	r.queries++
	return r.followTestReader.Query(spec)
}

func (r *queryDeltaTestReader) QueryChangeRevision() (int64, int64, bool) {
	return r.rev, 0, true
}

func (r *queryDeltaTestReader) QueryKindsUnchanged(since, through int64, kinds []string) bool {
	return r.complete && since+1 == through && !slices.Contains(kinds, r.changed)
}

func TestQueryFollowerUsesTargetedDeltaAndFallsBackWhenUncertain(t *testing.T) {
	t.Parallel()
	reader := &queryDeltaTestReader{complete: true, followTestReader: followTestReader{
		rev: 1,
		records: map[string][]Record{
			"context": {NewRecord(Ref{Kind: "context", ID: "c1"}, Schema{}, Map{"title": "Keep"}, nil, nil)},
		},
	}}
	noun := NewRecord(Ref{Kind: "noun", ID: "context"}, Schema{}, Map{"name": "context"}, nil, nil)
	source := NewRegion(RegionSpec{ID: "nouns", Nav: NewNav("Nouns", NewRecordSet([]Record{noun}, reader))})
	follower := NewRegion(RegionSpec{ID: "preview", Follows: "nouns", Source: SourceConfig{From: SourceQuery}})
	page := NewPage(PageSpec{ID: "explorer", Route: Route{View: "explorer"}, Reader: reader, Regions: []Region{source, follower}})
	page, err := page.SyncCollections()
	if err != nil {
		t.Fatal(err)
	}
	page = page.UpdateRegion(follower.ID(), func(cur Region) Region {
		cur.nav = cur.nav.WithFilter(FilterSpec{Query: "Keep"})
		return cur
	})
	screen := NewScreen(page, "default", Size{})
	reader.queries, reader.rev, reader.changed = 0, 2, "note"
	screen, effects, err := screen.SyncCollectionsAsync()
	if err != nil || len(effects) != 0 || reader.queries != 0 {
		t.Fatalf("unrelated write triggered follower work, effects=%v queries=%d err=%v", effects, reader.queries, err)
	}
	cur, _ := screen.Top().Page().RegionByID(follower.ID())
	if cur.followRev != 2 || cur.nav.Filter().Query != "Keep" {
		t.Fatal("follower did not preserve its applied query")
	}
	for _, write := range []struct {
		kind     string
		complete bool
	}{
		{"noun", true},
		{"note", false},
	} {
		reader.rev, reader.changed, reader.complete = 3, write.kind, write.complete
		_, effects, err = screen.SyncCollectionsAsync()
		if err != nil || len(effects) != 1 || effects[0].RegionLoad == nil {
			t.Fatalf("delta %v did not request follower refresh, effects=%v err=%v", write, effects, err)
		}
	}
}

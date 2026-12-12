package values

import (
	"slices"
	"testing"
)

func TestPageQueryKindsCoversEverySourceKind(t *testing.T) {
	t.Parallel()
	taskRef := Ref{Kind: "task", ID: "t1"}

	// SourceRecord -> [ref.Kind]
	showPage := NewPage(PageSpec{
		ID:    "show",
		Route: Route{View: "show", Ref: &taskRef},
		Regions: []Region{
			NewRegion(RegionSpec{ID: "show", Kind: RegionDetail, Source: SourceConfig{From: SourceRecord}}),
		},
	})
	if got := showPage.QueryKinds(); !slices.Equal(got, []string{"task"}) {
		t.Fatalf("SourceRecord QueryKinds = %v, want [task]", got)
	}

	// SourceRelated -> [subject.Kind, targetKind]
	relatedPage := NewPage(PageSpec{
		ID:    "work",
		Route: Route{View: "work", Ref: &taskRef},
		Regions: []Region{
			NewRegion(RegionSpec{ID: "lanes", Kind: RegionList, Source: SourceConfig{From: SourceRelated, Kind: "lane"}}),
		},
	})
	if got := relatedPage.QueryKinds(); !slices.Equal(got, []string{"task", "lane"}) {
		t.Fatalf("SourceRelated QueryKinds = %v, want [task lane]", got)
	}

	// SourcePanes (default nil Panes config) -> ["pane", "project", "task"]
	panesPage := NewPage(PageSpec{
		ID:    "panes",
		Route: Route{View: "panes"},
		Regions: []Region{
			NewRegion(RegionSpec{ID: "nav", Kind: RegionNav, Source: SourceConfig{From: SourcePanes}}),
			NewRegion(RegionSpec{ID: "focus", Kind: RegionDetail, Follows: "nav", FollowMode: "route", InnerTabs: true}),
		},
	})
	if got := panesPage.QueryKinds(); !slices.Equal(got, []string{"pane", "project", "task"}) {
		t.Fatalf("SourcePanes QueryKinds = %v, want [pane project task]", got)
	}

	// SourceNouns + debounced follower (explorer)
	explorerPage := NewPage(PageSpec{
		ID:    "explorer",
		Route: Route{View: "explorer", Params: Map{"kinds": []string{"task", "lane", "project"}}},
		Regions: []Region{
			NewRegion(RegionSpec{ID: "nouns", Kind: RegionList, Source: SourceConfig{From: SourceNouns}}),
			NewRegion(RegionSpec{ID: "preview", Kind: RegionList, Follows: "nouns", FollowMode: FollowDebounced}),
		},
	})
	if got := explorerPage.QueryKinds(); !slices.Equal(got, []string{"task", "lane", "project"}) {
		t.Fatalf("SourceNouns QueryKinds = %v, want [task lane project]", got)
	}

	// Follower-only page (portal) must return non-nil empty slice rather than bailing out.
	portalPage := NewPage(PageSpec{
		ID:    "portal",
		Route: Route{View: "portal"},
		Regions: []Region{
			NewRegion(RegionSpec{ID: "nav", Kind: RegionNav, Source: SourceConfig{From: SourceRelated, ScopeFrom: "focus"}}),
			NewRegion(RegionSpec{ID: "focus", Kind: RegionDetail, Follows: "nav", FollowMode: "route", InnerTabs: true}),
		},
	})
	if got := portalPage.QueryKinds(); got == nil || len(got) != 0 {
		t.Fatalf("portal follower-only QueryKinds = %#v, want non-nil empty slice", got)
	}

	// SourcePaneCollection -> route kind param
	collectionPage := NewPage(PageSpec{
		ID:    "panes_collection",
		Route: Route{View: "panes_collection", Params: Map{"kind": "document"}},
		Regions: []Region{
			NewRegion(RegionSpec{ID: "list", Kind: RegionList, Source: SourceConfig{From: SourcePaneCollection}}),
		},
	})
	if got := collectionPage.QueryKinds(); !slices.Equal(got, []string{"document"}) {
		t.Fatalf("SourcePaneCollection QueryKinds = %v, want [document]", got)
	}

	// SourceQuery with self-parent RootField ("parent") does not bail out.
	lanesQuery := (SourceConfig{From: SourceQuery, Kind: "lane", RootField: "parent"}).queryKinds(QuerySpec{Kind: "lane"})
	if !slices.Equal(lanesQuery, []string{"lane"}) {
		t.Fatalf("self-parent queryKinds = %v, want [lane]", lanesQuery)
	}
}

func TestPageAcceptUnchangedQueriesSkipsReloadOnUnrelatedKind(t *testing.T) {
	t.Parallel()
	reader := &queryDeltaTestReader{
		complete:         true,
		followTestReader: followTestReader{rev: 1},
	}
	page := NewPage(PageSpec{
		ID:     "panes",
		Live:   true,
		Route:  Route{View: "panes"},
		Reader: reader,
		Regions: []Region{
			NewRegion(RegionSpec{ID: "nav", Kind: RegionNav, Source: SourceConfig{From: SourcePanes}}),
		},
	})
	reader.rev, reader.changed = 2, "note"
	next, unchanged := page.acceptUnchangedQueries(2)
	if !unchanged || next.Revision() != 2 {
		t.Fatalf("unrelated write triggered reload: unchanged=%v rev=%d", unchanged, next.Revision())
	}

	reader.rev, reader.changed = 3, "pane"
	if _, unchanged := next.acceptUnchangedQueries(3); unchanged {
		t.Fatal("related pane write was wrongly treated as unchanged")
	}
}

type cachedSpyReader struct {
	followTestReader
	cache *EntityCache
	deps  *DependencyIndex
	loads int
}

func (r *cachedSpyReader) EntityCache() *EntityCache         { return r.cache }
func (r *cachedSpyReader) DependencyIndex() *DependencyIndex { return r.deps }
func (r *cachedSpyReader) Load(ref Ref) (Record, error) {
	r.loads++
	return r.followTestReader.Load(ref)
}

func TestFocusedRecordTerminalHitsEntityCacheWithoutLoad(t *testing.T) {
	t.Parallel()
	paneRef := Ref{Kind: "pane", ID: "p1"}
	paneRec := NewRecord(paneRef, Schema{Kind: "pane"}, Map{"title": "Worker 1"}, nil, nil)
	cache := NewEntityCache()
	cache.Put(paneRec)
	reader := &cachedSpyReader{cache: cache, deps: NewDependencyIndex()}

	termRegion := NewRegion(RegionSpec{ID: "term", Kind: RegionTerminal, PaneID: "p1"})
	page := NewPage(PageSpec{
		ID:      "screen",
		FocusID: "term",
		Reader:  reader,
		Regions: []Region{termRegion},
	})

	got, ok := page.focusedRecord(termRegion)
	if !ok || got.Ref() != paneRef || got.Title() != "Worker 1" {
		t.Fatalf("focusedRecord = (%v, %v), want %s", got.Ref(), ok, paneRef)
	}
	if reader.loads != 0 {
		t.Fatalf("focusedRecord called reader.Load %d times, want 0 (EntityCache hit)", reader.loads)
	}
}

func TestRegionRefreshRecordClonesTargetPanes(t *testing.T) {
	t.Parallel()
	oldRef := Ref{Kind: "pane", ID: "p1"}
	newRef := Ref{Kind: "pane", ID: "p1-renamed"}
	r1 := NewRegion(RegionSpec{ID: "host", InnerTabs: true})
	r1.targetPanes = []Ref{oldRef}

	r2 := r1.refreshRecord(oldRef, NewRecord(newRef, Schema{Kind: "pane"}, Map{"title": "Renamed"}, nil, nil))
	if r1.targetPanes[0] != oldRef {
		t.Fatalf("prior snapshot targetPanes was mutated in place: %v", r1.targetPanes)
	}
	if r2.targetPanes[0] != newRef {
		t.Fatalf("refreshed region targetPanes = %v, want %s", r2.targetPanes, newRef)
	}
}

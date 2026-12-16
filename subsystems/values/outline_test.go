package values

import (
	"slices"
	"testing"
)

func outlineRef(id string) Ref { return Ref{Kind: "example", ID: id} }

func outlineRecord(id, parent string, order any) Record {
	fields := Map{"rank": order}
	if parent != "" {
		fields["above"] = outlineRef(parent)
	}
	return NewRecord(outlineRef(id), Schema{}, fields, nil, nil)
}

func outlineIDs(o Outline) []string {
	var ids []string
	for _, rec := range o.Visible().Items() {
		ids = append(ids, rec.Ref().ID)
	}
	return ids
}

func TestOutlinePreservesRecordsWithMissingOrCyclicParents(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("b", "c", nil),
		outlineRecord("c", "b", nil),
		outlineRecord("orphan", "absent", nil),
		outlineRecord("first", "", int64(2)),
		outlineRecord("second", "", float64(10)),
	}, nil)
	outline := NewOutline(set, "above", "rank")
	want := []string{"first", "second", "b", "c", "orphan"}
	if got := outlineIDs(outline); !slices.Equal(got, want) {
		t.Fatalf("visible order = %v, want %v", got, want)
	}
	if got := outline.Parent(outlineRef("c")); got != outlineRef("b") {
		t.Errorf("projected parent of c = %v, want b", got)
	}
	if changes := outline.Plan(outlineRef("c"), "promote"); len(changes) != 0 {
		t.Errorf("promotion into an existing cycle generated patches: %v", changes)
	}
}

func TestOutlineSnapshotsKeepFoldAndFocusStateAcrossReloads(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("root", "", 1),
		outlineRecord("child", "root", 1),
		outlineRecord("leaf", "child", 1),
		outlineRecord("other", "", 2),
	}, nil)
	open := NewOutline(set, "above", "rank")
	closed := open.Fold(Ref{}, "closeAll")
	focused := closed.Focus(outlineRef("child"))
	if got := outlineIDs(open); !slices.Equal(got, []string{"root", "child", "leaf", "other"}) {
		t.Errorf("original snapshot changed: %v", got)
	}
	if got := outlineIDs(closed); !slices.Equal(got, []string{"root", "other"}) {
		t.Errorf("closed snapshot changed: %v", got)
	}
	focused = focused.WithRecords(set)
	if got := outlineIDs(focused); !slices.Equal(got, []string{"child", "leaf"}) {
		t.Fatalf("focused reload = %v, want [child leaf]", got)
	}
	if depth := focused.Depth(outlineRef("leaf")); depth != 1 {
		t.Errorf("focused leaf depth = %d, want 1", depth)
	}
	if parent := focused.Parent(outlineRef("child")); !parent.IsZero() {
		t.Errorf("focused root parent = %v, want zero", parent)
	}
	restored := focused.Focus(Ref{}).Fold(outlineRef("root"), "open")
	if got := outlineIDs(restored); !slices.Equal(got, []string{"root", "child", "other"}) {
		t.Errorf("unfocused snapshot lost the earlier child fold: %v", got)
	}
	focused = focused.WithRecords(NewRecordSet(nil, nil))
	if got := focused.Visible().Len(); got != 0 {
		t.Errorf("empty reload has %d rows, want zero", got)
	}
}

func TestOutlineEditsUseVisualHierarchyForOrphanedParents(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("a", "archived-1", 1),
		outlineRecord("b", "archived-2", 2),
		outlineRecord("c", "archived-3", 3),
		outlineRecord("d", "", 4),
	}, nil)
	outline := NewOutline(set, "above", "rank")
	if got := outlineIDs(outline); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("visible order = %v, want [a b c d]", got)
	}
	parent, order, shifts := outline.PlanInsert(outlineRef("c"), "below")
	if !parent.IsZero() {
		t.Fatalf("PlanInsert below visually-root orphan copied archived parent %v, want zero root", parent)
	}
	if order != 4 {
		t.Fatalf("PlanInsert order = %d, want 4 (right below c in visual order)", order)
	}
	if len(shifts) == 0 || shifts[0].Ref() != outlineRef("d") {
		t.Fatalf("PlanInsert shifts = %v, want d shifted to 5", shifts)
	}
	demote := outline.Plan(outlineRef("c"), "demote")
	if len(demote) != 1 || demote[0].Ref() != outlineRef("c") {
		t.Fatalf("demote orphan c patches = %v, want c reparented under visual prev sibling b", demote)
	}
	if got, _ := demote[0].Fields()["above"].(Ref); got != outlineRef("b") {
		t.Fatalf("demote orphan c parent = %v, want b", got)
	}
}

func TestOutlineRootAndLevelTemplates(t *testing.T) {
	set := NewRecordSet([]Record{
		outlineRecord("root", "", 1),
		outlineRecord("child", "root", 1),
		outlineRecord("leaf", "child", 1),
		outlineRecord("other", "", 2),
	}, nil)
	cfg := OutlineConfig{
		RootRef: "ref", Parent: "above", Order: "rank",
		LevelConfigs:  []OutlineLevel{{TemplateRef: "summary"}, {}, {TemplateRef: "summary"}},
		DefaultConfig: OutlineLevel{TemplateRef: "record.title"},
	}
	root := outlineRef("child")
	rc, err := (RegionConfig{Outline: &cfg}).ForRoute(Route{Ref: &root})
	if err != nil || cfg.RootRef != "ref" {
		t.Fatalf("resolving the root changed the original config: %v, %v", cfg, err)
	}
	nav := NewNav("example", set).WithOutline(*rc.Outline)
	o, ok := nav.Outline()
	if !ok || !slices.Equal(outlineIDs(o), []string{"child", "leaf"}) || o.Depth(root) != 0 {
		t.Fatalf("wrong scoped tree: %v", outlineIDs(o))
	}
	cfg.LevelConfigs[0].TemplateRef = "edited"
	if o.TemplateRef(0) != "summary" || o.TemplateRef(1) != "record.title" || o.TemplateRef(5) != "record.title" {
		t.Fatal("outline lost its level override or fallback")
	}
	if refs := o.config.TemplateRefs(); !slices.Equal(refs, []string{"summary", "record.title"}) {
		t.Fatalf("template dependencies: %v", refs)
	}
}

func TestOutlineRootSurvivesQueryReload(t *testing.T) {
	rows := NewRecordSet([]Record{
		outlineRecord("other", "", 2),
		outlineRecord("root", "", 1),
		outlineRecord("first", "root", 1),
		outlineRecord("second", "root", 2),
		outlineRecord("grandchild", "first", 2),
	}, nil)
	open := func() Nav {
		nav, err := (SourceConfig{}).NewQueryNav("example", QuerySpec{IncludeArchived: true}, Route{}, nil,
			func(q QuerySpec) (RecordSet, error) {
				set := rows.SortBy(q.SortBy, q.Desc)
				if q.Filter != nil {
					set = set.Filter(*q.Filter)
				}
				return set, nil
			})
		if err != nil {
			t.Fatal(err)
		}
		return nav.WithOutline(OutlineConfig{Parent: "above", Order: "rank", RootRef: "example:root"})
	}
	sorted := open().SortBy("rank", true)
	narrow := sorted.WithFilter(FilterSpec{Field: "rank", Query: "2"})
	for _, tc := range []struct {
		nav  Nav
		want []string
	}{
		{sorted, []string{"root", "second", "first", "grandchild"}},
		{narrow.refresh(open()), []string{"second", "grandchild"}},
		{narrow.ClearFilter(), []string{"root", "second", "first", "grandchild"}},
	} {
		o, _ := tc.nav.Outline()
		if got := outlineIDs(o); !slices.Equal(got, tc.want) {
			t.Errorf("got %v, want %v", got, tc.want)
		}
	}
}

func TestOutlineFocusUpRetainsPreviousScopeSelection(t *testing.T) {
	set := NewRecordSet([]Record{outlineRecord("a", "", 1), outlineRecord("b", "a", 1), outlineRecord("c", "b", 1), outlineRecord("d", "c", 1)}, nil)
	nav := NewNav("Example", set).WithOutline(OutlineConfig{Parent: "above", Order: "rank", InitialCollapsed: true}).FocusOutline(outlineRef("c"))
	r := NewRegion(RegionSpec{ID: "tree", Kind: RegionList, Nav: nav})
	for _, step := range []struct{ scope, selected string }{{"b", "c"}, {"a", "b"}, {"", "a"}} {
		r = r.focusOutline(Args{"action": "up"})
		outline, _ := r.Nav().Outline()
		selected, _ := r.Selected()
		if outline.FocusRef().ID != step.scope || selected.Ref().ID != step.selected {
			t.Fatalf("scope %v selected %v, want %s/%s", outline.FocusRef(), selected.Ref(), step.scope, step.selected)
		}
		if r.Facts()["outlineFocused"] != (step.scope != "") {
			t.Fatalf("untruthful focus fact: %v", r.Facts())
		}
	}
}

type drawerCountingReader struct {
	records           map[Ref]Record
	edges             map[Ref]map[string][]Record
	relatedCalls      int
	relatedBatchCalls int
}

func (g *drawerCountingReader) Load(ref Ref) (Record, error) { return g.records[ref], nil }
func (g *drawerCountingReader) Query(QuerySpec) (RecordSet, error) {
	return NewRecordSet(nil, g), nil
}
func (g *drawerCountingReader) Related(from Ref, hop string) ([]Record, error) {
	g.relatedCalls++
	return g.edges[from][hop], nil
}
func (g *drawerCountingReader) RelatedBatch(from []Ref, hops []string) (map[Ref]map[string][]Record, error) {
	g.relatedBatchCalls++
	out := make(map[Ref]map[string][]Record, len(from))
	for _, ref := range from {
		byHop := make(map[string][]Record, len(hops))
		for _, hop := range hops {
			byHop[hop] = g.edges[ref][hop]
		}
		out[ref] = byHop
	}
	return out, nil
}
func (g *drawerCountingReader) Schema(kind string) (Schema, bool) {
	return Schema{Kind: kind, SummaryField: "title"}, true
}
func (g *drawerCountingReader) Rev() int64 { return 1 }

func TestRegionCapabilitiesDoesNotSpeculativelyReadLazyDrawers(t *testing.T) {
	reader := &drawerCountingReader{records: map[Ref]Record{}, edges: map[Ref]map[string][]Record{}}
	topicRef := Ref{Kind: "topic", ID: "t1"}
	turnRef := Ref{Kind: "turn", ID: "u1"}
	topicRec := NewRecord(topicRef, Schema{Kind: "topic", SummaryField: "title"}, Map{"title": "Perf"}, reader, nil)
	turnRec := NewRecord(turnRef, Schema{Kind: "turn", SummaryField: "title"}, Map{"title": "Why lag?"}, reader, nil)
	reader.records[topicRef] = topicRec
	reader.records[turnRef] = turnRec
	reader.edges[topicRef] = map[string][]Record{"turn": {turnRec}}

	cfg := OutlineConfig{
		Drawers: []OutlineDrawer{{
			Kind:   "topic",
			Branch: true,
			Count:  "turn",
			Sources: []OutlineDrawerSource{{
				Source: SourceConfig{From: SourceRelated, Kind: "turn"},
			}},
		}},
	}
	nav := NewNav("Topics", NewRecordSet([]Record{topicRec}, reader)).WithOutline(cfg)
	r := NewRegion(RegionSpec{ID: "topics", Kind: RegionList, Nav: nav})

	batchAfterOpen := reader.relatedBatchCalls
	relatedAfterOpen := reader.relatedCalls
	if batchAfterOpen != 1 {
		t.Fatalf("initial open expected 1 RelatedBatch count pass, got %d", batchAfterOpen)
	}

	// Querying Capabilities (called on every keypress during binding evaluation)
	// must never speculatively open lazy drawers or recount branches.
	_ = r.Capabilities()
	if reader.relatedBatchCalls != batchAfterOpen || reader.relatedCalls != relatedAfterOpen {
		t.Fatalf("Capabilities triggered graph I/O: batch %d->%d related %d->%d",
			batchAfterOpen, reader.relatedBatchCalls, relatedAfterOpen, reader.relatedCalls)
	}

	// CanHorizontal must agree with Horizontal on both directions.
	for _, right := range []bool{false, true} {
		want := r.Nav().CanHorizontal(right)
		_, got := r.Nav().Horizontal(right)
		if want != got {
			t.Fatalf("CanHorizontal(%v) = %v, Horizontal(%v) = %v", right, want, right, got)
		}
	}

	// Toggling one drawer must reuse existing branch counts rather than re-running countDrawers.
	batchBeforeToggle := reader.relatedBatchCalls
	outline, _ := r.Nav().Outline()
	_ = outline.ToggleDrawer(topicRef)
	if reader.relatedBatchCalls != batchBeforeToggle {
		t.Fatalf("ToggleDrawer recounted all branches: RelatedBatch %d -> %d", batchBeforeToggle, reader.relatedBatchCalls)
	}
}

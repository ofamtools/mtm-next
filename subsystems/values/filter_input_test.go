package values

import (
	"testing"
	"time"
)

type countingFilterReader struct {
	*panesTestReader
	reads int
}

func (r *countingFilterReader) Query(q QuerySpec) (RecordSet, error) {
	r.reads++
	return r.panesTestReader.Query(q)
}

func TestCollectionFilterDebounce(t *testing.T) {
	reader := &countingFilterReader{panesTestReader: newPanesTestReader()}
	reader.add("context", "Alpha", nil)
	nav, err := (PanesNavConfig{}).CollectionNav("Context", Route{Params: Map{"kind": "context"}}, reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	region := NewRegion(RegionSpec{ID: "list", Kind: RegionList, Nav: nav}).OpenFilter()
	s := NewScreen(NewPage(PageSpec{ID: "collection", Regions: []Region{region}}), "", Size{}).WithFilterDelay(100 * time.Millisecond)
	reader.reads = 0
	edit := func(text string) SettleEvent {
		t.Helper()
		var fx Effect
		s, fx = s.editText(func(input TextInput) TextInput { return input.Clear().Insert(text) })
		if fx.Kind != EffectFilterSettle || fx.Delay != 100*time.Millisecond {
			t.Fatalf("missing delayed filter for %q: %+v", text, fx)
		}
		return fx.AsSettleEvent()
	}
	check := func(reads, rows int, text string) {
		t.Helper()
		_, r := s.Top().Page().FocusedLeaf()
		if reader.reads != reads || r.nav.Items().TotalItems() != rows || r.input.Value() != text {
			t.Fatalf("got %d reads, %d rows, %q; want %d, %d, %q", reader.reads, r.nav.Items().TotalItems(), r.input.Value(), reads, rows, text)
		}
	}
	old := edit("a")
	last := edit("az")
	s = s.SettleFilter(old)
	check(0, 1, "az")
	s = s.SettleFilter(last)
	check(1, 0, "az")
	for _, q := range []string{"azz", "azzz"} {
		var fx Effect
		s, fx = s.editText(func(input TextInput) TextInput { return input.Insert("z") })
		if fx.Kind != "" {
			t.Fatalf("extension %q requested %q", q, fx.Kind)
		}
		check(1, 0, q)
	}
	ev := edit("a")
	s = s.SettleFilter(ev)
	check(2, 1, "a")
	stale := edit("ax")
	s = s.UpdateFocusedRegion(Region.CancelFilter)
	s = s.SettleFilter(stale)
	_, r := s.Top().Page().FocusedLeaf()
	if r.nav.Filter().Query != "" || r.input != nil || reader.reads != 3 {
		t.Fatalf("cancel leaked a draft, reads=%d", reader.reads)
	}
	s = s.WithFilterDelay(0).UpdateFocusedRegion(Region.OpenFilter)
	s, fx := s.editText(func(input TextInput) TextInput { return input.Insert("az") })
	if fx.Kind != "" {
		t.Fatal("zero delay queued a filter")
	}
	check(4, 0, "az")
}

func TestFilterMissIsScoped(t *testing.T) {
	reader := &countingFilterReader{panesTestReader: newPanesTestReader()}
	reader.add("task", "Alpha", nil)
	nav, err := (PanesNavConfig{}).CollectionNav("Tasks", Route{Params: Map{"kind": "task"}}, reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		prev, next FilterSpec
		skip       bool
	}{
		{FilterSpec{Query: "zx", Mode: MatchFuzzy}, FilterSpec{Query: "zxy", Mode: MatchFuzzy}, true},
		{FilterSpec{Query: "zx", Mode: MatchRegex}, FilterSpec{Query: "zx|Alpha", Mode: MatchRegex}, false},
		{FilterSpec{Query: "title"}, FilterSpec{Query: "title:Alpha"}, false},
		{FilterSpec{Query: "zx"}, FilterSpec{Query: "zxy", Field: "title"}, false},
		{FilterSpec{Query: "zx"}, FilterSpec{Query: "zy"}, false},
	} {
		empty := nav.WithFilter(tc.prev)
		before := reader.reads
		updated := empty.WithFilter(tc.next)
		if skip := before == reader.reads; skip != tc.skip || updated.Filter().Query != tc.next.Query {
			t.Fatalf("%+v, skipped=%v", tc, skip)
		}
	}
	empty := nav.WithFilter(FilterSpec{Query: "zz"})
	reader.add("task", "zzz", nil)
	updated := empty.refresh(nav).WithFilter(FilterSpec{Query: "zzz"})
	if updated.Items().TotalItems() != 1 {
		t.Fatal("refreshed source kept a stale miss")
	}
}

func TestEverywhereBadgeFilterStaysLocal(t *testing.T) {
	reader := &countingFilterReader{panesTestReader: newPanesTestReader()}
	reader.add("context", "Alpha", nil)
	nav, err := (PanesNavConfig{}).CollectionNav("Context", Route{Params: Map{"kind": "context"}}, reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := nav.QueryDraft(QueryFilter, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	draft = draft.enterFilter()
	editor := Region{query: &draft}
	before := reader.reads
	for _, text := range []string{"zzzz", "z", "z"} {
		editor = editor.editCollectionQuery(Args{"action": "type", "text": text})
		if len(editor.query.Badges()) != 0 {
			t.Fatal("unexpected badge match")
		}
		editor.query.Configuration()
	}
	if reader.reads != before {
		t.Fatalf("typing fetched %d extra times", reader.reads-before)
	}
}

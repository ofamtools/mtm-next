package values

import (
	"fmt"
	"slices"
	"testing"
)

type spyZeroScanReader struct {
	queries []QuerySpec
}

func (s *spyZeroScanReader) Load(ref Ref) (Record, error) {
	return Record{}, fmt.Errorf("unexpected Load(%s)", ref)
}

func (s *spyZeroScanReader) Query(spec QuerySpec) (RecordSet, error) {
	s.queries = append(s.queries, spec)
	return RecordSet{}, fmt.Errorf("unexpected Query(%+v) during QueryDraft flow", spec)
}

func (s *spyZeroScanReader) Related(from Ref, targetKind string) ([]Record, error) {
	return nil, fmt.Errorf("unexpected Related(%s, %s)", from, targetKind)
}

func (s *spyZeroScanReader) Schema(kind string) (Schema, bool) { return Schema{}, false }
func (s *spyZeroScanReader) Rev() int64                        { return 1 }

func TestQueryDraftZeroScanAndCachedOptions(t *testing.T) {
	t.Parallel()

	schema := Schema{
		Kind: "context",
		Fields: []Field{
			{Name: "title", Label: "Title", Kind: FieldText},
			{
				Name:  "contextKind",
				Label: "Kind",
				Kind:  FieldChoice,
				Choices: []ChoiceOption{
					{Value: "url", Label: "URL"},
					{Value: "file", Label: "File"},
					{Value: "note", Label: "Note"},
				},
			},
			{Name: "pinned", Label: "Pinned", Kind: FieldBool},
		},
	}

	pageItems := make([]Record, 50)
	for i := range pageItems {
		kindVal := "url"
		if i%2 == 1 {
			kindVal = "file"
		}
		pageItems[i] = NewRecord(
			Ref{Kind: "context", ID: fmt.Sprintf("ctx-%04d", i)},
			schema,
			Map{
				"title":       fmt.Sprintf("Context %04d", i),
				"contextKind": kindVal,
				"pinned":      i%5 == 0,
			},
			nil,
			nil,
		)
	}

	spy := &spyZeroScanReader{}
	spec := QuerySpec{Kind: "context", SortBy: "updatedAt", Desc: true, Page: NewPagination(1, 50)}
	paged := NewPagedRecordSet(pageItems, spy, spec, *NewPagination(1, 50), 5000).WithFields(schema.Fields)

	nav := NewNav("Contexts", paged)
	region := NewRegion(RegionSpec{ID: "contexts/table", Kind: RegionList, ViewKey: "table", Nav: nav})

	// QueryColumns must also avoid scanning all 5000 rows when columns/defaultColumns are empty.
	cols := region.QueryColumns()
	if len(cols) == 0 || len(spy.queries) != 0 {
		t.Fatalf("QueryColumns() triggered %d queries, cols=%v", len(spy.queries), cols)
	}

	draft, err := nav.QueryDraft(QueryFilter, cols)
	if err != nil {
		t.Fatalf("QueryDraft failed: %v", err)
	}
	if len(spy.queries) != 0 {
		t.Fatalf("QueryDraft opened with %d reader.Query calls, want 0", len(spy.queries))
	}

	// Toggle badges for "pinned" (toggle, badge 0) and "contextKind" (choice, badge 1) and "title" (text, badge 2).
	draft = draft.moveZone(1) // -> QueryBadges
	draft = draft.toggle()    // enable pinned rule
	draft = draft.move(1, "slot").toggle()
	draft = draft.move(1, "row").toggle() // enable title rule

	if len(draft.rules) != 3 || len(draft.optionCache) != 3 {
		t.Fatalf("expected 3 rules and 3 cached option entries, got rules=%d cache=%d", len(draft.rules), len(draft.optionCache))
	}

	// Verify declared schema choice "note" (0 on page 1) and observed "url"/"file" (25 each on page 1) are present.
	configs := draft.Configuration()
	kindOpts := configs[1].Options
	if !slices.ContainsFunc(kindOpts, func(o QueryOption) bool { return o.value == "note" && o.Label == "Note 0" }) {
		t.Fatalf("missing declared schema choice 'note' in options: %+v", kindOpts)
	}
	if !slices.ContainsFunc(kindOpts, func(o QueryOption) bool { return o.value == "url" && o.Label == "URL 25" }) {
		t.Fatalf("missing observed 'url 25' in options: %+v", kindOpts)
	}

	// Capture cached slice pointer to prove movement, mode switching, input typing, and Configuration() never rebuild optionCache.
	cachedPinnedBefore := draft.optionCache["pinned"]
	cachedKindBefore := draft.optionCache["contextKind"]

	// Move j/k/h/l 20+ times across zones, switch modes, type in QueryInput, and render Configuration().
	for range 5 {
		draft = draft.move(1, "row").move(1, "slot").move(-1, "slot").move(-1, "row")
		_ = draft.Configuration()
	}
	draft = draft.moveZone(1) // -> QueryConfig
	for range 4 {
		draft = draft.move(1, "row").move(1, "slot").move(-1, "slot").move(-1, "row")
		_ = draft.Configuration()
	}
	draft = draft.commitMode() // -> QueryInput
	draft = draft.editText("#s", false).editText("#g", false).editText("#v", false).editText("#f:con", false)
	_ = draft.Configuration()

	if len(spy.queries) != 0 {
		t.Fatalf("navigation/typing triggered %d reader.Query calls, want 0", len(spy.queries))
	}
	if &draft.optionCache["pinned"][0] != &cachedPinnedBefore[0] || &draft.optionCache["contextKind"][0] != &cachedKindBefore[0] {
		t.Fatal("optionCache was recomputed during movement/typing/rendering without rule edits")
	}

	// Toggle a choice option in QueryConfig and verify counts & Checked update and zero queries occur.
	draft = draft.editText("#f", false).moveZone(1).moveZone(1) // -> QueryConfig row 0
	draft = draft.move(1, "row").toggle()                       // select first choice value on contextKind
	if !draft.Configuration()[1].Options[0].Checked {
		t.Fatalf("choice toggle did not mark option checked: %+v", draft.Configuration()[1].Options)
	}
	if len(spy.queries) != 0 {
		t.Fatalf("config toggle triggered %d reader.Query calls, want 0", len(spy.queries))
	}

	// Empty filtered page (0 visible items, querySource TotalItems = 5000) must also do zero queries and retain schema fields.
	emptyPage := NewPagedRecordSet(nil, spy, spec, *NewPagination(1, 50), 0).WithFields(schema.Fields)
	filteredNav := nav
	filteredNav.items = emptyPage
	emptyDraft, err := filteredNav.QueryDraft(QueryFilter, nil)
	if err != nil {
		t.Fatalf("QueryDraft on empty filtered page failed: %v", err)
	}
	if len(spy.queries) != 0 || len(emptyDraft.Badges()) != 3 {
		t.Fatalf("empty filtered page: queries=%d badges=%d, want 0 and 3", len(spy.queries), len(emptyDraft.Badges()))
	}
}

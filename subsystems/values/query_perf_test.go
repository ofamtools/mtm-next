package values

import (
	"fmt"
	"slices"
	"testing"
)

type spyZeroScanReader struct {
	queries []QuerySpec
	read    func(QuerySpec) (RecordSet, error)
}

func (s *spyZeroScanReader) Load(ref Ref) (Record, error) {
	return Record{}, fmt.Errorf("unexpected Load(%s)", ref)
}

func (s *spyZeroScanReader) Query(spec QuerySpec) (RecordSet, error) {
	s.queries = append(s.queries, spec)
	if s.read != nil {
		return s.read(spec)
	}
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

	draft, err := nav.QueryDraft(QueryFilter, cols, false)
	if err != nil {
		t.Fatalf("QueryDraft failed: %v", err)
	}
	if len(spy.queries) != 0 {
		t.Fatalf("QueryDraft opened with %d reader.Query calls, want 0", len(spy.queries))
	}

	// Toggle badges for "pinned" (toggle, badge 0) and "contextKind" (choice, badge 1) and "title" (text, badge 2).
	draft = draft.toggle() // enable pinned rule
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
	draft = draft.commitMode().switchMode(QuerySort).switchMode(QueryGroup).switchMode(QueryShow).switchMode(QueryFilter)
	draft = draft.enterFilter().editText("contextKind", false).exitInput()
	_ = draft.Configuration()

	if len(spy.queries) != 0 {
		t.Fatalf("navigation/typing triggered %d reader.Query calls, want 0", len(spy.queries))
	}
	if &draft.optionCache["pinned"][0] != &cachedPinnedBefore[0] || &draft.optionCache["contextKind"][0] != &cachedKindBefore[0] {
		t.Fatal("optionCache was recomputed during movement/typing/rendering without rule edits")
	}

	// Toggle a choice option in QueryConfig and verify counts & Checked update and zero queries occur.
	draft = draft.moveZone(1).toggle() // select first choice value on contextKind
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
	emptyDraft, err := filteredNav.QueryDraft(QueryFilter, nil, false)
	if err != nil {
		t.Fatalf("QueryDraft on empty filtered page failed: %v", err)
	}
	if len(spy.queries) != 0 || len(emptyDraft.Badges()) != 3 {
		t.Fatalf("empty filtered page: queries=%d badges=%d, want 0 and 3", len(spy.queries), len(emptyDraft.Badges()))
	}
}

type queryFieldScanProbe int

func (p *queryFieldScanProbe) String() string {
	*p = *p + 1
	return "probe"
}

func TestCompleteQueryMountAndDraftRequests(t *testing.T) {
	t.Parallel()
	var scans queryFieldScanProbe
	fields := []Field{
		{Name: "title", Kind: FieldText},
		{Name: "contextKind", Kind: FieldChoice, Choices: []ChoiceOption{{Value: "url", Label: "URL"}}},
		(Field{Name: "probe", Kind: FieldText}).WithPresentation(Map{"status": true}),
	}
	record := NewRecord(Ref{Kind: "context", ID: "ctx"}, Schema{Kind: "context", Fields: fields},
		Map{"title": "Context", "contextKind": "url", "probe": &scans}, nil, nil)
	var requests []QuerySpec
	spec := QuerySpec{Kind: "context", SortBy: "title", IncludeArchived: true, Page: NewPagination(1, 50)}
	source := SourceConfig{From: SourceQuery, Kind: "context", QueryFilter: true, SortBy: "title"}
	nav, err := source.NewQueryNav("Context Items", spec, Route{}, nil, func(query QuerySpec) (RecordSet, error) {
		requests = append(requests, query)
		return NewPagedRecordSet([]Record{record}, nil, query, *query.Page, 1).WithFields(fields), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scans == 0 {
		t.Fatal("field scan probe did not observe materialization")
	}
	if len(requests) != 1 {
		t.Fatalf("mount issued %d requests, want 1", len(requests))
	}
	scans = 0
	region := NewRegion(RegionSpec{ID: "context", Kind: RegionList, Nav: nav})
	page := NewPage(PageSpec{Regions: []Region{region}}).Focus(region.ID())
	focused, _ := page.FocusedRegion()
	draft, err := focused.nav.QueryDraft(QueryFilter, focused.DefaultColumns(), true)
	if err != nil {
		t.Fatal(err)
	}
	nav = nav.WithQuery(draft)
	draft = draft.enterFilter().editText("contextKind", false).exitInput().toggle()
	draft = draft.moveZone(1)
	for range 8 {
		draft = draft.move(1, "slot").move(-1, "slot")
		_ = draft.Configuration()
	}
	draft = draft.configure("value", "url")
	if len(requests) != 1 || scans != 0 {
		t.Fatalf("focus and draft added %d requests and %d field scans", len(requests)-1, scans)
	}
	nav = nav.WithQuery(draft)
	if len(requests) != 2 || !nav.Filter().ReferencesField("contextKind") {
		t.Fatalf("changed draft applied with requests=%d, rules=%+v", len(requests), nav.Filter().Rules())
	}
}

type queryEditorLoader struct{}

func (queryEditorLoader) Open(route Route) (Page, error) {
	editor := NewRegion(RegionSpec{ID: "editor", Kind: RegionList})
	return NewPage(PageSpec{Route: route, FocusID: editor.ID(), Regions: []Region{editor}}), nil
}

func TestPartialQueryPreviewMountAndDraftRequests(t *testing.T) {
	t.Parallel()
	schema := Schema{Kind: "task", Fields: []Field{{Name: "title", Kind: FieldText}}}
	previewFields := []Field{{Name: "previewField", Kind: FieldText}}
	sourceFields := []Field{{Name: "declaredField", Kind: FieldChoice, Choices: []ChoiceOption{{Value: "ready", Label: "Ready"}}}}
	rows := make([]Record, 252)
	for i := range rows {
		props := Map{"title": fmt.Sprintf("Task %03d", i), "archiveStatus": "active"}
		if i == 1 {
			props["extraField"] = "outside the mounted page"
		}
		if i == len(rows)-1 {
			props["archiveStatus"] = "archived"
		}
		rows[i] = NewRecord(Ref{Kind: "task", ID: fmt.Sprint(i)}, schema, props, nil, nil)
	}
	reader := &spyZeroScanReader{}
	reader.read = func(spec QuerySpec) (RecordSet, error) {
		if spec.Page == nil {
			return RecordSet{}, fmt.Errorf("unexpected unpaged query")
		}
		got := rows
		if !spec.IncludeArchived {
			got = got[:len(got)-1]
		}
		fields := sourceFields
		if len(reader.queries) == 1 {
			fields = previewFields
		}
		return NewPagedRecordSet(got[:min(spec.Page.MaxSize(), len(got))], reader, spec, *spec.Page, len(got)).WithFields(fields), nil
	}

	region := NewRegion(RegionSpec{ID: "preview", Kind: RegionList}).RequestPreview("task", 1)
	_, _, token, _ := region.PendingPreview()
	page := NewPage(PageSpec{Regions: []Region{region}, Loader: queryEditorLoader{}})
	screen := NewScreen(page, "", Size{})
	spec := QuerySpec{Kind: "task", Page: NewPagination(1, 1)}
	loaded, err := reader.Query(spec)
	if err != nil {
		t.Fatal(err)
	}
	screen = screen.SettlePreview(SettleEvent{RegionID: region.ID(), Kind: "task", Token: token}, loaded)
	screen = screen.withTop(screen.Top().Page().Focus(region.ID()))
	region, _ = screen.Top().Page().FocusedRegion()
	if region.nav.Items().Len() != 1 || len(reader.queries) != 1 {
		t.Fatalf("preview acceptance and focus: rows=%d requests=%d, want 1 each", region.nav.Items().Len(), len(reader.queries))
	}

	rs := region.openCollectionQuery(NewRunState(screen, nil), Args{"page": "query", "mode": string(QueryFilter)})
	if rs.Err() != nil {
		t.Fatal(rs.Err())
	}
	if len(reader.queries) != 3 {
		t.Fatalf("editor open issued %d requests, want preview, bounded source and active count", len(reader.queries))
	}
	facets, active := reader.queries[1], reader.queries[2]
	if facets.Page == nil || facets.Page.PageNumber() != 1 || facets.Page.MaxSize() != 250 || !facets.IncludeArchived {
		t.Fatalf("editor source query = %+v, want page 1 of 250 including archived", facets)
	}
	if active.Page == nil || active.Page.PageNumber() != 1 || active.Page.MaxSize() != 1 ||
		active.IncludeArchived || active.Filter == nil || !active.Filter.OnlyEqualRule("archiveStatus", "active") {
		t.Fatalf("editor count query = %+v, want page 1 of 1 for active records", active)
	}
	editor, _ := rs.Screen().Top().Page().FocusedRegion()
	draft, _ := editor.Query()
	for _, name := range []string{"title", "previewField", "extraField"} {
		if _, ok := draft.sourceField(name); !ok {
			t.Errorf("editor lost field %q", name)
		}
	}
	if field, ok := draft.sourceField("declaredField"); !ok || !slices.Equal(field.Choices, sourceFields[0].Choices) {
		t.Errorf("editor lost declared field metadata: %+v", field)
	}
	options := draft.Configuration()[0].Options
	for _, label := range []string{"Active 251", "Archived 1"} {
		if !slices.ContainsFunc(options, func(option QueryOption) bool { return option.Label == label }) {
			t.Errorf("archive options = %+v, missing %q", options, label)
		}
	}
	for range 4 {
		editor = editor.editCollectionQuery(Args{"action": "focus"})
		editor = editor.editCollectionQuery(Args{"action": "move", "axis": "slot"})
		_ = editor.query.Configuration()
	}
	if len(reader.queries) != 3 {
		t.Fatalf("draft navigation raised the request count to %d", len(reader.queries))
	}

	editor = editor.editCollectionQuery(Args{"action": "enterFilter"})
	editor = editor.editCollectionQuery(Args{"action": "type", "text": "archiveStatus"})
	editor = editor.editCollectionQuery(Args{"action": "exitInput"})
	editor = editor.editCollectionQuery(Args{"action": "toggle"})
	rs = editor.applyCollectionQuery(rs, nil)
	region, _ = rs.Screen().Top().Page().FocusedRegion()
	if len(reader.queries) != 4 || !reader.queries[3].IncludeArchived || region.nav.Items().TotalItems() != len(rows) {
		t.Fatalf("filter apply: requests=%d total=%d, want 4 requests and %d rows", len(reader.queries), region.nav.Items().TotalItems(), len(rows))
	}
}

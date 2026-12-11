package values

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestQueryDraftModesFuzzyTermsAndFocus(t *testing.T) {
	schema := Schema{Fields: []Field{
		{Name: "pinStatus", Label: "Pinned", Kind: FieldBool},
		{Name: "runStatus", Label: "Status", Kind: FieldChoice},
		{Name: "title", Label: "Title", Kind: FieldText},
	}}
	rows := NewRecordSet(nil, nil).WithFields(schema.Fields)
	draft, err := NewNav("Items", rows).QueryDraft(QueryFilter, []string{"title", "runStatus"}, true)
	if err != nil {
		t.Fatal(err)
	}
	draft = draft.editText("#f: pn, stat", false)
	if draft.Mode() != QueryFilter || draft.Terms() != "pn,stat" || len(draft.Badges()) != 2 {
		t.Fatalf("fuzzy query gave %s:%s and %+v", draft.Mode(), draft.Terms(), draft.Badges())
	}
	draft = draft.moveZone(1).toggle().moveZone(1)
	if draft.Zone() != QueryConfig || draft.configField() != "pinStatus" {
		t.Fatalf("focus = %v, config field = %q", draft.Zone(), draft.configField())
	}
	draft = draft.commitMode().editText("#s", false)
	if draft.Zone() != QueryInput || draft.Mode() != QuerySort || draft.Count(QueryFilter) != 1 {
		t.Fatalf("mode commit = %+v", draft)
	}
	if draft = draft.editText("#g", false); draft.Mode() != QueryGroup {
		t.Fatal("missing group mode")
	}
	draft = draft.editText("#v", false)
	if draft.Mode() != QueryShow || !draft.Selected("title") || draft.VisibleCount() != 2 {
		t.Fatalf("initial visibility = %+v", draft)
	}
	draft = draft.moveZone(1).toggle()
	if draft.Selected("title") || draft.VisibleCount() != 1 {
		t.Fatalf("visibility toggle = %+v", draft)
	}
}

func TestQueryDraftBadgesSortAlphabeticallyWithinSections(t *testing.T) {
	fields := []Field{
		{Name: "toggleZulu", Label: "Zulu", Kind: FieldBool},
		{Name: "choiceZulu", Label: "Zulu", Kind: FieldChoice},
		{Name: "textZulu", Label: "Zulu", Kind: FieldText},
		{Name: "toggleZ", Label: "ALPHA", Kind: FieldBool},
		{Name: "choiceZ", Label: "ALPHA", Kind: FieldChoice},
		{Name: "textZ", Label: "ALPHA", Kind: FieldText},
		{Name: "toggleMiddle", Label: "Beta", Kind: FieldBool},
		{Name: "choiceMiddle", Label: "Beta", Kind: FieldChoice},
		{Name: "textMiddle", Label: "Beta", Kind: FieldText},
		{Name: "toggleA", Label: "alpha", Kind: FieldBool},
		{Name: "choiceA", Label: "alpha", Kind: FieldChoice},
		{Name: "textA", Label: "alpha", Kind: FieldText},
	}
	rows := NewRecordSet(nil, nil).WithFields(fields)
	draft, err := NewNav("Items", rows).QueryDraft(QueryFilter, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, badge := range draft.Badges() {
		got = append(got, badge.Value)
	}
	want := []string{
		"toggleA", "toggleZ", "toggleMiddle", "toggleZulu",
		"choiceA", "choiceZ", "choiceMiddle", "choiceZulu",
		"textA", "textZ", "textMiddle", "textZulu",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("badge order = %v, want %v", got, want)
	}
}

func TestStructuredQueryFiltersChoiceAlternativesAndFieldLogic(t *testing.T) {
	makeRecord := func(id, status string, pinned bool) Record {
		return NewRecord(Ref{Kind: "sample", ID: id}, Schema{}, Map{"status": status, "pinned": pinned}, nil, nil)
	}
	rows := NewRecordSet([]Record{
		makeRecord("a", "idle", true), makeRecord("b", "done", true),
		makeRecord("c", "running", true), makeRecord("d", "done", false),
	}, nil)
	rules := []FilterRule{
		{Field: "status", Alternatives: []PropertyPredicate{{Op: "eq", Value: "idle"}, {Op: "eq", Value: "done"}}},
		{Field: "pinned", Alternatives: []PropertyPredicate{{Op: "eq", Value: "true"}}},
	}
	check := func(filter FilterSpec, want ...string) {
		t.Helper()
		var ids []string
		for _, row := range rows.Filter(filter).Items() {
			ids = append(ids, row.Ref().ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("matched %v, want %v", ids, want)
		}
	}
	and := FilterSpec{}.WithRules(rules)
	check(and, "a", "b")
	rules[1].Or = true
	or := FilterSpec{}.WithRules(rules)
	check(or, "a", "b", "c", "d")
	wire, err := json.Marshal(and)
	if err != nil {
		t.Fatal(err)
	}
	var restored FilterSpec
	if err := json.Unmarshal(wire, &restored); err != nil {
		t.Fatal(err)
	}
	check(restored, "a", "b")
}

func TestQueryOrderAppliesPriorityBeforePaging(t *testing.T) {
	row := func(id, name, group string) Record {
		return NewRecord(Ref{Kind: "sample", ID: id}, Schema{}, Map{"title": name, "group": group}, nil, nil)
	}
	set := NewRecordSet([]Record{row("1", "Alpha", "b"), row("2", "Bravo", "b"),
		row("3", "Charlie", "a"), row("4", "Delta", "a")}, nil)
	first, err := set.Page(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	nav := NewNav("Items", first).WithQuery(QueryDraft{sort: []SortRule{{Field: "group"}, {Field: "title", Desc: true}}})
	if got, _ := nav.VisibleItems().First(); got.Title() != "Delta" {
		t.Fatalf("first row after global sort = %q, want Delta", got.Title())
	}
	next, err := nav.NextPage()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := next.VisibleItems().First(); got.Title() != "Bravo" {
		t.Fatalf("second page starts at %q, want Bravo", got.Title())
	}
}

func TestQueryDraftTextAndRefFilterOptionsAndPatternMode(t *testing.T) {
	schema := Schema{Kind: "task", Fields: []Field{
		{Name: "title", Label: "Title", Kind: FieldText},
		{Name: "parent", Label: "Parent", Kind: FieldRef, RefKind: "task"},
	}}
	root := NewRecord(Ref{Kind: "task", ID: "r1"}, schema, Map{"title": "Portal Root"}, nil, nil)
	child := NewRecord(Ref{Kind: "task", ID: "c1"}, schema, Map{"title": "Child Task", "parent": root.Ref()}, nil, nil)
	rows := NewRecordSet([]Record{root, child}, nil).WithFields(schema.Fields)
	draft, err := NewNav("Tasks", rows).QueryDraft(QueryFilter, []string{"title", "parent"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Type("parent") != "text" || draft.Type("title") != "text" {
		t.Fatalf("unexpected field types: parent=%q title=%q", draft.Type("parent"), draft.Type("title"))
	}
	draft = draft.editText("#f:parent", false).moveZone(1).toggle().moveZone(1)
	if draft.Zone() != QueryConfig || draft.configField() != "parent" || draft.EditingPattern() {
		t.Fatalf("expected query-config non-editing on parent, got zone=%v field=%q editing=%v", draft.Zone(), draft.configField(), draft.EditingPattern())
	}
	opts := draft.Configuration()[0].Options
	wantLabels := []string{"(empty)", "(any)", "Pattern", "substring", "AND"}
	wantActions := []string{"empty", "nonempty", "pattern", "match", "logic"}
	if len(opts) != len(wantLabels) {
		t.Fatalf("got %d options %+v, want %d", len(opts), opts, len(wantLabels))
	}
	for i := range wantLabels {
		if opts[i].Label != wantLabels[i] || opts[i].action != wantActions[i] {
			t.Fatalf("option[%d] = %+v, want label=%q action=%q", i, opts[i], wantLabels[i], wantActions[i])
		}
	}

	// Space on slot 0 selects (empty) and filters to root tasks only.
	emptyDraft := draft.toggle()
	if !emptyDraft.Configuration()[0].Options[0].Checked || emptyDraft.EditingPattern() {
		t.Fatalf("(empty) not active: %+v", emptyDraft.Configuration()[0].Options)
	}
	if got := NewNav("Tasks", rows).WithQuery(emptyDraft).VisibleItems().Items(); len(got) != 1 || got[0].Ref() != root.Ref() {
		t.Fatalf("(empty) filtered to %+v, want [%v]", got, root.Ref())
	}

	// Move right to (any) and select it.
	anyDraft := emptyDraft.move(1, "slot").toggle()
	if !anyDraft.Configuration()[0].Options[1].Checked || anyDraft.Configuration()[0].Options[0].Checked {
		t.Fatalf("(any) not active: %+v", anyDraft.Configuration()[0].Options)
	}
	if got := NewNav("Tasks", rows).WithQuery(anyDraft).VisibleItems().Items(); len(got) != 1 || got[0].Ref() != child.Ref() {
		t.Fatalf("(any) filtered to %+v, want [%v]", got, child.Ref())
	}

	// Move right to Pattern, enter pattern edit, type, then exit pattern edit.
	patternDraft := anyDraft.move(1, "slot").toggle()
	if !patternDraft.EditingPattern() || !patternDraft.PatternFocused() {
		t.Fatalf("expected editingPattern=true on Pattern slot, got %+v", patternDraft)
	}
	patternDraft = patternDraft.editText("r1", false)
	if patternDraft.PatternText() != "r1" || !patternDraft.Configuration()[0].Options[2].Checked {
		t.Fatalf("pattern text/checked mismatch: text=%q opts=%+v", patternDraft.PatternText(), patternDraft.Configuration()[0].Options)
	}
	if got := NewNav("Tasks", rows).WithQuery(patternDraft).VisibleItems().Items(); len(got) != 1 || got[0].Ref() != child.Ref() {
		t.Fatalf("pattern r1 filtered to %+v, want [%v]", got, child.Ref())
	}
	exited := patternDraft.configure("exitPattern", "")
	if exited.EditingPattern() || exited.Zone() != QueryConfig || exited.PatternText() != "r1" {
		t.Fatalf("exitPattern failed: %+v", exited)
	}
}

func TestQueryDraftVerticalNavigationAcrossZonesAndWrappedRows(t *testing.T) {
	// 1. Nine text fields form 3 visual rows (4 + 4 + 1) in QueryBadges with default badgeCols=4.
	var fields []Field
	for _, name := range []string{"f0", "f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8"} {
		fields = append(fields, Field{Name: name, Label: name, Kind: FieldText})
	}
	// Replace f0 with a 5-choice field (5 choices + (empty) + AND = 7 options, wrapped 4 + 3).
	fields[0] = Field{
		Name: "choice7", Label: "Choice7", Kind: FieldChoice,
		Choices: []ChoiceOption{
			{Value: "c0", Label: "C0"},
			{Value: "c1", Label: "C1"},
			{Value: "c2", Label: "C2"},
			{Value: "c3", Label: "C3"},
			{Value: "c4", Label: "C4"},
		},
	}
	// Put choice7 first in Badges order by keeping it as choice (after toggle, before text).
	// Badges order: choice7 (0), f1..f8 (1..8).
	// Wait: choice7 is group "choice" (row 0: [0]), f1..f8 are group "text" (row 1: [1,2,3,4], row 2: [5,6,7,8]).
	// First test pure single-group 4-column grid in QueryShow mode (9 columns -> 4 + 4 + 1).
	showDraft, err := NewNav("Items", NewRecordSet(nil, nil)).QueryDraft(QueryShow, []string{"c0", "c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8"}, true)
	if err != nil {
		t.Fatal(err)
	}
	// down from QueryInput enters QueryBadges at index 0.
	d := showDraft.move(1, "row")
	if d.Zone() != QueryBadges || d.BadgeIndex() != 0 {
		t.Fatalf("down from QueryInput = (zone=%v, badge=%d), want (QueryBadges, 0)", d.Zone(), d.BadgeIndex())
	}
	// k from row 0 returns to QueryInput.
	if up := d.move(-1, "row"); up.Zone() != QueryInput {
		t.Fatalf("up from row 0 = zone %v, want QueryInput", up.Zone())
	}
	// Move to col 1 on row 0, then j -> row 1 col 1 (index 5), j -> row 2 clamped (index 8).
	d = d.move(1, "slot").move(1, "row")
	if d.Zone() != QueryBadges || d.BadgeIndex() != 5 {
		t.Fatalf("j from badge 1 = (zone=%v, badge=%d), want (QueryBadges, 5)", d.Zone(), d.BadgeIndex())
	}
	d = d.move(1, "row")
	if d.Zone() != QueryBadges || d.BadgeIndex() != 8 {
		t.Fatalf("j from badge 5 = (zone=%v, badge=%d), want (QueryBadges, 8)", d.Zone(), d.BadgeIndex())
	}
	// j from bottom row of QueryBadges crosses into QueryConfig row 0 preserving col 0.
	d = d.move(1, "row")
	if row, slot := d.ConfigIndex(); d.Zone() != QueryConfig || row != 0 || slot != 0 {
		t.Fatalf("j from bottom badge = (zone=%v, row=%d, slot=%d), want (QueryConfig, 0, 0)", d.Zone(), row, slot)
	}
	// Move to slot 2 in QueryConfig row 0, k crosses back up to bottom badge row (clamped to index 8).
	d = d.move(2, "slot").move(-1, "row")
	if d.Zone() != QueryBadges || d.BadgeIndex() != 8 {
		t.Fatalf("k from QueryConfig = (zone=%v, badge=%d), want (QueryBadges, 8)", d.Zone(), d.BadgeIndex())
	}

	// 2. Test QueryFilter with 9 text fields (single group: 4 + 4 + 1) + 7-option choice rule + 5-option text rule.
	textFields := []Field{
		{Name: "t0", Label: "T0", Kind: FieldText},
		{Name: "t1", Label: "T1", Kind: FieldText},
		{Name: "t2", Label: "T2", Kind: FieldText},
		{Name: "t3", Label: "T3", Kind: FieldText},
		{Name: "t4", Label: "T4", Kind: FieldText},
		{Name: "t5", Label: "T5", Kind: FieldText},
		{Name: "t6", Label: "T6", Kind: FieldText},
		{Name: "t7", Label: "T7", Kind: FieldText},
		{Name: "t8", Label: "T8", Kind: FieldText},
	}
	textRows := NewRecordSet(nil, nil).WithFields(textFields)
	fd, err := NewNav("Items", textRows).QueryDraft(QueryFilter, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	// Enable t0 and t1 as filter rules, then reset to QueryBadges badge 1 (col 1, row 0).
	fd = fd.move(1, "row").toggle().move(1, "slot").toggle()
	// Row 0: 0,1,2,3; Row 1: 4,5,6,7; Row 2: 8.
	// At badge 1: j -> 5 -> j -> 8; wait: let's test badge 2 -> 6 -> 8, and row 1 col 2 -> QueryConfig!
	// Wait: test col 1 row 0 -> col 1 row 1 -> col 1 row 2 (8), and also 8 badges (2 full rows) crossing into QueryConfig col 2.
	fd = fd.move(1, "row")
	if fd.BadgeIndex() != 5 {
		t.Fatalf("badge 1 + j = %d, want 5", fd.BadgeIndex())
	}
	fd = fd.move(-1, "row")
	if fd.BadgeIndex() != 1 {
		t.Fatalf("badge 5 + k = %d, want 1", fd.BadgeIndex())
	}
	// Check 8 badges (2 full rows of 4) so col 2 crosses cleanly into QueryConfig slot 2 and back!
	eightFields := textFields[:8]
	fd8, err := NewNav("Items", NewRecordSet(nil, nil).WithFields(eightFields)).QueryDraft(QueryFilter, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	fd8 = fd8.move(1, "row").toggle().move(1, "slot").move(1, "slot").toggle() // badge 2 (col 2, row 0), 2 rules
	fd8 = fd8.move(1, "row")                                                   // badge 6 (col 2, row 1)
	if fd8.BadgeIndex() != 6 {
		t.Fatalf("badge 2 + j = %d, want 6", fd8.BadgeIndex())
	}
	fd8 = fd8.move(1, "row") // crosses into QueryConfig row 0, slot 2
	if row, slot := fd8.ConfigIndex(); fd8.Zone() != QueryConfig || row != 0 || slot != 2 {
		t.Fatalf("bottom badge col 2 + j = (zone=%v, row=%d, slot=%d), want (QueryConfig, 0, 2)", fd8.Zone(), row, slot)
	}
	fd8 = fd8.move(-1, "row") // crosses back up to badge 6 (bottom row, col 2)
	if fd8.Zone() != QueryBadges || fd8.BadgeIndex() != 6 {
		t.Fatalf("QueryConfig row 0 slot 2 + k = (zone=%v, badge=%d), want (QueryBadges, 6)", fd8.Zone(), fd8.BadgeIndex())
	}

	// 3. Test multi-row wrapped QueryConfig rule (7 options wrapped 4+3) followed by a 5-option text rule,
	//    and also verify 5-option text rule col 4 -> 7-option choice rule lands on visual row 0 (slot 3).
	mixedFields := []Field{
		fields[0], // choice7: 7 options (4 + 3)
		{Name: "note", Label: "Note", Kind: FieldText}, // 5 options (5)
	}
	mixedRows := NewRecordSet(nil, nil).WithFields(mixedFields)
	md, err := NewNav("Items", mixedRows).QueryDraft(QueryFilter, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	// Enable both choice7 (badge 0) and note (badge 1).
	md = md.move(1, "row").toggle().move(1, "row").toggle()
	// Now at QueryBadges badge 1 (note, bottom row). j enters QueryConfig row 0 (choice7) slot 0.
	md = md.move(1, "row")
	if row, slot := md.ConfigIndex(); md.Zone() != QueryConfig || row != 0 || slot != 0 {
		t.Fatalf("entered config at (%d, %d), want (0, 0)", row, slot)
	}
	// Move to slot 1 on subRow 0, then j steps to subRow 1 slot 5 within choice7 (still row 0!).
	md = md.move(1, "slot").move(1, "row")
	if row, slot := md.ConfigIndex(); row != 0 || slot != 5 {
		t.Fatalf("j inside wrapped rule = (%d, %d), want (0, 5)", row, slot)
	}
	// j from subRow 1 slot 5 crosses to rule 1 (note) slot 1.
	md = md.move(1, "row")
	if row, slot := md.ConfigIndex(); row != 1 || slot != 1 {
		t.Fatalf("j from wrapped rule bottom = (%d, %d), want (1, 1)", row, slot)
	}
	// k from rule 1 slot 1 returns to last visual row of rule 0 (slot 5)!
	md = md.move(-1, "row")
	if row, slot := md.ConfigIndex(); row != 0 || slot != 5 {
		t.Fatalf("k from rule 1 slot 1 = (%d, %d), want (0, 5)", row, slot)
	}
	// k from subRow 1 slot 5 steps up to subRow 0 slot 1 within rule 0.
	md = md.move(-1, "row")
	if row, slot := md.ConfigIndex(); row != 0 || slot != 1 {
		t.Fatalf("k inside wrapped rule = (%d, %d), want (0, 1)", row, slot)
	}
	// k from subRow 0 of rule 0 crosses back up to QueryBadges bottom row (badge 1, clamped from col 1).
	md = md.move(-1, "row")
	if md.Zone() != QueryBadges || md.BadgeIndex() != 1 {
		t.Fatalf("k from rule 0 top = (zone=%v, badge=%d), want (QueryBadges, 1)", md.Zone(), md.BadgeIndex())
	}

	// Verify 5-option text rule (slot 4) -> 7-option choice rule (perRow=4) clamps to visual row 0 (slot 3).
	textThenChoice := NewRecordSet(nil, nil).WithFields([]Field{
		{Name: "note", Label: "Note", Kind: FieldText},
		fields[0],
	})
	tcDraft, err := NewNav("Items", textThenChoice).QueryDraft(QueryFilter, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	// Badges order: choice7 (0), note (1). Toggle note first so rule 0 is note (5 opts) and rule 1 is choice7 (7 opts).
	tcDraft = tcDraft.move(1, "row").move(1, "row").toggle() // badge 1 (note) -> rule 0
	tcDraft = tcDraft.move(-1, "row").toggle()               // badge 0 (choice7) -> rule 1
	tcDraft = tcDraft.move(1, "row").move(1, "row")          // enter QueryConfig rule 0 (note, 5 opts)
	tcDraft = tcDraft.move(4, "slot").move(1, "row")         // slot 4 -> rule 1 visual row 0 slot 3
	if row, slot := tcDraft.ConfigIndex(); row != 1 || slot != 3 {
		t.Fatalf("5-col slot 4 -> 4-col rule = (%d, %d), want (1, 3)", row, slot)
	}

	// 4. Test entering QueryConfig directly from QueryInput when Badges is empty.
	emptyBadges := fd.move(-1, "row").editText("nomatch", false)
	if len(emptyBadges.Badges()) != 0 {
		t.Fatalf("expected 0 matching badges, got %+v", emptyBadges.Badges())
	}
	emptyBadges = emptyBadges.move(1, "row")
	if row, slot := emptyBadges.ConfigIndex(); emptyBadges.Zone() != QueryConfig || row != 0 || slot != 0 {
		t.Fatalf("down from QueryInput with empty badges = (zone=%v, row=%d, slot=%d), want (QueryConfig, 0, 0)", emptyBadges.Zone(), row, slot)
	}
	// And k from QueryConfig row 0 with empty badges returns to QueryInput.
	if up := emptyBadges.move(-1, "row"); up.Zone() != QueryInput {
		t.Fatalf("up from QueryConfig with empty badges = zone %v, want QueryInput", up.Zone())
	}
}

func TestQueryDraftFullColumnUniverseAndVisibilityDeltas(t *testing.T) {
	schema := Schema{
		Kind:           "task",
		DefaultColumns: []string{"title", "workStatus"},
		Fields: []Field{
			{Name: "title", Label: "Title", Kind: FieldText},
			{Name: "workStatus", Label: "Status", Kind: FieldChoice},
			{Name: "starStatus", Label: "Star", Kind: FieldChoice},
			{Name: "parent", Label: "Parent", Kind: FieldRef, RefKind: "task"},
		},
	}
	rec := NewRecord(Ref{Kind: "task", ID: "t1"}, schema, Map{
		"title": "Alpha", "workStatus": "open", "starStatus": "starred", "extraNote": "secret",
	}, nil, nil)
	set := NewRecordSet([]Record{rec}, nil).WithFields(schema.Fields)
	nav := NewNav("Tasks", set)
	region := NewRegion(RegionSpec{ID: "tasks/list", Kind: RegionList, ViewKey: "table", Nav: nav})

	wantAll := []string{"title", "workStatus", "starStatus", "parent", "extraNote"}
	if got := region.QueryColumns(); !slices.Equal(got, wantAll) {
		t.Fatalf("QueryColumns() = %v, want %v", got, wantAll)
	}
	if got := nav.VisibleColumns(region.DefaultColumns()); !slices.Equal(got, []string{"title", "workStatus"}) {
		t.Fatalf("initial VisibleColumns = %v, want [title workStatus]", got)
	}

	draft, err := nav.QueryDraft(QueryShow, region.DefaultColumns(), false)
	if err != nil {
		t.Fatal(err)
	}
	if draft.VisibleCount() != 2 || draft.Count(QueryShow) != 3 {
		t.Fatalf("initial draft visibility = %d visible, %d hidden, want 2 visible, 3 hidden", draft.VisibleCount(), draft.Count(QueryShow))
	}
	if !draft.Selected("title") || !draft.Selected("workStatus") || draft.Selected("starStatus") || draft.Selected("extraNote") {
		t.Fatalf("unexpected initial selected states in #v: %+v", draft.Badges())
	}

	// Toggle non-default universal field starStatus and extra field extraNote ON, and default workStatus OFF.
	draft = draft.toggleBadge("starStatus").toggleBadge("extraNote").toggleBadge("workStatus")
	updated := nav.WithQuery(draft)
	if got := updated.HiddenColumns(); !slices.Equal(got, []string{"workStatus"}) {
		t.Fatalf("HiddenColumns = %v, want [workStatus]", got)
	}
	if got := updated.ShownColumns(); !slices.Equal(got, []string{"starStatus", "extraNote"}) {
		t.Fatalf("ShownColumns = %v, want [starStatus extraNote]", got)
	}
	if got := updated.VisibleColumns(region.DefaultColumns()); !slices.Equal(got, []string{"title", "starStatus", "extraNote"}) {
		t.Fatalf("VisibleColumns after toggle = %v, want [title starStatus extraNote]", got)
	}
	if got := updated.QuerySummary(QueryShow); got != "+starStatus, +extraNote, workStatus hidden" {
		t.Fatalf("QuerySummary(QueryShow) = %q", got)
	}

	// Show All makes every property visible.
	allDraft, err := updated.QueryDraft(QueryShow, region.DefaultColumns(), false)
	if err != nil {
		t.Fatal(err)
	}
	allNav := updated.WithQuery(allDraft.configure("show-all", ""))
	if got := allNav.VisibleColumns(region.DefaultColumns()); !slices.Equal(got, wantAll) {
		t.Fatalf("Show All VisibleColumns = %v, want %v", got, wantAll)
	}

	// Hide All hides every column.
	noneNav := allNav.WithQuery(allDraft.configure("hide-all", ""))
	if got := noneNav.VisibleColumns(region.DefaultColumns()); len(got) != 0 {
		t.Fatalf("Hide All VisibleColumns = %v, want empty", got)
	}

	// Only Selected keeps only matching columns (even a hidden non-default column).
	onlyDraft := allDraft.enterFilter().editText("extraNote", false).configure("only-selected", "")
	onlyNav := allNav.WithQuery(onlyDraft)
	if got := onlyNav.VisibleColumns(region.DefaultColumns()); !slices.Equal(got, []string{"extraNote"}) {
		t.Fatalf("Only Selected VisibleColumns = %v, want [extraNote]", got)
	}

	// Ctrl+R in #v restores defaults inside the draft.
	resetDraft := onlyDraft.resetMode()
	if resetDraft.VisibleCount() != 2 || !resetDraft.Selected("title") || !resetDraft.Selected("workStatus") || resetDraft.Selected("extraNote") {
		t.Fatalf("resetMode in #v did not restore defaults: visible=%d hidden=%v", resetDraft.VisibleCount(), resetDraft.hidden)
	}

	// ClearQuery (g R) restores exact default visible columns.
	cleared := onlyNav.ClearQuery()
	if got := cleared.VisibleColumns(region.DefaultColumns()); !slices.Equal(got, []string{"title", "workStatus"}) {
		t.Fatalf("ClearQuery VisibleColumns = %v, want [title workStatus]", got)
	}
	if len(cleared.HiddenColumns()) != 0 || len(cleared.ShownColumns()) != 0 {
		t.Fatalf("ClearQuery left deltas: hidden=%v shown=%v", cleared.HiddenColumns(), cleared.ShownColumns())
	}

	// Grouped table without HasSections uses column visibility, NOT section visibility.
	grouped := NewGroupedNav("Related", NewGroup("Tasks", set))
	if grouped.HasSections() {
		t.Fatal("ordinary grouped nav must not report HasSections")
	}
	gDraft, err := grouped.QueryDraft(QueryShow, []string{"title"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if gDraft.sections || !gDraft.Selected("title") || gDraft.Selected("starStatus") {
		t.Fatalf("grouped table #v did not use column visibility: sections=%v badges=%+v", gDraft.sections, gDraft.Badges())
	}
	gUpdated := grouped.WithQuery(gDraft.toggleBadge("starStatus"))
	if got := gUpdated.VisibleColumns([]string{"title"}); !slices.Equal(got, []string{"title", "starStatus"}) {
		t.Fatalf("grouped table VisibleColumns after toggling hidden prop = %v, want [title starStatus]", got)
	}
}

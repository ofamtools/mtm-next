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
	draft, err := NewNav("Items", rows).QueryDraft(QueryFilter, []string{"title", "runStatus"})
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
	draft, err := NewNav("Tasks", rows).QueryDraft(QueryFilter, []string{"title", "parent"})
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

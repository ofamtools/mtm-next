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

package values

import (
	"slices"
	"testing"
)

func TestListFieldEditRoundTrip(t *testing.T) {
	field := Field{Kind: FieldList, Value: []any{"alpha", "beta"}}
	value, err := parseFieldText(field, field.DisplayText())
	if err != nil {
		t.Fatal(err)
	}
	got, ok := value.([]string)
	if want := []string{"alpha", "beta"}; !ok || !slices.Equal(got, want) {
		t.Errorf("edited list = %#v, want %v", value, want)
	}
}

func TestDetailFieldsOrderPopulatedBeforeUnset(t *testing.T) {
	schema := Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []Field{
			{Name: "title", Kind: FieldText},
			{Name: "defaultContextMd", Kind: FieldText},
			{Name: "workStatus", Kind: FieldChoice, Choices: []ChoiceOption{{Value: "open"}, {Value: "active"}, {Value: "done"}}},
			{Name: "forAgent", Kind: FieldBool},
			{Name: "parent", Kind: FieldRef, RefKind: "task"},
			{Name: "lane", Kind: FieldRef, RefKind: "lane"},
			{Name: "createdAt", Kind: FieldTime},
			{Name: "snoozedUntil", Kind: FieldTime},
		},
	}
	rec := NewRecord(Ref{Kind: "task", ID: "t1"}, schema, Map{
		"title":            "Auth token refresh",
		"defaultContextMd": "",
		"workStatus":       "active",
		"forAgent":         true,
		"parent":           Ref{Kind: "task", ID: "t0"},
		"lane":             nil,
		"createdAt":        "2026-12-08T02:22:09Z",
		"snoozedUntil":     "",
	}, nil, nil)

	var names []string
	for _, f := range rec.DetailFields() {
		names = append(names, f.Name)
	}
	want := []string{"forAgent", "title", "workStatus", "parent", "createdAt", "defaultContextMd", "lane", "snoozedUntil"}
	if !slices.Equal(names, want) {
		t.Fatalf("DetailFields order = %v, want %v", names, want)
	}
}

type formSaveSpy struct {
	RecordWriter
	field string
	value any
}

func (s *formSaveSpy) Patch(ref Ref, fields Map) (SaveResult, error) {
	var changed []string
	for k, v := range fields {
		s.field, s.value = k, v
		changed = append(changed, k)
	}
	return NewSaveResult(NewRecord(ref, Schema{}, fields, nil, s), 1, changed), nil
}

func TestEditFieldTextHumanizesPromptLabelAndSavesRawField(t *testing.T) {
	spy := &formSaveSpy{}
	schema := Schema{
		Kind: "task", Title: "Task", Plural: "Tasks",
		Fields: []Field{{Name: "defaultContextMd", Kind: FieldText}},
	}
	rec := NewRecord(Ref{Kind: "task", ID: "t1"}, schema, Map{"defaultContextMd": "old"}, nil, spy)
	region := NewRegion(RegionSpec{ID: "editor", Kind: RegionForm, Nav: NewNav("Edit", rec.AsSet())})
	page := NewPage(PageSpec{ID: "edit", Title: "Edit", FocusID: "editor", Regions: []Region{region}})
	screen := NewScreen(page, "default", Size{Width: 100, Height: 30})
	rs := NewRunState(screen, nil)

	rs = region.editFieldText(rs, rec, rec.Field("defaultContextMd"))
	edited, ok := rs.Screen().Top().Page().RegionByID("editor")
	if !ok {
		t.Fatal("editor region missing")
	}
	ti, has := edited.Input()
	if !has {
		t.Fatal("expected text input")
	}
	if ti.Label() != "Default context md" {
		t.Fatalf("input label = %q, want %q", ti.Label(), "Default context md")
	}
	rs = ti.Clear().Insert("updated").Submit(rs)
	if spy.field != "defaultContextMd" || spy.value != "updated" {
		t.Fatalf("saved (%q, %v), want (%q, %q)", spy.field, spy.value, "defaultContextMd", "updated")
	}
}

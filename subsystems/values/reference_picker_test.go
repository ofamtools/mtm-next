package values

import (
	"fmt"
	"slices"
	"testing"
)

type refPickerTestReader struct {
	schemas map[string]Schema
	records map[string][]Record
	queried []string
}

func (r *refPickerTestReader) Load(ref Ref) (Record, error) {
	for _, rec := range r.records[ref.Kind] {
		if rec.Ref() == ref {
			return rec, nil
		}
	}
	return Record{}, fmt.Errorf("not found: %s", ref)
}

func (r *refPickerTestReader) Query(spec QuerySpec) (RecordSet, error) {
	r.queried = append(r.queried, spec.Kind)
	return NewRecordSet(r.records[spec.Kind], r), nil
}

func (r *refPickerTestReader) Related(Ref, string) ([]Record, error) { return nil, nil }
func (r *refPickerTestReader) Schema(kind string) (Schema, bool) {
	s, ok := r.schemas[kind]
	return s, ok
}
func (r *refPickerTestReader) SchemaKinds() []string {
	out := make([]string, 0, len(r.schemas))
	for k := range r.schemas {
		out = append(out, k)
	}
	return out
}
func (r *refPickerTestReader) Rev() int64 { return 1 }

type refPickerTestLoader struct{}

func (refPickerTestLoader) Open(route Route) (Page, error) {
	items, _ := route.Params["items"].([]Map)
	rows := make([]Record, 0, len(items))
	for i, item := range items {
		rows = append(rows, NewRecord(Ref{Kind: "item", ID: fmt.Sprintf("i%d", i)}, Schema{}, item, nil, nil))
	}
	region := NewRegion(RegionSpec{
		ID:      route.View + "/list",
		Title:   Args(route.Params).String("title", "Pick"),
		Kind:    RegionList,
		ViewKey: "picker",
		Nav:     NewNav(Args(route.Params).String("title", "Pick"), NewRecordSet(rows, nil)),
	})
	return NewPage(PageSpec{
		ID:      route.Key(),
		Title:   Args(route.Params).String("title", "Pick"),
		Route:   route,
		Regions: []Region{region},
		FocusID: region.ID(),
		Loader:  refPickerTestLoader{},
	}), nil
}

func selectPickerRow(t *testing.T, rs RunState, rowIndex int) RunState {
	t.Helper()
	region, ok := rs.Screen().Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("picker has no focused region")
	}
	items := region.Nav().VisibleItems().Items()
	if rowIndex < 0 || rowIndex >= len(items) {
		t.Fatalf("picker row %d out of range (len=%d)", rowIndex, len(items))
	}
	return region.onSelect(rs, items[rowIndex])
}

func newRefPickerFixture() (*refPickerTestReader, Region, Screen) {
	reader := &refPickerTestReader{
		schemas: map[string]Schema{
			"project": {Kind: "project", Title: "Project", Plural: "Projects"},
			"task":    {Kind: "task", Title: "Task", Plural: "Tasks"},
		},
		records: map[string][]Record{
			"project": {
				NewRecord(Ref{Kind: "project", ID: "550e8400-e29b-41d4-a716-446655440000"}, Schema{Kind: "project", Title: "Project"}, Map{"title": "Builder Suite", "description": "Visual studio"}, nil, nil),
			},
			"task": {
				NewRecord(Ref{Kind: "task", ID: "9a7b6c5d-1111-2222-3333-444455556666"}, Schema{Kind: "task", Title: "Task"}, Map{"title": "Ship Wave 1A"}, nil, nil),
			},
		},
	}
	host := NewRegion(RegionSpec{ID: "form", Kind: RegionForm})
	page := NewPage(PageSpec{
		ID:      "editor",
		Regions: []Region{host},
		FocusID: "form",
		Reader:  reader,
		Loader:  refPickerTestLoader{},
	})
	screen := NewScreen(page, "", Size{Width: 80, Height: 24})
	return reader, host, screen
}

func TestPickReferenceTypedOneStepAndClear(t *testing.T) {
	t.Parallel()
	reader, host, screen := newRefPickerFixture()

	var pickedValue any = "sentinel"
	rs := host.PickReference(NewRunState(screen, nil), reader, "", "Parent Task", "task", func(state RunState, value any) RunState {
		pickedValue = value
		return state
	})
	if rs.Err() != nil {
		t.Fatalf("PickReference typed err = %v", rs.Err())
	}
	if len(rs.Screen().Layers()) != 2 {
		t.Fatalf("expected modal layer depth 2, got %d", len(rs.Screen().Layers()))
	}
	if !slices.Equal(reader.queried, []string{"task"}) {
		t.Fatalf("typed picker queried kinds %v, want [task]", reader.queried)
	}

	pickerRegion, _ := rs.Screen().Top().Page().FocusedRegion()
	items := pickerRegion.Nav().VisibleItems().Items()
	if len(items) != 2 {
		t.Fatalf("typed picker rows = %d, want 2 (1 task + Clear)", len(items))
	}
	if got := items[0].Field("title").DisplayText(); got != "Ship Wave 1A" {
		t.Fatalf("row 0 title = %q, want human title %q", got, "Ship Wave 1A")
	}
	if got := items[1].Field("title").DisplayText(); got != "Clear Parent Task" {
		t.Fatalf("row 1 title = %q, want %q", got, "Clear Parent Task")
	}

	// Selecting the record yields the exact typed Ref and closes the picker.
	afterPick := selectPickerRow(t, rs, 0)
	if len(afterPick.Screen().Layers()) != 1 {
		t.Fatalf("depth after pick = %d, want 1", len(afterPick.Screen().Layers()))
	}
	wantRef := Ref{Kind: "task", ID: "9a7b6c5d-1111-2222-3333-444455556666"}
	if got, ok := pickedValue.(Ref); !ok || got != wantRef {
		t.Fatalf("picked value = %#v, want %v", pickedValue, wantRef)
	}

	// Selecting Clear yields nil and closes the picker.
	pickedValue = "sentinel"
	afterClear := selectPickerRow(t, rs, 1)
	if len(afterClear.Screen().Layers()) != 1 {
		t.Fatalf("depth after clear = %d, want 1", len(afterClear.Screen().Layers()))
	}
	if pickedValue != nil {
		t.Fatalf("cleared value = %#v, want nil", pickedValue)
	}
}

func TestPickReferenceUntypedTwoStepAndClear(t *testing.T) {
	t.Parallel()
	reader, host, screen := newRefPickerFixture()

	var pickedValue any = "sentinel"
	rs := host.PickReference(NewRunState(screen, nil), reader, "", "Subject", "", func(state RunState, value any) RunState {
		pickedValue = value
		return state
	})
	if rs.Err() != nil {
		t.Fatalf("PickReference step 1 err = %v", rs.Err())
	}
	// Step 1 must NOT query any record kinds yet.
	if len(reader.queried) != 0 {
		t.Fatalf("step 1 queried %v before user picked a type", reader.queried)
	}
	step1Region, _ := rs.Screen().Top().Page().FocusedRegion()
	step1Items := step1Region.Nav().VisibleItems().Items()
	if len(step1Items) != 3 {
		t.Fatalf("step 1 rows = %d, want 3 (Projects, Tasks, Clear Subject)", len(step1Items))
	}
	if got := step1Items[0].Field("title").DisplayText(); got != "Projects" {
		t.Fatalf("step 1 row 0 = %q, want Projects", got)
	}

	// Clear right from step 1 sets nil without querying records.
	afterStep1Clear := selectPickerRow(t, rs, 2)
	if len(afterStep1Clear.Screen().Layers()) != 1 || pickedValue != nil {
		t.Fatalf("step 1 clear: depth=%d value=%#v, want depth=1 value=nil", len(afterStep1Clear.Screen().Layers()), pickedValue)
	}
	if len(reader.queried) != 0 {
		t.Fatalf("step 1 clear queried %v, want none", reader.queried)
	}

	// Choosing Projects on step 1 opens step 2 querying ONLY "project".
	pickedValue = "sentinel"
	step2 := selectPickerRow(t, rs, 0)
	if step2.Err() != nil || len(step2.Screen().Layers()) != 2 {
		t.Fatalf("step 2: err=%v depth=%d", step2.Err(), len(step2.Screen().Layers()))
	}
	if !slices.Equal(reader.queried, []string{"project"}) {
		t.Fatalf("step 2 queried %v, want [project]", reader.queried)
	}
	step2Region, _ := step2.Screen().Top().Page().FocusedRegion()
	step2Items := step2Region.Nav().VisibleItems().Items()
	if got := step2Items[0].Field("title").DisplayText(); got != "Builder Suite" {
		t.Fatalf("step 2 row 0 title = %q, want Builder Suite", got)
	}

	// Stepping back shows the types again, on the type that was chosen.
	if got := step2Region.Title(); got != "Subject › Project" {
		t.Fatalf("step 2 title = %q", got)
	}
	back := step2Region.stepBack(nil)
	if row, ok := back.Selected(); !ok || row.Field("type").DisplayText() != "project" || back.canStepBack() {
		t.Fatalf("stepped back to %q", row.Title())
	}

	// Selecting the project yields its exact Ref.
	done := selectPickerRow(t, step2, 0)
	if len(done.Screen().Layers()) != 1 {
		t.Fatalf("depth after step 2 pick = %d, want 1", len(done.Screen().Layers()))
	}
	wantRef := Ref{Kind: "project", ID: "550e8400-e29b-41d4-a716-446655440000"}
	if got, ok := pickedValue.(Ref); !ok || got != wantRef {
		t.Fatalf("picked value = %#v, want %v", pickedValue, wantRef)
	}
}

type refPickerTestWriter struct {
	savedField string
	savedValue any
}

func (w *refPickerTestWriter) Patch(ref Ref, fields Map) (SaveResult, error) {
	for k, v := range fields {
		w.savedField = k
		w.savedValue = v
	}
	return SaveResult{record: NewRecord(ref, Schema{}, fields, nil, w)}, nil
}
func (w *refPickerTestWriter) Relate(string, Ref, Ref) (SaveResult, error) { return SaveResult{}, nil }
func (w *refPickerTestWriter) Unrelate(string, Ref, Ref) (SaveResult, error) {
	return SaveResult{}, nil
}
func (w *refPickerTestWriter) Archive(Ref) (SaveResult, error) { return SaveResult{}, nil }
func (w *refPickerTestWriter) Restore(Ref) (SaveResult, error) { return SaveResult{}, nil }

func TestFormEditFieldInvokesPickReferenceForFieldRef(t *testing.T) {
	t.Parallel()
	reader, _, _ := newRefPickerFixture()
	writer := &refPickerTestWriter{}

	schema := Schema{
		Kind: "widget",
		Fields: []Field{
			{Name: "target", Label: "Target", Kind: FieldRef}, // untyped -> 2-step PickReference
		},
	}
	rec := NewRecord(Ref{Kind: "widget", ID: "w1"}, schema, Map{"title": "My Widget"}, reader, writer)
	form := NewRegion(RegionSpec{
		ID:   "form",
		Kind: RegionForm,
		Nav:  NewNav("Widget", rec.AsSet()),
	})
	page := NewPage(PageSpec{
		ID:      "edit",
		Regions: []Region{form},
		FocusID: "form",
		Reader:  reader,
		Loader:  refPickerTestLoader{},
	})
	screen := NewScreen(page, "", Size{Width: 80, Height: 24})

	var editCap Capability
	for _, cap := range form.Capabilities() {
		if cap.Name == "form.editField" {
			editCap = cap
		}
	}
	if editCap.Name == "" {
		t.Fatal("missing form.editField capability")
	}

	step1 := editCap.Apply(NewRunState(screen, nil), Args{"picker": "ref_picker", "choicePicker": "modal.picker"})
	if step1.Err() != nil || len(step1.Screen().Layers()) != 2 {
		t.Fatalf("form.editField step 1: err=%v depth=%d", step1.Err(), len(step1.Screen().Layers()))
	}
	// Pick "Tasks" (row 1: Projects=0, Tasks=1, Clear=2), then pick "Ship Wave 1A" (row 0).
	step2 := selectPickerRow(t, step1, 1)
	done := selectPickerRow(t, step2, 0)
	if done.Err() != nil || len(done.Screen().Layers()) != 1 {
		t.Fatalf("form.editField completion: err=%v depth=%d", done.Err(), len(done.Screen().Layers()))
	}
	wantRef := Ref{Kind: "task", ID: "9a7b6c5d-1111-2222-3333-444455556666"}
	if writer.savedField != "target" || writer.savedValue != wantRef {
		t.Fatalf("saved (%q, %#v), want (%q, %v)", writer.savedField, writer.savedValue, "target", wantRef)
	}
}

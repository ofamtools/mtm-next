package values

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
)

type containerTestStore struct {
	schemas map[string]Schema
	records map[Ref]Map
	rev     int64
}

func newContainerTestStore() *containerTestStore {
	return &containerTestStore{
		schemas: map[string]Schema{},
		records: map[Ref]Map{},
	}
}

func (s *containerTestStore) putSchema(schema Schema) {
	s.schemas[schema.Kind] = schema
}

func (s *containerTestStore) put(ref Ref, raw Map) Record {
	s.records[ref] = CopyJSONMap(raw)
	s.rev++
	return NewRecord(ref, s.schemas[ref.Kind], s.records[ref], s, s)
}

func (s *containerTestStore) Load(ref Ref) (Record, error) {
	raw, ok := s.records[ref]
	if !ok {
		return Record{}, fmt.Errorf("missing %s", ref)
	}
	return NewRecord(ref, s.schemas[ref.Kind], CopyJSONMap(raw), s, s), nil
}

func (s *containerTestStore) Query(spec QuerySpec) (RecordSet, error) {
	var out []Record
	for ref, raw := range s.records {
		if spec.Kind != "" && ref.Kind != spec.Kind {
			continue
		}
		out = append(out, NewRecord(ref, s.schemas[ref.Kind], CopyJSONMap(raw), s, s))
	}
	return NewRecordSet(out, s), nil
}

func (s *containerTestStore) Related(Ref, string) ([]Record, error) { return nil, nil }
func (s *containerTestStore) Schema(kind string) (Schema, bool) {
	sc, ok := s.schemas[kind]
	return sc, ok
}
func (s *containerTestStore) Rev() int64 { return s.rev }

func (s *containerTestStore) Patch(ref Ref, fields Map) (SaveResult, error) {
	cur := CopyJSONMap(s.records[ref])
	if cur == nil {
		cur = Map{}
	}
	maps.Copy(cur, CopyJSONMap(fields))
	s.records[ref] = cur
	s.rev++
	changed := make([]string, 0, len(fields))
	for k := range fields {
		changed = append(changed, k)
	}
	rec := NewRecord(ref, s.schemas[ref.Kind], CopyJSONMap(cur), s, s)
	return NewSaveResult(rec, s.rev, changed), nil
}

func (s *containerTestStore) Relate(string, Ref, Ref) (SaveResult, error)   { return SaveResult{}, nil }
func (s *containerTestStore) Unrelate(string, Ref, Ref) (SaveResult, error) { return SaveResult{}, nil }
func (s *containerTestStore) Archive(Ref) (SaveResult, error)               { return SaveResult{}, nil }
func (s *containerTestStore) Restore(Ref) (SaveResult, error)               { return SaveResult{}, nil }

type containerPickerLoader struct{}

func (containerPickerLoader) Open(route Route) (Page, error) {
	rawItems, _ := route.Params["items"].([]Map)
	recs := make([]Record, 0, len(rawItems))
	for i, item := range rawItems {
		ref := Ref{Kind: "option", ID: fmt.Sprintf("opt-%d", i)}
		recs = append(recs, NewRecord(ref, Schema{Kind: "option"}, CopyJSONMap(item), nil, nil))
	}
	title := Args(route.Params).String("title", "Pick")
	reg := NewRegion(RegionSpec{
		ID:      "picker",
		Title:   title,
		Kind:    RegionList,
		ViewKey: "picker",
		Nav:     NewNav(title, NewRecordSet(recs, nil)),
	})
	return NewPage(PageSpec{
		ID:      route.View,
		Route:   route,
		FocusID: reg.ID(),
		Regions: []Region{reg},
	}), nil
}

func verbFixtureStore() (*containerTestStore, Record) {
	store := newContainerTestStore()
	store.putSchema(Schema{
		Kind:  "verb",
		Title: "Verb",
		Fields: []Field{
			{Name: "id", Label: "ID", Kind: FieldText},
			{Name: "description", Label: "Description", Kind: FieldText},
			{Name: "tags", Label: "Tags", Kind: FieldList, ItemKind: FieldText},
			{
				Name:     "composedOf",
				Label:    "Composed of",
				Kind:     FieldList,
				ItemKind: FieldObject,
				ItemFields: []Field{
					{Name: "verb", Label: "Verb", Kind: FieldRef, RefKind: "verb"},
					{Name: "args", Label: "Args", Kind: FieldObject, KeyChoicesFrom: "verb.params"},
				},
			},
		},
	})
	store.put(Ref{Kind: "verb", ID: "route.open"}, Map{
		"id":          "route.open",
		"description": "Open route",
		"params": []any{
			Map{"name": "view", "type": "string"},
			Map{"name": "frame", "type": "int"},
			Map{"name": "replace", "type": "bool"},
		},
	})
	rec := store.put(Ref{Kind: "verb", ID: "work.dispatch"}, Map{
		"id":          "work.dispatch",
		"description": "Dispatch work",
		"tags":        []string{"alpha", "beta"},
		"composedOf": []any{
			Map{"verb": "pane.focus", "args": Map{"id": "p1"}},
			Map{"verb": "route.open", "args": Map{"view": "ofam", "customExtra": "keep-me"}},
		},
	})
	return store, rec
}

func mountDetailsScreen(store *containerTestStore, rec Record) Screen {
	reg := NewRegion(RegionSpec{
		ID:         "show",
		Title:      rec.HumanTitle(),
		Kind:       RegionDetail,
		ViewKey:    "show",
		ViewTraits: DefaultViewTraits("show"),
		Nav:        NewNav(rec.HumanTitle(), rec.AsSet()),
	})
	page := NewPage(PageSpec{
		ID:      "show-page",
		Route:   rec.Route("show"),
		FocusID: reg.ID(),
		Reader:  store,
		Loader:  containerPickerLoader{},
		Regions: []Region{reg},
	})
	return NewScreen(page, "default", Size{Width: 100, Height: 40})
}

func focusedRegion(t *testing.T, s Screen) Region {
	t.Helper()
	r, ok := s.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("no focused region")
	}
	return r
}

func findCap(caps []Capability, name string) (Capability, bool) {
	for _, c := range caps {
		if c.Name == name {
			return c, true
		}
	}
	return Capability{}, false
}

func invokeCap(t *testing.T, s Screen, name string, args Args) Screen {
	t.Helper()
	r := focusedRegion(t, s)
	cap, ok := findCap(r.Capabilities(), name)
	if !ok {
		names := make([]string, 0, len(r.Capabilities()))
		for _, c := range r.Capabilities() {
			names = append(names, c.Name)
		}
		t.Fatalf("capability %q not available (have %v)", name, names)
	}
	rs := cap.Apply(NewRunState(s, nil), args)
	if rs.Err() != nil {
		t.Fatalf("capability %q failed: %v", name, rs.Err())
	}
	return rs.Screen()
}

func focusDetailField(t *testing.T, s Screen, fieldName string) Screen {
	t.Helper()
	r := focusedRegion(t, s)
	active, ok := r.ActiveDetailRecord()
	if !ok {
		t.Fatal("no active detail record")
	}
	fields := active.DetailFields()
	for i, f := range fields {
		if f.Name == fieldName {
			return s.UpdateRegion(r.ID(), func(cur Region) Region {
				cur.formField = i
				return cur
			})
		}
	}
	t.Fatalf("field %q not found in %v", fieldName, fields)
	return s
}

func TestNestedFieldSchemaJSONRoundTrip(t *testing.T) {
	schema := Schema{
		Kind:  "template",
		Title: "Template",
		Fields: []Field{
			{
				Name:           "root",
				Label:          "Root",
				Kind:           FieldObject,
				ItemSchemaRef:  "template.part",
				KeyChoices:     []ChoiceOption{{Value: "gap", Label: "Gap"}},
				KeyChoicesFrom: "verb.params",
			},
			{
				Name:       "steps",
				Label:      "Steps",
				Kind:       FieldList,
				ItemKind:   FieldObject,
				ItemFields: []Field{{Name: "verb", Kind: FieldRef, RefKind: "verb"}},
			},
		},
		Defs: map[string][]Field{
			"template.part": {
				{
					Variants: map[string][]Field{
						"stack": {
							{Name: "kind", Kind: FieldText, Value: "stack"},
							{Name: "children", Kind: FieldList, ItemSchemaRef: "template.part"},
						},
						"leaf": {
							{Name: "kind", Kind: FieldText, Value: "leaf"},
							{Name: "viewKey", Kind: FieldText},
						},
					},
				},
			},
		},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Schema
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Fields[0].ItemSchemaRef != "template.part" || decoded.Fields[0].KeyChoicesFrom != "verb.params" {
		t.Fatalf("decoded field 0 = %+v", decoded.Fields[0])
	}
	if len(decoded.Fields[0].KeyChoices) != 1 || decoded.Fields[0].KeyChoices[0].Value != "gap" {
		t.Fatalf("decoded keyChoices = %+v", decoded.Fields[0].KeyChoices)
	}
	if decoded.Fields[1].ItemKind != FieldObject || len(decoded.Fields[1].ItemFields) != 1 {
		t.Fatalf("decoded field 1 = %+v", decoded.Fields[1])
	}
	if len(decoded.Defs["template.part"]) != 1 || len(decoded.Defs["template.part"][0].Variants) != 2 {
		t.Fatalf("decoded defs = %+v", decoded.Defs)
	}
}

func TestContainerMultiLevelEnterBackCursorAndAutoClear(t *testing.T) {
	store, rec := verbFixtureStore()
	s := mountDetailsScreen(store, rec)

	// Level 0 -> enter composedOf
	s = focusDetailField(t, s, "composedOf")
	rootCursor := focusedRegion(t, s).FormField()
	s = invokeCap(t, s, "property.enter", nil)

	r := focusedRegion(t, s)
	if !r.InContainer() || r.ContainerDepth() != 1 || r.ContainerKind() != "list" {
		t.Fatalf("depth 1 state: in=%v depth=%d kind=%q", r.InContainer(), r.ContainerDepth(), r.ContainerKind())
	}
	if got := r.ContainerTrail(); !slices.Equal(got, []string{"verb:work.dispatch", "composedOf"}) {
		t.Fatalf("trail depth 1 = %v", got)
	}

	// Level 1 -> focus [1] -> enter [1]
	s = focusDetailField(t, s, "1")
	s = invokeCap(t, s, "property.enter", nil)
	r = focusedRegion(t, s)
	if r.ContainerDepth() != 2 || r.ContainerKind() != "object" {
		t.Fatalf("depth 2 state: depth=%d kind=%q", r.ContainerDepth(), r.ContainerKind())
	}

	// Level 2 -> focus args -> enter args
	s = focusDetailField(t, s, "args")
	objCursor := focusedRegion(t, s).FormField()
	s = invokeCap(t, s, "property.enter", nil)
	r = focusedRegion(t, s)
	if r.ContainerDepth() != 3 || r.ContainerKind() != "object" {
		t.Fatalf("depth 3 state: depth=%d kind=%q", r.ContainerDepth(), r.ContainerKind())
	}
	wantTrail := []string{"verb:work.dispatch", "composedOf", "[1]", "args"}
	if got := r.ContainerTrail(); !slices.Equal(got, wantTrail) {
		t.Fatalf("trail depth 3 = %v, want %v", got, wantTrail)
	}
	if got := r.DetailTrail(); !slices.Equal(got, wantTrail) {
		t.Fatalf("DetailTrail depth 3 = %v, want %v", got, wantTrail)
	}

	// Undeclared key "customExtra" MUST be visible and editable (Law 1 & 4)
	active, _ := r.ActiveDetailRecord()
	if got := active.Field("customExtra").DisplayText(); got != "keep-me" {
		t.Fatalf("undeclared key = %q, want keep-me", got)
	}
	// Edit undeclared key via standard form.editField pipeline
	s = focusDetailField(t, s, "customExtra")
	s = invokeCap(t, s, "form.editField", nil)
	r = focusedRegion(t, s)
	in, ok := r.Input()
	if !ok {
		t.Fatal("form.editField did not open input on undeclared nested key")
	}
	rs := in.Clear().Insert("edited-undeclared").Submit(NewRunState(s, nil))
	if rs.Err() != nil {
		t.Fatalf("submit undeclared edit: %v", rs.Err())
	}
	s = rs.Screen()
	saved, _ := store.Load(rec.Ref())
	step1 := saved.Raw()["composedOf"].([]any)[1].(Map)
	if step1["args"].(Map)["customExtra"] != "edited-undeclared" {
		t.Fatalf("undeclared key not patched on root: %#v", step1)
	}

	// Pop back all 3 levels verifying cursor restoration at every level
	s = invokeCap(t, s, "property.back", nil)
	r = focusedRegion(t, s)
	if r.ContainerDepth() != 2 || r.FormField() != objCursor {
		t.Fatalf("back to depth 2: depth=%d cursor=%d (want %d)", r.ContainerDepth(), r.FormField(), objCursor)
	}
	s = invokeCap(t, s, "property.back", nil)
	r = focusedRegion(t, s)
	if r.ContainerDepth() != 1 || r.FormField() != 1 {
		t.Fatalf("back to depth 1: depth=%d cursor=%d (want 1)", r.ContainerDepth(), r.FormField())
	}
	s = invokeCap(t, s, "property.back", nil)
	r = focusedRegion(t, s)
	if r.InContainer() || r.ContainerDepth() != 0 || r.FormField() != rootCursor {
		t.Fatalf("back to root: in=%v depth=%d cursor=%d (want %d)", r.InContainer(), r.ContainerDepth(), r.FormField(), rootCursor)
	}

	// Switching region to a different root record Ref auto-clears containerPath
	s = invokeCap(t, s, "property.enter", nil)
	if !focusedRegion(t, s).InContainer() {
		t.Fatal("expected to be in container")
	}
	other, _ := store.Load(Ref{Kind: "verb", ID: "route.open"})
	s = s.UpdateRegion("show", func(cur Region) Region {
		cur.nav = NewNav(other.HumanTitle(), other.AsSet())
		return cur
	})
	r = focusedRegion(t, s)
	if r.InContainer() || r.ContainerDepth() != 0 || r.ContainerTrail() != nil {
		t.Fatalf("containerPath did not auto-clear on root Ref switch: in=%v depth=%d", r.InContainer(), r.ContainerDepth())
	}
}

func TestContainerAddItemFieldsDuplicateMoveRemove(t *testing.T) {
	store, rec := verbFixtureStore()
	s := mountDetailsScreen(store, rec)

	s = focusDetailField(t, s, "composedOf")
	s = invokeCap(t, s, "property.enter", nil)

	// Cursor at [0]: moveUp must NOT be available; moveDown MUST be available
	r := focusedRegion(t, s)
	if _, ok := findCap(r.Capabilities(), "property.moveUp"); ok {
		t.Fatal("property.moveUp should be omitted at index 0")
	}
	if _, ok := findCap(r.Capabilities(), "property.moveDown"); !ok {
		t.Fatal("property.moveDown should be available at index 0")
	}

	// property.add with ItemFields appends schema-default object below cursor [0] -> inserted at [1]
	s = invokeCap(t, s, "property.add", nil)
	r = focusedRegion(t, s)
	if r.FormField() != 1 {
		t.Fatalf("cursor after add = %d, want 1", r.FormField())
	}
	saved, _ := store.Load(rec.Ref())
	list := saved.Raw()["composedOf"].([]any)
	if len(list) != 3 {
		t.Fatalf("len after add = %d, want 3", len(list))
	}
	addedObj := list[1].(Map)
	if _, hasVerb := addedObj["verb"]; !hasVerb {
		t.Fatalf("added object missing schema default 'verb': %#v", addedObj)
	}
	if _, hasArgs := addedObj["args"].(Map); !hasArgs {
		t.Fatalf("added object missing schema default 'args' map: %#v", addedObj)
	}

	// property.duplicate on [0] deep-copies below cursor to [1]
	s = focusDetailField(t, s, "0")
	s = invokeCap(t, s, "property.duplicate", nil)
	r = focusedRegion(t, s)
	if r.FormField() != 1 {
		t.Fatalf("cursor after duplicate = %d, want 1", r.FormField())
	}
	saved, _ = store.Load(rec.Ref())
	list = saved.Raw()["composedOf"].([]any)
	if len(list) != 4 {
		t.Fatalf("len after duplicate = %d, want 4", len(list))
	}
	// Mutating duplicated nested map must NOT mutate original [0]
	s = invokeCap(t, s, "property.enter", nil) // enter [1]
	s = focusDetailField(t, s, "args")
	s = invokeCap(t, s, "property.enter", nil) // enter [1].args
	s = focusDetailField(t, s, "id")
	s = invokeCap(t, s, "form.editField", nil)
	in, _ := focusedRegion(t, s).Input()
	s = in.Clear().Insert("p2-dup").Submit(NewRunState(s, nil)).Screen()
	saved, _ = store.Load(rec.Ref())
	list = saved.Raw()["composedOf"].([]any)
	if list[0].(Map)["args"].(Map)["id"] != "p1" || list[1].(Map)["args"].(Map)["id"] != "p2-dup" {
		t.Fatalf("duplicate was not deep-copied: [0]=%#v [1]=%#v", list[0], list[1])
	}
	// Back to composedOf list
	s = invokeCap(t, s, "property.back", nil)
	s = invokeCap(t, s, "property.back", nil)

	// property.moveDown on [1] swaps with [2] and cursor follows to [2]
	s = focusDetailField(t, s, "1")
	s = invokeCap(t, s, "property.moveDown", nil)
	r = focusedRegion(t, s)
	if r.FormField() != 2 {
		t.Fatalf("cursor after moveDown = %d, want 2", r.FormField())
	}
	saved, _ = store.Load(rec.Ref())
	list = saved.Raw()["composedOf"].([]any)
	if list[2].(Map)["args"].(Map)["id"] != "p2-dup" {
		t.Fatalf("moveDown did not move item to [2]: %#v", list)
	}

	// property.moveUp on [2] swaps back to [1] and cursor follows to [1]
	s = invokeCap(t, s, "property.moveUp", nil)
	r = focusedRegion(t, s)
	if r.FormField() != 1 {
		t.Fatalf("cursor after moveUp = %d, want 1", r.FormField())
	}
	saved, _ = store.Load(rec.Ref())
	list = saved.Raw()["composedOf"].([]any)
	if list[1].(Map)["args"].(Map)["id"] != "p2-dup" {
		t.Fatalf("moveUp did not move item back to [1]: %#v", list)
	}

	// property.remove on last element clamps cursor cleanly
	s = focusDetailField(t, s, "3")
	if _, ok := findCap(focusedRegion(t, s).Capabilities(), "property.moveDown"); ok {
		t.Fatal("property.moveDown should be omitted at last element")
	}
	s = invokeCap(t, s, "property.remove", nil)
	r = focusedRegion(t, s)
	if r.FormField() != 2 {
		t.Fatalf("cursor after removing last item = %d, want 2", r.FormField())
	}
	saved, _ = store.Load(rec.Ref())
	if len(saved.Raw()["composedOf"].([]any)) != 3 {
		t.Fatalf("len after remove = %d, want 3", len(saved.Raw()["composedOf"].([]any)))
	}
}

func TestContainerAddVariantsAndRecursiveSchemaRef(t *testing.T) {
	store := newContainerTestStore()
	store.putSchema(Schema{
		Kind:  "template",
		Title: "Template",
		Fields: []Field{
			{Name: "id", Label: "ID", Kind: FieldText},
			{Name: "root", Label: "Root", Kind: FieldObject, ItemSchemaRef: "template.part"},
		},
		Defs: map[string][]Field{
			"template.part": {
				{
					Variants: map[string][]Field{
						"stack": {
							{Name: "kind", Kind: FieldText, Value: "stack"},
							{Name: "direction", Kind: FieldChoice, Choices: []ChoiceOption{{Value: "vertical"}, {Value: "horizontal"}}},
							{Name: "children", Kind: FieldList, ItemSchemaRef: "template.part"},
						},
						"leaf": {
							{Name: "kind", Kind: FieldText, Value: "leaf"},
							{Name: "viewKey", Kind: FieldText},
						},
					},
				},
			},
		},
	})
	rec := store.put(Ref{Kind: "template", ID: "t1"}, Map{
		"id":   "t1",
		"root": Map{"kind": "stack", "direction": "vertical", "children": []any{}},
	})
	s := mountDetailsScreen(store, rec)

	// Enter root -> enter children (empty recursive list!)
	s = focusDetailField(t, s, "root")
	s = invokeCap(t, s, "property.enter", nil)
	s = focusDetailField(t, s, "children")
	s = invokeCap(t, s, "property.enter", nil)

	// Inside empty container: property.back, property.add, property.editRaw MUST be available
	caps := focusedRegion(t, s).Capabilities()
	for _, want := range []string{"property.back", "property.add", "property.editRaw"} {
		if _, ok := findCap(caps, want); !ok {
			t.Fatalf("empty container missing %q", want)
		}
	}

	// property.add opens modal.picker with variant choices ["leaf", "stack"]
	s = invokeCap(t, s, "property.add", nil)
	if s.Top().Z() != 1 || s.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("expected modal.picker at Z=1, got Z=%d view=%q", s.Top().Z(), s.Top().Page().Route().View)
	}
	picker := focusedRegion(t, s)
	var variantTitles []string
	for _, item := range picker.Nav().Items().Items() {
		variantTitles = append(variantTitles, item.Title())
	}
	if !slices.Equal(variantTitles, []string{"leaf", "stack"}) {
		t.Fatalf("variant choices = %v, want [leaf stack]", variantTitles)
	}

	// Pick "stack" (second option)
	s = invokeCap(t, s, "list.down", nil)
	s = invokeCap(t, s, "list.accept", nil)
	if s.Top().Z() != 0 {
		t.Fatalf("modal did not close after picking variant: Z=%d", s.Top().Z())
	}
	saved, _ := store.Load(rec.Ref())
	children := saved.Raw()["root"].(Map)["children"].([]any)
	if len(children) != 1 {
		t.Fatalf("children len = %d, want 1", len(children))
	}
	child0 := children[0].(Map)
	if child0["kind"] != "stack" || child0["direction"] != "vertical" {
		t.Fatalf("inserted stack default = %#v", child0)
	}

	// Recurse into [0] -> children (depth 4!) and add a "leaf" variant
	s = invokeCap(t, s, "property.enter", nil) // [0]
	s = focusDetailField(t, s, "children")
	s = invokeCap(t, s, "property.enter", nil) // children (nested)
	s = invokeCap(t, s, "property.add", nil)
	// First option is "leaf"
	s = invokeCap(t, s, "list.accept", nil)
	saved, _ = store.Load(rec.Ref())
	nestedChildren := saved.Raw()["root"].(Map)["children"].([]any)[0].(Map)["children"].([]any)
	if len(nestedChildren) != 1 || nestedChildren[0].(Map)["kind"] != "leaf" {
		t.Fatalf("recursive nested variant add failed: %#v", nestedChildren)
	}
}

func TestContainerAddScalarList(t *testing.T) {
	store, rec := verbFixtureStore()
	s := mountDetailsScreen(store, rec)

	s = focusDetailField(t, s, "tags")
	s = invokeCap(t, s, "property.enter", nil)
	s = focusDetailField(t, s, "0")

	// property.add on scalar list opens TextInput
	s = invokeCap(t, s, "property.add", nil)
	in, ok := focusedRegion(t, s).Input()
	if !ok {
		t.Fatal("expected TextInput for scalar list add")
	}
	rs := in.Clear().Insert("inserted-tag").Submit(NewRunState(s, nil))
	if rs.Err() != nil {
		t.Fatal(rs.Err())
	}
	s = rs.Screen()
	saved, _ := store.Load(rec.Ref())
	got := saved.Raw()["tags"]
	if !reflect.DeepEqual(got, []string{"alpha", "inserted-tag", "beta"}) {
		t.Fatalf("tags after scalar add = %#v", got)
	}
	if focusedRegion(t, s).FormField() != 1 {
		t.Fatalf("cursor after scalar add = %d, want 1", focusedRegion(t, s).FormField())
	}
}

func TestContainerAddObjectKeyChoicesFromVerbParamsAndCustomFallback(t *testing.T) {
	store, rec := verbFixtureStore()
	s := mountDetailsScreen(store, rec)

	// Navigate to composedOf › [1] › args (sibling verb == "route.open" with params [view, frame, replace]; view already present!)
	s = focusDetailField(t, s, "composedOf")
	s = invokeCap(t, s, "property.enter", nil)
	s = focusDetailField(t, s, "1")
	s = invokeCap(t, s, "property.enter", nil)
	s = focusDetailField(t, s, "args")
	s = invokeCap(t, s, "property.enter", nil)

	// property.add opens modal.picker with remaining verb.params ["frame", "replace"] + "+ Custom key..."
	s = invokeCap(t, s, "property.add", nil)
	if s.Top().Z() != 1 || s.Top().Page().Route().View != "modal.picker" {
		t.Fatalf("expected modal.picker at Z=1, got Z=%d", s.Top().Z())
	}
	picker := focusedRegion(t, s)
	var options []string
	for _, item := range picker.Nav().Items().Items() {
		options = append(options, item.Title())
	}
	if !slices.Equal(options, []string{"frame", "replace", "+ Custom key..."}) {
		t.Fatalf("key picker options = %v, want [frame replace + Custom key...]", options)
	}

	// Pick "frame" (int param -> default 0)
	s = invokeCap(t, s, "list.accept", nil)
	if s.Top().Z() != 0 {
		t.Fatalf("picker did not close: Z=%d", s.Top().Z())
	}
	saved, _ := store.Load(rec.Ref())
	argsMap := saved.Raw()["composedOf"].([]any)[1].(Map)["args"].(Map)
	if v, ok := argsMap["frame"]; !ok || v != 0 {
		t.Fatalf("frame param not added with int default: %#v", argsMap)
	}

	// Now pick "+ Custom key..." -> pops picker and opens TextInput!
	s = invokeCap(t, s, "property.add", nil)
	s = invokeCap(t, s, "list.down", nil) // skip "replace" -> "+ Custom key..."
	s = invokeCap(t, s, "list.accept", nil)
	if s.Top().Z() != 0 {
		t.Fatalf("picker did not close on custom fallback: Z=%d", s.Top().Z())
	}
	in, ok := focusedRegion(t, s).Input()
	if !ok {
		t.Fatal("custom key fallback did not open TextInput")
	}
	rs := in.Clear().Insert("myCustomKey").Submit(NewRunState(s, nil))
	if rs.Err() != nil {
		t.Fatal(rs.Err())
	}
	s = rs.Screen()
	saved, _ = store.Load(rec.Ref())
	argsMap = saved.Raw()["composedOf"].([]any)[1].(Map)["args"].(Map)
	if _, ok := argsMap["myCustomKey"]; !ok {
		t.Fatalf("custom key not added: %#v", argsMap)
	}

	// Remove "myCustomKey" via property.remove
	s = focusDetailField(t, s, "myCustomKey")
	s = invokeCap(t, s, "property.remove", nil)
	saved, _ = store.Load(rec.Ref())
	argsMap = saved.Raw()["composedOf"].([]any)[1].(Map)["args"].(Map)
	if _, exists := argsMap["myCustomKey"]; exists {
		t.Fatalf("myCustomKey not removed: %#v", argsMap)
	}
}

func TestContainerEditRawLosslessJSON(t *testing.T) {
	store, rec := verbFixtureStore()
	s := mountDetailsScreen(store, rec)

	// Focus "tags" (a []string that DisplayText humanizes to "alpha, beta")
	s = focusDetailField(t, s, "tags")
	s = invokeCap(t, s, "property.editRaw", nil)
	in, ok := focusedRegion(t, s).Input()
	if !ok {
		t.Fatal("property.editRaw did not open TextInput")
	}
	// Must be lossless JSON, NEVER humanized "alpha, beta"!
	if in.Value() != `["alpha","beta"]` {
		t.Fatalf("editRaw prefill = %q, want lossless JSON [\"alpha\",\"beta\"]", in.Value())
	}

	// Invalid JSON must fail cleanly without corrupting record
	badRS := in.Clear().Insert(`["broken"`).Submit(NewRunState(s, nil))
	if badRS.Err() == nil {
		t.Fatal("expected error for invalid JSON")
	}

	// Valid lossless JSON edit saves back
	okRS := in.Clear().Insert(`["alpha","beta","gamma,with,comma"]`).Submit(NewRunState(s, nil))
	if okRS.Err() != nil {
		t.Fatalf("editRaw submit failed: %v", okRS.Err())
	}
	saved, _ := store.Load(rec.Ref())
	want := []any{"alpha", "beta", "gamma,with,comma"}
	if !reflect.DeepEqual(saved.Raw()["tags"], want) {
		t.Fatalf("tags after editRaw = %#v, want %#v", saved.Raw()["tags"], want)
	}
}

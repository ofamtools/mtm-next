package values

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

type stubSettings struct {
	bools map[string]bool
}

func (s stubSettings) String(_, fallback string) string { return fallback }
func (s stubSettings) Int(_ string, fallback int) int   { return fallback }
func (s stubSettings) Bool(key string, fallback bool) bool {
	if v, ok := s.bools[key]; ok {
		return v
	}
	return fallback
}

type stubStructuredLoader struct {
	settings SettingsReader
}

func (l stubStructuredLoader) Open(route Route) (Page, error) {
	items, _ := route.Params["items"].([]Record)
	title := Args(route.Params).String("title", route.View)
	mode := "structured-object"
	if route.View == "list_editor" {
		mode = "structured-list"
	}
	region := NewRegion(RegionSpec{
		ID:       route.View + "/editor",
		Title:    title,
		Kind:     RegionForm,
		Mode:     mode,
		BaseMode: "browse",
		ViewKey:  route.View,
		ViewParams: Map{
			"objectEditor": "object_editor",
			"listEditor":   "list_editor",
		},
		Nav: NewNav(title, NewRecordSet(items, nil)),
	})
	return NewPage(PageSpec{
		ID:       route.View,
		Title:    title,
		Route:    route,
		FocusID:  region.ID(),
		Regions:  []Region{region},
		Settings: l.settings,
		Loader:   l,
	}), nil
}

func findCap(t *testing.T, r Region, name string) Capability {
	t.Helper()
	for _, cap := range r.Capabilities() {
		if cap.Name == name {
			return cap
		}
	}
	t.Fatalf("region %s missing capability %q", r.ID(), name)
	return Capability{}
}

func TestStructuredEditorStateObjectMutations(t *testing.T) {
	state := NewObjectEditorState("theme.scopePalettes", "Theme scope palettes", Map{
		"task":   "nord",
		"dark":   true,
		"nested": Map{"accent": "cyan"},
		"tags":   []any{"a", "b"},
	})
	entries := state.Entries()
	if len(entries) != 4 {
		t.Fatalf("entries = %d, want 4", len(entries))
	}
	// Deterministic sorted order: dark, nested, tags, task.
	wantKeys := []string{"dark", "nested", "tags", "task"}
	var gotKeys []string
	for _, e := range entries {
		gotKeys = append(gotKeys, e.Key)
	}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("keys = %v, want %v", gotKeys, wantKeys)
	}
	if entries[0].Kind != FieldBool || entries[1].Kind != FieldObject || !entries[1].Nested || entries[2].Kind != FieldList || !entries[2].Nested {
		t.Fatalf("unexpected entry kinds: %+v", entries)
	}

	// Toggle bool at index 0.
	toggled, ok := state.ToggleSelected()
	if !ok || toggled.Object["dark"] != false {
		t.Fatalf("toggle bool failed: ok=%t val=%v", ok, toggled.Object["dark"])
	}

	// Add entry, rename key, delete entry.
	added, err := toggled.AddEntry("lane", "solarized")
	if err != nil {
		t.Fatal(err)
	}
	if added.Object["lane"] != "solarized" {
		t.Fatalf("added lane = %v", added.Object["lane"])
	}
	renamed, err := added.RenameKey("project")
	if err != nil {
		t.Fatal(err)
	}
	if _, oldExists := renamed.Object["lane"]; oldExists || renamed.Object["project"] != "solarized" {
		t.Fatalf("rename failed: %+v", renamed.Object)
	}
	deleted, ok := renamed.DeleteSelected()
	if !ok {
		t.Fatal("delete returned false")
	}
	if _, exists := deleted.Object["project"]; exists {
		t.Fatalf("deleted key still present: %+v", deleted.Object)
	}

	// Raw JSON round-trip.
	raw, err := deleted.ApplyRawJSON(`{"portal":"dracula","enabled":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if raw.Object["portal"] != "dracula" || raw.Object["enabled"] != true {
		t.Fatalf("ApplyRawJSON = %+v", raw.Object)
	}
	if _, err := deleted.ApplyRawJSON(`[1,2,3]`); err == nil {
		t.Fatal("expected error applying array JSON to object editor")
	}
}

func TestStructuredEditorStateListMutations(t *testing.T) {
	state := NewListEditorState("tags", "Tags", []any{"alpha", "beta"})
	added, err := state.AddEntry("", "gamma")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(added.Value(), []any{"alpha", "beta", "gamma"}) {
		t.Fatalf("after add = %#v", added.Value())
	}
	movedUp, ok := added.MoveItem(-1)
	if !ok || movedUp.Cursor != 1 || !reflect.DeepEqual(movedUp.Value(), []any{"alpha", "gamma", "beta"}) {
		t.Fatalf("after moveUp = ok:%t cursor:%d val:%#v", ok, movedUp.Cursor, movedUp.Value())
	}
	edited, err := movedUp.EditEntry("GAMMA")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(edited.Value(), []any{"alpha", "GAMMA", "beta"}) {
		t.Fatalf("after edit = %#v", edited.Value())
	}
	movedDown, ok := edited.MoveItem(1)
	if !ok || movedDown.Cursor != 2 || !reflect.DeepEqual(movedDown.Value(), []any{"alpha", "beta", "GAMMA"}) {
		t.Fatalf("after moveDown = ok:%t cursor:%d val:%#v", ok, movedDown.Cursor, movedDown.Value())
	}
	deleted, ok := movedDown.DeleteSelected()
	if !ok || !reflect.DeepEqual(deleted.Value(), []any{"alpha", "beta"}) {
		t.Fatalf("after delete = ok:%t val:%#v", ok, deleted.Value())
	}
}

func TestRegionEditFieldObjectAndListPersistenceAndOptOut(t *testing.T) {
	spy := &formSaveSpy{}
	schema := Schema{
		Kind: "setting", Title: "Setting", Plural: "Settings",
		Fields: []Field{
			{Name: "value", Label: "Scope palettes", Kind: FieldObject},
			{Name: "items", Label: "Items", Kind: FieldList},
		},
	}
	rec := NewRecord(Ref{Kind: "setting", ID: "theme.scopePalettes"}, schema, Map{
		"value": Map{"task": "nord", "enabled": true},
		"items": []any{"first", "second"},
	}, nil, spy)

	settings := stubSettings{bools: map[string]bool{"form.structuredJsonEditor": true}}
	loader := stubStructuredLoader{settings: settings}
	region := NewRegion(RegionSpec{
		ID:      "editor",
		Kind:    RegionForm,
		ViewKey: "edit",
		Nav:     NewNav("Edit", rec.AsSet()),
	})
	page := NewPage(PageSpec{
		ID: "edit", Title: "Edit", FocusID: "editor",
		Regions: []Region{region}, Settings: settings, Loader: loader,
	})
	screen := NewScreen(page, "default", Size{Width: 100, Height: 30})
	rs := NewRunState(screen, nil)

	// 1. Edit FieldObject -> opens object_editor modal.
	rs = region.editField(rs, rec, rec.Field("value"), Args{"objectEditor": "object_editor", "listEditor": "list_editor"})
	if rs.Err() != nil {
		t.Fatalf("open object_editor: %v", rs.Err())
	}
	if rs.Screen().Top().Z() != 1 || rs.Screen().ActiveRoute().View != "object_editor" {
		t.Fatalf("expected object_editor at Z=1, got Z=%d view=%s", rs.Screen().Top().Z(), rs.Screen().ActiveRoute().View)
	}

	// Toggle bool ("enabled" is index 0 in sorted order).
	ed, _ := rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "form.editField").Apply(rs, nil)
	gotMap, _ := spy.value.(Map)
	if spy.field != "value" || gotMap["enabled"] != false {
		t.Fatalf("toggle bool in object_editor saved (%q, %#v)", spy.field, spy.value)
	}

	// Add new entry via two-step prompt ("lane" -> "solarized").
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "structured.add").Apply(rs, nil)
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	keyIn, ok := ed.Input()
	if !ok {
		t.Fatal("expected key text input on structured.add")
	}
	rs = keyIn.Insert("lane").Submit(rs)
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	valIn, ok := ed.Input()
	if !ok {
		t.Fatal("expected value text input after submitting key")
	}
	rs = valIn.Insert("solarized").Submit(rs)
	gotMap, _ = spy.value.(Map)
	if gotMap["lane"] != "solarized" {
		t.Fatalf("after add entry saved %#v, want lane=solarized", gotMap)
	}

	// Rename "lane" -> "portal".
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "structured.rename").Apply(rs, Args{"key": "portal"})
	gotMap, _ = spy.value.(Map)
	if _, old := gotMap["lane"]; old || gotMap["portal"] != "solarized" {
		t.Fatalf("after rename saved %#v", gotMap)
	}

	// Delete "portal".
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "structured.delete").Apply(rs, nil)
	gotMap, _ = spy.value.(Map)
	if _, exists := gotMap["portal"]; exists {
		t.Fatalf("after delete saved %#v", gotMap)
	}

	// Pop object_editor and test FieldList -> list_editor.
	rs = rs.WithScreen(rs.Screen().Pop())
	rs = region.editField(rs, rec, rec.Field("items"), Args{"objectEditor": "object_editor", "listEditor": "list_editor"})
	if rs.Screen().Top().Z() != 1 || rs.Screen().ActiveRoute().View != "list_editor" {
		t.Fatalf("expected list_editor at Z=1, got Z=%d view=%s", rs.Screen().Top().Z(), rs.Screen().ActiveRoute().View)
	}
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "structured.add").Apply(rs, Args{"value": "third"})
	if !reflect.DeepEqual(spy.value, []any{"first", "second", "third"}) {
		t.Fatalf("after list add saved %#v", spy.value)
	}
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "structured.moveUp").Apply(rs, nil)
	if !reflect.DeepEqual(spy.value, []any{"first", "third", "second"}) {
		t.Fatalf("after list moveUp saved %#v", spy.value)
	}

	// 2. Opt-out setting form.structuredJsonEditor=false falls back to raw TextInput.
	offSettings := stubSettings{bools: map[string]bool{"form.structuredJsonEditor": false}}
	offPage := NewPage(PageSpec{
		ID: "edit", Title: "Edit", FocusID: "editor",
		Regions: []Region{region}, Settings: offSettings, Loader: stubStructuredLoader{settings: offSettings},
	})
	offRS := NewRunState(NewScreen(offPage, "default", Size{Width: 100, Height: 30}), nil)
	offRS = region.editField(offRS, rec, rec.Field("value"), Args{"objectEditor": "object_editor"})
	if offRS.Screen().Top().Z() != 0 {
		t.Fatalf("opt-out unexpectedly pushed modal: Z=%d", offRS.Screen().Top().Z())
	}
	editedReg, _ := offRS.Screen().Top().Page().RegionByID("editor")
	if _, hasInput := editedReg.Input(); !hasInput {
		t.Fatal("opt-out did not open fallback TextInput")
	}
}

func TestSynthesizeParamSchemaRecordAndExtractArgs(t *testing.T) {
	params := []ParamSpec{
		{Name: "title", Type: "string", Required: true},
		{Name: "enabled", Type: "bool"},
		{Name: "mode", Type: "enum", Enum: []string{"fast", "safe", "strict"}},
		{Name: "count", Type: "int"},
		{Name: "target", Type: "ref:task"},
		{Name: "meta", Type: "object"},
		{Name: "tags", Type: "list"},
	}
	schema := SynthesizeParamSchema("demo.run", params)
	if schema.Kind != "command.args" || schema.Title != "demo.run" || len(schema.Fields) != len(params) {
		t.Fatalf("unexpected schema: %+v", schema)
	}
	wantKinds := []FieldKind{FieldText, FieldBool, FieldChoice, FieldNumber, FieldRef, FieldObject, FieldList}
	for i, want := range wantKinds {
		if schema.Fields[i].Kind != want {
			t.Errorf("field[%d] (%s) kind = %q, want %q", i, schema.Fields[i].Name, schema.Fields[i].Kind, want)
		}
	}
	if schema.Fields[4].RefKind != "task" {
		t.Fatalf("target RefKind = %q, want task", schema.Fields[4].RefKind)
	}

	rec := SynthesizeParamRecord("demo.run", params, Args{"mode": "safe"})
	saved, err := rec.Set("title", "Deploy")
	if err != nil {
		t.Fatal(err)
	}
	rec = saved.Record()
	saved, err = rec.Set("enabled", true)
	if err != nil {
		t.Fatal(err)
	}
	rec = saved.Record()
	saved, err = rec.Set("count", float64(5))
	if err != nil {
		t.Fatal(err)
	}
	rec = saved.Record()
	saved, err = rec.Set("meta", Map{"env": "prod"})
	if err != nil {
		t.Fatal(err)
	}
	rec = saved.Record()
	saved, err = rec.Set("tags", []any{"v1", "v2"})
	if err != nil {
		t.Fatal(err)
	}
	rec = saved.Record()

	args, err := ExtractParamArgs(rec, params, Args{"mode": "safe"})
	if err != nil {
		t.Fatal(err)
	}
	want := Args{
		"title":   "Deploy",
		"enabled": true,
		"mode":    "safe",
		"count":   5,
		"meta":    Map{"env": "prod"},
		"tags":    []any{"v1", "v2"},
	}
	if !maps.EqualFunc(args, want, reflect.DeepEqual) {
		t.Fatalf("ExtractParamArgs = %#v, want %#v", args, want)
	}
}

func TestNestedObjectAndListEditingPropagatesToRootRecord(t *testing.T) {
	spy := &formSaveSpy{}
	schema := Schema{
		Kind: "task", Title: "Task", Plural: "Tasks",
		Fields: []Field{{Name: "metadata", Label: "Metadata", Kind: FieldObject}},
	}
	rec := NewRecord(Ref{Kind: "task", ID: "t1"}, schema, Map{
		"metadata": Map{
			"childMap":  Map{"accent": "cyan"},
			"childList": []any{"one"},
		},
	}, nil, spy)

	settings := stubSettings{bools: map[string]bool{"form.structuredJsonEditor": true}}
	loader := stubStructuredLoader{settings: settings}
	region := NewRegion(RegionSpec{ID: "editor", Kind: RegionForm, ViewKey: "edit", Nav: NewNav("Edit", rec.AsSet())})
	page := NewPage(PageSpec{ID: "edit", Title: "Edit", FocusID: "editor", Regions: []Region{region}, Settings: settings, Loader: loader})
	rs := NewRunState(NewScreen(page, "default", Size{Width: 100, Height: 30}), nil)

	// Open top-level object_editor (Z=1).
	rs = region.editField(rs, rec, rec.Field("metadata"), Args{"objectEditor": "object_editor", "listEditor": "list_editor"})
	if rs.Screen().Top().Z() != 1 {
		t.Fatalf("expected Z=1, got %d", rs.Screen().Top().Z())
	}

	// Sorted keys: childList (0), childMap (1). Edit childList (opens nested list_editor at Z=2).
	ed, _ := rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "form.editField").Apply(rs, nil)
	if rs.Screen().Top().Z() != 2 || rs.Screen().ActiveRoute().View != "list_editor" {
		t.Fatalf("expected nested list_editor at Z=2, got Z=%d view=%s", rs.Screen().Top().Z(), rs.Screen().ActiveRoute().View)
	}
	nestedList, _ := rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, nestedList, "structured.add").Apply(rs, Args{"value": "two"})
	rs = rs.WithScreen(rs.Screen().Pop()) // back to Z=1

	// Move to childMap (1) and open nested object_editor at Z=2.
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "form.nextField").Apply(rs, nil)
	ed, _ = rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, ed, "form.editField").Apply(rs, nil)
	if rs.Screen().Top().Z() != 2 || rs.Screen().ActiveRoute().View != "object_editor" {
		t.Fatalf("expected nested object_editor at Z=2, got Z=%d view=%s", rs.Screen().Top().Z(), rs.Screen().ActiveRoute().View)
	}
	nestedMap, _ := rs.Screen().Top().Page().FocusedRegion()
	rs = findCap(t, nestedMap, "structured.add").Apply(rs, Args{"key": "bold", "value": true})

	got, _ := spy.value.(Map)
	want := Map{
		"childList": []any{"one", "two"},
		"childMap":  Map{"accent": "cyan", "bold": true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("nested mutations saved %#v, want %#v", got, want)
	}
}

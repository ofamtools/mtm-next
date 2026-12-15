package subsystems_test

import (
	"reflect"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func findViewSwitch(t *testing.T, screen values.Screen, id string) values.Record {
	t.Helper()
	for _, row := range collectionRegion(t, screen).Nav().Items().Items() {
		if row.Ref().ID == id {
			return row
		}
	}
	t.Fatalf("switch %q not present", id)
	return values.Record{}
}

func focusViewSwitch(t *testing.T, p *subsystems.Prototype, screen values.Screen, id string) values.Screen {
	t.Helper()
	nav := collectionRegion(t, screen).Nav()
	i := slices.IndexFunc(nav.VisibleItems().Items(), func(row values.Record) bool { return row.Ref().ID == id })
	if i < 0 {
		t.Fatalf("switch %q not present", id)
	}
	delta := i - nav.Window().Cursor
	if delta > 0 {
		return relationCommand(t, p, screen, "list.down", values.Args{"count": delta})
	}
	return relationCommand(t, p, screen, "list.up", values.Args{"count": -delta})
}

func TestSwitchesApplySchemaFilterAndPreserveQuery(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	starred := createPortalRecord(t, proto, "task", values.Map{"title": "Ship starred", "workStatus": "active"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Ship plain", "workStatus": "active"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Ship done", "workStatus": "done"})
	mustSet(t, starred, "starStatus", "starred")
	screen := openQueryCollection(t, proto, values.Route{View: "index", Params: values.Map{"kind": "task"}}, "")
	screen = listKeys(t, proto, screen, "g", "f")
	screen = selectQueryBadge(t, proto, screen, "f", "workStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = toggleQueryChoiceOption(t, proto, screen, "workStatus", "active")
	screen = listKeys(t, proto, screen, "enter")

	screen = listKeys(t, proto, screen, "/", "S", "h", "i", "p", "enter")
	screen = relationCommand(t, proto, screen, "query.preset.toggle", values.Args{"id": "hide-done-tasks"})
	initial := collectionRegion(t, screen).Nav()
	screen = listKeys(t, proto, screen, "g", "e")
	wantPicker(t, screen, "modal.picker", "Switches")
	findViewSwitch(t, screen, "setting:list.typeBuffer.mode")
	findViewSwitch(t, screen, "preset:starred-only")
	const id = "filter:starStatus=starred"
	if got := findViewSwitch(t, screen, id).Field("state").DisplayText(); got != "[OFF]" {
		t.Fatalf("initial state = %q", got)
	}
	screen = focusViewSwitch(t, proto, screen, id)
	screen = listKeys(t, proto, screen, "space")
	selected, _ := collectionRegion(t, screen).Selected()
	if selected.Ref().ID != id || selected.Field("state").DisplayText() != "[ON]" {
		t.Fatalf("Space did not retain the toggled row: %v", selected.Raw())
	}
	screen = listKeys(t, proto, screen, "q")
	assertViewLayer(t, screen, "index", 0)
	nav := collectionRegion(t, screen).Nav()
	if nav.Filter().Query != "Ship" || !nav.QueryValueEnabled("workStatus", "active") ||
		!slices.Equal(nav.ActivePresets(), initial.ActivePresets()) {
		t.Fatalf("Switches replaced existing query: %+v", nav.Filter())
	}
	assertPresetRows(t, nav.VisibleItems().Items(), "task", "Ship starred")

	screen = listKeys(t, proto, screen, "g", "e")
	screen = focusViewSwitch(t, proto, screen, id)
	screen = listKeys(t, proto, screen, "enter", "esc")
	assertViewLayer(t, screen, "index", 0)
	nav = collectionRegion(t, screen).Nav()
	if !reflect.DeepEqual(nav.Filter().Rules(), initial.Filter().Rules()) ||
		!slices.Equal(nav.ActivePresets(), initial.ActivePresets()) {
		t.Fatalf("disabling the switch did not restore the initial expression: %+v", nav.Filter())
	}
	assertPresetRows(t, nav.VisibleItems().Items(), "task", "Ship plain", "Ship starred")
}

func TestSwitchesOnShowAndNestedPicker(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Detail"})
	ref := task.Ref()
	screen := openQueryCollection(t, proto, values.Route{View: "show", Ref: &ref}, "")
	screen = listKeys(t, proto, screen, "g", "e")
	wantPicker(t, screen, "modal.picker", "Switches")
	findViewSwitch(t, screen, "setting:show.hideEmpty")
	findViewSwitch(t, screen, "setting:show.alignColumns")
	before := proto.Config().Settings().String("show.layout", "")
	screen = focusViewSwitch(t, proto, screen, "setting:show.layout")
	screen = listKeys(t, proto, screen, "enter")
	if after := proto.Config().Settings().String("show.layout", ""); before == after {
		t.Fatalf("Show layout did not cycle from %q", before)
	}
	screen = listKeys(t, proto, screen, "g", "e")
	assertViewLayer(t, screen, "modal.picker", 2)
	findViewSwitch(t, screen, "setting:list.typeBuffer.mode")
	screen = listKeys(t, proto, screen, "esc", "esc")
	assertViewLayer(t, screen, "show", 0)
}

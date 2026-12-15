package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestExplorerCrossReference(t *testing.T) {
	t.Parallel()
	proto := subsystems.NewPrototype(openTestStore(t, "crossref.db"), nil)
	create := func(kind string, fields values.Map) values.Record {
		t.Helper()
		record, err := proto.Records().Create(kind, fields)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	left := create("task", values.Map{"title": "Alpha task", "privateFieldA": "left extra"})
	right := create("lane", values.Map{"title": "Beta lane", "privateFieldB": "right extra"})
	note := create("note", values.Map{"title": "Shared target"})
	for _, record := range []values.Record{left, right} {
		if _, err := record.Relate("crossref-example", note.Ref()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := right.Archive(); err != nil {
		t.Fatal(err)
	}

	page, err := proto.UI().Open(values.Route{View: "explorer", Params: values.Map{"kinds": []string{"task", "lane"}}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)
	nounPicker := listKeys(t, proto, origin, "C")
	assertViewLayer(t, nounPicker, "modal.picker", 1)
	cancelled := listKeys(t, proto, nounPicker, "esc")
	assertRouteLayer(t, cancelled, "explorer", 0)
	schemaDiff := listKeys(t, proto, nounPicker, "j", "enter")
	assertViewLayer(t, schemaDiff, "crossref", 1)
	if got := schemaDiff.Top().Page().Title(); !strings.Contains(got, "A noun:task") || !strings.Contains(got, "B noun:lane") {
		t.Fatalf("wrong schema pair: %s", got)
	}
	requireComparisonRow(t, schemaDiff, "Schema", "defaultColumns")
	requireComparisonRow(t, schemaDiff, "Property", "createdAt")

	// Load the ordinary Explorer preview, move into it, and pick an archived
	// record of a different kind through the same configured list binding.
	explorer, effects := collectionEvent(t, proto, origin, values.KeyEvent{})
	for _, effect := range effects {
		if effect.Kind == values.EffectPreviewSettle {
			explorer, _ = collectionEvent(t, proto, explorer, effect.AsSettleEvent())
		}
	}
	picker := listKeys(t, proto, explorer, "tab", "C")
	assertViewLayer(t, picker, "noun_picker", 1)
	if title := picker.Top().Page().Title(); title != "Compare Alpha task with" {
		t.Fatalf("picker title = %q", title)
	}
	wantSelected(t, picker, values.Ref{Kind: "noun", ID: "task"})
	picker = listKeys(t, proto, filterPicker(t, proto, picker, "lane"), "enter", "ctrl+t")
	if selected, ok := collectionRegion(t, picker).Selected(); !ok || selected.Ref() != right.Ref() {
		t.Fatal("record picker did not expose the archived lane")
	}
	diff := listKeys(t, proto, picker, "enter")
	assertViewLayer(t, diff, "crossref", 1)
	if layout := diff.Top().Page().Layout(); layout != "rows" {
		t.Fatalf("default comparison layout = %q", layout)
	}
	title := requireComparisonRow(t, diff, "Property", "title")
	if title.Field("A").DisplayText() != `"Alpha task"` || title.Field("B").DisplayText() != `"Beta lane"` {
		t.Fatalf("side-by-side values = %v", title.Raw())
	}
	requireComparisonRow(t, diff, "Property", "privateFieldA")
	requireComparisonRow(t, diff, "Property", "privateFieldB")
	edge := requireComparisonRow(t, diff, "Relation", "outgoing crossref-example "+note.Ref().String())
	if edge.Field("Status").DisplayText() != values.CrossRefSame.String() {
		t.Fatalf("shared edge = %v", edge.Raw())
	}

	diff = listKeys(t, proto, diff, "g", "f")
	diff = typeQueryBadgeFilter(t, proto, diff, "A")
	diff = listKeys(t, proto, diff, "ctrl+n", "space", "ctrl+n", "l", "l", "space")
	diff = prototypeKey(t, proto, diff, "paste", "Alpha task")
	diff = listKeys(t, proto, diff, "enter", "enter")
	nav := collectionRegion(t, diff).Nav()
	groups := slices.DeleteFunc(nav.Groups(), func(group values.Group) bool { return group.Items.Empty() })
	if nav.VisibleItems().Len() != 1 || len(groups) != 1 || groups[0].Label != values.CrossRefDifferent.String() {
		t.Fatalf("filter left %d rows in %v", nav.VisibleItems().Len(), groups)
	}
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(diff), target)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"A-only", "B-only", "SAME", "Alpha task", "Beta lane"} {
		if !strings.Contains(frame.String(), want) {
			t.Errorf("rendered comparison missing %q:\n%s", want, frame.String())
		}
	}
	if !slices.ContainsFunc(frame.Lines(), func(line string) bool {
		return strings.Contains(line, "Alpha task") && strings.Contains(line, "Beta lane")
	}) {
		t.Errorf("A and B values did not render on the same row:\n%s", frame.String())
	}
	inspected := listKeys(t, proto, diff, "enter")
	if focus := inspected.Top().Page().FocusID(); focus != diff.ActiveRoute().Key()+"/detail" {
		t.Errorf("Enter focused %s, want selected row detail", focus)
	}

	setSetting(t, proto, "explorer.crossref.pickerLayout", "split")
	assertViewLayer(t, listKeys(t, proto, taskIndexScreen(t, proto), "C"), "crossref_picker", 1)

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "explorer.crossref.layout"})
	if _, err := setting.Set("value", "columns"); err != nil {
		t.Fatal(err)
	}
	configured, err := proto.UI().Open(diff.ActiveRoute())
	if err != nil || configured.Layout() != "columns" {
		t.Fatalf("configured comparison layout = %q, error = %v", configured.Layout(), err)
	}
}

func requireComparisonRow(t *testing.T, screen values.Screen, dimension, name string) values.Record {
	t.Helper()
	rows := collectionRegion(t, screen).Nav().Items().Items()
	index := slices.IndexFunc(rows, func(row values.Record) bool {
		return row.Field("Dimension").DisplayText() == dimension && row.Field("Name").DisplayText() == name
	})
	if index < 0 {
		t.Fatalf("comparison lacks %s %s", dimension, name)
	}
	return rows[index]
}

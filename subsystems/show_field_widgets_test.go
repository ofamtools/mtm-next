package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func showWidgetScreen(t *testing.T, p *subsystems.Prototype, ref values.Ref) (values.Record, values.Screen) {
	t.Helper()
	rec := mustLoad(t, p.Config(), ref)
	page, err := p.UI().Open(rec.Route("show"))
	if err != nil {
		t.Fatal(err)
	}
	return rec, p.UI().Mount(page)
}

// showProperties indexes the Show node's property rows by field name.
func showProperties(t *testing.T, p *subsystems.Prototype, s values.Screen) map[string]detailsNode {
	t.Helper()
	out := map[string]detailsNode{}
	var walk func(detailsNode)
	walk = func(n detailsNode) {
		if name, ok := n.Facts["field"].(string); ok {
			out[name] = n
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(detailsShowNode(t, p, s))
	return out
}

func nodeText(n detailsNode) string {
	text, _ := n.Props["text"].(string)
	for _, child := range n.Children {
		text += "\n" + nodeText(child)
	}
	return text
}

func TestShowDrawsStructuredPropertiesWithWidgetTemplates(t *testing.T) {
	_, p := openPrototypeStore(t)
	rec, s := showWidgetScreen(t, p, values.Ref{Kind: "setting", ID: "status.glyphs"})
	props := showProperties(t, p, s)
	for _, f := range rec.DetailFields() {
		if _, ok := props[f.Name]; !ok {
			t.Fatalf("property %s is not on Show", f.Name)
		}
	}

	value := props["value"]
	if value.Facts["widget"] != "field-entries" || value.Facts["isContainer"] != true {
		t.Fatalf("object value facts = %v", value.Facts)
	}
	grid := value.Children[1]
	if grid.Facts["widgetTemplate"] != values.FieldWidgetObject || grid.Facts["entryCount"] != float64(31) {
		t.Fatalf("grid facts = %v", grid.Facts)
	}
	text := nodeText(grid)
	for _, want := range []string{"active", "●", "{31 keys} ▸"} {
		if !strings.Contains(text, want) {
			t.Fatalf("grid lacks %q:\n%s", want, text)
		}
	}
	if strings.HasPrefix(strings.TrimSpace(text), "{31 keys}") {
		t.Fatalf("grid is still a bare count badge:\n%s", text)
	}

	options := props["options"]
	if options.Facts["widget"] != "field-items" || !strings.Contains(nodeText(options.Children[1]), "∅ empty list") {
		t.Fatalf("empty list = %v %q", options.Facts, nodeText(options.Children[1]))
	}
}

func TestShowDrawsChoiceColorAndMultiWidgets(t *testing.T) {
	_, p := openPrototypeStore(t)

	_, s := showWidgetScreen(t, p, values.Ref{Kind: "setting", ID: "show.layout"})
	pills := showProperties(t, p, s)["value"]
	if pills.Facts["widget"] != "field-pills" {
		t.Fatalf("choice facts = %v", pills.Facts)
	}
	if row := pills.Children[1]; row.Facts["optionCount"] != float64(5) || row.Facts["selectedCount"] != float64(1) ||
		!strings.Contains(nodeText(row), "● dossier") || !strings.Contains(nodeText(row), "○ ledger") {
		t.Fatalf("pills = %v %q", row.Facts, nodeText(row))
	}

	_, s = showWidgetScreen(t, p, values.Ref{Kind: "setting", ID: "status.colors"})
	if grid := showProperties(t, p, s)["value"].Children[1]; grid.Facts["swatchCount"] != float64(2) {
		t.Fatalf("color swatches = %v", grid.Facts)
	}

	handlers, err := p.Config().Query(values.QuerySpec{Kind: "handler"})
	if err != nil || handlers.Empty() {
		t.Fatalf("handlers: %v", err)
	}
	handler := handlers.Items()[0]
	_, s = showWidgetScreen(t, p, handler.Ref())
	chips := showProperties(t, p, s)["mediaKinds"]
	if chips.Facts["widget"] != "field-chips" {
		t.Fatalf("multi facts = %v", chips.Facts)
	}
	row := chips.Children[1]
	selected := len(handler.Field("mediaKinds").Options())
	if row.Facts["optionCount"] != float64(selected) || !strings.Contains(nodeText(row), "○ ") {
		t.Fatalf("chips = %v %q", row.Facts, nodeText(row))
	}
}

func TestShowFieldWidgetsOptOutAndTemplateOverride(t *testing.T) {
	_, p := openPrototypeStore(t)
	_, s := showWidgetScreen(t, p, values.Ref{Kind: "setting", ID: "status.glyphs"})

	template := mustLoad(t, p.Config(), values.Ref{Kind: "template", ID: values.FieldWidgetObject})
	mustSet(t, template, "root", values.Map{"leaf": values.Map{"viewKey": "field-entries", "maxRows": 1}})
	grid := showProperties(t, p, s)["value"].Children[1]
	if shown, _ := grid.Facts["shownCount"].(float64); shown == 0 || shown >= 31 || !strings.Contains(nodeText(grid), "more") {
		t.Fatalf("edited template not applied: %v %q", grid.Facts, nodeText(grid))
	}

	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "show.fieldWidgets"}), "value", false)
	value := showProperties(t, p, s)["value"]
	if _, has := value.Facts["widget"]; has || value.Children[1].Props["text"] != "{31 keys} ▸" {
		t.Fatalf("opt-out still draws a widget: %v %v", value.Facts, value.Children[1].Props)
	}
}

func TestRecordOpenViewMakesRawShowPrimary(t *testing.T) {
	_, p := openPrototypeStore(t)
	lane, err := p.Records().Create("lane", values.Map{"title": "Routed lane"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := p.Records().Create("task", values.Map{"title": "Routed task"})
	if err != nil {
		t.Fatal(err)
	}
	view := func(rec values.Record) string {
		t.Helper()
		route, err := p.Config().DefaultRoute(rec, nil)
		if err != nil {
			t.Fatal(err)
		}
		return route.View
	}
	if view(lane) != "lane" || view(task) != "show" {
		t.Fatalf("primary routes = lane:%s task:%s", view(lane), view(task))
	}
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "record.openView"}), "value", "show")
	if view(lane) != "show" || view(task) != "show" {
		t.Fatalf("raw Show routes = lane:%s task:%s", view(lane), view(task))
	}
}

func TestInspectKeysOpenRawShowForFocusedRecord(t *testing.T) {
	_, p := openPrototypeStore(t)
	task, err := p.Records().Create("task", values.Map{"title": "Inspected task"})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []values.Route{
		{View: "index", SetSpec: &values.QuerySpec{Kind: "task"}},
		{View: "outline"},
	} {
		t.Run(route.View, func(t *testing.T) {
			page, err := p.UI().Open(route)
			if err != nil {
				t.Fatal(err)
			}
			s := listKeys(t, p, p.UI().Mount(page), "g", "i")
			top := s.Top().Page()
			if s.Top().Z() != 1 || top.Route().View != "details_modal" {
				t.Fatalf("g i opened %s at z%d", top.Route().View, s.Top().Z())
			}
			chain, _ := top.FocusedRegion()
			if rec, ok := chain.Selected(); !ok || rec.Ref() != task.Ref() {
				t.Fatalf("inspector opened on %v, want the focused %v", rec.Ref(), task.Ref())
			}
			props := showProperties(t, p, s)
			for _, f := range task.DetailFields() {
				if _, ok := props[f.Name]; !ok {
					t.Fatalf("raw Show lacks property %s", f.Name)
				}
			}
		})
	}
}

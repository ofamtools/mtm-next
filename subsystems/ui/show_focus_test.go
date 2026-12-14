package ui

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type showFocusGraph struct{ *fakeGraph }

func (g *showFocusGraph) Relations(from values.Ref) ([]values.RelativeRelation, error) {
	var out []values.RelativeRelation
	for _, ref := range g.edges[from] {
		out = append(out, values.RelativeRelation{Kind: "links", Direction: "outgoing", Target: ref})
	}
	return out, nil
}

func TestShowFocusRetainsPropertiesAndLiveNavigation(t *testing.T) {
	graph := &showFocusGraph{newFakeGraph()}
	graph.add("show.focus", "custom", values.Map{"title": "Custom focus", "targetKinds": []string{"lane"}, "propertyHints": []string{"status"}})
	schema := graph.schemas["task"]
	schema.Relations = []values.RelationSpec{{Kind: "links", Title: "Linked lanes", TargetKinds: []string{"lane"}}}
	schema.Fields = append(schema.Fields, values.Field{Name: "owner", Label: "Owner", Kind: values.FieldRef, RefKind: "lane"})
	graph.schemas["task"] = schema
	ref := values.Ref{Kind: "task", ID: "t1"}
	target := values.Ref{Kind: "lane", ID: "l1"}
	graph.raw[ref]["owner"] = target
	graph.edges[ref] = []values.Ref{target}
	rec, _ := graph.Load(ref)
	rec = rec.WithReader(graph)
	registry := NewViewRegistry(nil)
	for _, geometry := range []string{"dossier", "details", "classic", "ledger", "stacked"} {
		t.Run(geometry, func(t *testing.T) {
			props := rec.PresentProperties()
			active := slices.IndexFunc(props, func(p values.PropertyPresentation) bool { return p.Field().Name == "status" })
			node, err := registry.Build("show.custom", values.ViewInput{Record: &rec, Params: values.Map{"id": "focus", "layout": geometry, "properties": props, "active": active}})
			if err != nil {
				t.Fatal(err)
			}
			fields := rec.DetailFields()
			names := node.Props["propertyOrder"].([]string)
			if len(names) != len(fields) {
				t.Fatalf("properties %v, want %d", names, len(fields))
			}
			for _, field := range fields {
				if slices.Index(names, field.Name) < 0 || slices.Contains(names[slices.Index(names, field.Name)+1:], field.Name) {
					t.Fatalf("lost or duplicate %s: %v", field.Name, names)
				}
				property, ok := findNode(node, "focus/"+field.Name)
				if !ok || !property.Focusable {
					t.Fatalf("property %s lost edit focus", field.Name)
				}
			}
			if node.Props["focusTarget"] != "focus/status" {
				t.Fatalf("focus target: %v", node.Props)
			}
			selected, ok := findNode(node, "focus/status")
			if !ok || selected.Facts["selected"] != true || !selected.Focusable {
				t.Fatalf("status lost selection: %+v", selected)
			}
			if slices.Index(names, "status") > slices.Index(names, "extraNote") {
				t.Fatalf("focus not elevated: %v", names)
			}
			linked, ok := findNode(node, "focus/relations/outgoing/links/"+target.String())
			if !ok || linked.Ref == nil || linked.Ref.ID != target.ID {
				t.Fatalf("live target missing: %+v", node)
			}
			actions := viewtree.New(node, "", nil, nil, values.Screen{}).ActionsAt(linked.ID)
			if len(actions) != 1 || actions[0].Command.Verb != "route.open" || actions[0].Command.Args.String("ref", "") != target.String() {
				t.Fatalf("target actions: %+v", actions)
			}
			_, _, links := ochazukeui.CompileInlineRuns(linked.Props["runs"].([]ochazukeui.InlineRun), -1)
			if len(links) != 1 || links[0].Ref == nil || links[0].Ref.ID != target.ID {
				t.Fatalf("target not clickable: %+v", links)
			}
		})
	}
	graph.raw[target]["title"] = "Updated live lane"
	node, err := registry.Build("show.custom", values.ViewInput{Record: &rec})
	if err != nil {
		t.Fatal(err)
	}
	linked, ok := findNode(node, "show:"+ref.String()+"/relations/outgoing/links/"+target.String())
	if !ok || linked.Props["text"] != "↗ Updated live lane" {
		t.Fatalf("stale related title: %+v", linked)
	}
}

func TestShowFocusBareDetailFollowerUsesRecordSource(t *testing.T) {
	graph := newFakeGraph()
	graph.add("show.focus", "custom", values.Map{"title": "Custom", "propertyHints": []string{"status"}})
	views := NewViewRegistry(nil)
	loader := NewLoader(graph, nil, views)
	config := values.PageConfig{ID: "example", Regions: []values.RegionConfig{
		{ID: "items", Kind: values.RegionList, ViewKey: "table", Source: values.SourceConfig{From: values.SourceQuery, Kind: "task"}},
		{ID: "detail", Kind: values.RegionDetail, ViewKey: "show", Follows: "items"},
	}}
	page, err := loader.OpenConfig(config, values.Route{View: "example"})
	if err != nil {
		t.Fatal(err)
	}
	detail := page.Regions()[1]
	rec, ok := detail.Selected()
	if !ok || rec.Ref().ID != "t1" || !slices.Contains(detail.AvailableViews(), "show.custom") {
		t.Fatalf("bare follower: selected %v, views %v", rec.Ref(), detail.AvailableViews())
	}
	page = page.UpdateRegion(page.Regions()[0].ID(), func(r values.Region) values.Region {
		return r.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
	})
	page, err = page.SyncCollections()
	if err != nil {
		t.Fatal(err)
	}
	rec, ok = page.Regions()[1].Selected()
	if !ok || rec.Ref().ID != "t2" {
		t.Fatalf("changed follower: %v", rec.Ref())
	}
}

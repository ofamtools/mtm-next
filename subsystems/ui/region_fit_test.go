package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type regionFitGraph struct {
	*fakeGraph
	settingsQueries int
}

func (g *regionFitGraph) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if spec.Kind == "setting" {
		g.settingsQueries++
	}
	return g.fakeGraph.Query(spec)
}

func TestRegionFitFixture(t *testing.T) {
	var config values.PageConfig
	if err := json.Unmarshal([]byte(`{
		"id":"bands", "layout":"rows", "focus":"main",
		"regions":[
			{"id":"band","kind":"list","templateRef":"full","source":{"from":"query","kind":"task"},
			 "fit":{"rowsPerItem":4,"chrome":1,"max":6,"compactBelow":30,"compactRows":1,"compactTemplateRef":"compact"},
			 "collapseWhen":"params.closed || (settings.bands.mode != \"always\" && rows == 0)"},
			{"id":"main","kind":"list","viewKey":"table","source":{"from":"query","kind":"task"}},
			{"id":"bad","kind":"list","templateRef":"full","collapseWhen":"rows =="}
		]
	}`), &config); err != nil {
		t.Fatal(err)
	}
	graph := &regionFitGraph{fakeGraph: newFakeGraph()}
	graph.add("template", "full", values.Map{"root": values.Map{"leaf": "Full band"}})
	graph.add("template", "compact", values.Map{"root": values.Map{"leaf": "Compact band"}})
	graph.add("setting", "bands.mode", values.Map{"value": "always"})
	u := New(graph, nil)
	open := func(params values.Map) values.Page {
		t.Helper()
		page, err := u.loader.OpenConfig(config, values.Route{View: "bands", Params: params})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}

	page := open(nil)
	bandID, badID := page.Regions()[0].ID(), page.Regions()[2].ID()
	screen := u.Mount(page.Focus(bandID)).WithSize(values.Size{Width: 100, Height: 34})
	beforePaint := graph.settingsQueries
	full := u.Project(screen)
	band, ok := findNode(full.Root(), values.RegionNodeID(0, bandID))
	if !ok || band.Box.FixedH != 6 || !strings.Contains(jsonOf(t, band), "Full band") {
		t.Fatalf("full band = %+v, found = %t", band, ok)
	}
	_, geometry := ochazukeui.Render(full.Root(), ochazukeui.Theme{}, full.FocusID(), 100, 34)
	if rect, found := geometry.Rects[band.ID]; !found || rect.H != 6 {
		t.Fatalf("solved band rect = %v, found = %t", rect, found)
	}
	compact := u.Project(screen.WithSize(values.Size{Width: 100, Height: 29}))
	band, ok = findNode(compact.Root(), values.RegionNodeID(0, bandID))
	if !ok || band.Box.FixedH != 1 || !strings.Contains(jsonOf(t, band), "Compact band") {
		t.Fatalf("compact band = %+v, found = %t", band, ok)
	}
	atThreshold := u.Project(screen.WithSize(values.Size{Width: 100, Height: 30}))
	band, _ = findNode(atThreshold.Root(), values.RegionNodeID(0, bandID))
	if band.Box.FixedH != 6 {
		t.Fatalf("at compact threshold height = %d, want 6", band.Box.FixedH)
	}
	if _, ok := findNode(full.Root(), values.RegionNodeID(0, badID)); !ok ||
		len(full.Warnings()) != 1 || !strings.Contains(full.Warnings()[0], "collapseWhen") {
		t.Fatalf("bad guard visible = %t, warnings = %v", ok, full.Warnings())
	}

	if graph.settingsQueries != beforePaint {
		t.Fatal("projecting the bands read settings records")
	}

	closed := open(values.Map{"closed": true})
	collapsedID := closed.Regions()[0].ID()
	hidden := u.Project(u.Mount(closed.Focus(collapsedID)).WithSize(screen.Size()))
	if _, found := findNode(hidden.Root(), values.RegionNodeID(0, collapsedID)); found {
		t.Fatal("collapsed band occupied layout")
	}
	inspected, _ := findNode(hidden.Root(), values.LayerNodePrefix(0)+"page")
	regions, _ := inspected.Facts["regions"].(values.Map)
	facts, _ := regions[collapsedID].(values.Map)
	if facts["collapsed"] != true || !strings.Contains(hidden.FocusID(), closed.Regions()[1].ID()) {
		t.Fatalf("collapsed facts = %v, focus = %q", facts, hidden.FocusID())
	}

	config.Regions[0].Source.Where = values.Map{"status": "open"}
	oneRow := u.Project(u.Mount(open(nil)).WithSize(screen.Size()))
	band, ok = findNode(oneRow.Root(), values.RegionNodeID(0, bandID))
	if !ok || band.Box.FixedH != 5 {
		t.Fatalf("one row plus chrome: found = %t, height = %d, want 5", ok, band.Box.FixedH)
	}
	config.Regions[0].Source.Kind = "absent"
	empty := open(nil)
	if band := empty.Regions()[0]; band.Collapsed() {
		t.Fatal("settings.bands.mode = always should keep the empty band visible")
	}
	graph.raw[values.Ref{Kind: "setting", ID: "bands.mode"}]["value"] = "auto"
	if band := open(nil).Regions()[0]; !band.Collapsed() {
		t.Fatal("settings.bands.mode = auto should collapse the empty band")
	}
}

func TestRegionFitOmittedPreservesProjection(t *testing.T) {
	u := New(newFakeGraph(), nil)
	var config values.PageConfig
	if err := json.Unmarshal([]byte(`{"layout":"rows","regions":[
		{"id":"first","kind":"list","viewKey":"table","heightPct":30,"source":{"from":"query","kind":"task"}},
		{"id":"second","kind":"list","viewKey":"table","source":{"from":"query","kind":"task"}}
	]}`), &config); err != nil {
		t.Fatal(err)
	}
	page, err := u.loader.OpenConfig(config, values.Route{View: "classic"})
	if err != nil {
		t.Fatal(err)
	}
	tree := u.Project(u.Mount(page))
	root, _ := findNode(tree.Root(), values.LayerNodePrefix(0)+"page")
	if _, exists := root.Facts["regions"]; exists || len(tree.Warnings()) != 0 {
		t.Fatalf("legacy page gained geometry facts or warnings: %v, %v", root.Facts, tree.Warnings())
	}
	for i, want := range []int{30, 70} {
		region := page.Regions()[i]
		node, found := findNode(root, values.RegionNodeID(0, region.ID()))
		if !found || node.Box.FixedH != 0 || node.Box.Flex != want {
			t.Fatalf("region %q found = %t, box = %+v, want legacy flex %d", region.ID(), found, node.Box, want)
		}
	}
}

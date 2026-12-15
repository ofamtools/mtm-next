package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
	"testing"
)

func TestSearchEntranceGeometryIsAdapterIndependent(t *testing.T) {
	for _, key := range []string{"table", "primitive.input", "primitive.label"} {
		region := values.NewRegion(values.RegionSpec{ID: "example", ViewKey: key, ViewParams: values.Map{"contentWidth": 60, "contentAlign": "center", "contentHeight": 3, "contentVerticalAlign": "bottom"}})
		child := ochazukeui.ViewNode{ID: "content", Kind: ochazukeui.KindText}
		nodes := regionContentGeometry(region, "example", []ochazukeui.ViewNode{child}, 80)
		if len(nodes) != 2 || nodes[1].Box.FixedH != 3 {
			t.Fatalf("%s vertical geometry: %+v", key, nodes)
		}
		row := nodes[1].Children[0]
		if row.Kind != ochazukeui.KindHStack || len(row.Children) != 3 || row.Children[1].Box.FixedW != 60 || row.Children[1].Children[0].ID != "content" {
			t.Fatalf("%s horizontal geometry: %+v", key, row)
		}
	}
}

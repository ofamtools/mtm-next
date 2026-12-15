package ui

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	native "ofam.dev/ochazuke/ui"
)

func TestSwatchGridRendering(t *testing.T) {
	var records []values.Record
	for i, ch := range []string{"A", "界", "→", "B", "C"} {
		category := "One"
		if i > 2 {
			category = "Two"
		}
		records = append(records, values.NewRecord(values.Ref{Kind: "sample", ID: ch}, values.Schema{}, values.Map{"title": ch, "tile": ch, "category": category, "color": "#123456"}, nil, nil))
	}
	set := values.NewRecordSet(records, nil)
	nav := values.NewNav("samples", set)
	params := values.Map{"width": 7, "tileField": "tile", "groupBy": "category"}
	node, err := NewViewRegistry(nil).Build("swatch-grid", values.ViewInput{Nav: &nav, Params: params})
	if err != nil {
		t.Fatal(err)
	}
	if node.Facts["gridColumns"] != 2 || node.Facts["gridRows"] != 6 || node.Facts["tileCount"] != 5 {
		t.Fatalf("facts=%v", node.Facts)
	}
	if node.Children[0].Props["text"] != "One · 3" || node.Children[4].Props["text"] != "Two · 2" {
		t.Fatalf("headings=%v", node.Children)
	}
	tiles := node.Children[1].Children
	focused := tiles[0].Props["runs"].([]native.InlineRun)[0]
	unfocused := tiles[1].Props["runs"].([]native.InlineRun)[0]
	if focused.Bg != "accent" || unfocused.Bg != "swatch.tile" || focused.Tone != "swatch.glyph" {
		t.Fatalf("tones=%+v / %+v", focused, unfocused)
	}
	for _, tile := range tiles {
		if tile.Box.FixedW != 3 || tile.Props["textAlign"] != "center" {
			t.Fatalf("tile geometry=%+v", tile)
		}
	}

	if node.Props["focusTarget"] != node.Children[1].ID {
		t.Fatalf("scroll target=%v", node.Props)
	}
	params["width"] = 11
	params["tileBgField"] = "color"
	params["focused"] = false
	node, err = NewViewRegistry(nil).Build("swatch-grid", values.ViewInput{Nav: &nav, Params: params})
	if err != nil {
		t.Fatal(err)
	}
	if node.Facts["gridColumns"] != 3 {
		t.Fatal("responsive columns")
	}
	for _, row := range node.Children {
		for _, tile := range row.Children {
			runs := tile.Props["runs"].([]native.InlineRun)
			if len(runs) != 1 || runs[0].Bg != "#123456" {
				t.Fatalf("color bg=%+v", runs)
			}
		}
	}
}

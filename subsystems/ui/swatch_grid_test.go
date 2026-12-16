package ui

import (
	"fmt"
	"strings"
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

func swatchLanes() (values.Nav, []values.Record) {
	schema := values.Schema{Kind: "lane", SummaryField: "title", Fields: []values.Field{
		{Name: "title", Kind: values.FieldText},
		{Name: "laneStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
			{Value: "running", Icon: "▶", Tone: "state.working"},
			{Value: "done", Icon: "✓", Tone: "state.done"},
		}},
	}}
	var records []values.Record
	for i, status := range []string{"done", "running", "unknown"} {
		ref := values.Ref{Kind: "lane", ID: fmt.Sprintf("l%d", i)}
		records = append(records, values.NewRecord(ref, schema, values.Map{"title": "Lane " + ref.ID, "laneStatus": status}, richNoRead{}, nil))
	}
	return values.NewNav("lanes", values.NewRecordSet(records, nil)), records
}

// A lane tile is its lane: the tile node carries the record's ref, and its
// glyph and tone come from the schema's status column, repeated to fill the
// tile, so no page repeats a glyph map.
func TestSwatchGridGlyphTilesCarryRefs(t *testing.T) {
	nav, records := swatchLanes()
	params := values.Map{"width": 20, "tileWidth": 2, "tileGlyphField": "laneStatus", "focused": false}
	node, err := NewViewRegistry(nil).Build("swatch-grid", values.ViewInput{Nav: &nav, Params: params})
	if err != nil {
		t.Fatal(err)
	}
	tiles := node.Children[0].Children
	want := []native.InlineRun{{Text: "✓✓", Tone: "state.done"}, {Text: "▶▶", Tone: "state.working"}, {Text: "••", Tone: "text"}}
	for i, tile := range tiles {
		run := tile.Props["runs"].([]native.InlineRun)[0]
		if run.Text != want[i].Text || run.Tone != want[i].Tone {
			t.Fatalf("tile %d run=%+v, want %+v", i, run, want[i])
		}
		if tile.Ref == nil || tile.Ref.Kind != "lane" || tile.Ref.ID != records[i].Ref().ID {
			t.Fatalf("tile %d ref=%+v", i, tile.Ref)
		}
	}
}

// The caption renders once, for the selected tile, before paint; painting
// reads neither the composition nor the store, and the caption follows the
// selection.
func TestSwatchGridCaptionFollowsSelection(t *testing.T) {
	nav, _ := swatchLanes()
	registry := NewViewRegistry(nil)
	for _, cursor := range []int{0, 2} {
		nav := nav
		if cursor > 0 {
			nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: cursor})
		}
		c := &composition{templates: map[string]*part{"caption": {Leaf: "{{title}} · {{laneStatus}}"}}}
		in := values.ViewInput{Nav: &nav, Params: values.Map{"width": 20, "tileWidth": 2, "composition": c, "captionTemplateRef": "caption"}}
		registry.prepareSwatchCaption(in, nil, &viewPreparation{})
		delete(in.Params, "composition")
		node, err := buildSwatchGrid(in)
		if err != nil {
			t.Fatal(err)
		}
		captions := 0
		for _, child := range node.Children {
			if strings.HasSuffix(child.ID, "/caption") {
				captions++
				if want := fmt.Sprintf("Lane l%d", cursor); !strings.HasPrefix(fmt.Sprint(child.Props["text"]), want) {
					t.Fatalf("cursor %d caption=%v, want %s…", cursor, child.Props["text"], want)
				}
			}
		}
		if captions != 1 {
			t.Fatalf("cursor %d: %d captions", cursor, captions)
		}
	}
	in := values.ViewInput{Nav: &nav, Params: values.Map{"captionTemplateRef": "missing"}}
	registry.prepareSwatchCaption(in, nil, &viewPreparation{})
	if _, err := buildSwatchGrid(in); err == nil {
		t.Fatal("a missing caption template must report an error")
	}
}

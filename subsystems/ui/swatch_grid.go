package ui

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ui "ofam.dev/ochazuke/ui"
)

// buildSwatchGrid draws ordinary record fields with shared spatial geometry.
func buildSwatchGrid(in values.ViewInput) (ui.ViewNode, error) {
	args := values.Args(in.Params)
	items := inputSet(in)
	grid := values.NewGrid(items, in.Params, args.Int("width", 80))
	selected := 0
	if in.Nav != nil {
		selected = in.Nav.Window().Cursor
	}
	id := nodeID(in, "swatch-grid")
	width := max(1, args.Int("tileWidth", 3))
	gap := max(0, args.Int("tileGap", 1))
	var children []ui.ViewNode
	focus := ""
	for rowIndex, row := range grid.Rows() {
		rowID := fmt.Sprintf("%s/row/%d", id, rowIndex)
		node := textNode(rowID, "", "")
		node.Box = layout.Constraints{FixedH: 1}
		if row.Start < 0 {
			if row.Count > 0 {
				node.Props["text"] = fmt.Sprintf("%s · %d", row.Label, row.Count)
				node.Tone = "accent"
			}
		} else {
			node.Kind = ui.KindHStack
			node.Gap = gap
			for _, index := range row.Indices {
				rec, _ := items.At(index)
				bg, fg := args.String("tileTone", "swatch.tile"), args.String("tileFgTone", "text")
				if field := args.String("tileBgField", ""); field != "" {
					if color, ok := entrySwatch(rec.Field(field).DisplayText()); ok {
						bg = color
					}
				}
				if index == selected {
					focus = rowID
					if args.Bool("focused", true) {
						bg = args.String("focusBgTone", "accent")
						fg = args.String("focusFgTone", "swatch.glyph")
					}
				}
				text := rec.Field(args.String("tileField", "title")).DisplayText()
				node.Children = append(node.Children, ui.ViewNode{
					ID: fmt.Sprintf("%s/tile/%d", id, index), Kind: ui.KindText,
					Box:   layout.Constraints{FixedW: width, FixedH: 1},
					Props: map[string]any{"text": text, "textAlign": "center", "runs": []ui.InlineRun{{Text: text, Tone: fg, Bg: bg}}},
				})
			}
		}
		children = append(children, node)
	}
	if len(children) == 0 {
		children = append(children, textNode(id+"/empty", "No matching items.", "muted"))
	}
	return ui.ViewNode{ID: id, Kind: ui.KindScroll, Focusable: true, Traits: []string{"scroll", "nav"}, Children: children, Props: map[string]any{"focusTarget": focus}, Facts: grid.Facts(selected)}, nil
}

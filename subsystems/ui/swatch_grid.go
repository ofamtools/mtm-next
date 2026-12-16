package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ui "ofam.dev/ochazuke/ui"
)

// paramSwatchCaption carries the selected tile's caption, rendered from
// captionTemplateRef before paint so painting never reads the store.
const paramSwatchCaption = "_swatchCaption"

type preparedSwatchCaption struct {
	ref  values.Ref
	node ui.ViewNode
	err  error
}

// prepareSwatchCaption renders captionTemplateRef once, for the selected
// tile's record, through the region's composition.
func (r *ViewRegistry) prepareSwatchCaption(in values.ViewInput, _ *values.Region, prep *viewPreparation) {
	ref := values.Args(in.Params).String("captionTemplateRef", "")
	if ref == "" {
		return
	}
	rec, ok := inputSet(in).At(swatchSelected(in))
	if !ok {
		return
	}
	c := r.compositionForInput(in)
	if c == nil || c.templates[ref] == nil {
		in.Params[paramSwatchCaption] = preparedSwatchCaption{ref: rec.Ref(), err: fmt.Errorf("swatch caption template %q not loaded", ref)}
		return
	}
	build := func(key string, leaf values.ViewInput, _ bool) (ui.ViewNode, error) { return r.build(key, leaf, prep) }
	node, err := c.render(c.templates[ref], nodeID(in, "swatch-grid")+"/caption", templateRecordInput(in, rec), build, true)
	in.Params[paramSwatchCaption] = preparedSwatchCaption{ref: rec.Ref(), node: node, err: err}
}

func swatchSelected(in values.ViewInput) int {
	if in.Nav != nil {
		return in.Nav.Window().Cursor
	}
	return 0
}

// buildSwatchGrid draws ordinary record fields with shared spatial geometry.
// Every tile carries its record's ref, so a tile is that record for inspect,
// actions and yank.
func buildSwatchGrid(in values.ViewInput) (ui.ViewNode, error) {
	args := values.Args(in.Params)
	items := inputSet(in)
	grid := values.NewGrid(items, in.Params, args.Int("width", 80))
	selected := swatchSelected(in)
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
				text := rec.Field(args.String("tileField", "title")).DisplayText()
				if field := args.String("tileGlyphField", ""); field != "" {
					text, fg = swatchGlyph(rec.Field(field), width, fg)
				}
				if index == selected {
					focus = rowID
					if args.Bool("focused", true) {
						bg = args.String("focusBgTone", "accent")
						fg = args.String("focusFgTone", "swatch.glyph")
					}
				}
				node.Children = append(node.Children, ui.ViewNode{
					ID: fmt.Sprintf("%s/tile/%d", id, index), Kind: ui.KindText, Ref: coreRef(rec.Ref()),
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
	if caption, ok := in.Params[paramSwatchCaption].(preparedSwatchCaption); ok {
		if caption.err != nil {
			return ui.ViewNode{}, caption.err
		}
		if rec, found := items.At(selected); found && rec.Ref() == caption.ref {
			children = append(children, caption.node)
		}
	}
	return ui.ViewNode{ID: id, Kind: ui.KindScroll, Focusable: true, Traits: []string{"scroll", "nav"}, Children: children, Props: map[string]any{"focusTarget": focus}, Facts: grid.Facts(selected)}, nil
}

// swatchGlyph takes a tile's glyph and tone from the noun schema's status
// column for the field's value, the same icon and tone every other status
// view shows. A one-glyph icon repeats to fill the tile.
func swatchGlyph(field values.Field, width int, fallbackTone string) (string, string) {
	glyph, tone := "•", fallbackTone
	if choice, ok := field.Choice(); ok {
		if choice.Icon != "" {
			glyph = choice.Icon
		}
		if choice.Tone != "" {
			tone = choice.Tone
		}
	}
	if utf8.RuneCountInString(glyph) == 1 && graphRuneWidth([]rune(glyph)[0]) == 1 {
		glyph = strings.Repeat(glyph, width)
	}
	return glyph, tone
}

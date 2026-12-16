package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const paramOutlineGutters = "_outlineGutters"

type preparedOutlineGutters struct {
	cells map[values.Ref][]ochazukeui.GutterCell
	err   error
}

type outlineGutterKey struct {
	focus  values.Ref
	refs   []values.Ref
	config string
}

func hasOutlineGutters(in values.ViewInput) bool {
	return in.Params["rowGutters"] != nil && values.Args(in.Params).Bool("rowGuttersEnabled", true)
}

func prepareOutlineGutters(in values.ViewInput, _ *values.Region, prep *viewPreparation) {
	if prep == nil || !hasOutlineGutters(in) || in.Nav == nil || in.Nav.GroupField() != "" {
		return
	}
	outline, ok := in.Nav.Outline()
	if !ok {
		return
	}
	set := in.Nav.VisibleItems()
	if in.Input != nil {
		if preview, _, ok := in.Nav.OutlineInputPreview(*in.Input); ok {
			outline, set = preview, preview.Visible()
		}
	}
	records := set.Items()
	encoded, err := json.Marshal(in.Params["rowGutters"])
	if err != nil {
		return
	}
	refs := make([]values.Ref, len(records))
	for i, rec := range records {
		refs[i] = rec.Ref()
	}
	key := outlineGutterKey{focus: outline.FocusRef(), refs: refs, config: string(encoded)}
	in.Params[paramOutlineGutters] = prepareValue(prep, in, paramOutlineGutters, outline.FocusRef(), key, func() preparedOutlineGutters {
		cells, err := projectOutlineGuttersEncoded(outline, records, encoded)
		return preparedOutlineGutters{cells: cells, err: err}
	})
}

func (r *ViewRegistry) buildOutlineTree(in values.ViewInput, outline values.Outline, set values.RecordSet, selected int) (ochazukeui.ViewNode, error) {
	records := set.Items()
	tree := outlineProjection{outline: outline, records: records, input: in, views: r}
	if hasOutlineGutters(in) {
		var (
			gutters map[values.Ref][]ochazukeui.GutterCell
			err     error
		)
		if prepared, ok := in.Params[paramOutlineGutters].(preparedOutlineGutters); ok {
			gutters, err = prepared.cells, prepared.err
		} else {
			gutters, err = projectOutlineGutters(outline, records, in.Params["rowGutters"])
		}
		if err != nil {
			return ochazukeui.ViewNode{}, err
		}
		tree.gutters = gutters
	}
	nodes := tree.nodes(0)
	if empty := values.Args(in.Params).String("emptyText", ""); len(nodes) == 0 && empty != "" {
		nodes = []ochazukeui.TreeNode{{Label: empty, Tone: "muted"}}
	}
	node := r.treeView(in, "tree", nodes, set.Len())
	if len(tree.gutters) > 0 {
		node.Props["gutter"] = true
	}
	node.Props["active"], node.Props["selected"] = selected, selected
	return node, nil
}

func projectOutlineGutters(outline values.Outline, rows []values.Record, config any) (map[values.Ref][]ochazukeui.GutterCell, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("outline row gutters: %w", err)
	}
	return projectOutlineGuttersEncoded(outline, rows, encoded)
}

func projectOutlineGuttersEncoded(outline values.Outline, rows []values.Record, encoded []byte) (map[values.Ref][]ochazukeui.GutterCell, error) {
	var columns []values.OutlineGutterColumn
	if err := json.Unmarshal(encoded, &columns); err != nil {
		return nil, fmt.Errorf("outline row gutters: %w", err)
	}
	projected, err := outline.ProjectGutters(rows, columns)
	if err != nil {
		return nil, err
	}
	gutters := make(map[values.Ref][]ochazukeui.GutterCell, len(projected))
	visible := false
	for ref, valuesByColumn := range projected {
		var cells []ochazukeui.GutterCell
		for i, value := range valuesByColumn {
			visible = visible || value.Label != ""
			if i > 0 {
				cells = append(cells, ochazukeui.GutterCell{})
			}
			cells = append(cells, outlineGutterCells(value, columns[i].Width)...)
		}
		gutters[ref] = cells
	}
	if !visible {
		return nil, nil
	}
	return gutters, nil
}

// The tree reserves one display cell per glyph. Pad every configured column
// to its exact width, and use an ellipsis when a glyph cannot fit its cell.
func outlineGutterCells(value values.ChoiceOption, width int) []ochazukeui.GutterCell {
	if width <= 0 {
		return nil
	}
	label := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value.Label)
	cells := make([]ochazukeui.GutterCell, width)
	i := 0
	for _, r := range truncDisplay(label, width) {
		switch graphRuneWidth(r) {
		case 0:
			if i > 0 && unicode.IsMark(r) {
				cells[i-1].Glyph += string(r)
			}
		case 1:
			cells[i] = ochazukeui.GutterCell{Glyph: string(r), Tone: value.Tone}
			i++
		default:
			cells[i] = ochazukeui.GutterCell{Glyph: "…", Tone: value.Tone}
			return cells
		}
	}
	return cells
}

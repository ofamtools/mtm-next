package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const paramOutlineGutters = "_outlineGutters"

type preparedOutlineGutters struct {
	cells map[values.Ref][]ochazukeui.GutterCell
	right map[values.Ref][]ochazukeui.TreeMeta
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
	if prep == nil || !hasOutlineGutters(in) {
		return
	}
	outline, records, ok := outlineVisibleRecords(in)
	if !ok {
		return
	}
	encoded, err := outlineGutterConfig(in)
	if err != nil {
		return
	}
	refs := make([]values.Ref, len(records))
	for i, rec := range records {
		refs[i] = rec.Ref()
	}
	key := outlineGutterKey{focus: outline.FocusRef(), refs: refs, config: string(encoded)}
	in.Params[paramOutlineGutters] = prepareValue(prep, in, paramOutlineGutters, outline.FocusRef(), key, func() preparedOutlineGutters {
		cells, right, err := projectOutlineGuttersEncoded(outline, records, encoded)
		return preparedOutlineGutters{cells: cells, right: right, err: err}
	})
}

func (r *ViewRegistry) buildOutlineTree(in values.ViewInput, outline values.Outline, set values.RecordSet, selected int) (ochazukeui.ViewNode, error) {
	records := set.Items()
	tree := outlineProjection{
		outline:     outline,
		records:     records,
		input:       in,
		views:       r,
		timeDisplay: timestampDisplayFromParams(in.Params),
	}
	if prepared, ok := in.Params[paramOutlineStatusBadges].(preparedOutlineStatusBadges); ok {
		tree.statusBadges = prepared.badges
	} else if values.Args(in.Params).Bool("outlineStatusBadges", true) {
		tree.statusBadges = projectOutlineStatusBadges(records, nil, nil).badges
	}
	if hasOutlineGutters(in) {
		var (
			gutters map[values.Ref][]ochazukeui.GutterCell
			right   map[values.Ref][]ochazukeui.TreeMeta
			err     error
		)
		if prepared, ok := in.Params[paramOutlineGutters].(preparedOutlineGutters); ok {
			gutters, right, err = prepared.cells, prepared.right, prepared.err
		} else {
			gutters, right, err = projectOutlineGutters(outline, records, in)
		}
		if err != nil {
			return ochazukeui.ViewNode{}, err
		}
		tree.gutters = gutters
		tree.rightGutters = right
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

func projectOutlineGutters(outline values.Outline, rows []values.Record, in values.ViewInput) (map[values.Ref][]ochazukeui.GutterCell, map[values.Ref][]ochazukeui.TreeMeta, error) {
	encoded, err := outlineGutterConfig(in)
	if err != nil {
		return nil, nil, err
	}
	return projectOutlineGuttersEncoded(outline, rows, encoded)
}

// outlineGutterConfig encodes the region's rowGutters. A column's
// "fromParams" map fills any of its options from a view param of the region
// (and so from a setting through viewParamSettings). The encoding is also the
// prepared cells' cache key, so a changed param reprojects.
func outlineGutterConfig(in values.ViewInput) ([]byte, error) {
	raw, isList := in.Params["rowGutters"].([]any)
	if !isList {
		encoded, err := json.Marshal(in.Params["rowGutters"])
		if err != nil {
			return nil, fmt.Errorf("outline row gutters: %w", err)
		}
		return encoded, nil
	}
	resolved := make([]any, 0, len(raw))
	for _, entry := range raw {
		column, ok := entry.(map[string]any)
		from, hasFrom := column["fromParams"].(map[string]any)
		if !ok || !hasFrom {
			resolved = append(resolved, entry)
			continue
		}
		column = maps.Clone(column)
		for option, param := range from {
			if name, ok := param.(string); ok {
				if value, set := in.Params[name]; set {
					column[option] = value
				}
			}
		}
		resolved = append(resolved, column)
	}
	encoded, err := json.Marshal(resolved)
	if err != nil {
		return nil, fmt.Errorf("outline row gutters: %w", err)
	}
	return encoded, nil
}

// projectOutlineGuttersEncoded drops columns whose enabled option is false,
// and a collapseEmpty column that is empty on every row. Columns with
// side=="right" emit right-aligned TreeMeta runs instead of left GutterCells.
func projectOutlineGuttersEncoded(outline values.Outline, rows []values.Record, encoded []byte) (map[values.Ref][]ochazukeui.GutterCell, map[values.Ref][]ochazukeui.TreeMeta, error) {
	var columns []values.OutlineGutterColumn
	if err := json.Unmarshal(encoded, &columns); err != nil {
		return nil, nil, fmt.Errorf("outline row gutters: %w", err)
	}
	columns = slices.DeleteFunc(columns, func(column values.OutlineGutterColumn) bool { return !column.On() })
	projected, err := outline.ProjectGutters(rows, columns)
	if err != nil {
		return nil, nil, err
	}
	shown := make([]bool, len(columns))
	for _, runsByColumn := range projected {
		for i, runs := range runsByColumn {
			shown[i] = shown[i] || slices.ContainsFunc(runs, func(run values.ChoiceOption) bool { return run.Label != "" })
		}
	}
	if !slices.Contains(shown, true) {
		return nil, nil, nil
	}
	hasLeft := false
	for i, col := range columns {
		if col.Side != "right" && (!col.CollapseEmpty || shown[i]) {
			hasLeft = true
			break
		}
	}
	var gutters map[values.Ref][]ochazukeui.GutterCell
	if hasLeft {
		gutters = make(map[values.Ref][]ochazukeui.GutterCell, len(projected))
	}
	var right map[values.Ref][]ochazukeui.TreeMeta
	for ref, runsByColumn := range projected {
		var cells []ochazukeui.GutterCell
		var meta []ochazukeui.TreeMeta
		placed := false
		for i, runs := range runsByColumn {
			if columns[i].CollapseEmpty && !shown[i] {
				continue
			}
			if columns[i].Side == "right" {
				for _, run := range runs {
					if run.Label != "" {
						meta = append(meta, ochazukeui.TreeMeta{Text: run.Label, Tone: run.Tone})
					}
				}
				continue
			}
			if placed {
				cells = append(cells, ochazukeui.GutterCell{})
			}
			placed = true
			cells = append(cells, outlineGutterCells(runs, columns[i].Width)...)
		}
		if hasLeft {
			gutters[ref] = cells
		}
		if len(meta) > 0 {
			if right == nil {
				right = make(map[values.Ref][]ochazukeui.TreeMeta, len(projected))
			}
			right[ref] = meta
		}
	}
	return gutters, right, nil
}

// The tree reserves one display cell per glyph. Pad every configured column
// to its exact width, keep each run's tone on its glyphs, and end with an
// ellipsis when the runs cannot fit.
func outlineGutterCells(runs []values.ChoiceOption, width int) []ochazukeui.GutterCell {
	if width <= 0 {
		return nil
	}
	type glyph struct {
		r    rune
		tone string
	}
	var glyphs []glyph
	used := 0
	for _, run := range runs {
		for _, r := range run.Label {
			switch {
			case unicode.IsSpace(r):
				r = ' '
			case unicode.IsControl(r):
				continue
			}
			glyphs = append(glyphs, glyph{r, run.Tone})
			used += graphRuneWidth(r)
		}
	}
	limit := width
	if used > width {
		limit = width - 1
	}
	cells := make([]ochazukeui.GutterCell, width)
	i := 0
	for _, g := range glyphs {
		w := graphRuneWidth(g.r)
		switch {
		case w == 0:
			if i > 0 && unicode.IsMark(g.r) {
				cells[i-1].Glyph += string(g.r)
			}
			continue
		case w > 1 || i+w > limit:
			cells[i] = ochazukeui.GutterCell{Glyph: "…", Tone: g.tone}
			return cells
		}
		cells[i] = ochazukeui.GutterCell{Glyph: string(g.r), Tone: g.tone}
		i++
	}
	return cells
}

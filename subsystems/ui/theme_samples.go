package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type themeSampleColumn struct {
	Label string              `json:"label"`
	Focus string              `json:"focus,omitempty"`
	Node  ochazukeui.ViewNode `json:"node"`
}

func (r *ViewRegistry) buildThemeSamples(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "theme-samples")
	options := values.Args(in.Params)
	encoded, err := json.Marshal(options["samples"])
	if err != nil {
		return ochazukeui.ViewNode{}, fmt.Errorf("encode theme samples: %w", err)
	}
	var samples []themeSampleColumn
	if err := json.Unmarshal(encoded, &samples); err != nil {
		return ochazukeui.ViewNode{}, fmt.Errorf("decode theme samples: %w", err)
	}
	if len(samples) == 0 {
		return ochazukeui.ViewNode{}, fmt.Errorf("theme samples: declare at least one sample")
	}
	labelWidth := options.Int("labelWidth", 10)
	rowHeight := options.Int("sampleHeight", 2)
	variationField := options.String("variationField", "id")
	variationProperty := options.String("variationProperty", "sampleFocusColor")
	activeTheme := options.String("activeTheme", "")
	activeFocus := options.String("activeFocusColor", "")
	rows := make([]ochazukeui.ViewNode, 0, inputSet(in).Len())
	for i, rec := range inputSet(in).Items() {
		if options.String("sampleMode", "all") == "selected" && i != cursor(in) {
			continue
		}
		rowID := fmt.Sprintf("%s/preview/%d", id, i)
		variation := rec.Field(variationField).DisplayText()
		row := themeSampleRow(rowID, rec, variation, labelWidth, rowHeight, samples, variationProperty, options.String("sampleLayout", "columns"), activeFocus)
		row.Facts = map[string]any{"active": i == cursor(in)}
		rows = append(rows, row)
	}
	selectorInput := in
	selectorInput.Params = maps.Clone(in.Params)
	selectorInput.Params["id"] = id + "/selector"
	selectorW := options.Int("selectorWidth", 18)
	if width := options.Int("width", 0); width > 0 {
		selectorW = min(selectorW, max(24, width*55/100))
	}
	if columns := options.Strings("selectorColumns"); len(columns) > 0 {
		if selectorW < 48 && len(columns) > 2 && columns[len(columns)-1] == "description" {
			columns = columns[:len(columns)-1]
			if width := options.Int("width", 0); width > 0 {
				selectorW = min(selectorW, max(28, width*42/100))
			}
		}
		selectorInput.Params["columns"] = columns
	}
	selector, err := r.Build(options.String("selectorView", "tree"), selectorInput)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	if variationProperty == "sampleTheme" && activeTheme != "" {
		selector = markActiveThemeSelector(selector, selectorInput, variationField, activeTheme)
	}
	selector.Box.FixedW = selectorW
	preview := ochazukeui.ViewNode{
		ID: id + "/preview", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1},
		Children: []ochazukeui.ViewNode{
			sampleHeadings(id, options.String("label", ""), labelWidth, headingSamples(samples, options.String("sampleLayout", "columns"))),
			{ID: id + "/samples", Kind: ochazukeui.KindScroll, Box: layout.Constraints{Flex: 1}, Children: rows},
		},
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{Flex: 1},
		Props:    map[string]any{"focusTarget": selector.ID},
		Children: []ochazukeui.ViewNode{selector, preview},
	}, nil
}

func markActiveThemeSelector(selector ochazukeui.ViewNode, in values.ViewInput, variationField, activeTheme string) ochazukeui.ViewNode {
	if selector.Kind != ochazukeui.KindTable {
		return selector
	}
	rows, ok := selector.Props["rows"].([]ochazukeui.TableRowSpec)
	if !ok || len(rows) == 0 {
		return selector
	}
	refs, _ := selector.Props["rowRefs"].([]string)
	set, _ := viewportSet(in)
	items := set.Items()
	itemIdx := 0
	for i := range rows {
		if i < len(refs) && refs[i] == "" {
			continue
		}
		if itemIdx >= len(items) {
			break
		}
		rec := items[itemIdx]
		itemIdx++
		if rec.Field(variationField).DisplayText() != activeTheme && rec.Ref().ID != activeTheme {
			continue
		}
		if len(rows[i].Cells) > 0 {
			if text, ok := rows[i].Cells[0].(string); ok {
				rows[i].Cells[0] = "● " + text
			}
		}
	}
	selector.Props["rows"] = rows
	return selector
}

func sampleHeadings(id, label string, labelWidth int, samples []themeSampleColumn) ochazukeui.ViewNode {
	row := ochazukeui.ViewNode{ID: id + "/header", Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}}
	title := textNode(row.ID+"/label", label, "muted")
	title.Box.FixedW = labelWidth
	if labelWidth > 0 {
		row.Children = append(row.Children, title)
	}
	for i, sample := range samples {
		heading := textNode(fmt.Sprintf("%s/%d", row.ID, i), compactSampleHeading(sample.Label), "muted")
		heading.Box.Flex = 1
		row.Children = append(row.Children, heading)
	}
	return row
}

func compactSampleHeading(label string) string {
	if len([]rune(label)) <= 24 {
		return label
	}
	parts := strings.Split(label, " · ")
	for i, part := range parts {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "palette slots":
			parts[i] = "Slots"
		case "global signals":
			parts[i] = "Signals"
		case "focus presets":
			parts[i] = "Focus"
		}
	}
	return strings.Join(parts, " · ")
}

func themeSampleRow(id string, rec values.Record, variation string, labelWidth, rowHeight int, samples []themeSampleColumn, variationProperty, sampleLayout, activeFocus string) ochazukeui.ViewNode {
	row := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: rowHeight}}
	if sampleLayout == "rows" {
		row.Kind = ochazukeui.KindVStack
		row.Gap = 0
	}
	mark := " "
	if selected, _ := rec.Field("selected").Value.(bool); selected {
		mark = "•"
	}
	label := textNode(id+"/label", mark+" "+rec.Title(), "text")
	label.Box.FixedW = labelWidth
	if labelWidth > 0 {
		row.Children = append(row.Children, label)
	}
	if sampleLayout == "rows" {
		return compactThemeSampleRows(row, id, variation, samples, variationProperty, activeFocus)
	}
	for i, sample := range samples {
		raw := themeSampleLeaf(fmt.Sprintf("%s/%d", id, i), sample, variation, variationProperty, activeFocus, layout.Constraints{Flex: 1})
		row.Children = append(row.Children, raw)
	}
	return row
}

func compactThemeSampleRows(row ochazukeui.ViewNode, id, variation string, samples []themeSampleColumn, variationProperty, activeFocus string) ochazukeui.ViewNode {
	var focusCells []ochazukeui.ViewNode
	totalH := 0
	flushFocus := func() {
		if len(focusCells) == 0 {
			return
		}
		if len(row.Children) > 0 {
			spacer := textNode(id+"/focus-gap", "", "")
			spacer.Box = layout.Constraints{FixedH: 1}
			row.Children = append(row.Children, spacer)
			totalH++
		}
		for i := 0; i < len(focusCells); i += 2 {
			left := focusCells[i]
			left.Box = layout.Constraints{Flex: 1, FixedH: 1}
			pair := []ochazukeui.ViewNode{left}
			if i+1 < len(focusCells) {
				right := focusCells[i+1]
				right.Box = layout.Constraints{Flex: 1, FixedH: 1}
				pair = append(pair, right)
			} else {
				pad := textNode(fmt.Sprintf("%s/focus-pad/%d", id, i/2), "", "")
				pad.Box = layout.Constraints{Flex: 1, FixedH: 1}
				pair = append(pair, pad)
			}
			row.Children = append(row.Children, ochazukeui.ViewNode{
				ID: fmt.Sprintf("%s/focus-row/%d", id, i/2), Kind: ochazukeui.KindHStack, Gap: 1,
				Box: layout.Constraints{FixedH: 1}, Children: pair,
			})
			totalH++
		}
		focusCells = nil
	}
	for i, sample := range samples {
		leafID := fmt.Sprintf("%s/%d", id, i)
		if preset, _ := sample.Node.Props["sampleFocusColor"].(string); preset != "" {
			focusCells = append(focusCells, themeSampleLeaf(leafID, sample, variation, variationProperty, activeFocus, layout.Constraints{Flex: 1, FixedH: 1}))
			continue
		}
		flushFocus()
		compacted := sample
		h := max(1, sample.Node.Box.FixedH)
		if sample.Node.Kind == ochazukeui.KindVStack && len(sample.Node.Children) >= 6 {
			compacted.Node, h = compactSwatchGrid(sample.Node)
		}
		row.Children = append(row.Children, themeSampleLeaf(leafID, compacted, variation, variationProperty, activeFocus, layout.Constraints{FixedH: h}))
		totalH += h
	}
	flushFocus()
	if totalH > 0 {
		row.Box.FixedH = totalH
	}
	return row
}

func compactSwatchGrid(node ochazukeui.ViewNode) (ochazukeui.ViewNode, int) {
	items := node.Children
	rows := make([]ochazukeui.ViewNode, 0, (len(items)+1)/2)
	for i := 0; i < len(items); i += 2 {
		left := items[i]
		left.Box = layout.Constraints{Flex: 1, FixedH: 1}
		pair := []ochazukeui.ViewNode{left}
		if i+1 < len(items) {
			right := items[i+1]
			right.Box = layout.Constraints{Flex: 1, FixedH: 1}
			pair = append(pair, right)
		} else {
			pad := textNode(fmt.Sprintf("%s/pad/%d", node.ID, i/2), "", "")
			pad.Box = layout.Constraints{Flex: 1, FixedH: 1}
			pair = append(pair, pad)
		}
		rows = append(rows, ochazukeui.ViewNode{
			ID: fmt.Sprintf("%s/row/%d", node.ID, i/2), Kind: ochazukeui.KindHStack, Gap: 1,
			Box: layout.Constraints{FixedH: 1}, Children: pair,
		})
	}
	grid := node
	grid.Children = rows
	grid.Box = layout.Constraints{FixedH: len(rows)}
	return grid, len(rows)
}

func themeSampleLeaf(id string, sample themeSampleColumn, variation, variationProperty, activeFocus string, box layout.Constraints) ochazukeui.ViewNode {
	sampleNode := sample.Node
	if preset, _ := sampleNode.Props["sampleFocusColor"].(string); preset != "" && activeFocus != "" {
		if val, ok := sampleNode.Props["value"].(string); ok && val != "" {
			clonedProps := maps.Clone(sampleNode.Props)
			if preset == activeFocus {
				clonedProps["value"] = "● " + val
			} else {
				clonedProps["value"] = "  " + val
			}
			sampleNode.Props = clonedProps
		}
	}
	props := map[string]any{"themeSample": sampleNode, "sampleFocus": sample.Focus, "sampleFocusColor": sampleNode.Props["sampleFocusColor"]}
	props[variationProperty] = variation
	return ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindRaw, Box: box, Props: props}
}

func headingSamples(samples []themeSampleColumn, orientation string) []themeSampleColumn {
	if orientation == "rows" {
		return samples[:1]
	}
	return samples
}

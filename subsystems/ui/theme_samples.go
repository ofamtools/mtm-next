package ui

import (
	"encoding/json"
	"fmt"
	"maps"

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
	rows := make([]ochazukeui.ViewNode, 0, inputSet(in).Len())
	for i, rec := range inputSet(in).Items() {
		if options.String("sampleMode", "all") == "selected" && i != cursor(in) {
			continue
		}
		rowID := fmt.Sprintf("%s/preview/%d", id, i)
		variation := rec.Field(variationField).DisplayText()
		row := themeSampleRow(rowID, rec, variation, labelWidth, rowHeight, samples, options.String("variationProperty", "sampleFocusColor"), options.String("sampleLayout", "columns"))
		row.Facts = map[string]any{"active": i == cursor(in)}
		rows = append(rows, row)
	}
	selectorInput := in
	selectorInput.Params = maps.Clone(in.Params)
	selectorInput.Params["id"] = id + "/selector"
	if columns := options.Strings("selectorColumns"); len(columns) > 0 {
		selectorInput.Params["columns"] = columns
	}
	selector, err := r.Build(options.String("selectorView", "tree"), selectorInput)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	selector.Box.FixedW = options.Int("selectorWidth", 18)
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

func sampleHeadings(id, label string, labelWidth int, samples []themeSampleColumn) ochazukeui.ViewNode {
	row := ochazukeui.ViewNode{ID: id + "/header", Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}}
	title := textNode(row.ID+"/label", label, "muted")
	title.Box.FixedW = labelWidth
	if labelWidth > 0 {
		row.Children = append(row.Children, title)
	}
	for i, sample := range samples {
		heading := textNode(fmt.Sprintf("%s/%d", row.ID, i), sample.Label, "muted")
		heading.Box.Flex = 1
		row.Children = append(row.Children, heading)
	}
	return row
}

func themeSampleRow(id string, rec values.Record, variation string, labelWidth, rowHeight int, samples []themeSampleColumn, variationProperty, sampleLayout string) ochazukeui.ViewNode {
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
	for i, sample := range samples {
		props := map[string]any{"themeSample": sample.Node, "sampleFocus": sample.Focus, "sampleFocusColor": sample.Node.Props["sampleFocusColor"]}
		props[variationProperty] = variation
		box := layout.Constraints{Flex: 1}
		if sampleLayout == "rows" {
			box = layout.Constraints{FixedH: max(1, sample.Node.Box.FixedH)}
		}
		row.Children = append(row.Children, ochazukeui.ViewNode{
			ID: fmt.Sprintf("%s/%d", id, i), Kind: ochazukeui.KindRaw, Box: box,
			Props: props,
		})
	}
	return row
}

func headingSamples(samples []themeSampleColumn, orientation string) []themeSampleColumn {
	if orientation == "rows" {
		return samples[:1]
	}
	return samples
}

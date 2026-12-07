package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

var defaultPickerBadgeFields = []string{"keys", "key", "badge", "count"}

func buildPicker(in values.ViewInput) (ochazukeui.ViewNode, error) {
	set, selected := viewportSet(in)
	badgeField := param(in, "badgeField", "")
	checkField := param(in, "checkField", "")
	showHints := values.Args(in.Params).Bool("showHints", false)

	var hints *values.HintManager
	if badgeField == "" && showHints {
		hints = in.Hints
		if hints == nil {
			hints = values.NewHintManager()
		}
	}

	includeBadge := badgeField != "" || showHints || hasPickerBadgeField(inputSet(in), defaultPickerBadgeFields)
	columns := []string{"label", "desc"}
	if checkField != "" {
		columns = append([]string{"selected"}, columns...)
	}
	if includeBadge {
		columns = append(columns, "badge")
	}

	selection := selected
	rows := make([]ochazukeui.TableRowSpec, 0, set.Len())
	refs := make([]string, 0, set.Len())
	offset := viewportOffset(in)
	headings := collectionHeadings(in, offset, set.Len())
	for i, rec := range set.Items() {
		if label, exists := headings[i]; exists {
			rows = append(rows, ochazukeui.TableRowSpec{Cells: []any{label}, Tone: "accent"})
			refs = append(refs, "")
			if i <= selected {
				selection++
			}
		}
		description := rec.Field("description").DisplayText()
		if description == "" {
			description = rec.Ref().String()
		}
		cells := []any{rec.Title(), description}
		if checkField != "" {
			mark := "[ ]"
			if checked, _ := rec.Field(checkField).AsBool(); checked {
				mark = "[x]"
			}
			cells = append([]any{mark}, cells...)
		}
		if includeBadge {
			badge := pickerBadgeValue(rec, badgeField, hints)
			cells = append(cells, badge)
		}
		row := ochazukeui.TableRowSpec{Cells: cells}
		if searchMatch(in, offset+i) {
			row.Tone = "match"
		}
		rows = append(rows, row)
		refs = append(refs, rec.Ref().String())
	}
	id := nodeID(in, "picker")
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTable, Focusable: true, Title: param(in, "title", ""),
		Traits: []string{"nav", "filter"}, Filter: &ochazukeui.FilterSpec{ID: id, Fields: columns},
		Props: map[string]any{"columns": columns, "rows": rows, "rowRefs": refs, "selected": selection},
	}, nil
}

func hasPickerBadgeField(set values.RecordSet, candidates []string) bool {
	for _, rec := range set.Items() {
		for _, field := range candidates {
			if rec.Field(field).DisplayText() != "" {
				return true
			}
		}
	}
	return false
}

func pickerBadgeValue(rec values.Record, badgeField string, hints *values.HintManager) string {
	if badgeField != "" {
		return rec.Field(badgeField).DisplayText()
	}
	if hints != nil {
		return hints.Next(rec.Title())
	}
	for _, field := range defaultPickerBadgeFields {
		if text := rec.Field(field).DisplayText(); text != "" {
			return text
		}
	}
	return ""
}

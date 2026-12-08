package ui

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

var defaultPickerBadgeFields = []string{"keys", "key", "badge", "count"}

func buildPicker(in values.ViewInput) (ochazukeui.ViewNode, error) {
	set, selected := viewportSet(in)
	badgeField := param(in, "badgeField", "")
	checkField := param(in, "checkField", "")
	titleField := param(in, "titleField", "")
	params := values.Args(in.Params)
	showHints := params.Bool("showHints", false)
	showDescription := params.Bool("showDescription", true)
	scopePrefix := params.Bool("scopePrefix", false)
	autocomplete := checkField != "" && in.Nav != nil && params.Bool("autoFilter", false)

	var hints *values.HintManager
	if badgeField == "" && showHints {
		hints = in.Hints
		if hints == nil {
			hints = values.NewHintManager()
		}
	}

	includeBadge := badgeField != "" || showHints || hasPickerBadgeField(inputSet(in), defaultPickerBadgeFields)
	leadingBadge := includeBadge && params.String("badgePlacement", "") == "leading"
	filterFields := []string{"label"}
	if showDescription {
		filterFields = append(filterFields, "desc")
	}
	if checkField != "" {
		filterFields = append([]string{"selected"}, filterFields...)
	}
	if leadingBadge {
		filterFields = append([]string{"key"}, filterFields...)
	} else if includeBadge {
		filterFields = append(filterFields, "badge")
	}
	columns := slices.Clone(filterFields)
	if labels := params.Strings("columnLabels"); len(labels) > 0 {
		for i := 0; i < len(columns) && i < len(labels); i++ {
			columns[i] = labels[i]
		}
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
		cells := []any{pickerItemLabel(rec, titleField, scopePrefix)}
		if showDescription {
			description := rec.Field("description").DisplayText()
			if description == "" && !autocomplete {
				description = rec.Ref().String()
			}
			cells = append(cells, description)
		}
		if checkField != "" {
			mark := "[ ]"
			if checked, _ := rec.Field(checkField).AsBool(); checked {
				mark = "[x]"
			}
			cells = append([]any{mark}, cells...)
		}
		if includeBadge {
			badge := pickerBadgeValue(rec, badgeField, hints)
			if leadingBadge {
				var chip any = ""
				if badge != "" {
					chip = []ochazukeui.InlineRun{{Kind: "badge", Text: " " + badge + " "}}
				}
				cells = append([]any{chip}, cells...)
			} else {
				cells = append(cells, badge)
			}
		}
		row := ochazukeui.TableRowSpec{Cells: cells}
		if searchMatch(in, offset+i) {
			row.Tone = "match"
		}
		rows = append(rows, row)
		refs = append(refs, rec.Ref().String())
	}
	id := nodeID(in, "picker")
	props := map[string]any{"columns": columns, "rows": rows, "rowRefs": refs, "selected": selection}
	facts := map[string]any{"empty": set.Empty(), "rows": set.Len()}
	if set.Empty() {
		fallback := "No options available"
		if in.Nav != nil && in.Nav.Filter().Query != "" {
			fallback = "No matching options — press Backspace or Esc to clear"
		}
		props["emptyText"] = param(in, "emptyText", fallback)
	}
	table := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTable, Focusable: true, Title: param(in, "title", ""),
		Traits: []string{"nav", "filter"}, Filter: &ochazukeui.FilterSpec{ID: id, Fields: filterFields},
		Facts: facts,
		Props: props,
	}
	if !autocomplete {
		return table, nil
	}
	count := 0
	for _, record := range in.Nav.Items().Items() {
		if checked, _ := record.Field(checkField).AsBool(); checked {
			count++
		}
	}
	filtering := param(in, "mode", "") == "multi-select"
	search := in.Nav.Filter().Query
	summaryText := fmt.Sprintf("%d selected · / filter · Space/Tab toggle · Enter apply", count)
	if filtering {
		summaryText = fmt.Sprintf("%d selected · type to filter · Space/Tab toggle · Enter browse · Ctrl+S apply", count)
	}
	subtitle := textNode(id+"/summary", summaryText, "muted")
	subtitle.Box.FixedH = 1
	children := []ochazukeui.ViewNode{subtitle}
	if filtering || search != "" {
		modeBadge, barTone, cursor := " BROWSE ", "muted", ""
		if filtering {
			modeBadge, barTone, cursor = " FILTER ", "focus", "▏"
		}
		placeholder := search + cursor
		if placeholder == cursor {
			placeholder = "type to filter…" + cursor
		}
		text := modeBadge + " Filter  " + placeholder
		input := textNode(id+"/filter", text, barTone)
		input.Box.FixedH = 1
		input.Props["runs"] = []ochazukeui.InlineRun{
			{Kind: "badge", Label: modeBadge, Tone: barTone},
			{Label: " Filter  ", Tone: barTone},
			{Label: placeholder, Tone: barTone},
		}
		children = append(children, input)
	}
	table.ID, table.Box.Flex = id+"/options", 1
	table.Filter.ID = table.ID
	if set.Empty() {
		headerH := 2
		if len(columns) == 0 {
			headerH = 1
		}
		table.Box.FixedH = headerH
		table.Box.Flex = 0
		emptyNode := textNode(id+"/empty", props["emptyText"].(string), "muted")
		emptyNode.Box = layout.Constraints{Flex: 1}
		children = append(children, table, emptyNode)
	} else {
		children = append(children, table)
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Children: children,
		Box: layout.Constraints{Flex: 1}, Props: map[string]any{"focusTarget": table.ID},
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

func pickerItemLabel(rec values.Record, titleField string, scopePrefix bool) string {
	if titleField != "" {
		if text := rec.Field(titleField).DisplayText(); text != "" {
			return text
		}
	}
	if !scopePrefix {
		return rec.Title()
	}
	title := strings.TrimSpace(rec.HumanTitle())
	scope := pickerScopeLabel(rec)
	switch {
	case scope == "":
		return title
	case title == "" || strings.EqualFold(title, scope):
		return scope
	default:
		return scope + " · " + title
	}
}

func pickerScopeLabel(rec values.Record) string {
	if title := strings.TrimSpace(rec.Schema().Title); title != "" {
		return title
	}
	kind := rec.Kind()
	if idx := strings.LastIndex(kind, "."); idx >= 0 && idx+1 < len(kind) {
		kind = kind[idx+1:]
	}
	return humanizeLabel(kind)
}

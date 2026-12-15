package ui

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

var defaultPickerBadgeFields = []string{"keys", "key", "badge", "count"}

func buildPicker(in values.ViewInput) (ochazukeui.ViewNode, error) {
	set, selected := viewportSet(in)
	badgeField := param(in, "badgeField", "")
	checkField := param(in, "checkField", "")
	params := values.Args(in.Params)
	showHints := params.Bool("showHints", false)
	autocomplete := checkField != "" && in.Nav != nil && params.Bool("autoFilter", false)

	var hints *values.HintManager
	if badgeField == "" && showHints {
		hints = in.Hints
		if hints == nil {
			hints = values.NewHintManager()
		}
	}

	hintKeys := params.Bool("hintKeys", false) && hasPickerHints(set)
	fields := params.Strings("columns")
	labels, _ := params["columnLabels"].(values.Map)
	columnLabels := values.Args(labels)
	widths, _ := params["columnWidths"].(values.Map)
	badgeTones, _ := params["columnBadgeTones"].(values.Map)
	includeBadge := len(fields) == 0 && (badgeField != "" || showHints || hintKeys || hasPickerBadgeField(inputSet(in), defaultPickerBadgeFields))
	separateHint := hintKeys && (len(fields) > 0 || badgeField != "" && badgeField != "badge" && badgeField != "badgeKeys" || distinctPickerBadges(set, badgeField))
	configuredLeadingBadge := includeBadge && params.String("badgePlacement", "") == "leading"
	leadingBadge := configuredLeadingBadge || includeBadge && hintKeys && !separateHint
	columns := []string{"label", "desc"}
	if len(fields) > 0 {
		columns = make([]string, len(fields))
		for i, field := range fields {
			columns[i] = columnLabels.String(field, field)
		}
	}
	if checkField != "" {
		columns = append([]string{"selected"}, columns...)
	}
	badgeLabel := "badge"
	if badgeField == "keys" || badgeField == "key" {
		badgeLabel = "key"
	}
	if leadingBadge {
		if hintKeys && !separateHint {
			badgeLabel = "hint"
		}
		columns = append([]string{badgeLabel}, columns...)
	} else if includeBadge {
		columns = append(columns, badgeLabel)
	}
	if separateHint {
		columns = append([]string{"hint"}, columns...)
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
		if description == "" && !autocomplete && rec.Ref().Kind != "choice" {
			description = rec.Ref().String()
		}
		cells := []any{pickerTitleCell(rec), description}
		if len(fields) > 0 {
			cells = make([]any, len(fields))
			for fieldIndex, field := range fields {
				text := rec.Field(field).DisplayText()
				if width := values.Args(widths).Int(field, 0); width > 0 {
					text = ansi.Truncate(text, width, "…")
				}
				cells[fieldIndex] = text
				if toneField := values.Args(badgeTones).String(field, ""); toneField != "" {
					cells[fieldIndex] = []ochazukeui.InlineRun{{Kind: "badge", Label: text, Tone: rec.Field(toneField).DisplayText()}}
				}
			}
		}
		if checkField != "" {
			var mark any = []ochazukeui.InlineRun{{Text: " ○ ", Tone: "muted"}}
			if checked, _ := rec.Field(checkField).AsBool(); checked {
				mark = []ochazukeui.InlineRun{{Kind: "badge", Label: " ● ", Tone: "badge.on"}}
			}
			cells = append([]any{mark}, cells...)
		}
		if includeBadge {
			badge := pickerBadgeValue(rec, badgeField, hints)
			hint := pickerRowHint(rec)
			if hintKeys && !separateHint && hint != "" {
				badge = hint
			} else if badgeField != "keys" && badgeField != "key" && badge == hint {
				badge = ""
			}
			if leadingBadge {
				var chip any = ""
				if badge != "" {
					chip = pickerHintCell(badge)
					if configuredLeadingBadge {
						chip = []ochazukeui.InlineRun{{Kind: "badge", Text: " " + badge + " "}}
					}
				}
				cells = append([]any{chip}, cells...)
			} else {
				cells = append(cells, badge)
			}
		}
		if separateHint {
			cells = append([]any{pickerHintCell(pickerRowHint(rec))}, cells...)
		}
		row := ochazukeui.TableRowSpec{Cells: cells}
		if searchMatch(in, offset+i) {
			row.Tone = "match"
		}
		rows = append(rows, row)
		refs = append(refs, rec.Ref().String())
	}
	var tableColumns any = columns
	if len(fields) > 0 && len(widths) > 0 {
		tableColumns = constrainedPickerColumns(columns, fields, values.Args(widths), checkField != "", separateHint)
	}
	id := nodeID(in, "picker")
	table := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTable, Focusable: true, Title: param(in, "title", ""),
		// scroll marks the list as its region's viewport, so the region's
		// window takes the solved height instead of keeping its default.
		Traits: []string{"nav", "scroll", "filter"}, Filter: &ochazukeui.FilterSpec{ID: id, Fields: columns},
		Props: map[string]any{"columns": tableColumns, "rows": rows, "rowRefs": refs, "selected": selection},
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
	legacyAutocomplete := param(in, "typeBufferMode", "buffer") == "instant-filter"
	filtering := legacyAutocomplete && param(in, "mode", "") == "multi-select"
	search := in.Nav.Filter().Query
	summaryText := fmt.Sprintf("%d selected · / filter · Space/Tab toggle · Enter apply", count)
	if filtering {
		summaryText = fmt.Sprintf("%d selected · type to filter · Space/Tab toggle · Enter browse · Ctrl+S apply", count)
	}
	subtitle := textNode(id+"/summary", summaryText, "muted")
	subtitle.Box.FixedH = 1
	children := []ochazukeui.ViewNode{subtitle}
	if legacyAutocomplete && (filtering || search != "") {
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
	children = append(children, table)
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Children: children,
		Box: layout.Constraints{Flex: 1}, Props: map[string]any{"focusTarget": table.ID},
	}, nil
}

func constrainedPickerColumns(labels, fields []string, widths values.Args, checked, hinted bool) []any {
	out := make([]any, len(labels))
	for i, label := range labels {
		out[i] = label
	}
	offset := 0
	if checked {
		offset++
	}
	if hinted {
		offset++
	}
	for i, field := range fields {
		if width := widths.Int(field, 0); width > 0 {
			out[offset+i] = values.Map{"title": labels[offset+i], "key": field, "width": width}
		}
	}
	return out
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

func pickerTitleCell(rec values.Record) any {
	title := rec.Title()
	if rec.Schema().Presentation == nil {
		return title
	}
	spec := cardSpecFor(rec)
	if spec.Icon == "" {
		return title
	}
	tone := spec.EffectiveColor()
	if tone == "" {
		tone = "accent"
	}
	return []ochazukeui.InlineRun{
		{Text: spec.Icon + " ", Tone: tone},
		{Text: title, Tone: "text"},
	}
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

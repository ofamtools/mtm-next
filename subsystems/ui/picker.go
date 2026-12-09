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
	pickerSearch := checkField == "" && in.Nav != nil && (param(in, "mode", "") == "picker-search" || in.Nav.Filter().Query != "" || params.Bool("autoFilter", false))

	var hints *values.HintManager
	if badgeField == "" && showHints {
		hints = in.Hints
		if hints == nil {
			hints = values.NewHintManager()
		}
	}

	detectedBadge := detectPickerBadgeField(inputSet(in), badgeField, defaultPickerBadgeFields)
	includeBadge := badgeField != "" || showHints || detectedBadge != ""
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
	labels := params.Strings("columnLabels")
	if len(labels) > 0 {
		if allEmptyLabels(labels) {
			for i := range columns {
				columns[i] = defaultPickerColumnLabel(filterFields[i], detectedBadge)
			}
		} else {
			for i := 0; i < len(columns) && i < len(labels); i++ {
				columns[i] = labels[i]
			}
			if includeBadge && !leadingBadge && len(labels) < len(columns) && columns[len(columns)-1] == "badge" {
				columns[len(columns)-1] = pickerBadgeColumnLabel(detectedBadge)
			}
		}
	}
	id := nodeID(in, "picker")
	offset := viewportOffset(in)
	headings := collectionHeadings(in, offset, set.Len())
	facts := map[string]any{"empty": set.Empty(), "rows": set.Len()}

	selection := selected
	rows := make([]ochazukeui.TableRowSpec, 0, set.Len())
	refs := make([]string, 0, set.Len())
	for i, rec := range set.Items() {
		if label, exists := headings[i]; exists {
			rows = append(rows, ochazukeui.TableRowSpec{Cells: []any{label}, Tone: "accent"})
			refs = append(refs, "")
			if i <= selected {
				selection++
			}
		}
		cells := []any{pickerItemCell(rec, titleField, scopePrefix)}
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
					chip = []ochazukeui.InlineRun{{Kind: "badge", Text: " " + badge + " ", Tone: rec.Field("tone").DisplayText()}}
				}
				cells = append([]any{chip}, cells...)
			} else {
				cells = append(cells, badge)
			}
		}
		row := ochazukeui.TableRowSpec{
			Cells:     cells,
			CellIcons: []string{rowCursorGlyph(in, i == selected)},
		}
		if searchMatch(in, offset+i) {
			row.Tone = "match"
		}
		rows = append(rows, row)
		refs = append(refs, rec.Ref().String())
	}
	props := map[string]any{"columns": columns, "rows": rows, "rowRefs": refs, "selected": selection}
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
		if !pickerSearch {
			return table, nil
		}
		activeSearch := param(in, "mode", "") == "picker-search" && params.Bool("focused", true)
		search := in.Nav.Filter().Query
		queryText := "Type to filter…"
		countText := fmt.Sprintf("  %d/%d", in.Nav.VisibleItems().Len(), in.Nav.Items().Len())
		runs := []ochazukeui.InlineRun{
			{Kind: "badge", Label: " FILTER ", Tone: "focus"},
		}
		if search != "" {
			queryText = search
			if activeSearch {
				queryText += "▏"
			}
			runs = append(runs, ochazukeui.InlineRun{Text: "  " + queryText, Tone: "text"})
		} else if activeSearch {
			queryText = "▏Type to filter…"
			runs = append(runs,
				ochazukeui.InlineRun{Text: "  "},
				ochazukeui.InlineRun{Text: "▏", Tone: "focus"},
				ochazukeui.InlineRun{Text: "Type to filter…", Tone: "muted"},
			)
		} else {
			runs = append(runs, ochazukeui.InlineRun{Text: "  " + queryText, Tone: "muted"})
		}
		countTone := "muted"
		if search != "" {
			if in.Nav.VisibleItems().Len() == 0 {
				countTone = "warning"
			} else {
				countTone = "info"
			}
		}
		runs = append(runs, ochazukeui.InlineRun{Text: countText, Tone: countTone})
		filterBar := textNode(id+"/filter", " FILTER   "+queryText+countText, "focus")
		filterBar.Box.FixedH = 1
		filterBar.Props["runs"] = runs
		table.Box.Flex = 1
		children := []ochazukeui.ViewNode{filterBar}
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
			ID: id + "/picker", Kind: ochazukeui.KindVStack, Children: children,
			Box: layout.Constraints{Flex: 1}, Props: map[string]any{"focusTarget": table.ID},
		}, nil
	}
	count := 0
	for _, record := range in.Nav.Items().Items() {
		if checked, _ := record.Field(checkField).AsBool(); checked {
			count++
		}
	}
	filtering := param(in, "mode", "") == "multi-select"
	search := in.Nav.Filter().Query
	knownWidth := params.Int("width", 0)
	summaryText := fmt.Sprintf("%d sel · / filter · Space toggle · Enter apply", count)
	if knownWidth > 0 && knownWidth < 46 {
		summaryText = fmt.Sprintf("%d sel · / filter · Space · Enter apply", count)
	}
	if filtering {
		if knownWidth > 0 && knownWidth < 52 {
			summaryText = fmt.Sprintf("%d sel · Space toggle · Ctrl+S apply", count)
		} else {
			summaryText = fmt.Sprintf("%d selected · type to filter · Space · Ctrl+S apply", count)
		}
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

func detectPickerBadgeField(set values.RecordSet, badgeField string, candidates []string) string {
	if badgeField != "" {
		return badgeField
	}
	for _, rec := range set.Items() {
		for _, field := range candidates {
			if rec.Field(field).DisplayText() != "" {
				return field
			}
		}
	}
	return ""
}

func pickerBadgeColumnLabel(field string) string {
	switch field {
	case "count":
		return "Count"
	case "keys", "key":
		return "Keys"
	default:
		return "Info"
	}
}

func defaultPickerColumnLabel(col, detectedBadge string) string {
	switch col {
	case "selected":
		return ""
	case "label":
		return "Option"
	case "desc":
		return "Description"
	case "key":
		return "Key"
	case "badge":
		return pickerBadgeColumnLabel(detectedBadge)
	default:
		return humanizeLabel(col)
	}
}

func allEmptyLabels(labels []string) bool {
	if len(labels) == 0 {
		return false
	}
	for _, label := range labels {
		if strings.TrimSpace(label) != "" {
			return false
		}
	}
	return true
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

func pickerItemCell(rec values.Record, titleField string, scopePrefix bool) any {
	label := pickerItemLabel(rec, titleField, scopePrefix)
	if scopePrefix || label == "" {
		return label
	}
	if tone := pickerOptionTone(rec); tone != "" {
		return []ochazukeui.InlineRun{{Kind: "badge", Label: " " + label + " ", Tone: tone}}
	}
	if titleField == "" && rec.Schema().Presentation != nil {
		spec := cardSpecFor(rec)
		runs := make([]ochazukeui.InlineRun, 0, 5)
		if spec.Icon != "" {
			runs = append(runs, ochazukeui.InlineRun{Text: spec.Icon + " ", Tone: spec.AccentTone})
		}
		runs = append(runs, ochazukeui.InlineRun{Text: label, Tone: "text"})
		added := 0
		for _, name := range spec.EyebrowFields {
			if added >= 2 {
				break
			}
			f := rec.Field(name)
			if f.IsToggle() {
				text, tone, on := f.Presentation()
				if on && text != "" {
					runs = append(runs, ochazukeui.InlineRun{Text: " "}, ochazukeui.InlineRun{Kind: "badge", Label: " " + text + " ", Tone: tone})
					added++
				}
				continue
			}
			if f.IsUnset() {
				continue
			}
			text, tone, _ := f.Presentation()
			text = singleLine(text)
			if text == "" || strings.EqualFold(text, "none") || strings.EqualFold(text, "unknown") {
				continue
			}
			if tone == "" {
				tone = spec.AccentTone
			}
			runs = append(runs, ochazukeui.InlineRun{Text: " "}, ochazukeui.InlineRun{Kind: "badge", Label: " " + text + " ", Tone: tone})
			added++
		}
		if len(runs) > 1 {
			return runs
		}
	}
	return label
}

func pickerOptionTone(rec values.Record) string {
	if tone := strings.TrimSpace(rec.Field("tone").DisplayText()); tone != "" {
		return tone
	}
	if rec.Schema().Kind == "" {
		if val := strings.TrimSpace(rec.Field("value").DisplayText()); val != "" {
			return values.Field{Kind: values.FieldChoice, Value: val}.ChoiceTone()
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

package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ui "ofam.dev/ochazuke/ui"
)

func buildQueryEditor(in values.ViewInput) (ui.ViewNode, error) {
	id := nodeID(in, "query-editor")
	if in.Query == nil {
		return textNode(id, "", "muted"), nil
	}
	d := *in.Query
	var focus string
	var children []ui.ViewNode
	if d.ShowInputBar() || d.Zone() == values.QueryInput || d.Filtering() {
		prefix := "/ "
		if d.ShowInputBar() {
			prefix = "#" + string(d.Mode()) + ":"
		}
		model := d.TextEditor(id+"/input", prefix, false)
		input := textInputNode(id+"/input", model, "", 1, 1)
		input.Tone, input.Box.Flex = "text", 1
		focus = input.ID
		children = append(children, queryRow(id+"/input-row", d.Zone() == values.QueryInput, input))
		if d.Zone() == values.QueryInput {
			width := values.Args(in.Params).Int("width", 64)
			children = append(children, inputActionNodes(id+"/input-actions", d.ActionHint(), width)...)
		}
	}
	children = append(children, querySummary(id, d, in.Params))
	badges, badgeFocus := queryBadgeRows(id, d, in.Params)

	config, configFocus := queryConfigRows(id, d)
	rows := append(badges, config...)
	if d.ConfigBeforeBadges() {
		rows = append(config, badges...)
	}
	body := ui.ViewNode{ID: id + "/body", Kind: ui.KindScroll, Traits: []string{"scroll"},
		Box: layout.Constraints{Flex: 1}, Children: rows}
	if d.Zone() == values.QueryInput {
		body.Props = map[string]any{"offset": 0}
	}
	children = append(children, body, queryFooterHint(id, d))
	switch d.Zone() {
	case values.QueryBadges:
		if badgeFocus != "" {
			focus = badgeFocus
		} else {
			focus = body.ID
		}
	case values.QueryConfig:
		if configFocus != "" {
			focus = configFocus
		} else {
			focus = body.ID
		}
	}
	return ui.ViewNode{
		ID: id, Kind: ui.KindVStack,
		Box: layout.Constraints{Flex: 1}, Children: children,
		Props: map[string]any{"focusTarget": focus},
		Facts: map[string]any{"queryMode": string(d.Mode()), "queryZone": int(d.Zone()), "queryFiltering": d.Filtering()},
	}, nil
}

func querySummary(id string, d values.QueryDraft, params values.Map) ui.ViewNode {
	modes, _ := params["modes"].(map[string]any)
	var cells []ui.ViewNode
	for _, mode := range []values.QueryMode{values.QueryFilter, values.QuerySort, values.QueryGroup, values.QueryShow} {
		key := string(mode)
		count := fmt.Sprint(d.Count(mode))
		if mode == values.QueryShow {
			count += " hidden"
		}
		tone := "muted"
		if d.Mode() == mode {
			tone = "accent"
		}
		label, _ := modes[key].(string)
		colID := id + "/summary/" + key
		if d.ShowInputBar() {
			key = "#" + key + ":"
		}
		title := textNode(colID+"/mode", fmt.Sprintf("%s %s · %s", key, label, count), tone)
		title.Box.FixedH = 1
		rules := textNode(colID+"/rules", d.Summary(mode), "muted")
		rules.Box.FixedH = 1
		cells = append(cells, ui.ViewNode{ID: colID, Kind: ui.KindVStack,
			Box: layout.Constraints{Flex: 1}, Children: []ui.ViewNode{title, rules}})
	}
	return ui.ViewNode{ID: id + "/summary", Kind: ui.KindHStack, Gap: 1,
		Box: layout.Constraints{FixedH: 2}, Children: cells}
}

func queryBadgeRows(id string, d values.QueryDraft, params values.Map) ([]ui.ViewNode, string) {
	groups, _ := params["groups"].(map[string]any)
	badges := d.Badges()
	columns := max(1, values.Args(params).Int("badgeColumns", 4))
	var rows []ui.ViewNode
	focus, previous := "", ""
	for _, badgeRow := range d.BadgeRows(columns) {
		if badgeRow.Group != previous {
			label, _ := groups[badgeRow.Group].(string)
			header := textNode(id+"/group/"+badgeRow.Group, label, "accent")
			header.Box.FixedH = 1
			rows = append(rows, header)
			previous = badgeRow.Group
		}
		activeRow := false
		cells := make([]ui.ViewNode, 0, len(badgeRow.Indices))
		for _, i := range badgeRow.Indices {
			badge := badges[i]
			active := d.Zone() == values.QueryBadges && d.BadgeIndex() == i
			n := queryPill(fmt.Sprintf("%s/badge/%d", id, i), badge.Label, badge.Tone, d.Selected(badge.Value), active, true)
			n.Props["field"] = badge.Value
			if active {
				focus, activeRow = n.ID, true
			}
			cells = append(cells, n)
		}
		rows = append(rows, queryRow(fmt.Sprintf("%s/badge-row/%d", id, len(rows)), activeRow, cells...))
	}
	return rows, focus
}

func queryConfigRows(id string, d values.QueryDraft) ([]ui.ViewNode, string) {
	var out []ui.ViewNode
	focus := ""
	row, slot := d.ConfigIndex()
	for i, config := range d.Configuration() {
		rowID := fmt.Sprintf("%s/config/%d", id, i)
		active := d.Zone() == values.QueryConfig && i == row
		perRow := config.PerRow()
		compact := perRow == 5
		for _, option := range config.Options {
			compact = compact || option.InputLabel != ""
		}
		for start := 0; start < len(config.Options); start += perRow {
			end := min(start+perRow, len(config.Options))
			title := ""
			if start == 0 {
				title = config.Field
			}
			label := textNode(fmt.Sprintf("%s/label/%d", rowID, start), title, "accent")
			if compact {
				label.Box = layout.Constraints{FixedW: min(max(len([]rune(title)), 8), 12)}
			} else {
				label.Box = layout.Constraints{Flex: 1, MinW: 12}
			}
			cells := []ui.ViewNode{label}
			for j := start; j < end; j++ {
				choice := config.Options[j]
				picked := active && j == slot
				var n ui.ViewNode
				if picked && d.EditingPattern() {
					n = queryInlinePill(fmt.Sprintf("%s/%d", rowID, j), choice.InputLabel, d.TextEditor(rowID+"/input", "", true), d.PatternPlaceholder())
				} else {
					n = queryPill(fmt.Sprintf("%s/%d", rowID, j), choice.Label, choice.Tone, choice.Checked, picked, false)
					if compact {
						pillText, _ := n.Props["text"].(string)
						w := len([]rune(pillText))
						if choice.InputLabel != "" || perRow == 5 && j == 2 {
							n.Box = layout.Constraints{Flex: 1, MinW: w}
						} else {
							n.Box = layout.Constraints{FixedW: w}
						}
					}
				}
				if picked {
					focus = n.ID
				}
				cells = append(cells, n)
			}
			out = append(out, queryRow(fmt.Sprintf("%s/row/%d", rowID, start), active && slot >= start && slot < end, cells...))
		}
	}
	return out, focus
}

func queryPill(id, label, tone string, checked, focused, checkbox bool) ui.ViewNode {
	text := "[" + strings.TrimSpace(label) + "]"
	switch {
	case checkbox && checked:
		text = "[✓] " + label
	case checkbox:
		text = "[ ] " + label
	case checked:
		text = "[✓ " + strings.TrimSpace(label) + "]"
	}
	if focused {
		tone = "focus"
	} else if tone == "" && checked {
		tone = "accent"
	}
	if tone == "" {
		tone = "text"
	}
	n := textNode(id, text, tone)
	n.Box.Flex = 1
	n.Focusable = true
	n.Facts = map[string]any{"checked": checked}
	return n
}

func queryInlinePill(id, label string, editor values.TextInput, hint string) ui.ViewNode {
	text := editor.Value()
	runes := []rune(text)
	cursor := editor.Cursor()
	value := string(runes[:cursor]) + "▏" + string(runes[cursor:])
	if text == "" && hint != label {
		value = hint + "▏"
	}
	pill := "[ " + label + ": " + value + " ]"
	n := textNode(id, pill, "focus")
	n.Box = layout.Constraints{Flex: 1, MinW: len([]rune(pill)), FixedH: 1 + strings.Count(pill, "\n")}
	n.Focusable = true
	n.Facts = map[string]any{"checked": text != "", "editing": true}
	return n
}

func queryFooterHint(id string, d values.QueryDraft) ui.ViewNode {
	text := "f/s/g/v: mode · /: filter · Tab: focus · Space: toggle · Enter: apply"
	tone := "muted"
	switch {
	case d.EditingPattern() && d.Mode() == values.QueryGroup:
		text = "Esc/Enter: done editing expression"
		tone = "accent"
	case d.EditingPattern():
		text = "Esc: exit pattern · Enter: done · Alt+T: match · Ctrl+O: logic"
		tone = "accent"
	case d.Zone() == values.QueryInput:
		text = "Type to filter badges · Enter: browse · Esc: clear filter"
		if d.ShowInputBar() {
			text = "Type to filter badges (#f #s #g #v) · Enter: browse · Esc: clear filter"
		}
	default:
		switch {
		case d.GroupTransformFocused():
			text = "Space/Enter/Ctrl+T: transform · i: expression · Tab: badges"
		case d.GroupCollapseFocused():
			text = "Space: toggle collapse · Tab: badges · Enter: apply"
		case d.GroupTransformAvailable():
			text = "Ctrl+T: transform · i: expression · Tab: badges · Enter: apply"
		case d.Mode() == values.QueryGroup && d.Zone() == values.QueryConfig:
			text = "i: expression · Tab: badges · Enter: apply"
		case d.PatternFocused():
			text += " · i: pattern"
		}
		if d.Filtering() {
			text += " · Esc: clear filter"
		} else {
			text += " · Esc: close"
		}
	}
	text += " · Ctrl+R: reset · Ctrl+X: reset all"
	n := textNode(id+"/hint", text, tone)
	n.Box = layout.Constraints{FixedH: 1}
	return n
}

func queryRow(id string, focused bool, children ...ui.ViewNode) ui.ViewNode {
	marker := " "
	if focused {
		marker = "▎"
	}
	gutter := textNode(id+"/gutter", marker, "focus")
	gutter.Box.FixedW = 1
	height := 1
	for _, child := range children {
		height = max(height, child.Box.FixedH)
	}
	return ui.ViewNode{ID: id, Kind: ui.KindHStack, Gap: 1,
		Box: layout.Constraints{FixedH: height}, Children: append([]ui.ViewNode{gutter}, children...)}
}

var queryHeaderSlots = []struct {
	mode     values.QueryMode
	label    string
	fallback string
}{
	{values.QueryFilter, "Filter", "none"},
	{values.QuerySort, "Sort", "none"},
	{values.QueryGroup, "Group", "none"},
	{values.QueryShow, "Show/Hide", "all"},
}

func inlineQueryHeader(nav values.Nav, id string) ui.ViewNode {
	runs := make([]ui.InlineRun, 0, len(queryHeaderSlots)*2)
	for i, slot := range queryHeaderSlots {
		if i > 0 {
			runs = append(runs, ui.InlineRun{Text: "  │  ", Tone: "muted"})
		}
		value := nav.QuerySummary(slot.mode)
		tone := "muted"
		if value != "" {
			tone = "accent"
		} else {
			value = slot.fallback
		}
		runs = append(runs, ui.InlineRun{
			Text: fmt.Sprintf("#%s: %s (%s)", slot.mode, slot.label, value),
			Tone: tone,
		})
	}
	runs = append(runs, ui.InlineRun{Text: "  [g f/s/b/v]", Tone: "muted"})
	return ui.ViewNode{
		ID:    id + "/query-header",
		Kind:  ui.KindText,
		Props: map[string]any{"runs": runs},
		Facts: map[string]any{"queryHeader": true},
	}
}

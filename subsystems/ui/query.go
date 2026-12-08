package ui

import (
	"fmt"
	"slices"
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
	prefix := "#" + string(d.Mode()) + ":"
	input := ui.ViewNode{
		ID: id + "/input", Kind: ui.KindInput, Focusable: true, Tone: "text",
		Box:   layout.Constraints{FixedH: 1, Flex: 1},
		Props: map[string]any{"prefix": prefix, "value": d.Terms(), "cursor": len([]rune(d.Terms()))},
	}
	focus := input.ID
	children := []ui.ViewNode{queryRow(id+"/input-row", d.Zone() == values.QueryInput, input), querySummary(id, d, in.Params)}
	badges, badgeFocus := queryBadgeRows(id, d, in.Params)

	config, configFocus := queryConfigRows(id, d)
	body := ui.ViewNode{ID: id + "/body", Kind: ui.KindScroll, Traits: []string{"scroll"},
		Box: layout.Constraints{Flex: 1}, Children: append(badges, config...)}
	if d.Zone() == values.QueryInput {
		body.Props = map[string]any{"offset": 0}
	}
	children = append(children, body, queryFooterHint(id, d))
	switch d.Zone() {
	case values.QueryBadges:
		focus = badgeFocus
	case values.QueryConfig:
		focus = configFocus
	}
	return ui.ViewNode{
		ID: id, Kind: ui.KindVStack,
		Box: layout.Constraints{Flex: 1}, Children: children,
		Props: map[string]any{"focusTarget": focus},
		Facts: map[string]any{"queryMode": string(d.Mode()), "queryZone": int(d.Zone())},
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
		title := textNode(colID+"/mode", fmt.Sprintf("#%s: %s · %s", key, label, count), tone)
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
	configured := max(1, values.Args(params).Int("badgeColumns", 4))
	width := values.Args(params).Int("width", 0)
	columns := queryBadgeColumns(configured, width)
	maxLabelW := queryBadgeLabelWidth(columns, width)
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
			label := truncateEllipsis(humanizeLabel(badge.Label), maxLabelW)
			n := queryPill(fmt.Sprintf("%s/badge/%d", id, i), label, badge.Tone, d.Selected(badge.Value), active, true)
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

func queryBadgeColumns(configured, width int) int {
	if width > 0 {
		return min(configured, max(1, width/24))
	}
	return min(configured, 2)
}

func queryBadgeLabelWidth(columns, width int) int {
	effective := width
	if effective <= 0 {
		effective = 44
	}
	cellW := max(10, (effective-2-columns)/max(1, columns))
	return max(6, cellW-4)
}

func truncateEllipsis(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	return strings.TrimRight(string(runes[:maxWidth-1]), " ") + "…"
}

func queryConfigRows(id string, d values.QueryDraft) ([]ui.ViewNode, string) {
	var out []ui.ViewNode
	focus := ""
	row, slot := d.ConfigIndex()
	for i, config := range d.Configuration() {
		rowID := fmt.Sprintf("%s/config/%d", id, i)
		active := d.Zone() == values.QueryConfig && i == row
		perRow := config.PerRow()
		for start := 0; start < len(config.Options); start += perRow {
			end := min(start+perRow, len(config.Options))
			title := ""
			if start == 0 {
				title = humanizeLabel(config.Field)
			}
			label := textNode(fmt.Sprintf("%s/label/%d", rowID, start), title, "accent")
			if perRow == 5 {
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
					n = queryPatternPill(fmt.Sprintf("%s/%d", rowID, j), d.PatternText())
				} else {
					n = queryPill(fmt.Sprintf("%s/%d", rowID, j), choice.Label, choice.Tone, choice.Checked, picked, false)
					if perRow == 5 {
						pillText, _ := n.Props["text"].(string)
						w := len([]rune(pillText))
						if j == 2 {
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

func queryPatternPill(id, text string) ui.ViewNode {
	label := "[ Pattern: " + text + "▏ ]"
	n := textNode(id, label, "focus")
	n.Box = layout.Constraints{Flex: 1, MinW: len([]rune(label))}
	n.Focusable = true
	n.Facts = map[string]any{"checked": text != "", "editing": true}
	return n
}

func queryFooterHint(id string, d values.QueryDraft) ui.ViewNode {
	text := "Type filter (#f #s #g #v) · Tab: badges · Ctrl+R: reset · Ctrl+X: reset all · Enter: apply · Esc: close"
	tone := "muted"
	switch {
	case d.EditingPattern():
		text = "Esc: exit pattern · Ctrl+T: match · Ctrl+O: logic · Enter: apply"
		tone = "accent"
	case d.Zone() == values.QueryConfig:
		text = "h/l/j/k: move · Space: toggle · i: pattern · Ctrl+R: reset · Ctrl+X: reset all · Enter: apply · Esc: close"
	case d.Zone() == values.QueryBadges:
		text = "h/l/j/k: move · Space: toggle · Tab: config · Ctrl+R: reset · Ctrl+X: reset all · Enter: apply · Esc: close"
	}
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
	return ui.ViewNode{ID: id, Kind: ui.KindHStack, Gap: 1,
		Box: layout.Constraints{FixedH: 1}, Children: append([]ui.ViewNode{gutter}, children...)}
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
			if slot.mode == values.QueryShow {
				value += " hidden"
			}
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

func columnQueryHeader(nav values.Nav, columns []string, id string) []ui.ViewNode {
	visible := nav.VisibleColumns(columns)
	var summaries []string
	for _, slot := range queryHeaderSlots[:3] {
		value := nav.QuerySummary(slot.mode)
		if value == "" {
			value = slot.fallback
		}
		summaries = append(summaries, slot.label+" "+value)
	}
	summaries = append(summaries, fmt.Sprintf("Cols %d/%d", len(visible), len(columns)))
	summary := textNode(id+"/query-header", strings.Join(summaries, "  │  "), "muted")
	summary.Box.FixedH = 1
	summary.Facts = map[string]any{"queryHeader": true}
	hint := "V cols · g R reset"
	if len(visible) > 0 {
		column := visible[nav.MoveColumn(0, len(visible)).FocusedColumn()]
		hint = "▸ " + column + " · ←/→ col · S sort · f filter · F cycle · B group · V cols · X clear col · g R reset"
	}
	controls := textNode(id+"/query-column", hint, "accent")
	controls.Box.FixedH = 1
	return []ui.ViewNode{summary, controls}
}

func tableColumnHeaders(nav values.Nav, columns []string, focus int) []string {
	headers := slices.Clone(columns)
	sort, groups, filter := nav.SortRules(), nav.GroupFields(), nav.Filter()
	for i, column := range columns {
		if i == focus {
			headers[i] = "▸ " + headers[i]
		}
		for priority, rule := range sort {
			if rule.Field == column {
				direction := "↑"
				if rule.Desc {
					direction = "↓"
				}
				headers[i] += fmt.Sprintf(" %s%d", direction, priority+1)
				break
			}
		}
		if filter.ReferencesField(column) || (filter.Field == column && filter.Query != "") {
			headers[i] += " ⏷"
		}
		if slices.Contains(groups, column) {
			headers[i] += " ⊞"
		}
	}
	return headers
}

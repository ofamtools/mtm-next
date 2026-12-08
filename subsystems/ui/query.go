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
		Box: layout.Constraints{FixedH: 1, Flex: 1},
		Props: map[string]any{
			"prefix":      prefix,
			"value":       d.Terms(),
			"placeholder": "#f: filter field · #s sort · #g group · #v cols",
			"cursor":      len([]rune(d.Terms())),
		},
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
	children = append(children, body, queryFooterHint(id, d, in.Params))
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
	width := values.Args(params).Int("width", 0)
	effective := width
	if effective <= 0 {
		effective = 44
	}
	cellW := max(8, (effective-3)/4)
	var cells []ui.ViewNode
	for _, mode := range []values.QueryMode{values.QueryFilter, values.QuerySort, values.QueryGroup, values.QueryShow} {
		key := string(mode)
		count := d.Count(mode)
		tone := "muted"
		if d.Mode() == mode {
			tone = "accent"
		}
		label, _ := modes[key].(string)
		colID := id + "/summary/" + key
		title := textNode(colID+"/mode", querySummaryTitle(mode, label, count, cellW), tone)
		title.Box.FixedH = 1
		rules := textNode(colID+"/rules", humanizeQuerySummary(d.Summary(mode)), "muted")
		rules.Box.FixedH = 1
		cells = append(cells, ui.ViewNode{ID: colID, Kind: ui.KindVStack,
			Box: layout.Constraints{Flex: 1}, Children: []ui.ViewNode{title, rules}})
	}
	return ui.ViewNode{ID: id + "/summary", Kind: ui.KindHStack, Gap: 1,
		Box: layout.Constraints{FixedH: 2}, Children: cells}
}

func humanizeQuerySummary(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, ",")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		switch {
		case strings.HasPrefix(part, "↑ "):
			parts[i] = "↑ " + humanizeLabel(strings.TrimPrefix(part, "↑ "))
		case strings.HasPrefix(part, "↓ "):
			parts[i] = "↓ " + humanizeLabel(strings.TrimPrefix(part, "↓ "))
		default:
			if idx := strings.Index(part, "!="); idx > 0 {
				parts[i] = humanizeLabel(part[:idx]) + "!=" + part[idx+2:]
			} else if idx := strings.Index(part, "="); idx > 0 {
				parts[i] = humanizeLabel(part[:idx]) + "=" + part[idx+1:]
			} else {
				parts[i] = humanizeLabel(part)
			}
		}
	}
	return strings.Join(parts, ", ")
}

func querySummaryTitle(mode values.QueryMode, label string, count, cellW int) string {
	key := string(mode)
	short := label
	if mode == values.QueryShow && (short == "" || short == "Show/Hide") {
		short = "Cols"
	}
	if short == "" {
		short = key
	}
	if cellW >= 24 {
		countText := fmt.Sprint(count)
		if mode == values.QueryShow {
			countText += " hidden"
		}
		return fmt.Sprintf("#%s: %s · %s", key, label, countText)
	}
	if cellW >= 13 {
		return fmt.Sprintf("#%s %s · %d", key, short, count)
	}
	base := fmt.Sprintf("#%s %s", key, short)
	if count > 0 {
		suffix := fmt.Sprintf(" %d", count)
		if len([]rune(base))+len([]rune(suffix)) <= cellW {
			return base + suffix
		}
		return truncateEllipsis(base, max(4, cellW-len([]rune(suffix)))) + suffix
	}
	return truncateEllipsis(base, cellW)
}

func queryBadgeRows(id string, d values.QueryDraft, params values.Map) ([]ui.ViewNode, string) {
	groups, _ := params["groups"].(map[string]any)
	badges := d.Badges()
	configured := max(1, values.Args(params).Int("badgeColumns", 4))
	width := values.Args(params).Int("width", 0)
	columns := queryBadgeColumns(configured, width)
	maxLabelW := queryBadgeLabelWidth(columns, width)
	labels := disambiguateBadgeLabels(badges, maxLabelW)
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
			n := queryPill(fmt.Sprintf("%s/badge/%d", id, i), labels[i], badge.Tone, d.Selected(badge.Value), active, true)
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

func disambiguateBadgeLabels(badges []values.ChoiceOption, maxWidth int) []string {
	raw := make([]string, len(badges))
	out := make([]string, len(badges))
	groups := make(map[string][]int, len(badges))
	for i, badge := range badges {
		raw[i] = humanizeLabel(badge.Label)
		out[i] = truncateEllipsis(raw[i], maxWidth)
		groups[out[i]] = append(groups[out[i]], i)
	}
	for _, indices := range groups {
		if len(indices) < 2 {
			continue
		}
		common := commonRunePrefix(indices, raw)
		for _, idx := range indices {
			out[idx] = middleEllipsis(raw[idx], common, maxWidth)
		}
	}
	return out
}

func commonRunePrefix(indices []int, raw []string) int {
	first := []rune(raw[indices[0]])
	n := len(first)
	for _, idx := range indices[1:] {
		other := []rune(raw[idx])
		n = min(n, len(other))
		for i := 0; i < n; i++ {
			if first[i] != other[i] {
				n = i
				break
			}
		}
	}
	return n
}

func middleEllipsis(s string, common, maxWidth int) string {
	runes := []rune(s)
	if len(runes) <= maxWidth || maxWidth <= 2 || common >= len(runes) {
		return truncateEllipsis(s, maxWidth)
	}
	maxTail := max(2, maxWidth/2)
	start := common
	if start > 0 && runes[start-1] != ' ' {
		wordStart := start
		for wordStart > 0 && runes[wordStart-1] != ' ' {
			wordStart--
		}
		if common-wordStart < maxTail {
			start = wordStart
		}
	}
	tail := strings.TrimSpace(string(runes[start:]))
	if tail == "" {
		return truncateEllipsis(s, maxWidth)
	}
	tailRunes := []rune(tail)
	if len(tailRunes) > maxTail {
		tailRunes = tailRunes[:maxTail]
	}
	headBudget := maxWidth - 1 - len(tailRunes)
	if headBudget <= 0 {
		return truncateEllipsis(string(tailRunes), maxWidth)
	}
	head := strings.TrimRight(string(runes[:min(headBudget, len(runes))]), " ")
	return head + "…" + string(tailRunes)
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

func queryFooterHint(id string, d values.QueryDraft, params values.Map) ui.ViewNode {
	line1 := "#f #s #g #v · Tab: badges · ^R/^X: reset"
	line2 := "Enter: apply · Esc: close"
	single := "#f #s #g #v · Tab: badges · ^R/^X: reset · Enter: apply · Esc: close"
	tone := "muted"
	switch {
	case d.EditingPattern():
		line1 = "Esc: exit pattern · ^T: match · ^O: logic"
		line2 = "Enter: apply"
		single = "Esc: exit pattern · ^T: match · ^O: logic · Enter: apply"
		tone = "accent"
	case d.Zone() == values.QueryConfig:
		line1 = "hjkl: move · Space: toggle · i: pattern"
		line2 = "^R/^X: reset · Enter: apply · Esc: close"
		single = "hjkl · Space · i: pattern · ^R/^X · Enter: apply · Esc: close"
	case d.Zone() == values.QueryBadges:
		line1 = "hjkl: move · Space: toggle · Tab: config"
		line2 = "^R/^X: reset · Enter: apply · Esc: close"
		single = "hjkl · Space · Tab: config · ^R/^X · Enter: apply · Esc: close"
	}
	width := values.Args(params).Int("width", 0)
	text, height := line1+"\n"+line2, 2
	if width > 0 && width >= len([]rune(single)) {
		text, height = single, 1
	}
	n := textNode(id+"/hint", text, tone)
	n.Box = layout.Constraints{FixedH: height}
	return n
}

func queryRow(id string, focused bool, children ...ui.ViewNode) ui.ViewNode {
	if len(children) == 1 && children[0].Kind == ui.KindInput {
		return ui.ViewNode{ID: id, Kind: ui.KindHStack,
			Box: layout.Constraints{FixedH: 1}, Children: children}
	}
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
		value := humanizeQuerySummary(nav.QuerySummary(slot.mode))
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

func columnQueryHeader(nav values.Nav, columns []string, id string, width ...int) []ui.ViewNode {
	budget := 0
	if len(width) > 0 && width[0] > 0 {
		budget = width[0]
	}
	visible := nav.VisibleColumns(columns)
	if len(columns) == 1 {
		var active []string
		for _, slot := range queryHeaderSlots[:3] {
			if value := humanizeQuerySummary(nav.QuerySummary(slot.mode)); value != "" {
				active = append(active, slot.label+" "+value)
			}
		}
		if len(active) == 0 {
			summary := textNode(id+"/query-header", "f filter · S sort", "muted")
			summary.Box.FixedH = 1
			summary.Facts = map[string]any{"queryHeader": true}
			return []ui.ViewNode{summary}
		}
		summaryText := strings.Join(active, " · ")
		if budget > 0 {
			summaryText = fitQueryTokens(active, " · ", budget)
		}
		summary := textNode(id+"/query-header", summaryText, "muted")
		summary.Box.FixedH = 1
		summary.Facts = map[string]any{"queryHeader": true}
		controlsText := "f filter · S sort · g R"
		if budget > 0 {
			controlsText = fitQueryTokens([]string{"f filter", "S sort", "g R"}, " · ", budget)
		}
		controls := textNode(id+"/query-column", controlsText, "accent")
		controls.Box.FixedH = 1
		return []ui.ViewNode{summary, controls}
	}
	summaryBudget := budget
	if summaryBudget <= 0 {
		summaryBudget = 40
	}
	summary := textNode(id+"/query-header", formatColumnQuerySummary(nav, len(visible), len(columns), summaryBudget), "muted")
	summary.Box.FixedH = 1
	summary.Facts = map[string]any{"queryHeader": true}
	hint := "V cols · g R reset"
	if len(visible) > 0 {
		column := visible[nav.MoveColumn(0, len(visible)).FocusedColumn()]
		hint = formatColumnQueryControls(column, summaryBudget)
	} else if budget > 0 {
		hint = fitQueryTokens([]string{"V cols", "g R reset"}, " · ", budget)
	}
	controls := textNode(id+"/query-column", hint, "accent")
	controls.Box.FixedH = 1
	return []ui.ViewNode{summary, controls}
}

func formatColumnQuerySummary(nav values.Nav, visibleCount, totalCount, budget int) string {
	var allParts []string
	var activeParts []string
	for _, slot := range queryHeaderSlots[:3] {
		value := humanizeQuerySummary(nav.QuerySummary(slot.mode))
		if value != "" {
			clause := slot.label + " " + value
			allParts = append(allParts, clause)
			activeParts = append(activeParts, clause)
		} else {
			allParts = append(allParts, slot.label+" "+slot.fallback)
		}
	}
	colsText := fmt.Sprintf("Cols %d/%d", visibleCount, totalCount)
	allParts = append(allParts, colsText)
	activeParts = append(activeParts, colsText)

	if full := strings.Join(allParts, "  │  "); len([]rune(full)) <= budget {
		return full
	}
	if tight := strings.Join(allParts, " · "); len([]rune(tight)) <= budget {
		return tight
	}
	if active := strings.Join(activeParts, " · "); len([]rune(active)) <= budget {
		return active
	}
	return fitQueryTokens(append([]string{colsText}, activeParts[:len(activeParts)-1]...), " · ", budget)
}

func formatColumnQueryControls(column string, budget int) string {
	base := "▾ " + humanizeLabel(column)
	if budget <= 0 {
		return base + " · ←/→ · S sort · f/F filter · B group · V cols · X clear"
	}
	if len([]rune(base)) >= budget {
		return truncateEllipsis(base, budget)
	}
	out := base
	hints := []struct {
		full     string
		fallback string
	}{
		{full: "←/→"},
		{full: "S sort"},
		{full: "f/F filter", fallback: "f filter"},
		{full: "B group"},
		{full: "V cols"},
		{full: "X clear"},
	}
	for _, h := range hints {
		candidate := out + " · " + h.full
		if len([]rune(candidate)) <= budget {
			out = candidate
			continue
		}
		if h.fallback != "" {
			alt := out + " · " + h.fallback
			if len([]rune(alt)) <= budget {
				out = alt
			}
		}
		break
	}
	return out
}

func fitQueryTokens(tokens []string, sep string, budget int) string {
	if len(tokens) == 0 {
		return ""
	}
	out := tokens[0]
	if budget > 0 && len([]rune(out)) > budget {
		return truncateEllipsis(out, budget)
	}
	for _, tok := range tokens[1:] {
		candidate := out + sep + tok
		if budget > 0 && len([]rune(candidate)) > budget {
			break
		}
		out = candidate
	}
	return out
}

func tableColumnHeaders(nav values.Nav, columns []string, focus int) []string {
	headers := make([]string, len(columns))
	sort, groups, filter := nav.SortRules(), nav.GroupFields(), nav.Filter()
	for i, column := range columns {
		headers[i] = humanizeLabel(column)
		if i == focus {
			headers[i] = "▾ " + headers[i]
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

package ui

import (
	"fmt"
	"math"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ui "ofam.dev/ochazuke/ui"
)

// buildSections projects configured groups as text rows in the shared scroll view.
func buildSections(in values.ViewInput) (ui.ViewNode, error) {
	id := nodeID(in, "sections")
	nav := in.Nav
	if nav == nil {
		return textNode(id, "", "muted"), nil
	}
	summary, activity := nav.ActivitySummary()
	width := values.Args(in.Params).Int("width", 0)
	spacing := values.Args(in.Params).Bool("sectionGap", true)
	summaryFields := values.Args(in.Params).Strings("summaryFields")
	if !values.Args(in.Params).Bool("summaryFieldsEnabled", true) {
		summaryFields = nil
	}
	rows := sectionRows{time: timestampDisplayFromParams(in.Params), id: id, cursor: nav.Window().Cursor, focused: values.Args(in.Params).Bool("focused", false)}
	for _, record := range nav.LeadingItems().Items() {
		if gap, _ := record.Field("gapBefore").AsBool(); gap && spacing {
			rows.add("", "", false)
		}
		if control, _ := record.Field("depthControl").AsBool(); control {
			depth, limit := nav.SectionDepth(), nav.SectionLimit()
			prefix := "Depth "
			label := fmt.Sprintf(" %d", depth)
			cells := values.Args(in.Params).Int("sliderCells", limit)
			if width > 0 {
				// Reserve 1 cell for a scroll bar alongside prefix, brackets, and label.
				avail := width - 1 - len(label) - 2
				if avail-len(prefix) >= 4 {
					avail -= len(prefix)
				} else {
					prefix = ""
				}
				cells = min(cells, max(1, avail))
			}
			cells = max(0, cells)
			filled := int(math.Round(float64(depth*cells) / float64(max(1, limit))))
			rows.add(prefix+"["+strings.Repeat("█", filled)+strings.Repeat("░", cells-filled)+"]"+label,
				record.Field("tone").DisplayText(), true)
		} else {
			label := record.Title()
			if activity {
				label = "      " + label
			}
			rows.add(label, record.Field("tone").DisplayText(), true)
		}
	}
	if activity && summary != "" {
		rows.add("", "", false)
		rows.add(summary, "muted", false)
	}
	activeSection, shown := "", 0
	sectionPage, sectionTotal, sectionExpanded := 0, 0, false
	flushPager := func() {
		if activeSection == "" || !sectionExpanded {
			return
		}
		for _, ctrl := range nav.SectionPagerControls(activeSection, sectionPage, sectionTotal) {
			rows.add(ctrl.Title(), ctrl.Field("tone").DisplayText(), true)
		}
	}
	groups := nav.Groups()
	for groupIndex, group := range groups {
		if activity {
			if group.Items.Empty() && group.Header().Ref().IsZero() {
				continue
			}
			if groupIndex > 0 {
				rows.add("", "", false)
			}
			if nav.ActivityTurnHeaders() {
				title := group.Label
				if turn := group.Header(); !turn.Ref().IsZero() {
					title = turn.Title()
					if stamp := turn.Field("createdAt"); stamp.DisplayText() != "" {
						title += " · " + rows.time.header(stamp.DisplayText())
					}
				}
				rows.add(title, "accent", false)
				if !nav.GroupExpanded(group.Label) {
					continue
				}
			}
			for _, record := range group.Items.Items() {
				rows.addGutter(record.Title(), nav.ActivityGutter(record))
				rows.record(record, summaryFields)
			}
			continue
		}
		first, _ := group.Items.First()
		project := nav.IsProjectRow(first.Ref())
		section := group.Section()
		if section == "" && !nav.HasSections() {
			section = group.Label
		}
		if section != activeSection {
			flushPager()
			activeSection = section
			sectionPage = group.Page()
			sectionTotal = group.Total()
			if !nav.HasSections() {
				sectionTotal = group.Items.Len()
			}
			sectionExpanded = false
			shown = 0
			for _, peer := range groups {
				if peer.Section() == activeSection || (!nav.HasSections() && peer.Section() == "" && peer.Label == activeSection) {
					shown += peer.Items.Len()
				}
			}
			if spacing {
				rows.add("", "", false)
			}
			title := strings.ToUpper(activeSection)
			depth := nav.SectionDepth()
			var count string
			if depth > 0 && group.Total() > depth && shown > 0 {
				start := group.Page()*depth + 1
				end := group.Page()*depth + shown
				totalPages := (group.Total() + depth - 1) / depth
				count = fmt.Sprintf("(%d–%d of %d · p%d/%d)", start, end, group.Total(), group.Page()+1, totalPages)
			} else {
				count = fmt.Sprintf("(showing %d of %d)", shown, sectionTotal)
			}
			if project {
				if !nav.GroupExpanded(group.Label) {
					rows.add(fmt.Sprintf("◈ %s (%d)", title, nav.ProjectPaneCount(first.Ref())), group.Tone(), false)
				}
			} else if width > 0 && len(title)+1+len(count) > width {
				rows.add(title, group.Tone(), false)
				rows.add(count, group.Tone(), false)
			} else {
				rows.add(title+" "+count, group.Tone(), false)
			}
		}
		if group.Label != activeSection {
			rows.add(strings.TrimPrefix(group.Label, activeSection+" / "), group.Tone(), false)
		}
		if nav.GroupExpanded(group.Label) {
			sectionExpanded = true
			for _, record := range group.Items.Items() {
				if nav.IsProjectRow(record.Ref()) {
					rows.add(fmt.Sprintf("◈ %s (%d)", strings.ToUpper(group.Label), nav.ProjectPaneCount(record.Ref())), group.Tone(), true)
					continue
				}
				tone := "text"
				if nav.Matches(rows.item) {
					tone = "match"
				}
				if gutter := nav.RowGutter(record); len(gutter) > 0 {
					rows.addGutter(record.Title(), gutter)
				} else {
					rows.add(record.Title(), tone, true)
				}
				rows.record(record, summaryFields)
			}
		}
	}
	flushPager()
	return ui.ViewNode{ID: id, Kind: ui.KindScroll, Traits: []string{"scroll", "nav"},
		Padding: [4]int{1, 0, 0, 0},
		Props:   map[string]any{"focusTarget": rows.focus}, Children: rows.nodes,
		Facts: map[string]any{"rows": rows.item, "depth": nav.SectionDepth(), "cursor": nav.Window().Cursor}}, nil
}

type sectionRows struct {
	time    timestampDisplay
	id      string
	cursor  int
	focused bool
	item    int
	focus   string
	nodes   []ui.ViewNode
}

func (r *sectionRows) add(label, tone string, selectable bool) {
	id := fmt.Sprintf("%s/line/%d", r.id, len(r.nodes))
	if selectable {
		id = fmt.Sprintf("%s/item/%d", r.id, r.item)
		if r.item == r.cursor {
			r.focus = id
			if r.focused {
				tone = "focus"
			}
		}
		r.item++
	}
	n := textNode(id, label, tone)
	n.Box = layout.Constraints{FixedH: 1}
	n.Focusable = selectable
	if selectable && id == r.focus {
		n.Facts = map[string]any{"selected": true}
	}
	r.nodes = append(r.nodes, n)
}

func (r *sectionRows) addGutter(label string, gutter []values.ChoiceOption) {
	var runs []ui.InlineRun
	var prefix strings.Builder
	for _, part := range gutter {
		glyph := part.Label
		if glyph == "" {
			glyph = " "
		}
		prefix.WriteString(glyph + " ")
		runs = append(runs, ui.InlineRun{Label: glyph + " ", Tone: part.Tone})
	}
	r.add(prefix.String()+label, "text", true)
	runs = append(runs, ui.InlineRun{Label: label, Tone: r.nodes[len(r.nodes)-1].Tone})
	r.nodes[len(r.nodes)-1].Props["runs"] = runs
}

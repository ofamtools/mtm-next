package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi"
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
	activeSection, activeTopCollapsed, shown := "", false, 0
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
				turn, selectable := group.HeaderRow()
				if !selectable {
					turn = group.Header()
				}
				title := group.Label
				if !turn.Ref().IsZero() {
					title = turn.Title()
					if stamp := turn.Field("createdAt"); stamp.DisplayText() != "" {
						title += " · " + rows.time.header(stamp.DisplayText())
					}
				}
				if !nav.GroupExpanded(group.Label) {
					if count := group.ChildCount(); count > 0 {
						title = fmt.Sprintf("%s (%d)", title, count)
					}
					rows.add(title, "accent", !group.Items.Empty())
					continue
				}
				rows.add(title, "accent", selectable)
				if selectable {
					rows.record(turn, nil)
					rows.preview(turn.Field(values.Args(in.Params).String("headerSummaryField", "")).DisplayText(), width)
				}
			}
			nested := nav.ActivityFocusableHeaders() && !group.Header().Ref().IsZero()
			for _, record := range group.Items.Items() {
				if nested && record.Ref() == group.Header().Ref() {
					continue
				}
				gutter := nav.ActivityGutter(record)
				if nested {
					gutter = append([]values.ChoiceOption{{}}, gutter...)
				}
				rows.addGutter(record.Title(), gutter)
				rows.record(record, summaryFields)
			}
			continue
		}
		first, _ := group.Items.First()
		project := nav.IsProjectHeader(first)
		expanded := nav.GroupExpanded(group.Label)
		heading := expanded && nav.HasGroupHeadingRow(group)
		section := group.Section()
		if section == "" && !nav.HasSections() {
			section = group.Label
		}
		topCollapsed := !expanded && group.Label == section
		if section != activeSection {
			flushPager()
			prevTopCollapsed := activeTopCollapsed
			activeSection = section
			activeTopCollapsed = topCollapsed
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
			if shown > sectionTotal {
				sectionTotal = shown
			}
			if spacing && !(topCollapsed && prevTopCollapsed) {
				rows.add("", "", false)
			}
			if !topCollapsed {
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
				ownHeading := heading && group.Label == activeSection
				if project {
					// Selectable project header renders as the first row when expanded.
				} else if width > 0 && len(title)+1+len(count) > width {
					rows.add(title, group.Tone(), ownHeading)
					rows.add(count, group.Tone(), false)
				} else {
					rows.add(title+" "+count, group.Tone(), ownHeading)
				}
				if ownHeading {
					markGroupRow(&rows, group, false)
				}
			}
		}
		if !expanded {
			if !group.Items.Empty() {
				addCollapsedGroupRow(&rows, *nav, group, in.Params)
			}
			continue
		}
		if group.Label != activeSection {
			label := strings.TrimPrefix(group.Label, activeSection+" / ")
			if gutter := nav.CollapsedGroupGutter(group); heading && len(gutter) > 0 {
				rows.addGutterTone(label, group.Tone(), gutter)
			} else {
				rows.add(label, group.Tone(), heading)
			}
			if heading {
				markGroupRow(&rows, group, false)
			}
		}
		sectionExpanded = true
		for _, record := range group.Items.Items() {
			if nav.IsProjectHeader(record) {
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

// preview appends a muted one-line snippet to the last row, cut to the width left.
func (r *sectionRows) preview(text string, width int) {
	text = singleLineText(text)
	if text == "" || len(r.nodes) == 0 {
		return
	}
	n := &r.nodes[len(r.nodes)-1]
	text = "  " + text
	if width > 0 {
		label, _ := n.Props["text"].(string)
		// Leave one cell for a scroll bar.
		text = ansi.Truncate(text, max(0, width-1-ansi.StringWidth(label)), "…")
	}
	runs, _ := n.Props["runs"].([]ui.InlineRun)
	n.Props["runs"] = append(runs, ui.InlineRun{Label: text, Tone: "muted"})
}

func (r *sectionRows) addGutter(label string, gutter []values.ChoiceOption) {
	r.addGutterTone(label, "text", gutter)
}

func (r *sectionRows) addGutterTone(label, tone string, gutter []values.ChoiceOption) {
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
	r.add(prefix.String()+label, tone, true)
	runs = append(runs, ui.InlineRun{Label: label, Tone: r.nodes[len(r.nodes)-1].Tone})
	r.nodes[len(r.nodes)-1].Props["runs"] = runs
}

func collapsedGroupDisplay(nav values.Nav, group values.Group, params values.Map) ([]values.ChoiceOption, string, string) {
	gutter := nav.CollapsedGroupGutter(group)
	if !nav.HasPanes() {
		if header := group.Header(); !header.Ref().IsZero() {
			for _, badge := range flagGutter(header, params) {
				if badge.Text == "" {
					continue
				}
				dup := false
				for _, existing := range gutter {
					if existing.Label == badge.Text && existing.Tone == badge.Tone {
						dup = true
						break
					}
				}
				if !dup {
					gutter = append(gutter, values.ChoiceOption{Label: badge.Text, Tone: badge.Tone})
				}
			}
		}
	}
	title := values.CollapsedGroupTitle(group)
	count := group.Items.Len()
	if first, ok := group.Items.First(); ok && nav.IsProjectHeader(first) {
		title = strings.ToUpper(group.Label)
		count = nav.ProjectPaneCount(first.Ref())
	}
	tone := group.Tone()
	if tone == "" {
		tone = "text"
	}
	return gutter, fmt.Sprintf("%s (%d)", title, count), tone
}

func collapsedGroupLine(nav values.Nav, group values.Group, params values.Map) string {
	gutter, label, _ := collapsedGroupDisplay(nav, group, params)
	var parts []string
	for _, part := range gutter {
		if text := strings.TrimSpace(part.Label); text != "" {
			parts = append(parts, text)
		}
	}
	parts = append(parts, label)
	return strings.Join(parts, " ")
}

func addCollapsedGroupRow(rows *sectionRows, nav values.Nav, group values.Group, params values.Map) {
	gutter, label, tone := collapsedGroupDisplay(nav, group, params)
	if len(gutter) > 0 {
		rows.addGutterTone(label, tone, gutter)
	} else {
		rows.add(label, tone, true)
	}
	markGroupRow(rows, group, true)
}

// markGroupRow tags the last row as the selectable row of group.
func markGroupRow(rows *sectionRows, group values.Group, collapsed bool) {
	n := &rows.nodes[len(rows.nodes)-1]
	if n.Facts == nil {
		n.Facts = map[string]any{}
	}
	n.Facts["groupCollapsed"] = collapsed
	n.Facts["groupLabel"] = group.Label
	n.Facts["groupCount"] = group.Items.Len()
}

func collapsedTableRow(nav values.Nav, group values.Group, cols []string, params values.Map, hasDecorators bool) ui.TableRowSpec {
	gutter, label, _ := collapsedGroupDisplay(nav, group, params)
	var row ui.TableRowSpec
	row.Tone = "accent"
	if hasDecorators {
		var parts []string
		var spans []ui.ToneSpan
		offset := 0
		for _, part := range gutter {
			text := strings.TrimSpace(part.Label)
			if text == "" {
				continue
			}
			end := offset + len([]rune(text))
			spans = append(spans, ui.ToneSpan{From: offset, To: end, Tone: part.Tone})
			parts = append(parts, text)
			offset = end + 1
		}
		row.Cells = append(row.Cells, strings.Join(parts, " "))
		row.CellTones = append(row.CellTones, "text")
		if len(spans) > 0 {
			row.CellSpans = make([][]ui.ToneSpan, len(cols)+1)
			row.CellSpans[0] = spans
		}
		for i := range cols {
			if i == 0 {
				row.Cells = append(row.Cells, label)
				row.CellTones = append(row.CellTones, "accent")
			} else {
				row.Cells = append(row.Cells, "")
				row.CellTones = append(row.CellTones, "")
			}
		}
		return row
	}
	line := collapsedGroupLine(nav, group, params)
	for i := range cols {
		if i == 0 {
			row.Cells = append(row.Cells, line)
			row.CellTones = append(row.CellTones, "accent")
		} else {
			row.Cells = append(row.Cells, "")
			row.CellTones = append(row.CellTones, "")
		}
	}
	return row
}

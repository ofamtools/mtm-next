package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type showDossierOpts struct {
	width              int
	showRelationsGraph bool
	relationGraph      *values.RelationGraph
}

func resolveShowRelationGraph(rec values.Record, params values.Map) *values.RelationGraph {
	if raw, ok := params["relationGraph"]; ok && raw != nil {
		switch g := raw.(type) {
		case values.RelationGraph:
			return &g
		case *values.RelationGraph:
			return g
		}
	}
	args := values.Args(params)
	if !args.Bool("showRelationsGraph", true) {
		return nil
	}
	g := rec.WithReader(nil).BuildRelationGraph(args.Int("maxDepth", 2), nil, showRelationGraphFocus(rec))
	return &g
}

func relationGraphHasEdges(g *values.RelationGraph) bool {
	return g != nil && len(g.Nodes) > 0 && len(g.Nodes[0].Children) > 0
}

func dossierProperties(id string, record values.Record, properties []showProperty, opts showDossierOpts) []ochazukeui.ViewNode {
	plan := record.PlanShowDossier()
	if !plan.Tailored {
		return fallbackDossierProperties(id, record, properties, plan, opts)
	}
	return tailoredDossierProperties(id, record, properties, plan, opts)
}

func fallbackDossierProperties(id string, record values.Record, properties []showProperty, plan values.ShowDossierPlan, opts showDossierOpts) []ochazukeui.ViewNode {
	width := opts.width
	var title, metadata, content, short, unset []ochazukeui.ViewNode
	for _, idx := range plan.FallbackTitles {
		title = append(title, properties[idx].headingNode())
	}
	for _, idx := range plan.FallbackMeta {
		metadata = append(metadata, properties[idx].chip(width, true))
	}
	for _, idx := range plan.FallbackContent {
		content = append(content, properties[idx].prose(true))
	}
	for _, idx := range plan.FallbackShort {
		short = append(short, properties[idx].chip(width, true))
	}
	for _, idx := range plan.Unset {
		unset = append(unset, properties[idx].chip(width, true))
	}
	if len(title) == 0 {
		title = append(title, textNode(id+"/heading", record.HumanTitle(), "heading"))
	}
	out := append(title, wrappedShowChips(id+"/metadata", metadata, width)...)
	out = append(out, content...)
	out = append(out, wrappedShowChips(id+"/short", short, width)...)
	if opts.showRelationsGraph && relationGraphHasEdges(opts.relationGraph) {
		secID := id + "/section/relations"
		out = append(out, ochazukeui.ViewNode{
			ID: secID, Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
			Children: []ochazukeui.ViewNode{
				sectionHeadingNode(secID+"/heading", "Relations"),
				buildEmbeddedRelationGraph(secID+"/graph", *opts.relationGraph, width),
			},
		})
	}
	if len(unset) > 0 {
		out = append(out, unsetFieldsTray(id, unset, width))
	}
	return out
}

func tailoredDossierProperties(id string, record values.Record, properties []showProperty, plan values.ShowDossierPlan, opts showDossierOpts) []ochazukeui.ViewNode {
	width := opts.width
	var out []ochazukeui.ViewNode

	// 1. Hero Band: icon pill, bold focusable title, subtitle chips, semantic badges, toggle pills.
	out = append(out, buildShowHeroBand(id+"/hero", record, properties, plan, width))

	// 2. Declared Sections in exact JSON order.
	for _, sec := range plan.Sections {
		if node, ok := buildShowDeclaredSection(id, sec, properties, opts); ok {
			out = append(out, node)
		}
	}

	// 3. Automatic Trailing Trays (Law 1: zero omitted properties).
	if len(plan.More) > 0 {
		out = append(out, buildShowMoreTray(id+"/more", properties, plan.More, width))
	}
	if len(plan.Unset) > 0 {
		unset := make([]ochazukeui.ViewNode, 0, len(plan.Unset))
		for _, idx := range plan.Unset {
			unset = append(unset, properties[idx].chip(width, true))
		}
		out = append(out, unsetFieldsTray(id, unset, width))
	}
	return out
}

func buildShowHeroBand(id string, record values.Record, properties []showProperty, plan values.ShowDossierPlan, width int) ochazukeui.ViewNode {
	spec := cardSpecFor(record)
	var titleNode ochazukeui.ViewNode
	if plan.HeroTitle >= 0 {
		titleNode = properties[plan.HeroTitle].headingNode()
	} else {
		titleNode = textNode(id+"/heading", record.HumanTitle(), "heading")
	}
	titleNode.Box.Flex = 1

	var heroKids []ochazukeui.ViewNode
	if spec.Icon != "" {
		pillLabel := spec.Icon
		if nounTitle := strings.TrimSpace(record.Schema().Title); nounTitle != "" {
			pillLabel = spec.Icon + " " + nounTitle
		}
		pillText := " " + pillLabel + " "
		iconPill := ochazukeui.ViewNode{
			ID:   id + "/icon",
			Kind: ochazukeui.KindText,
			Tone: spec.AccentTone,
			Box:  layout.Constraints{FixedH: 1, FixedW: utf8.RuneCountInString(pillText)},
			Props: map[string]any{
				"text": pillText,
				"runs": []ochazukeui.InlineRun{{Kind: "badge", Label: pillText, Tone: spec.AccentTone}},
			},
		}
		heroKids = append(heroKids, ochazukeui.ViewNode{
			ID:       id + "/title-row",
			Kind:     ochazukeui.KindHStack,
			Gap:      1,
			Children: []ochazukeui.ViewNode{iconPill, titleNode},
		})
	} else {
		heroKids = append(heroKids, titleNode)
	}

	if len(plan.HeroSubtitles) > 0 {
		subs := make([]ochazukeui.ViewNode, 0, len(plan.HeroSubtitles))
		for _, idx := range plan.HeroSubtitles {
			subs = append(subs, properties[idx].heroSubtitleChip(width))
		}
		heroKids = append(heroKids, wrappedShowChips(id+"/subtitles", subs, width)...)
	}

	if len(plan.HeroBadges) > 0 {
		badges := make([]ochazukeui.ViewNode, 0, len(plan.HeroBadges))
		for _, idx := range plan.HeroBadges {
			badges = append(badges, properties[idx].heroBadgeChip(width))
		}
		heroKids = append(heroKids, wrappedShowChips(id+"/badges", badges, width)...)
	}

	if len(plan.HeroToggles) > 0 {
		toggles := make([]ochazukeui.ViewNode, 0, len(plan.HeroToggles))
		for _, idx := range plan.HeroToggles {
			toggles = append(toggles, properties[idx].chip(width, true))
		}
		heroKids = append(heroKids, wrappedShowChips(id+"/toggles", toggles, width)...)
	}

	return ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindVStack,
		Padding:  [4]int{0, 0, 0, 0},
		Facts:    map[string]any{"hero": true},
		Children: heroKids,
	}
}

func buildShowDeclaredSection(id string, sec values.ShowSectionPlan, properties []showProperty, opts showDossierOpts) (ochazukeui.ViewNode, bool) {
	width := opts.width
	secID := id + "/section/" + sec.ID
	title := strings.TrimSpace(sec.Title)
	if title == "" {
		title = values.HumanizeLabel(sec.ID)
	}
	heading := sectionHeadingNode(secID+"/heading", title)

	switch sec.Kind {
	case "prose":
		if len(sec.FieldIndices) == 0 {
			return ochazukeui.ViewNode{}, false
		}
		kids := []ochazukeui.ViewNode{heading}
		for _, idx := range sec.FieldIndices {
			kids = append(kids, properties[idx].prose(true))
		}
		return ochazukeui.ViewNode{
			ID: secID, Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
			Facts: map[string]any{"sectionKind": "prose"}, Children: kids,
		}, true

	case "card-grid":
		if len(sec.FieldIndices) == 0 {
			return ochazukeui.ViewNode{}, false
		}
		secProps := make([]showProperty, 0, len(sec.FieldIndices))
		for _, idx := range sec.FieldIndices {
			secProps = append(secProps, properties[idx])
		}
		columns := 2
		if width >= 82 {
			columns = 3
		} else if width < 36 {
			columns = 1
		}
		kids := append([]ochazukeui.ViewNode{heading}, showTileRows(secID+"/tiles", secProps, width, columns)...)
		return ochazukeui.ViewNode{
			ID: secID, Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
			Facts: map[string]any{"sectionKind": "card-grid"}, Children: kids,
		}, true

	case "badges":
		if len(sec.FieldIndices) == 0 {
			return ochazukeui.ViewNode{}, false
		}
		chips := make([]ochazukeui.ViewNode, 0, len(sec.FieldIndices))
		for _, idx := range sec.FieldIndices {
			chips = append(chips, properties[idx].chip(width, true))
		}
		kids := append([]ochazukeui.ViewNode{heading}, wrappedShowChips(secID+"/badges", chips, width)...)
		return ochazukeui.ViewNode{
			ID: secID, Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
			Facts: map[string]any{"sectionKind": "badges"}, Children: kids,
		}, true

	case "relation-graph":
		if opts.showRelationsGraph && opts.relationGraph != nil {
			graphNode := buildEmbeddedRelationGraph(secID+"/graph", *opts.relationGraph, width)
			return ochazukeui.ViewNode{
				ID: secID, Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
				Facts:    map[string]any{"sectionKind": "relation-graph"},
				Children: []ochazukeui.ViewNode{heading, graphNode},
			}, true
		}
		// Opt-out (show.relationsGraph=false): show compact read-only reference chips without duplicating field facts.
		chips := compactRelationSummaryChips(secID+"/chips", properties, width)
		if len(chips) == 0 {
			return ochazukeui.ViewNode{}, false
		}
		kids := append([]ochazukeui.ViewNode{heading}, wrappedShowChips(secID+"/chips", chips, width)...)
		return ochazukeui.ViewNode{
			ID: secID, Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
			Facts: map[string]any{"sectionKind": "relations-compact"}, Children: kids,
		}, true

	default:
		if len(sec.FieldIndices) == 0 {
			return ochazukeui.ViewNode{}, false
		}
		chips := make([]ochazukeui.ViewNode, 0, len(sec.FieldIndices))
		for _, idx := range sec.FieldIndices {
			chips = append(chips, properties[idx].chip(width, true))
		}
		kids := append([]ochazukeui.ViewNode{heading}, wrappedShowChips(secID+"/chips", chips, width)...)
		return ochazukeui.ViewNode{
			ID: secID, Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
			Children: kids,
		}, true
	}
}

func buildShowMoreTray(id string, properties []showProperty, indices []int, width int) ochazukeui.ViewNode {
	kids := []ochazukeui.ViewNode{
		mutedHeadingNode(id+"/label", "More Properties"),
	}
	var batch []ochazukeui.ViewNode
	batchNum := 0
	flush := func() {
		if len(batch) == 0 {
			return
		}
		kids = append(kids, wrappedShowChips(fmt.Sprintf("%s/chips/%d", id, batchNum), batch, width)...)
		batch = nil
		batchNum++
	}
	for _, idx := range indices {
		p := properties[idx]
		if p.field.IsProse() {
			flush()
			kids = append(kids, p.prose(true))
			continue
		}
		batch = append(batch, p.chip(width, true))
	}
	flush()
	return ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindVStack,
		Padding:  [4]int{1, 0, 0, 0},
		Children: kids,
	}
}

func unsetFieldsTray(id string, unset []ochazukeui.ViewNode, width int) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{
		ID: id + "/unset", Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
		Children: append([]ochazukeui.ViewNode{mutedHeadingNode(id+"/unset/label", "Unset fields")},
			wrappedShowChips(id+"/unset/chips", unset, width)...),
	}
}

func sectionHeadingNode(id, title string) ochazukeui.ViewNode {
	node := textNode(id, title, "accent")
	node.Box = layout.Constraints{FixedH: 1}
	return node
}

func mutedHeadingNode(id, title string) ochazukeui.ViewNode {
	node := textNode(id, title, "muted")
	node.Box = layout.Constraints{FixedH: 1}
	return node
}

func buildEmbeddedRelationGraph(id string, graph values.RelationGraph, width int) ochazukeui.ViewNode {
	node, err := BuildRelationGraph(values.ViewInput{
		Params: values.Map{
			"id":            id,
			"relationGraph": graph,
			"width":         width,
			"focused":       false,
			"scroll":        false,
		},
	})
	if err != nil {
		return textNode(id+"/error", err.Error(), "error")
	}
	node.Focusable = false
	if node.Facts == nil {
		node.Facts = map[string]any{}
	}
	node.Facts["embeddedRelationGraph"] = true
	return node
}

func compactRelationSummaryChips(id string, properties []showProperty, width int) []ochazukeui.ViewNode {
	var chips []ochazukeui.ViewNode
	for _, p := range properties {
		if p.unset || p.facts["ref"] == nil {
			continue
		}
		label := " " + singleLine(p.label+": "+p.text) + " "
		label = compactShowText(label, max(1, width))
		node := ochazukeui.ViewNode{
			ID:   fmt.Sprintf("%s/%s", id, p.field.Name),
			Kind: ochazukeui.KindText,
			Tone: "accent",
			Box:  layout.Constraints{FixedH: 1, FixedW: min(width, utf8.RuneCountInString(label))},
			Props: map[string]any{
				"text": label,
				"runs": []ochazukeui.InlineRun{{Kind: "badge", Text: label, Tone: "accent"}},
			},
		}
		chips = append(chips, node)
	}
	return chips
}

func (p showProperty) headingNode() ochazukeui.ViewNode {
	node := p.node(ochazukeui.KindText)
	glyph, cursorTone := p.cursor()
	node.Props = map[string]any{
		"text": glyph + p.text,
		"runs": []ochazukeui.InlineRun{
			{Text: glyph, Tone: cursorTone},
			{Text: p.text, Tone: "title"},
		},
	}
	node.Tone = "heading"
	return node
}

func (p showProperty) heroSubtitleChip(width int) ochazukeui.ViewNode {
	glyph, cursorTone := p.cursor()
	tone := p.tone
	if tone == "" {
		tone = "muted"
	}
	var text string
	if p.facts["ref"] != nil {
		text = p.badgeValueText()
	} else {
		text = p.label + ": " + p.badgeValueText()
	}
	text = " " + singleLine(text) + " "
	node := p.node(ochazukeui.KindText)
	node.Tone = tone
	node.Props = map[string]any{"text": text}
	text = compactShowText(text, max(1, width-utf8.RuneCountInString(glyph)))
	node.Props["runs"] = []ochazukeui.InlineRun{
		{Text: glyph, Tone: cursorTone},
		{Kind: "badge", Text: text, Tone: tone},
	}
	node.Box = layout.Constraints{FixedH: 1, FixedW: min(width, utf8.RuneCountInString(glyph+text))}
	return node
}

func (p showProperty) heroBadgeChip(width int) ochazukeui.ViewNode {
	if p.tone == "" {
		p.tone = "info"
	}
	return p.chip(width, true)
}

func (p showProperty) prose(focusable bool) ochazukeui.ViewNode {
	node := p.node(ochazukeui.KindVStack)
	node.Padding = [4]int{1, 0, 1, 0}
	node.Focusable = focusable
	if !focusable {
		node.Facts = nil // the corresponding strip cell is the editable property
	}
	glyph, tone := "", "muted"
	if focusable {
		glyph, tone = p.cursor()
	}
	if tone == "" {
		tone = "muted"
	}
	label := textNode(p.id+"/prose-label", glyph+p.label, tone)
	value := textNode(p.id+"/prose-value", p.value, p.tone)
	if p.field.DisplayFormat() == "markdown" {
		value.Kind = ochazukeui.KindMarkdown
		value.Props = map[string]any{"markdown": p.value}
	}
	node.Children = []ochazukeui.ViewNode{label, value}
	return node
}

func (p showProperty) chip(width int, badge bool) ochazukeui.ViewNode {
	glyph, cursorTone := p.cursor()
	text := p.text
	if !p.field.IsToggle() {
		text = p.label + ": " + p.badgeValueText()
	}
	text = " " + singleLine(text) + " "
	node := p.node(ochazukeui.KindText)
	node.Tone = p.tone
	node.Props = map[string]any{"text": text}
	text = compactShowText(text, max(1, width-utf8.RuneCountInString(glyph)))
	kind := "text"
	if badge {
		kind = "badge"
	}
	node.Props["runs"] = []ochazukeui.InlineRun{
		{Text: glyph, Tone: cursorTone},
		{Kind: kind, Text: text, Tone: p.tone},
	}
	node.Box = layout.Constraints{FixedH: 1, FixedW: min(width, utf8.RuneCountInString(glyph+text))}
	return node
}

func singleLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func compactShowText(text string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) > width {
		return string(runes[:width-1]) + "…"
	}
	return text
}

func wrappedShowChips(id string, chips []ochazukeui.ViewNode, width int) []ochazukeui.ViewNode {
	var rows []ochazukeui.ViewNode
	start, used := 0, 0
	for i, chip := range chips {
		if used > 0 && used+1+chip.Box.FixedW > width {
			rows = append(rows, showChipRow(id, len(rows), chips[start:i]))
			start, used = i, 0
		}
		if used > 0 {
			used++
		}
		used += chip.Box.FixedW
	}
	if start < len(chips) {
		rows = append(rows, showChipRow(id, len(rows), chips[start:]))
	}
	return rows
}

func showChipRow(id string, index int, chips []ochazukeui.ViewNode) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{
		ID: fmt.Sprintf("%s/%d", id, index), Kind: ochazukeui.KindHStack, Gap: 1,
		Box: layout.Constraints{FixedH: 1}, Children: chips,
	}
}

func gridProperties(id string, properties []showProperty, width int) []ochazukeui.ViewNode {
	var toggles []ochazukeui.ViewNode
	var tiles, unset []showProperty
	for _, property := range properties {
		switch {
		case property.field.IsToggle():
			toggles = append(toggles, property.chip(width, true))
		case property.unset:
			unset = append(unset, property)
		default:
			tiles = append(tiles, property)
		}
	}
	out := wrappedShowChips(id+"/toggles", toggles, width)
	columns := 2
	if width >= 82 {
		columns = 3
	}
	out = append(out, showTileRows(id+"/tiles", tiles, width, columns)...)
	if len(unset) > 0 {
		out = append(out, textNode(id+"/unset/label", "Unset fields", "muted"))
		out = append(out, showTileRows(id+"/unset/tiles", unset, width, columns)...)
	}
	return out
}

func showTileRows(id string, fields []showProperty, width, columns int) []ochazukeui.ViewNode {
	const gap = 2
	columns = max(1, columns)
	tileWidth := max(1, (width-gap*(columns-1))/columns)
	var rows []ochazukeui.ViewNode
	for i := 0; i < len(fields); i += columns {
		row := ochazukeui.ViewNode{
			ID: fmt.Sprintf("%s/%d", id, len(rows)), Kind: ochazukeui.KindHStack, Gap: gap,
			Box: layout.Constraints{FixedH: 3},
		}
		for _, property := range fields[i:min(i+columns, len(fields))] {
			tile := property.node(ochazukeui.KindVStack)
			tile.Box = layout.Constraints{FixedW: tileWidth}
			glyph, tone := property.cursor()
			if tone == "" {
				tone = "muted"
			}
			label := textNode(property.id+"/tile-label", compactShowText(glyph+property.label, tileWidth), tone)
			valText := compactShowText(singleLine(property.badgeValueText()), tileWidth)
			value := textNode(property.id+"/tile-value", valText, property.tone)
			if property.dropdown || property.field.IsToggle() {
				pillText := compactShowText(" "+singleLine(property.badgeValueText())+" ", tileWidth)
				value.Props["runs"] = []ochazukeui.InlineRun{{Kind: "badge", Text: pillText, Tone: property.tone}}
			}
			label.Box.FixedH, value.Box.FixedH = 1, 1
			tile.Children = []ochazukeui.ViewNode{label, value}
			row.Children = append(row.Children, tile)
		}
		rows = append(rows, row)
	}
	return rows
}

func stripProperties(id string, fields []showProperty, active, width int) ochazukeui.ViewNode {
	node := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindTable, Focusable: len(fields) > 0,
		Box: layout.Constraints{FixedH: 3},
	}
	if len(fields) == 0 {
		return node
	}
	widths := make([]int, 0, len(fields))
	row := ochazukeui.TableRowSpec{}
	columnFields := make([]string, 0, len(fields))
	for _, field := range fields {
		text := singleLine(field.text)
		glyph, tone := field.cursor()
		cellWidth := min(width, min(28, max(6, 2+utf8.RuneCountInString(text), utf8.RuneCountInString(field.label))))
		widths = append(widths, cellWidth)
		columnFields = append(columnFields, field.field.Name)
		row.Cells = append(row.Cells, text)
		row.CellTones = append(row.CellTones, field.tone)
		row.CellIcons = append(row.CellIcons, strings.TrimSpace(glyph))
		row.IconTones = append(row.IconTones, tone)
	}
	start, end := stripColumnWindow(widths, active, width)
	visible := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		label, prefix, suffix := fields[i].label, "", ""
		if i == start && start > 0 {
			prefix = "‹ "
		}
		if i == end-1 && end < len(fields) {
			suffix = " ›"
		}
		label = prefix + compactShowText(label, widths[i]-utf8.RuneCountInString(prefix+suffix)) + suffix
		visible = append(visible, map[string]any{"title": label, "key": columnFields[i], "width": widths[i]})
	}
	node.Facts = fields[active].facts
	node.Props = map[string]any{
		"columns": visible, "columnFields": columnFields, "columnOffset": start,
		"rows": []ochazukeui.TableRowSpec{{
			Cells: row.Cells[start:end], CellTones: row.CellTones[start:end],
			CellIcons: row.CellIcons[start:end], IconTones: row.IconTones[start:end],
		}},
		"selected": 0, "selectedCol": active - start,
	}
	return node
}

// stripColumnWindow scrolls a contiguous column window just far enough to show the active cell.
func stripColumnWindow(widths []int, active, width int) (int, int) {
	start, end, used := 0, 0, 0
	for end <= active {
		if end > start {
			used += 2
		}
		used += widths[end]
		end++
		for used > width && start < end-1 {
			used -= widths[start] + 2
			start++
		}
	}
	for end < len(widths) && used+2+widths[end] <= width {
		used += 2 + widths[end]
		end++
	}
	return start, end
}

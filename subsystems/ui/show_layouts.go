package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func dossierProperties(id string, record values.Record, properties []showProperty, width int) []ochazukeui.ViewNode {
	var title, metadata, content, short, unset []ochazukeui.ViewNode
	schema := record.Schema()
	for _, property := range properties {
		switch property.field.PropertyGroup(schema) {
		case values.PropertyTitle:
			node := property.node(ochazukeui.KindText)
			glyph, _ := property.cursor()
			node.Props = map[string]any{"text": glyph + property.text}
			node.Tone = "heading"
			title = append(title, node)
		case values.PropertyMetadata:
			metadata = append(metadata, property.chip(width, true))
		case values.PropertyContent:
			content = append(content, property.prose(true))
		case values.PropertyUnset:
			unset = append(unset, property.chip(width, true))
		default:
			short = append(short, property.chip(width, true))
		}
	}
	if len(title) == 0 {
		title = append(title, textNode(id+"/heading", record.HumanTitle(), "heading"))
	}
	out := append(title, wrappedShowChips(id+"/metadata", metadata, width)...)
	out = append(out, content...)
	out = append(out, wrappedShowChips(id+"/short", short, width)...)
	if len(unset) > 0 {
		tray := ochazukeui.ViewNode{
			ID: id + "/unset", Kind: ochazukeui.KindVStack, Padding: [4]int{1, 0, 0, 0},
			Children: append([]ochazukeui.ViewNode{textNode(id+"/unset/label", "Unset fields", "muted")},
				wrappedShowChips(id+"/unset/chips", unset, width)...),
		}
		out = append(out, tray)
	}
	return out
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
		text = p.label + ": " + text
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
			value := textNode(property.id+"/tile-value", compactShowText(singleLine(property.text), tileWidth), property.tone)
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

package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func buildSpotlightComposer(in values.ViewInput) (ochazukeui.ViewNode, error) {
	id := nodeID(in, "spotlight-composer")
	args := values.Args(in.Params)
	composer, _ := args["composer"].(*values.SpotlightComposer)
	if composer == nil {
		cfg := decodeTextConfig[values.ComposerConfig](in.Params)
		preview := values.NewSpotlightComposer(cfg, nil, nil)
		composer = &preview
	}

	width := max(1, args.Int("composerWidth", args.Int("width", 70)))
	height := max(1, args.Int("composerHeight", 24))
	root := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Scope: "spotlight-composer",
		Box: layout.Constraints{Flex: 1}, Facts: composer.Facts(),
		Props:     values.Map{"focusTarget": id, "inlineInput": true},
		Focusable: true,
	}
	if composer.Stage() == values.StageChooseMode {
		root.Children, root.Props["focusTarget"] = projectModeStage(id, *composer, width)
		return root, nil
	}

	mode := composer.ActiveMode()
	rows := composerRowCount(mode.Fields)
	// The picker and every editor reserve the same space so switching input
	// controls leaves the slot grid anchored.
	rowGap := 0
	if height >= 29 {
		rowGap = 1
	}
	gridHeight := rows*2 + max(0, rows-1)*rowGap
	spotHeight := max(3, min(max(6, len(mode.Fields)+2), height-gridHeight-3))
	spot, focus := projectSpotlightControl(id, *composer, width, spotHeight)
	if focus != "" {
		root.Props["focusTarget"] = focus
	}
	root.Children = []ochazukeui.ViewNode{
		composerHeader(id, *composer, width, args.String("composerTitle", args.String("title", ""))),
		spot, projectFixedSlots(id, *composer, mode.Fields, width, rows, rowGap),
		{Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}},
		composerFooter(id, width, root.Facts["canSubmit"] == true),
	}
	return root, nil
}

func spotlightViewport(size values.Size, overlay bool, props values.Map) (width, height int) {
	width, height = size.Width, size.Height
	if overlay {
		args := values.Args(props)
		width = max(min(width, 24), width*min(100, args.Int("widthPct", 60))/100) - 2
		height = height*min(100, args.Int("heightPct", 100))/100 - 2
	}
	return max(1, width), max(1, height)
}

func composerText(id, value, tone string, width int) ochazukeui.ViewNode {
	node := textNode(id, ansi.Truncate(value, max(1, width), "…"), tone)
	node.Box.FixedH = 1
	return node
}

func composerAction(node ochazukeui.ViewNode, label, key, verb string, args values.Map) ochazukeui.ViewNode {
	node.Actions = []ochazukeui.ActionHint{{Label: label, Key: key, Command: verb, Args: args}}
	return node
}

func composerPill(id, label string, selected bool, width int) ochazukeui.ViewNode {
	tone := "badge.off"
	if selected {
		tone = "badge.accent"
	}
	node := composerText(id, " "+label+" ", tone, width)
	cell := badgeCell(strings.TrimSpace(node.Props["text"].(string)), tone)
	node.Props["runs"] = cell.runs
	node.Box.FixedW = min(width, cell.width)
	node.Focusable = true
	return node
}

func centeredComposerRow(id string, body ochazukeui.ViewNode, width, height int) ochazukeui.ViewNode {
	body.Box.FixedW = width
	space := ochazukeui.ViewNode{Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindHStack, Box: layout.Constraints{FixedH: height},
		Children: []ochazukeui.ViewNode{space, body, space},
	}
}

func projectModeStage(id string, c values.SpotlightComposer, width int) ([]ochazukeui.ViewNode, string) {
	var pills []ochazukeui.ViewNode
	focus := id
	for i, mode := range c.Modes() {
		picked := i == c.ModeIndex()
		pillID := fmt.Sprintf("%s/mode/%d", id, i)
		glyph := "○ "
		if picked {
			glyph, focus = "● ", pillID
		}
		label := mode.Label
		if label == "" {
			label = mode.ID
		}
		pill := composerPill(pillID, glyph+label, picked, width)
		pills = append(pills, composerAction(pill, label, "enter", "composer.chooseMode", values.Map{"index": i}))
	}
	lines, total := composerPillRows(id+"/modes", pills, width, 2, true)
	hint := "←/→ or tab · enter choose · esc close"
	hintNode := composerText(id+"/mode-hint", hint, "muted", width)
	spacer := ochazukeui.ViewNode{Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}}
	return []ochazukeui.ViewNode{
		spacer,
		centeredComposerRow(id+"/mode-pills", lines, total, len(lines.Children)),
		{Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: 1}},
		centeredComposerRow(id+"/mode-guide", hintNode, min(width, ansi.StringWidth(hint)), 1),
		spacer,
	}, focus
}

func composerHeader(id string, c values.SpotlightComposer, width int, title string) ochazukeui.ViewNode {
	mode := c.ActiveMode()
	label := mode.Label
	if label == "" {
		label = mode.ID
	}
	canSwitch := len(c.Modes()) > 1
	if canSwitch {
		label += " ▾"
	}
	pill := composerPill(id+"/mode", "● "+label, true, max(1, width/2))
	if canSwitch {
		pill = composerAction(pill, "Switch mode", "enter", "composer.switchMode", nil)
	} else {
		pill.Focusable = false
	}
	context := composerText(id+"/context", title, "muted", width-pill.Box.FixedW-2)
	return ochazukeui.ViewNode{
		ID: id + "/header", Kind: ochazukeui.KindHStack, Gap: 2,
		Box: layout.Constraints{FixedH: 1}, Children: []ochazukeui.ViewNode{pill, context},
	}
}

func projectSpotlightControl(id string, c values.SpotlightComposer, width, height int) (ochazukeui.ViewNode, string) {
	width = max(1, width*c.WidthPct()/100)
	spot := id + "/spotlight"
	field := c.ActiveField()
	label, placeholder, hint := field.DisplayName(), field.Placeholder, "esc fields"
	if c.Stage() == values.StagePickField {
		label, placeholder, hint = "Field", "Type a field name…", ""
	}
	labelNode := composerText(spot+"/label", label, "accent", width)
	if hint != "" && ansi.StringWidth(label)+ansi.StringWidth(hint)+2 <= width {
		labelNode.Props["runs"] = []ochazukeui.InlineRun{
			{Text: label, Tone: "accent"},
			{Text: strings.Repeat(" ", width-ansi.StringWidth(label)-ansi.StringWidth(hint)) + hint, Tone: "muted"},
		}
	}

	var children []ochazukeui.ViewNode
	focus := ""
	switch field.Type {
	case "enum", "bool":
		options, active := c.Options(), c.OptionIndex()
		chips := composerOptionPills(spot, c, options, active, width, false)
		rows, _ := composerPillRows(spot, chips, width, 1, false)
		children = append(children, composerChoiceViewport(spot, rows.Children, height-1, composerPillRow(rows, chips, active)))
		if active >= 0 && active < len(chips) {
			focus = chips[active].ID
		}
	default:
		editor := c.Input()
		inputHeight := 1
		if field.Type == "markdown" {
			inputHeight = min(max(3, 1+strings.Count(editor.Value(), "\n")), height-1)
		}
		input := textInputNode(spot+"/input", editor, placeholder, inputHeight, 1)
		input.Box.FixedH = inputHeight
		input.Facts["inlineInput"] = true
		children, focus = append(children, input), input.ID

		options, active := editor.Completions()
		if field.Type == "multi" {
			chips := composerOptionPills(spot, c, options, active, width, true)
			rows, _ := composerPillRows(spot, chips, width, 1, false)
			children = append(children, composerChoiceViewport(spot, rows.Children, height-2, composerPillRow(rows, chips, active)))
		} else if len(options) > 0 {
			list := composerCompletionRows(spot, c, options, active, width)
			children = append(children, composerChoiceViewport(spot, list, height-2, active))
		}
	}
	body := ochazukeui.ViewNode{Kind: ochazukeui.KindVStack, Children: append([]ochazukeui.ViewNode{labelNode}, children...)}
	return centeredComposerRow(spot, body, width, height), focus
}

func composerCompletionRows(id string, c values.SpotlightComposer, options []values.CompletionChoice, active, width int) []ochazukeui.ViewNode {
	pick := c.Stage() == values.StagePickField
	choices := make([]values.CompletionChoice, len(options))
	copy(choices, options)
	if pick {
		labelWidth := 0
		for _, choice := range choices {
			labelWidth = max(labelWidth, ansi.StringWidth(choice.Label))
		}
		labelWidth = max(1, min(labelWidth, width*3/5))
		for i, choice := range choices {
			choice.Label = ansi.Truncate(choice.Label, labelWidth, "…")
			choice.Label += strings.Repeat(" ", max(0, labelWidth-ansi.StringWidth(choice.Label)))
			choice.Detail = ansi.Truncate(choice.Detail, max(1, width-labelWidth-3), "…")
			choices[i] = choice
		}
	}
	list := completionList(id, choices, active, nil)
	for i, row := range list.Children {
		choice := options[i]
		if pick {
			list.Children[i] = composerAction(row, choice.Label, "enter", "composer.pickField", values.Map{"field": choice.Value})
		} else {
			list.Children[i] = composerAction(row, choice.Label, "enter", "composer.commitValue", values.Map{"value": choice.Value, "label": choice.Label})
		}
	}
	return list.Children
}

func composerChoiceViewport(id string, children []ochazukeui.ViewNode, height, active int) ochazukeui.ViewNode {
	height = max(1, min(height, len(children)))
	return ochazukeui.ViewNode{
		ID: id + "/choices", Kind: ochazukeui.KindScroll,
		Box: layout.Constraints{FixedH: height}, Children: children,
		Props: values.Map{"offset": max(0, active-height+1)},
	}
}

func composerOptionPills(id string, c values.SpotlightComposer, options []values.CompletionChoice, active, width int, multi bool) []ochazukeui.ViewNode {
	out := make([]ochazukeui.ViewNode, 0, len(options))
	for i, choice := range options {
		mark := "○ "
		if (!multi && i == active) || (multi && c.MultiSelected(fmt.Sprint(choice.Value))) {
			mark = "● "
		}
		pill := composerPill(fmt.Sprintf("%s/option/%d", id, i), mark+choice.Label, i == active || mark == "● ", width)
		verb, args := "composer.commitValue", values.Map{"value": choice.Value, "label": choice.Label}
		if multi {
			verb, args = "composer.toggleMulti", values.Map{"value": choice.Value}
		}
		out = append(out, composerAction(pill, choice.Label, "enter", verb, args))
	}
	return out
}

func composerPillRows(id string, pills []ochazukeui.ViewNode, width, gap int, center bool) (ochazukeui.ViewNode, int) {
	var rows []ochazukeui.ViewNode
	var row []ochazukeui.ViewNode
	used, widest := 0, 0
	flush := func() {
		if len(row) == 0 {
			return
		}
		lineID := fmt.Sprintf("%s/row/%d", id, len(rows))
		line := ochazukeui.ViewNode{ID: lineID, Kind: ochazukeui.KindHStack, Gap: gap, Children: row, Box: layout.Constraints{FixedH: 1}}
		if center {
			line = centeredComposerRow(lineID+"/center", line, used, 1)
		}
		rows = append(rows, line)
		widest = max(widest, used)
		used, row = 0, nil
	}
	for _, pill := range pills {
		if len(row) > 0 && used+gap+pill.Box.FixedW > width {
			flush()
		}
		if len(row) > 0 {
			used += gap
		}
		used += pill.Box.FixedW
		row = append(row, pill)
	}
	flush()
	return ochazukeui.ViewNode{Kind: ochazukeui.KindVStack, Children: rows}, widest
}

func composerPillRow(rows ochazukeui.ViewNode, pills []ochazukeui.ViewNode, active int) int {
	if active < 0 || active >= len(pills) {
		return 0
	}
	for i, row := range rows.Children {
		for _, pill := range row.Children {
			if pill.ID == pills[active].ID {
				return i
			}
		}
	}
	return 0
}

func composerRowCount(fields []values.ComposerField) int {
	rows := 0
	for _, field := range fields {
		rows = max(rows, field.Slot.Row+1)
	}
	return rows
}

func projectFixedSlots(id string, c values.SpotlightComposer, fields []values.ComposerField, width, rows, gap int) ochazukeui.ViewNode {
	id += "/slots"
	type positioned struct {
		field     values.ComposerField
		col, span int
	}
	byRow := make([][]positioned, rows)
	for _, field := range fields {
		slot := field.Slot
		if slot.Row >= 0 && slot.Col >= 0 && slot.Col < 3 {
			byRow[slot.Row] = append(byRow[slot.Row], positioned{field, slot.Col, min(3-slot.Col, max(1, slot.Span))})
		}
	}
	const spacing = 2
	gridWidth := max(3, width-2*spacing)
	edge := func(col int) int { return min(width, gridWidth*col/3+col*spacing) }
	grid := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Gap: gap,
		Box: layout.Constraints{FixedH: rows*2 + max(0, rows-1)*gap},
	}
	for i, cells := range byRow {
		rowID := fmt.Sprintf("%s/row/%d", id, i)
		row := ochazukeui.ViewNode{ID: rowID, Kind: ochazukeui.KindHStack, Box: layout.Constraints{FixedH: 2}}
		for col := 0; col < 3; {
			first := len(row.Children)
			span := 1
			for _, cell := range cells {
				if cell.col == col {
					span = cell.span
					slotWidth := edge(col+span) - edge(col)
					trailing := spacing
					if col+span == 3 {
						trailing = 0
					}
					row.Children = append(row.Children, composerSlot(id, c, cell.field, slotWidth, trailing))
					break
				}
			}
			if len(row.Children) == first {
				row.Children = append(row.Children, ochazukeui.ViewNode{
					Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedW: edge(col+1) - edge(col)},
				})
			}
			col += span
		}
		grid.Children = append(grid.Children, row)
	}
	return grid
}

func composerSlot(id string, c values.SpotlightComposer, field values.ComposerField, width, spacing int) ochazukeui.ViewNode {
	id += "/" + field.Name
	label, labelTone, valueTone := c.DisplayLabel(field.Name), "muted", "muted"
	if label == "" {
		label = "—"
	} else if c.IsDraft(field.Name) {
		labelTone, valueTone = "accent", "text"
	} else {
		label += " (default)"
	}
	if c.LandedField() == field.Name {
		labelTone, valueTone = "accent", "success"
	}
	label = strings.Join(strings.Fields(label), " ")
	node := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Focusable: true,
		Box:     layout.Constraints{FixedW: width, FixedH: 2},
		Padding: [4]int{0, spacing, 0, 0},
		Children: []ochazukeui.ViewNode{
			composerText(id+"/field", field.DisplayName(), labelTone, width-spacing),
			composerText(id+"/value", label, valueTone, width-spacing),
		},
	}
	return composerAction(node, "Edit "+field.DisplayName(), "enter", "composer.pickField", values.Map{"field": field.Name})
}

func composerFooter(id string, width int, canSubmit bool) ochazukeui.ViewNode {
	launch := composerPill(id+"/launch", "[ Launch (ctrl+s) ]", canSubmit, width)
	if canSubmit {
		launch = composerAction(launch, "Launch", "ctrl+s", "composer.submit", nil)
	} else {
		launch.Focusable = false
	}
	hintWidth := width - launch.Box.FixedW - 1
	keys := "ctrl+n/p choose · enter set · ctrl+s launch · esc back"
	if ansi.StringWidth(keys) > hintWidth {
		keys = "ctrl+n/p choose · enter set · esc back"
	}
	hint := composerText(id+"/keys", keys, "muted", hintWidth)
	return ochazukeui.ViewNode{
		ID: id + "/footer", Kind: ochazukeui.KindHStack, Gap: 1,
		Box: layout.Constraints{FixedH: 1}, Children: []ochazukeui.ViewNode{hint, launch},
	}
}

package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// Field widgets are ordinary view adapters that draw ONE property's value from
// (record, field). The Show presenter resolves a property's widget template
// (values.Field.WidgetTemplate) to a template record and builds its leaf
// through the registry, so a default widget, a user template and any other
// registered adapter all take the same path.
func (r *ViewRegistry) registerFieldWidgets() {
	for key, build := range map[string]func(values.ViewInput) (ochazukeui.ViewNode, error){
		"field-chips":   buildFieldOptions("field-chips"),
		"field-pills":   buildFieldOptions("field-pills"),
		"field-items":   buildFieldItems,
		"field-entries": buildFieldEntries,
	} {
		r.Register(AdapterFunc{Name: key, Fn: build})
	}
}

// fieldWidgetSpec is the decoded leaf of a widget template record.
type fieldWidgetSpec struct {
	viewKey string
	params  values.Map
}

// showWidgets carries the resolved widget templates of one Show projection.
type showWidgets struct {
	specs            map[string]fieldWidgetSpec
	build            func(string, values.ViewInput) (ochazukeui.ViewNode, error)
	rec              values.Record
	width            int
	inlineOptionsMax int
	hasInlineMax     bool
}

const (
	paramFieldWidgets       = "fieldWidgetSpecs"
	defaultInlineOptionsMax = 6
)

func intFromAny(raw any) (int, bool) {
	switch v := raw.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	}
	return 0, false
}

// resolveInlineOptionsMax reads the field-pills inline collapse threshold from
// explicit widget/view params or the ui.inlineOptionsMax setting record.
func resolveInlineOptionsMax(reader values.GraphReader, params values.Map) (int, bool) {
	for _, key := range []string{"maxInlineOptions", "inlineOptionsMax", "ui.inlineOptionsMax"} {
		if params == nil {
			break
		}
		if v, ok := intFromAny(params[key]); ok {
			return v, true
		}
	}
	if reader != nil {
		if rec, err := reader.Load(values.Ref{Kind: "setting", ID: "ui.inlineOptionsMax"}); err == nil {
			if v, ok := intFromAny(rec.Field("value").Value); ok {
				return v, true
			}
		}
	}
	return 0, false
}

func inlineOptionsMaxFor(in values.ViewInput) int {
	var rec values.Record
	if in.Record != nil {
		rec = *in.Record
	}
	if v, ok := resolveInlineOptionsMax(surfaceReaderFor(in, rec), in.Params); ok {
		return v
	}
	return defaultInlineOptionsMax
}

// resolveFieldWidgets loads the template record of every widget the
// properties name. A missing record leaves that property on its plain text.
func resolveFieldWidgets(reader values.GraphReader, properties []values.PropertyPresentation) map[string]fieldWidgetSpec {
	specs := map[string]fieldWidgetSpec{}
	if reader == nil {
		return specs
	}
	seen := map[string]bool{}
	for _, property := range properties {
		id := property.Field().WidgetTemplate()
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		var tpl struct {
			Root struct {
				Leaf any `json:"leaf"`
			} `json:"root"`
		}
		if err := definition(reader, "template", id, &tpl); err != nil {
			continue
		}
		switch leaf := tpl.Root.Leaf.(type) {
		case string:
			if leaf != "" {
				specs[id] = fieldWidgetSpec{viewKey: values.ContentKindText, params: values.Map{"text": leaf}}
			}
		case map[string]any:
			if key, _ := leaf["viewKey"].(string); key != "" {
				specs[id] = fieldWidgetSpec{viewKey: key, params: values.Map(leaf)}
			}
		}
	}
	return specs
}

// node builds the property's widget, or reports false to keep plain text.
func (w *showWidgets) node(id string, f values.Field) (ochazukeui.ViewNode, bool) {
	if w == nil || w.build == nil {
		return ochazukeui.ViewNode{}, false
	}
	spec, ok := w.specs[f.WidgetTemplate()]
	if !ok {
		return ochazukeui.ViewNode{}, false
	}
	params := values.CopyJSONMap(spec.params)
	if params == nil {
		params = values.Map{}
	}
	params["id"] = id
	params["field"] = f.Name
	params["fieldValue"] = f
	params["width"] = w.width
	if w.hasInlineMax {
		if _, explicit := params["maxInlineOptions"]; !explicit {
			params["maxInlineOptions"] = w.inlineOptionsMax
		}
	}
	rec := w.rec
	node, err := w.build(spec.viewKey, values.ViewInput{Record: &rec, Params: params})
	if err != nil {
		return ochazukeui.ViewNode{}, false
	}
	if node.Facts == nil {
		node.Facts = map[string]any{}
	}
	node.Facts["widgetTemplate"] = f.WidgetTemplate()
	return node, true
}

// widgetField resolves the property a widget draws: the presenter's own field
// value, else the named field of the input record.
func widgetField(in values.ViewInput) (values.Field, error) {
	if f, ok := in.Params["fieldValue"].(values.Field); ok {
		return f, nil
	}
	name := param(in, "field", "")
	rec, err := inputRecord(in)
	if err != nil {
		return values.Field{}, err
	}
	if name == "" {
		// A widget placed without a field draws its empty state.
		return values.Field{}, nil
	}
	return rec.Field(name), nil
}

type widgetCell struct {
	runs  []ochazukeui.InlineRun
	width int
}

func runeLen(s string) int { return len([]rune(s)) }

func clipText(s string, limit int) string {
	if limit <= 0 || runeLen(s) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return string([]rune(s)[:limit-1]) + "…"
}

func badgeCell(label, tone string) widgetCell {
	padded := " " + label + " "
	return widgetCell{runs: []ochazukeui.InlineRun{{Kind: "badge", Label: padded, Tone: tone}}, width: runeLen(padded)}
}

func textCell(text, tone string) widgetCell {
	return widgetCell{runs: []ochazukeui.InlineRun{{Text: text, Tone: tone}}, width: runeLen(text)}
}

// wrapWidgetCells flows cells into lines no wider than width. It returns the
// lines and how many cells fit inside maxRows (0 means no row limit).
func wrapWidgetCells(cells []widgetCell, width, gap, maxRows int) ([][]widgetCell, int) {
	var lines [][]widgetCell
	used, placed := 0, 0
	for _, cell := range cells {
		need := cell.width
		if len(lines) > 0 && used > 0 {
			need += gap
		}
		if len(lines) == 0 || (used > 0 && used+need > width) {
			if maxRows > 0 && len(lines) == maxRows {
				break
			}
			lines = append(lines, nil)
			used, need = 0, cell.width
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], cell)
		used += need
		placed++
	}
	return lines, placed
}

// widgetLinesNode draws wrapped cells as one text node per line.
func widgetLinesNode(id string, lines [][]widgetCell, gap int, facts map[string]any) ochazukeui.ViewNode {
	rows := make([]ochazukeui.ViewNode, 0, len(lines))
	for i, line := range lines {
		var runs []ochazukeui.InlineRun
		for j, cell := range line {
			if j > 0 && gap > 0 {
				runs = append(runs, ochazukeui.InlineRun{Text: strings.Repeat(" ", gap)})
			}
			runs = append(runs, cell.runs...)
		}
		plain, _, _ := ochazukeui.CompileInlineRuns(runs, -1)
		rows = append(rows, ochazukeui.ViewNode{
			ID: fmt.Sprintf("%s/line/%d", id, i), Kind: ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": plain, "runs": runs},
		})
	}
	if len(rows) == 1 {
		row := rows[0]
		row.ID, row.Facts = id, facts
		row.Box = layout.Constraints{FixedH: 1, Flex: 1}
		return row
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Facts: facts, Children: rows,
		Box: layout.Constraints{FixedH: max(1, len(rows)), Flex: 1},
	}
}

func widgetWidth(in values.ViewInput) int {
	width := values.Args(in.Params).Int("width", 80)
	if width <= 0 {
		width = 80
	}
	// The Show row spends 20 cells on the label and one on its gap.
	return max(16, width-24)
}

func emptyWidgetCell(args values.Args, fallback string) widgetCell {
	return textCell(args.String("emptyText", fallback), "muted")
}

// buildFieldOptions draws every option of a choice or multiselect property:
// field-chips marks each option on or off, field-pills highlights the one
// current option among its alternatives.
func buildFieldOptions(key string) func(values.ViewInput) (ochazukeui.ViewNode, error) {
	return func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		f, err := widgetField(in)
		if err != nil {
			return ochazukeui.ViewNode{}, err
		}
		args := values.Args(in.Params)
		onGlyph, offGlyph := args.String("on", "●"), args.String("off", "○")
		onTone, offTone := args.String("onTone", "badge.on"), args.String("offTone", "badge.off")
		options := f.Options()
		selected := 0
		for _, option := range options {
			if option.Selected {
				selected++
			}
		}
		inlineMax := inlineOptionsMaxFor(in)
		if key == "field-pills" && inlineMax > 0 && len(options) > inlineMax {
			selectedLabel := "(none)"
			selectedTone := offTone
			shown := 0
			for _, option := range options {
				if option.Selected {
					selectedLabel = option.Label
					if selectedLabel == "" {
						selectedLabel = option.Value
					}
					selectedTone = onTone
					if option.Tone != "" && args.Bool("optionTones", true) {
						selectedTone = option.Tone
					}
					shown = 1
					break
				}
			}
			lines := [][]widgetCell{{
				badgeCell("▾ "+selectedLabel, selectedTone),
				textCell(fmt.Sprintf("(%d)", len(options)), "muted"),
			}}
			return widgetLinesNode(nodeID(in, key), lines, 1, map[string]any{
				"widget": key, "widgetField": f.Name, "optionCount": len(options),
				"selectedCount": selected, "shownCount": shown, "dropdown": true,
			}), nil
		}
		cell := func(option values.FieldOption) widgetCell {
			glyph, tone := offGlyph, offTone
			if option.Selected {
				glyph, tone = onGlyph, onTone
				if option.Tone != "" && args.Bool("optionTones", true) {
					tone = option.Tone
				}
			}
			label := strings.TrimSpace(glyph + " " + option.Label)
			if key == "field-pills" && !option.Selected && !args.Bool("offBadge", false) {
				return textCell(" "+label+" ", "muted")
			}
			return badgeCell(label, tone)
		}
		flow := func(ordered []values.FieldOption, maxRows int) ([][]widgetCell, int) {
			cells := make([]widgetCell, len(ordered))
			for i, option := range ordered {
				cells[i] = cell(option)
			}
			return wrapWidgetCells(cells, widgetWidth(in), 1, maxRows)
		}
		maxRows := args.Int("maxRows", 3)
		var lines [][]widgetCell
		shown := 0
		if len(options) == 0 {
			lines = [][]widgetCell{{emptyWidgetCell(args, "∅ no options")}}
		} else if lines, shown = flow(options, 0); maxRows > 0 && len(lines) > maxRows {
			// Too many to draw in place: the selection leads, the rest wait in the picker.
			ordered := slices.Clone(options)
			slices.SortStableFunc(ordered, func(a, b values.FieldOption) int {
				switch {
				case a.Selected == b.Selected:
					return 0
				case a.Selected:
					return -1
				}
				return 1
			})
			lines, shown = flow(ordered, maxRows)
			lines[len(lines)-1] = append(lines[len(lines)-1], textCell(fmt.Sprintf(" … +%d more ▸", len(options)-shown), "accent"))
		}
		return widgetLinesNode(nodeID(in, key), lines, 1, map[string]any{
			"widget": key, "widgetField": f.Name, "optionCount": len(options), "selectedCount": selected, "shownCount": shown,
		}), nil
	}
}

// buildFieldItems draws a list property as one chip per item, in order.
func buildFieldItems(in values.ViewInput) (ochazukeui.ViewNode, error) {
	f, err := widgetField(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	args := values.Args(in.Params)
	entries := f.Entries()
	itemWidth := args.Int("itemWidth", 28)
	tone := args.String("tone", "badge.off")
	cells := make([]widgetCell, 0, len(entries)+1)
	for _, entry := range entries {
		text := entry.Text
		if text == "" {
			text = "—"
		}
		cells = append(cells, badgeCell(clipText(text, itemWidth), tone))
	}
	shown := len(cells)
	var lines [][]widgetCell
	if len(cells) == 0 {
		lines = [][]widgetCell{{emptyWidgetCell(args, "∅ empty list")}}
	} else {
		lines, shown = wrapWidgetCells(cells, widgetWidth(in), 1, args.Int("maxRows", 3))
	}
	lines = appendWidgetTail(lines, len(entries)-shown, strings.TrimSuffix(f.ContainerBadge(), " ▸"))
	return widgetLinesNode(nodeID(in, "field-items"), lines, 1, map[string]any{
		"widget": "field-items", "widgetField": f.Name, "itemCount": len(entries), "shownCount": shown,
	}), nil
}

// appendWidgetTail ends a container widget with what is not drawn inline and
// the drill-in affordance, so the count and the way in are always visible.
func appendWidgetTail(lines [][]widgetCell, more int, badge string) [][]widgetCell {
	tail := badge + " ▸"
	if more > 0 {
		tail = fmt.Sprintf("… +%d more  %s", more, tail)
	}
	if len(lines) == 0 {
		lines = append(lines, nil)
	}
	last := len(lines) - 1
	lines[last] = append(lines[last], textCell(" "+tail, "accent"))
	return lines
}

var hexColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

var swatchTones = map[string]bool{
	"success": true, "info": true, "warning": true, "error": true, "accent": true,
	"muted": true, "magenta": true, "focus": true,
}

// entrySwatch reports the color a value names: a hex color or a theme role.
func entrySwatch(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if hexColor.MatchString(value) || swatchTones[strings.ToLower(value)] {
		return value, true
	}
	return "", false
}

// buildFieldEntries draws an object property as an aligned key/value grid.
// A value that names a color gets a swatch; a short glyph value reads as its
// own preview. Entries past maxRows stay reachable by entering the container.
func buildFieldEntries(in values.ViewInput) (ochazukeui.ViewNode, error) {
	f, err := widgetField(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	args := values.Args(in.Params)
	entries := f.Entries()
	keyLimit, valueLimit := args.Int("keyWidth", 18), args.Int("valueWidth", 24)
	preview := args.String("preview", "auto")
	keyW, valueW := 0, 0
	for _, entry := range entries {
		keyW = max(keyW, min(keyLimit, runeLen(entry.Key)))
		valueW = max(valueW, min(valueLimit, runeLen(entry.Text)))
	}
	swatches := 0
	cells := make([]widgetCell, 0, len(entries))
	for _, entry := range entries {
		key := clipText(entry.Key, keyLimit)
		value := clipText(entry.Text, valueLimit)
		if value == "" {
			value = "—"
		}
		runs := []ochazukeui.InlineRun{{Text: key + strings.Repeat(" ", keyW-runeLen(key)+1), Tone: "muted"}}
		width := keyW + 1 + valueW
		valueTone := "text"
		if entry.Kind != "" {
			valueTone = "accent"
		}
		if color, ok := entrySwatch(entry.Text); ok && preview != "none" {
			runs = append(runs, ochazukeui.InlineRun{Text: "  ", Bg: color}, ochazukeui.InlineRun{Text: " "})
			width += 3
			swatches++
		}
		runs = append(runs, ochazukeui.InlineRun{Text: value + strings.Repeat(" ", max(0, valueW-runeLen(value))), Tone: valueTone})
		cells = append(cells, widgetCell{runs: runs, width: width})
	}
	shown := len(cells)
	var lines [][]widgetCell
	gap := max(1, args.Int("gap", 3))
	if len(cells) == 0 {
		lines = [][]widgetCell{{emptyWidgetCell(args, "∅ empty object")}}
	} else {
		width := widgetWidth(in)
		if columns := args.Int("columns", 0); columns > 0 && len(cells) > 0 {
			width = min(width, columns*cells[0].width+(columns-1)*gap)
		}
		lines, shown = wrapWidgetCells(cells, width, gap, args.Int("maxRows", 8))
	}
	if len(cells) > 0 {
		lines = append(lines, nil)
	}
	lines = appendWidgetTail(lines, len(entries)-shown, strings.TrimSuffix(f.ContainerBadge(), " ▸"))
	return widgetLinesNode(nodeID(in, "field-entries"), lines, gap, map[string]any{
		"widget": "field-entries", "widgetField": f.Name, "entryCount": len(entries), "shownCount": shown, "swatchCount": swatches,
	}), nil
}

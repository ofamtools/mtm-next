package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// buildShow uses one property presenter; layouts only change geometry.
func buildShow(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	geometry := param(in, "layout", values.NormalizeShowStyle(param(in, "style", "")))
	properties, _ := in.Params["properties"].([]values.PropertyPresentation)
	// Adapters can also draw a caller-provided immutable record without I/O.
	if properties == nil {
		properties = rec.WithReader(nil).PresentProperties()
	}
	id := nodeID(in, "show")
	args := values.Args(in.Params)
	active := min(max(0, args.Int("active", 0)), len(properties)-1)
	focused := args.Bool("focused", true)
	fields := make([]showProperty, 0, len(properties))
	for i, property := range properties {
		fields = append(fields, presentShowProperty(id, property, i == active, focused))
	}
	root := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Ref: coreRef(rec.Ref()), Title: rec.HumanTitle(),
		Traits: []string{"scroll"}, Facts: recordFacts(rec, values.Map{"layout": geometry}),
		Props: map[string]any{"fieldNames": fieldNames(rec.DetailFields())},
	}
	if active >= 0 {
		root.Props["focusTarget"] = fields[active].id
	}
	trail := cleanTrail(args.Strings("trail"))
	panelTitle := strings.TrimSpace(param(in, "title", ""))
	if showTrailHeading(trail, panelTitle, rec.HumanTitle()) {
		root.Children = append(root.Children, textNode(id+"/trail", strings.Join(trail, " › "), "accent"))
	}
	width := args.Int("width", 0)
	switch geometry {
	case "dossier":
		opts := showDossierOpts{
			width:              showWidth(width),
			showRelationsGraph: args.Bool("showRelationsGraph", true),
			relationGraph:      resolveShowRelationGraph(rec, in.Params),
		}
		root.Children = append(root.Children, dossierProperties(id, rec, fields, opts)...)
	case "grid":
		root.Children = append(root.Children, gridProperties(id, fields, showWidth(width))...)
	case "strip":
		table := stripProperties(id+"/ribbon", fields, active, showWidth(width))
		root.Children = append(root.Children, table)
		if table.Focusable {
			root.Props["focusTarget"] = table.ID
		}
		for _, field := range fields {
			if field.field.IsProse() && !field.unset {
				panel := field.prose(false)
				panel.ID += "/expanded"
				root.Children = append(root.Children, panel)
			}
		}
	case "details":
		root.Children = append(root.Children, detailsProperties(id, fields, width)...)
	default:
		return ochazukeui.ViewNode{}, fmt.Errorf("ui: unknown show layout %q", geometry)
	}
	return root, nil
}

func showWidth(width int) int {
	if width <= 0 {
		return 80
	}
	return width
}

func detailsProperties(id string, properties []showProperty, width int) []ochazukeui.ViewNode {
	var chips, populated, unset []ochazukeui.ViewNode
	stacked := width > 0 && width < 40
	labelWidth := 24
	if width >= 40 {
		labelWidth = min(max(width/3, 14), 24)
	}
	section := ""
	for _, property := range properties {
		if property.field.IsToggle() {
			chips = append(chips, property.chip(showWidth(width), false))
			continue
		}
		node := property.detail(stacked, labelWidth)
		if property.unset {
			unset = append(unset, node)
			continue
		}
		if property.field.Section() != section {
			section = property.field.Section()
			heading := textNode(id+"/section/"+section, section, "accent")
			heading.Box = layout.Constraints{FixedH: 1}
			populated = append(populated, heading)
		}
		populated = append(populated, node)
	}
	out := append(wrappedShowChips(id+"/chips", chips, showWidth(width)), populated...)
	if len(unset) > 0 {
		heading := textNode(id+"/section/Unset fields", "Unset fields", "muted")
		heading.Box = layout.Constraints{FixedH: 1}
		out = append(append(out, heading), unset...)
	}
	return out
}

func cleanTrail(trail []string) []string {
	out := make([]string, 0, len(trail))
	for _, crumb := range trail {
		crumb = strings.TrimSpace(crumb)
		if crumb == "" {
			continue
		}
		if len(out) > 0 && out[len(out)-1] == crumb {
			continue
		}
		out = append(out, crumb)
	}
	return out
}

func showTrailHeading(trail []string, panelTitle, recordTitle string) bool {
	if len(trail) == 0 {
		return false
	}
	if len(trail) > 1 {
		return true
	}
	if panelTitle != "" {
		return !strings.EqualFold(trail[0], panelTitle)
	}
	return !strings.EqualFold(trail[0], strings.TrimSpace(recordTitle))
}

type showProperty struct {
	field             values.Field
	id, label, text   string
	tone, value       string
	selected, focused bool
	unset, dropdown   bool
	facts             map[string]any
}

func presentShowProperty(id string, p values.PropertyPresentation, selected, focused bool) showProperty {
	f := p.Field()
	unset := f.IsUnset()
	dropdown := f.HasDropdown() && !f.IsToggle() && !unset
	facts := map[string]any{
		"field": f.Name, "fieldKind": string(f.Kind), "toggle": f.IsToggle(),
		"active": p.Active(), "section": f.Section(), "selected": selected,
		"dropdown": dropdown,
	}
	text, tone := formatShowValue(f, p.Text()), p.Tone()
	switch {
	case f.IsToggle():
		text = humanizeChipText(f, p.Text())
	case unset:
		text, tone = "—", "muted"
		facts["unset"] = true
	case !p.Target().IsZero():
		text = "↗ " + text
		facts["ref"] = p.Target().String()
		if tone == "" {
			tone = "accent"
		}
	case dropdown:
		if tone == "" {
			tone = f.ChoiceTone()
		}
		if tone == "" {
			tone = "info"
		}
	}
	return showProperty{
		field: f, id: id + "/" + f.Name, label: f.DisplayLabel(), text: text, tone: tone,
		value: p.Text(), facts: facts, unset: unset, dropdown: dropdown, selected: selected, focused: focused,
	}
}

func (p showProperty) badgeValueText() string {
	if p.dropdown {
		return p.text + " ▾"
	}
	return p.text
}

func (p showProperty) cursor() (glyph, tone string) {
	if p.selected {
		if p.focused {
			return "▸ ", "focus"
		}
		return "› ", "accent"
	}
	return "", ""
}

func (p showProperty) node(kind string) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{ID: p.id, Kind: kind, Focusable: true, Facts: p.facts}
}

func (p showProperty) detail(stacked bool, labelWidth int) ochazukeui.ViewNode {
	id, label, text, valueTone := p.id, p.label, p.text, p.tone
	n := p.node(ochazukeui.KindHStack)
	n.Gap = 1
	gutterGlyph, gutterTone := p.cursor()
	if gutterGlyph == "" {
		gutterGlyph = "  "
	}
	labelTone := "muted"
	if p.selected && p.focused {
		labelTone = "focus"
	}
	gutter := textNode(id+"/gutter", gutterGlyph, gutterTone)
	gutter.Box = layout.Constraints{FixedW: 2}
	labelText := textNode(id+"/label/text", label, labelTone)
	labelText.Box = layout.Constraints{Flex: 1}
	name := ochazukeui.ViewNode{
		ID:       id + "/label",
		Kind:     ochazukeui.KindHStack,
		Box:      layout.Constraints{FixedW: labelWidth},
		Props:    map[string]any{"text": label},
		Children: []ochazukeui.ViewNode{gutter, labelText},
	}
	value := textNode(id+"/value", text, valueTone)
	value.Box = layout.Constraints{Flex: 1}
	if stacked {
		n.Kind = ochazukeui.KindVStack
		n.Gap = 0
		name.Box = layout.Constraints{}
		indent := textNode(id+"/value/indent", "  ", "")
		indent.Box = layout.Constraints{FixedW: 2}
		valueText := textNode(id+"/value/text", text, valueTone)
		valueText.Box = layout.Constraints{Flex: 1}
		valueProps := map[string]any{"text": text}
		if runs := stackedValueRuns(text, valueTone); len(runs) > 0 {
			valueProps["runs"] = runs
		}
		value = ochazukeui.ViewNode{
			ID:       id + "/value",
			Kind:     ochazukeui.KindHStack,
			Props:    valueProps,
			Children: []ochazukeui.ViewNode{indent, valueText},
		}
	}
	n.Children = []ochazukeui.ViewNode{name, value}
	return n
}

func stackedValueRuns(text, tone string) []ochazukeui.InlineRun {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	runs := make([]ochazukeui.InlineRun, 0, len(lines)*3)
	for i, line := range lines {
		if i > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: "\n"})
		}
		runs = append(runs, ochazukeui.InlineRun{Text: "  "}, ochazukeui.InlineRun{Text: line, Tone: tone})
	}
	return runs
}

func formatShowValue(f values.Field, text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if f.Name == "size" && isUnsignedDigits(trimmed) {
		if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return formatByteSize(n)
		}
	}
	if strings.Contains(trimmed, "T") {
		if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
			return parsed.Format("2006-01-02 15:04")
		}
	}
	return text
}

func isUnsignedDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func formatByteSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	val := float64(bytes) / unit
	idx := 0
	for val >= unit && idx < len(units)-1 {
		val /= unit
		idx++
	}
	return fmt.Sprintf("%.1f %s", val, units[idx])
}

func humanizeChipText(f values.Field, text string) string {
	for _, prefix := range []string{"○ ", "● "} {
		if rest, ok := strings.CutPrefix(text, prefix); ok {
			if choiceLabel := selectedChoiceLabel(f); choiceLabel != "" {
				return prefix + values.HumanizeLabel(rest) + ": " + values.HumanizeLabel(choiceLabel)
			}
			if !strings.ContainsAny(rest, " \t") {
				return prefix + values.HumanizeLabel(rest)
			}
		}
	}
	return text
}

func selectedChoiceLabel(f values.Field) string {
	if len(f.Choices) != 2 {
		return ""
	}
	raw := ""
	if f.Value != nil {
		raw = fmt.Sprint(f.Value)
	}
	for _, c := range f.Choices {
		if c.Value == raw {
			if strings.TrimSpace(c.Label) != "" {
				return c.Label
			}
			return c.Value
		}
	}
	return ""
}

func humanizeLabel(raw string) string {
	return values.HumanizeLabel(raw)
}

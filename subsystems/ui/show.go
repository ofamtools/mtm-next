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
	geometry := param(in, "layout", "details")
	if geometry != "details" && geometry != "classic" && geometry != "ledger" && geometry != "stacked" {
		return ochazukeui.ViewNode{}, fmt.Errorf("ui: unknown show layout %q", geometry)
	}
	id := nodeID(in, "show")
	properties, _ := in.Params["properties"].([]values.PropertyPresentation)
	// Adapters can also draw a caller-provided immutable record without I/O.
	if properties == nil {
		properties = rec.WithReader(nil).PresentProperties()
	}
	active := values.Args(in.Params).Int("active", 0)
	fields := rec.DetailFields()
	root := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindScroll, Ref: coreRef(rec.Ref()), Title: rec.HumanTitle(), Traits: []string{"scroll"}, Facts: recordFacts(rec, values.Map{"layout": geometry}), Props: map[string]any{"fieldNames": fieldNames(fields)}}
	trail := cleanTrail(values.Args(in.Params).Strings("trail"))
	panelTitle := strings.TrimSpace(param(in, "title", ""))
	if showTrailHeading(trail, panelTitle, rec.HumanTitle()) {
		root.Children = append(root.Children, textNode(id+"/trail", strings.Join(trail, " › "), "accent"))
	}
	chips := ochazukeui.ViewNode{ID: id + "/chips", Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}}
	var populated []ochazukeui.ViewNode
	var unset []ochazukeui.ViewNode
	var chipRows []ochazukeui.ViewNode
	knownWidth := values.Args(in.Params).Int("width", 0)
	width := knownWidth
	if width <= 0 {
		width = 80
	}
	stacked := geometry == "stacked" || (knownWidth > 0 && knownWidth < 40)
	labelWidth := 24
	if knownWidth >= 40 {
		labelWidth = min(max(knownWidth/3, 14), 24)
	}
	focused := values.Args(in.Params).Bool("focused", true)
	used := 0
	section := ""
	for i, property := range properties {
		f := property.Field()
		pid := id + "/" + f.Name
		isUnset := isUnsetProperty(property)
		node := propertyNode(pid, property, geometry, stacked, labelWidth, isUnset, i == active, focused)
		node.Facts["selected"] = i == active
		if i == active {
			root.Props["focusTarget"] = pid
		}
		if f.IsToggle() {
			if used > 0 && used+node.Box.FixedW+1 > width {
				chipRows = append(chipRows, chips)
				chips.Children = nil
				chips.ID = fmt.Sprintf("%s/chips/%d", id, len(chipRows))
				used = 0
			}
			chips.Children = append(chips.Children, node)
			used += node.Box.FixedW + 1
			continue
		}
		if isUnset {
			unset = append(unset, node)
			continue
		}
		if geometry == "details" && f.Section() != section {
			section = f.Section()
			heading := textNode(id+"/section/"+section, section, "accent")
			heading.Box = layout.Constraints{FixedH: 1}
			populated = append(populated, heading)
		}
		populated = append(populated, node)
	}
	if len(chips.Children) > 0 {
		chipRows = append(chipRows, chips)
	}
	root.Children = append(root.Children, chipRows...)
	root.Children = append(root.Children, populated...)
	if len(unset) > 0 {
		if geometry == "details" {
			heading := textNode(id+"/section/Unset fields", "Unset fields", "muted")
			heading.Box = layout.Constraints{FixedH: 1}
			root.Children = append(root.Children, heading)
		}
		root.Children = append(root.Children, unset...)
	}
	return root, nil
}

func isUnsetProperty(p values.PropertyPresentation) bool {
	if p.Field().IsToggle() || !p.Target().IsZero() {
		return false
	}
	text := strings.TrimSpace(p.Text())
	return text == "" || text == "—"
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

func propertyNode(id string, p values.PropertyPresentation, geometry string, stacked bool, labelWidth int, unset, selected, focused bool) ochazukeui.ViewNode {
	f := p.Field()
	facts := map[string]any{"field": f.Name, "fieldKind": string(f.Kind), "toggle": f.IsToggle(), "active": p.Active(), "section": f.Section()}
	if unset {
		facts["unset"] = true
	}
	if f.IsToggle() {
		chipText := humanizeChipText(f, p.Text())
		n := textNode(id, " "+chipText+" ", p.Tone())
		n.Focusable = true
		n.Facts = facts
		w := len([]rune(chipText)) + 2
		if selected {
			glyph := "▸ "
			if !focused {
				glyph = "› "
			}
			n.Props["runs"] = []ochazukeui.InlineRun{{Text: " " + glyph}, {Text: chipText + " "}}
			w += 2
		}
		n.Box = layout.Constraints{FixedH: 1, FixedW: w}
		return n
	}
	text := formatShowValue(f, p.Text())
	valueTone := p.Tone()
	if unset {
		text = "—"
		valueTone = "muted"
	}
	if !p.Target().IsZero() {
		text = "↗ " + text
		facts["ref"] = p.Target().String()
	}
	label := humanizeLabel(fieldLabel(f))
	if geometry == "ledger" {
		label += " · " + string(f.Kind)
	}
	n := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindHStack, Focusable: true, Facts: facts, Gap: 1}
	gutterGlyph, gutterTone, labelTone := "  ", "", "muted"
	switch {
	case selected && focused:
		gutterGlyph, gutterTone, labelTone = "▸ ", "focus", "focus"
	case selected:
		gutterGlyph, gutterTone, labelTone = "› ", "accent", "muted"
	}
	gutter := textNode(id+"/gutter", gutterGlyph, gutterTone)
	gutter.Box = layout.Constraints{FixedW: 2}
	labelText := textNode(id+"/label/text", label, labelTone)
	labelText.Box = layout.Constraints{Flex: 1}
	name := ochazukeui.ViewNode{
		ID:       id + "/label",
		Kind:     ochazukeui.KindHStack,
		Gap:      0,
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
			Gap:      0,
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
				return prefix + humanizeLabel(rest) + ": " + humanizeLabel(choiceLabel)
			}
			if !strings.ContainsAny(rest, " \t") {
				return prefix + humanizeLabel(rest)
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

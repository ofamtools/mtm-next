package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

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
	used, width := 0, values.Args(in.Params).Int("width", 80)
	section := ""
	for i, property := range properties {
		f := property.Field()
		pid := id + "/" + f.Name
		isUnset := isUnsetProperty(property)
		node := propertyNode(pid, property, geometry, isUnset)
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

func propertyNode(id string, p values.PropertyPresentation, geometry string, unset bool) ochazukeui.ViewNode {
	f := p.Field()
	facts := map[string]any{"field": f.Name, "fieldKind": string(f.Kind), "toggle": f.IsToggle(), "active": p.Active(), "section": f.Section()}
	if unset {
		facts["unset"] = true
	}
	if f.IsToggle() {
		chipText := humanizeChipText(p.Text())
		n := textNode(id, " "+chipText+" ", p.Tone())
		n.Focusable = true
		n.Facts = facts
		n.Box = layout.Constraints{FixedH: 1, FixedW: len([]rune(chipText)) + 2}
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
	name := textNode(id+"/label", label, "muted")
	name.Box = layout.Constraints{FixedW: 20}
	value := textNode(id+"/value", text, valueTone)
	value.Box = layout.Constraints{Flex: 1}
	if geometry == "stacked" {
		n.Kind = ochazukeui.KindVStack
		name.Box = layout.Constraints{FixedH: 1}
		value.Box = layout.Constraints{}
	}
	n.Children = []ochazukeui.ViewNode{name, value}
	return n
}

func formatShowValue(f values.Field, text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "T") {
		if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
			return parsed.Format("2006-01-02 15:04")
		}
	}
	return text
}

var labelAcronyms = map[string]string{
	"id":  "ID",
	"url": "URL",
	"uri": "URI",
	"pr":  "PR",
	"pid": "PID",
	"cwd": "CWD",
	"api": "API",
	"cli": "CLI",
}

func humanizeChipText(text string) string {
	for _, prefix := range []string{"○ ", "● "} {
		if rest, ok := strings.CutPrefix(text, prefix); ok && !strings.ContainsAny(rest, " \t") {
			return prefix + humanizeLabel(rest)
		}
	}
	return text
}

func humanizeLabel(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t") {
		return trimmed
	}
	runes := []rune(trimmed)
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		if r == '_' || r == '-' || r == '.' {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	if len(words) == 0 {
		return trimmed
	}
	for i, word := range words {
		lower := strings.ToLower(word)
		if acronym, ok := labelAcronyms[lower]; ok {
			words[i] = acronym
			continue
		}
		if i == 0 {
			wr := []rune(lower)
			wr[0] = unicode.ToUpper(wr[0])
			words[i] = string(wr)
		} else {
			words[i] = lower
		}
	}
	return strings.Join(words, " ")
}

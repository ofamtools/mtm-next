package ui

import (
	"fmt"
	"strings"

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
	trail := values.Args(in.Params).Strings("trail")
	if len(trail) > 0 {
		root.Children = append(root.Children, textNode(id+"/trail", strings.Join(trail, " › "), "accent"))
	}
	chips := ochazukeui.ViewNode{ID: id + "/chips", Kind: ochazukeui.KindHStack, Gap: 1, Box: layout.Constraints{FixedH: 1}}
	var body []ochazukeui.ViewNode
	var chipRows []ochazukeui.ViewNode
	used, width := 0, values.Args(in.Params).Int("width", 80)
	section := ""
	for i, property := range properties {
		f := property.Field()
		pid := id + "/" + f.Name
		node := propertyNode(pid, property, geometry)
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
		if geometry == "details" && f.Section() != section {
			section = f.Section()
			heading := textNode(id+"/section/"+section, section, "accent")
			heading.Box = layout.Constraints{FixedH: 1}
			body = append(body, heading)
		}
		body = append(body, node)
	}
	if len(chips.Children) > 0 {
		chipRows = append(chipRows, chips)
	}
	root.Children = append(root.Children, chipRows...)
	root.Children = append(root.Children, body...)
	return root, nil
}

func propertyNode(id string, p values.PropertyPresentation, geometry string) ochazukeui.ViewNode {
	f := p.Field()
	facts := map[string]any{"field": f.Name, "fieldKind": string(f.Kind), "toggle": f.IsToggle(), "active": p.Active(), "section": f.Section()}
	if f.IsToggle() {
		n := textNode(id, " "+p.Text()+" ", p.Tone())
		n.Focusable = true
		n.Facts = facts
		n.Box = layout.Constraints{FixedH: 1, FixedW: len([]rune(p.Text())) + 2}
		return n
	}
	text := p.Text()
	if text == "" {
		text = "—"
	}
	if !p.Target().IsZero() {
		text = "↗ " + text
		facts["ref"] = p.Target().String()
	}
	label := fieldLabel(f)
	if geometry == "ledger" {
		label += " · " + string(f.Kind)
	}
	n := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindHStack, Focusable: true, Facts: facts, Gap: 1, Box: layout.Constraints{FixedH: 1}}
	name := textNode(id+"/label", label, "muted")
	name.Box = layout.Constraints{FixedW: 20}
	value := textNode(id+"/value", text, p.Tone())
	value.Box = layout.Constraints{Flex: 1}
	if geometry == "stacked" {
		n.Kind = ochazukeui.KindVStack
		n.Box.FixedH = 2
		name.Box = layout.Constraints{FixedH: 1}
		value.Box = layout.Constraints{FixedH: 1}
	}
	n.Children = []ochazukeui.ViewNode{name, value}
	return n
}

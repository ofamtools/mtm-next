package ui

import (
	"fmt"
	"strings"
	"unicode"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func prepareShow(in values.ViewInput, mounted *values.Region, prep *viewPreparation) {
	region := mounted
	if region == nil && prep != nil && prep.region.InContainer() {
		if root, ok := prep.region.Selected(); ok && in.Record != nil && in.Record.Ref() == root.Ref() {
			region = &prep.region
		}
	}
	if region != nil && region.InContainer() {
		if activeRec, ok := region.ActiveDetailRecord(); ok {
			in.Params["containerRecord"] = activeRec
			in.Params["inContainer"] = true
			in.Params["containerKind"] = region.ContainerKind()
			in.Params["containerDepth"] = region.ContainerDepth()
			in.Params["containerTrail"] = region.ContainerTrail()
		}
	}
	prepareAttachmentCount(in, prep)
	if in.Params["properties"] != nil {
		return
	}
	if nested, ok := in.Params["containerRecord"].(values.Record); ok {
		in.Params["properties"] = nested.PresentProperties()
		return
	}
	if rec, err := inputRecord(in); err == nil {
		in.Params["properties"] = prepareValue(prep, in, "properties", rec.Ref(), rec, rec.PresentProperties)
	}
}

// showWidgetsFor resolves the widget templates of this projection's
// properties. show.fieldWidgets=false keeps every value as plain text.
func (r *ViewRegistry) showWidgetsFor(in values.ViewInput, rec values.Record, properties []values.PropertyPresentation, width int) *showWidgets {
	if !values.Args(in.Params).Bool("fieldWidgets", true) {
		return nil
	}
	specs, ok := in.Params[paramFieldWidgets].(map[string]fieldWidgetSpec)
	if !ok {
		specs = resolveFieldWidgets(surfaceReaderFor(in, rec), properties)
	}
	if len(specs) == 0 {
		return nil
	}
	return &showWidgets{specs: specs, build: r.Build, rec: rec, width: width}
}

// buildShow uses one property presenter; layouts only change geometry.
func (r *ViewRegistry) buildShow(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	if nested, ok := in.Params["containerRecord"].(values.Record); ok {
		rec = nested
	}
	args := values.Args(in.Params)
	display := timestampDisplayFromParams(in.Params)
	renderMarkdown := args.Bool("renderMarkdown", true)
	geometry := param(in, "layout", "dossier")
	switch geometry {
	case "dossier", "details", "classic", "ledger", "stacked":
	default:
		return ochazukeui.ViewNode{}, fmt.Errorf("ui: unknown show layout %q", geometry)
	}
	id := nodeID(in, "show")
	properties, _ := in.Params["properties"].([]values.PropertyPresentation)
	// Adapters can also draw a caller-provided immutable record without I/O.
	if properties == nil {
		properties = rec.WithReader(nil).PresentProperties()
	}
	active := args.Int("active", 0)
	width := args.Int("width", 80)
	if width <= 0 {
		width = 80
	}
	widgets := r.showWidgetsFor(in, rec, properties, width)
	inContainer := args.Bool("inContainer", false)
	containerKind := args.String("containerKind", "")
	containerDepth := args.Int("containerDepth", 0)
	focusedIsContainer := false
	if active >= 0 && active < len(properties) {
		focusedIsContainer = properties[active].Field().IsContainer()
	}
	fields := rec.DetailFields()
	root := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindScroll, Ref: coreRef(rec.Ref()),
		Title: rec.HumanTitle(), Traits: []string{"scroll"},
		Facts: recordFacts(rec, values.Map{
			"layout":         geometry,
			"isContainer":    focusedIsContainer,
			"inContainer":    inContainer,
			"containerKind":  containerKind,
			"containerDepth": containerDepth,
		}),
		Props: map[string]any{"fieldNames": fieldNames(fields)},
	}
	trail := args.Strings("trail")
	if containerTrail := args.Strings("containerTrail"); inContainer && len(containerTrail) > 0 {
		trail = containerTrail
	}
	if len(trail) > 0 {
		trailNode := textNode(id+"/trail", strings.Join(trail, " › "), "accent")
		if inContainer {
			trailNode.Facts = map[string]any{
				"breadcrumb":     true,
				"inContainer":    true,
				"containerKind":  containerKind,
				"containerDepth": containerDepth,
			}
		}
		root.Children = append(root.Children, trailNode)
	}
	attachments := attachmentCountLabel(args.Int(paramAttachments, 0))
	if attachments != "" && geometry != "dossier" && !inContainer {
		root.Children = append(root.Children, showSectionHeading(id+"/attachments", attachments))
	}
	var inlineInput *values.TextInput
	if in.Input != nil && in.Input.InlinePlacement() == "replace" {
		inlineInput = in.Input
	}
	if active >= 0 && active < len(properties) {
		target := id + "/" + properties[active].Field().Name
		if inlineInput != nil && !properties[active].Field().IsToggle() {
			target += "/input"
			root.Facts["inlineInput"] = true
			root.Facts["mode"] = inlineInput.Mode()
		}
		root.Props["focusTarget"] = target
	}
	if geometry == "dossier" {
		root.Children = append(root.Children, buildDossierShow(id, rec, attachments, properties, active, width, inlineInput, display, renderMarkdown, widgets)...)
		if inContainer && len(properties) == 0 {
			root.Children = append(root.Children, emptyContainerNode(id, containerKind))
		}
		return withShowPropertyOrder(root), nil
	}
	var toggleItems []alignedToggleItem
	var body []ochazukeui.ViewNode
	section := ""
	for i, property := range properties {
		f := property.Field()
		pid := id + "/" + f.Name
		if f.IsToggle() {
			toggleItems = append(toggleItems, alignedToggleItem{id: pid, prop: property, selected: i == active})
			continue
		}
		var fieldInput *values.TextInput
		if i == active {
			fieldInput = inlineInput
		}
		node := propertyNode(pid, property, geometry, fieldInput, display, renderMarkdown, widgets)
		node.Facts["selected"] = i == active
		if geometry == "details" && f.Section() != section {
			section = f.Section()
			heading := textNode(id+"/section/"+section, section, "accent")
			heading.Box = layout.Constraints{FixedH: 1}
			body = append(body, heading)
		}
		body = append(body, node)
	}
	root.Children = append(root.Children, buildAlignedToggleGrid(id+"/chips", toggleItems, width)...)
	root.Children = append(root.Children, body...)
	if inContainer && len(properties) == 0 {
		root.Children = append(root.Children, emptyContainerNode(id, containerKind))
	}
	return withShowPropertyOrder(root), nil
}

func withShowPropertyOrder(root ochazukeui.ViewNode) ochazukeui.ViewNode {
	var names []string
	var appendProperties func(ochazukeui.ViewNode)
	appendProperties = func(node ochazukeui.ViewNode) {
		if name, ok := node.Facts["field"].(string); ok {
			names = append(names, name)
			return
		}
		for _, child := range node.Children {
			appendProperties(child)
		}
	}
	appendProperties(root)
	root.Props["propertyOrder"] = names
	return root
}

func emptyContainerNode(id, kind string) ochazukeui.ViewNode {
	label := "Empty container"
	switch kind {
	case "list":
		label = "Empty list"
	case "object":
		label = "Empty object"
	}
	n := textNode(id+"/empty", label, "muted")
	n.Box = layout.Constraints{FixedH: 1}
	n.Facts = map[string]any{"empty": true, "containerKind": kind}
	return n
}

type alignedToggleItem struct {
	id       string
	prop     values.PropertyPresentation
	selected bool
}

func formatAlignedToggleLabel(p values.PropertyPresentation) string {
	f := p.Field()
	raw := strings.TrimSpace(p.Text())
	raw = strings.TrimLeft(raw, "●○★☆⚐⚑✓✕ ")
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == f.Name {
		raw = cardFieldLabel(f)
	} else if isIdentifierText(raw) {
		raw = humanizeIdentifier(raw)
	}
	glyph := "○"
	if p.Active() {
		glyph = "●"
	}
	return glyph + " " + raw
}

func isIdentifierText(s string) bool {
	if strings.ContainsRune(s, ' ') {
		return false
	}
	hasSepOrCase := false
	for i, r := range s {
		if r == '_' || r == '-' {
			hasSepOrCase = true
		}
		if i > 0 && unicode.IsUpper(r) {
			hasSepOrCase = true
		}
	}
	return hasSepOrCase
}

func humanizeIdentifier(raw string) string {
	var b strings.Builder
	runes := []rune(raw)
	for i, r := range runes {
		switch {
		case r == '_' || r == '-':
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
		case i == 0 || runes[i-1] == '_' || runes[i-1] == '-':
			b.WriteRune(unicode.ToUpper(r))
		case unicode.IsUpper(r) && unicode.IsLower(runes[i-1]):
			b.WriteByte(' ')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// buildAlignedToggleGrid arranges boolean/two-state toggle badges into a crisp
// fixed-column grid where every cell shares one uniform width so rows align
// vertically across every Show geometry.
func buildAlignedToggleGrid(baseID string, items []alignedToggleItem, width int) []ochazukeui.ViewNode {
	if len(items) == 0 {
		return nil
	}
	labels := make([]string, len(items))
	cellW := 14
	for i, item := range items {
		labels[i] = formatAlignedToggleLabel(item.prop)
		if w := len([]rune(labels[i])) + 2; w > cellW {
			cellW = w
		}
	}
	availW := width
	if availW > 4 {
		availW -= 2
	}
	if availW > 0 && cellW > availW {
		cellW = max(8, availW)
	}
	cols := 1
	if availW > 0 {
		cols = max(1, (availW+1)/(cellW+1))
	}
	if cols > len(items) {
		cols = len(items)
	}

	var rows []ochazukeui.ViewNode
	for start := 0; start < len(items); start += cols {
		end := min(start+cols, len(items))
		rowID := baseID
		if len(rows) > 0 {
			rowID = fmt.Sprintf("%s/%d", baseID, len(rows))
		}
		row := ochazukeui.ViewNode{
			ID:   rowID,
			Kind: ochazukeui.KindHStack,
			Gap:  1,
			Box:  layout.Constraints{FixedH: 1},
		}
		for i := start; i < end; i++ {
			item := items[i]
			f := item.prop.Field()
			label := labels[i]
			pad := max(0, cellW-len([]rune(label))-2)
			padded := " " + label + strings.Repeat(" ", pad) + " "
			tone := "badge.off"
			if item.prop.Active() {
				tone = "badge.on"
			}
			if item.prop.Field().IsStatus() {
				tone = item.prop.Tone()
			}
			facts := map[string]any{
				"field":         f.Name,
				"fieldKind":     string(f.Kind),
				"toggle":        true,
				"active":        item.prop.Active(),
				"section":       f.Section(),
				"selected":      item.selected,
				"isContainer":   false,
				"containerKind": "",
				"cellWidth":     cellW,
				"gridCols":      cols,
			}
			n := ochazukeui.ViewNode{
				ID:        item.id,
				Kind:      ochazukeui.KindText,
				Tone:      tone,
				Focusable: true,
				Facts:     facts,
				Box:       layout.Constraints{FixedH: 1, FixedW: cellW},
				Props: map[string]any{
					"text": padded,
					"runs": []ochazukeui.InlineRun{{Kind: "badge", Label: padded, Tone: tone}},
				},
			}
			row.Children = append(row.Children, n)
		}
		rows = append(rows, row)
	}
	return rows
}

func propertyNode(id string, p values.PropertyPresentation, geometry string, inlineInput *values.TextInput, display timestampDisplay, renderMarkdown bool, widgets *showWidgets) ochazukeui.ViewNode {
	f := p.Field()
	isContainer := f.IsContainer()
	containerKind := f.ContainerKind()
	facts := map[string]any{
		"field":         f.Name,
		"fieldKind":     string(f.Kind),
		"toggle":        f.IsToggle(),
		"active":        p.Active(),
		"section":       f.Section(),
		"isContainer":   isContainer,
		"containerKind": containerKind,
	}
	if isContainer {
		facts["containerCount"] = f.ContainerCount()
	}
	if f.IsToggle() {
		label := formatAlignedToggleLabel(p)
		tone := "badge.off"
		if p.Active() {
			tone = "badge.on"
		}
		padded := " " + label + " "
		if f.IsStatus() {
			tone = p.Tone()
		}
		n := textNode(id, padded, tone)
		n.Focusable = true
		n.Facts = facts
		n.Box = layout.Constraints{FixedH: 1, FixedW: len([]rune(padded))}
		return n
	}
	label := fieldLabel(f)
	if geometry == "ledger" {
		label += " · " + string(f.Kind)
	}
	n := ochazukeui.ViewNode{ID: id, Kind: ochazukeui.KindHStack, Focusable: true, Facts: facts, Gap: 1, Box: layout.Constraints{FixedH: 1}}
	name := textNode(id+"/label", label, "muted")
	name.Box = layout.Constraints{FixedW: 20}
	var value ochazukeui.ViewNode
	if inlineInput != nil {
		facts["editing"] = true
		value = ochazukeui.ViewNode{
			ID:        id + "/input",
			Kind:      ochazukeui.KindInput,
			Focusable: true,
			Scope:     inlineInput.NounKind(),
			Ref:       coreRef(inlineInput.Ref()),
			Box:       layout.Constraints{Flex: 1},
			Props:     map[string]any{"value": inlineInput.Value(), "prefix": "", "cursor": inlineInput.Cursor()},
			Facts:     map[string]any{"mode": inlineInput.Mode(), "empty": inlineInput.Value() == ""},
		}
	} else if widget, ok := widgets.node(id+"/value", f); ok {
		// One presenter: the widget only replaces how the value cell is drawn.
		// The row stays the property's single focus stop and edits as before.
		facts["widget"] = widget.Facts["widget"]
		value = widget
		rows := max(1, widget.Box.FixedH)
		n.Box.FixedH = rows
		value.Box = layout.Constraints{Flex: 1, FixedH: rows}
		name.Box.FixedH = 1
	} else {
		text := p.Text()
		tone := p.Tone()
		if f.Kind == values.FieldTime {
			text = display.field(f)
		}
		if isContainer {
			text = f.ContainerBadge()
			if tone == "" {
				tone = "accent"
			}
		} else if text == "" {
			text = "—"
		}
		if !p.Target().IsZero() {
			text = "↗ " + text
			facts["ref"] = p.Target().String()
		}
		value = textNode(id+"/value", text, tone)
		if f.Kind == values.FieldText && renderMarkdown {
			value = withInlineMarkdown(value, text)
		}
		value.Box = layout.Constraints{Flex: 1}
	}
	if geometry == "stacked" {
		rows := max(1, value.Box.FixedH)
		n.Kind = ochazukeui.KindVStack
		n.Box.FixedH = 1 + rows
		name.Box = layout.Constraints{FixedH: 1}
		value.Box = layout.Constraints{FixedH: rows}
	}
	n.Children = []ochazukeui.ViewNode{name, value}
	return n
}

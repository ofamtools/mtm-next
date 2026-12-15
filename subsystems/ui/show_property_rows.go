package ui

import (
	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

type showPropertyRows struct {
	properties     []values.PropertyPresentation
	active         int
	omitted        []bool
	hidden         int
	width          int
	labelWidth     int
	geometry       string
	inlineInput    *values.TextInput
	display        timestampDisplay
	renderMarkdown bool
	widgets        *showWidgets
}

func newShowPropertyRows(properties []values.PropertyPresentation, active int, hideEmpty bool, geometry string, width int, fixedColumn bool) showPropertyRows {
	rows := showPropertyRows{properties: properties, active: active, geometry: geometry, width: width}
	if hideEmpty {
		rows.omitted = make([]bool, len(properties))
		for i, property := range properties {
			if i != active && property.Field().IsEmptyValue() {
				rows.omitted[i] = true
				rows.hidden++
			}
		}
	}
	rows.labelWidth = rows.measureLabels(fixedColumn)
	return rows
}

func (r showPropertyRows) isVisible(i int) bool {
	return r.omitted == nil || !r.omitted[i]
}

func (r showPropertyRows) visibleBand(indices []int) []int {
	if r.hidden == 0 {
		return indices
	}
	out := make([]int, 0, len(indices))
	for _, index := range indices {
		if r.isVisible(index) {
			out = append(out, index)
		}
	}
	return out
}

func showPropertyLabel(f values.Field, geometry string) string {
	label := fieldLabel(f)
	if geometry == "ledger" {
		label += " · " + string(f.Kind)
	}
	return label
}

func (r showPropertyRows) measureLabels(fixedColumn bool) int {
	if r.geometry == "stacked" {
		return r.width
	}
	limit := max(1, r.width/2)
	if fixedColumn {
		return min(20, limit)
	}
	width := 1
	for i, property := range r.properties {
		if field := property.Field(); r.isVisible(i) && !field.IsToggle() {
			width = max(width, ansi.StringWidth(showPropertyLabel(field, r.geometry)))
		}
	}
	return min(width, limit)
}

func (r showPropertyRows) node(id string, i int) ochazukeui.ViewNode {
	property := r.properties[i]
	var input *values.TextInput
	if i == r.active {
		input = r.inlineInput
	}
	node := propertyNode(id+"/"+property.Field().Name, property, r.geometry, r.labelWidth, input, r.display, r.renderMarkdown, r.widgets)
	node.Facts["selected"] = i == r.active
	return node
}

func (r showPropertyRows) toggleItems(id string, indices []int) []alignedToggleItem {
	items := make([]alignedToggleItem, 0, len(indices))
	for _, idx := range indices {
		p := r.properties[idx]
		items = append(items, alignedToggleItem{
			id:       id + "/" + p.Field().Name,
			prop:     p,
			selected: idx == r.active,
		})
	}
	return items
}

func (r showPropertyRows) buildBody(id string) []ochazukeui.ViewNode {
	var toggles []int
	var body []ochazukeui.ViewNode
	section := ""
	for i, property := range r.properties {
		if !r.isVisible(i) {
			continue
		}
		f := property.Field()
		if f.IsToggle() {
			toggles = append(toggles, i)
			continue
		}
		if r.geometry == "details" && f.Section() != section {
			section = f.Section()
			body = append(body, showSectionHeading(id+"/section/"+section, section))
		}
		body = append(body, r.node(id, i))
	}
	return append(buildAlignedToggleGrid(id+"/chips", r.toggleItems(id, toggles), r.width), body...)
}

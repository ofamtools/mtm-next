package ui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func finishVariantShow(root ochazukeui.ViewNode, in values.ViewInput, rec values.Record, attachments string, width int) ochazukeui.ViewNode {
	root = focusShowProperties(root, in, rec, attachments)
	if root.Facts["showFocus"] == nil {
		root.Children = append(root.Children, buildShowRelations(root.ID, in, rec)...)
	}
	members := rec.Variants()
	if rec.VariantCount() > 1 && len(members) > 0 {
		id := root.ID + "/section/variants"
		root.Children = append(root.Children, showSectionHeading(id, fmt.Sprintf("Variants (%d)", rec.VariantCount())))
		numberWidth := len(fmt.Sprintf("#%d", len(members)))
		labelWidth := 0
		labels := values.VariantLabels(members)
		for _, label := range labels {
			labelWidth = max(labelWidth, displayWidth(singleLineCell(label)))
		}
		labelWidth = min(labelWidth, max(1, (width-numberWidth-4)/3))
		locatorWidth := max(0, width-numberWidth-labelWidth-4)
		for i, member := range members {
			number := fmt.Sprintf("#%d", i+1)
			label := truncDisplay(labels[i], labelWidth)
			locator := truncDisplay(values.VariantLocator(member), locatorWidth)
			text := number + strings.Repeat(" ", numberWidth-len(number)+2) +
				label + strings.Repeat(" ", labelWidth-displayWidth(label)+2) + locator
			row := textNode(fmt.Sprintf("%s/%d", id, i+1), text, "text")
			row.Box = layout.Constraints{FixedH: 1}
			root.Children = append(root.Children, row)
		}
		hint := textNode(id+"/hint", "Alt+d to compare · Alt+i to inspect", "muted")
		hint.Actions = []ochazukeui.ActionHint{
			{Label: "Compare variants", Command: "record.compareVariants"},
			{Label: "Inspect variant", Command: "record.inspectVariant"},
		}
		root.Children = append(root.Children, hint)
	}
	return withShowPropertyOrder(root)
}

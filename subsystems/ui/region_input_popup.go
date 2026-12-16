package ui

import (
	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
	"slices"
	"strings"
)

func regionInputLabel(ti values.TextInput) string {
	if label := strings.TrimSpace(ti.Label()); label != "" {
		return label
	}
	return "Input"
}

func labeledRegionInput(id string, ti values.TextInput, input ochazukeui.ViewNode) ochazukeui.ViewNode {
	label := textNode(id+"/input-label", regionInputLabel(ti), "accent")
	label.Box.FixedW = ansi.StringWidth(regionInputLabel(ti))
	input.Box.Flex = 1
	return ochazukeui.ViewNode{ID: id + "/input-row", Kind: ochazukeui.KindHStack, Gap: 1, Children: []ochazukeui.ViewNode{label, input}}
}

func regionInputPopup(id string, ti values.TextInput, input ochazukeui.ViewNode, screenHeight int) ochazukeui.ViewNode {
	label := regionInputLabel(ti)
	kids := []ochazukeui.ViewNode{textNode(id+"/input-label", label, "accent"), input}
	choices, active := ti.Completions()
	if len(choices) > 0 {
		kids = append(kids, completionList(id, choices, active, nil))
	}
	hint := ti.ActionHint()
	if hint == "" {
		hint = "enter submit · esc cancel"
	}
	kids = append(kids, textNode(id+"/input-hint", hint, "muted"))
	height := input.Box.FixedH + len(choices) + 4
	return ochazukeui.ViewNode{ID: id + "/input-popup", Kind: ochazukeui.KindOverlay, Title: label, Border: true,
		Box: layout.Constraints{MinH: height}, Props: values.Map{"widthPct": 54, "heightPct": min(100, (height*100+max(1, screenHeight)-1)/max(1, screenHeight))}, Facts: values.Map{"isolate": true, "regionInputPopup": true}, Children: kids}
}

// Lift transient input layers after their page, without mutating cached nodes.
func liftRegionInputPopups(node ochazukeui.ViewNode, popups *[]ochazukeui.ViewNode) ochazukeui.ViewNode {
	node.Children = slices.Clone(node.Children)
	kids := node.Children[:0]
	for _, child := range node.Children {
		if child.Facts["regionInputPopup"] == true {
			*popups = append(*popups, child)
			continue
		}
		kids = append(kids, liftRegionInputPopups(child, popups))
	}
	node.Children = kids
	return node
}

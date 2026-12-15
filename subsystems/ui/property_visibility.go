package ui

import (
	"fmt"

	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func withEmptyPropertiesFooter(nodes []ochazukeui.ViewNode, id string, hidden int) []ochazukeui.ViewNode {
	if hidden == 0 {
		return nodes
	}
	footer := textNode(id+"/empty-properties", fmt.Sprintf("· %d empty properties hidden (g e / Switches to show all)", hidden), "muted")
	footer.Box = layout.Constraints{FixedH: 1}
	footer.Facts = map[string]any{"filteredEmptyProperties": hidden}
	footer.Actions = []ochazukeui.ActionHint{{Label: "Switches", Key: "g e", Command: "view.switches"}}
	return append(nodes, footer)
}

package ui

import (
	"fmt"
	"strings"

	ochazukeui "ofam.dev/ochazuke/ui"
)

func inputActionNodes(id, hint string, width int) []ochazukeui.ViewNode {
	if hint == "" {
		return nil
	}
	width = max(1, width)
	const separator = " · "
	var nodes []ochazukeui.ViewNode
	line := ""
	for _, action := range strings.Split(hint, separator) {
		action = truncDisplay(action, width)
		next := action
		if line != "" {
			next = line + separator + action
			if displayWidth(next) > width {
				nodes = append(nodes, inputActionLine(id, len(nodes), line))
				next = action
			}
		}
		line = next
	}
	return append(nodes, inputActionLine(id, len(nodes), line))
}

func inputActionLine(id string, row int, line string) ochazukeui.ViewNode {
	node := textNode(fmt.Sprintf("%s/%d", id, row), line, "muted")
	node.Box.FixedH = 1
	return node
}

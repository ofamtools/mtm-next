package rendering

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

func hasHeaderBadges(node ui.ViewNode) bool {
	if node.Kind == ui.KindPanel && len(node.Badges) > 0 {
		return true
	}
	for _, child := range node.Children {
		if hasHeaderBadges(child) {
			return true
		}
	}
	return false
}

// flowHeaderBadges wraps frame metadata using the current themed geometry.
// Original badges and actions remain on the panel for every surface to inspect.
func flowHeaderBadges(node ui.ViewNode, solved layout.Solved) ui.ViewNode {
	if len(node.Children) > 0 {
		node.Children = slices.Clone(node.Children)
		node.Children = slices.DeleteFunc(node.Children, func(child ui.ViewNode) bool {
			return child.ID == node.ID+"/header-badges" && child.Facts["headerBadgeOverflow"] == true
		})
		for i, child := range node.Children {
			node.Children[i] = flowHeaderBadges(child, solved)
		}
	}
	if node.Kind != ui.KindPanel || len(node.Badges) == 0 {
		return node
	}
	span := solved.Rects[node.ID].W - 2
	if span <= 0 {
		return node
	}
	titleWidth := 0
	if node.Title != "" && span >= 5 {
		titleWidth = min(ansi.StringWidth(node.Title), span-4) + 3
	}
	badgeWidth := len(node.Badges) - 1
	for _, badge := range node.Badges {
		badgeWidth += ansi.StringWidth(badge.Text) + 2
	}
	if span-titleWidth >= badgeWidth+3 {
		return node
	}
	width := solved.InnerRects[node.ID].W
	if width <= 0 {
		return node
	}
	var rows []ui.ViewNode
	var runs []ui.InlineRun
	used := 0
	flush := func() {
		if len(runs) == 0 {
			return
		}
		plain, _, _ := ui.CompileInlineRuns(runs, -1)
		rows = append(rows, ui.ViewNode{ID: fmt.Sprintf("%s/header-badges/%d", node.ID, len(rows)), Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": plain, "runs": runs}})
		runs, used = nil, 0
	}
	for _, badge := range node.Badges {
		for _, part := range strings.Split(ansi.Hardwrap(badge.Text, max(1, width-2), false), "\n") {
			label := " " + part + " "
			need := ansi.StringWidth(label)
			if used > 0 && used+1+need > width {
				flush()
			}
			if used > 0 {
				runs = append(runs, ui.InlineRun{Text: " "})
				used++
			}
			runs = append(runs, ui.InlineRun{Kind: "badge", Label: label, Tone: badge.Tone})
			used += need
		}
	}
	flush()
	// Preserve the leading content inset above added header metadata. The
	// original content keeps its own spacing below the metadata as well.
	topInset := 0
	if len(node.Children) > 0 {
		topInset = node.Children[0].Padding[0]
	}
	overflow := ui.ViewNode{ID: node.ID + "/header-badges", Kind: ui.KindVStack, Facts: map[string]any{"headerBadgeOverflow": true}, Padding: [4]int{topInset, 0, 0, 0}, Box: layout.Constraints{FixedH: len(rows) + topInset}, Children: rows}
	node.Children = append([]ui.ViewNode{overflow}, node.Children...)
	return node
}

package rendering

import (
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

func markdownBlock(node ui.ViewNode) string {
	if node.Kind != ui.KindMarkdown {
		return ""
	}
	return values.Args(node.Props).String("markdownBlock", ui.KindMarkdown)
}

func spaceMarkdownBlocks(node ui.ViewNode) (ui.ViewNode, bool) {
	node, changed := transformLayoutChildren(node, spaceMarkdownBlocks)
	for i := 1; i < len(node.Children); i++ {
		if markdownBlock(node.Children[i-1]) != "" && markdownBlock(node.Children[i]) != "" {
			switch node.Kind {
			case ui.KindVStack, ui.KindScroll, ui.KindCard, ui.KindPanel, ui.KindOverlay:
				return spaceMarkdownSiblings(node), true
			}
			break
		}
	}
	return node, changed
}

func transformLayoutChildren(node ui.ViewNode, project func(ui.ViewNode) (ui.ViewNode, bool)) (ui.ViewNode, bool) {
	changed := false
	for i, child := range node.Children {
		projected, edited := project(child)
		if edited {
			if !changed {
				node.Children = slices.Clone(node.Children)
				node.CacheKey = 0
				changed = true
			}
			node.Children[i] = projected
		}
	}
	return node, changed
}

func spaceMarkdownSiblings(node ui.ViewNode) ui.ViewNode {
	// Replace the uniform gap with explicit per-edge spacing so adjacent
	// non-Markdown content keeps its original separation.
	spaced := make([]ui.ViewNode, 0, len(node.Children)*2-1)
	for i, child := range node.Children {
		if i > 0 {
			left, right := markdownBlock(node.Children[i-1]), markdownBlock(child)
			gap := node.Gap
			if left != "" && right != "" {
				gap = 0
				if left != right || right == "md.paragraph" {
					gap = 1
				}
			}
			if gap > 0 {
				spaced = append(spaced, ui.ViewNode{Kind: ui.KindText, Box: layout.Constraints{FixedH: gap}})
			}
		}
		spaced = append(spaced, child)
	}
	node.Children, node.Gap, node.CacheKey = spaced, 0, 0
	return node
}

func verticalColumnGrid(node ui.ViewNode, enabled bool) bool {
	if node.Kind != ui.KindGrid || len(node.Children) < 3 {
		return false
	}
	return values.Args(node.Props).String("columnOrder", "") == "vertical" ||
		(enabled && values.Args(node.Props).String("columnOrder", "") == "")
}

func hasResponsiveVerticalGrid(node ui.ViewNode, enabled bool) bool {
	if verticalColumnGrid(node, enabled) && node.Cols <= 0 {
		return true
	}
	return slices.ContainsFunc(node.Children, func(child ui.ViewNode) bool {
		return hasResponsiveVerticalGrid(child, enabled)
	})
}

func flowVerticalGrids(node ui.ViewNode, enabled bool, solved layout.Solved) (ui.ViewNode, bool) {
	node, changed := transformLayoutChildren(node, func(child ui.ViewNode) (ui.ViewNode, bool) {
		return flowVerticalGrids(child, enabled, solved)
	})
	if !verticalColumnGrid(node, enabled) {
		return node, changed
	}
	columns := node.Cols
	if columns <= 0 {
		rect, placed := solved.InnerRects[node.ID]
		if !placed {
			return node, changed
		}
		gap := max(0, node.Gap)
		minWidth := node.MinColW
		if minWidth <= 0 {
			minWidth = 28 // Native KindGrid's default minimum column width.
		}
		columns = max(1, (rect.W+gap)/(minWidth+gap))
	}
	var items, overlays []ui.ViewNode
	for _, child := range node.Children {
		if child.Kind == ui.KindOverlay {
			overlays = append(overlays, child)
		} else {
			items = append(items, child)
		}
	}
	if columns <= 1 || columns >= len(items) {
		return node, changed
	}
	rows, extra := len(items)/columns, len(items)%columns
	ordered := make([]ui.ViewNode, 0, len(node.Children))
	for row := 0; row <= rows; row++ {
		for column := range columns {
			if row < rows || column < extra {
				index := column*rows + min(column, extra) + row
				ordered = append(ordered, items[index])
			}
		}
	}
	node.Children = append(ordered, overlays...)
	node.CacheKey = 0
	return node, true
}

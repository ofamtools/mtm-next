package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// navStack lays a page out as its first region on the left, at the page's
// split ratio, beside one column stacking every later region top to bottom.
// Each stacked region takes its declared share of the column; regions that
// declare none split what the others leave.
func (p *Projector) navStack(page values.Page, regions []values.Region, projected []ochazukeui.ViewNode, prefix string, acc *projection) []ochazukeui.ViewNode {
	ratio := max(1, min(p.activeSettings(acc).splitRatio(page, 22), 99))
	nav := projected[0]
	nav.Box.Flex = ratio
	stacked := projected[1:]
	applyStackWeights(regions[1:], stacked)
	column := ochazukeui.ViewNode{
		ID: prefix + "stack", Kind: ochazukeui.KindVStack,
		Box:      layout.Constraints{Flex: 100 - ratio},
		Facts:    map[string]any{"stacked": len(stacked)},
		Children: stacked,
	}
	return []ochazukeui.ViewNode{nav, column}
}

func applyStackWeights(regions []values.Region, projected []ochazukeui.ViewNode) {
	for i, weight := range stackWeights(regions) {
		projected[i].Box.Flex = weight
	}
}

// stackWeights turns declared height shares into flex weights; regions with
// no share split the remainder of 100 evenly (at least 1 each).
func stackWeights(regions []values.Region) []int {
	weights := make([]int, len(regions))
	declared, open := 0, 0
	for i, r := range regions {
		if r.HasFit() {
			continue
		}
		weights[i] = r.HeightPct()
		if weights[i] > 0 {
			declared += weights[i]
		} else {
			open++
		}
	}
	if open > 0 {
		share := max(1, (100-declared)/open)
		for i := range weights {
			if weights[i] == 0 && !regions[i].HasFit() {
				weights[i] = share
			}
		}
	}
	return weights
}

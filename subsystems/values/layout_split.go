package values

import "slices"

const (
	MinSplitCount = 2
	MaxSplitCount = 100 / MinLayoutPct
)

// EffectiveCount returns the clamped number of panes in the split preview (min 2).
func (p SplitPreview) EffectiveCount() int {
	if p.Count < MinSplitCount {
		return MinSplitCount
	}
	if p.Count > MaxSplitCount {
		return MaxSplitCount
	}
	return p.Count
}

// Pcts returns the percentage distribution across all preview panes, summing to 100.
func (p SplitPreview) Pcts() []int {
	count := p.EffectiveCount()
	if count == 2 {
		r1 := clampSplitRatio(p.Ratio)
		return []int{r1, 100 - r1}
	}
	maxFirst := 100 - (count-1)*MinLayoutPct
	first := p.Ratio
	if first <= 0 {
		first = 100 / count
	}
	first = max(MinLayoutPct, min(first, maxFirst))
	out := make([]int, count)
	out[0] = first
	rem := 100 - first
	rest := count - 1
	base := rem / rest
	extra := rem % rest
	for i := 1; i < count; i++ {
		out[i] = base
		if i-1 < extra {
			out[i]++
		}
	}
	return out
}

// AdjustSplitCount adds or removes panes in the active split preview (clamped 2..10).
func (c LayoutCanvas) AdjustSplitCount(delta int) LayoutCanvas {
	next := c.Clone()
	if !next.InSplitPreview() || delta == 0 {
		return next
	}
	cur := next.SplitPreview.EffectiveCount()
	updated := max(MinSplitCount, min(cur+delta, MaxSplitCount))
	next.SplitPreview.Count = updated
	next.SplitPreview.Ratio = 100 / updated
	if updated*next.SplitPreview.Ratio < 100 {
		next.SplitPreview.Ratio += 100 - updated*next.SplitPreview.Ratio
	}
	return next
}

func (c LayoutCanvas) applySplitPreview() LayoutCanvas {
	next := c.Clone()
	if !next.InSplitPreview() {
		return next
	}
	preview := *next.SplitPreview
	dir := normalizeLayoutDirection(preview.Direction)
	next.SplitPreview = nil
	path := next.FocusedPath()
	target := nodePtrAtPath(&next.Root, path)
	if dir == "" || target == nil || !target.IsLeaf() {
		return next
	}
	pcts := preview.Pcts()
	count := len(pcts)
	border := target.Border
	if border == "" {
		border = LayoutBorderRounded
	}
	makeLeaves := func(weights []int, base LayoutNode) []LayoutNode {
		first := base.Clone()
		first.Direction, first.Children, first.Pct = "", nil, weights[0]
		if first.Border == "" {
			first.Border = border
		}
		if dir == LayoutDirVertical && first.MinWidth == 0 {
			first.MinWidth = DefaultVerticalMinWidth
		}
		// Track temporary synthetic nodes so IDs/titles stay unique across count > 2.
		probe := next.Root.Clone()
		leaves := make([]LayoutNode, 0, len(weights))
		leaves = append(leaves, first)
		for i := 1; i < len(weights); i++ {
			id := nextPrefixedID(probe, "r")
			title := nextRegionTitle(probe)
			leaf := LayoutNode{ID: id, Title: title, Pct: weights[i], Border: border}
			if dir == LayoutDirVertical {
				leaf.MinWidth = DefaultVerticalMinWidth
			}
			probe.Children = append(probe.Children, leaf)
			leaves = append(leaves, leaf)
		}
		return leaves
	}
	if len(path) > 0 {
		parent := nodePtrAtPath(&next.Root, path[:len(path)-1])
		idx := path[len(path)-1]
		if parent != nil && parent.Direction == dir && len(parent.Children)+(count-1) <= MaxSplitCount {
			weights := distributeSiblingBudget(parent.Children, idx, pcts)
			leaves := makeLeaves(weights, parent.Children[idx])
			updated := make([]LayoutNode, 0, len(parent.Children)+(count-1))
			updated = append(updated, parent.Children[:idx]...)
			updated = append(updated, leaves...)
			updated = append(updated, parent.Children[idx+1:]...)
			parent.Children = updated
			next.FocusPath = slices.Clone(path)
			return next
		}
	}
	containerPct := max(100, target.Pct)
	if target.Pct > 0 {
		containerPct = target.Pct
	}
	leaves := makeLeaves(pcts, *target)
	*target = LayoutNode{
		ID:        nextPrefixedID(next.Root, "split"),
		Direction: dir,
		Pct:       containerPct,
		MinWidth:  target.MinWidth,
		Children:  leaves,
	}
	next.FocusPath = append(slices.Clone(path), 0)
	return next
}

func distributeSiblingBudget(siblings []LayoutNode, idx int, pcts []int) []int {
	count := len(pcts)
	need := count * MinLayoutPct
	budget := siblings[idx].Pct
	if budget < need {
		deficit := need - budget
		for i := range siblings {
			if i == idx || deficit <= 0 {
				continue
			}
			spare := siblings[i].Pct - MinLayoutPct
			if spare <= 0 {
				continue
			}
			take := min(spare, deficit)
			siblings[i].Pct -= take
			budget += take
			deficit -= take
		}
	}
	out := make([]int, count)
	allocated := 0
	for i := range count {
		if i == count-1 {
			out[i] = max(MinLayoutPct, budget-allocated)
		} else {
			share := max(MinLayoutPct, (budget*pcts[i]+50)/100)
			maxShare := budget - allocated - (count-1-i)*MinLayoutPct
			if share > maxShare {
				share = max(MinLayoutPct, maxShare)
			}
			out[i] = share
			allocated += share
		}
	}
	return out
}

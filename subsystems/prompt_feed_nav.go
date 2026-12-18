package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func isPromptFeedPillRegion(regionID string) bool {
	return strings.HasSuffix(regionID, "/controls") || strings.HasSuffix(regionID, "/activeFilters")
}

// nextVisualChipIndex finds the visually closest pill chip (by horizontal center X)
// on the adjacent visual row above (dir < 0) or below (dir > 0) the current chip.
// Returns (index, true) when another visual row exists inside the same region,
// or (0, false) when the cursor is already on the top/bottom edge row and should
// spill into the neighboring vertical section.
func nextVisualChipIndex(screen values.Screen, region values.Region, dir int) (int, bool) {
	items := region.Nav().VisibleItems().Items()
	if len(items) <= 1 {
		return 0, false
	}
	cur := region.Nav().Window().Cursor
	if cur < 0 || cur >= len(items) {
		cur = 0
	}
	if idx, ok, solved := nextVisualChipByLayout(screen, region, len(items), cur, dir); solved {
		return idx, ok
	}
	return nextVisualChipByRowGroup(items, cur, dir)
}

func nextVisualChipByLayout(screen values.Screen, region values.Region, count, cur, dir int) (int, bool, bool) {
	layout := screen.Layout()
	if !layout.Solved() {
		return 0, false, false
	}
	base := values.LayerNodePrefix(screen.Top().Z()) + region.ID() + "/view"
	curRect, ok := layout.RectOf(fmt.Sprintf("%s/%d", base, cur))
	if !ok || curRect.W <= 0 {
		return 0, false, false
	}
	curCenterX := curRect.X + curRect.W/2

	foundRow := false
	targetY := 0
	for i := range count {
		r, rok := layout.RectOf(fmt.Sprintf("%s/%d", base, i))
		if !rok || r.W <= 0 {
			continue
		}
		if dir > 0 && r.Y > curRect.Y {
			if !foundRow || r.Y < targetY {
				targetY, foundRow = r.Y, true
			}
		} else if dir < 0 && r.Y < curRect.Y {
			if !foundRow || r.Y > targetY {
				targetY, foundRow = r.Y, true
			}
		}
	}
	if !foundRow {
		return 0, false, true
	}

	bestIdx := -1
	bestDist := 0
	for i := range count {
		r, rok := layout.RectOf(fmt.Sprintf("%s/%d", base, i))
		if !rok || r.W <= 0 || r.Y != targetY {
			continue
		}
		dist := absInt((r.X + r.W/2) - curCenterX)
		if bestIdx < 0 || dist < bestDist {
			bestIdx, bestDist = i, dist
		}
	}
	if bestIdx < 0 {
		return 0, false, true
	}
	return bestIdx, true, true
}

func nextVisualChipByRowGroup(items []values.Record, cur, dir int) (int, bool) {
	type groupSpan struct {
		key     string
		indices []int
	}
	var groups []groupSpan
	for i, rec := range items {
		key := strings.TrimSpace(rec.Field("rowGroup").DisplayText())
		if len(groups) == 0 || groups[len(groups)-1].key != key {
			groups = append(groups, groupSpan{key: key, indices: []int{i}})
		} else {
			groups[len(groups)-1].indices = append(groups[len(groups)-1].indices, i)
		}
	}
	if len(groups) <= 1 {
		return 0, false
	}
	curGroup, curPos := -1, 0
	for gi, g := range groups {
		for pi, idx := range g.indices {
			if idx == cur {
				curGroup, curPos = gi, pi
				break
			}
		}
	}
	nextGroup := curGroup + dir
	if curGroup < 0 || nextGroup < 0 || nextGroup >= len(groups) {
		return 0, false
	}
	target := groups[nextGroup].indices
	if len(target) == 1 {
		return target[0], true
	}
	srcLen := len(groups[curGroup].indices)
	pos := 0
	if srcLen > 1 {
		pos = (curPos * (len(target) - 1)) / (srcLen - 1)
	}
	return target[pos], true
}

// edgeVisualChipIndex picks the first chip on the top visual row (fromTop=true)
// or first chip on the bottom visual row (fromTop=false) when entering a pill
// region vertically from an adjacent section.
func edgeVisualChipIndex(screen values.Screen, region values.Region, fromTop bool) int {
	items := region.Nav().VisibleItems().Items()
	if len(items) <= 1 {
		return 0
	}
	if fromTop {
		return 0
	}
	layout := screen.Layout()
	if layout.Solved() {
		base := values.LayerNodePrefix(screen.Top().Z()) + region.ID() + "/view"
		found := false
		maxY := 0
		bestIdx := len(items) - 1
		bestX := 0
		for i := range items {
			r, ok := layout.RectOf(fmt.Sprintf("%s/%d", base, i))
			if !ok || r.W <= 0 {
				continue
			}
			if !found || r.Y > maxY || (r.Y == maxY && r.X < bestX) {
				maxY, bestIdx, bestX, found = r.Y, i, r.X, true
			}
		}
		if found {
			return bestIdx
		}
	}
	// Fallback: first item of the last rowGroup.
	lastKey := strings.TrimSpace(items[len(items)-1].Field("rowGroup").DisplayText())
	for i := len(items) - 1; i >= 0; i-- {
		if strings.TrimSpace(items[i].Field("rowGroup").DisplayText()) != lastKey {
			return i + 1
		}
	}
	return 0
}

func moveRegionCursorToIndex(r values.Region, target int) values.Region {
	cur := r.Nav().Window().Cursor
	if target == cur {
		return r
	}
	dir := values.DirDown
	steps := target - cur
	if steps < 0 {
		dir = values.DirUp
		steps = -steps
	}
	for range steps {
		r = r.Move(values.Motion{Direction: dir, Unit: values.UnitItem})
	}
	return r
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

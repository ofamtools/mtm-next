package values

// GridRow is a visual row: a heading, a spacer, or a run of record indices.
type GridRow struct {
	Label   string
	Start   int
	Count   int
	Indices []int
}

// Grid is pure spatial geometry mapping visual order to visible-record indices.
type Grid struct {
	columns   int
	rows      []GridRow
	positions [][2]int
	order     []int
	offsets   []int
}

// NewGrid groups records by first-seen category and wraps equal-width tiles. Headers and separators
// occupy visual rows but never cursor positions.
func NewGrid(items RecordSet, params Map, width int) Grid {
	a := Args(params)
	columns := a.Int("columns", 0)
	if columns <= 0 {
		gap := max(0, a.Int("tileGap", 1))
		columns = max(1, (max(1, width)+gap)/(max(1, a.Int("tileWidth", 3))+gap))
	}
	g := Grid{columns: columns, positions: make([][2]int, items.Len()), offsets: make([]int, items.Len())}
	groupBy := a.String("groupBy", "")
	type bucket struct {
		label   string
		indices []int
	}
	var groups []bucket
	byLabel := map[string]int{}
	for index, rec := range items.Items() {
		label := ""
		if groupBy != "" {
			label = rec.Field(groupBy).DisplayText()
		}
		group, exists := byLabel[label]
		if !exists {
			group = len(groups)
			byLabel[label] = group
			groups = append(groups, bucket{label: label})
		}
		groups[group].indices = append(groups[group].indices, index)
	}
	for groupIndex, group := range groups {
		if groupBy != "" {
			if groupIndex > 0 {
				g.rows = append(g.rows, GridRow{Start: -1})
			}
			g.rows = append(g.rows, GridRow{Label: group.label, Start: -1, Count: len(group.indices)})
		}
		for start := 0; start < len(group.indices); start += columns {
			indices := group.indices[start:min(start+columns, len(group.indices))]
			row := len(g.rows)
			g.rows = append(g.rows, GridRow{Start: indices[0], Count: len(indices), Indices: indices})
			for col, index := range indices {
				g.positions[index] = [2]int{row, col}
				g.offsets[index] = len(g.order)
				g.order = append(g.order, index)
			}
		}
	}
	return g
}

func (g Grid) Columns() int { return g.columns }
func (g Grid) Rows() []GridRow {
	rows := append([]GridRow(nil), g.rows...)
	for i := range rows {
		rows[i].Indices = append([]int(nil), rows[i].Indices...)
	}
	return rows
}
func (g Grid) Position(index int) (row, column int) {
	if index < 0 || index >= len(g.positions) {
		return -1, -1
	}
	return g.positions[index][0], g.positions[index][1]
}

// Move skips headings and preserves the preferred column through partial rows.
func (g Grid) Move(index int, dir Dir, count, preferred int) (int, int) {
	if len(g.positions) == 0 {
		return 0, 0
	}
	index = max(0, min(index, len(g.positions)-1))
	if dir == DirTop {
		return g.order[0], 0
	}
	if dir == DirBottom {
		index = g.order[len(g.order)-1]
		_, col := g.Position(index)
		return index, col
	}
	row, col := g.Position(index)
	if dir == DirLeft || dir == DirRight {
		delta := max(1, count)
		if dir == DirLeft {
			delta = -delta
		}
		index = g.order[max(0, min(g.offsets[index]+delta, len(g.order)-1))]
		_, col = g.Position(index)
		return index, col
	}
	if preferred < 0 {
		preferred = col
	}
	delta := 1
	if dir == DirUp {
		delta = -1
	}
	for step := 0; step < max(1, count); step++ {
		next := row + delta
		for next >= 0 && next < len(g.rows) && g.rows[next].Start < 0 {
			next += delta
		}
		if next < 0 || next >= len(g.rows) {
			break
		}
		row = next
		index = g.rows[row].Indices[min(preferred, g.rows[row].Count-1)]
	}
	return index, preferred
}

func (g Grid) Facts(index int) Map {
	row, col := g.Position(index)
	return Map{"gridColumns": g.columns, "gridRows": len(g.rows), "tileCount": len(g.positions), "focusedIndex": index, "focusedRow": row, "focusedCol": col, "viewMode": "swatch-grid"}
}

// GridGeometry uses the same measured content width as the view adapter.
func (r Region) GridGeometry() Grid { return NewGrid(r.nav.VisibleItems(), r.viewParams, r.gridWidth) }

func (r Region) moveGrid(dir Dir, count int) Region {
	if !r.HasViewTrait(ViewTraitGrid) {
		if dir == DirLeft {
			dir = DirUp
		}
		if dir == DirRight {
			dir = DirDown
		}
		unit := UnitItem
		if dir == DirTop || dir == DirBottom {
			unit = UnitEdge
		}
		return r.Move(Motion{Direction: dir, Unit: unit, Count: count})
	}
	preferred := -1
	if rec, ok := r.nav.Selected(); ok && r.gridLastRef == rec.Ref() {
		preferred = r.gridColumn
	}
	index, column := r.GridGeometry().Move(r.nav.Window().Cursor, dir, count, preferred)
	r.nav = r.nav.atIndex(index)
	r.gridColumn = column
	if rec, ok := r.nav.Selected(); ok {
		r.gridLastRef = rec.Ref()
	}
	return r
}

func (r Region) gridCapabilities() []Capability {
	var caps []Capability
	for _, d := range []struct {
		name string
		dir  Dir
	}{{"left", DirLeft}, {"right", DirRight}, {"up", DirUp}, {"down", DirDown}, {"top", DirTop}, {"bottom", DirBottom}} {
		dir := d.dir
		caps = append(caps, r.collectionCapability("grid."+d.name, d.name+" tile", func(cur Region, a Args) Region { return cur.moveGrid(dir, a.Int("count", 1)) }))
	}
	return caps
}

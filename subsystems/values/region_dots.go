package values

// FollowFocusRow makes a follower take its sibling's selected row even while
// a sub-focus inside that row (a dot, a graph node) is what Selected returns.
const FollowFocusRow = "row"

// dotFocusState is a dot-rows region's focus inside its selected row: index
// 0 is the row itself, i > 0 its i-th dot, whose record Selected returns.
// It is an immutable value; every change replaces it.
type dotFocusState struct {
	row     Ref
	index   int
	count   int
	focused Record
}

// SelectedRow returns the selected row, ignoring any focus inside it.
func (r Region) SelectedRow() (Record, bool) {
	rec, ok := r.nav.Selected()
	if ok && r.itemMode != "" {
		rec = rec.InMode(r.itemMode)
	}
	return rec, ok
}

// followedBy is what follower sees of this region's selection: the row when
// it follows rows, else whatever is focused.
func (r Region) followedBy(follower Region) (Record, bool) {
	if follower.followFocus == FollowFocusRow {
		return r.SelectedRow()
	}
	return r.Selected()
}

// DotFocus reports the focused dot's one-based index within the selected row
// and that row; zero means the row itself is focused.
func (r Region) DotFocus() (Ref, int) {
	if state, ok := r.activeDot(); ok {
		return state.row, state.index
	}
	if rec, ok := r.nav.Selected(); ok {
		return rec.Ref(), 0
	}
	return Ref{}, 0
}

func (r Region) activeDot() (*dotFocusState, bool) {
	if r.dots == nil || r.dots.index == 0 || !r.HasViewTrait(ViewTraitDotRows) {
		return nil, false
	}
	rec, ok := r.nav.Selected()
	return r.dots, ok && rec.Ref() == r.dots.row
}

func (r Region) focusedDotRecord() (Record, bool) {
	state, ok := r.activeDot()
	if !ok {
		return Record{}, false
	}
	rec := state.focused
	if r.itemMode != "" {
		rec = rec.InMode(r.itemMode)
	}
	return rec, true
}

// RowDots projects the selected row's dots from the region's dotRows params.
func (r Region) RowDots() (DotRow, bool) {
	row, ok := r.nav.Selected()
	cfg, configured := DecodeDotRowsConfig(r.viewParams)
	if !ok || !configured {
		return DotRow{}, false
	}
	rows, err := ProjectDotRows([]Record{row}, cfg)
	if err != nil {
		return DotRow{}, false
	}
	dots, ok := rows[row.Ref()]
	return dots, ok
}

// stepDot moves the focus delta dots along the selected row. Stepping left
// of the first dot, or to index zero, focuses the row again.
func (r Region) stepDot(delta int) Region {
	_, index := r.DotFocus()
	return r.focusDot(index + delta)
}

// focusDot focuses the row's index-th dot (one-based), clamped to its last
// dot; zero or less focuses the row.
func (r Region) focusDot(index int) Region {
	row, ok := r.nav.Selected()
	if !ok || index <= 0 {
		r.dots = nil
		return r
	}
	dots, ok := r.RowDots()
	all := dots.Dots()
	if !ok || len(all) == 0 {
		r.dots = nil
		return r
	}
	index = min(index, len(all))
	dot := all[index-1]
	focused, err := loadDotRecord(row, dot.Ref)
	if err != nil {
		return r
	}
	r.dots = &dotFocusState{row: row.Ref(), index: index, count: len(all), focused: focused}
	return r
}

// focusRowDot selects the row with ref (its string form) and focuses its
// index-th dot, as a click on that dot does.
func (r Region) focusRowDot(ref string, index int) Region {
	for i, rec := range r.nav.VisibleItems().Items() {
		if rec.Ref().String() == ref {
			r.nav = r.nav.atIndex(i)
			return r.focusDot(index)
		}
	}
	return r
}

func loadDotRecord(row Record, ref Ref) (Record, error) {
	if ref == row.Ref() || row.Reader() == nil {
		return row, nil
	}
	rec, err := row.Reader().Load(ref)
	if err != nil {
		return Record{}, err
	}
	return rec.WithReader(row.Reader()), nil
}

// dotFacts tells bindings whether a dot is focused and where.
func (r Region) dotFacts() Map {
	if !r.HasViewTrait(ViewTraitDotRows) {
		return nil
	}
	state, focused := r.activeDot()
	index, count := 0, 0
	if focused {
		index, count = state.index, state.count
	}
	return Map{"dotFocused": focused, "dotIndex": index, "dotCount": count}
}

func (r Region) dotCapabilities() []Capability {
	if !r.HasViewTrait(ViewTraitDotRows) {
		return nil
	}
	return []Capability{
		r.collectionCapability("dots.next", "focus next dot", func(cur Region, args Args) Region {
			return cur.stepDot(args.Int("count", 1))
		}),
		r.collectionCapability("dots.prev", "focus previous dot", func(cur Region, args Args) Region {
			return cur.stepDot(-args.Int("count", 1))
		}),
		r.collectionCapability("dots.row", "focus the row", func(cur Region, _ Args) Region {
			return cur.focusDot(0)
		}),
		r.collectionCapability("dots.focus", "focus a row's dot", func(cur Region, args Args) Region {
			return cur.focusRowDot(args.String("row", ""), args.Int("index", 0))
		}),
	}
}

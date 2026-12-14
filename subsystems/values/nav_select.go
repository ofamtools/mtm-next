package values

import (
	"maps"
	"slices"
)

// WithChecked marks the given record references as checked, replacing any
// previous selection.
func (n Nav) WithChecked(refs ...Ref) Nav {
	checked := make(map[Ref]bool, len(refs))
	for _, ref := range refs {
		if !ref.IsZero() {
			checked[ref] = true
		}
	}
	if !maps.Equal(n.checked, checked) {
		n.edgeArmed = ""
	}
	n.checked = checked
	return n
}

// IsChecked reports whether ref is currently checked in this collection.
func (n Nav) IsChecked(ref Ref) bool {
	return n.checked[ref]
}

// CheckedRefs returns the checked references in source item order.
func (n Nav) CheckedRefs() []Ref {
	return checkedRefsIn(n.items, n.checked)
}

// VisibleCheckedRefs returns the checked references currently in the visible set
// in table display order.
func (n Nav) VisibleCheckedRefs() []Ref {
	return checkedRefsIn(n.visible, n.checked)
}

func checkedRefsIn(set RecordSet, checked map[Ref]bool) []Ref {
	if len(checked) == 0 {
		return nil
	}
	var out []Ref
	seen := make(map[Ref]bool, len(checked))
	for _, rec := range set.Items() {
		ref := rec.Ref()
		if checked[ref] && !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out
}

// ToggleChecked flips the checked state of the currently selected record.
func (n Nav) ToggleChecked() Nav {
	rec, ok := n.Selected()
	if !ok || rec.Ref().IsZero() {
		return n
	}
	next := maps.Clone(n.checked)
	if next == nil {
		next = make(map[Ref]bool)
	}
	ref := rec.Ref()
	if next[ref] {
		delete(next, ref)
	} else {
		next[ref] = true
	}
	n.checked = next
	n.edgeArmed = ""
	return n
}

// ToggleAllChecked checks every visible record, or clears all visible records
// when every visible record is already checked.
func (n Nav) ToggleAllChecked() Nav {
	visible := n.visible.Items()
	if len(visible) == 0 {
		return n
	}
	allChecked := true
	for _, rec := range visible {
		if !n.checked[rec.Ref()] {
			allChecked = false
			break
		}
	}
	next := maps.Clone(n.checked)
	if next == nil {
		next = make(map[Ref]bool)
	}
	for _, rec := range visible {
		ref := rec.Ref()
		if ref.IsZero() {
			continue
		}
		if allChecked {
			delete(next, ref)
		} else {
			next[ref] = true
		}
	}
	n.checked = next
	n.edgeArmed = ""
	return n
}

func (r Region) multiSelectCapabilities() []Capability {
	caps := []Capability{
		r.navCapability("collection.toggleSelect", "toggle selection", Nav.ToggleChecked),
		r.navCapability("collection.toggleSelectAll", "toggle all", Nav.ToggleAllChecked),
	}
	if r.mode == "portal-panes" {
		caps = append(caps,
			Capability{
				Name: "portal.applyTargetPanes", Hint: "apply target panes", Owner: r.Ref(),
				Apply: func(rs RunState, _ Args) RunState {
					var checked []Ref
					page, _ := rs.Screen().Top().Page().FocusedLeaf()
					if current, ok := page.RegionByID(r.ID()); ok {
						checked = current.Nav().VisibleCheckedRefs()
					}
					return applyTargetPanes(rs, r.ID(), checked)
				},
			},
			Capability{
				Name: "portal.toggleDeadPanes", Hint: "toggle dead panes", Owner: r.Ref(),
				Apply: r.toggleDeadPanes,
			},
		)
	}
	return caps
}

func (r Region) toggleDeadPanes(rs RunState, args Args) RunState {
	page := rs.Screen().Top().Page()
	settingKey := args.String("setting", "portal.showDeadPanes")
	showDead := false
	if settings := page.Settings(); settings != nil {
		showDead = settings.Bool(settingKey, false)
	}
	next := !showDead
	screen := rs.Screen()
	if ref, saved, ok := persistSetting(page.Reader(), settingKey, next); ok {
		screen = screen.refreshRecord(ref, saved)
	}
	loader := page.Loader()
	if loader == nil {
		return rs.WithScreen(screen)
	}
	updated, ok := screen.Top().Page().updateContainingPage(r.ID(), func(child Page) Page {
		reloaded, err := loader.Open(child.Route())
		if err != nil {
			return child
		}
		reloaded = reloaded.Focus(child.FocusID())
		reloaded.tabSubject, reloaded.tabTitle = child.tabSubject, child.tabTitle
		reloaded.tabViews = child.tabViews
		for _, old := range child.Regions() {
			reloaded = reloaded.UpdateRegion(old.ID(), func(fresh Region) Region {
				return old.refresh(fresh)
			})
		}
		return reloaded
	})
	if ok {
		screen = screen.withTop(updated)
	}
	return rs.WithScreen(screen)
}

// WithCheckedSelection returns a copy of Nav with target refs pre-checked when
// the target list has not been initialized yet.
func (n Nav) WithCheckedSelection(refs []Ref) Nav {
	if n.checked == nil {
		return n.WithChecked(refs...)
	}
	return n
}

func hasSameRefs(a, b []Ref) bool {
	return slices.Equal(a, b)
}

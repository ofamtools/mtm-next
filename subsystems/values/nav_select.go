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
	n.checked = checked
	return n
}

// IsChecked reports whether ref is currently checked in this collection.
func (n Nav) IsChecked(ref Ref) bool {
	return n.checked[ref]
}

// CheckedRefs returns the checked references in source item order.
func (n Nav) CheckedRefs() []Ref {
	if len(n.checked) == 0 {
		return nil
	}
	var out []Ref
	seen := make(map[Ref]bool, len(n.checked))
	for _, rec := range n.items.Items() {
		ref := rec.Ref()
		if n.checked[ref] && !seen[ref] {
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
	return n
}

func (r Region) multiSelectCapabilities() []Capability {
	caps := []Capability{
		r.navCapability("collection.toggleSelect", "toggle selection", Nav.ToggleChecked),
		r.navCapability("collection.toggleSelectAll", "toggle all", Nav.ToggleAllChecked),
	}
	if r.mode == "portal-panes" {
		caps = append(caps, Capability{
			Name: "portal.applyTargetPanes", Hint: "apply target panes", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				var checked []Ref
				page, _ := rs.Screen().Top().Page().FocusedLeaf()
				if current, ok := page.RegionByID(r.ID()); ok {
					checked = current.Nav().CheckedRefs()
				}
				return applyTargetPanes(rs, r.ID(), checked)
			},
		})
	}
	return caps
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

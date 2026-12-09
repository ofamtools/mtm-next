package values

import "maps"

// CardPage returns the 0-based active face/page index for ref (0 = Front).
func (n Nav) CardPage(ref Ref) int {
	if ref.IsZero() || len(n.cardPages) == 0 {
		return 0
	}
	if p := n.cardPages[ref]; p > 0 {
		return p
	}
	return 0
}

// CardPages returns a defensive copy of the per-card face/page map.
func (n Nav) CardPages() map[Ref]int {
	if len(n.cardPages) == 0 {
		return nil
	}
	return maps.Clone(n.cardPages)
}

// WithCardPage returns a copy of Nav with ref set to the 0-based face/page index.
func (n Nav) WithCardPage(ref Ref, page int) Nav {
	if ref.IsZero() {
		return n
	}
	if page < 0 {
		page = 0
	}
	next := maps.Clone(n.cardPages)
	if page == 0 {
		if len(next) == 0 {
			return n
		}
		delete(next, ref)
		if len(next) == 0 {
			next = nil
		}
	} else {
		if next == nil {
			next = make(map[Ref]int, 1)
		}
		next[ref] = page
	}
	n.cardPages = next
	return n
}

// StepCardPage advances ref's card face by delta modulo total (wrapping cleanly).
// Other cards' pages remain completely independent.
func (n Nav) StepCardPage(ref Ref, delta, total int) Nav {
	if ref.IsZero() || total <= 1 {
		return n
	}
	cur := n.CardPage(ref) % total
	next := (cur + delta) % total
	if next < 0 {
		next += total
	}
	return n.WithCardPage(ref, next)
}

// CardExpanded reports whether ref is currently unfolded to show all properties inline.
func (n Nav) CardExpanded(ref Ref) bool {
	return !ref.IsZero() && n.expandedCards[ref]
}

// WithCardExpanded returns a copy of Nav with ref's expanded state set.
func (n Nav) WithCardExpanded(ref Ref, expanded bool) Nav {
	if ref.IsZero() {
		return n
	}
	next := maps.Clone(n.expandedCards)
	if !expanded {
		if len(next) == 0 {
			return n
		}
		delete(next, ref)
		if len(next) == 0 {
			next = nil
		}
	} else {
		if next == nil {
			next = make(map[Ref]bool, 1)
		}
		next[ref] = true
	}
	n.expandedCards = next
	return n
}

// ToggleCardExpanded toggles whether ref is expanded inline without affecting other cards.
func (n Nav) ToggleCardExpanded(ref Ref) Nav {
	return n.WithCardExpanded(ref, !n.CardExpanded(ref))
}

// CardFaceCount returns how many faces/pages rec exposes (Front + Back/declared faces).
// A record with declared faces has 1 (Front) + len(Faces); otherwise 2 (Front + Back)
// whenever it has properties beyond its title.
func CardFaceCount(rec Record) int {
	if pres := rec.Schema().Presentation; pres != nil && len(pres.Card.Faces) > 0 {
		return 1 + len(pres.Card.Faces)
	}
	if len(rec.DetailFields()) > 1 {
		return 2
	}
	return 1
}

// CardPagingEnabled reports whether this Region exposes per-card flip/paging/expand actions.
func (r Region) CardPagingEnabled() bool {
	if r.kind != RegionList && r.kind != RegionNav {
		return false
	}
	return (r.viewKey == "cards" || r.viewKey == "rich") && Args(r.viewParams).Bool("cardPaged", true)
}

func (r Region) cardPageCapabilities() []Capability {
	step := func(delta int) func(Region, Args) Region {
		return func(cur Region, _ Args) Region {
			rec, ok := cur.nav.Selected()
			if !ok {
				return cur
			}
			total := CardFaceCount(rec)
			cur.nav = cur.nav.StepCardPage(rec.Ref(), delta, total)
			return cur
		}
	}
	return []Capability{
		r.collectionCapability("card.flip", "flip card face", step(1)),
		r.collectionCapability("card.nextPage", "next card face", step(1)),
		r.collectionCapability("card.prevPage", "previous card face", step(-1)),
		r.collectionCapability("card.toggleExpand", "expand or collapse card properties", func(cur Region, _ Args) Region {
			rec, ok := cur.nav.Selected()
			if !ok {
				return cur
			}
			cur.nav = cur.nav.ToggleCardExpanded(rec.Ref())
			return cur
		}),
	}
}

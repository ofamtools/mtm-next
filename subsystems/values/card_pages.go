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
	if n.cardScrollRef == ref {
		n.cardScrollRef, n.cardScrollLine = Ref{}, 0
	}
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

// CardScrollLine is the selected card's offset within its details face.
func (n Nav) CardScrollLine(ref Ref) int {
	if n.cardScrollRef == ref {
		return n.cardScrollLine
	}
	return 0
}

func (n Nav) scrollCardDetails(ref Ref, delta int) Nav {
	n.cardScrollLine = max(0, n.CardScrollLine(ref)+delta)
	n.cardScrollRef = ref
	return n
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

// CardFaceCount returns the front plus the declared faces, with a default
// details face for records without a face declaration.
func CardFaceCount(rec Record) int {
	if pres := rec.Schema().Presentation; pres != nil {
		return 1 + max(1, len(pres.Card.Faces))
	}
	return 2
}

// CardPagingEnabled reports whether the active collection view exposes faces.
func (r Region) CardPagingEnabled() bool {
	if (r.kind != RegionList && r.kind != RegionNav) || r.query != nil || r.input != nil {
		return false
	}
	return r.HasViewTrait(ViewTraitCardPaging) && Args(r.viewParams).Bool("cardPaged", true)
}

func (r Region) cardPageCapabilities() []Capability {
	step := func(name, hint string, delta int) Capability {
		cap := r.collectionCapability(name, hint, func(cur Region, _ Args) Region {
			if rec, ok := cur.nav.Selected(); ok {
				cur.nav = cur.nav.StepCardPage(rec.Ref(), delta, CardFaceCount(rec))
			}
			return cur
		})
		apply := cap.Apply
		cap.Apply = func(rs RunState, args Args) RunState {
			settings := rs.Screen().Top().Page().Settings()
			if settings != nil && (!settings.Bool("cards.flipEnabled", true) || !settings.Bool("cards.paged", true)) {
				return rs
			}
			return apply(rs, args)
		}
		return cap
	}
	return []Capability{
		step("card.flip", "flip card face", 1),
		step("card.nextPage", "next card face", 1),
		step("card.prevPage", "previous card face", -1),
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

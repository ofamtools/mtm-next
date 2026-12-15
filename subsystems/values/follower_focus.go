package values

// followerOf returns the first focusable region that follows controller.
func (p Page) followerOf(controller Region) (Region, bool) {
	for _, r := range p.regions {
		if r.Follows() != "" && r.Follows() == controller.ID() && r.Focusable() {
			return r, true
		}
	}
	return Region{}, false
}

// HasFollower reports whether another region on the focused leaf's page
// follows the focused region.
func (p Page) HasFollower() bool {
	leafPage, leaf := p.FocusedLeaf()
	_, ok := leafPage.followerOf(leaf)
	return ok
}

// FocusFollower moves focus from the focused controller region into the
// region that follows it, innermost page first. The page stays where it is.
func (p Page) FocusFollower() (Page, bool) {
	current, ok := p.FocusedRegion()
	if !ok {
		return p, false
	}
	if child, ok := current.InnerTabs().ActivePage(); ok {
		if next, moved := child.FocusFollower(); moved {
			return p.withChildPage(current, next), true
		}
	}
	follower, ok := p.followerOf(current)
	if !ok {
		return p, false
	}
	return p.Focus(follower.ID()), true
}

// focusFollower brings the followers in line with the controller's current
// selection, then focuses the follower.
func (p Page) focusFollower(rs RunState, _ Args) RunState {
	s := rs.Screen()
	next, moved := s.Top().Page().FocusFollower()
	if !moved {
		return rs
	}
	synced, err := next.SyncCollections()
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(s.withTop(synced))
}

// BindingFacts describes the focused region's place among its siblings.
func (p Page) BindingFacts() Map {
	return Map{"hasFollower": p.HasFollower(), "collectionCreatable": p.CollectionCreateKind() != ""}
}

// BindingFactNames advertises the page facts used by binding guards.
func (p Page) BindingFactNames() ([]string, bool) {
	return []string{"hasFollower", "collectionCreatable"}, true
}

// BindingFacts marks keys dispatched inside an overlay layer.
func (l Layer) BindingFacts() Map { return Map{"overlay": l.z > 0} }

package values

// applyCollectionQuery updates the current region and its matching mounted
// scope. A shared scope is declared on both regions in page data.
func (s Screen) applyCollectionQuery(target string, d QueryDraft) Screen {
	var scope string
	screen := s.UpdateRegion(target, func(region Region) Region {
		scope = region.queryScope
		region.nav = region.nav.WithQuery(d)
		return region
	})
	if scope == "" {
		return screen
	}
	page := screen.Top().Page()
	return screen.withTop(page.shareQuery(target, scope, d))
}

func (p Page) shareQuery(target, scope string, d QueryDraft) Page {
	for _, r := range p.regions {
		if r.ID() != target && r.queryScope == scope {
			p = p.UpdateRegion(r.ID(), func(region Region) Region {
				region.nav = region.nav.WithQuery(d)
				return region
			})
		}
		if child, ok := r.InnerTabs().ActivePage(); ok {
			p = p.withChildPage(r, child.shareQuery(target, scope, d))
		}
	}
	return p
}

// The scope follower retains the shared controls when a sibling tab changes
// routes. Each destination retains its own inline search and cursor.
func (p Page) syncScopedQuery(host Region, child Page) Page {
	for _, source := range p.regions {
		if source.source.ScopeFrom != host.ID() || source.queryScope == "" {
			continue
		}
		child = child.shareQuery(source.ID(), source.queryScope, source.nav.committedQuery())
	}
	return child
}

func (n Nav) committedQuery() QueryDraft {
	return QueryDraft{sections: len(n.groupSources) > 0, hidden: n.HiddenSections(), sort: n.SortRules(),
		groups: n.GroupFields(), rules: n.filter.Rules()}
}

func (r Region) clearCollectionFilter(rs RunState, _ Args) RunState {
	screen := rs.Screen().UpdateRegion(r.ID(), func(region Region) Region {
		region.nav = region.nav.ClearFilter()
		return region
	})
	if r.queryScope != "" {
		draft := r.nav.committedQuery()
		draft.rules = nil
		screen = screen.withTop(screen.Top().Page().shareQuery(r.ID(), r.queryScope, draft))
	}
	return rs.WithScreen(screen)
}

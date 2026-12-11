package values

import "strings"

// applyCollectionQuery updates the current region and its matching mounted
// scope. A shared scope is declared on both regions in page data.
func (s Screen) applyCollectionQuery(target string, d QueryDraft) Screen {
	return s.applyQuery(target, func(nav Nav) Nav { return nav.WithQuery(d) })
}

func (s Screen) applyQuery(target string, update func(Nav) Nav) Screen {
	var scope string
	screen := s.UpdateRegion(target, func(region Region) Region {
		scope = region.queryScope
		region.nav = update(region.nav)
		return region
	})
	if scope == "" {
		return screen
	}
	page := screen.Top().Page()
	return screen.withTop(page.shareQuery(target, scope, update))
}

func (p Page) shareQuery(target, scope string, update func(Nav) Nav) Page {
	for _, r := range p.regions {
		if r.ID() != target && r.queryScope == scope {
			p = p.UpdateRegion(r.ID(), func(region Region) Region {
				region.nav = update(region.nav)
				return region
			})
		}
		if child, ok := r.InnerTabs().ActivePage(); ok {
			p = p.withChildPage(r, child.shareQuery(target, scope, update))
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
		draft := source.nav.committedQuery()
		child = child.shareQuery(source.ID(), source.queryScope, func(nav Nav) Nav { return nav.WithQuery(draft) })
	}
	return child
}

func (n Nav) committedQuery() QueryDraft {
	if n.HasSections() {
		return QueryDraft{sections: true, hidden: n.HiddenSections(), sort: n.SortRules(),
			groups: n.GroupFields(), rules: n.filter.Rules()}
	}
	return QueryDraft{hidden: n.HiddenColumns(), shown: n.ShownColumns(), sort: n.SortRules(),
		groups: n.GroupFields(), rules: n.filter.Rules()}
}

// QuerySummary returns the live, human-readable summary for mode.
func (n Nav) QuerySummary(mode QueryMode) string {
	if mode == QueryShow {
		if n.HasSections() {
			if len(n.hiddenSections) == 0 {
				return ""
			}
			return strings.Join(n.hiddenSections, ", ") + " hidden"
		}
		var parts []string
		if len(n.shownColumns) > 0 {
			parts = append(parts, "+"+strings.Join(n.shownColumns, ", +"))
		}
		if len(n.hiddenColumns) > 0 {
			parts = append(parts, strings.Join(n.hiddenColumns, ", ")+" hidden")
		}
		return strings.Join(parts, ", ")
	}
	summary := n.committedQuery().Summary(mode)
	if mode != QueryFilter {
		return summary
	}
	var parts []string
	if summary != "" {
		parts = append(parts, summary)
		if q := strings.TrimSpace(n.filter.Query); q != "" {
			parts = append(parts, q)
		}
		return strings.Join(parts, ", ")
	}
	if preds := n.FilterPredicates(); len(preds) > 0 {
		for _, p := range preds {
			parts = append(parts, formatFilterPredicate(p))
		}
		return strings.Join(parts, ", ")
	}
	return strings.TrimSpace(n.filter.Query)
}

func formatFilterPredicate(p PropertyPredicate) string {
	switch p.Op {
	case "neq":
		return p.Field + "!=" + p.Value
	case "empty":
		return p.Field + "=empty"
	case "nonempty":
		return p.Field + "=non-empty"
	default:
		return p.Field + "=" + p.Value
	}
}

func (r Region) clearCollectionFilter(rs RunState, _ Args) RunState {
	return rs.WithScreen(rs.Screen().applyQuery(r.ID(), Nav.ClearFilter))
}

func (r Region) clearCollectionQuery(rs RunState, _ Args) RunState {
	return rs.WithScreen(rs.Screen().applyQuery(r.ID(), Nav.ClearQuery))
}

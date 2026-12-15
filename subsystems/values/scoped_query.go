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
			groups: n.GroupFields(), groupCollapsed: n.GroupCollapsed(), rules: n.filter.Rules(), sharePresets: true, presetIDs: n.ActivePresets(), presetSelection: n.presetSelection}
	}
	return QueryDraft{hidden: n.HiddenColumns(), shown: n.ShownColumns(), sort: n.SortRules(),
		groups: n.GroupFields(), groupCollapsed: n.GroupCollapsed(), rules: n.filter.Rules(), sharePresets: true, presetIDs: n.ActivePresets(), presetSelection: n.presetSelection}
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
	draft := n.committedQuery()
	if mode != QueryFilter {
		return draft.Summary(mode)
	}
	draft.rules = n.Filter().Rules()
	summary := draft.Summary(mode)
	var parts []string
	if summary != "" {
		parts = append(parts, summary)
		fields := n.filterFields()
		predicates, terms := n.filter.parse(fields)
		var inline []string
		hasRichInline := false
		for i, p := range predicates {
			p = p.normalizedOperator()
			if i < len(n.filter.predicates) {
				if p.richOperator() {
					parts = append(parts, FormatFilterPredicate(p))
				}
				continue
			}
			hasRichInline = hasRichInline || p.richOperator()
			inline = append(inline, FormatFilterPredicate(p))
		}
		if hasRichInline {
			parts = append(parts, inline...)
			parts = append(parts, terms...)
		} else if q := strings.TrimSpace(n.filter.Query); q != "" {
			parts = append(parts, q)
		}
		for _, filter := range n.filter.all {
			for _, p := range filter.PropertyPredicates(fields) {
				if p.richOperator() {
					parts = append(parts, FormatFilterPredicate(p))
				}
			}
		}
		return strings.Join(parts, ", ")
	}
	if preds := n.FilterPredicates(); len(preds) > 0 {
		for _, p := range preds {
			parts = append(parts, FormatFilterPredicate(p))
		}
		return strings.Join(parts, ", ")
	}
	return strings.TrimSpace(n.filter.Query)
}

// FormatFilterPredicate gives collection headers and chips a common label.
func FormatFilterPredicate(p PropertyPredicate) string {
	p = p.normalizedOperator()
	switch p.Op {
	case "neq", "gt", "gte", "lt", "lte":
		return p.Field + p.operator().label + p.Value
	case "between":
		return p.Field + " " + p.Value
	case "not_between", "like", "not_like":
		return p.Field + " " + p.operator().label + " " + p.Value
	case "in", "not_in":
		members := filterSet(p.Value)
		for i, member := range members {
			if member == "" {
				members[i] = `""`
			}
		}
		return p.Field + " " + p.operator().label + " (" + strings.Join(members, ",") + ")"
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

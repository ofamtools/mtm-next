package values

import (
	"fmt"
	"maps"
	"slices"
)

// WithQueryDefaults initializes the editable rules and records what a reset restores.
func (n Nav) WithQueryDefaults(rules []FilterRule, order []SortRule, groups []string) Nav {
	n.defaultRules = (FilterSpec{}).WithRules(rules).rules
	n.defaultSort, n.defaultGroups = slices.Clone(order), slices.Clone(groups)
	return n.ClearQuery()
}

func (n Nav) defaultFilter() FilterSpec { return (FilterSpec{}).WithRules(n.defaultRules) }

// ClearFilter clears text and restores the collection's filter rules.
func (n Nav) ClearFilter() Nav {
	changed := !slices.Equal(n.activePresets, n.defaultPresets)
	n.activePresets, n.presetSelection = n.defaultPresets, false
	return n.withFilter(n.defaultFilter(), changed)
}

// ToggleDefaultFilter drops the rules the collection starts with, such as the
// active-records rule, or restores them. The typed text stays.
func (n Nav) ToggleDefaultFilter() Nav {
	rules := n.filter.Rules()
	oldPresets := n.activePresets
	for _, link := range n.presetLinks {
		if slices.Contains(oldPresets, link.id) {
			n.activePresets = slices.DeleteFunc(slices.Clone(n.activePresets), func(id string) bool { return id == link.id })
		} else {
			n.activePresets = append(slices.Clone(n.activePresets), link.id)
		}
	}
	changed := !slices.Equal(oldPresets, n.activePresets)
	n.presetSelection = n.presetSelection || changed
	isDefault := func(rule FilterRule) bool {
		return slices.ContainsFunc(n.defaultRules, func(start FilterRule) bool { return start.Field == rule.Field })
	}
	others := slices.DeleteFunc(slices.Clone(rules), isDefault)
	if len(others) == len(rules) {
		others = append(slices.Clone(n.defaultRules), others...)
	}
	return n.withFilter(n.filter.WithRules(others), changed)
}

// ClearQuery restores the collection's filters, sort, grouping and visibility.
func (n Nav) ClearQuery() Nav {
	d := QueryDraft{
		sections:        n.sections,
		rules:           n.defaultRules,
		sort:            n.defaultSort,
		groups:          n.defaultGroups,
		groupCollapsed:  n.defaultGroupCollapsed,
		resetFilter:     true,
		editPresetLinks: true,
	}
	return n.withQuery(d, FilterSpec{})
}

// EqualRule is a filter badge with one checked equality option.
func EqualRule(field, value string) FilterRule {
	p := PropertyPredicate{Op: "eq", Value: value}
	if value == "" {
		p.Op = "empty"
	}
	return FilterRule{Field: field, Alternatives: []PropertyPredicate{p}}
}

// OnlyEqualRule reports whether the entire filter is one equality rule.
func (f FilterSpec) OnlyEqualRule(field, value string) bool {
	if f.Query != "" || len(f.predicates) != 0 || len(f.all) != 0 || len(f.rules) != 1 {
		return false
	}
	rule := f.rules[0]
	return rule.Field == field && len(rule.Alternatives) == 1 &&
		rule.Alternatives[0].Op == "eq" && rule.Alternatives[0].Value == value
}

// collectionQuery reads the immutable source scope with the current editable
// filter and ordering. Configured sections can project that result into groups.
type collectionQuery struct {
	base        QuerySpec
	loaded      *queryRevision
	kinds       []string
	resultKinds []string
	read        func(QuerySpec) (RecordSet, error)
	groups      func(RecordSet, FilterSpec) ([]Group, error)
}

func (q collectionQuery) load(filter FilterSpec, order []SortRule, page *Pagination) (RecordSet, error) {
	spec := withCollectionFilter(q.base, filter)
	if len(order) == 1 {
		spec.SortBy, spec.Desc = order[0].Field, order[0].Desc
	} else {
		spec.Sort = order
	}
	spec.Page = page
	return q.read(spec)
}

func withCollectionFilter(spec QuerySpec, filter FilterSpec) QuerySpec {
	filter = filter.withoutEmptyRules()
	if spec.Filter != nil {
		filter = spec.Filter.And(filter)
	}
	if filter.Active() {
		spec.Filter = &filter
	}
	spec.IncludeArchived = !filter.OnlyEqualRule("archiveStatus", "active")
	return spec
}

func queryDefaults(spec QuerySpec, declaredWhere Map, listingFields ...string) (base QuerySpec, rules []FilterRule, order []SortRule) {
	base = spec
	base.Where = maps.Clone(spec.Where)
	if _, explicit := spec.Where["archiveStatus"]; !explicit && !spec.IncludeArchived {
		rules = append(rules, EqualRule("archiveStatus", "active"))
	}
	fields := slices.Sorted(maps.Keys(declaredWhere))
	if _, explicit := spec.Where["archiveStatus"]; explicit && !slices.Contains(fields, "archiveStatus") {
		fields = append(fields, "archiveStatus")
	}
	for _, field := range fields {
		if slices.Contains(listingFields, field) {
			continue
		}
		switch v := spec.Where[field].(type) {
		case string, bool, int, int64, float64, Ref:
			rules = append(rules, EqualRule(field, fmt.Sprint(v)))
			delete(base.Where, field)
		}
	}
	order = slices.Clone(spec.Sort)
	if spec.SortBy != "" && !slices.ContainsFunc(order, func(rule SortRule) bool { return rule.Field == spec.SortBy }) {
		order = append(order, SortRule{Field: spec.SortBy, Desc: spec.Desc})
	}
	base.IncludeArchived, base.SortBy, base.Sort, base.Desc = true, "", nil, false
	return base, rules, order
}

// QueryGroupFields resolves the collection's configured default grouping.
func (s SourceConfig) QueryGroupFields(route Route) []string {
	field := Args(route.Params).String(s.GroupByParam, s.GroupBy)
	if field == "" {
		return nil
	}
	return []string{field}
}

// NewQueryNav reads a configured collection and keeps the wider source
// available when its default rules are edited.
func (s SourceConfig) NewQueryNav(title string, spec QuerySpec, route Route, reader GraphReader, read func(QuerySpec) (RecordSet, error), settings ...SettingsReader) (Nav, error) {
	listingFields := slices.Clone(QueryListingFields(reader, spec.Kind))
	if spec.Kind == "" {
		for _, kind := range s.Kinds {
			listingFields = append(listingFields, QueryListingFields(reader, kind)...)
		}
	}
	base, rules, order := queryDefaults(spec, s.Where, listingFields...)
	query := &collectionQuery{base: base, kinds: s.queryKinds(base), read: read, resultKinds: s.queryKinds(base)}
	if query.kinds != nil && QueryChangeSource(reader) != nil {
		loaded := readQueryRevision(reader, reader.Rev())
		query.loaded = &loaded
	}
	if len(s.Groups) > 0 {
		query.groups = func(set RecordSet, filter FilterSpec) ([]Group, error) {
			source := s
			source.Groups = slices.Clone(s.Groups)
			for i := range source.Groups {
				group := &source.Groups[i]
				if group.Query != nil {
					spec := withCollectionFilter(*group.Query, filter)
					group.Query = &spec
				}
			}
			return source.ConfiguredGroups(set, route, reader, settings...)
		}
	}
	n := NewNav(title, RecordSet{}).WithQueryDefaults(rules, order, s.QueryGroupFields(route))
	if s.GroupCollapsed {
		n = n.WithDefaultGroupCollapsed(true)
	}
	n.collectionQuery = query
	return n.loadCollectionQuery(n.filter, spec.Page)
}

func (n Nav) loadCollectionQuery(filter FilterSpec, page *Pagination) (Nav, error) {
	order := n.sortRules
	if page != nil && !slices.Equal(n.groupFields, n.defaultGroups) {
		order = n.pageOrder()
	}
	effective := n.effectiveFilter(filter)
	sourceFilter := effective
	if n.rooted() {
		sourceFilter = FilterSpec{} // projectItems filters after subtree selection
	}
	set, err := n.collectionQuery.load(sourceFilter, order, page)
	if err != nil {
		return n, err
	}
	if groups := n.collectionQuery.groups; groups != nil {
		configured, err := groups(set, effective)
		if err != nil {
			return n, err
		}
		n.groups, n.groupSources = configured, configured
		set = flattenGroups(configured).WithFields(set.AllFields())
	}
	n.items, n.filter = set, filter
	n = n.updateMountedFields()
	n.window.Cursor, n.window.Offset = 0, 0
	if n.outline != nil {
		n = n.withOutlineRecords(*n.outline)
	}
	return n.rebuild(), nil
}

// readFilterSource includes independent configured sections in the facet scope.
func (q collectionQuery) readFilterSource(filter FilterSpec) (RecordSet, error) {
	set, err := q.load(filter, nil, nil)
	if err != nil || q.groups == nil {
		return set, err
	}
	groups, err := q.groups(set, filter)
	if err != nil {
		return RecordSet{}, err
	}
	return flattenGroups(groups).WithFields(set.AllFields()), nil
}

// withQueryResultDefaults attaches the query scope of an already loaded page.
func (n Nav) withQueryResultDefaults() Nav {
	if n.items.query == nil || n.items.reader == nil {
		return n
	}
	base, rules, order := queryDefaults(*n.items.query, nil)
	n.defaultRules, n.defaultSort = rules, order
	n.filter, n.sortRules = n.defaultFilter(), n.defaultSort
	n.queryOrder = len(order) > 0
	n.collectionQuery = &collectionQuery{base: base, kinds: (SourceConfig{}).queryKinds(base), read: n.items.reader.Query}
	n.querySource = nil
	return n.updateMountedFields()
}

// queryDraftFields keeps rule fields actionable when the source has no
// matching records from which to discover them.
func (n Nav) queryDraftFields(fields []Field) []Field {
	seen := make(map[string]bool, len(fields))
	fields = slices.DeleteFunc(fields, func(field Field) bool {
		duplicate := seen[field.Name]
		seen[field.Name] = true
		return duplicate
	})
	addField := func(name string) {
		if !seen[name] {
			fields = append(fields, Record{}.Field(name))
			seen[name] = true
		}
	}
	for _, rules := range [][]FilterRule{n.withLinkedRules(n.defaultRules, n.defaultPresets), n.Filter().rules} {
		for _, rule := range rules {
			addField(rule.Field)
		}
	}
	for _, sorts := range [][]SortRule{n.defaultSort, n.sortRules} {
		for _, sort := range sorts {
			addField(sort.Field)
		}
	}
	for _, groups := range [][]string{n.defaultGroups, n.groupFields} {
		for _, group := range groups {
			_, field := ParseGroupExpr(group)
			addField(field)
		}
	}
	return fields
}

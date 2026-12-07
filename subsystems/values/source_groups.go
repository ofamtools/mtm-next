package values

import "fmt"

// ConfiguredGroups assembles labelled groups over the set and independently
// configured collections. Related sources provide their current subject as
// the route ref so relative items can use that subject.
func (s SourceConfig) ConfiguredGroups(set RecordSet, route Route, reader GraphReader) ([]Group, error) {
	var groups []Group
	for _, spec := range s.Groups {
		rows, err := s.groupRows(spec, set, route, reader)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", spec.Label, err)
		}
		if spec.Recent != "" {
			rows = rows.SortBy(spec.Recent, true)
		}
		if spec.GroupBy != "" {
			for _, group := range rows.GroupBy(spec.GroupBy) {
				group.tone = spec.Tone
				groups = append(groups, group.Rename(spec.Label+" · "+group.Label))
			}
		} else if !rows.Empty() || s.From != SourceRelated || s.Sections != nil {
			group := NewGroup(spec.Label, rows)
			group.tone = spec.Tone
			groups = append(groups, group)
		}
	}
	return groups, nil
}

func (s SourceConfig) groupRows(spec GroupConfig, set RecordSet, route Route, reader GraphReader) (RecordSet, error) {
	source := set
	if spec.SubjectOnly {
		source = set.window(0, 1)
	}
	rows, err := spec.rows(source, route, reader)
	if err != nil {
		return RecordSet{}, err
	}
	if s.From == SourceRelated {
		rows = s.Refine(rows)
	}
	if spec.ScopeProperty != "" && route.Ref != nil {
		rows = rows.Where(spec.ScopeProperty, *route.Ref)
	}
	return rows, nil
}

// HasRelatedRecords reports whether subject has any related records in this
// source's configured relation groups or target kind.
func (s SourceConfig) HasRelatedRecords(subject Record, route Route, reader GraphReader) bool {
	if reader == nil || subject.Ref().IsZero() {
		return false
	}
	set := NewRecordSet(s.scopeRecords(subject, reader), reader)
	if len(s.Groups) > 0 {
		ref := subject.Ref()
		route.Ref = &ref
		for _, spec := range s.Groups {
			if len(spec.Related) == 0 {
				continue
			}
			rows, err := s.groupRows(spec, set, route, reader)
			if err == nil && !rows.Empty() {
				return true
			}
		}
		return false
	}
	if s.Kind == "" {
		return false
	}
	related, err := reader.Related(subject.Ref(), s.Kind)
	return err == nil && len(related) > 0
}

func (g GroupConfig) rows(set RecordSet, route Route, reader GraphReader) (RecordSet, error) {
	var err error
	switch {
	case g.Query != nil:
		set, err = reader.Query(*g.Query)
	case len(g.Items) != 0:
		set = NewRecordSet(g.routeItems(route), reader)
	case len(g.Related) != 0:
		set = set.Related(g.Related...)
	}
	return refineWhere(set, g.Where), err
}

func (g GroupConfig) routeItems(route Route) []Record {
	items := make([]Record, 0, len(g.Items))
	for i, item := range g.Items {
		target := item.Route
		if item.ScopeRef {
			if route.Ref == nil || route.Ref.IsZero() {
				continue
			}
			target.Ref = route.Ref
		}
		id := item.ID
		if id == "" {
			id = fmt.Sprint(i + 1)
		}
		ref := Ref{Kind: item.Kind, ID: route.Key() + "/" + g.Label + "/" + id}
		props := Map{"title": item.Title, "route": target, "tone": item.Tone, "gapBefore": item.GapBefore, "depthControl": item.DepthControl, "initialFocus": item.InitialFocus}
		if item.Action != nil {
			props["action"] = *item.Action
		}
		items = append(items, NewRecord(ref, Schema{}, props, nil, nil).WithDefaultRoute(target))
	}
	return items
}

// RelatedNav builds the collection around a subject and any declared reference
// fields. Pagination and filtering operate on the complete scoped set.
func (s SourceConfig) RelatedNav(title string, subject Record, route Route, reader GraphReader) (Nav, error) {
	set := NewRecordSet(s.scopeRecords(subject, reader), reader)
	if len(s.Groups) > 0 {
		ref := subject.Ref()
		route.Ref = &ref
		groups, err := s.ConfiguredGroups(set, route, reader)
		nav := s.sectionNav(NewGroupedNav(title, groups...), route).withRelationCounts(s.RelationCounts)
		if ref.IsZero() && s.Seed != nil {
			seed, queryErr := reader.Query(*s.Seed)
			if queryErr != nil {
				return Nav{}, queryErr
			}
			nav.items = seed
		}
		return nav, err
	}

	var rows RecordSet
	if !subject.Ref().IsZero() && len(s.ScopeFields) == 0 {
		related, err := reader.Related(subject.Ref(), s.Kind)
		if err != nil {
			return Nav{}, err
		}
		rows = NewRecordSet(related, reader)
	} else {
		rows = set.Related(s.Kind)
	}
	rows = s.Refine(rows)
	if s.PageSize > 0 {
		var err error
		rows, err = rows.Page(1, s.PageSize)
		if err != nil {
			return Nav{}, err
		}
	}
	nav := NewNav(title, rows)
	if s.QueryFilter {
		nav = nav.WithQueryFilter()
	}
	return nav, nil
}

func (s SourceConfig) scopeRecords(subject Record, reader GraphReader) []Record {
	if subject.Ref().IsZero() {
		return nil
	}
	records := []Record{subject}
	seen := map[Ref]bool{subject.Ref(): true}
	for i := 0; i < len(records); i++ {
		for _, name := range s.ScopeFields {
			ref, ok := records[i].Field(name).AsRef()
			if !ok || seen[ref] {
				continue
			}
			seen[ref] = true
			related, err := reader.Load(ref)
			if err == nil {
				records = append(records, related)
			}
		}
	}
	return records
}

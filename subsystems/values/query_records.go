package values

// SelectRecords applies the ordinary query vocabulary to a peer's in-memory rows.
func (q QuerySpec) SelectRecords(rows []Record, reader GraphReader) RecordSet {
	var included []Record
	for _, rec := range rows {
		if (q.Kind == "" || rec.Kind() == q.Kind) && (q.IncludeArchived || rec.Field("archiveStatus").DisplayText() != "archived") {
			included = append(included, rec)
		}
	}
	set := NewRecordSet(included, reader)
	if q.Query != "" {
		set = set.Filter(FilterSpec{Query: q.Query})
	}
	if q.Filter != nil {
		set = set.Filter(*q.Filter)
	}
	for field, value := range q.Where {
		set = set.Where(field, value)
	}
	if len(q.Sort) > 0 {
		set = set.OrderBy(q.Sort)
	} else if q.SortBy != "" {
		set = set.SortBy(q.SortBy, q.Desc)
	}
	if len(q.Hops) > 0 {
		set = set.Related(q.Hops...)
	}
	items := set.Limit(q.Limit).Items()
	if q.Page == nil {
		return NewQueriedRecordSet(items, reader, q)
	}
	start := min(q.Page.Offset(), len(items))
	end := min(start+q.Page.MaxSize(), len(items))
	return NewPagedRecordSet(items[start:end], reader, q, *q.Page, len(items))
}

// WithReader keeps pagination and provenance while enabling cross-peer references.
func (s RecordSet) WithReader(reader GraphReader) RecordSet {
	s.reader = reader
	s.items = s.Items()
	for i, record := range s.items {
		s.items[i] = record.WithReader(reader)
	}
	return s
}

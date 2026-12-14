package values

import "slices"

// relatedScopeGraph visits the declared kinds from broader to narrower scope.
// Within a kind it follows child links. This keeps an owner's other records
// out of a narrower scope even when the narrowed record refers to that owner.
func relatedScopeGraph(set RecordSet, kinds, parentFields []string) (RecordSet, error) {
	reader := set.reader
	rows := set.Items()
	seen := make(map[Ref]bool, len(rows))
	for _, rec := range rows {
		seen[rec.Ref()] = true
	}
	for i := 0; i < len(rows); i++ {
		rec := rows[i]
		level := slices.Index(kinds, rec.Kind())
		if level < 0 {
			continue
		}
		for _, kind := range kinds[level:] {
			related, err := reader.Related(rec.Ref(), kind)
			if err != nil {
				return RecordSet{}, err
			}
			for _, next := range related {
				if next.Kind() != kind || seen[next.Ref()] {
					continue
				}
				if next.Kind() == rec.Kind() {
					child, err := isScopeChild(rec.Ref(), next, parentFields, reader)
					if err != nil {
						return RecordSet{}, err
					}
					if !child {
						continue
					}
				}
				seen[next.Ref()] = true
				rows = append(rows, next)
			}
		}
	}
	return NewRecordSet(rows, reader), nil
}

func isScopeChild(parent Ref, child Record, parentFields []string, reader GraphReader) (bool, error) {
	for _, field := range parentFields {
		if ref, ok := child.Field(field).AsRef(); ok && ref == parent {
			return true, nil
		}
	}
	relations, err := child.WithReader(reader).Relations()
	if err != nil {
		return false, err
	}
	for _, rel := range relations {
		if rel.Direction == "outgoing" && rel.Target == parent && slices.Contains(parentFields, rel.Kind) {
			return true, nil
		}
	}
	return false, nil
}

// scopeRecords includes the anchors themselves and their direct links to the
// requested kind. Direct links supply rows without expanding the scope.
func (s RecordSet) scopeRecords(kind string) (RecordSet, error) {
	var rows []Record
	seen := map[Ref]bool{}
	add := func(rec Record) {
		if rec.Kind() == kind && !seen[rec.Ref()] {
			seen[rec.Ref()] = true
			rows = append(rows, rec)
		}
	}
	for _, rec := range s.Items() {
		add(rec)
		related, err := s.reader.Related(rec.Ref(), kind)
		if err != nil {
			return RecordSet{}, err
		}
		for _, next := range related {
			add(next)
		}
	}
	return NewRecordSet(rows, s.reader), nil
}

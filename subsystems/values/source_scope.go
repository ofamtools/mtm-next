package values

// scopeChain walks from subject through the first set scopeFields property
// of each record: a sub-task, its parent tasks, then their project.
func (s SourceConfig) scopeChain(subject Record, reader GraphReader) []Record {
	chain := []Record{subject}
	seen := map[Ref]bool{subject.Ref(): true}
	for current := subject; ; {
		next, ok := s.scopeParent(current, reader, seen)
		if !ok {
			return chain
		}
		seen[next.Ref()] = true
		chain = append(chain, next)
		current = next
	}
}

func (s SourceConfig) scopeParent(rec Record, reader GraphReader, seen map[Ref]bool) (Record, bool) {
	for _, field := range s.ScopeFields {
		ref, ok := rec.Field(field).AsRef()
		if !ok || ref.IsZero() || seen[ref] {
			continue
		}
		if parent, err := reader.Load(ref); err == nil {
			return parent, true
		}
	}
	return Record{}, false
}

// closestRelated is the source kind's records related to the nearest record
// on subject's scope chain that has any.
func (s SourceConfig) closestRelated(subject Record, reader GraphReader) []Record {
	for _, rec := range s.scopeChain(subject, reader) {
		if related, err := reader.Related(rec.Ref(), s.Kind); err == nil && len(related) > 0 {
			return related
		}
	}
	return nil
}

// RollUpRoots replaces each row by its root through RootField, in first-seen
// order without duplicates. Without RootField, or with RootSetting off, the
// rows are unchanged.
func (s SourceConfig) RollUpRoots(rows RecordSet, reader GraphReader, settings SettingsReader) RecordSet {
	if s.RootField == "" || reader == nil || (s.RootSetting != "" && settings != nil && !settings.Bool(s.RootSetting, true)) {
		return rows
	}
	var out []Record
	seen := map[Ref]bool{}
	for _, rec := range rows.Items() {
		root := s.rootOf(rec, reader)
		if !seen[root.Ref()] {
			seen[root.Ref()] = true
			out = append(out, root)
		}
	}
	return NewRecordSet(out, reader)
}

func (s SourceConfig) rootOf(rec Record, reader GraphReader) Record {
	visited := map[Ref]bool{rec.Ref(): true}
	for {
		ref, ok := rec.Field(s.RootField).AsRef()
		if !ok || ref.IsZero() || visited[ref] {
			return rec
		}
		parent, err := reader.Load(ref)
		if err != nil {
			return rec
		}
		visited[ref] = true
		rec = parent
	}
}

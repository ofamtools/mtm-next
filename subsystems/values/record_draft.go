package values

// Draft returns a transient record with changes over the current properties.
// It does not call the writer; the original record and persisted data are unchanged.
func (r Record) Draft(changes Map) Record {
	fields := r.Raw()
	for key, value := range changes {
		if ref, ok := value.(Ref); ok {
			if field, declared := r.Schema().FieldDef(key); declared {
				value = field.RefText(ref)
			}
		}
		fields[key] = value
	}
	return NewRecord(r.Ref(), r.Schema(), fields, r.reader, r.writer)
}

// DraftRecord projects a form's active inline value into its ordinary record.
// Invalid intermediate input is returned as an error without changing storage.
func (r Region) DraftRecord() (Record, error) {
	root, ok := r.Selected()
	if !ok {
		return Record{}, nil
	}
	rec, _ := r.ActiveDetailRecord()
	input, editing := r.Input()
	fields := r.containerFields(rec)
	if !editing || input.InlinePlacement() != "replace" || r.FormField() >= len(fields) || len(fields) == 0 {
		return root, nil
	}
	field := fields[r.FormField()]
	value, err := field.ParseText(input.Value())
	if err != nil {
		return root, err
	}
	steps := r.activeContainerPath()
	if len(steps) == 0 {
		return rec.Draft(Map{field.Name: value}), nil
	}
	steps = append(steps, containerStep{Key: field.Name, Field: field})
	top := steps[0]
	updated, err := updateContainerAt(deepCopyValue(root.Raw()[top.Key]), top.Field, steps[1:], func(any, Field) (any, error) { return value, nil })
	if err != nil {
		return root, err
	}
	return root.Draft(Map{top.Key: updated}), nil
}

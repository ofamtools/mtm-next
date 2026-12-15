package values

import "reflect"

// IsEmptyValue reports whether a field has a value for live property filters.
func (f Field) IsEmptyValue() bool { return isEmptyFieldValue(f.Value) }

func isEmptyFieldValue(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case string:
		return value == ""
	case Ref:
		return value.IsZero()
	}
	switch v := reflect.ValueOf(value); v.Kind() {
	case reflect.Map, reflect.Slice:
		return v.Len() == 0
	}
	return false
}

// VisibleDetailFieldIndex keeps a canonical property focus when it passes the
// live filter, or chooses the first visible property while the filter is active.
func VisibleDetailFieldIndex(fields []Field, active int, hideEmpty bool) int {
	if !hideEmpty {
		return max(0, active)
	}
	if active >= 0 && active < len(fields) && !fields[active].IsEmptyValue() {
		return active
	}
	for i, field := range fields {
		if !field.IsEmptyValue() {
			return i
		}
	}
	return -1
}

func (r Region) hideEmptyDetails(settings SettingsReader) bool {
	return Args(r.viewParams).Bool("showHideEmpty", settings != nil && settings.Bool("show.hideEmpty", false))
}

func (r Region) withVisibleDetailField(settings SettingsReader) Region {
	if r.kind == RegionForm || !r.HasViewTrait(ViewTraitDetails) && len(r.detailTrail) == 0 && !r.InContainer() {
		return r
	}
	if in, ok := r.Input(); ok && in.InlinePlacement() == "replace" {
		return r
	}
	if !r.hideEmptyDetails(settings) {
		r.formField = max(0, r.formField)
	} else if rec, ok := r.ActiveDetailRecord(); ok {
		r.formField = VisibleDetailFieldIndex(rec.DetailFields(), r.formField, true)
	}
	return r
}

// WithVisibleDetailField reconciles the focused property's canonical index
// before actions resolve capabilities for the current live Show filter.
func (s Screen) WithVisibleDetailField() Screen {
	page, region := s.Top().Page().FocusedLeaf()
	next := region.withVisibleDetailField(page.Settings())
	if next.formField == region.formField {
		return s
	}
	return s.UpdateRegion(region.ID(), func(Region) Region { return next })
}

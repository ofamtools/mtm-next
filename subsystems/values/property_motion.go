package values

import (
	"slices"
	"strings"
)

// propertyOrder is the last projected order for the active property surface.
// Field names remain stable even though the editor stores a canonical index.
type propertyOrder struct {
	owner, subject Ref
	layout         string
	view           string
	revision       int64
	names          []string
}

// WithPropertyOrder retains the active view's property order for motions.
func (s Screen) WithPropertyOrder(subject Ref, names []string) Screen {
	if subject.IsZero() {
		s.propertyOrder = propertyOrder{}
		return s
	}
	page, region := s.Top().Page().FocusedLeaf()
	s.propertyOrder = propertyOrder{
		owner: region.Ref(), subject: subject, layout: region.showMotionLayout(page.Settings()), view: region.ViewKey(),
		revision: page.Revision(), names: slices.Clone(names),
	}
	return s
}

func (r Region) projectedPropertyOrder(cache propertyOrder, rec Record, fields []Field, geometry string, revision int64, hideEmpty bool) []int {
	if cache.owner != r.Ref() || cache.subject != rec.Ref() || cache.layout != geometry || cache.view != r.ViewKey() || cache.revision != revision {
		return nil
	}
	indices := make(map[string]int, len(fields))
	for i, field := range fields {
		if !hideEmpty || !field.IsEmptyValue() {
			indices[field.Name] = i
		}
	}
	if len(cache.names) != len(indices) {
		return nil
	}
	order := make([]int, 0, len(indices))
	for _, name := range cache.names {
		index, found := indices[name]
		if !found {
			return nil
		}
		delete(indices, name)
		order = append(order, index)
	}
	return order
}

func (r Region) visualPropertyOrder(screen Screen, rec Record, fields []Field) []int {
	page, _ := screen.Top().Page().FocusedLeaf()
	settings := page.Settings()
	hideEmpty := r.hideEmptyDetails(settings)
	visual := settings == nil || settings.Bool("show.visualPropertyMotions", true)
	if !visual && !hideEmpty {
		return nil
	}
	geometry := r.showMotionLayout(settings)
	if visual {
		if order := r.projectedPropertyOrder(screen.propertyOrder, rec, fields, geometry, page.Revision(), hideEmpty); order != nil {
			return order
		}
	} else {
		geometry = ""
	}
	order := rec.showFieldOrder(fields, geometry)
	if id, ok := strings.CutPrefix(r.ViewKey(), "show."); visual && ok {
		if focus, ok := rec.ShowFocus(id); ok {
			order = focus.PropertyOrder(fields, order)
		}
	}
	if hideEmpty {
		order = slices.DeleteFunc(order, func(i int) bool { return fields[i].IsEmptyValue() })
	}
	return order
}

func (r Region) showMotionLayout(settings SettingsReader) string {
	geometry := "dossier"
	if settings != nil {
		geometry = settings.String("show.layout", geometry)
	}
	return Args(r.viewParams).String("layout", geometry)
}

func (r Region) moveField(dir Dir, total int, fieldOrder func(Screen) []int) func(RunState, Args) RunState {
	return func(rs RunState, _ Args) RunState {
		screen := rs.Screen()
		var order []int
		if fieldOrder != nil {
			order = fieldOrder(screen)
		}
		return rs.WithScreen(screen.UpdateRegion(r.ID(), func(region Region) Region {
			if order != nil && len(order) == 0 {
				return region
			}
			pos := max(0, min(region.formField, total-1))
			last := total - 1
			if order != nil {
				pos = max(0, slices.Index(order, pos))
				last = len(order) - 1
			}
			switch dir {
			case DirTop:
				pos = 0
			case DirBottom:
				pos = last
			case DirUp:
				pos--
			case DirDown:
				pos++
			}
			if order != nil {
				pos = order[max(0, min(pos, last))]
			} else {
				pos = (pos + total) % total
			}
			region.formField = pos
			return region
		}))
	}
}

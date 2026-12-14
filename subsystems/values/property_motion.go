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

func (r Region) projectedPropertyOrder(cache propertyOrder, rec Record, fields []Field, geometry string, revision int64) []int {
	if cache.owner != r.Ref() || cache.subject != rec.Ref() || cache.layout != geometry || cache.view != r.ViewKey() ||
		cache.revision != revision || len(cache.names) != len(fields) {
		return nil
	}
	indices := make(map[string]int, len(fields))
	for i, field := range fields {
		indices[field.Name] = i
	}
	order := make([]int, 0, len(fields))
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
	if settings != nil && !settings.Bool("show.visualPropertyMotions", true) {
		return nil
	}
	geometry := r.showMotionLayout(settings)
	if order := r.projectedPropertyOrder(screen.propertyOrder, rec, fields, geometry, page.Revision()); order != nil {
		return order
	}
	order := rec.showFieldOrder(fields, geometry)
	if id, ok := strings.CutPrefix(r.ViewKey(), "show."); ok {
		if focus, ok := rec.ShowFocus(id); ok {
			return focus.PropertyOrder(fields, order)
		}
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
			pos := max(0, min(region.formField, total-1))
			if order != nil {
				pos = max(0, slices.Index(order, pos))
			}
			switch dir {
			case DirTop:
				pos = 0
			case DirBottom:
				pos = total - 1
			case DirUp:
				pos--
			case DirDown:
				pos++
			}
			if order != nil {
				pos = order[max(0, min(pos, total-1))]
			} else {
				pos = (pos + total) % total
			}
			region.formField = pos
			return region
		}))
	}
}

package values

import "slices"

// PropertyPresentation is the resolved value shared by all Show geometries.
type PropertyPresentation struct {
	field  Field
	text   string
	tone   string
	active bool
	target Ref
}

func (p PropertyPresentation) Field() Field { return p.field.clone() }
func (p PropertyPresentation) Text() string { return p.text }
func (p PropertyPresentation) Tone() string { return p.tone }
func (p PropertyPresentation) Active() bool { return p.active }
func (p PropertyPresentation) Target() Ref  { return p.target }

func isReferenceField(f Field) bool {
	if _, ok := f.Value.(Ref); ok {
		return true
	}
	return f.Kind == FieldRef || f.RefKind != ""
}

// PresentProperties resolves references outside the renderer, preserving every field.
func (r Record) PresentProperties() []PropertyPresentation {
	var out []PropertyPresentation
	for _, f := range r.DetailFields() {
		text, tone, active := f.Presentation()
		var target Ref
		if isReferenceField(f) {
			if ref, has := f.AsRef(); has {
				target = ref
				if linked, err := r.ResolveReference(f); err == nil {
					text = linked.HumanTitle()
				} else {
					text = "Unresolved " + f.Label
				}
				tone = "accent"
			}
		}
		out = append(out, PropertyPresentation{f, text, tone, active, target})
	}
	return out
}

type detailFrame struct {
	ref   Ref
	field int
	title string
}

func (r Region) DetailTrail() []string {
	labels := make([]string, 0, len(r.detailTrail)+1)
	for _, f := range r.detailTrail {
		labels = append(labels, f.title)
	}
	if rec, ok := r.Selected(); ok {
		labels = append(labels, rec.HumanTitle())
	}
	return labels
}

func (r Region) detailCapabilities() []Capability {
	rec, ok := r.Selected()
	if !ok {
		return nil
	}
	fields := rec.DetailFields()
	if len(fields) == 0 {
		return nil
	}
	current := min(r.formField, len(fields)-1)
	f := fields[current]
	style := Args(r.viewParams).String("layout", NormalizeShowStyle(r.ViewStyle()))
	order := make([]int, len(fields))
	for i := range order {
		order[i] = i
	}
	if style == "dossier" {
		schema := rec.Schema()
		slices.SortStableFunc(order, func(a, b int) int {
			return int(fields[a].PropertyGroup(schema) - fields[b].PropertyGroup(schema))
		})
	}
	position := slices.Index(order, current)
	previous := r.selectDetailField(order[(position+len(order)-1)%len(order)])
	next := r.selectDetailField(order[(position+1)%len(order)])
	caps := []Capability{
		{Name: "form.previousField", Hint: "previous property", Owner: r.Ref(), Apply: previous},
		{Name: "form.nextField", Hint: "next property", Owner: r.Ref(), Apply: next},
		{Name: "form.editField", Hint: "edit property", Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState { return r.editField(rs, rec, f, a) }},
		r.cycleFieldCapability(rec, f),
		{Name: "details.activate", Hint: "follow reference or edit property", Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState {
			if isReferenceField(f) {
				if _, ok := f.AsRef(); ok {
					next, err := rec.ResolveReference(f)
					if err != nil {
						return rs.Fail(err)
					}
					return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
						cur.detailTrail = append(slices.Clone(cur.detailTrail), detailFrame{rec.Ref(), cur.formField, rec.HumanTitle()})
						cur.nav = NewNav(cur.title, next.AsSet())
						cur.formField = 0
						return cur
					}))
				}
			}
			return r.editField(rs, rec, f, a)
		}},
	}
	if style == "strip" {
		caps = append(caps,
			Capability{Name: "details.previousColumn", Hint: "previous property column", Owner: r.Ref(), Apply: previous},
			Capability{Name: "details.nextColumn", Hint: "next property column", Owner: r.Ref(), Apply: next},
		)
	}
	if len(r.detailTrail) > 0 {
		caps = append(caps, Capability{Name: "details.back", Hint: "previous reference", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			frame := r.detailTrail[len(r.detailTrail)-1]
			next, err := rec.Resolve(frame.ref)
			if err != nil {
				return rs.Fail(err)
			}
			return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
				cur.detailTrail = slices.Clone(cur.detailTrail[:len(cur.detailTrail)-1])
				cur.formField = frame.field
				cur.nav = NewNav(cur.title, next.AsSet())
				return cur
			}))
		}})
	}
	return caps
}

// selectDetailField keeps the cursor keyed to its canonical field index even
// when a layout arranges the same properties in a different order.
func (r Region) selectDetailField(index int) func(RunState, Args) RunState {
	return func(rs RunState, _ Args) RunState {
		return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
			cur.formField = index
			return cur
		}))
	}
}

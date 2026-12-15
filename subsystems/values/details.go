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
	steps := r.activeContainerPath()
	if len(steps) > 0 && len(r.detailTrail) == 0 {
		return r.ContainerTrail()
	}
	labels := make([]string, 0, len(r.detailTrail)+1+len(steps))
	for _, f := range r.detailTrail {
		labels = append(labels, f.title)
	}
	if rec, ok := r.Selected(); ok {
		labels = append(labels, rec.HumanTitle())
	}
	for _, step := range steps {
		labels = append(labels, step.Label)
	}
	return labels
}

func (r Region) detailCapabilities() []Capability {
	rootRec, ok := r.Selected()
	if !ok {
		return nil
	}
	activeRec, _ := r.ActiveDetailRecord()
	fields := activeRec.DetailFields()
	if r.formField < 0 {
		fields = nil
	}
	caps, f := r.fieldCapabilities(activeRec, fields, "property", func(screen Screen) []int {
		return r.visualPropertyOrder(screen, activeRec, fields)
	})
	hasFocus := len(fields) > 0
	inContainer := r.InContainer()
	if !hasFocus && !inContainer {
		return nil
	}
	caps = append(caps, r.containerCapabilities(rootRec, activeRec, fields, f, hasFocus)...)
	if hasFocus {
		caps = append(caps, Capability{Name: "details.activate", Hint: "follow reference or edit property", Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState {
			if isReferenceField(f) {
				if _, ok := f.AsRef(); ok {
					next, err := activeRec.ResolveReference(f)
					if err != nil {
						return rs.Fail(err)
					}
					return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
						cur.detailTrail = append(slices.Clone(cur.detailTrail), detailFrame{rootRec.Ref(), cur.formField, rootRec.HumanTitle()})
						cur.containerPath = nil
						cur.containerRoot = Ref{}
						cur.nav = NewNav(cur.title, next.AsSet())
						cur.formField = 0
						return cur
					}))
				}
			}
			multiPicker := f.Kind == FieldList && (len(f.Choices) > 0 || f.RefKind != "") && a.String("multiPicker", "") != ""
			if f.IsContainer() && !multiPicker {
				return r.enterContainer(rs, rootRec, f)
			}
			return r.editField(rs, activeRec, f, a)
		}})
	}
	if inContainer {
		caps = append(caps, Capability{Name: "details.back", Hint: "parent container", Owner: r.Ref(), Apply: r.exitContainer})
	} else if len(r.detailTrail) > 0 {
		caps = append(caps, Capability{Name: "details.back", Hint: "previous reference", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			frame := r.detailTrail[len(r.detailTrail)-1]
			next, err := rootRec.Resolve(frame.ref)
			if err != nil {
				return rs.Fail(err)
			}
			return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
				cur.detailTrail = slices.Clone(cur.detailTrail[:len(cur.detailTrail)-1])
				cur.containerPath = nil
				cur.containerRoot = Ref{}
				cur.formField = frame.field
				cur.nav = NewNav(cur.title, next.AsSet())
				return cur
			}))
		}})
	}
	if r.input == nil {
		caps = append(caps, r.inputCapability())
	}
	return caps
}

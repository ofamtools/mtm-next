package values

import (
	"maps"
)

// RuntimeSubject is a live engine address with a pure property mutation lens.
// Returned properties are copies; applying a patch returns a new Screen.
type RuntimeSubject struct {
	ref       Ref
	read      func() Map
	transient bool
	record    *Record
	apply     func(Screen, Map) Screen
}

func (s RuntimeSubject) Ref() Ref        { return s.ref }
func (s RuntimeSubject) Properties() Map { return CopyJSONMap(s.read()) }
func (s RuntimeSubject) Apply(screen Screen, patch Map) Screen {
	return s.apply(screen, CopyJSONMap(patch))
}

func runtimeProperties(extra, native Map, ref Ref) Map {
	out := CopyJSONMap(extra)
	if out == nil {
		out = Map{}
	}
	maps.Copy(out, native)
	out["id"], out["recordKind"] = ref.ID, ref.Kind
	return out
}
func patchProperties(prior, patch Map) Map {
	out := CopyJSONMap(prior)
	if out == nil {
		out = Map{}
	}
	maps.Copy(out, CopyJSONMap(patch))
	return out
}
func runtimeRef(props Map, kind, id string) Ref {
	a := Args(props)
	return Ref{Kind: a.String("recordKind", kind), ID: a.String("id", id)}
}

// RuntimeSubjects enumerates mounted values, including inactive layers and nested pages.
func (s Screen) RuntimeSubjects() []RuntimeSubject {
	var out []RuntimeSubject
	seen := map[Ref]bool{}
	add := func(subject RuntimeSubject) {
		if !seen[subject.Ref()] {
			seen[subject.Ref()] = true
			out = append(out, subject)
		}
	}
	add(RuntimeSubject{s.Ref(), func() Map {
		return runtimeProperties(s.properties, Map{"title": s.Title(), "theme": s.Theme(), "width": s.Size().Width, "height": s.Size().Height}, s.Ref())
	}, false, nil, func(cur Screen, patch Map) Screen {
		a := Args(patch)
		cur.properties = patchProperties(cur.properties, patch)
		cur.theme = a.String("theme", cur.theme)
		cur.size = Size{Width: a.Int("width", cur.size.Width), Height: a.Int("height", cur.size.Height)}
		return cur
	}})
	app := s.ApplicationRef()
	add(RuntimeSubject{app, func() Map {
		return runtimeProperties(s.application, Map{"title": Args(s.application).String("title", "Matomeru"), "live": Args(s.application).Bool("live", true)}, app)
	}, false, nil, func(cur Screen, patch Map) Screen {
		cur.application = patchProperties(cur.application, patch)
		return cur
	}})
	var visit func(Page)
	visit = func(page Page) {
		ref := page.Ref()
		add(RuntimeSubject{ref, page.runtimeProperties, false, nil, func(cur Screen, patch Map) Screen {
			return cur.mapRuntimePages(func(p Page) Page {
				if p.Ref() != ref {
					return p
				}
				return p.patchRuntime(patch)
			})
		}})
		for _, region := range page.Regions() {
			out = region.nav.filterChoice.appendRuntimeSubject(seen, out)
			out = region.Nav().Items().appendTransientSubjects(seen, out)
			ref := region.Ref()
			add(RuntimeSubject{ref, region.runtimeProperties, false, nil, func(cur Screen, patch Map) Screen {
				return cur.mapRuntimeRegions(func(r Region) Region {
					if r.Ref() != ref {
						return r
					}
					return r.patchRuntime(patch)
				})
			}})
			if input, ok := region.Input(); ok {
				ref := input.Ref()
				add(RuntimeSubject{ref, input.runtimeProperties, false, nil, func(cur Screen, patch Map) Screen {
					return cur.mapRuntimeRegions(func(r Region) Region { return r.mapRuntimeInput(ref, patch) })
				}})
			}
			for _, child := range region.InnerTabs().Pages() {
				visit(child)
			}
		}
	}
	for _, layer := range s.Layers() {
		visit(layer.Page())
		ref := layer.Ref()
		add(RuntimeSubject{ref, layer.runtimeProperties, false, nil, func(cur Screen, patch Map) Screen { cur.layers = cur.layers.patchRuntime(ref, patch); return cur }})
	}
	for _, page := range s.Tabs().Pages() {
		visit(page)
	}
	return out
}

func (s Screen) ApplicationRef() Ref      { return runtimeRef(s.application, "app", "root") }
func (s Screen) ApplicationTitle() string { return Args(s.application).String("title", "Matomeru") }

func (s Screen) mapRuntimePages(fn func(Page) Page) Screen {
	var walk func(Page) Page
	walk = func(p Page) Page {
		return fn(p.mapRuntimeRegions(func(r Region) Region { return r.mapRuntimePages(walk) }))
	}
	s.layers = s.layers.mapPages(walk)
	s.tabs = s.tabs.mapPages(walk)
	return s
}

// WithRegions applies fn to every region mounted on the page, those of its
// inner tabs included.
func (p Page) WithRegions(fn func(Region) Region) Page {
	return p.mapRuntimeRegions(func(r Region) Region {
		return fn(r.mapRuntimePages(func(inner Page) Page { return inner.WithRegions(fn) }))
	})
}

// WithRegions applies fn to every region mounted on the screen.
func (s Screen) WithRegions(fn func(Region) Region) Screen { return s.mapRuntimeRegions(fn) }

func (s Screen) mapRuntimeRegions(fn func(Region) Region) Screen {
	return s.mapRuntimePages(func(p Page) Page { return p.mapRuntimeRegions(fn) })
}

func runtimeTitle(candidates ...string) string {
	for _, title := range candidates {
		if title != "" {
			return title
		}
	}
	return "Subject"
}

// Record gives the subject the universal schema and mutation handles.
func (s RuntimeSubject) Record(schema Schema, reader GraphReader, writer RecordWriter) Record {
	record := NewRecord(s.Ref(), schema, s.Properties(), reader, writer)
	return record.withTransient(s.transient)
}

// RevisionValue compares mounted subjects without materializing transient rows.
func (s RuntimeSubject) RevisionValue() any {
	if s.transient {
		return s.record
	}
	return s.Properties()
}

// HasRuntimeKind checks mounted addresses without materializing properties or
// mutation lenses. Transient rows and editable recordKind values participate.
func (s Screen) HasRuntimeKind(kind string) bool {
	if kind == "" || s.Ref().Kind == kind || s.ApplicationRef().Kind == kind {
		return true
	}
	var visit func(Page) bool
	visit = func(page Page) bool {
		if page.Ref().Kind == kind {
			return true
		}
		for _, region := range page.regions {
			if region.Ref().Kind == kind {
				return true
			}
			if input, ok := region.Input(); ok && input.Ref().Kind == kind {
				return true
			}
			if choice := region.nav.filterChoice; choice.transient && choice.Kind() == kind {
				return true
			}
			items := region.nav.Items()
			if items.hasTransient {
				for _, record := range items.items {
					if record.transient && record.Ref().Kind == kind {
						return true
					}
				}
			}
			for _, child := range region.InnerTabs().Pages() {
				if visit(child) {
					return true
				}
			}
		}
		return false
	}
	for _, layer := range s.Layers() {
		if layer.Ref().Kind == kind || visit(layer.Page()) {
			return true
		}
	}
	for _, page := range s.Tabs().Pages() {
		if visit(page) {
			return true
		}
	}
	return false
}

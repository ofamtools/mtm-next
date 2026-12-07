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
	out = append(out, RuntimeSubject{s.Ref(), func() Map {
		return runtimeProperties(s.properties, Map{"title": s.Title(), "theme": s.Theme(), "width": s.Size().Width, "height": s.Size().Height}, s.Ref())
	}, false, func(cur Screen, patch Map) Screen {
		a := Args(patch)
		cur.properties = patchProperties(cur.properties, patch)
		cur.theme = a.String("theme", cur.theme)
		cur.size = Size{Width: a.Int("width", cur.size.Width), Height: a.Int("height", cur.size.Height)}
		return cur
	}})
	app := s.ApplicationRef()
	out = append(out, RuntimeSubject{app, func() Map {
		return runtimeProperties(s.application, Map{"title": Args(s.application).String("title", "Application"), "live": Args(s.application).Bool("live", true)}, app)
	}, false, func(cur Screen, patch Map) Screen {
		cur.application = patchProperties(cur.application, patch)
		return cur
	}})
	seen := map[Ref]bool{}
	var visit func(Page)
	visit = func(page Page) {
		if seen[page.Ref()] {
			return
		}
		seen[page.Ref()] = true
		ref := page.Ref()
		out = append(out, RuntimeSubject{ref, page.runtimeProperties, false, func(cur Screen, patch Map) Screen {
			return cur.mapRuntimePages(func(p Page) Page {
				if p.Ref() != ref {
					return p
				}
				return p.patchRuntime(patch)
			})
		}})
		for _, region := range page.Regions() {
			for _, record := range region.Nav().Items().Items() {
				if subject, ok := record.runtimeSubject(); ok && !seen[subject.Ref()] {
					seen[subject.Ref()] = true
					out = append(out, subject)
				}
			}
			ref := region.Ref()
			out = append(out, RuntimeSubject{ref, region.runtimeProperties, false, func(cur Screen, patch Map) Screen {
				return cur.mapRuntimeRegions(func(r Region) Region {
					if r.Ref() != ref {
						return r
					}
					return r.patchRuntime(patch)
				})
			}})
			if input, ok := region.Input(); ok {
				ref := input.Ref()
				out = append(out, RuntimeSubject{ref, input.runtimeProperties, false, func(cur Screen, patch Map) Screen {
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
		out = append(out, RuntimeSubject{ref, layer.runtimeProperties, false, func(cur Screen, patch Map) Screen { cur.layers = cur.layers.patchRuntime(ref, patch); return cur }})
	}
	for _, page := range s.Tabs().Pages() {
		visit(page)
	}
	return out
}

func (s Screen) ApplicationRef() Ref      { return runtimeRef(s.application, "app", "root") }
func (s Screen) ApplicationTitle() string { return Args(s.application).String("title", "Application") }

func (s Screen) mapRuntimePages(fn func(Page) Page) Screen {
	var walk func(Page) Page
	walk = func(p Page) Page {
		return fn(p.mapRuntimeRegions(func(r Region) Region { return r.mapRuntimePages(walk) }))
	}
	s.layers = s.layers.mapPages(walk)
	s.tabs = s.tabs.mapPages(walk)
	return s
}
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

// RevisionValue tracks native engine changes. Transient rows are changed by their
// writer (which advances its revision) or rebuilt from the owning source revision.
// Their full properties remain available lazily through Properties.
func (s RuntimeSubject) RevisionValue() any {
	if s.transient {
		return s.Ref()
	}
	return s.Properties()
}

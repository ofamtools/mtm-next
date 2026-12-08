package values

import "slices"

func (r Region) runtimeProperties() Map {
	return runtimeProperties(r.properties, Map{"title": runtimeTitle(r.Title(), r.Nav().Title(), string(r.Kind())), "regionKind": string(r.Kind()), "viewKey": r.ViewKey(), "viewKeys": slices.Clone(r.viewKeys), "viewStyle": r.ViewStyle(), "viewStyles": slices.Clone(r.viewStyles), "viewStyleSetting": r.viewStyleSetting, "mode": r.LocalMode(), "baseMode": r.BaseMode(), "follows": r.Follows(), "markdown": r.Markdown(), "paneID": r.PaneID(), "cursor": r.Nav().Window().Cursor}, r.Ref())
}
func (r Region) patchRuntime(patch Map) Region {
	a := Args(patch)
	r.properties = patchProperties(r.properties, patch)
	r.id = a.String("id", r.id)
	r.title = a.String("title", r.title)
	r.kind = RegionKind(a.String("regionKind", string(r.kind)))
	r.viewKey = a.String("viewKey", r.viewKey)
	r.viewStyle = a.String("viewStyle", r.viewStyle)
	r.viewStyleSetting = a.String("viewStyleSetting", r.viewStyleSetting)
	if _, ok := patch["viewKeys"]; ok {
		r.viewKeys = a.Strings("viewKeys")
	}
	if _, ok := patch["viewStyles"]; ok {
		r.viewStyles = a.Strings("viewStyles")
	}
	r.mode = a.String("mode", r.mode)
	r.baseMode = a.String("baseMode", r.baseMode)
	r.follows = a.String("follows", r.follows)
	r.markdown = a.String("markdown", r.markdown)
	r.paneID = a.String("paneID", r.paneID)
	if _, ok := patch["cursor"]; ok {
		r = r.Move(Motion{Direction: DirTop, Unit: UnitEdge})
		if cursor := a.Int("cursor", 0); cursor > 0 {
			r = r.Move(Motion{Direction: DirDown, Unit: UnitItem, Count: cursor})
		}
	}
	return r
}
func (r Region) mapRuntimeInput(ref Ref, patch Map) Region {
	if r.input != nil && r.input.Ref() == ref {
		in := r.input.patchRuntime(patch)
		r.input = &in
		return r.syncFilter()
	}
	return r
}
func (r Region) mapRuntimePages(fn func(Page) Page) Region {
	r.innerTabs = r.innerTabs.mapPages(fn)
	return r
}
func (r Region) rekeyFollow(old, next string) Region {
	if r.follows == old {
		r.follows = next
	}
	return r
}

func (p Page) runtimeProperties() Map {
	return runtimeProperties(p.properties, Map{"title": p.Title(), "layout": p.Layout(), "live": p.live, "focus": p.FocusID()}, p.Ref())
}
func (p Page) patchRuntime(patch Map) Page {
	a := Args(patch)
	p.properties = patchProperties(p.properties, patch)
	p.id = a.String("id", p.id)
	p.title = a.String("title", p.title)
	p.layout = a.String("layout", p.layout)
	p.live = a.Bool("live", p.live)
	p.focusID = a.String("focus", p.focusID)
	return p
}
func (p Page) mapRuntimeRegions(fn func(Region) Region) Page {
	p.regions = p.Regions()
	for i, r := range p.regions {
		next := fn(r)
		p.regions[i] = next
		if p.focusID == r.ID() {
			p.focusID = next.ID()
		}
		for j, other := range p.regions {
			p.regions[j] = other.rekeyFollow(r.ID(), next.ID())
		}
	}
	return p
}

func (t TextInput) runtimeProperties() Map {
	return runtimeProperties(t.properties, Map{"title": t.Title(), "value": t.Value(), "cursor": t.Cursor(), "mode": t.Mode()}, t.Ref())
}
func (t TextInput) patchRuntime(patch Map) TextInput {
	a := Args(patch)
	t.properties = patchProperties(t.properties, patch)
	t.id = a.String("id", t.id)
	t.label = a.String("title", t.label)
	t.value = a.String("value", t.value)
	t.mode = a.String("mode", t.mode)
	t.cursor = a.Int("cursor", t.cursor)
	return t
}

func (l Layer) runtimeProperties() Map {
	return runtimeProperties(l.properties, Map{"title": Args(l.properties).String("title", l.Page().Title()), "z": l.Z()}, l.Ref())
}
func (l Layer) patchRuntime(patch Map) Layer {
	l.properties = patchProperties(l.properties, patch)
	l.z = Args(patch).Int("z", l.z)
	return l
}
func (l Layer) withPage(p Page) Layer { l.page = p; return l }
func (s LayerStack) mapPages(fn func(Page) Page) LayerStack {
	s.layers = s.Layers()
	for i, l := range s.layers {
		s.layers[i] = l.withPage(fn(l.Page()))
	}
	return s
}
func (s LayerStack) patchRuntime(ref Ref, patch Map) LayerStack {
	s.layers = s.Layers()
	for i, l := range s.layers {
		if l.Ref() == ref {
			s.layers[i] = l.patchRuntime(patch)
		}
	}
	return s
}
func (t TabBar) mapPages(fn func(Page) Page) TabBar {
	t.pages = slices.Clone(t.pages)
	for i, p := range t.pages {
		t.pages[i] = fn(p)
	}
	return t
}

// retainRuntime preserves edited live properties when a page refreshes its source.
func (r Region) retainRuntime(fresh Region) Region {
	current := r.runtimeProperties()
	patch := Map{}
	for name := range r.properties {
		patch[name] = current[name]
	}
	return fresh.patchRuntime(patch)
}

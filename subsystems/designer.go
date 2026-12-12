package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// designer holds one Studio page instance's state backed by a pointer-handle
// *studioSandbox. Navigating between Studio pages never exchanges their drafts.
type designer struct {
	sandbox          *studioSandbox
	tabs             []designTab
	active           int
	pinned           bool
	target, host     string
	inspectorID      string
	catalogID        string
	innerHostID      string
	current          values.Record
	choices          []values.Record
	offset           int
	previewScroll    int
	catalogVisible   bool
	source           sampleSource
	frame, opened    int64
	parked           map[int64]*studioSandbox
	path             []string
	positions        []int
	cursor           int
	panel, notice    string
	noticeTone       string
	preview          values.Ref
	subject          *values.Ref
	sample           values.Page
	lastPreview      studioPreviewResult
	lastProbe        *studioProbeResult
	lastDryRun       *verbDryRunResult
	syncedTab        int
	syncedCatalogRef values.Ref
	canvas           values.LayoutCanvas
	hasCanvas        bool
	canvasWireframe  bool
	canvasRef        values.Ref
}

type designTab struct {
	Title, Kind, Initial, Preview string
	Region                        values.Map
	Labels, Decorators, Columns   []string
}

func defaultStudioTabs() []designTab {
	return []designTab{
		{Title: "Pages", Kind: "page", Initial: "task-summary", Preview: "page"},
		{Title: "Views", Kind: "view", Initial: "record.summary", Preview: "viewRef", Region: values.Map{"id": "sample", "kind": "list", "scopeRef": "tasks"}},
		{Title: "Scopes", Kind: "view.scope", Initial: "tasks", Preview: "scopeRef", Region: values.Map{"id": "sample", "kind": "list", "viewKey": "table"}},
		{Title: "Templates", Kind: "template", Initial: "record.title", Preview: "templateRef", Region: values.Map{"id": "sample", "kind": "list", "scopeRef": "tasks"}},
		{Title: "Verbs", Kind: "verb", Preview: "verb", Decorators: []string{"dirty_gutter", "verb_kind"}},
		{Title: "Bindings", Kind: "binding", Preview: "binding", Labels: []string{"keys", "verb"}, Decorators: []string{"dirty_gutter", "conflict_gutter"}},
		{Title: "Nouns", Kind: "noun", Initial: "task", Preview: "noun"},
		{Title: "Records", Preview: "records"},
	}
}

func (p *Prototype) registerDesignerSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["designer.open"] = p.openDesigner
	for _, action := range []string{
		"tab", "move", "enter", "back", "edit", "set", "save", "copy", "diff", "json",
		"undo", "replay", "discard", "probe", "select", "pin", "refresh", "subject", "frame",
		"new", "saveAll", "promote", "copyDraft", "redo", "panel", "testVerb",
		"rebind", "toggleUnbind", "toggleCatalog", "scrollPreview",
	} {
		act := action
		steps["designer."+act] = func(rs values.RunState, a values.Args) values.RunState {
			return p.design(rs, act, a)
		}
	}
}

func (p *Prototype) openDesigner(rs values.RunState, a values.Args) values.RunState {
	page, err := p.ui.Open(values.Route{View: a.String("view", "designer")})
	if err != nil {
		return rs.Fail(err)
	}
	region, _ := page.FocusedRegion()
	params := values.Args(region.ViewParams())
	latest, _ := p.frames.Latest()
	d := designer{host: region.ID(), opened: latest.Number(), catalogVisible: true, innerHostID: page.InnerTabHostID()}
	if err := d.read(p, int64(a.Int("frame", 0))); err != nil {
		return rs.Fail(err)
	}
	if err := d.sampleOccurrence(p, a.String("occurrence", "")); err != nil {
		return rs.Fail(err)
	}
	d.discoverRegions(page, params)
	d.tabs = loadStudioTabs(page, params)
	if len(d.tabs) == 0 {
		return rs.Fail(fmt.Errorf("designer needs tabs"))
	}
	if ref, ok := a.Ref("ref"); ok {
		d.subject = &ref
	}
	if a.Bool("new", false) {
		kind := strings.TrimSpace(a.String("kind", ""))
		if kind == "" {
			kind = d.tabs[0].Kind
		}
		if idx := d.studioTabIndexForKind(kind); idx >= 0 {
			d.active = idx
		}
		created, createErr := d.sandbox.Create(kind, starterFieldsForKind(kind, strings.TrimSpace(a.String("id", "")), strings.TrimSpace(a.String("title", ""))))
		if createErr != nil {
			return rs.Fail(createErr)
		}
		d.current = created
		d.notice, d.noticeTone = "Staged new "+created.Ref().String(), "success"
	} else {
		if tabArg := strings.TrimSpace(a.String("tab", "")); tabArg != "" {
			if idx := slices.IndexFunc(d.tabs, func(t designTab) bool {
				return strings.EqualFold(t.Title, tabArg) || strings.EqualFold(t.Kind, tabArg)
			}); idx >= 0 {
				d.active = idx
			}
		} else if kindArg := strings.TrimSpace(a.String("kind", "")); kindArg != "" {
			if idx := d.studioTabIndexForKind(kindArg); idx >= 0 {
				d.active = idx
			}
		}
		ref := values.Ref{Kind: d.tabs[d.active].Kind, ID: d.tabs[d.active].Initial}
		if def, ok := a.Ref("definition"); ok {
			ref = def
		}
		if !ref.IsZero() {
			if err = d.selectRef(ref); err != nil {
				if _, explicit := a.Ref("definition"); explicit {
					return rs.Fail(err)
				}
				_ = d.list(values.Ref{})
				if len(d.choices) > 0 {
					_ = d.selectRef(d.choices[0].Ref())
				}
			}
		}
	}
	screen := rs.Screen().OpenTab(page)
	if d.innerHostID != "" {
		screen = p.mountStudioInnerTabs(screen, &d)
	}
	if d.catalogID != "" && !d.current.Ref().IsZero() {
		screen = screen.UpdateRegion(d.catalogID, func(r values.Region) values.Region {
			return r.FocusChoice(d.current.Ref())
		})
		d.syncedCatalogRef = d.current.Ref()
	}
	d.syncedTab = d.active
	d.refreshWithSize(p, screen.Size())
	return d.show(p, rs.WithScreen(screen))
}

func (d *designer) discoverRegions(page values.Page, params values.Args) {
	if targetName := params.String("previewTarget", ""); targetName != "" {
		if target, ok := page.RegionByID(page.ID() + "/" + targetName); ok {
			d.target = target.ID()
		} else if target, ok := page.RegionByID(targetName); ok {
			d.target = target.ID()
		}
	}
	for _, r := range page.Regions() {
		id := r.ID()
		switch {
		case r.ViewKey() == "studio-preview" || strings.HasSuffix(id, "/preview") || id == "preview":
			if d.target == "" {
				d.target = id
			}
		case strings.HasSuffix(id, "/inspector") || id == "inspector":
			d.inspectorID = id
		case strings.HasSuffix(id, "/catalog") || id == "catalog":
			d.catalogID = id
		}
	}
	if d.inspectorID == "" {
		d.inspectorID = d.host
	}
}

func loadStudioTabs(page values.Page, focusedParams values.Args) []designTab {
	decode := func(raw any) []designTab {
		if raw == nil {
			return nil
		}
		b, err := json.Marshal(raw)
		if err != nil {
			return nil
		}
		var tabs []designTab
		if err := json.Unmarshal(b, &tabs); err == nil && len(tabs) > 0 {
			return tabs
		}
		return nil
	}
	if tabs := decode(focusedParams["tabs"]); len(tabs) > 0 {
		return tabs
	}
	for _, r := range page.Regions() {
		if tabs := decode(r.ViewParams()["tabs"]); len(tabs) > 0 {
			return tabs
		}
	}
	return defaultStudioTabs()
}

func (p *Prototype) mountStudioInnerTabs(screen values.Screen, d *designer) values.Screen {
	if d.innerHostID == "" || d.source.pages == nil {
		return screen
	}
	if _, found, err := d.source.pages.PageConfig("studio_tab"); err != nil || !found {
		return screen
	}
	settings := layeredSettings{first: p.hostSettings, then: config.SettingsIn(d.sandbox)}
	loader := ui.NewConfigured(d.sandbox, settings, d.source.pages)
	pages := make([]values.Page, 0, len(d.tabs))
	for i, tab := range d.tabs {
		route := values.Route{
			View: "studio_tab",
			Params: values.Map{
				"kind": tab.Kind, "title": tab.Title, "preview": tab.Preview,
				"tabIndex": i, "decorators": tab.Decorators, "columns": tab.Columns,
			},
		}
		if tab.Kind != "" {
			route.SetSpec = &values.QuerySpec{Kind: tab.Kind}
		}
		if child, err := loader.Open(route); err == nil {
			pages = append(pages, child)
		}
	}
	if len(pages) == 0 {
		return screen
	}
	active := max(0, min(d.active, len(pages)-1))
	d.active = active
	d.syncInnerTabTargets(pages[active])
	if !d.current.Ref().IsZero() && d.catalogID != "" {
		pages[active] = pages[active].UpdateRegion(d.catalogID, func(r values.Region) values.Region {
			return r.FocusChoice(d.current.Ref())
		})
	}
	if cat, ok := pages[active].RegionByID(d.catalogID); ok {
		if sel, ok := cat.Selected(); ok {
			d.syncedCatalogRef = sel.Ref()
		}
	}
	d.syncedTab = active
	return screen.UpdateRegion(d.innerHostID, func(host values.Region) values.Region {
		return host.WithInnerTabs(values.NewTabBar(pages, active))
	})
}

func (d *designer) syncInnerTabTargets(child values.Page) {
	for _, r := range child.Regions() {
		id := r.ID()
		switch {
		case r.ViewKey() == "studio-preview" || strings.HasSuffix(id, "/preview") || id == "preview":
			d.target = id
		case strings.HasSuffix(id, "/inspector") || id == "inspector":
			d.inspectorID = id
		case strings.HasSuffix(id, "/catalog") || id == "catalog":
			d.catalogID = id
		}
	}
}

func (d *designer) read(p *Prototype, number int64) error {
	source := p.liveSource()
	if number != 0 {
		frame, ok := p.frames.Frame(number)
		if !ok {
			return fmt.Errorf("frame %d is not in the history", number)
		}
		var err error
		if source, err = p.frameSource(frame); err != nil {
			return err
		}
	}
	parked := maps.Clone(d.parked)
	if parked == nil {
		parked = map[int64]*studioSandbox{}
	}
	delete(parked, d.frame)
	if d.sandbox != nil {
		if _, total := d.sandbox.HistoryPos(); total > 0 {
			parked[d.frame] = d.sandbox
		}
	}
	sandbox, held := parked[number]
	if !held {
		sandbox = newStudioSandbox(source.reader, source.catalog).WithOnMutation(p.refreshStudioPreviewScreen)
	}
	d.parked, d.frame, d.source, d.sandbox = parked, number, source, sandbox
	return nil
}

func (d *designer) sampleOccurrence(p *Prototype, node string) error {
	frame, ok := p.frames.Frame(d.frame)
	if !ok {
		return nil
	}
	place, found := frame.Tree().Focused()
	if node != "" {
		if place, found = frame.Tree().OccurrenceAt(node); !found {
			return fmt.Errorf("frame %d draws nothing at %s", d.frame, node)
		}
	}
	ref := place.Ref()
	if !found || ref.Kind == "" || ref.ID == "" {
		return nil
	}
	if _, err := d.sandbox.Load(ref); err == nil {
		d.subject = &ref
	}
	return nil
}

func (d *designer) stepFrame(p *Prototype, delta int) error {
	number := d.frame + int64(delta)
	if d.frame == 0 {
		number = d.opened + 1 + int64(delta)
	}
	if number < 1 {
		return fmt.Errorf("no earlier frame")
	}
	if number > d.opened {
		number = 0
	}
	return d.read(p, number)
}

func (d *designer) selectRef(ref values.Ref) error {
	idx := slices.IndexFunc(d.tabs, func(t designTab) bool { return t.Kind == ref.Kind })
	if idx < 0 {
		idx = slices.IndexFunc(d.tabs, func(t designTab) bool { return t.Preview == "records" })
	}
	if idx < 0 {
		idx = d.active
	}
	rec, err := d.sandbox.Load(ref)
	if err != nil {
		return err
	}
	d.active, d.current, d.cursor, d.path, d.positions, d.panel, d.lastProbe = idx, rec, 0, nil, nil, "", nil
	return nil
}

func (d *designer) list(focus values.Ref) error {
	if d.active < 0 || d.active >= len(d.tabs) {
		return nil
	}
	t := d.tabs[d.active]
	var choices []values.Record
	if t.Preview == "records" {
		for _, region := range d.sample.Regions() {
			choices = append(choices, region.Nav().Items().Items()...)
		}
	} else {
		set, err := d.sandbox.Query(values.QuerySpec{Kind: t.Kind})
		if err != nil {
			return err
		}
		choices = set.Items()
	}
	if t.Kind != "" && focus.Kind != t.Kind {
		focus = values.Ref{Kind: t.Kind, ID: t.Initial}
	}
	d.cursor = max(0, slices.IndexFunc(choices, func(r values.Record) bool { return r.Ref() == focus }))
	d.choices, d.current, d.path, d.positions, d.panel = choices, values.Record{}, nil, nil, ""
	return nil
}

func (d *designer) refresh(p *Prototype) {
	d.refreshWithSize(p, values.Size{Width: 100, Height: 30})
}

func (d *designer) refreshWithSize(p *Prototype, size values.Size) {
	if d.active >= 0 && d.active < len(d.tabs) {
		t := d.tabs[d.active]
		if !d.pinned && t.Preview != "records" && !d.current.Ref().IsZero() {
			if t.Preview != "" || isStudioPreviewableKind(d.current.Kind()) {
				d.preview = d.current.Ref()
			}
		}
	} else if !d.pinned && !d.current.Ref().IsZero() {
		d.preview = d.current.Ref()
	}
	res := d.buildPreview(p, size)
	d.lastPreview = res
	if res.samplePage.ID() != "" {
		d.sample = res.samplePage
	} else if len(res.sections) == 0 && res.notice != "" {
		d.sample = values.Page{}
	}
	if res.notice != "" && d.notice == "" {
		d.notice, d.noticeTone = res.notice, res.noticeTone
	}
}

func isStudioPreviewableKind(kind string) bool {
	switch kind {
	case "page", "view", "view.scope", "template", "verb", "binding", "noun":
		return true
	}
	return false
}

func (p *Prototype) refreshStudioPreviewScreen(screen values.Screen) values.Screen {
	d, found := findDesignerOnPage(screen.Top().Page())
	if !found {
		return screen
	}
	d.syncSelectionFromPage(screen.Top().Page())
	d.refreshWithSize(p, screen.Size())
	return d.applyToScreen(p, screen)
}

func findDesignerOnPage(page values.Page) (designer, bool) {
	for _, r := range page.Regions() {
		if state, ok := r.ViewParams()["design"].(designer); ok {
			return state, true
		}
		if child, ok := r.InnerTabs().ActivePage(); ok {
			if state, found := findDesignerOnPage(child); found {
				return state, true
			}
		}
	}
	return designer{}, false
}

func (d *designer) syncSelectionFromPage(page values.Page) {
	if d.innerHostID != "" {
		if host, ok := page.RegionByID(d.innerHostID); ok {
			idx := host.InnerTabs().Active()
			tabChanged := idx >= 0 && idx < len(d.tabs) && idx != d.syncedTab
			if tabChanged {
				d.active = idx
				d.syncedTab = idx
			}
			if child, ok := host.InnerTabs().ActivePage(); ok {
				d.syncInnerTabTargets(child)
				if cat, ok := child.RegionByID(d.catalogID); ok {
					if sel, ok := cat.Selected(); ok {
						if tabChanged || sel.Ref() != d.syncedCatalogRef {
							if loaded, err := d.sandbox.Load(sel.Ref()); err == nil {
								d.current = loaded
								d.syncedCatalogRef = sel.Ref()
								d.hasCanvas = false
							}
							return
						}
					}
				}
			}
			if !d.current.Ref().IsZero() {
				if loaded, err := d.sandbox.Load(d.sandbox.origin(d.current.Ref())); err == nil {
					d.current = loaded
				}
			}
			return
		}
	}
	if d.catalogID != "" {
		if cat, ok := page.RegionByID(d.catalogID); ok {
			if sel, ok := cat.Selected(); ok && sel.Ref() != d.syncedCatalogRef {
				if d.current.Ref().IsZero() || sel.Kind() == d.current.Kind() {
					if loaded, err := d.sandbox.Load(sel.Ref()); err == nil {
						d.current = loaded
						d.syncedCatalogRef = sel.Ref()
						d.hasCanvas = false
					}
				}
			}
		}
	}
	if !d.current.Ref().IsZero() {
		if loaded, err := d.sandbox.Load(d.sandbox.origin(d.current.Ref())); err == nil {
			d.current = loaded
		}
	}
}

func (d designer) show(p *Prototype, rs values.RunState) values.RunState {
	return rs.WithScreen(d.applyToScreen(p, rs.Screen()))
}

func (d designer) applyToScreen(p *Prototype, s values.Screen) values.Screen {
	if d.innerHostID != "" {
		s = s.UpdateRegion(d.innerHostID, func(host values.Region) values.Region {
			pages := host.InnerTabs().Pages()
			if len(pages) == 0 {
				return host
			}
			active := max(0, min(d.active, len(pages)-1))
			child := pages[active]
			if refreshed, err := child.Refresh(); err == nil {
				child = refreshed
			}
			d.syncInnerTabTargets(child)
			if !d.current.Ref().IsZero() && d.catalogID != "" {
				child = child.UpdateRegion(d.catalogID, func(r values.Region) values.Region {
					return r.FocusChoice(d.current.Ref())
				})
			}
			if cat, ok := child.RegionByID(d.catalogID); ok {
				if sel, ok := cat.Selected(); ok {
					d.syncedCatalogRef = sel.Ref()
				}
			}
			d.syncedTab = active
			pages[active] = child
			return host.WithInnerTabs(values.NewTabBar(pages, active))
		})
	} else if d.catalogID != "" && !d.current.Ref().IsZero() {
		s = s.UpdateRegion(d.catalogID, func(r values.Region) values.Region {
			return r.FocusChoice(d.current.Ref())
		})
		d.syncedCatalogRef = d.current.Ref()
	}
	if d.target != "" {
		s = s.UpdateRegion(d.target, func(r values.Region) values.Region {
			if r.ViewKey() == "studio-preview" {
				return r.WithViewParams(d.buildStudioPreviewParams(p, d.lastPreview, s.Theme(), s.Size()))
			}
			if d.lastPreview.samplePage.ID() != "" {
				return r.WithViewParams(values.Map{"samplePage": d.lastPreview.samplePage, "markdown": d.notice})
			}
			if len(d.lastPreview.sections) > 0 {
				return r.WithViewParams(values.Map{"samplePage": values.Page{}, "markdown": renderSectionsMarkdown(d.lastPreview.sections, d.notice)})
			}
			return r.WithViewParams(values.Map{"samplePage": d.sample, "markdown": d.notice})
		})
	}
	if d.inspectorID != "" && d.inspectorID != d.host {
		s = d.updateNativeInspector(s, d.inspectorID)
	}
	s = s.UpdateRegion(d.host, func(r values.Region) values.Region {
		if r.ViewKey() != "markdown" {
			return r.WithViewParams(d.nativeInspectorParams())
		}
		params := values.Map{"design": d, "markdown": d.legacyInspectorMarkdown(max(10, s.Size().Height-10))}
		if d.hasCanvas {
			params["canvas"] = d.canvas
			params["canvasSplitting"] = d.canvas.InSplitPreview()
		}
		return r.WithViewParams(params)
	})
	if d.inspectorID == d.host {
		if host, ok := s.Top().Page().RegionByID(d.host); ok && host.ViewKey() != "markdown" {
			if want := d.resolvedPanelViewKey(); host.ViewKey() != want {
				s = d.patchRegionViewKey(s, host.Ref(), want)
			}
		}
	}
	return s
}

func (d designer) resolvedPanelViewKey() string {
	switch d.panel {
	case "edit":
		return "edit"
	case "diff":
		return "diff"
	case "code", "json":
		return "code"
	case "canvas":
		return "layout-canvas"
	default:
		return "show"
	}
}

func (d designer) nativeInspectorParams() values.Map {
	params := values.Map{"design": d, "panel": cmp.Or(d.panel, "show")}
	if d.hasCanvas {
		params["canvas"] = d.canvas
		params["canvasSplitting"] = d.canvas.InSplitPreview()
	}
	switch d.panel {
	case "diff":
		params["diff"] = d.sandbox.UnifiedDiff(values.Ref{})
	case "code", "json":
		params["code"] = losslessRecordJSON(d.current)
		params["language"] = "json"
	}
	return params
}

func (d designer) updateNativeInspector(s values.Screen, regionID string) values.Screen {
	var targetRef values.Ref
	var currentViewKey string
	s = s.UpdateRegion(regionID, func(r values.Region) values.Region {
		targetRef, currentViewKey = r.Ref(), r.ViewKey()
		if r.ViewKey() == "markdown" {
			return r.WithViewParams(values.Map{"design": d, "markdown": d.legacyInspectorMarkdown(max(10, s.Size().Height-10))})
		}
		return r.WithViewParams(d.nativeInspectorParams())
	})
	if !targetRef.IsZero() && currentViewKey != "" && currentViewKey != "markdown" {
		if want := d.resolvedPanelViewKey(); currentViewKey != want {
			s = d.patchRegionViewKey(s, targetRef, want)
		}
	}
	return s
}

func (d designer) patchRegionViewKey(s values.Screen, regionRef values.Ref, viewKey string) values.Screen {
	for _, sub := range s.RuntimeSubjects() {
		if sub.Ref() == regionRef {
			return sub.Apply(s, values.Map{"viewKey": viewKey})
		}
	}
	return s
}

func losslessRecordJSON(rec values.Record) string {
	if rec.Ref().IsZero() {
		return "{}"
	}
	b, err := json.MarshalIndent(rec.Raw(), "", "  ")
	if err != nil {
		return fmt.Sprint(rec.Raw())
	}
	return string(b)
}

func (p *Prototype) design(rs values.RunState, action string, a values.Args) values.RunState {
	page := rs.Screen().Top().Page()
	d, found := findDesignerOnPage(page)
	if !found || len(d.tabs) == 0 {
		return rs.Fail(fmt.Errorf("open a designer first"))
	}
	d.syncSelectionFromPage(page)
	d.notice, d.noticeTone = "", ""
	if action != "move" {
		d.offset = 0
	}

	var err error
	var listed values.Ref
	origin := d.sandbox.origin(d.current.Ref())
	if d.current.Ref().IsZero() && d.cursor < len(d.choices) {
		listed = d.choices[d.cursor].Ref()
	}

	switch action {
	case "subject":
		if _, ok := a["value"]; !ok {
			return p.openStudioSamplePicker(rs, &d)
		}
		if ref, ok := a.Ref("value"); ok && !ref.IsZero() {
			d.subject = &ref
		} else if a.String("value", "") == "" {
			d.subject = nil
		} else {
			return rs.Fail(fmt.Errorf("pick a valid sample record"))
		}
	case "select":
		ref, ok := a.Ref("definition")
		if !ok {
			return rs.Fail(fmt.Errorf("supply a definition reference"))
		}
		err = d.selectRef(ref)
		if err == nil && d.catalogID != "" {
			rs = rs.WithScreen(rs.Screen().UpdateRegion(d.catalogID, func(r values.Region) values.Region {
				return r.FocusChoice(ref)
			}))
		}
	case "tab":
		if idx, ok := a["index"]; ok {
			if n := (values.Args{"index": idx}).Int("index", d.active); n >= 0 && n < len(d.tabs) {
				d.active = n
			}
		} else {
			d.active = (d.active + 1) % len(d.tabs)
		}
		err = d.list(d.current.Ref())
	case "move":
		if d.panel != "" {
			d.offset = max(0, d.offset+a.Int("delta", 1))
			return d.show(p, rs)
		}
		if n := len(d.rows()); n > 0 {
			d.cursor = (d.cursor + n + a.Int("delta", 1)%n) % n
		}
		return d.show(p, rs)
	case "back":
		if d.panel != "" {
			d.panel = ""
		} else if n := len(d.path); n > 0 {
			d.path, d.cursor, d.positions = d.path[:n-1], d.positions[n-1], d.positions[:n-1]
		} else {
			err = d.list(d.current.Ref())
		}
	case "enter", "edit":
		if d.current.Ref().IsZero() {
			if d.cursor < len(d.choices) {
				err = d.selectRef(d.choices[d.cursor].Ref())
			}
		} else if field, ok := d.selected(""); ok {
			if action == "enter" && isContainerValue(field.Value) {
				d.path = append(slices.Clone(d.path), field.Name)
				d.positions = append(slices.Clone(d.positions), d.cursor)
				d.cursor = 0
			} else if field.IsToggle() {
				err = d.setFieldValue(field, field.ToggleValue())
			} else {
				return d.prompt(rs, "set", field.Name, field.DisplayText())
			}
		}
	case "set":
		field, ok := d.selected(a.String("field", ""))
		if !ok {
			return rs.Fail(fmt.Errorf("select a field"))
		}
		value, e := field.ParseText(a.String("value", ""))
		if ref, ok := value.(values.Ref); ok {
			if _, typed := field.Value.(values.Ref); !typed {
				value = field.RefText(ref)
			}
		}
		if e != nil {
			return rs.Fail(e)
		}
		err = d.setFieldValue(field, value)
	case "diff":
		if d.panel == "diff" {
			d.panel = ""
		} else {
			d.panel = "diff"
		}
		return d.show(p, rs)
	case "json":
		if d.panel == "code" || d.panel == "json" {
			d.panel = ""
		} else {
			d.panel = "code"
		}
		return d.show(p, rs)
	case "panel":
		next := strings.ToLower(strings.TrimSpace(a.String("panel", a.String("view", a.String("value", "")))))
		switch next {
		case "", "show":
			d.panel = ""
		case "edit", "canvas":
			d.panel = next
		case "diff":
			if d.panel == "diff" {
				d.panel = ""
			} else {
				d.panel = "diff"
			}
		case "code", "json":
			d.panel = "code"
		default:
			return rs.Fail(fmt.Errorf("unknown studio panel %q (want show, edit, diff, code, or canvas)", next))
		}
		return d.show(p, rs)
	case "new":
		kind := strings.TrimSpace(a.String("kind", ""))
		if kind == "" && d.active >= 0 && d.active < len(d.tabs) {
			kind = d.tabs[d.active].Kind
		}
		if kind == "" {
			return rs.Fail(fmt.Errorf("active tab has no definition kind to create"))
		}
		fields := starterFieldsForKind(kind, strings.TrimSpace(a.String("id", "")), strings.TrimSpace(a.String("title", "")))
		if extra, ok := a["fields"].(values.Map); ok {
			maps.Copy(fields, extra)
		} else if extra, ok := a["fields"].(map[string]any); ok {
			maps.Copy(fields, extra)
		}
		created, e := d.sandbox.Create(kind, fields)
		if e != nil {
			return rs.Fail(e)
		}
		if idx := d.studioTabIndexForKind(kind); idx >= 0 {
			d.active = idx
		}
		d.current, d.path, d.positions, d.cursor, d.panel, d.hasCanvas = created, nil, nil, 0, "", false
		d.preview = created.Ref()
		d.sample = values.Page{}
		d.pinned = false
		if isCanvasEditableKind(created.Kind()) {
			d.canvas = d.ensureCanvasFor(created)
			d.hasCanvas = true
			d.canvasRef = created.Ref()
			if d.target != "" {
				rs = rs.WithScreen(rs.Screen().FocusRegion(d.target))
			}
		}
		d.notice, d.noticeTone = "Staged new "+created.Ref().String(), "success"
	case "copyDraft":
		target := d.current.Ref()
		if explicit, ok := a.Ref("definition"); ok {
			target = explicit
		}
		copied, e := d.sandbox.CopyDraft(target)
		if e != nil {
			return rs.Fail(e)
		}
		if idx := d.studioTabIndexForKind(copied.Kind()); idx >= 0 {
			d.active = idx
		}
		d.current, d.path, d.positions, d.cursor, d.panel, d.hasCanvas = copied, nil, nil, 0, "", false
		d.notice, d.noticeTone = fmt.Sprintf("Working copy %s (origin %s)", copied.Ref(), target), "info"
	case "promote":
		target := d.current.Ref()
		if explicit, ok := a.Ref("definition"); ok {
			target = explicit
		}
		promoted, e := d.sandbox.PromoteRef(p, target)
		if e != nil {
			return rs.Fail(e)
		}
		d.current, d.path, d.positions, d.cursor = d.sandbox.project(promoted), nil, nil, 0
		d.notice, d.noticeTone = "Promoted to "+promoted.Ref().String(), "success"
		rs = rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()))
	case "save", "copy":
		if action == "copy" && a.Bool("draft", false) {
			copied, e := d.sandbox.CopyDraft(d.current.Ref())
			if e != nil {
				return rs.Fail(e)
			}
			d.current, d.path, d.positions, d.cursor = copied, nil, nil, 0
			d.notice = "Working copy " + copied.Ref().String()
			break
		}
		id := ""
		if action == "copy" {
			if _, ok := a["value"]; !ok {
				return d.prompt(rs, "copy", "Save copy as", "")
			}
			id = strings.TrimSpace(a.String("value", ""))
			if id == "" {
				return rs.Fail(fmt.Errorf("enter a new ID"))
			}
		}
		err = d.save(p, id)
		if err == nil {
			d.notice, d.noticeTone = "Saved "+d.current.Ref().String(), "success"
			rs = rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()))
		}
	case "saveAll":
		saved, e := d.sandbox.SaveAll(p)
		if e != nil {
			return rs.Fail(e)
		}
		if !d.current.Ref().IsZero() {
			if refreshed, loadErr := d.sandbox.Load(d.sandbox.origin(d.current.Ref())); loadErr == nil {
				d.current = refreshed
			}
		}
		d.path, d.positions, d.cursor = nil, nil, 0
		d.notice, d.noticeTone = fmt.Sprintf("Saved %d definitions", len(saved)), "success"
		rs = rs.WithScreen(rs.Screen().AtRev(p.reader.Rev()))
	case "pin":
		d.pinned = !d.pinned
	case "undo":
		d.sandbox.Undo()
		d.path, d.positions, d.cursor, d.hasCanvas = nil, nil, 0, false
	case "redo":
		d.sandbox.Redo()
		d.path, d.positions, d.cursor, d.hasCanvas = nil, nil, 0, false
	case "replay":
		_, total := d.sandbox.HistoryPos()
		d.sandbox.Replay(total)
		d.path, d.positions, d.cursor, d.hasCanvas = nil, nil, 0, false
	case "frame":
		if err = d.stepFrame(p, a.Int("delta", -1)); err == nil {
			if frame, ok := p.frames.Frame(d.frame); ok {
				d.notice = frame.Summary()
			}
			d.path, d.positions, d.cursor, d.lastProbe, d.hasCanvas = nil, nil, 0, nil, false
			if d.innerHostID != "" {
				rs = rs.WithScreen(p.mountStudioInnerTabs(rs.Screen(), &d))
			}
		}
	case "discard":
		d.sandbox.DiscardAll()
		d.path, d.positions, d.cursor, d.panel, d.lastDryRun, d.lastProbe, d.hasCanvas = nil, nil, 0, "", nil, nil, false
		d.notice, d.noticeTone = "All drafts discarded", "info"
	case "probe":
		if _, ok := a["value"]; !ok {
			return d.prompt(rs, "probe", "Test preview keys", "")
		}
		keysStr := a.String("value", "")
		probe := d.runProbe(p, rs.Screen().Size(), strings.Fields(keysStr))
		d.lastProbe = &probe
		d.notice = keysStr + " · " + probe.summary
		d.refreshWithSize(p, rs.Screen().Size())
		return d.show(p, rs)
	case "testVerb":
		err = d.handleTestVerb(p, a, rs.Screen().Size())
	case "rebind":
		if _, hasVal := a["value"]; !hasVal {
			if _, hasKeys := a["keys"]; !hasKeys && d.current.Kind() == "binding" {
				return d.prompt(rs, "rebind", "Rebind keys (space-separated)", d.current.Field("keys").DisplayText())
			}
		}
		err = d.handleRebind(a)
	case "toggleUnbind":
		err = d.handleToggleUnbind(a)
	case "toggleCatalog":
		d.catalogVisible = !d.catalogVisible
		if d.catalogID != "" {
			rs = rs.WithScreen(rs.Screen().UpdateRegion(d.catalogID, func(r values.Region) values.Region {
				return r.WithViewParams(values.Map{"collapsed": !d.catalogVisible})
			}))
		}
		return d.show(p, rs)
	case "scrollPreview":
		if a.Bool("top", false) {
			d.previewScroll = 0
		} else {
			d.previewScroll = max(0, d.previewScroll+a.Int("delta", 1))
		}
		return d.show(p, rs)
	}

	shouldRefresh := action == "undo" || action == "redo" || action == "replay" || action == "discard" || action == "refresh" || action == "frame"
	if err == nil && shouldRefresh && !d.current.Ref().IsZero() {
		d.current, err = d.sandbox.Load(origin)
		if err != nil && (action == "frame" || action == "undo" || action == "discard") {
			err = d.list(values.Ref{})
		}
	}
	if err != nil {
		return rs.Fail(err)
	}
	d.refreshWithSize(p, rs.Screen().Size())
	if shouldRefresh && d.current.Ref().IsZero() {
		if err := d.list(listed); err != nil {
			return rs.Fail(err)
		}
	}
	return d.show(p, rs)
}

func (d *designer) save(p *Prototype, id string) error {
	if d.current.Ref().IsZero() {
		return fmt.Errorf("choose a definition first")
	}
	if id != "" {
		next, err := d.sandbox.SaveAsRef(p, d.current.Ref(), id)
		if err != nil {
			return err
		}
		if err := d.read(p, 0); err != nil {
			return err
		}
		return d.selectRef(next.Ref())
	}
	saved, err := d.sandbox.SaveRef(p, d.current.Ref())
	if err != nil {
		return err
	}
	d.current, d.path, d.positions, d.cursor = d.sandbox.project(saved), nil, nil, 0
	return nil
}

func (d designer) prompt(rs values.RunState, action, label, value string) values.RunState {
	return rs.Invoke(values.Command{
		Verb: "input.open",
		Args: values.Args{"label": label, "initial": value, "submitVerb": "designer." + action, "submitField": "value"},
	})
}

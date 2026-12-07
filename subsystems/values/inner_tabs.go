package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func (r Region) HasInnerTabs() bool { return r.hasInnerTabs }
func (r Region) InnerTabs() TabBar  { return r.innerTabs }
func (r Region) ScopeRef() Ref      { return r.innerScope }
func (r Region) TargetPanes() []Ref { return slices.Clone(r.targetPanes) }
func (r Region) ProjectRef() Ref    { return r.projectRef }

func (r Region) handlesScopeKind(kind string) bool {
	return kind != "" && (kind == r.scopeKind || slices.Contains(r.scopeKinds, kind))
}

func (r Region) scopeViewFor(kind string) string {
	if view := r.scopeViews[kind]; view != "" {
		return view
	}
	if kind == r.scopeKind && r.scopeView != "" {
		return r.scopeView
	}
	return "show"
}

// FocusedTabTarget returns the tab host named by the focused region.
func (s Screen) FocusedTabTarget() string {
	page, source := s.Top().Page().FocusedLeaf()
	if host, ok := page.RegionByID(source.tabTarget); ok && host.HasInnerTabs() {
		return host.ID()
	}
	return ""
}

// OpenTargetTab opens a child at the originating host. A host on an inactive
// tab is updated there so launch completion preserves the user's focus.
func (s Screen) OpenTargetTab(target string, child Page) Screen {
	if target == "" {
		return s.OpenTab(child)
	}
	open := func(page Page) Page {
		return page.UpdateRegion(target, func(host Region) Region {
			return host.activateInnerTab(host.InnerTabs().open(child.withDefaultFocus()))
		}).Focus(target)
	}
	layers := s.Layers()
	for i := len(layers) - 1; i >= 0; i-- {
		if next, found := layers[i].Page().updateContainingPage(target, open); found {
			layers[i] = NewLayer(layers[i].Z(), next)
			s.layers.layers = layers
			if i == 0 {
				s.tabs = s.tabs.withActivePage(next)
			}
			return s
		}
	}
	pages := s.tabs.Pages()
	for i, page := range pages {
		if next, found := page.updateContainingPage(target, open); found {
			pages[i] = next
			s.tabs.pages = pages
			return s
		}
	}
	return s.OpenTab(child)
}

// focusTabReturn moves from a focused child to its configured sibling region.
func (p Page) focusTabReturn() (Page, bool) {
	host, _ := p.FocusedRegion()
	if child, ok := host.InnerTabs().ActivePage(); ok {
		if next, moved := child.focusTabReturn(); moved {
			return p.withChildPage(host, next), true
		}
		if region, ok := p.RegionByID(host.tabReturn); ok {
			return p.Focus(region.ID()), true
		}
	}
	return p, false
}

// WorkspaceScope returns the first tab host's current record scope.
func (p Page) WorkspaceScope() Ref {
	for _, region := range p.Regions() {
		if scope := region.ScopeRef(); !scope.IsZero() {
			return scope
		}
	}
	return Ref{}
}

// seedInnerTabs opens the persisted or most active/recent scope record on each
// linked navigation source, retaining the page's configured initial focus.
func (p Page) seedInnerTabs() (Page, error) {
	for _, source := range p.Regions() {
		host, ok := p.RegionByID(source.tabTarget)
		if !ok || !host.HasInnerTabs() || host.scopeKind == "" || host.InnerTabs().Len() != 0 {
			continue
		}
		if host.scopeKind != "pane" && p.Settings() != nil && p.Reader() != nil {
			if scopeStr := strings.TrimSpace(p.Settings().String("portal.activeScope", "")); scopeStr != "" {
				if ref, ok := ParseRef(scopeStr); ok && (ref.Kind == "project" || ref.Kind == "task") {
					if rec, err := p.Reader().Load(ref); err == nil {
						next, err := p.openProjectTabWithPersist(host, rec, false)
						if err != nil {
							return p, err
						}
						p = next
						continue
					}
				}
			}
		}
		record, found := p.pickSeedRecord(source, host.scopeKind)
		if !found && host.scopeKind != "pane" && host.handlesScopeKind("pane") {
			record, found = p.pickSeedRecord(source, "pane")
		}
		if found {
			var next Page
			var err error
			if record.Kind() == "project" && host.handlesScopeKind("project") {
				next, err = p.openProjectTabWithPersist(host, record, false)
			} else {
				next, err = p.openInnerTab(host, record, false)
			}
			if err != nil {
				return p, err
			}
			p = next
		}
	}
	return p, nil
}

func (p Page) pickSeedRecord(source Region, scopeKind string) (Record, bool) {
	var fallback Record
	hasFallback := false
	for _, record := range source.Nav().Items().Items() {
		if record.Kind() != scopeKind {
			continue
		}
		if !hasFallback {
			fallback = record
			hasFallback = true
		}
		if source.source.HasRelatedRecords(record, p.Route(), p.Reader()) {
			return record, true
		}
	}
	return fallback, hasFallback
}

func (p Page) openInnerTab(host Region, record Record, forceScope bool) (Page, error) {
	return p.openInnerTabWithOptions(host, record, forceScope, false)
}

func (p Page) openInnerTabWithOptions(host Region, record Record, forceScope, replaceRoot bool) (Page, error) {
	if p.Loader() == nil {
		return p, fmt.Errorf("region %s: no page loader", host.ID())
	}
	route, err := p.DefaultRoute(record)
	if err != nil {
		return p, err
	}
	tabs := host.InnerTabs()
	if host.scopeView != "" || len(host.scopeViews) > 0 {
		return p.openScopedTabWithOptions(host, record, route, forceScope, replaceRoot)
	}
	if active, ok := tabs.activate(route.Key()); ok {
		tabs = active
	} else {
		child, err := p.Loader().Open(route)
		if err != nil {
			return p, err
		}
		child.tabSubject = record.Ref()
		tabs = tabs.open(child)
	}
	return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.activateInnerTab(tabs) }), nil
}

func (r Region) activateInnerTab(tabs TabBar) Region {
	r.innerTabs = tabs
	if page, ok := tabs.ActivePage(); ok && (r.handlesScopeKind(page.tabSubject.Kind) || (!r.projectRef.IsZero() && page.tabSubject == r.projectRef)) {
		r.innerScope = page.tabSubject
		if page.tabSubject.Kind == "project" {
			r.projectRef = page.tabSubject
		}
	}
	return r
}

func (p Page) syncInnerCollections() (Page, error) {
	for _, host := range p.Regions() {
		tabs := host.InnerTabs()
		child, ok := tabs.ActivePage()
		if !ok {
			continue
		}
		next, err := child.Refresh()
		if err != nil {
			return p, err
		}
		p = p.withChildPage(host, p.syncScopedQuery(host, next))
	}
	return p, nil
}

func (r Region) innerTabCapabilities() []Capability {
	var caps []Capability
	if (r.tabTarget != "" && r.source.Seed != nil) || (r.HasInnerTabs() && r.scopeKind != "") {
		caps = append(caps, Capability{
			Name: "region.pickTab", Hint: "choose a tab subject", Owner: r.Ref(),
			Apply: r.pickTab,
		})
	}
	if r.tabTarget != "" || r.HasInnerTabs() {
		caps = append(caps, Capability{
			Name: "region.openTab", Hint: "open selection", Owner: r.Ref(),
			Apply: r.openTab,
		})
	}
	if (r.tabTarget != "" && r.mode == "portal-nav") || (r.HasInnerTabs() && r.activeTabIsPane()) {
		caps = append(caps, Capability{
			Name: "portal.toggleLive", Hint: "toggle live/home", Owner: r.Ref(),
			Apply: r.toggleLiveTab,
		})
	}
	if r.InnerTabs().Len() > 1 || r.tabTarget != "" {
		caps = append(caps,
			r.innerTabAction("region.nextInnerTab", "next inner tab", func(tabs TabBar) TabBar { return tabs.moved(1) }),
			r.innerTabAction("region.prevInnerTab", "previous inner tab", func(tabs TabBar) TabBar { return tabs.moved(-1) }),
		)
	}
	if r.canCloseInnerTab() {
		caps = append(caps, Capability{
			Name: "region.closeInnerTab", Hint: "close inner tab", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				var projectRef Ref
				var targets []Ref
				var closedPane bool
				screen := rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
					closed, ok := cur.InnerTabs().ActivePage()
					closedPane = ok && closed.tabSubject.Kind == "pane" && slices.Contains(cur.targetPanes, closed.tabSubject)
					next := cur.closeActiveInnerTab()
					projectRef = next.projectRef
					targets = slices.Clone(next.targetPanes)
					return next
				})
				if closedPane && !projectRef.IsZero() {
					if ref, saved, ok := persistTargetPanes(rs.Screen().Top().Page().Reader(), projectRef, targets); ok {
						screen = screen.refreshRecord(ref, saved)
					}
				}
				return rs.WithScreen(screen)
			},
		})
	}
	return caps
}

func (r Region) activeTabIsPane() bool {
	active, ok := r.InnerTabs().ActivePage()
	return ok && active.tabSubject.Kind == "pane"
}

func (r Region) toggleLiveTab(rs RunState, _ Args) RunState {
	targetID := r.tabTarget
	if targetID == "" && r.HasInnerTabs() {
		targetID = r.ID()
	}
	var failed error
	screen := rs.Screen().updateContainingPage(r.ID(), func(page Page) Page {
		host, ok := page.RegionByID(targetID)
		if !ok || !host.HasInnerTabs() {
			return page
		}
		active, ok := host.InnerTabs().ActivePage()
		if !ok || active.tabSubject.Kind != "pane" {
			return page
		}
		ref := active.tabSubject
		route := Route{View: host.scopeViewFor("pane"), Ref: &ref}
		if active.Route().View != "terminal" {
			route = Route{View: "terminal", Ref: &ref, Params: Map{"mode": TerminalInputMode}}
		}
		next, err := page.openScopedTab(host, Record{}, route, false)
		failed = err
		return next.Focus(host.ID())
	})
	if failed != nil {
		return rs.Fail(failed)
	}
	return rs.WithScreen(screen)
}

func (r Region) closeActiveInnerTab() Region {
	tabs := r.InnerTabs()
	closed, ok := tabs.ActivePage()
	next := r.activateInnerTab(tabs.closeActive())
	if ok && closed.tabSubject.Kind == "pane" && slices.Contains(next.targetPanes, closed.tabSubject) {
		next.targetPanes = slices.DeleteFunc(slices.Clone(next.targetPanes), func(ref Ref) bool {
			return ref == closed.tabSubject
		})
		if next.innerTabs.Len() > 0 && next.innerTabs.pages[0].Route().View == "portal_panes" {
			pages := next.innerTabs.Pages()
			pages[0] = pages[0].precheckRegions(next.targetPanes)
			next.innerTabs = NewTabBar(pages, next.innerTabs.Active())
		}
		if !next.projectRef.IsZero() {
			saved := maps.Clone(next.projectTargetPanes)
			if saved == nil {
				saved = make(map[Ref][]Ref)
			}
			saved[next.projectRef] = slices.Clone(next.targetPanes)
			next.projectTargetPanes = saved
		}
	}
	return next
}

func (r Region) canCloseInnerTab() bool {
	tabs := r.InnerTabs()
	page, ok := tabs.ActivePage()
	isRootScope := !r.projectRef.IsZero() && page.tabSubject == r.projectRef
	return ok && (tabs.Active() != 0 || r.scopeKind == "" || (!r.handlesScopeKind(page.tabSubject.Kind) && !isRootScope))
}

func (r Region) openTab(rs RunState, args Args) RunState {
	if view := args.String("view", ""); view != "" {
		return r.openTabRoute(rs, Route{View: view})
	}
	record, ok := r.Selected()
	if !ok {
		return rs
	}
	if action, ok := record.Field("action").Value.(Command); ok {
		action.Owner = r.Ref()
		return rs.Invoke(action)
	}
	if depthControl, _ := record.Field("depthControl").AsBool(); depthControl {
		return rs
	}
	return r.openTabRecord(rs, record)
}

func (r Region) openTabRoute(rs RunState, route Route) RunState {
	targetID := r.tabTarget
	if targetID == "" && r.HasInnerTabs() {
		targetID = r.ID()
	}
	var failed error
	screen := rs.Screen().updateContainingPage(r.ID(), func(page Page) Page {
		host, ok := page.RegionByID(targetID)
		if !ok || !host.HasInnerTabs() {
			failed = fmt.Errorf("region %s: %s is not a tab host", r.ID(), targetID)
			return page
		}
		ref := host.ScopeRef()
		if route.View == "portal_panes" && !host.projectRef.IsZero() {
			ref = host.projectRef
		}
		if !ref.IsZero() {
			route.Ref = &ref
		}
		next, err := page.openScopedTab(host, Record{}, route, false)
		failed = err
		return next.Focus(host.ID())
	})
	if failed != nil {
		return rs.Fail(failed)
	}
	return rs.WithScreen(screen)
}

func (r Region) openTabRecord(rs RunState, record Record) RunState {
	return r.openTabRecordWithScope(rs, record, false)
}

func (r Region) openTabRecordWithScope(rs RunState, record Record, forceScope bool) RunState {
	return r.openTabRecordWithOptions(rs, record, forceScope, false)
}

func (r Region) openTabRecordWithOptions(rs RunState, record Record, forceScope, replaceRoot bool) RunState {
	targetID := r.tabTarget
	if targetID == "" && r.HasInnerTabs() {
		targetID = r.ID()
	}
	var failed error
	screen := rs.Screen().updateContainingPage(r.ID(), func(page Page) Page {
		host, ok := page.RegionByID(targetID)
		if !ok || !host.HasInnerTabs() {
			failed = fmt.Errorf("region %s: %s is not a tab host", r.ID(), targetID)
			return page
		}
		next, err := page.openInnerTabWithOptions(host, record, forceScope, replaceRoot)
		failed = err
		return next.Focus(host.ID())
	})
	if failed != nil {
		return rs.Fail(failed)
	}
	return rs.WithScreen(screen)
}

func (r Region) pickTab(rs RunState, args Args) RunState {
	reader := rs.Screen().Top().Page().Reader()
	spec := QuerySpec{Kind: r.scopeKind, SortBy: "updatedAt", Desc: true}
	if r.source.Seed != nil {
		spec = *r.source.Seed
	}
	if spec.SortBy == "" {
		spec.SortBy = "updatedAt"
		spec.Desc = true
	}
	kinds := args.Strings("kinds")
	if len(kinds) == 0 {
		if kind := args.String("kind", ""); kind != "" {
			kinds = []string{kind}
		} else if spec.Kind != "" {
			kinds = []string{spec.Kind}
		}
	}
	emptyField := args.String("emptyField", "")
	relatedKind := args.String("relatedKind", "")
	filterSetting := args.String("filterSetting", "")
	onlyRelated := false
	if filterSetting != "" && reader != nil {
		if setting, err := reader.Load(Ref{Kind: "setting", ID: filterSetting}); err == nil {
			onlyRelated, _ = setting.Field("value").AsBool()
		}
	}
	items, err := queryPickTabItems(reader, spec, kinds, emptyField, relatedKind)
	if err != nil {
		return rs.Fail(err)
	}
	baseTitle := args.String("title", "Open tab")
	title := baseTitle
	if filterSetting != "" {
		title = pickerTitleWithFilter(baseTitle, onlyRelated)
	}
	params := Map{"title": title, "items": items}
	if mode := args.String("mode", ""); mode != "" {
		params["mode"] = mode
	}
	forceScope := args.Bool("scope", false)
	replaceRoot := args.Bool("replaceRoot", false)
	return r.pickCollectionValueWith(rs, args.String("picker", ""), params, func(page Page) Page {
		if onlyRelated && relatedKind != "" {
			field := relatedCountField(relatedKind)
			page = page.UpdateRegion(page.FocusID(), func(cur Region) Region {
				cur.nav = cur.nav.WithFilter(cur.nav.Filter().WithPredicate(PropertyPredicate{Field: field, Op: "neq", Value: "0"}))
				return cur
			})
		}
		return page
	}, func(state RunState, picked Record) RunState {
		return r.openTabRecordWithOptions(state.WithScreen(state.Screen().Pop()), picked, forceScope, replaceRoot)
	})
}

func queryPickTabItems(reader GraphReader, spec QuerySpec, kinds []string, emptyField, relatedKind string) ([]Record, error) {
	if len(kinds) == 0 {
		res, err := reader.Query(spec)
		if err != nil {
			return nil, err
		}
		return filterAndAnnotatePickItems(reader, res.Items(), emptyField, relatedKind, false), nil
	}
	var out []Record
	seen := make(map[Ref]bool)
	multi := len(kinds) > 1
	for _, kind := range kinds {
		q := spec
		q.Kind = kind
		res, err := reader.Query(q)
		if err != nil {
			return nil, err
		}
		for _, rec := range filterAndAnnotatePickItems(reader, res.Items(), emptyField, relatedKind, multi) {
			if seen[rec.Ref()] {
				continue
			}
			seen[rec.Ref()] = true
			out = append(out, rec)
		}
	}
	return out, nil
}

func filterAndAnnotatePickItems(reader GraphReader, items []Record, emptyField, relatedKind string, multiKind bool) []Record {
	var out []Record
	for _, rec := range items {
		if emptyField != "" && !rec.Field(emptyField).isEmpty() {
			continue
		}
		if relatedKind != "" || multiKind {
			rec = annotatePickItem(reader, rec, relatedKind, multiKind)
		}
		out = append(out, rec)
	}
	return out
}

func annotatePickItem(reader GraphReader, rec Record, relatedKind string, multiKind bool) Record {
	raw := maps.Clone(rec.Raw())
	if raw == nil {
		raw = Map{}
	}
	schema := rec.Schema()
	if multiKind && raw["badge"] == nil {
		raw["badge"] = rec.Kind()
	}
	if relatedKind != "" {
		count := countRelatedForPicker(reader, rec, relatedKind)
		countField := relatedCountField(relatedKind)
		raw[countField] = count
		label := fmt.Sprintf("%d %s", count, relatedKind)
		if count != 1 {
			label = fmt.Sprintf("%d %ss", count, relatedKind)
		}
		desc := rec.Field("description").DisplayText()
		if desc != "" {
			raw["description"] = fmt.Sprintf("%s · %s · %s", label, rec.Ref(), desc)
		} else {
			raw["description"] = fmt.Sprintf("%s · %s", label, rec.Ref())
		}
		if _, ok := schema.FieldDef(countField); !ok {
			schema.Fields = append(slices.Clone(schema.Fields), Field{Name: countField, Label: countField, Kind: FieldNumber})
		}
	}
	return NewRecord(rec.Ref(), schema, raw, reader, nil).WithDefaultRoute(rec.DefaultRoute())
}

func countRelatedForPicker(reader GraphReader, rec Record, relatedKind string) int {
	if reader == nil || rec.Ref().IsZero() {
		return 0
	}
	if relatedKind == "pane" {
		return len(scopePanes(rec, reader))
	}
	related, err := reader.Related(rec.Ref(), relatedKind)
	if err != nil {
		return 0
	}
	return len(related)
}

func relatedCountField(kind string) string {
	return kind + "Count"
}

func (p Page) openScopedTab(host Region, record Record, route Route, forceScope bool) (Page, error) {
	return p.openScopedTabWithOptions(host, record, route, forceScope, false)
}

func (p Page) openScopedTabWithOptions(host Region, record Record, route Route, forceScope, replaceRoot bool) (Page, error) {
	tabs := host.InnerTabs()
	if !record.Ref().IsZero() && (replaceRoot || (record.Kind() == "project" && (forceScope || host.handlesScopeKind("project")))) {
		return p.openProjectTab(host, record)
	}
	if !record.Ref().IsZero() && (forceScope || host.handlesScopeKind(record.Kind())) {
		for i, child := range tabs.pages {
			if child.tabSubject == record.Ref() {
				tabs.active = i
				return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.activateInnerTab(tabs) }), nil
			}
		}
		route = record.Route(host.scopeViewFor(record.Kind()))
		child, err := p.Loader().Open(route)
		if err != nil {
			return p, err
		}
		child.tabSubject, child.tabTitle = record.Ref(), record.Title()
		tabs = tabs.open(child)
		return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.activateInnerTab(tabs) }), nil
	}
	current, ok := tabs.ActivePage()
	if !ok {
		return p, nil
	}
	if route.View == "portal_panes" && !host.projectRef.IsZero() {
		ref := host.projectRef
		route.Ref = &ref
	}
	if current.Route().Key() == route.Key() {
		return p, nil
	}
	var child Page
	var found bool
	if route.View != "portal_panes" {
		child, found = current.tabViews[route.Key()]
	}
	if !found {
		var err error
		child, err = p.Loader().Open(route)
		if err != nil {
			return p, err
		}
	}
	if route.View == "portal_panes" {
		child = child.precheckRegions(host.targetPanes)
	}
	child.tabSubject, child.tabTitle = current.tabSubject, current.tabTitle
	child.tabViews = make(map[string]Page, len(current.tabViews)+1)
	maps.Copy(child.tabViews, current.tabViews)
	delete(child.tabViews, route.Key())
	if current.Route().View != "portal_panes" {
		saved := current
		saved.tabViews = nil
		child.tabViews[current.Route().Key()] = saved
	}
	return p.withChildPage(host, child), nil
}

func (p Page) openProjectTab(host Region, project Record) (Page, error) {
	return p.openProjectTabWithPersist(host, project, true)
}

func (p Page) openProjectTabWithPersist(host Region, project Record, persist bool) (Page, error) {
	tabs := host.InnerTabs()
	savedByProject := maps.Clone(host.projectTargetPanes)
	if savedByProject == nil {
		savedByProject = make(map[Ref][]Ref)
	}
	if !host.projectRef.IsZero() {
		savedByProject[host.projectRef] = slices.Clone(host.targetPanes)
	}
	if tabs.Len() > 0 && tabs.pages[0].tabSubject == project.Ref() {
		tabs.active = 0
		if tabs.pages[0].Route().View != host.scopeViewFor(project.Kind()) {
			tabs.pages[0] = p.restoreOverviewTab(host, tabs.pages[0])
		}
		if tabs.pages[0].Route().View == "portal_panes" {
			tabs.pages[0] = tabs.pages[0].precheckRegions(host.targetPanes)
		}
		if persist {
			persistSetting(p.Reader(), "portal.activeScope", project.Ref().String())
		}
		return p.UpdateRegion(host.ID(), func(cur Region) Region {
			cur.projectTargetPanes = savedByProject
			return cur.activateInnerTab(tabs)
		}), nil
	}
	child, err := p.Loader().Open(project.Route(host.scopeViewFor(project.Kind())))
	if err != nil {
		return p, err
	}
	child.tabSubject, child.tabTitle = project.Ref(), project.Title()
	nextTargets, hasMemory := savedByProject[project.Ref()]
	if !hasMemory {
		nextTargets = filterExistingPanes(p.Reader(), readSavedTargetPanesForScope(p.Reader(), project.Ref()))
		if len(nextTargets) > 0 {
			savedByProject[project.Ref()] = slices.Clone(nextTargets)
		}
	} else {
		nextTargets = slices.Clone(nextTargets)
	}
	if child.Route().View == "portal_panes" {
		child = child.precheckRegions(nextTargets)
	}
	pages, err := p.buildSyncedTabs(host, child, tabs.pages, nextTargets)
	if err != nil {
		return p, err
	}
	if persist {
		persistSetting(p.Reader(), "portal.activeScope", project.Ref().String())
	}
	nextTabs := NewTabBar(pages, 0)
	return p.UpdateRegion(host.ID(), func(cur Region) Region {
		cur.projectRef = project.Ref()
		cur.targetPanes = nextTargets
		cur.projectTargetPanes = savedByProject
		return cur.activateInnerTab(nextTabs)
	}), nil
}

func (p Page) restoreOverviewTab(host Region, current Page) Page {
	if current.tabSubject.IsZero() {
		return current
	}
	ref := current.tabSubject
	route := Route{View: host.scopeViewFor(ref.Kind), Ref: &ref}
	if restored, ok := current.tabViews[route.Key()]; ok {
		restored.tabSubject, restored.tabTitle = current.tabSubject, current.tabTitle
		return restored
	}
	if p.Loader() == nil {
		return current
	}
	opened, err := p.Loader().Open(route)
	if err != nil {
		return current
	}
	opened.tabSubject, opened.tabTitle = current.tabSubject, current.tabTitle
	return opened
}

func (p Page) buildSyncedTabs(host Region, root Page, existing []Page, targets []Ref) ([]Page, error) {
	pages := []Page{root}
	byRef := make(map[Ref]Page, len(existing))
	for _, tab := range existing {
		if !tab.tabSubject.IsZero() && tab.tabSubject != root.tabSubject {
			if tab.Route().View == "portal_panes" {
				tab = p.restoreOverviewTab(host, tab)
			}
			byRef[tab.tabSubject] = tab
		}
	}
	for _, ref := range targets {
		if tab, ok := byRef[ref]; ok {
			pages = append(pages, tab)
			continue
		}
		if p.Reader() == nil || p.Loader() == nil {
			continue
		}
		rec, err := p.Reader().Load(ref)
		if err != nil {
			continue
		}
		tab, err := p.Loader().Open(rec.Route(host.scopeViewFor(ref.Kind)))
		if err != nil {
			return nil, err
		}
		tab.tabSubject, tab.tabTitle = rec.Ref(), rec.Title()
		pages = append(pages, tab)
	}
	return pages, nil
}

func (p Page) precheckRegions(refs []Ref) Page {
	for i := range p.regions {
		if p.regions[i].viewParams["multiSelect"] == true || p.regions[i].mode == "portal-panes" {
			p.regions[i].nav = p.regions[i].nav.WithChecked(refs...)
		}
	}
	return p
}

func applyTargetPanes(rs RunState, childRegionID string, checked []Ref) RunState {
	var failed error
	screen := rs.Screen().updateContainingPage(childRegionID, func(childPage Page) Page {
		// Find the Portal page hosting childPage inside an inner-tab region.
		return childPage
	})
	top := screen.Top().Page()
	updated, scopeRef, ok, err := top.applyTargetPanesToHost(childRegionID, checked)
	if err != nil {
		return rs.Fail(err)
	}
	if ok {
		if !scopeRef.IsZero() {
			if ref, saved, savedOK := persistTargetPanes(top.Reader(), scopeRef, checked); savedOK {
				updated = updated.refreshRecord(ref, saved.Record())
			}
		}
		screen = screen.withTop(updated)
		if synced, syncErr := screen.SyncCollections(); syncErr == nil {
			screen = synced
		} else {
			failed = syncErr
		}
	}
	if failed != nil {
		return rs.Fail(failed)
	}
	return rs.WithScreen(screen)
}

func (p Page) applyTargetPanesToHost(childRegionID string, checked []Ref) (Page, Ref, bool, error) {
	for _, host := range p.Regions() {
		if !host.HasInnerTabs() {
			continue
		}
		tabs := host.InnerTabs()
		active, ok := tabs.ActivePage()
		if !ok {
			continue
		}
		if _, owns := active.RegionByID(childRegionID); owns {
			if tabs.Len() == 0 {
				return p, host.projectRef, true, nil
			}
			root := tabs.pages[0]
			if root.Route().View == "portal_panes" && host.scopeViewFor(root.tabSubject.Kind) != "portal_panes" {
				root = p.restoreOverviewTab(host, root)
			}
			if root.Route().View == "portal_panes" {
				root = root.precheckRegions(checked)
			}
			pages, err := p.buildSyncedTabs(host, root, tabs.pages[1:], checked)
			if err != nil {
				return p, host.projectRef, true, err
			}
			nextTabs := NewTabBar(pages, 0)
			saved := maps.Clone(host.projectTargetPanes)
			if saved == nil {
				saved = make(map[Ref][]Ref)
			}
			if !host.projectRef.IsZero() {
				saved[host.projectRef] = slices.Clone(checked)
			}
			nextPage := p.UpdateRegion(host.ID(), func(cur Region) Region {
				cur.targetPanes = slices.Clone(checked)
				cur.projectTargetPanes = saved
				return cur.activateInnerTab(nextTabs)
			}).Focus(host.ID())
			return nextPage, host.projectRef, true, nil
		}
	}
	return p, Ref{}, false, nil
}

func persistSetting(reader GraphReader, key string, value any) (Ref, SaveResult, bool) {
	if reader == nil || key == "" {
		return Ref{}, SaveResult{}, false
	}
	rec, err := reader.Load(Ref{Kind: "setting", ID: key})
	if err != nil {
		return Ref{}, SaveResult{}, false
	}
	saved, err := rec.Set("value", value)
	if err != nil {
		return Ref{}, SaveResult{}, false
	}
	return rec.Ref(), saved, true
}

func persistTargetPanes(reader GraphReader, scopeRef Ref, panes []Ref) (Ref, SaveResult, bool) {
	if reader == nil || scopeRef.IsZero() {
		return Ref{}, SaveResult{}, false
	}
	rec, err := reader.Load(Ref{Kind: "setting", ID: "portal.targetPanes"})
	if err != nil {
		return Ref{}, SaveResult{}, false
	}
	nextMap := Map{}
	if existing, ok := rec.Field("value").Value.(Map); ok {
		maps.Copy(nextMap, existing)
	}
	strs := make([]string, 0, len(panes))
	for _, ref := range panes {
		if !ref.IsZero() {
			strs = append(strs, ref.String())
		}
	}
	nextMap[scopeRef.String()] = strs
	saved, err := rec.Set("value", nextMap)
	if err != nil {
		return Ref{}, SaveResult{}, false
	}
	return rec.Ref(), saved, true
}

func readSavedTargetPanesForScope(reader GraphReader, scopeRef Ref) []Ref {
	if reader == nil || scopeRef.IsZero() {
		return nil
	}
	rec, err := reader.Load(Ref{Kind: "setting", ID: "portal.targetPanes"})
	if err != nil {
		return nil
	}
	m, ok := rec.Field("value").Value.(Map)
	if !ok {
		return nil
	}
	rawList := stringList(m[scopeRef.String()])
	refs := make([]Ref, 0, len(rawList))
	for _, raw := range rawList {
		if ref, ok := ParseRef(raw); ok {
			refs = append(refs, ref)
		}
	}
	return refs
}

func filterExistingPanes(reader GraphReader, refs []Ref) []Ref {
	if reader == nil || len(refs) == 0 {
		return nil
	}
	var out []Ref
	seen := make(map[Ref]bool, len(refs))
	for _, ref := range refs {
		if ref.IsZero() || ref.Kind != "pane" || seen[ref] {
			continue
		}
		if _, err := reader.Load(ref); err == nil {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out
}

func (r Region) innerTabAction(verb, hint string, apply func(TabBar) TabBar) Capability {
	return Capability{
		Name: verb, Hint: hint, Owner: r.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			hostID := r.ID()
			if !r.HasInnerTabs() {
				hostID = rs.Screen().FocusedTabTarget()
			}
			if hostID == "" {
				return rs
			}
			return rs.WithScreen(rs.Screen().UpdateRegion(hostID, func(host Region) Region {
				if host.InnerTabs().Len() <= 1 {
					return host
				}
				return host.activateInnerTab(apply(host.InnerTabs()))
			}))
		},
	}
}

// Len reports the number of open pages.
func (t TabBar) Len() int { return len(t.pages) }

// ActivePage returns the active tab's page, if there is one.
func (t TabBar) ActivePage() (Page, bool) {
	if t.Active() < 0 || t.Active() >= len(t.pages) {
		return Page{}, false
	}
	return t.pages[t.Active()], true
}

func (t TabBar) activate(key string) (TabBar, bool) {
	for i, page := range t.pages {
		if key != "" && page.Route().Key() == key {
			t.active = i
			return t, true
		}
	}
	return t, false
}

func (t TabBar) moved(delta int) TabBar {
	next, _, _ := t.step(delta)
	return next
}

func (t TabBar) closeActive() TabBar {
	if _, ok := t.ActivePage(); !ok {
		return t
	}
	pages := slices.Delete(t.Pages(), t.active, t.active+1)
	return NewTabBar(pages, min(t.active, len(pages)-1))
}

// FocusedLeaf returns the page and region that own the current input focus.
func (p Page) FocusedLeaf() (Page, Region) {
	region, _ := p.FocusedRegion()
	if child, ok := region.InnerTabs().ActivePage(); ok {
		return child.FocusedLeaf()
	}
	return p, region
}

func (p Page) updateContainingPage(id string, fn func(Page) Page) (Page, bool) {
	if _, ok := p.RegionByID(id); ok {
		return fn(p), true
	}
	focused, _ := p.FocusedRegion()
	if next, found := p.updateChildContaining(focused, id, fn); found {
		return next, true
	}
	for _, host := range p.Regions() {
		if host.ID() == focused.ID() {
			continue
		}
		if next, found := p.updateChildContaining(host, id, fn); found {
			return next, true
		}
	}
	return p, false
}

func (p Page) updateChildContaining(host Region, id string, fn func(Page) Page) (Page, bool) {
	tabs := host.InnerTabs()
	if child, ok := tabs.ActivePage(); ok {
		if next, found := child.updateContainingPage(id, fn); found {
			return p.withChildPage(host, next), true
		}
	}
	return p, false
}

func (p Page) withChildPage(host Region, child Page) Page {
	return p.UpdateRegion(host.ID(), func(cur Region) Region {
		return cur.activateInnerTab(cur.InnerTabs().withActivePage(child))
	})
}

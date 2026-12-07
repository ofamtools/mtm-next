package values

import (
	"fmt"
	"maps"
	"slices"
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

// seedInnerTabs opens the most active/recent scope record on each linked
// navigation source, retaining the page's configured initial focus.
func (p Page) seedInnerTabs() (Page, error) {
	for _, source := range p.Regions() {
		host, ok := p.RegionByID(source.tabTarget)
		if !ok || !host.HasInnerTabs() || host.scopeKind == "" || host.InnerTabs().Len() != 0 {
			continue
		}
		record, found := p.pickSeedRecord(source, host.scopeKind)
		if !found && host.scopeKind != "pane" && host.handlesScopeKind("pane") {
			record, found = p.pickSeedRecord(source, "pane")
		}
		if found {
			next, err := p.openInnerTab(host, record, false)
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
	if p.Loader() == nil {
		return p, fmt.Errorf("region %s: no page loader", host.ID())
	}
	route := record.DefaultRoute()
	tabs := host.InnerTabs()
	if host.scopeView != "" || len(host.scopeViews) > 0 {
		return p.openScopedTab(host, record, route, forceScope)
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
	if page, ok := tabs.ActivePage(); ok && r.handlesScopeKind(page.tabSubject.Kind) {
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
	if r.InnerTabs().Len() > 1 {
		caps = append(caps,
			r.innerTabAction("region.nextInnerTab", "next inner tab", func(tabs TabBar) TabBar { return tabs.moved(1) }),
			r.innerTabAction("region.prevInnerTab", "previous inner tab", func(tabs TabBar) TabBar { return tabs.moved(-1) }),
		)
	}
	if r.canCloseInnerTab() {
		caps = append(caps, Capability{
			Name: "region.closeInnerTab", Hint: "close inner tab", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), Region.closeActiveInnerTab))
			},
		})
	}
	return caps
}

func (r Region) closeActiveInnerTab() Region {
	tabs := r.InnerTabs()
	closed, ok := tabs.ActivePage()
	next := r.activateInnerTab(tabs.closeActive())
	if ok && closed.tabSubject.Kind == "pane" && slices.Contains(next.targetPanes, closed.tabSubject) {
		next.targetPanes = slices.DeleteFunc(slices.Clone(next.targetPanes), func(ref Ref) bool {
			return ref == closed.tabSubject
		})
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
	return ok && (tabs.Active() != 0 || r.scopeKind == "" || !r.handlesScopeKind(page.tabSubject.Kind))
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
		next, err := page.openInnerTab(host, record, forceScope)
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
	if kind := args.String("kind", ""); kind != "" {
		spec.Kind = kind
	}
	if spec.SortBy == "" {
		spec.SortBy = "updatedAt"
		spec.Desc = true
	}
	records, err := reader.Query(spec)
	if err != nil {
		return rs.Fail(err)
	}
	forceScope := args.Bool("scope", false)
	return r.pickCollectionValue(rs, args.String("picker", ""), args.String("title", "Open tab"), records.Items(), func(state RunState, picked Record) RunState {
		return r.openTabRecordWithScope(state.WithScreen(state.Screen().Pop()), picked, forceScope)
	})
}

func (p Page) openScopedTab(host Region, record Record, route Route, forceScope bool) (Page, error) {
	tabs := host.InnerTabs()
	if record.Kind() == "project" && (forceScope || host.handlesScopeKind("project")) {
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
		if tabs.pages[0].Route().View == "portal_panes" {
			tabs.pages[0] = p.restoreOverviewTab(host, tabs.pages[0])
		}
		return p.UpdateRegion(host.ID(), func(cur Region) Region {
			cur.projectTargetPanes = savedByProject
			return cur.activateInnerTab(tabs)
		}), nil
	}
	child, err := p.Loader().Open(project.Route(host.scopeViewFor("project")))
	if err != nil {
		return p, err
	}
	child.tabSubject, child.tabTitle = project.Ref(), project.Title()
	nextTargets := slices.Clone(savedByProject[project.Ref()])
	pages, err := p.buildSyncedTabs(host, child, tabs.pages, nextTargets)
	if err != nil {
		return p, err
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
			return nil, err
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
	updated, ok, err := top.applyTargetPanesToHost(childRegionID, checked)
	if err != nil {
		return rs.Fail(err)
	}
	if ok {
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

func (p Page) applyTargetPanesToHost(childRegionID string, checked []Ref) (Page, bool, error) {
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
				return p, true, nil
			}
			root := tabs.pages[0]
			if root.Route().View == "portal_panes" {
				root = p.restoreOverviewTab(host, root)
			}
			pages, err := p.buildSyncedTabs(host, root, tabs.pages[1:], checked)
			if err != nil {
				return p, true, err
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
			return nextPage, true, nil
		}
	}
	return p, false, nil
}

func (r Region) innerTabAction(verb, hint string, apply func(TabBar) TabBar) Capability {
	return Capability{
		Name: verb, Hint: hint, Owner: r.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(host Region) Region {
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

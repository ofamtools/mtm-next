package values

import (
	"maps"
	"slices"
)

// CloseExitedPane removes terminal tabs bound to paneID while retaining a base
// tab and the existing overlay stack. Surviving tabs keep their own focus.
func (s Screen) CloseExitedPane(paneID string) (Screen, bool) {
	if paneID == "" {
		return s, false
	}
	tabs, closed := s.tabs.closeExitedPane(paneID, 1)
	layers := s.Layers()
	if closed {
		active, _ := tabs.ActivePage()
		layers[0] = layers[0].withPage(active.withDefaultFocus())
		s.tabs = tabs
	}
	for i := 1; i < len(layers); i++ {
		if page, changed := layers[i].Page().closeExitedInnerTabs(paneID); changed {
			layers[i] = layers[i].withPage(page)
			closed = true
		}
	}
	if closed {
		s.layers.layers = layers
	}
	return s, closed
}

func (tabs TabBar) closeExitedPane(paneID string, minimum int) (TabBar, bool) {
	pages, active := tabs.Pages(), tabs.Active()
	closed := false
	for i := len(pages) - 1; i >= 0; i-- {
		if len(pages) > minimum && pages[i].bindsPane(paneID) {
			pages = slices.Delete(pages, i, i+1)
			if i < active {
				active--
			}
			active = min(active, len(pages)-1)
			closed = true
			continue
		}
		if page, changed := pages[i].closeExitedInnerTabs(paneID); changed {
			pages[i] = page
			closed = true
		}
	}
	if !closed {
		return tabs, false
	}
	return TabBar{pages: pages, active: active}, true
}

func (p Page) closeExitedInnerTabs(paneID string) (Page, bool) {
	ref := Ref{Kind: "pane", ID: paneID}
	changed := false
	for _, host := range p.regions {
		prior := host.InnerTabs()
		tabs, closed := prior.closeExitedPane(paneID, 0)
		if !closed {
			continue
		}
		if tabs.Len() == 0 {
			if active, ok := prior.ActivePage(); ok && !active.tabSubject.IsZero() {
				subject := active.tabSubject
				route := Route{View: host.scopeViewFor(subject.Kind), Ref: &subject}
				if home, found := active.tabViews[route.Key()]; found && !home.bindsPane(paneID) {
					tabs = NewTabBar([]Page{home.withDefaultFocus()}, 0)
				}
			}
		}
		if host.ScopeRef() == ref {
			host.innerScope = Ref{}
		}
		host = host.activateInnerTab(tabs).withoutExitedTarget(ref)
		p = p.UpdateRegion(host.ID(), func(Region) Region { return host })
		if tabs.Len() == 0 && p.FocusID() == host.ID() {
			p = p.focusEmptyTabHost(host)
		}
		changed = true
	}
	return p, changed
}

func (p Page) focusEmptyTabHost(host Region) Page {
	if sibling, ok := p.RegionByID(host.tabReturn); ok {
		return p.Focus(sibling.ID())
	}
	for _, source := range p.regions {
		if source.tabTarget == host.ID() {
			return p.Focus(source.ID())
		}
	}
	return p
}

func (r Region) withoutExitedTarget(ref Ref) Region {
	if !slices.Contains(r.targetPanes, ref) {
		return r
	}
	r.targetPanes = slices.DeleteFunc(slices.Clone(r.targetPanes), func(target Ref) bool { return target == ref })
	if pages := r.innerTabs.Pages(); len(pages) > 0 && pages[0].Route().View == "portal_panes" {
		// precheckRegions edits the page's regions, which may be shared with
		// the previous Screen or another tab.
		pages[0].regions = pages[0].Regions()
		pages[0] = pages[0].precheckRegions(r.targetPanes)
		r.innerTabs = TabBar{pages: pages, active: r.innerTabs.Active()}
	}
	if !r.projectRef.IsZero() {
		r.projectTargetPanes = maps.Clone(r.projectTargetPanes)
		if r.projectTargetPanes == nil {
			r.projectTargetPanes = make(map[Ref][]Ref)
		}
		r.projectTargetPanes[r.projectRef] = slices.Clone(r.targetPanes)
	}
	return r
}

func (p Page) bindsPane(paneID string) bool {
	for id := range p.terminalPaneBindings {
		if id == paneID {
			return true
		}
	}
	return false
}

func (p Page) terminalPaneBindings(yield func(string) bool) {
	route := p.Route()
	if (route.View == "terminal" || route.View == "screen") && route.Ref != nil && route.Ref.ID != "" {
		if !yield(route.Ref.ID) {
			return
		}
	}
	for _, region := range p.regions {
		if id := region.PaneID(); id != "" && !yield(id) {
			return
		}
	}
}

// TerminalTabPaneIDs returns the panes bound to open tabs, including tabs whose
// terminal is not currently mounted in the active view.
func (s Screen) TerminalTabPaneIDs() []string {
	var ids []string
	seen := make(map[string]bool)
	var visit func(TabBar)
	visit = func(tabs TabBar) {
		for _, page := range tabs.pages {
			for id := range page.terminalPaneBindings {
				if !seen[id] {
					ids = append(ids, id)
					seen[id] = true
				}
			}
			for _, region := range page.regions {
				visit(region.InnerTabs())
			}
		}
	}
	visit(s.tabs)
	for i := 1; i < s.layers.Depth(); i++ {
		for _, region := range s.layers.layers[i].Page().regions {
			visit(region.InnerTabs())
		}
	}
	return ids
}

package values

import (
	"fmt"
	"slices"
)

// syncPageFollower composes the selected record's page in the shared tab host.
// Retaining a matching child preserves its inputs, focus and scroll state.
func (p Page) syncPageFollower(host Region) (Page, error) {
	if host.IsInnerTabHost() {
		return p.syncHostPreview(host)
	}
	record, selected := p.FollowedRecord(host)
	if !selected {
		return p.UpdateRegion(host.ID(), func(cur Region) Region {
			cur.hasInnerTabs = true
			cur.innerTabs = NewTabBar(nil, 0)
			return cur
		}), nil
	}
	route, err := p.DefaultRoute(record)
	if err != nil {
		return p, err
	}
	if route.View == host.ViewKey() {
		return p.UpdateRegion(host.ID(), func(cur Region) Region {
			cur.hasInnerTabs = false
			cur.innerTabs = NewTabBar(nil, 0)
			return cur
		}), nil
	}
	if current, ok := host.InnerTabs().ActivePage(); ok && current.Route().Key() == route.Key() {
		return p, nil
	}
	if p.loader == nil {
		return p, fmt.Errorf("region %s: no page loader", host.ID())
	}
	child, err := p.loader.Open(route)
	if err != nil {
		return p, err
	}
	child.tabSubject = record.Ref()
	return p.UpdateRegion(host.ID(), func(cur Region) Region {
		cur.hasInnerTabs = true
		return cur.activateInnerTab(NewTabBar([]Page{child}, 0))
	}), nil
}

// IsInnerTabHost reports whether the region was declared as an inner-tab host.
// A plain follower only borrows the tab bar to draw its one followed page.
func (r Region) IsInnerTabHost() bool { return r.tabHost }

// followedPageRoute resolves the page a follower draws for its sibling's
// selection; ok is false when nothing is selected or the host draws it itself.
func (p Page) followedPageRoute(host Region) (Record, Route, bool, error) {
	record, selected := p.FollowedRecord(host)
	if !selected {
		return Record{}, Route{}, false, nil
	}
	if _, action := record.RouteAction(); action && record.DefaultRoute().View == "" {
		return Record{}, Route{}, false, nil
	}
	route, err := p.DefaultRoute(record)
	if err != nil {
		return Record{}, Route{}, false, err
	}
	return record, route, route.View != host.ViewKey(), nil
}

// syncHostPreview follows the selection in a declared host's preview tab. It
// acts only when the followed selection changes, so tabs the user opened or
// spawned stay open and stay active until the cursor moves.
func (p Page) syncHostPreview(host Region) (Page, error) {
	record, route, ok, err := p.followedPageRoute(host)
	if err != nil {
		return p, err
	}
	key := ""
	if ok {
		key = route.Key()
	}
	if key == host.followedRoute {
		return p, nil
	}
	if !ok {
		return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.withoutPreviewTab().followed("") }), nil
	}
	if host.adoptsSelection() {
		return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.followed(key) }), nil
	}
	if tabs, open := host.InnerTabs().activate(key); open {
		return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.activateInnerTab(tabs).followed(key) }), nil
	}
	if p.loader == nil {
		return p, fmt.Errorf("region %s: no page loader", host.ID())
	}
	child, err := p.loader.Open(route)
	if err != nil {
		return p, err
	}
	child.tabSubject = record.Ref()
	return p.UpdateRegion(host.ID(), func(cur Region) Region { return cur.withPreviewTab(child).followed(key) }), nil
}

// adoptsSelection reports a host that holds only opened tabs and has followed
// nothing yet. Its first selection is recorded without a preview, so a rail
// that loads after a tab was opened does not take the active tab away.
func (r Region) adoptsSelection() bool {
	return r.followedRoute == "" && r.innerTabs.Len() > 0 && r.previewTabIndex() < 0
}

// keepShellTabs carries the tabs opened on a still-loading host onto its
// loaded region: they join the loaded tabs and the active one stays active.
func (r Region) keepShellTabs(fresh Region) Region {
	if fresh.HasFixedTabs() {
		return r.mergeFixedTabs(fresh)
	}
	opened, ok := r.innerTabs.ActivePage()
	if !ok || !r.IsInnerTabHost() || !fresh.IsInnerTabHost() {
		return fresh
	}
	tabs := fresh.innerTabs
	for _, page := range r.innerTabs.pages {
		fresh = fresh.keepTab(page.Route().Key())
		tabs = tabs.open(page)
	}
	tabs, _ = tabs.activate(opened.Route().Key())
	return fresh.activateInnerTab(tabs)
}

func (r Region) followed(key string) Region {
	r.followedRoute = key
	return r
}

// keepTab makes the tab at key an opened tab the preview no longer replaces.
func (r Region) keepTab(key string) Region {
	if r.previewRoute == key {
		r.previewRoute = ""
	}
	return r
}

func (r Region) previewTabIndex() int {
	if r.previewRoute == "" {
		return -1
	}
	for i, page := range r.innerTabs.pages {
		if page.Route().Key() == r.previewRoute {
			return i
		}
	}
	return -1
}

// withPreviewTab draws child in the host's preview slot and activates it. A
// tab the user already opened at the same route is refreshed and kept.
func (r Region) withPreviewTab(child Page) Region {
	key := child.Route().Key()
	tabs := r.InnerTabs()
	if _, open := tabs.activate(key); !open {
		if slot := r.previewTabIndex(); slot >= 0 {
			pages := tabs.Pages()
			pages[slot] = child
			tabs = NewTabBar(pages, slot)
		} else {
			tabs = tabs.open(child)
		}
		r.previewRoute = key
	} else {
		tabs = tabs.open(child)
	}
	r.hasInnerTabs = true
	return r.activateInnerTab(tabs)
}

// withoutPreviewTab closes the preview slot and leaves every opened tab.
func (r Region) withoutPreviewTab() Region {
	slot := r.previewTabIndex()
	r.previewRoute = ""
	if slot < 0 {
		return r
	}
	tabs := r.InnerTabs()
	pages := slices.Delete(tabs.Pages(), slot, slot+1)
	active := tabs.Active()
	if active > slot || active >= len(pages) {
		active--
	}
	return r.activateInnerTab(NewTabBar(pages, max(active, 0)))
}

// WithInnerTabs replaces r's inner tab bar cleanly, preserving tabHost intent.
func (r Region) WithInnerTabs(tabs TabBar) Region {
	r.hasInnerTabs = r.tabHost || tabs.Len() > 0
	return r.activateInnerTab(tabs)
}

// SelectInnerTab activates inner tab index when it is within bounds.
func (r Region) SelectInnerTab(index int) Region {
	if index < 0 || index >= r.innerTabs.Len() {
		return r
	}
	return r.activateInnerTab(NewTabBar(r.innerTabs.Pages(), index))
}

// WithoutTabPreview leaves only the tabs the caller explicitly opened in host.
func (p Page) WithoutTabPreview(host string) Page {
	return p.UpdateRegion(host, Region.withoutPreviewTab)
}

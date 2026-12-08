package values

import (
	"fmt"
	"slices"
)

// syncPageFollower composes the selected record's page in the shared tab host.
// Retaining a matching child preserves its inputs, focus and scroll state.
func (p Page) syncPageFollower(host Region) (Page, error) {
	record, selected := p.FollowedRecord(host)
	if !selected {
		return p.UpdateRegion(host.ID(), func(cur Region) Region {
			cur.followRef = Ref{}
			if cur.tabReturn != "" && cur.hasExplicitInnerTabs() {
				return cur.dropTransientPreviewTabs()
			}
			cur.hasInnerTabs = true
			cur.innerTabs = NewTabBar(nil, 0)
			return cur
		}), nil
	}
	if host.tabReturn != "" && host.followRef == record.Ref() && host.InnerTabs().Len() > 0 {
		return p, nil
	}
	route, err := p.DefaultRoute(record)
	if err != nil {
		return p, err
	}
	if route.View == host.ViewKey() && (host.tabReturn == "" || !host.hasExplicitInnerTabs()) {
		return p.UpdateRegion(host.ID(), func(cur Region) Region {
			cur.followRef = record.Ref()
			cur.hasInnerTabs = false
			cur.innerTabs = NewTabBar(nil, 0)
			return cur
		}), nil
	}
	if host.tabReturn != "" {
		return p.syncTabHostPreview(host, record, route)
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
		cur.followRef = record.Ref()
		cur.hasInnerTabs = true
		return cur.activateInnerTab(NewTabBar([]Page{child}, 0))
	}), nil
}

func (p Page) syncTabHostPreview(host Region, record Record, route Route) (Page, error) {
	ref := record.Ref()
	pages := host.InnerTabs().Pages()
	for i, tab := range pages {
		if tabMatchesSubject(tab, ref, route.Key()) {
			return p.UpdateRegion(host.ID(), func(cur Region) Region {
				cur.followRef = ref
				cur.hasInnerTabs = true
				cleaned, nextIdx := dropOtherTransientPreviews(cur.InnerTabs().Pages(), i)
				return cur.activateInnerTab(NewTabBar(cleaned, nextIdx))
			}), nil
		}
	}
	if p.loader == nil {
		return p, fmt.Errorf("region %s: no page loader", host.ID())
	}
	child, err := p.loader.Open(route)
	if err != nil {
		return p, err
	}
	child.tabSubject = ref
	return p.UpdateRegion(host.ID(), func(cur Region) Region {
		cur.followRef = ref
		cur.hasInnerTabs = true
		nextPages := slices.Clone(cur.InnerTabs().Pages())
		if idx := transientPreviewIndex(nextPages); idx >= 0 {
			nextPages[idx] = child
			return cur.activateInnerTab(NewTabBar(nextPages, idx))
		}
		nextPages = append(nextPages, child)
		return cur.activateInnerTab(NewTabBar(nextPages, len(nextPages)-1))
	}), nil
}

func (r Region) openTargetTab(child Page) Region {
	if r.Follows() == "" {
		return r.activateInnerTab(r.InnerTabs().open(child))
	}
	pages := slices.Clone(r.InnerTabs().Pages())
	key := child.Route().Key()
	for i, existing := range pages {
		if existing.tabSubject.IsZero() && existing.Route().Key() != "" && existing.Route().Key() == key {
			pages[i] = child
			cleaned, nextIdx := dropOtherTransientPreviews(pages, i)
			return r.activateInnerTab(NewTabBar(cleaned, nextIdx))
		}
	}
	if idx := transientPreviewIndex(pages); idx >= 0 {
		pages[idx] = child
		return r.activateInnerTab(NewTabBar(pages, idx))
	}
	return r.activateInnerTab(r.InnerTabs().open(child))
}

func tabMatchesSubject(tab Page, ref Ref, routeKey string) bool {
	if !ref.IsZero() && tab.Route().Ref != nil && *tab.Route().Ref == ref {
		return true
	}
	if !ref.IsZero() && tab.tabSubject == ref {
		return true
	}
	return routeKey != "" && tab.Route().Key() == routeKey
}

func transientPreviewIndex(pages []Page) int {
	for i, page := range pages {
		if !page.tabSubject.IsZero() {
			return i
		}
	}
	return -1
}

func dropOtherTransientPreviews(pages []Page, keepIdx int) ([]Page, int) {
	out := make([]Page, 0, len(pages))
	nextIdx := 0
	for i, page := range pages {
		if i != keepIdx && !page.tabSubject.IsZero() {
			continue
		}
		if i == keepIdx {
			nextIdx = len(out)
		}
		out = append(out, page)
	}
	return out, nextIdx
}

func (r Region) dropTransientPreviewTabs() Region {
	pages := r.InnerTabs().Pages()
	active := r.InnerTabs().Active()
	out := make([]Page, 0, len(pages))
	nextActive := 0
	for i, page := range pages {
		if !page.tabSubject.IsZero() {
			continue
		}
		if i == active {
			nextActive = len(out)
		}
		out = append(out, page)
	}
	return r.activateInnerTab(NewTabBar(out, nextActive))
}

func (r Region) hasExplicitInnerTabs() bool {
	for _, page := range r.InnerTabs().Pages() {
		if page.tabSubject.IsZero() {
			return true
		}
	}
	return false
}

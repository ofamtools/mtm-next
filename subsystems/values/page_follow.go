package values

import "fmt"

// syncPageFollower composes the selected record's page in the shared tab host.
// Retaining a matching child preserves its inputs, focus and scroll state.
func (p Page) syncPageFollower(host Region) (Page, error) {
	if host.tabReturn != "" && host.hasExplicitInnerTabs() {
		return p, nil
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

func (r Region) hasExplicitInnerTabs() bool {
	pages := r.InnerTabs().Pages()
	return len(pages) > 1 || (len(pages) == 1 && pages[0].tabSubject.IsZero())
}

func (r Region) hasTransientPreviewTab() bool {
	pages := r.InnerTabs().Pages()
	return r.Follows() != "" && len(pages) == 1 && !pages[0].tabSubject.IsZero()
}

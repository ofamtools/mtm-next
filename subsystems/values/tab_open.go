package values

import (
	"maps"
	"reflect"
)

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
	rs = r.readActivityRecord(rs, record)
	if rs.Err() != nil {
		return rs
	}
	return r.openTabRecord(rs, record)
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
	if current.Route().Key() == route.Key() && reflect.DeepEqual(current.Route().Params, route.Params) {
		return p, nil
	}
	var child Page
	var found bool
	if route.View != "portal_panes" {
		child, found = current.tabViews[route.Key()]
		found = found && reflect.DeepEqual(child.Route().Params, route.Params)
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

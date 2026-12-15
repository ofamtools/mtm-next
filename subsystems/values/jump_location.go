package values

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// InnerJumpStep identifies the active child route at one tab host.
type InnerJumpStep struct {
	HostID string
	Route  Route
}

// JumpLocation identifies a base route and its active chain of inner tabs.
type JumpLocation struct {
	Base    Route
	Inner   []InnerJumpStep
	FocusID string
}

// Key identifies the route chain independently of focus within it.
func (l JumpLocation) Key() string {
	var key strings.Builder
	appendPart := func(part string) {
		key.WriteString(strconv.Quote(part))
	}
	appendPart(l.Base.Key())
	for _, step := range l.Inner {
		appendPart(step.HostID)
		appendPart(step.Route.Key())
	}
	return key.String()
}

// CurrentLocation captures the base layer even when an overlay is open.
func (s Screen) CurrentLocation() JumpLocation {
	page := s.layers.Base().Page()
	loc := JumpLocation{Base: page.Route()}
	loc.FocusID = page.jumpFocusID(LayerNodePrefix(0))
	for {
		host, child, ok := page.jumpChild()
		if !ok {
			return loc
		}
		loc.Inner = append(loc.Inner, InnerJumpStep{HostID: host.ID(), Route: child.Route()})
		page = child
	}
}

func (p Page) jumpChild() (Region, Page, bool) {
	focused, _ := p.FocusedRegion()
	if child, ok := focused.InnerTabs().ActivePage(); ok {
		return focused, child, true
	}
	for _, host := range p.Regions() {
		if child, ok := host.InnerTabs().ActivePage(); ok {
			return host, child, true
		}
	}
	return Region{}, Page{}, false
}

func (p Page) jumpFocusID(prefix string) string {
	focused, ok := p.FocusedRegion()
	if !ok {
		return ""
	}
	id := prefix + focused.ID()
	if child, ok := focused.InnerTabs().ActivePage(); ok {
		if innerID := child.jumpFocusID(InnerRegionPrefix(id)); innerID != "" {
			return innerID
		}
	}
	return id
}

func (s Screen) jumpIncludesInnerTabs() bool {
	settings := s.layers.Base().Page().Settings()
	return settings == nil || settings.Bool("navigation.jumpInnerTabs", true)
}

func (s Screen) jumpLocation() JumpLocation {
	if !s.jumpIncludesInnerTabs() {
		return JumpLocation{Base: s.layers.Base().Page().Route()}
	}
	return s.CurrentLocation()
}

// RecordJumpFrom records navigation to this screen. Actions and direct Screen
// APIs share this boundary. An action that already moved the history cursor
// has either recorded its own change or traversed existing history.
func (s Screen) RecordJumpFrom(before Screen) Screen {
	if s.layers.HasOverlay() || s.history.Pos() != before.history.Pos() {
		return s
	}
	prior, current := before.jumpLocation(), s.jumpLocation()
	if prior.Key() == current.Key() {
		return s
	}
	if slices.Equal(before.visitChain(), s.visitChain()) {
		// The same pages with an in-place parameter edited: going back leaves them.
		s.history = s.history.replaceCurrent(prior, current)
		return s
	}
	s.history = s.history.replaceCurrent(prior, prior).PushLocation(current)
	return s
}

// completeJumpLocation fills in the seeded route chain of an initial load.
func (s Screen) completeJumpLocation(prior Screen) Screen {
	if s.layers.HasOverlay() || !s.jumpIncludesInnerTabs() {
		return s
	}
	before, after := prior.jumpLocation(), s.jumpLocation()
	if before.Base.Key() == after.Base.Key() && before.Key() != after.Key() {
		s.history = s.history.replaceCurrent(before, after)
	}
	return s
}

// RestoreJumpLocation reactivates the inner route chain of the mounted base.
// The opener is used exclusively for routes absent from their recorded host.
func (s Screen) RestoreJumpLocation(loc JumpLocation, open func(Route) (Page, error)) (Screen, error) {
	if !s.jumpIncludesInnerTabs() {
		return s, nil
	}
	base, err := s.layers.Base().Page().restoreJumpTabs(loc.Inner, open)
	if err != nil {
		return s, err
	}
	base, _ = base.restoreJumpFocus(LayerNodePrefix(0), loc.FocusID)
	return s.withTop(base), nil
}

func (p Page) restoreJumpTabs(steps []InnerJumpStep, open func(Route) (Page, error)) (Page, error) {
	if len(steps) == 0 {
		// A location can predate the first tab at this level. Keep its open
		// tabs available for forward navigation while showing the parent.
		for _, host := range p.Regions() {
			if _, ok := host.InnerTabs().ActivePage(); ok {
				p = p.UpdateRegion(host.ID(), Region.parkInnerTabs)
			}
		}
		return p, nil
	}
	step := steps[0]
	host, ok := p.RegionByID(step.HostID)
	if !ok {
		return p, fmt.Errorf("jump history: no tab host %q on %s", step.HostID, p.Route().Key())
	}
	tabs, found := host.InnerTabs().activate(step.Route.Key())
	if !found {
		child := host.followedPages[step.Route.Key()].page
		if child.Route().View == "" {
			var err error
			child, err = open(step.Route)
			if err != nil {
				return p, err
			}
			if step.Route.Ref != nil {
				child.tabSubject = *step.Route.Ref
			}
		}
		tabs = host.InnerTabs().open(child)
	}
	child, _ := tabs.ActivePage()
	next, err := child.restoreJumpTabs(steps[1:], open)
	if err != nil {
		return p, err
	}
	tabs = tabs.withActivePage(next.RearmLoad())
	p = p.UpdateRegion(host.ID(), func(r Region) Region {
		return r.clearPendingLoad().WithInnerTabs(tabs)
	})
	if host.FollowMode() == "route" && next.Route().Ref != nil {
		p = p.UpdateRegion(host.Follows(), func(source Region) Region {
			source.nav = source.Nav().restoreSelection(*next.Route().Ref)
			return source
		})
	}
	return p, nil
}

func (r Region) parkInnerTabs() Region {
	r = r.clearPendingLoad()
	r.innerTabs.active = -1
	r.innerScope = Ref{}
	return r
}

func (p Page) restoreJumpFocus(prefix, focus string) (Page, bool) {
	for _, region := range p.Regions() {
		id := prefix + region.ID()
		if !region.Focusable() {
			continue
		}
		if focus == id {
			return p.Focus(region.ID()), true
		}
		childPrefix := InnerRegionPrefix(id)
		if !strings.HasPrefix(focus, childPrefix) {
			continue
		}
		if child, ok := region.InnerTabs().ActivePage(); ok {
			if next, found := child.restoreJumpFocus(childPrefix, focus); found {
				return p.withChildPage(region, next).Focus(region.ID()), true
			}
		}
	}
	return p, false
}

// JumpList records navigation history.
type JumpList struct {
	entries []JumpLocation
	pos     int
}

// NewJumpList constructs a route history positioned at pos.
func NewJumpList(entries []Route, pos int) JumpList {
	if entries == nil {
		return JumpList{pos: pos}
	}
	locations := make([]JumpLocation, len(entries))
	for i, route := range entries {
		locations[i] = JumpLocation{Base: cloneRoute(route)}
	}
	return JumpList{entries: locations, pos: pos}
}

func (j JumpList) Entries() []Route {
	if j.entries == nil {
		return nil
	}
	routes := make([]Route, len(j.entries))
	for i, loc := range j.entries {
		routes[i] = cloneRoute(loc.Base)
	}
	return routes
}

func (j JumpList) Pos() int { return j.pos }

func (j JumpList) Push(route Route) JumpList {
	return j.PushLocation(JumpLocation{Base: route})
}

// PushLocation records a new location and drops the forward branch.
func (j JumpList) PushLocation(loc JumpLocation) JumpList {
	if loc.Base.View == "" || (j.valid() && j.entries[j.pos].Key() == loc.Key()) {
		return j
	}
	entries := j.entries
	if j.valid() {
		entries = entries[:j.pos+1]
	}
	entries = append(slices.Clone(entries), loc.clone())
	return JumpList{entries: entries, pos: len(entries) - 1}
}

func (j JumpList) replaceCurrent(prior, next JumpLocation) JumpList {
	if j.valid() && j.entries[j.pos].Key() == prior.Key() {
		j.entries = slices.Clone(j.entries)
		j.entries[j.pos] = next.clone()
	}
	return j
}

func (l JumpLocation) clone() JumpLocation {
	l.Base = cloneRoute(l.Base)
	l.Inner = slices.Clone(l.Inner)
	for i := range l.Inner {
		l.Inner[i].Route = cloneRoute(l.Inner[i].Route)
	}
	return l
}

func (j JumpList) valid() bool { return j.pos >= 0 && j.pos < len(j.entries) }

func (j JumpList) CanBack() bool    { return j.valid() && j.pos > 0 }
func (j JumpList) CanForward() bool { return j.valid() && j.pos+1 < len(j.entries) }

func (j JumpList) Back() (JumpList, Route, bool) {
	next, loc, ok := j.BackLocation()
	return next, loc.Base, ok
}

func (j JumpList) Forward() (JumpList, Route, bool) {
	next, loc, ok := j.ForwardLocation()
	return next, loc.Base, ok
}

func (j JumpList) BackLocation() (JumpList, JumpLocation, bool) {
	return j.stepLocation(-1, false)
}

func (j JumpList) ForwardLocation() (JumpList, JumpLocation, bool) {
	return j.stepLocation(1, false)
}

func (j JumpList) stepLocation(delta int, baseOnly bool) (JumpList, JumpLocation, bool) {
	if !j.valid() {
		return j, JumpLocation{}, false
	}
	baseKey := j.entries[j.pos].Base.Key()
	for i := j.pos + delta; i >= 0 && i < len(j.entries); i += delta {
		loc := j.entries[i]
		if baseOnly {
			if loc.Base.Key() == baseKey {
				continue
			}
			loc = JumpLocation{Base: loc.Base}
		}
		j.pos = i
		return j, loc.clone(), true
	}
	return j, JumpLocation{}, false
}

func (s Screen) JumpBack() (Screen, Route, bool) {
	next, loc, ok := s.JumpBackLocation()
	return next, loc.Base, ok
}

func (s Screen) JumpForward() (Screen, Route, bool) {
	next, loc, ok := s.JumpForwardLocation()
	return next, loc.Base, ok
}

func (s Screen) JumpBackLocation() (Screen, JumpLocation, bool) {
	return s.stepJumpLocation(-1)
}

func (s Screen) JumpForwardLocation() (Screen, JumpLocation, bool) {
	return s.stepJumpLocation(1)
}

func (s Screen) stepJumpLocation(delta int) (Screen, JumpLocation, bool) {
	next, loc, ok := s.history.stepLocation(delta, !s.jumpIncludesInnerTabs())
	if ok {
		s.history = next
	}
	return s, loc, ok
}

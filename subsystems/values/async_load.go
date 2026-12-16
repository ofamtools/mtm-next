package values

import (
	"fmt"
	"maps"
	"slices"
)

// MarkdownContent is prepared page content. Like a record set, it does
// not participate in the identity of the route that displays it.
type MarkdownContent string

// EffectPageLoad asks the host to load Route off the UI thread and deliver a
// PageLoadedEvent carrying the matching RouteKey, LayerZ, and Token.
const EffectPageLoad = "pageLoad"

// EffectRegionLoad asks the host to load a follower region's data off the UI
// thread and deliver a RegionLoadedEvent carrying the matching RouteKey,
// RegionID, and Token.
const EffectRegionLoad = "regionLoad"

// PageLoadedEvent delivers an asynchronously loaded Page back into Step.
type PageLoadedEvent struct {
	RouteKey     string
	HostRegionID string
	LayerZ       int
	Token        uint64
	Rev          int64
	Page         Page
	Err          error
}

// RegionLoadedEvent delivers an asynchronously loaded follower Region back into Step.
type RegionLoadedEvent struct {
	RouteKey      string
	RegionID      string
	ChildRouteKey string
	Token         uint64
	FollowKind    string // "page" | "collection"
	Navigation    bool
	Ref           Ref
	Rev           int64
	Targets       []Ref
	Nav           Nav
	Page          *Page
	Err           error
}

func (PageLoadedEvent) isInputEvent()   {}
func (RegionLoadedEvent) isInputEvent() {}

// RegionLoadRequest is the immutable snapshot handed to an off-thread loader
// for a single follower region.
type RegionLoadRequest struct {
	RouteKey   string
	RegionID   string
	PageRoute  Route
	FollowKind string // "page" | "collection"
	Navigation bool
	ChildRoute Route
	TargetRef  Ref
	Selected   Record
	Targets    []Ref
	Rev        int64
	Region     Region
}

type scopedNavEntry struct {
	nav      Nav
	rev      int64
	revision queryRevision
	targets  []Ref
	draft    *TextInput // the follower's unsent text for this record
}

type followedPageEntry struct {
	page Page
	rev  int64
}

func cloneRoute(r Route) Route {
	out := r
	if r.Ref != nil {
		ref := *r.Ref
		out.Ref = &ref
	}
	if r.SetSpec != nil {
		spec := *r.SetSpec
		spec.Hops = slices.Clone(spec.Hops)
		spec.Where = maps.Clone(spec.Where)
		if spec.Page != nil {
			pg := *spec.Page
			spec.Page = &pg
		}
		out.SetSpec = &spec
	}
	if r.Params != nil {
		out.Params = maps.Clone(r.Params)
	}
	return out
}

// AwaitLoad marks a mounted page for its host to prepare and hydrate.
func (p Page) AwaitLoad() Page {
	p.loading = true
	p.loadToken = 0
	return p
}

// IsLoading reports whether this Page is a mounted shell waiting for its initial load.
func (p Page) IsLoading() bool { return p.loading }

// LoadToken returns the generation token of the in-flight load or refresh, if any.
func (p Page) LoadToken() uint64 { return p.loadToken }

// RefreshingRev returns the store revision of an in-flight background refresh, if any.
func (p Page) RefreshingRev() int64 { return p.refreshingRev }

// NeedsInitialLoad reports whether this shell has not yet emitted an EffectPageLoad.
func (p Page) NeedsInitialLoad() bool { return p.loading && p.loadToken == 0 }

// NeedsRefresh reports whether this live Page needs another load for the
// current revision.
func (p Page) NeedsRefresh() (int64, bool) {
	_, rev, refresh := p.planRefresh()
	return rev, refresh
}

func (p Page) planRefresh() (Page, int64, bool) {
	if p.loading || !p.live || p.reader == nil || p.refreshingRev != 0 {
		return p, 0, false
	}
	rev := p.reader.Rev()
	if rev == p.revision || rev == p.lastFailedRev {
		return p, 0, false
	}
	if next, unchanged := p.acceptUnchangedQueries(rev); unchanged {
		return next, 0, false
	}
	return p, rev, true
}

// AcceptsLoad reports whether token matches this Page's active load or refresh.
func (p Page) AcceptsLoad(token uint64) bool {
	return token != 0 && p.loadToken == token && (p.loading || p.refreshingRev != 0)
}

// StartLoad records token for this shell's initial async load.
func (p Page) StartLoad(token uint64) Page {
	p.loadToken = token
	return p
}

// StartRefresh records token and target rev for a background live refresh.
func (p Page) StartRefresh(token uint64, rev int64) Page {
	p.loadToken = token
	p.refreshingRev = rev
	return p
}

// RearmLoad resets an unhydrated shell's token so re-activating the tab dispatches a fresh load.
func (p Page) RearmLoad() Page {
	if p.loading {
		p.loadToken = 0
	}
	return p
}

// FailLoad clears the in-flight load state after an async load error.
func (p Page) FailLoad(rev int64) Page {
	p.loading = false
	p.loadToken = 0
	p.refreshingRev = 0
	if rev != 0 {
		p.lastFailedRev = rev
	}
	p.regions = slices.Clone(p.regions)
	for i := range p.regions {
		p.regions[i].loading = false
		p.regions[i].loadingLabel = ""
		p.regions[i].loadToken = 0
	}
	return p
}

// Hydrate merges an asynchronously loaded Page into this mounted shell or live Page,
// preserving focus, cursor, inputs, filters, scroll caches, and runtime properties.
func (p Page) Hydrate(loaded Page) Page {
	next := loaded
	if p.focusID != "" {
		if _, ok := next.RegionByID(p.focusID); ok {
			next = next.Focus(p.focusID)
		}
	}
	next = next.patchRuntime(p.properties)
	next.tabSubject, next.tabTitle, next.tabID = p.tabSubject, p.tabTitle, p.tabID
	if len(p.tabViews) > 0 {
		next.tabViews = p.tabViews
	}
	for _, old := range p.regions {
		next = next.UpdateRegion(old.ID(), func(fresh Region) Region {
			if p.loading && old.loading {
				return old.hydrateFromShell(fresh)
			}
			return old.refresh(fresh)
		})
	}
	next.loading = false
	next.loadToken = 0
	next.refreshingRev = 0
	next.lastFailedRev = 0
	return next
}

// IsLoading reports whether this Region is waiting on its initial or follower async load.
func (r Region) IsLoading() bool { return r.loading }

// LoadingLabel returns the placeholder text drawn while this Region is loading.
func (r Region) LoadingLabel() string { return r.loadingLabel }

// LoadToken returns the generation token of this Region's in-flight async load.
func (r Region) LoadToken() uint64 { return r.loadToken }

// AcceptsLoad reports whether token matches this Region's current pending load.
func (r Region) AcceptsLoad(token uint64) bool { return token != 0 && r.loadToken == token }

func (r Region) hydrateFromShell(fresh Region) Region {
	fresh = r.keepShellTabs(fresh)
	fresh.properties = CopyJSONMap(r.properties)
	fresh.onSelect = r.onSelect
	fresh.onCommit = r.onCommit
	fresh.cache = r.cache
	if r.input != nil {
		in := *r.input
		fresh.input = &in
		fresh = fresh.syncFilter()
	}
	if fresh.mode == r.mode && r.modeOverride != "" {
		fresh.modeOverride = r.modeOverride
	}
	if r.shouldRetainViewKey(fresh) {
		fresh.viewKey = r.viewKey
	}
	fresh.loading = false
	fresh.loadingLabel = ""
	fresh.loadToken = 0
	return r.retainScope(r.retainRuntime(fresh))
}

func (r Region) hydratePageFollow(child Page, ref Ref, rev int64) Region {
	child.tabSubject = ref
	routeKey := child.Route().Key()
	if routeKey != "" {
		cache := make(map[string]followedPageEntry, len(r.followedPages)+1)
		maps.Copy(cache, r.followedPages)
		cache[routeKey] = followedPageEntry{page: child, rev: rev}
		r.followedPagesOrder = touchScopedCacheOrder(slices.Clone(r.followedPagesOrder), routeKey, maxScopedNavs, cache)
		r.followedPages = cache
	}
	if r.IsInnerTabHost() {
		r = r.withPreviewTab(child)
	} else {
		r.hasInnerTabs = true
		r = r.activateInnerTab(NewTabBar([]Page{child}, 0))
	}
	r.loading = false
	r.loadingLabel = ""
	r.loadToken = 0
	r.pendingFollowRoute = ""
	r.pendingFollowRef = Ref{}
	r.pendingFollowRev = 0
	r.pendingQueryRevision = queryRevision{}
	r.failedFollowRoute = ""
	r.failedFollowRev = 0
	return r
}

func (r Region) hydrateCollectionFollow(nav Nav, ref Ref, rev int64, targets []Ref) Region {
	if ref == r.followRef && len(r.detailTrail) > 0 {
		r.nav = nav
		r.followRev = rev
	} else {
		if ref != r.followRef {
			r.detailTrail = nil
			r.formField = 0
		}
		switch {
		case r.followRef == ref:
			nav = r.nav.refresh(nav)
		case r.kind == RegionForm:
			r.formField = 0
			r = r.CloseInput()
		default:
			r, nav = r.swapScopedNav(ref, nav, true)
		}
		r.nav, r.followRef, r.followRev, r.followTargets = nav, ref, rev, slices.Clone(targets)
		r.followQueryRevision = r.pendingQueryRevision
	}
	r.loading = false
	r.loadingLabel = ""
	r.loadToken = 0
	r.pendingFollowRef = Ref{}
	r.pendingFollowRev = 0
	r.pendingQueryRevision = queryRevision{}
	r.pendingFollowTargets = nil
	r.failedFollowRef = Ref{}
	r.failedFollowRev = 0
	return r.restoreScope()
}

func (r Region) failRegionLoad(ref Ref, rev int64, routeKey string) Region {
	r.loading = false
	r.loadingLabel = ""
	r.loadToken = 0
	r.pendingFollowRef = Ref{}
	r.pendingFollowRev = 0
	r.pendingQueryRevision = queryRevision{}
	r.pendingFollowTargets = nil
	r.pendingFollowRoute = ""
	r.failedFollowRef = ref
	r.failedFollowRev = rev
	r.failedFollowRoute = routeKey
	return r
}

func (r Region) clearPendingLoad() Region {
	r.loading = false
	r.loadingLabel = ""
	r.loadToken = 0
	r.pendingFollowRef = Ref{}
	r.pendingFollowRev = 0
	r.pendingQueryRevision = queryRevision{}
	r.pendingFollowTargets = nil
	r.pendingFollowRoute = ""
	return r
}

func (r Region) cachedCollectionNav(ref Ref, rev int64, targets []Ref, reader GraphReader) (scopedNavEntry, bool) {
	entry, ok := r.scopedNav[ref]
	if !ok || !slices.Equal(entry.targets, targets) {
		return scopedNavEntry{}, false
	}
	if entry.rev == rev {
		return entry, true
	}
	if entry.nav.collectionQuery == nil || !entry.revision.known {
		return scopedNavEntry{}, false
	}
	current := readQueryRevision(reader, rev)
	if !entry.revision.unchanged(current, reader, entry.nav.followerQueryKinds(ref)) {
		return scopedNavEntry{}, false
	}
	entry.rev, entry.revision = rev, current
	return entry, true
}

func (r Region) restoreCachedCollection(ref Ref, entry scopedNavEntry) Region {
	r = r.clearPendingLoad()
	r.detailTrail = nil
	r.formField = 0
	r, r.nav = r.swapScopedNav(ref, entry.nav, false)
	r.followRef, r.followRev = ref, entry.rev
	r.followTargets, r.followQueryRevision = entry.targets, entry.revision
	return r
}

func (r Region) cachedFollowedPage(routeKey string, rev int64) (followedPageEntry, bool) {
	entry, ok := r.followedPages[routeKey]
	if !ok {
		return followedPageEntry{}, false
	}
	return entry, entry.rev == rev
}

func (s Screen) nextLoadToken() (Screen, uint64) {
	s.loadSeq++
	return s, s.loadSeq
}

func pageLoadEffect(route Route, layerZ int, hostRegionID string, token uint64, refresh bool, rev int64) Effect {
	cloned := cloneRoute(route)
	payload := Map{
		"routeKey": cloned.Key(),
		"layerZ":   layerZ,
	}
	if hostRegionID != "" {
		payload["hostRegionID"] = hostRegionID
	}
	if refresh {
		payload["refresh"] = true
		payload["rev"] = rev
	}
	return Effect{
		Kind:    EffectPageLoad,
		Token:   token,
		NodeID:  hostRegionID,
		Route:   &cloned,
		Payload: payload,
	}
}

// ScheduleAsyncLoads emits EffectPageLoad for any unhydrated shell mounted on
// the active top layer or its active inner tabs.
func (s Screen) ScheduleAsyncLoads() (Screen, []Effect) {
	if s.layers.Depth() == 0 {
		return s, nil
	}
	top := s.Top()
	z := top.Z()
	page := top.Page()
	var effects []Effect
	if page.NeedsInitialLoad() {
		var tok uint64
		s, tok = s.nextLoadToken()
		page = page.StartLoad(tok)
		s = s.withTop(page)
		effects = append(effects, pageLoadEffect(page.Route(), z, "", tok, false, 0))
		return s, effects
	}
	page, effects = page.scheduleInnerLoads(z, func() uint64 {
		s.loadSeq++
		return s.loadSeq
	}, effects)
	if len(effects) > 0 {
		s = s.withTop(page)
	}
	return s, effects
}

func (p Page) scheduleInnerLoads(z int, nextToken func() uint64, effects []Effect) (Page, []Effect) {
	for _, host := range p.Regions() {
		child, ok := host.InnerTabs().ActivePage()
		if !ok {
			continue
		}
		if child.NeedsInitialLoad() {
			token := nextToken()
			p = p.withChildPage(host, child.StartLoad(token))
			effects = append(effects, pageLoadEffect(child.Route(), z, host.ID(), token, false, 0))
		} else if !child.IsLoading() {
			prior := len(effects)
			child, effects = child.scheduleInnerLoads(z, nextToken, effects)
			if len(effects) != prior {
				p = p.withChildPage(host, child)
			}
		}
	}
	return p, effects
}

// RefreshTopAsync checks whether the active live page (or an active inner tab)
// is behind the store revision and emits non-blocking EffectPageLoad refreshes.
func (s Screen) RefreshTopAsync() (Screen, []Effect) {
	if s.layers.Depth() == 0 {
		return s, nil
	}
	top := s.Top()
	z := top.Z()
	page := top.Page()
	var effects []Effect
	if page.IsLoading() {
		return s, nil
	}
	prior := page.revision
	page, rev, refresh := page.planRefresh()
	if refresh {
		var tok uint64
		s, tok = s.nextLoadToken()
		page = page.StartRefresh(tok, rev)
		s = s.withTop(page)
		effects = append(effects, pageLoadEffect(page.Route(), z, "", tok, true, rev))
		return s, effects
	}
	changed := page.revision != prior
	for _, host := range page.Regions() {
		child, ok := host.InnerTabs().ActivePage()
		if !ok || child.IsLoading() {
			continue
		}
		prior := child.revision
		child, rev, refresh := child.planRefresh()
		if refresh {
			var tok uint64
			s, tok = s.nextLoadToken()
			child = child.StartRefresh(tok, rev)
			effects = append(effects, pageLoadEffect(child.Route(), z, host.ID(), tok, true, rev))
		}
		if refresh || child.revision != prior {
			page = page.withChildPage(host, child)
			changed = true
		}
	}
	if changed {
		s = s.withTop(page)
	}
	return s, effects
}

// SyncCollectionsAsync keeps follower regions in step without blocking on SQLite
// or disk I/O: cache hits apply immediately; misses emit EffectRegionLoad.
func (s Screen) SyncCollectionsAsync() (Screen, []Effect, error) {
	if s.layers.Depth() == 0 {
		return s, nil, nil
	}
	page := s.Top().Page()
	if page.reader == nil || page.IsLoading() {
		return s, nil, nil
	}
	if !page.hasAsyncFollowers() {
		return s, nil, nil
	}
	rev := page.reader.Rev()
	var effects []Effect
	var err error
	for _, follower := range page.Regions() {
		if follower.Follows() != "" && follower.FollowMode() == "route" {
			s, page, effects, err = s.syncPageFollowerAsync(page, follower, rev, effects)
			if err != nil {
				return s, effects, err
			}
			continue
		}
		if !follower.IsCollectionFollower() {
			continue
		}
		s, page, effects = s.syncCollectionFollowerAsync(page, follower, rev, effects)
		page = page.UpdateRegion(follower.ID(), func(cur Region) Region { return cur.addressDraft(page.reader) })
	}
	for _, host := range page.Regions() {
		child, ok := host.InnerTabs().ActivePage()
		if !ok || child.IsLoading() {
			continue
		}
		page = page.withChildPage(host, page.syncScopedQuery(host, child))
	}
	return s.withTop(page), effects, nil
}

func (p Page) hasAsyncFollowers() bool {
	for _, r := range p.regions {
		if (r.Follows() != "" && r.FollowMode() == "route") || r.IsCollectionFollower() || r.HasInnerTabs() {
			return true
		}
	}
	return false
}

func (s Screen) syncPageFollowerAsync(page Page, host Region, rev int64, effects []Effect) (Screen, Page, []Effect, error) {
	if host.IsInnerTabHost() {
		return s.syncHostPreviewAsync(page, host, rev, effects)
	}
	record, selected := page.FollowedRecord(host)
	if !selected {
		page = page.UpdateRegion(host.ID(), func(cur Region) Region {
			cur = cur.clearPendingLoad()
			cur.hasInnerTabs = true
			cur.innerTabs = NewTabBar(nil, 0)
			return cur
		})
		return s, page, effects, nil
	}
	route, err := page.DefaultRoute(record)
	if err != nil {
		return s, page, effects, err
	}
	if route.View == host.ViewKey() {
		page = page.UpdateRegion(host.ID(), func(cur Region) Region {
			cur = cur.clearPendingLoad()
			cur.hasInnerTabs = false
			cur.innerTabs = NewTabBar(nil, 0)
			return cur
		})
		return s, page, effects, nil
	}
	routeKey := route.Key()
	if current, ok := host.InnerTabs().ActivePage(); ok && current.Route().Key() == routeKey && (!current.Live() || current.Revision() == rev) {
		if host.loadToken != 0 || host.loading {
			page = page.UpdateRegion(host.ID(), Region.clearPendingLoad)
		}
		return s, page, effects, nil
	}
	if entry, exact := host.cachedFollowedPage(routeKey, rev); exact {
		page = page.UpdateRegion(host.ID(), func(cur Region) Region {
			cur = cur.clearPendingLoad()
			cur.hasInnerTabs = true
			return cur.activateInnerTab(NewTabBar([]Page{entry.page}, 0))
		})
		return s, page, effects, nil
	}
	if host.loadToken != 0 && host.pendingFollowRoute == routeKey {
		return s, page, effects, nil
	}
	if host.failedFollowRoute == routeKey && host.failedFollowRev == rev {
		return s, page, effects, nil
	}
	var tok uint64
	s, tok = s.nextLoadToken()
	title := record.HumanTitle()
	if title == "" {
		title = host.Title()
	}
	label := fmt.Sprintf("Loading %s...", title)
	staleEntry, hasStale := host.followedPages[routeKey]
	page = page.UpdateRegion(host.ID(), func(cur Region) Region {
		if prevPage, ok := cur.InnerTabs().ActivePage(); ok && !prevPage.IsLoading() {
			if prevKey := prevPage.Route().Key(); prevKey != "" && (!prevPage.Live() || prevPage.Revision() == rev) {
				cache := make(map[string]followedPageEntry, len(cur.followedPages)+1)
				maps.Copy(cache, cur.followedPages)
				cache[prevKey] = followedPageEntry{page: prevPage, rev: rev}
				cur.followedPagesOrder = touchScopedCacheOrder(slices.Clone(cur.followedPagesOrder), prevKey, maxScopedNavs, cache)
				cur.followedPages = cache
			}
		}
		cur.loadToken = tok
		cur.pendingFollowRoute = routeKey
		cur.pendingFollowRef = record.Ref()
		cur.pendingFollowRev = rev
		if hasStale {
			cur.hasInnerTabs = true
			cur = cur.activateInnerTab(NewTabBar([]Page{staleEntry.page}, 0))
			cur.loading = false
			cur.loadingLabel = ""
		} else {
			cur.hasInnerTabs = true
			cur.innerTabs = NewTabBar(nil, 0)
			cur.loading = true
			cur.loadingLabel = label
		}
		return cur
	})
	return s, page, append(effects, pageFollowLoadEffect(page, host, record, route, tok, rev)), nil
}

func pageFollowLoadEffect(page Page, host Region, record Record, route Route, tok uint64, rev int64) Effect {
	req := &RegionLoadRequest{
		RouteKey:   page.Route().Key(),
		RegionID:   host.ID(),
		PageRoute:  cloneRoute(page.Route()),
		FollowKind: "page",
		ChildRoute: cloneRoute(route),
		TargetRef:  record.Ref(),
		Rev:        rev,
	}
	return Effect{
		Kind:       EffectRegionLoad,
		Token:      tok,
		NodeID:     host.ID(),
		Ref:        record.Ref(),
		Route:      &req.ChildRoute,
		RegionLoad: req,
		Payload: Map{
			"routeKey":   req.RouteKey,
			"regionID":   req.RegionID,
			"followKind": "page",
		},
	}
}

// syncHostPreviewAsync is syncHostPreview without blocking: a cached page is
// placed at once, a miss shows the loading state and emits one region load.
// Opened tabs are never dropped; the preview slot alone follows the cursor.
func (s Screen) syncHostPreviewAsync(page Page, host Region, rev int64, effects []Effect) (Screen, Page, []Effect, error) {
	record, route, ok, err := page.followedPageRoute(host)
	if err != nil {
		return s, page, effects, err
	}
	key := ""
	if ok {
		key = route.Key()
	}
	pendingElsewhere := host.loadToken != 0 && host.pendingFollowRoute != key
	failedEarlier := ok && host.failedFollowRoute == key && host.failedFollowRev != rev
	if key == host.followedRoute && !pendingElsewhere && !failedEarlier {
		return s, page, effects, nil
	}
	if !ok {
		page = page.UpdateRegion(host.ID(), func(cur Region) Region {
			return cur.clearPendingLoad().withoutPreviewTab().followed("")
		})
		return s, page, effects, nil
	}
	if host.adoptsSelection() {
		page = page.UpdateRegion(host.ID(), func(cur Region) Region { return cur.clearPendingLoad().followed(key) })
		return s, page, effects, nil
	}
	if tabs, open := host.InnerTabs().activate(key); open {
		page = page.UpdateRegion(host.ID(), func(cur Region) Region {
			return cur.clearPendingLoad().activateInnerTab(tabs).followed(key)
		})
		return s, page, effects, nil
	}
	if entry, exact := host.cachedFollowedPage(key, rev); exact {
		page = page.UpdateRegion(host.ID(), func(cur Region) Region {
			return cur.clearPendingLoad().withPreviewTab(entry.page).followed(key)
		})
		return s, page, effects, nil
	}
	if host.loadToken != 0 && host.pendingFollowRoute == key {
		return s, page, effects, nil
	}
	var tok uint64
	s, tok = s.nextLoadToken()
	title := record.HumanTitle()
	if title == "" {
		title = host.Title()
	}
	label := fmt.Sprintf("Loading %s...", title)
	staleEntry, hasStale := host.followedPages[key]
	page = page.UpdateRegion(host.ID(), func(cur Region) Region {
		cur.loadToken = tok
		cur.pendingFollowRoute = key
		cur.pendingFollowRef = record.Ref()
		cur.pendingFollowRev = rev
		cur.loading, cur.loadingLabel = !hasStale, label
		if hasStale {
			cur = cur.withPreviewTab(staleEntry.page)
			cur.loadingLabel = ""
		}
		return cur.followed(key)
	})
	return s, page, append(effects, pageFollowLoadEffect(page, host, record, route, tok, rev)), nil
}

func (s Screen) syncCollectionFollowerAsync(page Page, follower Region, rev int64, effects []Effect) (Screen, Page, []Effect) {
	sourceID := follower.Follows()
	if follower.source.ScopeFrom != "" {
		sourceID = follower.source.ScopeFrom
	}
	source, _ := page.RegionByID(sourceID)
	selected, _ := source.Selected()
	ref := selected.Ref()
	var targets []Ref
	if follower.source.ScopeFrom != "" {
		ref = source.ScopeRef()
		if ref.Kind == "project" || (!ref.IsZero() && ref == source.ProjectRef()) {
			targets = source.TargetPanes()
		}
	}
	if follower.followRef == ref && slices.Equal(follower.followTargets, targets) {
		if follower.followRev == rev {
			if follower.loadToken != 0 || follower.loading {
				page = page.UpdateRegion(follower.ID(), Region.clearPendingLoad)
			}
			return s, page, effects
		}
		if next, unchanged := follower.acceptUnchangedCollection(page.reader, rev); unchanged {
			page = page.UpdateRegion(follower.ID(), func(Region) Region { return next.clearPendingLoad() })
			return s, page, effects
		}
	}
	if ref.IsZero() {
		next, err := follower.followCollectionTargets(Record{}, page.route, page.reader, rev, targets, page.settings)
		if err == nil {
			next = next.clearPendingLoad()
			page = page.UpdateRegion(follower.ID(), func(Region) Region { return next })
		}
		return s, page, effects
	}
	if entry, valid := follower.cachedCollectionNav(ref, rev, targets, page.reader); valid && follower.kind != RegionForm {
		page = page.UpdateRegion(follower.ID(), func(cur Region) Region {
			return cur.restoreCachedCollection(ref, entry)
		})
		return s, page, effects
	}
	if follower.loadToken != 0 && follower.pendingFollowRef == ref && slices.Equal(follower.pendingFollowTargets, targets) {
		return s, page, effects
	}
	if follower.failedFollowRef == ref && follower.failedFollowRev == rev {
		return s, page, effects
	}
	var tok uint64
	s, tok = s.nextLoadToken()
	staleEntry, hasStale := follower.scopedNav[ref]
	sameRefRefresh := follower.followRef == ref
	title := follower.Title()
	if title == "" {
		title = follower.ID()
	}
	label := fmt.Sprintf("Loading %s...", title)
	var revision queryRevision
	if follower.source.From == SourceQuery {
		revision = readQueryRevision(page.reader, rev)
	}
	page = page.UpdateRegion(follower.ID(), func(cur Region) Region {
		cur.loadToken = tok
		cur.pendingFollowRef = ref
		cur.pendingFollowRev = rev
		cur.pendingQueryRevision = revision
		cur.pendingFollowTargets = slices.Clone(targets)
		switch {
		case sameRefRefresh:
			cur.loading = false
			cur.loadingLabel = ""
		case hasStale && cur.kind != RegionForm:
			cur.detailTrail = nil
			cur.formField = 0
			var nav Nav
			cur, nav = cur.swapScopedNav(ref, staleEntry.nav, false)
			cur.nav = nav
			cur.followRef = ref
			cur.followRev = staleEntry.rev
			cur.followQueryRevision = staleEntry.revision
			cur.followTargets = slices.Clone(staleEntry.targets)
			cur.loading = false
			cur.loadingLabel = ""
		default:
			cur.loading = true
			cur.loadingLabel = label
		}
		return cur
	})
	req := &RegionLoadRequest{
		RouteKey:   page.Route().Key(),
		RegionID:   follower.ID(),
		PageRoute:  cloneRoute(page.Route()),
		FollowKind: "collection",
		TargetRef:  ref,
		Selected:   selected,
		Targets:    slices.Clone(targets),
		Rev:        rev,
		Region:     follower,
	}
	effects = append(effects, Effect{
		Kind:       EffectRegionLoad,
		Token:      tok,
		NodeID:     follower.ID(),
		Ref:        ref,
		RegionLoad: req,
		Payload: Map{
			"routeKey":   req.RouteKey,
			"regionID":   req.RegionID,
			"followKind": "collection",
		},
	})
	return s, page, effects
}

// ApplyPageLoaded hydrates a matching in-flight Page load or refresh.
// Stale events (tab switched, overlay closed, or superseded token) are dropped silently.
func (s Screen) ApplyPageLoaded(ev PageLoadedEvent) (Screen, bool) {
	if s.layers.Depth() == 0 {
		return s, false
	}
	top := s.Top()
	if top.Z() != ev.LayerZ {
		return s, false
	}
	page := top.Page()
	if ev.HostRegionID == "" {
		if page.Route().Key() != ev.RouteKey || !page.AcceptsLoad(ev.Token) {
			return s, false
		}
		if ev.Err != nil {
			s = s.withTop(page.FailLoad(ev.Rev)).Notify(ErrorToast(ev.Err))
			return s, true
		}
		next := s.withTop(page.Hydrate(ev.Page))
		if page.IsLoading() {
			next = next.completeJumpLocation(s)
		}
		return next, true
	}
	page, initial, applied := page.applyInnerPageLoaded(ev)
	if !applied {
		return s, false
	}
	next := s.withTop(page)
	if ev.Err != nil {
		return next.Notify(ErrorToast(ev.Err)), true
	}
	if initial {
		next = next.completeJumpLocation(s)
	}
	return next, true
}

func (p Page) applyInnerPageLoaded(ev PageLoadedEvent) (Page, bool, bool) {
	for _, host := range p.Regions() {
		child, ok := host.InnerTabs().ActivePage()
		if !ok {
			continue
		}
		if host.ID() == ev.HostRegionID && child.Route().Key() == ev.RouteKey && child.AcceptsLoad(ev.Token) {
			if ev.Err != nil {
				return p.withChildPage(host, child.FailLoad(ev.Rev)), false, true
			}
			return p.withChildPage(host, child.Hydrate(ev.Page)), child.IsLoading(), true
		}
		if next, initial, ok := child.applyInnerPageLoaded(ev); ok {
			return p.withChildPage(host, next), initial, true
		}
	}
	return p, false, false
}

// ApplyRegionLoaded hydrates a matching in-flight follower Region load.
// Stale events (cursor moved, tab switched, overlay closed, or superseded token) are dropped silently.
func (s Screen) ApplyRegionLoaded(ev RegionLoadedEvent) (Screen, bool) {
	if s.layers.Depth() == 0 {
		return s, false
	}
	page := s.Top().Page()
	if page.Route().Key() != ev.RouteKey {
		return s, false
	}
	region, ok := page.RegionByID(ev.RegionID)
	if !ok || !region.AcceptsLoad(ev.Token) {
		return s, false
	}
	if ev.Err != nil {
		s = s.UpdateRegion(ev.RegionID, func(cur Region) Region {
			return cur.failRegionLoad(ev.Ref, ev.Rev, ev.ChildRouteKey)
		}).Notify(ErrorToast(ev.Err))
		return s, true
	}
	if ev.FollowKind == "page" && ev.Page != nil {
		child := *ev.Page
		next := s.UpdateRegion(ev.RegionID, func(cur Region) Region {
			return cur.hydratePageFollow(child, ev.Ref, ev.Rev)
		})
		if ev.Navigation {
			next = next.RecordJumpFrom(s)
		}
		return next, true
	}
	s = s.UpdateRegion(ev.RegionID, func(cur Region) Region {
		return cur.hydrateCollectionFollow(ev.Nav, ev.Ref, ev.Rev, ev.Targets).addressDraft(page.reader)
	})
	return s, true
}

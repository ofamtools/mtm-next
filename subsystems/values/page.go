package values

import "slices"

// SettingsReader provides read-only access to live settings without importing internal/config.
type SettingsReader interface {
	String(key, fallback string) string
	Bool(key string, fallback bool) bool
	Int(key string, fallback int) int
}

// SettingsRev reports s's monotonic revision when s exposes one, allowing
// callers to cache resolved setting snapshots in O(1) without repeated loads.
func SettingsRev(s SettingsReader) (int64, bool) {
	if rev, ok := s.(interface{ SettingsRev() (int64, bool) }); ok {
		return rev.SettingsRev()
	}
	return 0, false
}

// PageLoader resolves routes into Page aggregates.
type PageLoader interface {
	Open(route Route) (Page, error)
}

// RecordRouteResolver selects a record's configured page in its live context.
type RecordRouteResolver interface {
	DefaultRoute(record Record) (Route, error)
}

// RecordRouteSource supplies declarative routes alongside page definitions.
type RecordRouteSource interface {
	DefaultRoute(record Record, settings SettingsReader) (Route, error)
}

// DefaultRoute uses the same resolver for opening, previews and inner tabs.
func (p Page) DefaultRoute(record Record) (Route, error) {
	if resolver, ok := p.loader.(RecordRouteResolver); ok {
		return resolver.DefaultRoute(record)
	}
	return record.DefaultRoute(), nil
}

// PageSpec is the plain input DTO handed to NewPage.
type PageSpec struct {
	ID                string
	Title             string
	Layout            string
	SplitRatioSetting string
	SplitRatioMax     int
	OverlayWidthPct   int
	OverlayHeightPct  int
	Live              bool
	InPlaceParams     []string
	Domain            string
	Loading           bool
	Record            Record
	Route             Route
	FocusID           string
	Regions           []Region
	Warnings          []string
	Reader            GraphReader
	Settings          SettingsReader
	Loader            PageLoader
}

// Page is the aggregate for one open route/tab or modal body.
type Page struct {
	properties        Map
	id                string
	title             string
	layout            string
	splitRatioSetting string
	splitRatioMax     int
	overlayWidthPct   int
	overlayHeightPct  int
	inPlaceParams     []string
	tabViews          map[string]Page
	tabSubject        Ref
	tabTitle          string
	tabID             string
	live              bool
	domain            string
	revision          int64
	queryRevision     queryRevision
	loading           bool
	loadToken         uint64
	refreshingRev     int64
	lastFailedRev     int64
	record            Record
	route             Route
	focusID           string
	regions           []Region
	warnings          []string
	reader            GraphReader
	settings          SettingsReader
	loader            PageLoader

	defaultFocusID        string
	presenceSettings      Map
	presenceSettingsError string
}

// NewPage constructs a Page from spec.
func NewPage(spec PageSpec) Page {
	rev := int64(0)
	if spec.Live && spec.Reader != nil && !spec.Loading {
		rev = spec.Reader.Rev()
	}
	p := Page{
		id:                spec.ID,
		title:             spec.Title,
		layout:            spec.Layout,
		splitRatioSetting: spec.SplitRatioSetting,
		splitRatioMax:     spec.SplitRatioMax,
		overlayWidthPct:   spec.OverlayWidthPct,
		overlayHeightPct:  spec.OverlayHeightPct,
		inPlaceParams:     spec.InPlaceParams,
		live:              spec.Live,
		domain:            spec.Domain,
		revision:          rev,
		loading:           spec.Loading,
		record:            spec.Record,
		route:             spec.Route,
		focusID:           spec.FocusID,
		defaultFocusID:    spec.FocusID,
		regions:           slices.Clone(spec.Regions),
		warnings:          slices.Clone(spec.Warnings),
		reader:            spec.Reader,
		settings:          spec.Settings,
		loader:            spec.Loader,
	}
	if p.live && !p.loading && p.reader != nil && p.queryKinds() != nil {
		p = p.atQueryLoadRevision()
	}
	return p.snapshotPresenceSettings()
}

func (p Page) OverlayWidthPct() int  { return p.overlayWidthPct }
func (p Page) OverlayHeightPct() int { return p.overlayHeightPct }

func (p Page) Layout() string            { return p.layout }
func (p Page) SplitRatioMax() int        { return p.splitRatioMax }
func (p Page) SplitRatioSetting() string { return p.splitRatioSetting }
func (p Page) ID() string                { return p.id }
func (p Page) TabTitle() string {
	if p.tabTitle != "" {
		return p.tabTitle
	}
	return p.Title()
}

// Title is the page's title, or the trail of the nested picker it consists of.
func (p Page) Title() string {
	if len(p.regions) == 1 && p.regions[0].nested != nil {
		return p.regions[0].Title()
	}
	return p.title
}
func (p Page) Record() Record { return p.record }
func (p Page) Route() Route   { return p.route }
func (p Page) FocusID() string {
	if r, ok := p.RegionByID(p.focusID); ok && r.Collapsed() {
		fallback, _ := p.presenceFocus()
		return fallback.ID()
	}
	return p.focusID
}
func (p Page) Regions() []Region {
	regions := slices.Clone(p.regions)
	for i, r := range regions {
		regions[i] = p.resolvePresence(r)
	}
	return regions
}
func (p Page) Warnings() []string {
	warnings := slices.Clone(p.warnings)
	for _, region := range p.regions {
		if warning := p.presenceWarning(region); warning != "" {
			warnings = append(warnings, warning)
		}
		warnings = append(warnings, region.nav.warnings...)
		warnings = append(warnings, region.nav.presetWarnings...)
	}
	return warnings
}

// Live reports whether the page refreshes when the graph changes.
func (p Page) Live() bool { return p.live }

// Domain names the app domain whose host page keeps this page in its inner tabs.
func (p Page) Domain() string { return p.domain }

// InnerTabHostID returns the first region declared as an inner-tab host, if any.
func (p Page) InnerTabHostID() string {
	for _, region := range p.regions {
		if region.IsInnerTabHost() {
			return region.ID()
		}
	}
	return ""
}

// DomainTabHostID identifies an open-ended host for pages of this domain.
func (p Page) DomainTabHostID() string {
	for _, region := range p.regions {
		if region.IsInnerTabHost() && !region.HasFixedTabs() {
			return region.ID()
		}
	}
	return ""
}

// Revision reports the graph revision read to build the page.
func (p Page) Revision() int64 { return p.revision }

func (p Page) Reader() GraphReader      { return p.reader }
func (p Page) Settings() SettingsReader { return p.settings }

// WithSettings supplies the settings dependency used by projection and bindings.
func (p Page) WithSettings(settings SettingsReader) Page {
	p.settings = settings
	return p.snapshotPresenceSettings()
}

func (p Page) Loader() PageLoader { return p.loader }

func (p Page) NounKind() string  { return "page" }
func (p Page) LocalMode() string { return "normal" }
func (p Page) Ref() Ref          { return runtimeRef(p.properties, "ui.page", p.id) }

// firstFocusableRegion returns the first focusable region, falling back to
// the first region when none are marked focusable.
func (p Page) firstFocusableRegion() (Region, bool) {
	var fallback Region
	var found bool
	for _, r := range p.regions {
		r = p.resolvePresence(r)
		if r.Focusable() {
			return r, true
		}
		if !r.Collapsed() && !found {
			fallback, found = r, true
		}
	}
	return fallback, found
}

// withDefaultFocus focuses the first focusable Region when nothing is focused
// yet or when the current focus targets a non-focusable Region.
func (p Page) withDefaultFocus() Page {
	if p.focusID != "" {
		if r, ok := p.RegionByID(p.focusID); ok {
			if r.Focusable() {
				return p
			}
			if r.Collapsed() {
				p.focusID = p.FocusID()
				return p
			}
		}
	}
	if r, ok := p.firstFocusableRegion(); ok {
		p.focusID = r.ID()
	}
	return p
}

// RegionByID returns the Region with id.
func (p Page) RegionByID(id string) (Region, bool) {
	for _, r := range p.regions {
		if r.ID() == id {
			return p.resolvePresence(r), true
		}
	}
	return Region{}, false
}

// FocusedRegion returns the currently focused Region (defaulting to the first focusable region).
func (p Page) FocusedRegion() (Region, bool) {
	if r, ok := p.RegionByID(p.focusID); ok {
		if r.Focusable() {
			return r, true
		}
		if r.Collapsed() {
			return p.presenceFocus()
		}
		if fallback, ok := p.firstFocusableRegion(); ok {
			return fallback, true
		}
		return r, true
	}
	return p.firstFocusableRegion()
}

func (p Page) trailRegion() (Region, bool) {
	if _, leaf := p.FocusedLeaf(); leaf.TrailField() != "" {
		return leaf, true
	}
	if focused, ok := p.FocusedRegion(); ok && focused.TrailField() != "" {
		return focused, true
	}
	for _, r := range p.regions {
		if r.TrailField() != "" {
			return r, true
		}
	}
	return Region{}, false
}

// TrailOverride returns the configured trailField value when a region declares one.
func (p Page) TrailOverride() (string, bool) {
	region, ok := p.trailRegion()
	if !ok {
		return "", false
	}
	field := region.TrailField()
	if val := region.trailValue(field); val != "" {
		return val, true
	}
	if val := Args(p.route.Params).String(field, ""); val != "" {
		return val, true
	}
	if !p.record.Ref().IsZero() {
		if val := p.record.Field(field).DisplayText(); val != "" {
			return val, true
		}
	}
	return "", false
}

// FocusedPath builds the Child -> Parent chain inside this Page for actions.Evaluate.
func (p Page) FocusedPath() []Capable {
	var path []Capable
	if r, ok := p.FocusedRegion(); ok {
		if child, ok := r.InnerTabs().ActivePage(); ok {
			return append(child.FocusedPath(), r, p)
		}
		if in, has := r.Input(); has {
			path = append(path, in)
		}
		if terminal, ok := p.TerminalRegion(r); ok {
			r = terminal
		}
		if r.ownsLeafFocus() || r.Kind() == RegionTerminal {
			path = append(path, r)
			if rec, hasRec := p.focusedRecord(r); hasRec {
				path = append(path, rec)
			}
		} else {
			if rec, hasRec := p.focusedRecord(r); hasRec {
				path = append(path, rec)
			}
			path = append(path, r)
		}
	} else if !p.record.Ref().IsZero() {
		path = append(path, p.record)
	}
	path = append(path, p)
	return path
}

func (p Page) focusedRecord(region Region) (Record, bool) {
	if record, ok := region.Selected(); ok {
		return record, true
	}
	if region.Kind() == RegionList || region.Kind() == RegionNav {
		return Record{}, false
	}
	if region.Follows() != "" {
		return p.FollowedRecord(region)
	}
	if !p.record.Ref().IsZero() {
		return p.record, true
	}
	if region.Kind() == RegionTerminal && region.PaneID() != "" && p.reader != nil {
		ref := Ref{Kind: "pane", ID: region.PaneID()}
		if cache := EntityCacheOf(p.reader); cache != nil {
			if syncer, ok := p.reader.(interface{ SyncLocalWrites() }); ok {
				syncer.SyncLocalWrites()
			}
			if rec, _, ok := cache.Get(ref); ok {
				return rec.WithReader(p.reader), true
			}
		}
		if rec, err := p.reader.Load(ref); err == nil {
			return rec, true
		}
	}
	return Record{}, false
}

// FollowedRecord returns the sibling's current selection for a follower.
func (p Page) FollowedRecord(region Region) (Record, bool) {
	source, ok := p.RegionByID(region.Follows())
	if !ok {
		return Record{}, false
	}
	return source.followedBy(region)
}

// DataSets returns every bound RecordSet across the page's regions.
func (p Page) DataSets() map[string]RecordSet {
	out := make(map[string]RecordSet, len(p.regions))
	for _, r := range p.regions {
		if r.Kind() == RegionList || r.Kind() == RegionNav {
			out[r.ID()] = r.Nav().VisibleItems()
		}
	}
	return out
}

// Focus returns a copy of Page with FocusID updated.
func (p Page) Focus(nodeID string) Page {
	p.focusID = nodeID
	p.focusID = p.FocusID()
	return p
}

// FocusNextRegion cycles focus to the next Region on this Page.
func (p Page) FocusNextRegion() Page { return p.stepRegion(1) }

// FocusPrevRegion cycles focus to the previous Region on this Page.
func (p Page) FocusPrevRegion() Page { return p.stepRegion(-1) }

func (p Page) stepRegion(delta int) Page {
	if next, ok := p.advanceRegion(delta); ok {
		return next
	}
	return p.focusEdge(delta)
}

func (p Page) advanceRegion(delta int) (Page, bool) {
	current, _ := p.FocusedRegion()
	if child, ok := current.InnerTabs().ActivePage(); ok {
		if next, moved := child.advanceRegion(delta); moved {
			return p.withChildPage(current, next), true
		}
	}
	if delta == 0 {
		return p, false
	}
	for index := p.focusedIndex() + delta; index >= 0 && index < len(p.regions); index += delta {
		if !p.resolvePresence(p.regions[index]).Focusable() {
			continue
		}
		return p.focusRegionEdge(p.regions[index], delta), true
	}
	return p, false
}

func (p Page) focusEdge(delta int) Page {
	if len(p.regions) == 0 {
		return p
	}
	if delta < 0 {
		for i := len(p.regions) - 1; i >= 0; i-- {
			if p.resolvePresence(p.regions[i]).Focusable() {
				return p.focusRegionEdge(p.regions[i], delta)
			}
		}
		for i := len(p.regions) - 1; i >= 0; i-- {
			if !p.resolvePresence(p.regions[i]).Collapsed() {
				return p.focusRegionEdge(p.regions[i], delta)
			}
		}
		return p
	}
	for i := 0; i < len(p.regions); i++ {
		if p.resolvePresence(p.regions[i]).Focusable() {
			return p.focusRegionEdge(p.regions[i], delta)
		}
	}
	for _, r := range p.regions {
		if !p.resolvePresence(r).Collapsed() {
			return p.focusRegionEdge(r, delta)
		}
	}
	return p
}

func (p Page) focusRegionEdge(region Region, delta int) Page {
	p = p.Focus(region.ID())
	if child, ok := region.InnerTabs().ActivePage(); ok {
		p = p.withChildPage(region, child.focusEdge(delta))
	}
	return p
}

func (p Page) focusedIndex() int {
	if current, ok := p.FocusedRegion(); ok {
		for i, r := range p.regions {
			if r.ID() == current.ID() {
				return i
			}
		}
	}
	return 0
}

// FocusNeighbor moves focus spatially using solved Layout geometry within this
// Page's regions, falling back to linear left/right order when unmeasured.
func (p Page) FocusNeighbor(l Layout, dir Dir) Page {
	next, _ := p.focusNeighbor(l, dir, "")
	return next
}

func (p Page) focusNeighbor(l Layout, dir Dir, prefix string) (Page, bool) {
	current, _ := p.FocusedRegion()
	if child, ok := current.InnerTabs().ActivePage(); ok {
		if next, moved := child.focusNeighbor(l, dir, InnerRegionPrefix(prefix+current.ID())); moved {
			return p.withChildPage(current, next), true
		}
	}
	ids := make([]string, 0, len(p.regions))
	for _, r := range p.regions {
		if p.resolvePresence(r).Focusable() {
			ids = append(ids, prefix+r.ID())
		}
	}
	if nextID, ok := l.Neighbor(prefix+current.ID(), dir, ids); ok {
		return p.Focus(nextID[len(prefix):]), true
	}
	idx := p.focusedIndex()
	if dir == DirRight {
		for i := idx + 1; i < len(p.regions); i++ {
			if p.resolvePresence(p.regions[i]).Focusable() {
				return p.Focus(p.regions[i].ID()), true
			}
		}
	}
	if dir == DirLeft {
		for i := idx - 1; i >= 0; i-- {
			if p.resolvePresence(p.regions[i]).Focusable() {
				return p.Focus(p.regions[i].ID()), true
			}
		}
	}
	return p, false
}

// UpdateRegion returns a copy of Page with region id transformed by fn.
func (p Page) UpdateRegion(id string, fn func(Region) Region) Page {
	next := slices.Clone(p.regions)
	for i, r := range next {
		if r.ID() == id {
			next[i] = fn(r)
			break
		}
	}
	p.regions = next
	p.focusID = p.FocusID()
	return p
}

func (p Page) refreshRecord(prior Ref, fresh Record) Page {
	if p.tabSubject == prior {
		p.tabSubject = fresh.Ref()
	}
	if p.record.Ref() == prior {
		p.record = fresh.InheritAncestry(p.record).InMode(p.record.LocalMode())
	}
	if p.route.Ref != nil && *p.route.Ref == prior {
		ref := fresh.Ref()
		p.route.Ref = &ref
	}
	p.regions = slices.Clone(p.regions)
	for i := range p.regions {
		p.regions[i] = p.regions[i].refreshRecord(prior, fresh)
	}
	return p
}

// Refresh reads a live page again when its graph changes.
func (p Page) Refresh() (Page, error) {
	if !p.live || p.reader == nil {
		return p.SyncCollections()
	}
	rev := p.reader.Rev()
	if rev == p.revision {
		return p.SyncCollections()
	}
	if next, unchanged := p.acceptUnchangedQueries(rev); unchanged {
		return next.SyncCollections()
	}
	return p.reload()
}

func (p Page) reload() (Page, error) {
	return p.reloadRoute(p.route)
}

func (p Page) reloadRoute(route Route) (Page, error) {
	next, err := p.loader.Open(route)
	if err != nil {
		return p, err
	}
	if p.focusID != "" {
		if r, ok := next.RegionByID(p.focusID); !ok || r.Focusable() {
			next = next.Focus(p.focusID)
		}
	}
	next = next.patchRuntime(p.properties)
	next.tabSubject, next.tabTitle, next.tabID = p.tabSubject, p.tabTitle, p.tabID
	next.tabViews = p.tabViews
	for _, old := range p.regions {
		next = next.UpdateRegion(old.ID(), func(fresh Region) Region { return old.refreshNested(p.loader, fresh) })
	}
	return next.SyncCollections()
}

// Capabilities returns live Page-level actions.
func (p Page) Capabilities() []Capability {
	return []Capability{
		p.pageCap("page.focusNext", "next region", Page.FocusNextRegion),
		p.pageCap("page.focusPrev", "previous region", Page.FocusPrevRegion),
		p.focusDirCap("page.focusLeft", "focus left", DirLeft),
		p.focusDirCap("page.focusRight", "focus right", DirRight),
		p.focusDirCap("page.focusUp", "focus above", DirUp),
		p.focusDirCap("page.focusDown", "focus below", DirDown),
		{Name: "page.focusFollower", Hint: "focus follower", Owner: p.Ref(), Apply: p.focusFollower},
		{Name: "page.collectionKinds", Hint: "list collection kinds", Owner: p.Ref(), Apply: p.collectionKinds},
		{Name: "page.selectRecord", Hint: "select a record in a region", Owner: p.Ref(), Apply: p.selectRecord},
		{
			Name:  "page.close",
			Hint:  "close",
			Owner: p.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen().Pop())
			},
		},
	}
}

func (p Page) pageCap(name, hint string, fn func(Page) Page) Capability {
	return Capability{
		Name: name, Hint: hint, Owner: p.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			s := rs.Screen()
			return rs.WithScreen(s.withTop(fn(s.Top().Page())))
		},
	}
}

func (p Page) focusDirCap(name, hint string, dir Dir) Capability {
	return Capability{
		Name: name, Hint: hint, Owner: p.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			s := rs.Screen()
			top := s.Top()
			next, _ := top.Page().focusNeighbor(s.Layout(), dir, LayerNodePrefix(top.Z()))
			return rs.WithScreen(s.withTop(next))
		},
	}
}

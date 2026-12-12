package values

import (
	"fmt"
	"maps"
	"strconv"
	"time"
)

// FollowDebounced is the FollowMode of a Region that previews the records
// of the noun its sibling has selected, loading them only once the
// selection has rested.
const FollowDebounced = "debounced"

// EffectPreviewSettle is the Effect asking the host to deliver a
// SettleEvent after the Effect's Delay.
const EffectPreviewSettle = "previewSettle"

// PreviewCache is an immutable set of first pages at a store revision.
type PreviewCache struct {
	revision      int64
	queryRevision queryRevision
	pages         map[string]Nav
}

// SyncRev drops pages from a different revision and reports invalidation.
func (c PreviewCache) SyncRev(revision int64) (PreviewCache, bool) {
	if c.revision == revision {
		return c, false
	}
	return PreviewCache{revision: revision}, true
}

// Get returns an earlier first page for kind.
func (c PreviewCache) Get(kind string) (RecordSet, bool) {
	nav, ok := c.pages[kind]
	return nav.Items(), ok
}

// Put keeps set as kind's first page without changing earlier snapshots.
func (c PreviewCache) Put(kind string, set RecordSet) PreviewCache {
	pages := make(map[string]Nav, len(c.pages)+1)
	maps.Copy(pages, c.pages)
	pages[kind] = NewNav(kind, set).withQueryResultDefaults()
	c.pages = pages
	return c
}

// DebounceGate is an immutable request for work after a stable selection.
type DebounceGate struct {
	delay   time.Duration
	pending bool
	want    string
	token   uint64
	count   int
}

// NewDebounce creates a disarmed gate with the supplied delay.
func NewDebounce(delay time.Duration) DebounceGate { return DebounceGate{delay: delay} }

// Arm returns a gate for key and advances the token, even for the same key.
func (g DebounceGate) Arm(key string, count int) DebounceGate {
	g.pending, g.want, g.count = true, key, count
	g.token++
	return g
}

// Disarm drops the pending request and preserves the token sequence.
func (g DebounceGate) Disarm() DebounceGate {
	g.pending, g.want, g.count = false, "", 0
	return g
}

// IsPending reports whether the gate has a request.
func (g DebounceGate) IsPending() bool { return g.pending }

// IsArmedFor reports whether this gate is waiting on key.
func (g DebounceGate) IsArmedFor(key string) bool { return g.IsPending() && g.Want() == key }

// Matches reports whether key and token identify the current request.
func (g DebounceGate) Matches(key string, token uint64) bool {
	return g.IsArmedFor(key) && g.Token() == token
}

// Want returns the pending key.
func (g DebounceGate) Want() string { return g.want }

// Token returns the most recently assigned token.
func (g DebounceGate) Token() uint64 { return g.token }

// Count returns the pending request's known record count.
func (g DebounceGate) Count() int { return g.count }

// Delay returns the gate's configured delay.
func (g DebounceGate) Delay() time.Duration { return g.delay }

// Effect describes delivery of the pending request, or the zero effect when disarmed.
func (g DebounceGate) Effect(nodeID string) Effect {
	if !g.IsPending() {
		return Effect{}
	}
	return Effect{
		Kind:   EffectPreviewSettle,
		NodeID: nodeID,
		Delay:  g.Delay(),
		Token:  g.Token(),
		Ref:    Ref{Kind: g.Want()},
	}
}

// LoadingLabel describes a pending request with its known record count.
func (g DebounceGate) LoadingLabel() string {
	if !g.IsPending() {
		return ""
	}
	return fmt.Sprintf("Loading %s (%s records)...", g.Want(), FormatCount(g.Count()))
}

// withDelay sets the delay for the request's delivery.
func (g DebounceGate) withDelay(delay time.Duration) DebounceGate {
	g.delay = delay
	return g
}

type previewNav struct {
	nav Nav
	rev int64
}

// PreviewSlot owns a region's displayed noun, pending request, and cached pages.
type PreviewSlot struct {
	shownKind string
	cache     PreviewCache
	gate      DebounceGate
	navs      map[string]previewNav
	navOrder  []string
}

func (s PreviewSlot) syncRev(rev int64, reader GraphReader) PreviewSlot {
	cache, invalidated := s.cache.SyncRev(rev)
	if !invalidated && (s.cache.queryRevision.known || len(s.cache.pages) > 0 || s.gate.IsPending()) {
		return s
	}
	cache.queryRevision = readQueryRevision(reader, rev)
	if invalidated && s.cache.queryRevision.known && cache.queryRevision.known {
		cache.pages = make(map[string]Nav)
		navs := maps.Clone(s.navs)
		for kind, set := range s.cache.pages {
			if s.cache.queryRevision.unchanged(cache.queryRevision, reader, []string{kind}) {
				cache.pages[kind] = set
				if prior, ok := navs[kind]; ok && prior.rev == s.cache.revision {
					prior.rev = rev
					navs[kind] = prior
				}
			}
		}
		s.navs = navs
	}
	s.cache = cache
	if invalidated && !s.gate.IsPending() {
		if _, kept := cache.Get(s.shownKind); !kept {
			s.shownKind = ""
		}
	}
	return s
}

func (s PreviewSlot) isCurrent(kind string) bool {
	if s.gate.IsPending() {
		return s.gate.IsArmedFor(kind)
	}
	return s.shownKind == kind
}

func (s PreviewSlot) accepts(kind string, token uint64) bool {
	return s.gate.Matches(kind, token)
}

func (s PreviewSlot) loadingLabel() string { return s.gate.LoadingLabel() }

func (s PreviewSlot) pending() (kind string, count int, token uint64, ok bool) {
	if !s.gate.IsPending() {
		return "", 0, 0, false
	}
	return s.gate.Want(), s.gate.Count(), s.gate.Token(), true
}

func (s PreviewSlot) cached(kind string) (RecordSet, bool) { return s.cache.Get(kind) }

func (s PreviewSlot) store(kind string, set RecordSet) PreviewSlot {
	s.cache = s.cache.Put(kind, set)
	return s
}

func (s PreviewSlot) shown() string { return s.shownKind }

func (s PreviewSlot) saveNav(kind string, rev int64, nav Nav) PreviewSlot {
	if kind == "" {
		return s
	}
	if !nav.hasViewState() {
		if _, ok := s.navs[kind]; !ok {
			return s
		}
		navs := make(map[string]previewNav, len(s.navs))
		maps.Copy(navs, s.navs)
		delete(navs, kind)
		s.navs = navs
		s.navOrder = removeScopedCacheOrder(s.navOrder, kind)
		return s
	}
	navs := make(map[string]previewNav, len(s.navs)+1)
	maps.Copy(navs, s.navs)
	navs[kind] = previewNav{nav: nav, rev: rev}
	s.navOrder = touchScopedCacheOrder(s.navOrder, kind, maxScopedNavs, navs)
	s.navs = navs
	return s
}

func (s PreviewSlot) request(kind string, count int) (PreviewSlot, Nav) {
	s.gate = s.gate.Arm(kind, count)
	s.shownKind = ""
	return s, NewNav(kind, NewRecordSet(nil, nil))
}

func (s PreviewSlot) show(kind string) (PreviewSlot, Nav) {
	s.gate = s.gate.Disarm()
	s.shownKind = kind
	fresh := s.cache.pages[kind]
	prior, ok := s.navs[kind]
	if !ok {
		return s, fresh
	}
	navs := make(map[string]previewNav, len(s.navs))
	maps.Copy(navs, s.navs)
	delete(navs, kind)
	s.navs = navs
	s.navOrder = removeScopedCacheOrder(s.navOrder, kind)
	if prior.rev == s.cache.revision {
		return s, prior.nav
	}
	return s, prior.nav.refresh(fresh)
}

func (s PreviewSlot) clear(title string) (PreviewSlot, Nav) {
	s.gate = s.gate.Disarm()
	s.shownKind = ""
	return s, NewNav(title, NewRecordSet(nil, nil))
}

func (s PreviewSlot) follow(sel Record, selected bool, rev int64, nodeID, fallbackTitle string, nav Nav, delay time.Duration, reader GraphReader) (PreviewSlot, Nav, *Effect) {
	if !selected {
		s = s.saveNav(s.shownKind, s.cache.revision, nav)
		cleared, empty := s.clear(fallbackTitle)
		return cleared, empty, nil
	}
	kind := sel.NamedKind()
	shown, priorRev := s.shownKind, s.cache.revision
	s = s.syncRev(rev, reader)
	if shown != "" && (s.shownKind != shown || shown != kind) {
		if s.shownKind == shown {
			priorRev = rev
		}
		s = s.saveNav(shown, priorRev, nav)
	}
	if s.isCurrent(kind) {
		return s, nav, nil
	}
	if _, ok := s.cached(kind); ok {
		shown, loaded := s.show(kind)
		return shown, loaded, nil
	}
	s.gate = s.gate.withDelay(delay)
	s, nav = s.request(kind, Args(sel.Raw()).Int("count", 0))
	effect := s.gate.Effect(nodeID)
	return s, nav, &effect
}

// PreviewKind returns the noun kind whose records this Region shows.
func (r Region) PreviewKind() string { return r.preview.shown() }

// CachedPreview returns the first page loaded earlier for kind.
func (r Region) CachedPreview(kind string) (RecordSet, bool) { return r.preview.cached(kind) }

// StorePreview keeps set as kind's first page.
func (r Region) StorePreview(kind string, set RecordSet) Region {
	r.preview = r.preview.store(kind, set)
	return r
}

// PendingPreview returns the load this Region is waiting on: the noun
// kind, its record count, and the token a SettleEvent must carry.
func (r Region) PendingPreview() (kind string, count int, token uint64, ok bool) {
	return r.preview.pending()
}

// PreviewLoadingLabel describes a pending preview, or returns an empty label.
func (r Region) PreviewLoadingLabel() string { return r.preview.loadingLabel() }

// RequestPreview marks kind (count records) as waiting to load, under a
// new token that outdates every earlier request. Nothing is shown meanwhile.
func (r Region) RequestPreview(kind string, count int) Region {
	if r.preview.shownKind != "" && r.preview.shownKind != kind {
		r.preview = r.preview.saveNav(r.preview.shownKind, r.preview.cache.revision, r.nav)
	}
	r.preview, r.nav = r.preview.request(kind, count)
	return r
}

// ShowPreview shows kind's cached first page at once, dropping any pending
// load. It reports false, changing nothing, when kind is not cached.
func (r Region) ShowPreview(kind string) (Region, bool) {
	_, ok := r.CachedPreview(kind)
	if !ok {
		return r, false
	}
	if r.preview.shownKind != "" && r.preview.shownKind != kind {
		r.preview = r.preview.saveNav(r.preview.shownKind, r.preview.cache.revision, r.nav)
	}
	r.preview, r.nav = r.preview.show(kind)
	return r, true
}

// SettlePreview completes the pending load of kind with set, caching and
// showing it. A kind or token that is not the pending one is stale: the
// Region is returned unchanged and false.
func (r Region) SettlePreview(kind string, token uint64, set RecordSet) (Region, bool) {
	if !r.acceptsPreview(kind, token) {
		return r, false
	}
	r.preview, r.nav = r.preview.store(kind, set).show(kind)
	return r, true
}

func (r Region) acceptsPreview(kind string, token uint64) bool {
	return r.preview.accepts(kind, token)
}

// ClearPreview shows nothing and waits on nothing; the cache is kept.
func (r Region) ClearPreview() Region {
	r.preview = r.preview.saveNav(r.preview.shownKind, r.preview.cache.revision, r.nav)
	r.preview, r.nav = r.preview.clear(r.Title())
	return r
}

// followPreview updates a follower and schedules a settle only on a cache miss.
func (r Region) followPreview(sel Record, selected bool, rev int64, delay time.Duration, reader GraphReader) (Region, *Effect) {
	slot, nav, effect := r.preview.follow(sel, selected, rev, r.ID(), r.Title(), r.Nav(), delay, reader)
	r.preview, r.nav = slot, nav
	return r, effect
}

// SyncPreviews brings every debounced follower on the Page in line with
// its sibling's selection.
func (p Page) SyncPreviews(rev int64, delay time.Duration) (Page, []Effect) {
	followers := p.debouncedFollowers()
	if len(followers) == 0 {
		return p, nil
	}
	if p.reader != nil {
		rev = p.reader.Rev()
	}
	var effects []Effect
	for _, r := range followers {
		sel, ok := p.siblingSelection(r)
		next, fx := r.followPreview(sel, ok, rev, delay, p.reader)
		p = p.UpdateRegion(next.ID(), func(Region) Region { return next })
		effects = appendPreviewEffect(effects, fx)
	}
	return p, effects
}

func (p Page) debouncedFollowers() []Region {
	var followers []Region
	for _, r := range p.regions {
		if r.FollowMode() == FollowDebounced {
			followers = append(followers, r)
		}
	}
	return followers
}

func (p Page) siblingSelection(follower Region) (Record, bool) {
	source, ok := p.RegionByID(follower.Follows())
	if !ok {
		return Record{}, false
	}
	return source.Selected()
}

func appendPreviewEffect(effects []Effect, effect *Effect) []Effect {
	if effect != nil {
		return append(effects, *effect)
	}
	return effects
}

// SyncPreviews syncs the debounced followers of the top layer's Page.
func (s Screen) SyncPreviews(delay time.Duration) (Screen, []Effect) {
	page, effects := s.Top().Page().SyncPreviews(s.StoreRev(), delay)
	return s.withTop(page), effects
}

// AcceptsPreviewSettle reports whether ev still matches a pending preview on top.
func (s Screen) AcceptsPreviewSettle(ev SettleEvent) bool {
	region, ok := s.Top().Page().RegionByID(ev.RegionID)
	return ok && region.acceptsPreview(ev.Kind, ev.Token)
}

// SettlePreview caches and displays set for a matching pending preview.
func (s Screen) SettlePreview(ev SettleEvent, set RecordSet) Screen {
	region, ok := s.Top().Page().RegionByID(ev.RegionID)
	if !ok {
		return s
	}
	settled, ok := region.SettlePreview(ev.Kind, ev.Token, set)
	if !ok {
		return s
	}
	return s.UpdateRegion(ev.RegionID, func(Region) Region { return settled })
}

// AsSettleEvent returns the input event addressed by a preview settle effect.
func (fx Effect) AsSettleEvent() SettleEvent {
	return SettleEvent{RegionID: fx.NodeID, Kind: fx.Ref.Kind, Token: fx.Token, Filter: fx.Kind == EffectFilterSettle}
}

// FormatCount writes n with thousands separators (10000 -> "10,000").
func FormatCount(n int) string {
	digits := strconv.Itoa(n)
	sign := ""
	if n < 0 {
		sign, digits = "-", digits[1:]
	}
	out := make([]byte, 0, len(digits)+len(digits)/3)
	for i := range len(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, digits[i])
	}
	return sign + string(out)
}

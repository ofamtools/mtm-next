package ui

import (
	"container/list"
	"fmt"
	"reflect"
	"sync/atomic"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

const maxProjectionCacheEntries = 256

var (
	projectionCacheKey atomic.Uint64
	nextProjectorID    atomic.Uint64
)

type readerRevision struct {
	reader values.GraphReader
	rev    int64
}

func (p *projection) revision(reader values.GraphReader) int64 {
	if reader == nil {
		return 0
	}
	for _, stamp := range p.readers {
		if sameGraphReader(stamp.reader, reader) {
			return stamp.rev
		}
	}
	rev := reader.Rev()
	p.readers = append(p.readers, readerRevision{reader, rev})
	return rev
}

func (p *projection) nonIndexedRev(reader values.GraphReader) int64 {
	if reader == nil {
		return 0
	}
	for _, stamp := range p.nonIndexedReaders {
		if sameGraphReader(stamp.reader, reader) {
			return stamp.rev
		}
	}
	var rev int64
	if nr, ok := reader.(interface{ NonIndexedRev() int64 }); ok {
		rev = nr.NonIndexedRev()
	}
	p.nonIndexedReaders = append(p.nonIndexedReaders, readerRevision{reader, rev})
	return rev
}

func sameGraphReader(a, b values.GraphReader) bool {
	t := reflect.TypeOf(a)
	return t == reflect.TypeOf(b) && (t == nil || reflect.ValueOf(a).Comparable() && reflect.ValueOf(b).Comparable() && a == b)
}

type placementKey struct {
	route   string
	id      string
	view    string
	focused bool
}

type projectionEntry struct {
	key  placementKey
	view projectedView
}

type projectionCache struct {
	projectorID uint64
	maxEntries  int
	lru         *list.List
	entries     map[placementKey]*list.Element
}

func newProjectionCache(maxEntries int) *projectionCache {
	if maxEntries <= 0 {
		maxEntries = maxProjectionCacheEntries
	}
	return &projectionCache{
		projectorID: nextProjectorID.Add(1),
		maxEntries:  maxEntries,
		lru:         list.New(),
		entries:     make(map[placementKey]*list.Element, 64),
	}
}

func (c *projectionCache) subID(key placementKey) string {
	return fmt.Sprintf("proj:%d:%s\x00%s\x00%s\x00%t", c.projectorID, key.route, key.id, key.view, key.focused)
}

func (c *projectionCache) get(key placementKey) (*projectedView, bool) {
	if c == nil || c.entries == nil {
		return nil, false
	}
	elem, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.lru.MoveToFront(elem)
	entry := elem.Value.(*projectionEntry)
	return &entry.view, true
}

func (c *projectionCache) put(key placementKey, view projectedView) {
	if c == nil {
		return
	}
	if c.entries == nil {
		c.lru = list.New()
		c.entries = make(map[placementKey]*list.Element, 64)
	}
	if elem, ok := c.entries[key]; ok {
		entry := elem.Value.(*projectionEntry)
		if entry.view.depIndex != nil && entry.view.subscribed &&
			(entry.view.depIndex != view.depIndex || !view.subscribed) {
			entry.view.depIndex.Unsubscribe(entry.view.subID)
		}
		entry.view = view
		c.lru.MoveToFront(elem)
		return
	}
	if c.lru.Len() >= c.maxEntries {
		if oldest := c.lru.Back(); oldest != nil {
			old := oldest.Value.(*projectionEntry)
			old.view.unsubscribe()
			delete(c.entries, old.key)
			c.lru.Remove(oldest)
		}
	}
	entry := &projectionEntry{key: key, view: view}
	c.entries[key] = c.lru.PushFront(entry)
}

func (c *projectionCache) len() int {
	if c == nil {
		return 0
	}
	return len(c.entries)
}

type viewDependencies struct {
	view, route, theme   string
	runtimeRev           uint64
	readerRev            int64
	depVersion           uint64
	size                 values.Size
	geometry             values.Rect
	input                values.ViewInput
	inputFP              values.TextInputFingerprint
	registry, decorators uint64
	hints                pickerHintSettings
	adapterState         any
}

type pickerHintSettings struct {
	enabled         bool
	modes, alphabet string
	baseModes       []string
}

type mountedRevision struct {
	screen, page int64
}

type projectedView struct {
	deps        viewDependencies
	mounted     mountedRevision
	reader      values.GraphReader
	depIndex    *values.DependencyIndex
	subID       string
	subscribed  bool
	usesRuntime bool
	node        ui.ViewNode
	expires     time.Time
	prepared    map[preparationKey]preparedValue
}

func (v *projectedView) unsubscribe() {
	if v.depIndex != nil && v.subscribed && v.subID != "" {
		v.depIndex.Unsubscribe(v.subID)
	}
}

// projectView looks up and maintains a bounded LRU cache of mounted view
// projections keyed by (route, placement, view, focused) and subscribed to
// DependencyIndex for O(1) targeted invalidation.
func (p RegionProjector) projectView(r values.Region, id string, in values.ViewInput, view, route string) ui.ViewNode {
	views := p.projector.views
	reader := p.page.Reader()
	deps := viewDependencies{
		view: view, route: route, theme: p.screen.Theme(), size: p.screen.Size(),
		registry: views.Revision(), decorators: views.decorators.Revision(), input: in,
	}
	if in.Input != nil {
		deps.inputFP = in.Input.Fingerprint()
		// Strip the closure-bearing *TextInput from deps so DeepEqual compares
		// active editors via pure comparable TextInputFingerprint values.
		deps.input.Input = nil
	}
	var hasGeom bool
	deps.geometry, hasGeom = p.screen.Layout().InnerRectOf(id)
	if in.Nav != nil {
		snap := p.projector.activeSettings(p.output)
		if enabled, modes, alphabet := snap.pickerHints(p.page.Settings()); enabled {
			deps.hints.enabled = true
			deps.hints.modes = modes
			deps.hints.alphabet = alphabet
			deps.hints.baseModes = r.BaseModes()
		}
	}
	if rawAdapter, ok := views.Lookup(view); ok {
		if adapter, ok := rawAdapter.(AdapterFunc); ok && adapter.projectionState != nil {
			deps.adapterState = adapter.projectionState(r)
		}
	}

	focusedParam, _ := in.Params["focused"].(bool)
	key := placementKey{route: route, id: id, view: view, focused: focusedParam}
	var previous *projectedView
	var found bool
	if !p.projector.ephemeral {
		previous, found = p.projector.cache.get(key)
	}

	// Prepared values and adapters that resolve through the graph depend on
	// their subscribed records (or reader revision when no DependencyIndex exists).
	graphDependent := views.dependsOnGraph(view, in)
	var depIndex *values.DependencyIndex
	var runtime *Runtime
	var directRuntime bool
	if graphDependent {
		depIndex = values.DependencyIndexOf(reader)
		runtime = p.projector.runtime
		if direct, ok := reader.(*Runtime); ok {
			runtime = direct
			directRuntime = true
		}
		if depIndex != nil && (!found || previous.subscribed) {
			deps.readerRev = p.output.nonIndexedRev(reader)
			if found && previous.depIndex == depIndex && previous.subscribed {
				deps.depVersion = depIndex.SubscriberVersion(previous.subID)
			}
		} else {
			deps.readerRev = p.output.revision(reader)
		}
		if runtime != nil && (directRuntime || (found && previous.usesRuntime)) {
			deps.runtimeRev = runtime.projectionRevision()
		}
	} else {
		reader = nil
	}

	cacheable := !p.projector.ephemeral && (!graphDependent || reader != nil && sameGraphReader(reader, reader))
	sameReader := found && cacheable && sameGraphReader(reader, previous.reader)
	mounted := mountedRevision{p.screen.StoreRev(), p.page.Revision()}
	if found && sameReader && views.sameProjectionInputs(deps, previous.deps, mounted != previous.mounted) &&
		(previous.expires.IsZero() || p.output.now.Before(previous.expires)) {
		previous.deps.input.Nav, previous.deps.input.Set = in.Nav, in.Set
		previous.mounted = mounted
		return previous.node
	}

	// Keep the dependency snapshot and the adapter's mutable parameter
	// containers separate. Mounted value objects share immutable storage.
	deps.input.Params = values.CopyJSONMap(in.Params)
	in.Params = values.CopyJSONMap(in.Params)
	if in.Nav != nil && deps.hints.enabled {
		nav := r.WithPickerHints(p.page.Settings()).Nav()
		in.Nav = &nav
		if rec, ok := nav.Selected(); ok {
			in.Record = &rec
		}
	}

	// When switching tabs or opening a modal, the first pre-Reflow pass may not
	// have this region's rect in Screen.Layout() yet. Keep the cached measured
	// entry intact so the post-Reflow pass hits the LRU with its exact CacheKey.
	transientUnmeasured := !hasGeom && found && previous.deps.geometry != (values.Rect{})
	storeInCache := cacheable && !transientUnmeasured

	var subID string
	var inputDeps []values.DepKey
	var verBefore uint64
	if storeInCache && graphDependent && depIndex != nil {
		subID = p.projector.cache.subID(key)
		inputDeps = collectInputDeps(r, view, in)
		if len(inputDeps) > 0 {
			depIndex.Subscribe(subID, inputDeps)
			verBefore = depIndex.SubscriberVersion(subID)
		}
	}

	result := projectedView{deps: deps, mounted: mounted, reader: reader}
	if _, fixed := in.Params["now"].(time.Time); !fixed {
		in.Params["now"] = p.output.now
		in.Params[timestampExpiryParam] = &result.expires
	}
	prepSettings := p.page.Settings()
	if prepSettings == nil {
		prepSettings = p.projector.settings
	}
	prep := viewPreparation{view: view, id: id, region: r, reader: p.page.Reader(), settings: prepSettings}
	if found && sameReader && deps.view == previous.deps.view && deps.registry == previous.deps.registry &&
		deps.readerRev == previous.deps.readerRev && deps.depVersion == previous.deps.depVersion &&
		deps.runtimeRev == previous.deps.runtimeRev && (!graphDependent || depIndex == nil || previous.subscribed) {
		prep.previous = previous.prepared
	}

	var readsBefore uint64
	if runtime != nil {
		readsBefore = runtime.readCount()
	}
	node, err := views.build(view, in, &prep)
	if err != nil {
		p.output.warn(err)
		return textNode(id, err.Error(), "error")
	}
	// Scroll state is keyed by route so it never bleeds across selections.
	node = newNodeBuilder(node).WithProp("scrollKey", r.ID()+"@"+route).WithFact("view", view).Node()
	if storeInCache {
		stampCacheKeys(&node)
		if graphDependent {
			usesRuntime := directRuntime || (runtime != nil && runtime.readCount() != readsBefore)
			result.usesRuntime = usesRuntime
			if usesRuntime && runtime != nil {
				result.deps.runtimeRev = runtime.projectionRevision()
			}
			if depIndex != nil {
				allDeps, extended := collectBuiltDeps(inputDeps, prep.current, node)
				if len(allDeps) > 0 {
					if extended || len(inputDeps) == 0 {
						depIndex.Subscribe(subID, allDeps)
						if len(inputDeps) == 0 {
							verBefore = depIndex.SubscriberVersion(subID)
						}
					}
					result.depIndex = depIndex
					result.subID = subID
					result.subscribed = true
					result.deps.depVersion = verBefore
					result.deps.readerRev = p.output.nonIndexedRev(reader)
				} else {
					result.deps.readerRev = p.output.revision(reader)
				}
			}
		}
		result.node = node
		result.prepared = prep.current
		p.projector.cache.put(key, result)
	}
	return node
}

// stampCacheKeys assigns fresh monotonic CacheKeys to newly projected root
// nodes (including composites) and recursively to cacheable children inside
// volatile containers (KindScroll, KindOverlay, or containers wrapping
// scrollable leaves) so recordToneCache, cardCache, markdownGeometry, and
// ochazuke.Renderer all hit cleanly without polluting caches with tiny leaves.
func stampCacheKeys(node *ui.ViewNode) {
	if node == nil {
		return
	}
	if node.CacheKey == 0 && node.Kind != ui.KindRaw {
		node.CacheKey = projectionCacheKey.Add(1)
	}
	if !hasVolatileSubtree(node) {
		return
	}
	for i := range node.Children {
		stampCacheKeys(&node.Children[i])
	}
}

func isScrollFollowKind(kind string) bool {
	switch kind {
	case ui.KindTree, ui.KindTable, ui.KindForm, ui.KindPicker, ui.KindInput:
		return true
	}
	return false
}

func hasVolatileSubtree(n *ui.ViewNode) bool {
	if n.Kind == ui.KindScroll || n.Kind == ui.KindOverlay {
		return true
	}
	for i := range n.Children {
		if hasVolatileDescendant(&n.Children[i]) {
			return true
		}
	}
	return false
}

func hasVolatileDescendant(n *ui.ViewNode) bool {
	if n.Kind == ui.KindScroll || n.Kind == ui.KindOverlay || isScrollFollowKind(n.Kind) {
		return true
	}
	for i := range n.Children {
		if hasVolatileDescendant(&n.Children[i]) {
			return true
		}
	}
	return false
}

func isSingleRecordView(r values.Region, view string) bool {
	if r.Kind() == values.RegionDetail {
		return true
	}
	if r.Follows() != "" && r.FollowMode() != values.FollowDebounced && !r.IsCollectionFollower() {
		return true
	}
	switch view {
	case "show", "relation-graph", "approval-detail", "edit", "inspect", "record-markdown":
		return true
	}
	return false
}

func collectInputDeps(r values.Region, view string, in values.ViewInput) []values.DepKey {
	var deps []values.DepKey
	seen := make(map[values.DepKey]struct{}, 8)
	add := func(dep values.DepKey) {
		if dep.Kind == 0 {
			return
		}
		if _, ok := seen[dep]; ok {
			return
		}
		seen[dep] = struct{}{}
		deps = append(deps, dep)
	}
	for _, kind := range values.Args(in.Params).Strings("dependencyKinds") {
		add(values.KindDep(kind))
	}
	addRecord := func(rec values.Record) {
		ref := rec.Ref()
		if ref.IsZero() {
			return
		}
		add(values.RefDep(ref))
		add(values.RelationDep(ref, ""))
		for _, f := range rec.Fields() {
			if target, ok := f.AsRef(); ok && !target.IsZero() {
				add(values.RefDep(target))
			} else if refs, ok := f.Value.([]values.Ref); ok {
				for _, target := range refs {
					if !target.IsZero() {
						add(values.RefDep(target))
					}
				}
			}
		}
	}
	if in.Record != nil {
		addRecord(*in.Record)
	}
	if in.Route != nil && in.Route.Ref != nil && !in.Route.Ref.IsZero() {
		add(values.RefDep(*in.Route.Ref))
		add(values.RelationDep(*in.Route.Ref, ""))
	}
	if !isSingleRecordView(r, view) {
		if in.Route != nil && in.Route.SetSpec != nil && in.Route.SetSpec.Kind != "" {
			add(values.KindDep(in.Route.SetSpec.Kind))
		}
		if kind := r.PreviewKind(); kind != "" {
			add(values.KindDep(kind))
		}
		if in.Nav != nil {
			if sel, ok := in.Nav.Selected(); ok {
				addRecord(sel)
			}
			vp, _ := in.Nav.ViewportItems()
			for _, rec := range vp.Items() {
				addRecord(rec)
				if rec.Kind() != "" {
					add(values.KindDep(rec.Kind()))
				}
			}
			if vp.Empty() {
				if first, ok := in.Nav.Items().First(); ok && first.Kind() != "" {
					add(values.KindDep(first.Kind()))
				}
			}
		}
		if in.Set != nil {
			small := in.Set.Len() <= 32
			for _, rec := range in.Set.Items() {
				if small {
					addRecord(rec)
				}
				if rec.Kind() != "" {
					add(values.KindDep(rec.Kind()))
				}
			}
		}
	}
	return deps
}

func collectBuiltDeps(base []values.DepKey, prepared map[preparationKey]preparedValue, node ui.ViewNode) ([]values.DepKey, bool) {
	deps := base
	seen := make(map[values.DepKey]struct{}, len(base)+8)
	for _, d := range base {
		seen[d] = struct{}{}
	}
	extended := false
	add := func(dep values.DepKey) {
		if dep.Kind == 0 {
			return
		}
		if _, ok := seen[dep]; ok {
			return
		}
		seen[dep] = struct{}{}
		deps = append(deps, dep)
		extended = true
	}
	addRef := func(ref values.Ref) {
		if !ref.IsZero() {
			add(values.RefDep(ref))
		}
	}
	addApproval := func(item values.ApprovalItem) {
		if !item.Ref.IsZero() {
			add(values.RefDep(item.Ref))
			add(values.RelationDep(item.Ref, ""))
		}
		addRef(item.PaneRef)
		addRef(item.TaskRef)
		addRef(item.LaneRef)
	}
	for _, pv := range prepared {
		switch v := pv.value.(type) {
		case []values.PropertyPresentation:
			for _, pp := range v {
				addRef(pp.Target())
			}
		case values.RelationGraph:
			for _, gn := range v.Nodes {
				if !gn.Ref.IsZero() {
					add(values.RefDep(gn.Ref))
					add(values.RelationDep(gn.Ref, ""))
				}
			}
		case authoredSource:
			addRef(v.ref)
			if v.query.Kind != "" {
				add(values.KindDep(v.query.Kind))
			}
			for _, record := range v.set.Items() {
				addRef(record.Ref())
			}
		case values.ApprovalItem:
			addApproval(v)
		case map[values.Ref]values.ApprovalItem:
			for _, item := range v {
				addApproval(item)
			}
		case preparedOutlineStatusBadges:
			for _, kind := range v.relatedKinds {
				add(values.KindDep(kind))
			}
		}
	}
	var walk func(n *ui.ViewNode)
	walk = func(n *ui.ViewNode) {
		if n.Ref != nil && n.Ref.Kind != "" && n.Ref.ID != "" {
			add(values.RefDep(values.Ref{Kind: n.Ref.Kind, ID: n.Ref.ID}))
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(&node)
	return deps, extended
}

func (r *ViewRegistry) sameProjectionInputs(current, prior viewDependencies, remounted bool) bool {
	// Prefer the shared navigation values on ordinary turns. A source refresh
	// can replace the full collection while leaving a mounted viewport equal.
	if !remounted && reflect.DeepEqual(current, prior) {
		return true
	}
	if current.hints.enabled || prior.hints.enabled || current.view != prior.view {
		return remounted && reflect.DeepEqual(current, prior)
	}
	adapter, _ := r.Lookup(current.view)
	collection, ok := adapter.(interface {
		MountedCollection(values.ViewInput) (any, bool)
	})
	if !ok {
		return remounted && reflect.DeepEqual(current, prior)
	}
	currentInput, priorInput := current.input, prior.input
	current.input.Nav, current.input.Set = nil, nil
	prior.input.Nav, prior.input.Set = nil, nil
	if !reflect.DeepEqual(current, prior) {
		return false
	}
	mounted, declared := collection.MountedCollection(currentInput)
	if !declared {
		current.input, prior.input = currentInput, priorInput
		return remounted && reflect.DeepEqual(current, prior)
	}
	previous, _ := collection.MountedCollection(priorInput)
	return reflect.DeepEqual(mounted, previous)
}

func (p *Projector) invalidate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, entry := range p.cache.entries {
		entry.Value.(*projectionEntry).view.unsubscribe()
	}
	p.cache = newProjectionCache(maxProjectionCacheEntries)
}

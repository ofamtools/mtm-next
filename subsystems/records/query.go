package records

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/ext/sqlite"
	"ofam.dev/mtm-next/subsystems/search"
	"ofam.dev/mtm-next/subsystems/values"
)

const refinedQueryCacheSize = 8

type refinedCacheEntry struct {
	key      string
	storeRev int64
	regRev   int64
	items    []values.Record
	fields   []values.Field
	kinds    []string
}

type refinedQueryCache struct {
	mu      sync.Mutex
	max     int
	entries []refinedCacheEntry
	hits    int64
	misses  int64
}

func newRefinedQueryCache(maxEntries int) *refinedQueryCache {
	return &refinedQueryCache{max: maxEntries}
}

func (c *refinedQueryCache) get(key string, storeRev, regRev int64, unchanged func(int64, int64, []string) bool) (refinedCacheEntry, bool) {
	if c == nil {
		return refinedCacheEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.entries {
		if entry.key != key {
			continue
		}
		if entry.regRev == regRev && (entry.storeRev == storeRev ||
			entry.kinds != nil && unchanged(entry.storeRev, storeRev, entry.kinds)) {
			entry.storeRev = storeRev
			if i > 0 {
				copy(c.entries[1:i+1], c.entries[:i])
			}
			c.entries[0] = entry
			c.hits++
			return entry, true
		}
		break
	}
	c.misses++
	return refinedCacheEntry{}, false
}

func (c *refinedQueryCache) put(key string, storeRev, regRev int64, items []values.Record, fields []values.Field, kinds []string) {
	if c == nil || c.max <= 0 {
		return
	}
	entry := refinedCacheEntry{
		key:      key,
		storeRev: storeRev,
		regRev:   regRev,
		items:    items,
		fields:   fields,
		kinds:    kinds,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, existing := range c.entries {
		if existing.key == key {
			if existing.storeRev > storeRev || existing.regRev > regRev {
				return
			}
			c.entries = slices.Delete(c.entries, i, i+1)
			break
		}
	}
	c.entries = append([]refinedCacheEntry{entry}, c.entries...)
	if len(c.entries) > c.max {
		c.entries = c.entries[:c.max]
	}
}

func (c *refinedQueryCache) stats() (hits, misses int64) {
	if c == nil {
		return 0, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.misses
}

func refinedQueryKey(spec values.QuerySpec) (string, bool) {
	spec.Page = nil
	spec.Limit = 0
	if spec.Filter != nil && !spec.Filter.Active() {
		spec.Filter = nil
	}
	if len(spec.Where) == 0 {
		spec.Where = nil
	}
	if len(spec.Sort) == 0 {
		spec.Sort = nil
	}
	if len(spec.Hops) == 0 {
		spec.Hops = nil
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return "", false
	}
	return string(raw), true
}

// Query returns the live records selected by spec. A plain paged query
// lets SQLite count and cut the page before any records are projected.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if source := e.served.source(spec.Kind); source != nil {
		return e.queryServed(source, spec)
	}
	set, err := e.query(search.NewPlan(spec))
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
	}
	return set, nil
}

func (e *engine) query(plan search.QueryPlan) (values.RecordSet, error) {
	if q, ok := e.refWhereQuery(plan); ok {
		if plan.IsPaged() {
			return e.queryPagedInStore(plan, q)
		}
		revBefore := e.Rev()
		res, err := e.store.QueryCurrent(q)
		if err != nil {
			return values.RecordSet{}, err
		}
		schema, _ := e.Schema(q.Kind)
		projected := e.projector().records(res.Items)
		e.cacheProjected(revBefore, projected)
		return values.NewQueriedRecordSet(projected, e, plan.Spec()).WithFields(schema.Fields), nil
	}
	if plan.IsPaged() && plan.CanStorePage() {
		return e.queryPagedInStore(plan, currentQuery(plan))
	}
	return e.queryRefined(plan)
}

// refWhereQuery pushes a plain, bounded, single-reference Where comparison
// into the same store query used for unfiltered pages.
func (e *engine) refWhereQuery(plan search.QueryPlan) (sqlite.Query, bool) {
	spec := plan.Spec()
	if len(spec.Where) != 1 || spec.Kind == "" || spec.SortBy != "" || len(spec.Sort) != 0 ||
		plan.IsTextSearch() || len(spec.Hops) != 0 || spec.Filter != nil && spec.Filter.Active() ||
		(spec.Limit <= 0 && !plan.IsPaged()) {
		return sqlite.Query{}, false
	}
	for field, want := range spec.Where {
		ref, ok := want.(values.Ref)
		if ok && ref.Kind != "" && ref.ID != "" && e.store.CanMatchRefText(spec.Kind, field) {
			q, parent := currentQuery(plan), coreRef(ref)
			q.Parent, q.ParentField, q.MatchRefText, q.Limit = &parent, field, true, spec.Limit
			return q, true
		}
	}
	return sqlite.Query{}, false
}

func (e *engine) queryPagedInStore(plan search.QueryPlan, q sqlite.Query) (values.RecordSet, error) {
	page := plan.Page()
	q.Limit, q.Offset = page.MaxSize(), page.Offset()
	revBefore := e.Rev()
	res, err := e.store.QueryCurrent(q)
	if err != nil {
		return values.RecordSet{}, err
	}
	schema, _ := e.Schema(plan.Spec().Kind)
	projected := e.projector().records(res.Items)
	e.cacheProjected(revBefore, projected)
	return values.NewPagedRecordSet(projected, e, plan.Spec(), page, res.Total).WithFields(schema.Fields), nil
}

// Paged refinement needs the full result for its total. An unpaged query
// applies its requested limit before walking relations.
func (e *engine) queryRefined(plan search.QueryPlan) (values.RecordSet, error) {
	spec := plan.Spec()
	if plan.IsPaged() {
		return e.queryPagedRefined(plan, spec)
	}
	set, err := e.refined(plan, spec.Limit, e)
	if err != nil {
		return values.RecordSet{}, err
	}
	return values.NewQueriedRecordSet(set.Items(), e, spec).WithFields(set.AllFields()), nil
}

func (e *engine) queryPagedRefined(plan search.QueryPlan, spec values.QuerySpec) (values.RecordSet, error) {
	key, keyOK := refinedQueryKey(spec)
	storeRev, regRev, revisionOK := e.QueryChangeRevision()
	canCache := e.queryCache != nil && keyOK && revisionOK
	var reader values.GraphReader = e
	var tracked *queryTraversal
	var kinds []string
	if canCache {
		if entry, hit := e.queryCache.get(key, storeRev, regRev, e.QueryKindsUnchanged); hit {
			return values.NewPagedRecordSet(plan.CutPage(entry.items), e, spec, plan.Page(), len(entry.items)).WithFields(entry.fields), nil
		}
		// Store text queries can resolve property paths and relation clauses.
		if spec.Kind != "" && !plan.IsTextSearch() {
			kinds = []string{spec.Kind}
		}
		if len(spec.Hops) != 0 {
			tracked = &queryTraversal{engine: e, kinds: map[string]bool{spec.Kind: true}}
			reader = tracked
		}
	}
	set, err := e.refined(plan, 0, reader)
	if err != nil {
		return values.RecordSet{}, err
	}
	items := set.Items()
	fields := set.AllFields()
	if canCache && (tracked == nil || !tracked.failed) {
		if tracked != nil && kinds != nil {
			if tracked.kinds[""] {
				kinds = nil
			} else {
				kinds = slices.Sorted(maps.Keys(tracked.kinds))
			}
			if slices.ContainsFunc(kinds, e.store.ServesKind) {
				return values.NewPagedRecordSet(plan.CutPage(items), e, spec, plan.Page(), len(items)).WithFields(fields), nil
			}
		}
		revAfter, regAfter, ok := e.QueryChangeRevision()
		if ok && revAfter == storeRev && regAfter == regRev {
			e.queryCache.put(key, storeRev, regRev, items, fields, kinds)
		}
	}
	return values.NewPagedRecordSet(plan.CutPage(items), e, spec, plan.Page(), len(items)).WithFields(fields), nil
}

func (e *engine) refined(plan search.QueryPlan, limit int, reader values.GraphReader) (values.RecordSet, error) {
	revBefore := e.Rev()
	recs, sorted, err := e.fetch(plan)
	if err != nil {
		return values.RecordSet{}, err
	}
	schema, _ := e.Schema(plan.Spec().Kind)
	projected := e.projector().records(recs)
	e.cacheProjected(revBefore, projected)
	set := values.NewRecordSet(projected, reader).WithFields(schema.Fields)
	return plan.Refine(set, sorted, limit).WithFields(set.AllFields()), nil
}

// fetch reports whether the store returned the candidates in the requested order.
func (e *engine) fetch(plan search.QueryPlan) ([]data.Record, bool, error) {
	if plan.IsTextSearch() {
		recs, err := e.searchCandidates(plan)
		return recs, false, err
	}
	res, err := e.store.QueryCurrent(currentQuery(plan))
	return res.Items, true, err
}

func currentQuery(plan search.QueryPlan) sqlite.Query {
	spec := plan.Spec()
	return sqlite.Query{
		Kind: spec.Kind, SortField: spec.SortBy, SortDesc: spec.Desc,
		IncludeArchived: plan.IncludesArchived(),
	}
}

func (e *engine) searchCandidates(plan search.QueryPlan) ([]data.Record, error) {
	spec := plan.Spec()
	opt := sqlite.SearchOptions{Limit: -1, IncludeArchived: plan.IncludesArchived()}
	if spec.Kind != "" {
		opt.Kinds = []string{spec.Kind}
	}
	res, err := e.store.SearchText(spec.Query, opt)
	recs := make([]data.Record, len(res.Hits))
	for i, hit := range res.Hits {
		recs[i] = hit.Record
	}
	return recs, err
}

// QueryChangeRevision reports the revisions needed to validate a query read
// in O(1) without querying SQLite.
func (e *engine) QueryChangeRevision() (store, schema int64, ok bool) {
	if e.store == nil || e.store.ServesKind("") {
		return 0, 0, false
	}
	return e.Rev(), e.store.Registry().Revision(), true
}

// QueryKindsUnchanged validates a targeted delta against the expected revision.
func (e *engine) QueryKindsUnchanged(since, through int64, kinds []string) bool {
	if e.store == nil || since > through || slices.ContainsFunc(kinds, e.store.ServesKind) {
		return false
	}
	if since == through {
		return true
	}
	delta, err := e.store.ChangedKindsSince(since)
	if err != nil || delta.FullRebuild || len(delta.Kinds) == 0 {
		return false
	}
	for _, kind := range kinds {
		if delta.Kinds[kind] {
			return false
		}
	}
	return e.Rev() == through
}

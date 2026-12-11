package records

import (
	"encoding/json"
	"fmt"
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

func (c *refinedQueryCache) get(key string, storeRev, regRev int64) (refinedCacheEntry, bool) {
	if c == nil {
		return refinedCacheEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.entries {
		if entry.key != key {
			continue
		}
		if entry.storeRev == storeRev && entry.regRev == regRev {
			if i > 0 {
				copy(c.entries[1:i+1], c.entries[:i])
				c.entries[0] = entry
			}
			c.hits++
			return entry, true
		}
		c.entries = slices.Delete(c.entries, i, i+1)
		break
	}
	c.misses++
	return refinedCacheEntry{}, false
}

func (c *refinedQueryCache) put(key string, storeRev, regRev int64, items []values.Record, fields []values.Field) {
	if c == nil || c.max <= 0 {
		return
	}
	entry := refinedCacheEntry{
		key:      key,
		storeRev: storeRev,
		regRev:   regRev,
		items:    items,
		fields:   fields,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, existing := range c.entries {
		if existing.key == key {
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

func (e *engine) cacheRevision() (int64, int64) {
	if e.store == nil {
		return 0, 0
	}
	return e.Rev(), e.store.Registry().Revision()
}

// Query returns the live records selected by spec. A plain paged query
// lets SQLite count and cut the page before any records are projected.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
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
		res, err := e.store.QueryCurrent(q)
		if err != nil {
			return values.RecordSet{}, err
		}
		schema, _ := e.Schema(q.Kind)
		return values.NewQueriedRecordSet(e.projector().records(res.Items), e, plan.Spec()).WithFields(schema.Fields), nil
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
	res, err := e.store.QueryCurrent(q)
	if err != nil {
		return values.RecordSet{}, err
	}
	schema, _ := e.Schema(plan.Spec().Kind)
	return values.NewPagedRecordSet(e.projector().records(res.Items), e, plan.Spec(), page, res.Total).WithFields(schema.Fields), nil
}

// Paged refinement needs the full result for its total. An unpaged query
// applies its requested limit before walking relations.
func (e *engine) queryRefined(plan search.QueryPlan) (values.RecordSet, error) {
	spec := plan.Spec()
	if plan.IsPaged() {
		return e.queryPagedRefined(plan, spec)
	}
	set, err := e.refined(plan, spec.Limit)
	if err != nil {
		return values.RecordSet{}, err
	}
	return values.NewQueriedRecordSet(set.Items(), e, spec).WithFields(set.AllFields()), nil
}

func (e *engine) queryPagedRefined(plan search.QueryPlan, spec values.QuerySpec) (values.RecordSet, error) {
	canCache := e.queryCache != nil && !e.store.HasExternalReader()
	var key string
	var storeRev, regRev int64
	if canCache {
		if k, ok := refinedQueryKey(spec); ok {
			key = k
			storeRev, regRev = e.cacheRevision()
			if entry, hit := e.queryCache.get(key, storeRev, regRev); hit {
				return values.NewPagedRecordSet(plan.CutPage(entry.items), e, spec, plan.Page(), len(entry.items)).WithFields(entry.fields), nil
			}
		} else {
			canCache = false
		}
	}
	set, err := e.refined(plan, 0)
	if err != nil {
		return values.RecordSet{}, err
	}
	items := set.Items()
	fields := set.AllFields()
	if canCache {
		revAfter, regAfter := e.cacheRevision()
		if revAfter == storeRev && regAfter == regRev {
			e.queryCache.put(key, storeRev, regRev, items, fields)
		}
	}
	return values.NewPagedRecordSet(plan.CutPage(items), e, spec, plan.Page(), len(items)).WithFields(fields), nil
}

func (e *engine) refined(plan search.QueryPlan, limit int) (values.RecordSet, error) {
	recs, sorted, err := e.fetch(plan)
	if err != nil {
		return values.RecordSet{}, err
	}
	schema, _ := e.Schema(plan.Spec().Kind)
	set := values.NewRecordSet(e.projector().records(recs), e).WithFields(schema.Fields)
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

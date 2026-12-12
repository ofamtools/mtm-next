package values

import (
	"reflect"
	"slices"
	"sync"
)

// EntityEntry holds one immutable Record snapshot and its monotonic cache version.
type EntityEntry struct {
	Record  Record
	Version uint64
}

// EntityCache is a thread-safe normalized in-memory store mapping Ref to an
// immutable Record snapshot and monotonic version. Replacing an entry always
// swaps the struct value and never mutates an earlier Record snapshot.
type EntityCache struct {
	mu      sync.RWMutex
	entries map[Ref]EntityEntry
	global  uint64
}

// NewEntityCache returns an empty EntityCache.
func NewEntityCache() *EntityCache {
	return &EntityCache{entries: make(map[Ref]EntityEntry)}
}

// Get returns the cached Record snapshot, its monotonic version, and whether
// ref was present.
func (c *EntityCache) Get(ref Ref) (Record, uint64, bool) {
	if c == nil || ref.IsZero() {
		return Record{}, 0, false
	}
	c.mu.RLock()
	entry, ok := c.entries[ref]
	c.mu.RUnlock()
	if !ok {
		return Record{}, 0, false
	}
	return entry.Record, entry.Version, true
}

// Put stores rec as an immutable snapshot, bumping its monotonic version only
// when ref is new or rec's content changed, and returns the entry's version.
func (c *EntityCache) Put(rec Record) uint64 {
	if c == nil || rec.Ref().IsZero() {
		return 0
	}
	c.mu.Lock()
	ver := c.putLocked(rec)
	c.mu.Unlock()
	return ver
}

// PutBatch stores each non-zero record in recs under one lock acquisition.
func (c *EntityCache) PutBatch(recs []Record) {
	if c == nil || len(recs) == 0 {
		return
	}
	c.mu.Lock()
	for _, rec := range recs {
		if !rec.Ref().IsZero() {
			c.putLocked(rec)
		}
	}
	c.mu.Unlock()
}

func (c *EntityCache) putLocked(rec Record) uint64 {
	ref := rec.Ref()
	if existing, ok := c.entries[ref]; ok && recordSnapshotEqual(existing.Record, rec) {
		return existing.Version
	}
	c.global++
	ver := c.global
	if c.entries == nil {
		c.entries = make(map[Ref]EntityEntry)
	}
	c.entries[ref] = EntityEntry{Record: rec, Version: ver}
	return ver
}

// Delete removes ref from the cache and bumps GlobalVersion if ref was present.
func (c *EntityCache) Delete(ref Ref) {
	if c == nil || ref.IsZero() {
		return
	}
	c.mu.Lock()
	if _, ok := c.entries[ref]; ok {
		delete(c.entries, ref)
		c.global++
	}
	c.mu.Unlock()
}

// DeleteKind evicts every cached record of kind and bumps GlobalVersion if any
// entry was removed.
func (c *EntityCache) DeleteKind(kind string) {
	_ = c.DeleteKindRefs(kind)
}

// DeleteKindRefs evicts every cached record of kind, bumps GlobalVersion if any
// entry was removed, and returns the evicted Refs.
func (c *EntityCache) DeleteKindRefs(kind string) []Ref {
	if c == nil || kind == "" {
		return nil
	}
	c.mu.Lock()
	var removed []Ref
	for ref := range c.entries {
		if ref.Kind == kind {
			delete(c.entries, ref)
			removed = append(removed, ref)
		}
	}
	if len(removed) > 0 {
		c.global++
	}
	c.mu.Unlock()
	return removed
}

// Clear drops every cached entry and bumps GlobalVersion if the cache was non-empty.
func (c *EntityCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if len(c.entries) > 0 {
		clear(c.entries)
		c.global++
	}
	c.mu.Unlock()
}

// Version returns ref's current monotonic version, or 0 when absent.
func (c *EntityCache) Version(ref Ref) uint64 {
	if c == nil || ref.IsZero() {
		return 0
	}
	c.mu.RLock()
	ver := c.entries[ref].Version
	c.mu.RUnlock()
	return ver
}

// GlobalVersion returns the cache's monotonic mutation counter.
func (c *EntityCache) GlobalVersion() uint64 {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	ver := c.global
	c.mu.RUnlock()
	return ver
}

// Len reports how many entities are currently cached.
func (c *EntityCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	n := len(c.entries)
	c.mu.RUnlock()
	return n
}

func recordSnapshotEqual(a, b Record) bool {
	if a.ref != b.ref || a.transient != b.transient || a.mode != b.mode {
		return false
	}
	if len(a.raw) != len(b.raw) || !reflect.DeepEqual(a.raw, b.raw) {
		return false
	}
	if a.schema.Kind != b.schema.Kind || len(a.schema.Fields) != len(b.schema.Fields) {
		return false
	}
	return reflect.DeepEqual(a.schema.Fields, b.schema.Fields)
}

// WithWriter returns a shallow copy of r bound to writer without mutating r.
func (r Record) WithWriter(writer RecordWriter) Record {
	r.writer = writer
	return r
}

// DepKind classifies a subscription key in DependencyIndex.
type DepKind uint8

const (
	// DepRef subscribes to changes on one specific record Ref.
	DepRef DepKind = iota + 1
	// DepKindAll subscribes to any change touching a noun kind.
	DepKindAll
	// DepRelation subscribes to relation edge changes on one Ref (optionally
	// narrowed by RelKind; empty RelKind matches any relation kind on Ref).
	DepRelation
)

// DepKey is a comparable, zero-allocation subscription key for DependencyIndex.
type DepKey struct {
	Kind       DepKind
	Ref        Ref
	RecordKind string
	RelKind    string
}

// RefDep constructs a DepKey watching a single record Ref.
func RefDep(ref Ref) DepKey { return DepKey{Kind: DepRef, Ref: ref} }

// KindDep constructs a DepKey watching all records of kind.
func KindDep(kind string) DepKey { return DepKey{Kind: DepKindAll, RecordKind: kind} }

// RelationDep constructs a DepKey watching relation edges on ref (empty rel matches any relation kind).
func RelationDep(ref Ref, rel string) DepKey {
	return DepKey{Kind: DepRelation, Ref: ref, RelKind: rel}
}

// DependencyIndex is a thread-safe O(1) reverse subscription index mapping
// DepKeys to subscriber/placement IDs and tracking per-subscriber invalidation
// generations.
type DependencyIndex struct {
	mu     sync.RWMutex
	byDep  map[DepKey]map[string]struct{}
	bySub  map[string][]DepKey
	subGen map[string]uint64
}

// NewDependencyIndex returns an empty DependencyIndex.
func NewDependencyIndex() *DependencyIndex {
	return &DependencyIndex{
		byDep:  make(map[DepKey]map[string]struct{}),
		bySub:  make(map[string][]DepKey),
		subGen: make(map[string]uint64),
	}
}

// Subscribe replaces subscriberID's dependency set with deps in O(len(old)+len(new)).
func (d *DependencyIndex) Subscribe(subscriberID string, deps []DepKey) {
	if d == nil || subscriberID == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.removeLocked(subscriberID)
	if len(deps) == 0 {
		return
	}
	dedup := make([]DepKey, 0, len(deps))
	seen := make(map[DepKey]struct{}, len(deps))
	for _, dep := range deps {
		if dep.Kind == 0 {
			continue
		}
		if _, dup := seen[dep]; dup {
			continue
		}
		seen[dep] = struct{}{}
		dedup = append(dedup, dep)
	}
	if len(dedup) == 0 {
		return
	}
	if d.byDep == nil {
		d.byDep = make(map[DepKey]map[string]struct{})
	}
	if d.bySub == nil {
		d.bySub = make(map[string][]DepKey)
	}
	d.bySub[subscriberID] = dedup
	for _, dep := range dedup {
		subs := d.byDep[dep]
		if subs == nil {
			subs = make(map[string]struct{})
			d.byDep[dep] = subs
		}
		subs[subscriberID] = struct{}{}
	}
}

// Unsubscribe removes subscriberID from every DepKey and clears its generation counter.
func (d *DependencyIndex) Unsubscribe(subscriberID string) {
	if d == nil || subscriberID == "" {
		return
	}
	d.mu.Lock()
	d.removeLocked(subscriberID)
	delete(d.subGen, subscriberID)
	d.mu.Unlock()
}

func (d *DependencyIndex) removeLocked(subscriberID string) {
	old, ok := d.bySub[subscriberID]
	if !ok {
		return
	}
	for _, dep := range old {
		if subs := d.byDep[dep]; subs != nil {
			delete(subs, subscriberID)
			if len(subs) == 0 {
				delete(d.byDep, dep)
			}
		}
	}
	delete(d.bySub, subscriberID)
}

// Invalidate marks every subscriber matching changedRefs, changedKinds, or
// changedRels as invalidated, bumps each affected subscriber's generation
// counter, and returns the sorted list of affected subscriber IDs.
func (d *DependencyIndex) Invalidate(changedRefs []Ref, changedKinds []string, changedRels []DepKey) []string {
	if d == nil || (len(changedRefs) == 0 && len(changedKinds) == 0 && len(changedRels) == 0) {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.byDep) == 0 {
		return nil
	}
	var affected map[string]struct{}
	collect := func(key DepKey) {
		subs := d.byDep[key]
		if len(subs) == 0 {
			return
		}
		if affected == nil {
			affected = make(map[string]struct{}, len(subs))
		}
		for id := range subs {
			affected[id] = struct{}{}
		}
	}
	for _, ref := range changedRefs {
		if !ref.IsZero() {
			collect(RefDep(ref))
		}
	}
	for _, kind := range changedKinds {
		if kind != "" {
			collect(KindDep(kind))
		}
	}
	for _, rel := range changedRels {
		if rel.Kind == 0 && !rel.Ref.IsZero() {
			rel.Kind = DepRelation
		}
		if rel.Kind == 0 {
			continue
		}
		collect(rel)
		if rel.Kind == DepRelation && rel.RelKind != "" {
			collect(RelationDep(rel.Ref, ""))
		}
	}
	if len(affected) == 0 {
		return nil
	}
	if d.subGen == nil {
		d.subGen = make(map[string]uint64, len(affected))
	}
	out := make([]string, 0, len(affected))
	for id := range affected {
		d.subGen[id]++
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// InvalidateAll bumps the generation counter for every active subscriber and
// returns their sorted IDs. Used when a bulk/full store rebuild occurs.
func (d *DependencyIndex) InvalidateAll() []string {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.bySub) == 0 {
		return nil
	}
	if d.subGen == nil {
		d.subGen = make(map[string]uint64, len(d.bySub))
	}
	out := make([]string, 0, len(d.bySub))
	for id := range d.bySub {
		d.subGen[id]++
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// SubscriberVersion returns subscriberID's monotonic invalidation counter in O(1).
func (d *DependencyIndex) SubscriberVersion(id string) uint64 {
	if d == nil || id == "" {
		return 0
	}
	d.mu.RLock()
	ver := d.subGen[id]
	d.mu.RUnlock()
	return ver
}

// EntityCacheSource exposes the shared EntityCache and DependencyIndex behind
// a GraphReader (including wrapper adapters).
type EntityCacheSource interface {
	EntityCache() *EntityCache
	DependencyIndex() *DependencyIndex
}

// EntityCacheOf locates the EntityCache behind reader, if any.
func EntityCacheOf(reader GraphReader) *EntityCache {
	if src, ok := reader.(EntityCacheSource); ok {
		return src.EntityCache()
	}
	if adapter, ok := reader.(interface{ EntityCacheSource() EntityCacheSource }); ok {
		if src := adapter.EntityCacheSource(); src != nil {
			return src.EntityCache()
		}
	}
	return nil
}

// DependencyIndexOf locates the DependencyIndex behind reader, if any.
func DependencyIndexOf(reader GraphReader) *DependencyIndex {
	if src, ok := reader.(EntityCacheSource); ok {
		return src.DependencyIndex()
	}
	if adapter, ok := reader.(interface{ EntityCacheSource() EntityCacheSource }); ok {
		if src := adapter.EntityCacheSource(); src != nil {
			return src.DependencyIndex()
		}
	}
	return nil
}

// StoreRevEvent notifies the UI loop that an external writer advanced the
// record store revision and SyncExternalRev updated the entity cache.
type StoreRevEvent struct {
	Rev int64
}

func (StoreRevEvent) isInputEvent() {}

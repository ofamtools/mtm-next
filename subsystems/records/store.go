// Package records is the records subsystem: it wraps the real data.Store
// and hands out live values.Record and values.RecordSet aggregates wired to
// a reader (graph traversal) and a writer (mutations).
package records

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/ext/sqlite"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// DefaultActor is the actor of writes made through Records built by New.
var DefaultActor = core.Actor{Kind: "system", ID: "records", Label: "records subsystem"}

// engine implements values.GraphReader, values.RecordWriter, and
// values.EntityCacheSource over one data.Store.
type engine struct {
	store         *sqlite.Store
	actor         core.Actor
	dbKey         string
	scope         values.Scope
	ambient       values.Scope
	ambientScope  func() values.Scope
	graph         *hierarchy
	presentations *presentations
	queryCache    *refinedQueryCache
	rev           *atomic.Int64
	ownWrites     *atomic.Uint64
	syncMu        *sync.Mutex
	entities      *values.EntityCache
	deps          *values.DependencyIndex
}

var (
	_ values.GraphReader       = (*engine)(nil)
	_ values.RecordWriter      = (*engine)(nil)
	_ values.RecordCreator     = (*engine)(nil)
	_ values.EntityCacheSource = (*engine)(nil)
)

func openStore(dsn string) (*sqlite.Store, error) { return sqlite.Open(dsn) }

// newEngine returns an engine over store, writing as DefaultActor.
func newEngine(store *sqlite.Store) *engine {
	rev := &atomic.Int64{}
	ownWrites := &atomic.Uint64{}
	if store != nil {
		if n, err := store.LatestChangeSetNumber(); err == nil {
			rev.Store(n)
		} else {
			rev.Store(store.LastWrittenRev())
		}
		ownWrites.Store(store.LocalWriteSeq())
	}
	return &engine{
		store:         store,
		actor:         DefaultActor,
		dbKey:         values.DefaultKey,
		graph:         newHierarchy(),
		presentations: newPresentations(),
		queryCache:    newRefinedQueryCache(refinedQueryCacheSize),
		rev:           rev,
		ownWrites:     ownWrites,
		syncMu:        &sync.Mutex{},
		entities:      values.NewEntityCache(),
		deps:          values.NewDependencyIndex(),
	}
}

// EntityCache returns the shared normalized entity cache for this engine.
func (e *engine) EntityCache() *values.EntityCache { return e.entities }

// DependencyIndex returns the shared O(1) reverse dependency index for this engine.
func (e *engine) DependencyIndex() *values.DependencyIndex { return e.deps }

func (e *engine) canUseEntityCache() bool {
	return e != nil && e.entities != nil && e.store != nil && !e.store.HasExternalReader()
}

func (e *engine) advanceRev(n int64) {
	if e == nil || e.rev == nil {
		return
	}
	if e.store != nil {
		if w := e.store.LastWrittenRev(); w > n {
			n = w
		}
	}
	for {
		cur := e.rev.Load()
		if n <= cur {
			return
		}
		if e.rev.CompareAndSwap(cur, n) {
			return
		}
	}
}

func (e *engine) recordOwnWrite(cs *data.ChangeSet) {
	if cs == nil {
		return
	}
	if e.ownWrites != nil {
		e.ownWrites.Add(1)
	}
	e.advanceRev(cs.Number)
}

func (e *engine) cacheProjected(revBefore int64, recs []values.Record) {
	if len(recs) == 0 || !e.canUseEntityCache() {
		return
	}
	e.SyncLocalWrites()
	if e.Rev() == revBefore {
		e.entities.PutBatch(recs)
	}
}

// SyncLocalWrites reconciles the in-memory entity cache if another in-process
// handle wrote directly to the underlying data.Store behind this engine.
func (e *engine) SyncLocalWrites() {
	if e == nil || e.store == nil || e.ownWrites == nil || e.syncMu == nil {
		return
	}
	if e.store.LocalWriteSeq() == e.ownWrites.Load() {
		return
	}
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	if e.store.LocalWriteSeq() == e.ownWrites.Load() {
		return
	}
	e.syncDeltaLocked(e.store.LastWrittenRev())
}

// syncExternalRev queries SQLite for external writers' change sets, updates or
// evicts affected EntityCache entries, invalidates affected DependencyIndex
// subscribers, and advances the in-memory revision.
func (e *engine) syncExternalRev() (bool, []values.Ref, []string) {
	if e == nil || e.store == nil || e.syncMu == nil {
		return false, nil, nil
	}
	latest, err := e.store.LatestChangeSetNumber()
	if err != nil {
		return false, nil, nil
	}
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	if latest <= e.rev.Load() && e.store.LocalWriteSeq() == e.ownWrites.Load() {
		return false, nil, nil
	}
	refs, kinds := e.syncDeltaLocked(latest)
	return true, refs, kinds
}

const maxSyncDeltaChangeSets = 64

func (e *engine) syncDeltaLocked(latest int64) ([]values.Ref, []string) {
	oldRev := e.rev.Load()
	if latest < oldRev {
		latest = oldRev
	}
	if latest-oldRev > maxSyncDeltaChangeSets {
		e.entities.Clear()
		e.deps.InvalidateAll()
		e.advanceRev(latest)
		e.ownWrites.Store(e.store.LocalWriteSeq())
		return nil, nil
	}
	sets, err := e.store.ChangeSetsSince(oldRev)
	if err != nil {
		e.entities.Clear()
		e.deps.InvalidateAll()
		e.advanceRev(latest)
		e.ownWrites.Store(e.store.LocalWriteSeq())
		return nil, nil
	}
	refSet := make(map[values.Ref]struct{})
	kindSet := make(map[string]struct{})
	relSet := make(map[values.DepKey]struct{})
	for _, cs := range sets {
		if cs.Number > latest {
			latest = cs.Number
		}
		collectChangeSetEffects(cs, refSet, kindSet, relSet)
	}
	if e.canUseEntityCache() && len(refSet) > 0 {
		proj := e.projector()
		for ref := range refSet {
			if e.entities.Version(ref) == 0 {
				continue
			}
			rec, err := e.store.GetCurrent(coreRef(ref))
			if err != nil || rec == nil {
				e.entities.Delete(ref)
				continue
			}
			e.entities.Put(proj.record(*rec))
		}
	}
	e.advanceRev(latest)
	e.ownWrites.Store(e.store.LocalWriteSeq())
	changedRefs, changedKinds, changedRels := sortedDeltaSlices(refSet, kindSet, relSet)
	e.invalidateWithDerived(changedRefs, changedKinds, changedRels)
	return changedRefs, changedKinds
}

// invalidateWithDerived evicts any cached records whose schema declares a
// read-projected Progress rollup over a changed kind, appends their refs and
// kinds, and invalidates DependencyIndex in one pass.
func (e *engine) invalidateWithDerived(changedRefs []values.Ref, changedKinds []string, changedRels []values.DepKey) {
	if e == nil || e.deps == nil {
		return
	}
	if e.store != nil && len(changedKinds) > 0 {
		for _, schema := range e.store.Registry().List() {
			if schema.Progress == nil || !slices.Contains(changedKinds, schema.Progress.Kind) {
				continue
			}
			for _, evicted := range e.entities.DeleteKindRefs(schema.Kind) {
				changedRefs = append(changedRefs, evicted)
			}
			if !slices.Contains(changedKinds, schema.Kind) {
				changedKinds = append(changedKinds, schema.Kind)
			}
		}
	}
	e.deps.Invalidate(changedRefs, changedKinds, changedRels)
}

func collectChangeSetEffects(cs data.ChangeSet, refs map[values.Ref]struct{}, kinds map[string]struct{}, rels map[values.DepKey]struct{}) {
	addRef := func(cr core.Ref) {
		if cr == data.WorkspaceRef || cr.Kind == "" || cr.ID == "" {
			return
		}
		ref := valueRef(cr)
		refs[ref] = struct{}{}
		kinds[ref.Kind] = struct{}{}
	}
	for _, target := range cs.Targets() {
		addRef(target.Ref)
	}
	for _, ch := range cs.Changes {
		addRef(ch.Ref)
		if ch.Op != data.OpRelate && ch.Op != data.OpUnrelate {
			continue
		}
		raw := ch.New
		if raw == nil {
			raw = ch.Old
		}
		if rel, ok := decodeLoggedRelation(raw); ok {
			addRef(rel.From)
			addRef(rel.To)
			if rel.From != data.WorkspaceRef && rel.From.Kind != "" && rel.From.ID != "" {
				rels[values.RelationDep(valueRef(rel.From), rel.Kind)] = struct{}{}
			}
			if rel.To != data.WorkspaceRef && rel.To.Kind != "" && rel.To.ID != "" {
				rels[values.RelationDep(valueRef(rel.To), rel.Kind)] = struct{}{}
			}
		}
	}
}

func decodeLoggedRelation(raw any) (data.Relation, bool) {
	if raw == nil {
		return data.Relation{}, false
	}
	if rel, ok := raw.(data.Relation); ok {
		return rel, rel.Kind != ""
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return data.Relation{}, false
	}
	var rel data.Relation
	if err := json.Unmarshal(encoded, &rel); err != nil {
		return data.Relation{}, false
	}
	return rel, rel.Kind != ""
}

func sortedDeltaSlices(refs map[values.Ref]struct{}, kinds map[string]struct{}, rels map[values.DepKey]struct{}) ([]values.Ref, []string, []values.DepKey) {
	var outRefs []values.Ref
	if len(refs) > 0 {
		outRefs = make([]values.Ref, 0, len(refs))
		for ref := range refs {
			outRefs = append(outRefs, ref)
		}
		sort.Slice(outRefs, func(i, j int) bool {
			if outRefs[i].Kind != outRefs[j].Kind {
				return outRefs[i].Kind < outRefs[j].Kind
			}
			return outRefs[i].ID < outRefs[j].ID
		})
	}
	var outKinds []string
	if len(kinds) > 0 {
		outKinds = make([]string, 0, len(kinds))
		for k := range kinds {
			outKinds = append(outKinds, k)
		}
		sort.Strings(outKinds)
	}
	var outRels []values.DepKey
	if len(rels) > 0 {
		outRels = make([]values.DepKey, 0, len(rels))
		for rel := range rels {
			outRels = append(outRels, rel)
		}
	}
	return outRefs, outKinds, outRels
}

// As returns a copy of the engine whose writes are recorded under actor.
func (e *engine) As(actor core.Actor) *engine {
	next := *e
	next.actor = actor
	return &next
}

// Load returns the record ref names as it is now.
func (e *engine) Load(ref values.Ref) (values.Record, error) {
	if e.canUseEntityCache() {
		e.SyncLocalWrites()
		if rec, _, ok := e.entities.Get(ref); ok {
			return rec.WithReader(e).WithWriter(e), nil
		}
	}
	revBefore := e.Rev()
	rec, err := e.store.GetCurrent(coreRef(ref))
	if err != nil {
		return values.Record{}, fmt.Errorf("records: load %s: %w", ref, err)
	}
	projected := e.projector().record(*rec)
	if e.canUseEntityCache() && e.Rev() == revBefore {
		e.entities.Put(projected)
	}
	return projected, nil
}

// Create stores a new record of kind and returns it live, linked into the
// implicit noun graph (see linkCreated).
func (e *engine) Create(kind string, fields values.Map) (values.Record, error) {
	return e.CreateFrom(kind, fields)
}

// CreateFrom is Create for a record made from other value objects: it is
// linked to each source, and beside its parent's it inherits each source's
// flat outgoing lineage (values.MergeLineage).
func (e *engine) CreateFrom(kind string, fields values.Map, sources ...values.Record) (values.Record, error) {
	return e.createWithPatches(kind, fields, nil, sources)
}

func (e *engine) createWithPatches(kind string, fields values.Map, patches []values.PropertyPatch, sources []values.Record) (values.Record, error) {
	e = e.scopeForCreation(kind, fields)
	fields = e.withAmbientFields(kind, fields)
	rec, cs, err := e.store.CreateWithPatches(data.CreateInput{Kind: kind, Fields: e.storedFields(kind, fields)}, e.patchInputs(patches), e.actor)
	if err != nil {
		return values.Record{}, fmt.Errorf("records: create %s: %w", kind, err)
	}
	e.recordOwnWrite(cs)
	createdRef := valueRef(rec.Ref())
	rels, err := e.linkCreated(createdRef, fields, sources)
	if err != nil {
		return values.Record{}, fmt.Errorf("records: link %s: %w", data.RefText(rec.Ref()), err)
	}
	projected := e.projector().record(*rec)
	refSet := map[values.Ref]struct{}{createdRef: {}}
	kindSet := map[string]struct{}{createdRef.Kind: {}}
	relSet := make(map[values.DepKey]struct{}, len(rels)*2)
	if e.canUseEntityCache() {
		e.entities.Put(projected)
	}
	for _, patch := range patches {
		pRef := patch.Ref()
		if !pRef.IsZero() {
			e.entities.Delete(pRef)
			refSet[pRef] = struct{}{}
			kindSet[pRef.Kind] = struct{}{}
		}
	}
	for _, rel := range rels {
		relSet[rel] = struct{}{}
		if !rel.Ref.IsZero() {
			refSet[rel.Ref] = struct{}{}
			kindSet[rel.Ref.Kind] = struct{}{}
			if rel.Ref != createdRef {
				e.entities.Delete(rel.Ref)
			}
		}
	}
	changedRefs, changedKinds, changedRels := sortedDeltaSlices(refSet, kindSet, relSet)
	e.invalidateWithDerived(changedRefs, changedKinds, changedRels)
	return projected, nil
}

// Schema returns kind's complete field contract: the noun's own fields and
// the universal properties every record has.
func (e *engine) Schema(kind string) (values.Schema, bool) {
	return e.projector().schemaOf(kind)
}

// Rev returns the store revision in O(1) without querying SQLite.
func (e *engine) Rev() int64 {
	var r int64
	if e.rev != nil {
		r = e.rev.Load()
	}
	if e.store != nil {
		if w := e.store.LastWrittenRev(); w > r {
			return w
		}
	}
	return r
}

// Patch writes fields to ref through the store's one property pipeline.
func (e *engine) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	return e.mutate(ref, nil, nil, func() (*data.Record, *data.ChangeSet, error) {
		return e.store.Patch(data.PatchInput{Ref: coreRef(ref), Fields: e.storedFields(ref.Kind, fields)}, e.actor)
	})
}

// Relate adds the relation from -kind-> to.
func (e *engine) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	var changed []string
	extraRels := []values.DepKey{values.RelationDep(from, kind), values.RelationDep(to, kind)}
	res, err := e.mutate(from, &changed, extraRels, func() (*data.Record, *data.ChangeSet, error) {
		_, cs, err := e.store.Relate(data.RelateInput{From: coreRef(from), Kind: kind, To: coreRef(to)}, e.actor)
		if cs != nil {
			changed = append(changed, kind)
		}
		return nil, cs, err
	})
	if err == nil && len(changed) > 0 && !to.IsZero() && to != from {
		e.entities.Delete(to)
		e.invalidateWithDerived([]values.Ref{to}, []string{to.Kind}, nil)
	}
	return res, err
}

// Unrelate removes the relation from -kind-> to.
func (e *engine) Unrelate(kind string, from, to values.Ref) (values.SaveResult, error) {
	var changed []string
	extraRels := []values.DepKey{values.RelationDep(from, kind), values.RelationDep(to, kind)}
	res, err := e.mutate(from, &changed, extraRels, func() (*data.Record, *data.ChangeSet, error) {
		cs, err := e.store.Unrelate(coreRef(from), kind, coreRef(to), e.actor)
		if cs != nil {
			changed = append(changed, kind)
		}
		return nil, cs, err
	})
	if err == nil && len(changed) > 0 && !to.IsZero() && to != from {
		e.entities.Delete(to)
		e.invalidateWithDerived([]values.Ref{to}, []string{to.Kind}, nil)
	}
	return res, err
}

// Archive archives ref.
func (e *engine) Archive(ref values.Ref) (values.SaveResult, error) {
	return e.mutate(ref, nil, nil, func() (*data.Record, *data.ChangeSet, error) {
		return e.store.Archive(coreRef(ref), e.actor)
	})
}

// Restore restores ref from the archive.
func (e *engine) Restore(ref values.Ref) (values.SaveResult, error) {
	return e.mutate(ref, nil, nil, func() (*data.Record, *data.ChangeSet, error) {
		return e.store.Restore(coreRef(ref), e.actor)
	})
}

// mutate runs one write on ref and answers the updated record, the store
// revision after it, and every property whose value the write changed
// (found by comparing the record before and after) followed by extra: what
// the write changed outside the record's own properties (a relation kind).
// write may return the record under its new identity, or nil to have it
// read again.
func (e *engine) mutate(ref values.Ref, extra *[]string, rels []values.DepKey, write func() (*data.Record, *data.ChangeSet, error)) (values.SaveResult, error) {
	before, err := e.Load(ref)
	if err != nil {
		return values.SaveResult{}, err
	}
	rec, cs, err := write()
	if err != nil {
		return values.SaveResult{}, fmt.Errorf("records: write %s: %w", ref, err)
	}
	e.recordOwnWrite(cs)
	if rec == nil {
		if rec, err = e.store.GetCurrent(coreRef(ref)); err != nil {
			return values.SaveResult{}, fmt.Errorf("records: reload %s: %w", ref, err)
		}
	}
	after := e.projector().record(*rec)
	if e.canUseEntityCache() {
		if after.Ref() != ref {
			e.entities.Delete(ref)
		}
		e.entities.Put(after)
	}
	if cs != nil {
		changedRefs := []values.Ref{after.Ref()}
		changedKinds := []string{after.Kind()}
		if after.Ref() != ref {
			changedRefs = append(changedRefs, ref)
			if after.Kind() != ref.Kind {
				changedKinds = append(changedKinds, ref.Kind)
			}
		}
		e.invalidateWithDerived(changedRefs, changedKinds, rels)
	}
	changed := changedFields(before.Raw(), after.Raw())
	if extra != nil {
		changed = append(changed, *extra...)
	}
	return values.NewSaveResult(after, e.Rev(), changed), nil
}

// changedFields names, sorted, every key whose value differs between the
// two property maps.
func changedFields(before, after values.Map) []string {
	var out []string
	for k, v := range after {
		if old, ok := before[k]; !ok || !reflect.DeepEqual(old, v) {
			out = append(out, k)
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// storedFields turns written values into the store's forms: a values.Ref
// becomes a core.Ref, and "kind:id" text written to a reference field of
// kind's schema becomes that reference.
func (e *engine) storedFields(kind string, fields values.Map) map[string]any {
	schema, _ := e.store.Registry().Get(kind)
	refFields := schema.RefFieldNames()
	out := make(map[string]any, len(fields))
	for name, v := range fields {
		out[name] = storedValue(v, slices.Contains(refFields, name))
	}
	return out
}

func storedValue(v any, refField bool) any {
	switch x := v.(type) {
	case values.Ref:
		return coreRef(x)
	case *values.Ref:
		if x == nil {
			return nil
		}
		return coreRef(*x)
	case []values.Ref:
		out := make([]any, len(x))
		for i, ref := range x {
			out[i] = coreRef(ref)
		}
		return out
	case string:
		if ref, ok := values.ParseRef(x); ok && refField {
			return coreRef(ref)
		}
	}
	return v
}

func coreRef(ref values.Ref) core.Ref { return core.Ref{Kind: ref.Kind, ID: ref.ID} }

func valueRef(ref core.Ref) values.Ref { return values.Ref{Kind: ref.Kind, ID: ref.ID} }

// notFound reports an error that only says a record is not there.
func notFound(err error) bool { return errors.Is(err, data.ErrNotFound) }

func (e *engine) patchMany(patches []values.PropertyPatch) error {
	cs, err := e.store.PatchMany(e.patchInputs(patches), "", "", e.actor)
	if err != nil {
		return err
	}
	e.recordOwnWrite(cs)
	if cs != nil {
		refSet := make(map[values.Ref]struct{}, len(patches))
		kindSet := make(map[string]struct{})
		relSet := make(map[values.DepKey]struct{})
		collectChangeSetEffects(*cs, refSet, kindSet, relSet)
		for _, patch := range patches {
			if ref := patch.Ref(); !ref.IsZero() {
				refSet[ref] = struct{}{}
				kindSet[ref.Kind] = struct{}{}
			}
		}
		for ref := range refSet {
			e.entities.Delete(ref)
		}
		changedRefs, changedKinds, changedRels := sortedDeltaSlices(refSet, kindSet, relSet)
		e.invalidateWithDerived(changedRefs, changedKinds, changedRels)
	}
	return nil
}

func (e *engine) patchInputs(patches []values.PropertyPatch) []data.PatchInput {
	inputs := make([]data.PatchInput, 0, len(patches))
	for _, patch := range patches {
		ref := patch.Ref()
		inputs = append(inputs, data.PatchInput{Ref: coreRef(ref), Fields: e.storedFields(ref.Kind, patch.Fields())})
	}
	return inputs
}

// Undo applies the store's actor-scoped compensation and projects its result.
func (e *engine) Undo() (values.ChangeResult, error) {
	change, err := e.store.UndoLast(e.actor)
	if errors.Is(err, data.ErrNotFound) {
		return values.ChangeResult{}, nil
	}
	if err != nil {
		return values.ChangeResult{}, fmt.Errorf("records: undo: %w", err)
	}
	if change == nil {
		return values.ChangeResult{}, nil
	}
	e.recordOwnWrite(change)
	target, err := e.store.ChangeSet(change.UndoOf)
	if err != nil {
		e.entities.Clear()
		e.deps.InvalidateAll()
		return values.ChangeResult{}, fmt.Errorf("records: undone change: %w", err)
	}
	refSet := make(map[values.Ref]struct{})
	kindSet := make(map[string]struct{})
	relSet := make(map[values.DepKey]struct{})
	collectChangeSetEffects(*change, refSet, kindSet, relSet)
	collectChangeSetEffects(*target, refSet, kindSet, relSet)
	for ref := range refSet {
		e.entities.Delete(ref)
	}
	changedRefs, changedKinds, changedRels := sortedDeltaSlices(refSet, kindSet, relSet)
	e.invalidateWithDerived(changedRefs, changedKinds, changedRels)
	var refs []values.Ref
	for _, affected := range target.Targets() {
		refs = append(refs, valueRef(affected.Ref))
	}
	return values.NewChangeResult(target.Summary, refs, change.Number), nil
}

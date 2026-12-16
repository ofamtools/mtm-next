package records

import (
	"fmt"
	"slices"
	"sort"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/ext/sqlite"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// Related returns the records one hop from from that hop names. A hop is a
// noun kind or an edge name, and three kinds of edge are walked, in order:
//
//   - graph relations in both directions, where the other end's kind or the
//     relation's kind is hop;
//   - from's own reference fields, where the field's name or the kind it
//     points at is hop;
//   - reference fields of hop's records that point at from.
//
// Each record is returned once, archived ones included (their
// archiveStatus says so).
func (e *engine) Related(from values.Ref, hop string) ([]values.Record, error) {
	from = e.canonical(from)
	return e.related(from, hop, nil)
}

func (e *engine) related(from values.Ref, hop string, kinds map[string]bool) ([]values.Record, error) {
	revBefore := e.Rev()
	at := coreRef(from)
	walk := relatedWalk{engine: e, at: at, hop: hop, seen: map[core.Ref]bool{at: true}, kinds: kinds}
	if kinds != nil {
		kinds[from.Kind], kinds[hop] = true, true
	}
	served, err := e.relatedServed(from, hop)
	if err != nil {
		return nil, fmt.Errorf("records: related %s %s: %w", from, hop, err)
	}
	for _, rec := range served {
		if !walk.seen[rec.Ref()] {
			walk.seen[rec.Ref()] = true
			walk.found = append(walk.found, rec)
		}
	}
	for _, step := range []func() error{walk.relations, walk.ownRefs, walk.referrers} {
		if err := step(); err != nil {
			return nil, fmt.Errorf("records: related %s %s: %w", from, hop, err)
		}
	}
	projected := e.projector().records(walk.found)
	e.cacheProjected(revBefore, projected)
	return projected, nil
}

// queryTraversal records every kind consulted by a refined query's hops.
type queryTraversal struct {
	*engine
	kinds  map[string]bool
	failed bool
}

func (t *queryTraversal) Related(from values.Ref, hop string) ([]values.Record, error) {
	rows, err := t.engine.related(from, hop, t.kinds)
	t.failed = t.failed || err != nil
	return rows, err
}

// relatedWalk gathers the records of one Related call.
type relatedWalk struct {
	engine *engine
	at     core.Ref
	hop    string
	seen   map[core.Ref]bool
	found  []data.Record
	kinds  map[string]bool
}

// add loads ref as it is now and keeps it; an end that is no record (a
// tag, the workspace) is left out.
func (w *relatedWalk) add(ref core.Ref) error {
	if w.kinds != nil {
		w.kinds[ref.Kind] = true
	}
	if w.seen[ref] {
		return nil
	}
	w.seen[ref] = true
	rec, err := w.engine.store.GetCurrent(ref)
	if notFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	w.found = append(w.found, *rec)
	return nil
}

func (w *relatedWalk) relations() error {
	rels, err := w.engine.store.Related(w.at, "", data.Both)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		other := rel.Other(w.at)
		if other.Kind != w.hop && rel.Kind != w.hop {
			continue
		}
		if err := w.add(other); err != nil {
			return err
		}
	}
	return nil
}

func (w *relatedWalk) ownRefs() error {
	rec, err := w.engine.store.GetCurrent(w.at)
	if notFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	fields := rec.MergedFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target, ok := data.AsRef(fields[name])
		if !ok || (target.Kind != w.hop && name != w.hop) {
			continue
		}
		if err := w.add(target); err != nil {
			return err
		}
	}
	return nil
}

func (w *relatedWalk) referrers() error {
	schema, _ := w.engine.store.Registry().Get(w.hop)
	kindFieldQueried := false
	for _, field := range schema.Fields {
		if field.Type != core.ParamRef || (len(field.RefKinds) > 0 && !slices.Contains(field.RefKinds, w.at.Kind)) {
			continue
		}
		if err := w.referrersIn(field.Name); err != nil {
			return err
		}
		kindFieldQueried = kindFieldQueried || field.Name == w.at.Kind
	}
	// Kind-named reference properties can be supplied on records as extra data.
	if !kindFieldQueried {
		return w.referrersIn(w.at.Kind)
	}
	return nil
}

func (w *relatedWalk) referrersIn(field string) error {
	res, err := w.engine.store.QueryCurrent(sqlite.Query{Kind: w.hop, Parent: &w.at, ParentField: field, IncludeArchived: true})
	if err != nil {
		return err
	}
	for _, rec := range res.Items {
		if !w.seen[rec.Ref()] {
			w.seen[rec.Ref()] = true
			w.found = append(w.found, rec)
		}
	}
	return nil
}

// relatedEach is RelatedBatch one source record at a time, for the kinds whose
// source answers one record at a time.
func (e *engine) relatedEach(from []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	out := make(map[values.Ref]map[string][]values.Record, len(from))
	for _, ref := range from {
		out[ref] = make(map[string][]values.Record, len(hops))
		for _, hop := range hops {
			rows, err := e.Related(ref, hop)
			if err != nil {
				return nil, err
			}
			out[ref][hop] = rows
		}
	}
	return out, nil
}

// RelatedBatch walks the same ordered edges as Related, indexing incoming
// reference fields once per distinct hop rather than once per source record.
func (e *engine) RelatedBatch(from []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	if len(from) == 0 || len(hops) == 0 {
		return map[values.Ref]map[string][]values.Record{}, nil
	}
	var storedFrom, servedFrom []values.Ref
	for _, ref := range from {
		if e.store.ServesKind(ref.Kind) {
			servedFrom = append(servedFrom, ref)
		} else {
			storedFrom = append(storedFrom, ref)
		}
	}
	var storedHops, servedHops []string
	for _, hop := range hops {
		if e.store.ServesKind(hop) {
			servedHops = append(servedHops, hop)
		} else {
			storedHops = append(storedHops, hop)
		}
	}
	out := make(map[values.Ref]map[string][]values.Record, len(from))
	if len(storedFrom) > 0 && len(storedHops) > 0 {
		batch, err := e.relatedBatchStored(storedFrom, storedHops)
		if err != nil {
			return nil, err
		}
		for ref, byHop := range batch {
			out[ref] = byHop
		}
	}
	if len(storedFrom) > 0 && len(servedHops) > 0 {
		each, err := e.relatedEach(storedFrom, servedHops)
		if err != nil {
			return nil, err
		}
		for ref, byHop := range each {
			if out[ref] == nil {
				out[ref] = map[string][]values.Record{}
			}
			for hop, rows := range byHop {
				out[ref][hop] = rows
			}
		}
	}
	if len(servedFrom) > 0 {
		each, err := e.relatedEach(servedFrom, hops)
		if err != nil {
			return nil, err
		}
		for ref, byHop := range each {
			out[ref] = byHop
		}
	}
	return out, nil
}

func (e *engine) relatedBatchStored(from []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	revBefore := e.Rev()
	refs := make([]core.Ref, len(from))
	for i, ref := range from {
		refs[i] = coreRef(ref)
	}
	sources, err := e.store.GetCurrentBatch(refs)
	if err != nil {
		return nil, err
	}
	relations, err := e.store.RelationsBatch(refs)
	if err != nil {
		return nil, err
	}
	// Each hop retains separate results: an edge name need not be a noun kind.
	hops = slices.Clone(hops)
	slices.Sort(hops)
	hops = slices.Compact(hops)
	incoming := make(map[string]map[core.Ref][]data.Record, len(hops))
	for _, hop := range hops {
		res, err := e.store.QueryCurrent(sqlite.Query{Kind: hop, IncludeArchived: true})
		if err != nil {
			return nil, err
		}
		index := map[core.Ref][]data.Record{}
		schema, _ := e.store.Registry().Get(hop)
		// Match referrers' schema-field ordering, then the kind-named extra field.
		fields := append([]data.FieldSpec(nil), schema.Fields...)
		kinds := map[string]bool{}
		for _, ref := range refs {
			kinds[ref.Kind] = true
		}
		for kind := range kinds {
			if !slices.ContainsFunc(fields, func(f data.FieldSpec) bool {
				return f.Name == kind && f.Type == core.ParamRef && (len(f.RefKinds) == 0 || slices.Contains(f.RefKinds, kind))
			}) {
				fields = append(fields, data.FieldSpec{Name: kind, Type: core.ParamRef, RefKinds: []string{kind}})
			}
		}
		for _, field := range fields {
			if field.Type != core.ParamRef {
				continue
			}
			for _, rec := range res.Items {
				ref, ok := rec.RefField(field.Name)
				if !ok || (len(field.RefKinds) > 0 && !slices.Contains(field.RefKinds, ref.Kind)) {
					continue
				}
				if _, wanted := relations[ref]; wanted {
					index[ref] = append(index[ref], rec)
				}
			}
		}
		incoming[hop] = index
	}
	// Collect edge and outgoing-field targets together so even shared artifacts
	// and references to another kind are loaded once, through the normal store.
	targets := map[core.Ref]bool{}
	ordered := make(map[values.Ref]map[string][]core.Ref, len(from))
	for _, ref := range from {
		at := coreRef(ref)
		ordered[ref] = map[string][]core.Ref{}
		for _, hop := range hops {
			add := func(target core.Ref) {
				targets[target] = true
				ordered[ref][hop] = append(ordered[ref][hop], target)
			}
			for _, rel := range relations[at] {
				other := rel.Other(at)
				if other.Kind == hop || rel.Kind == hop {
					add(other)
				}
			}
			fields := sources[at].MergedFields()
			names := make([]string, 0, len(fields))
			for name := range fields {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				if target, ok := data.AsRef(fields[name]); ok && (target.Kind == hop || name == hop) {
					add(target)
				}
			}
		}
	}
	refs = refs[:0]
	for ref := range targets {
		refs = append(refs, ref)
	}
	loaded, err := e.store.GetCurrentBatch(refs)
	if err != nil {
		return nil, err
	}
	projector := e.projector()
	out := make(map[values.Ref]map[string][]values.Record, len(from))
	var cached []values.Record
	for _, ref := range from {
		at := coreRef(ref)
		out[ref] = map[string][]values.Record{}
		for _, hop := range hops {
			seen := map[core.Ref]bool{at: true}
			add := func(rec data.Record) {
				if !seen[rec.Ref()] {
					seen[rec.Ref()] = true
					projected := projector.record(rec)
					cached = append(cached, projected)
					out[ref][hop] = append(out[ref][hop], projected)
				}
			}
			for _, target := range ordered[ref][hop] {
				if rec, ok := loaded[target]; ok {
					add(rec)
				}
			}
			for _, rec := range incoming[hop][at] {
				add(rec)
			}
		}
	}
	e.cacheProjected(revBefore, cached)
	return out, nil
}

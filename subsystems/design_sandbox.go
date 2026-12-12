package subsystems

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

type studioEditKind int

const (
	editPatch studioEditKind = iota
	editCreate
	editRelate
	editUnrelate
)

// studioEdit retains its input so undo/redo/replay never issue commands to a live writer.
type studioEdit struct {
	kind         studioEditKind
	before       values.Record
	patch        values.PropertyPatch
	createRef    values.Ref
	createSchema values.Schema
	createRaw    values.Map
	copyFrom     values.Ref
	copyBaseline values.Map
	edge         overlayEdge
}

// studioSandbox is a comparable pointer-handle sandbox laying drafts, staged creations,
// working copies, and relation edits over a base GraphReader (live graph or Frame)
// with its own isolated EntityCache, DependencyIndex, and monotonic revision.
// Live storage and caches are never mutated until explicit Save/Promote.
type studioSandbox struct {
	mu           sync.RWMutex
	base         values.GraphReader
	baseCatalog  *catalog.Catalog
	entities     *values.EntityCache
	deps         *values.DependencyIndex
	rev          int64
	nextDraftSeq int
	history      []studioEdit
	applied      int
	drafts       map[values.Ref]values.Record
	created      map[values.Ref]values.Record
	copyOrigin   map[values.Ref]values.Ref
	copyBaseline map[values.Ref]values.Map
	edges        map[overlayEdge]*edgeDetail
	conflictRev  int64
	conflicts    map[string][]catalog.BindingConflict
	onMutation   func(values.Screen) values.Screen
}

var (
	_ values.GraphReader       = (*studioSandbox)(nil)
	_ values.RecordWriter      = (*studioSandbox)(nil)
	_ values.RecordCreator     = (*studioSandbox)(nil)
	_ values.EntityCacheSource = (*studioSandbox)(nil)
)

func newStudioSandbox(base values.GraphReader, cat *catalog.Catalog) *studioSandbox {
	return &studioSandbox{
		base:         base,
		baseCatalog:  cat,
		entities:     values.NewEntityCache(),
		deps:         values.NewDependencyIndex(),
		drafts:       map[values.Ref]values.Record{},
		created:      map[values.Ref]values.Record{},
		copyOrigin:   map[values.Ref]values.Ref{},
		copyBaseline: map[values.Ref]values.Map{},
		edges:        map[overlayEdge]*edgeDetail{},
		conflictRev:  -1,
	}
}

// WithOnMutation attaches a screen transform returned on SaveResult after sandbox edits.
func (s *studioSandbox) WithOnMutation(fn func(values.Screen) values.Screen) *studioSandbox {
	s.mu.Lock()
	s.onMutation = fn
	s.mu.Unlock()
	return s
}

func (s *studioSandbox) EntityCache() *values.EntityCache         { return s.entities }
func (s *studioSandbox) DependencyIndex() *values.DependencyIndex { return s.deps }

func (s *studioSandbox) Rev() int64 {
	s.mu.RLock()
	rev, base := s.rev, s.base
	s.mu.RUnlock()
	if base != nil {
		return base.Rev() + rev
	}
	return rev
}

func (s *studioSandbox) NonIndexedRev() int64 {
	s.mu.RLock()
	base := s.base
	s.mu.RUnlock()
	if nr, ok := base.(interface{ NonIndexedRev() int64 }); ok {
		return nr.NonIndexedRev()
	}
	return 0
}

// Clone returns an isolated deep copy sharing only read-only base references.
func (s *studioSandbox) Clone() *studioSandbox {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := newStudioSandbox(s.base, s.baseCatalog)
	cp.rev, cp.nextDraftSeq = s.rev, s.nextDraftSeq
	cp.history = make([]studioEdit, len(s.history))
	for i, e := range s.history {
		cp.history[i] = studioEdit{
			kind:         e.kind,
			before:       e.before.Sample(nil),
			patch:        values.NewPropertyPatch(e.patch.Ref(), values.CopyJSONMap(e.patch.Fields())),
			createRef:    e.createRef,
			createSchema: e.createSchema,
			createRaw:    values.CopyJSONMap(e.createRaw),
			copyFrom:     e.copyFrom,
			copyBaseline: values.CopyJSONMap(e.copyBaseline),
			edge:         e.edge,
		}
	}
	cp.replayLocked(s.applied)
	return cp
}

func (s *studioSandbox) overlayLocked() recordOverlay {
	rows := make(map[values.Ref]*values.Record, len(s.drafts)+len(s.created))
	for origin, draft := range s.drafts {
		d := draft
		rows[origin] = &d
	}
	for origin, created := range s.created {
		c := created
		rows[origin] = &c
	}
	var edges map[overlayEdge]*edgeDetail
	if len(s.edges) > 0 {
		edges = make(map[overlayEdge]*edgeDetail, len(s.edges))
		for k, v := range s.edges {
			if v != nil {
				cp := *v
				cp.meta = values.CopyJSONMap(v.meta)
				edges[k] = &cp
			} else {
				edges[k] = nil
			}
		}
	}
	return recordOverlay{base: s.base, rows: rows, edges: edges}
}

func (s *studioSandbox) originLocked(ref values.Ref) values.Ref {
	if _, ok := s.drafts[ref]; ok {
		return ref
	}
	if _, ok := s.created[ref]; ok {
		return ref
	}
	for origin, draft := range s.drafts {
		if draft.Ref() == ref {
			return origin
		}
	}
	for origin, created := range s.created {
		if created.Ref() == ref {
			return origin
		}
	}
	return ref
}

func (s *studioSandbox) origin(ref values.Ref) values.Ref {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.originLocked(ref)
}

func (s *studioSandbox) bindRecord(rec values.Record) values.Record {
	if rec.Ref().IsZero() {
		return rec
	}
	if schema, ok := s.draftSchema(rec.Kind()); ok {
		return values.NewRecord(rec.Ref(), schema, values.CopyJSONMap(rec.Raw()), s, s)
	}
	return rec.Sample(s).WithWriter(s)
}

func (s *studioSandbox) project(r values.Record) values.Record {
	s.mu.RLock()
	origin := s.originLocked(r.Ref())
	if draft, ok := s.drafts[origin]; ok {
		r = draft
	} else if created, ok := s.created[origin]; ok {
		r = created
	}
	s.mu.RUnlock()
	return s.bindRecord(r)
}

func (s *studioSandbox) Load(ref values.Ref) (values.Record, error) {
	s.mu.RLock()
	ov := s.overlayLocked()
	s.mu.RUnlock()
	rec, err := ov.load(ref, s)
	if err != nil {
		return values.Record{}, err
	}
	return s.bindRecord(rec), nil
}

func (s *studioSandbox) Query(spec values.QuerySpec) (values.RecordSet, error) {
	s.mu.RLock()
	ov := s.overlayLocked()
	hasDraftNoun := spec.Kind != "" && s.hasDraftNounLocked(spec.Kind)
	s.mu.RUnlock()

	set, err := ov.query(spec, s)
	if err != nil && (hasDraftNoun || s.hasCreatedKind(spec.Kind)) {
		var rows []values.Record
		for _, origin := range ov.origins() {
			if row := ov.rows[origin]; row != nil {
				rows = append(rows, s.bindRecord(*row))
			}
		}
		return spec.SelectRecords(rows, s), nil
	}
	if err != nil {
		return values.RecordSet{}, err
	}
	return set.Project(s, s.bindRecord), nil
}

func (s *studioSandbox) hasCreatedKind(kind string) bool {
	if kind == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, rec := range s.created {
		if rec.Kind() == kind {
			return true
		}
	}
	return false
}

func (s *studioSandbox) Related(ref values.Ref, hop string) ([]values.Record, error) {
	s.mu.RLock()
	ov := s.overlayLocked()
	origin := s.originLocked(ref)
	_, isCreated := s.created[origin]
	s.mu.RUnlock()
	if isCreated {
		return s.relatedForCreated(ov, origin, hop)
	}
	rows, err := ov.related(ref, hop, s)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i] = s.bindRecord(rows[i])
	}
	return rows, nil
}

func (s *studioSandbox) relatedForCreated(ov recordOverlay, origin values.Ref, hop string) ([]values.Record, error) {
	edges, _ := ov.relations(origin)
	linked := map[values.Ref]bool{}
	var order []values.Ref
	add := func(ref values.Ref) {
		ref = ov.origin(ref)
		if !ref.IsZero() && ref != origin && !linked[ref] {
			linked[ref] = true
			order = append(order, ref)
		}
	}
	for _, edge := range edges {
		if edge.Target.Kind == hop || edge.Kind == hop {
			add(edge.Target)
		}
	}
	if own, err := ov.load(origin, nil); err == nil {
		for _, field := range own.Fields() {
			if target, ok := field.AsRef(); ok && (target.Kind == hop || field.Name == hop) {
				add(target)
			}
		}
	}
	for _, o := range ov.origins() {
		if row := ov.rows[o]; row != nil && ov.pointsAt(*row, origin, hop) {
			add(o)
		}
	}
	out := make([]values.Record, 0, len(order))
	for _, ref := range order {
		if rec, err := ov.load(ref, s); err == nil {
			out = append(out, s.bindRecord(rec))
		}
	}
	return out, nil
}

func (s *studioSandbox) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	s.mu.RLock()
	ov := s.overlayLocked()
	s.mu.RUnlock()
	return ov.relations(ref)
}

func (s *studioSandbox) Schema(kind string) (values.Schema, bool) {
	if synthesized, ok := s.draftSchema(kind); ok {
		return synthesized, true
	}
	s.mu.RLock()
	base := s.base
	s.mu.RUnlock()
	if base == nil {
		return values.Schema{}, false
	}
	return base.Schema(kind)
}

func (s *studioSandbox) SchemaKinds() []string {
	s.mu.RLock()
	base := s.base
	var extra []string
	for _, m := range []map[values.Ref]values.Record{s.created, s.drafts} {
		for _, rec := range m {
			if rec.Kind() == "noun" {
				if k := cmp.Or(values.Args(rec.Raw()).String("kind", ""), rec.Ref().ID); k != "" {
					extra = append(extra, k)
				}
			}
		}
	}
	s.mu.RUnlock()
	kinds := slices.Clone(schemaKinds(base))
	for _, k := range extra {
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

// Create stages a brand-new record in the sandbox without touching live storage.
func (s *studioSandbox) Create(kind string, fields values.Map) (values.Record, error) {
	if strings.TrimSpace(kind) == "" {
		return values.Record{}, fmt.Errorf("sandbox create requires a kind")
	}
	raw := values.CopyJSONMap(fields)
	if raw == nil {
		raw = values.Map{}
	}
	idField := idFieldForKind(kind)
	id := strings.TrimSpace(values.Args(raw).String(idField, ""))
	if id == "" && idField != "id" {
		id = strings.TrimSpace(values.Args(raw).String("id", ""))
	}
	s.mu.Lock()
	if id == "" {
		s.nextDraftSeq++
		id = fmt.Sprintf("draft-%s-%d", strings.ReplaceAll(kind, ".", "-"), s.nextDraftSeq)
	}
	raw[idField] = id
	if idField != "id" {
		if _, has := raw["id"]; !has {
			raw["id"] = id
		}
	}
	ref := values.Ref{Kind: kind, ID: id}
	s.mu.Unlock()

	schema, _ := s.Schema(kind)
	if schema.Kind == "" {
		schema.Kind = kind
	}

	s.mu.Lock()
	s.history = append(s.history[:s.applied:s.applied], studioEdit{
		kind: editCreate, createRef: ref, createSchema: schema, createRaw: values.CopyJSONMap(raw),
	})
	s.replayLocked(len(s.history))
	s.rev++
	s.conflictRev = -1
	rec := s.created[ref]
	s.mu.Unlock()

	bound := s.bindRecord(rec)
	s.entities.Put(bound)
	s.invalidateDeps(ref, ref)
	return bound, nil
}

// CopyDraft creates a working copy of originRef in the sandbox, tracking originRef
// and its live baseline so PromoteRef can replace it safely without implicit overwrites.
func (s *studioSandbox) CopyDraft(originRef values.Ref) (values.Record, error) {
	if originRef.IsZero() {
		return values.Record{}, fmt.Errorf("copy draft requires a valid ref")
	}
	orig, err := s.Load(originRef)
	if err != nil {
		return values.Record{}, err
	}
	liveBaseline := orig.Raw()
	if s.base != nil {
		if live, err := s.base.Load(s.origin(originRef)); err == nil {
			liveBaseline = live.Raw()
		}
	}
	raw := orig.Raw()
	idField := idFieldForKind(originRef.Kind)
	copyID := s.nextCopyID(originRef.Kind, originRef.ID)
	raw[idField] = copyID
	if idField != "id" {
		raw["id"] = copyID
	}
	copyRef := values.Ref{Kind: originRef.Kind, ID: copyID}
	schema := orig.Schema()
	if schema.Kind == "" {
		schema, _ = s.Schema(originRef.Kind)
	}

	s.mu.Lock()
	s.history = append(s.history[:s.applied:s.applied], studioEdit{
		kind: editCreate, createRef: copyRef, createSchema: schema,
		createRaw: values.CopyJSONMap(raw), copyFrom: s.originLocked(originRef),
		copyBaseline: values.CopyJSONMap(liveBaseline),
	})
	s.replayLocked(len(s.history))
	s.rev++
	s.conflictRev = -1
	rec := s.created[copyRef]
	s.mu.Unlock()

	bound := s.bindRecord(rec)
	s.entities.Put(bound)
	s.invalidateDeps(copyRef, copyRef)
	return bound, nil
}

func (s *studioSandbox) nextCopyID(kind, baseID string) string {
	candidate := baseID + "-draft"
	for i := 1; i <= 999; i++ {
		if i > 1 {
			candidate = fmt.Sprintf("%s-draft-%d", baseID, i)
		}
		if _, err := s.Load(values.Ref{Kind: kind, ID: candidate}); err != nil {
			return candidate
		}
	}
	return fmt.Sprintf("%s-draft-%d", baseID, s.Rev()+1)
}

func (s *studioSandbox) OriginOfCopy(ref values.Ref) (values.Ref, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src, ok := s.copyOrigin[s.originLocked(ref)]
	return src, ok && !src.IsZero()
}

// Patch stages a property patch in the sandbox and returns SaveResult with onMutation.
func (s *studioSandbox) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	if ref.IsZero() {
		return values.SaveResult{}, fmt.Errorf("sandbox patch requires a ref")
	}
	cur, err := s.Load(ref)
	if err != nil {
		return values.SaveResult{}, err
	}
	cloned := values.CopyJSONMap(fields)
	changedKeys := make([]string, 0, len(cloned))
	for k := range cloned {
		changedKeys = append(changedKeys, k)
	}
	sort.Strings(changedKeys)

	s.mu.Lock()
	origin := s.originLocked(cur.Ref())
	s.history = append(s.history[:s.applied:s.applied], studioEdit{
		kind: editPatch, before: cur.Sample(nil), patch: values.NewPropertyPatch(origin, cloned),
	})
	s.replayLocked(len(s.history))
	s.rev++
	s.conflictRev = -1
	updated, ok := s.drafts[origin]
	if !ok {
		updated = s.created[origin]
	}
	onMutation := s.onMutation
	s.mu.Unlock()

	bound := s.bindRecord(updated)
	s.entities.Put(bound)
	s.invalidateDeps(origin, bound.Ref())
	res := values.NewSaveResult(bound, s.Rev(), changedKeys)
	if onMutation != nil {
		res = res.WithScreenChange(onMutation)
	}
	return res, nil
}

func (s *studioSandbox) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return s.stageEdge(editRelate, kind, from, to)
}

func (s *studioSandbox) Unrelate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return s.stageEdge(editUnrelate, kind, from, to)
}

func (s *studioSandbox) stageEdge(op studioEditKind, kind string, from, to values.Ref) (values.SaveResult, error) {
	rec, err := s.Load(from)
	if err != nil {
		return values.SaveResult{}, err
	}
	s.mu.Lock()
	originFrom, originTo := s.originLocked(from), s.originLocked(to)
	s.history = append(s.history[:s.applied:s.applied], studioEdit{
		kind: op, edge: overlayEdge{from: originFrom, to: originTo, kind: kind},
	})
	s.replayLocked(len(s.history))
	s.rev++
	onMutation := s.onMutation
	s.mu.Unlock()

	s.deps.Invalidate(
		[]values.Ref{originFrom, originTo},
		nil,
		[]values.DepKey{values.RelationDep(originFrom, kind), values.RelationDep(originTo, kind)},
	)
	res := values.NewSaveResult(rec, s.Rev(), []string{kind})
	if onMutation != nil {
		res = res.WithScreenChange(onMutation)
	}
	return res, nil
}

func (s *studioSandbox) Archive(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "archived"})
}

func (s *studioSandbox) Restore(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "active"})
}

func (s *studioSandbox) edit(r values.Record, fields values.Map) *studioSandbox {
	s.mu.Lock()
	origin := s.originLocked(r.Ref())
	s.history = append(s.history[:s.applied:s.applied], studioEdit{
		kind: editPatch, before: r.Sample(nil), patch: values.NewPropertyPatch(origin, values.CopyJSONMap(fields)),
	})
	s.replayLocked(len(s.history))
	s.rev++
	s.conflictRev = -1
	updated, ok := s.drafts[origin]
	if !ok {
		updated = s.created[origin]
	}
	s.mu.Unlock()
	if !updated.Ref().IsZero() {
		s.entities.Put(s.bindRecord(updated))
		s.invalidateDeps(origin, updated.Ref())
	}
	return s
}

func (s *studioSandbox) Undo() bool {
	s.mu.Lock()
	if s.applied <= 0 {
		s.mu.Unlock()
		return false
	}
	s.replayLocked(s.applied - 1)
	s.rev++
	s.conflictRev = -1
	s.mu.Unlock()
	s.rebuildCache()
	return true
}

func (s *studioSandbox) Redo() bool {
	s.mu.Lock()
	if s.applied >= len(s.history) {
		s.mu.Unlock()
		return false
	}
	s.replayLocked(s.applied + 1)
	s.rev++
	s.conflictRev = -1
	s.mu.Unlock()
	s.rebuildCache()
	return true
}

func (s *studioSandbox) Replay(count int) {
	s.mu.Lock()
	s.replayLocked(count)
	s.rev++
	s.conflictRev = -1
	s.mu.Unlock()
	s.rebuildCache()
}

func (s *studioSandbox) replay(count int) *studioSandbox { s.Replay(count); return s }

func (s *studioSandbox) DiscardAll() {
	s.mu.Lock()
	s.history, s.applied = nil, 0
	s.drafts = map[values.Ref]values.Record{}
	s.created = map[values.Ref]values.Record{}
	s.copyOrigin = map[values.Ref]values.Ref{}
	s.copyBaseline = map[values.Ref]values.Map{}
	s.edges = map[overlayEdge]*edgeDetail{}
	s.rev++
	s.conflictRev = -1
	s.mu.Unlock()
	s.rebuildCache()
}

func (s *studioSandbox) Forget(ref values.Ref) {
	s.mu.Lock()
	origin := s.originLocked(ref)
	history := slices.DeleteFunc(slices.Clone(s.history[:s.applied]), func(e studioEdit) bool {
		return (e.kind == editCreate && e.createRef == origin) || (e.kind == editPatch && e.patch.Ref() == origin)
	})
	s.history = history
	s.replayLocked(len(history))
	s.rev++
	s.conflictRev = -1
	s.mu.Unlock()
	s.rebuildCache()
}

func (s *studioSandbox) HistoryPos() (applied, total int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.applied, len(s.history)
}

func (s *studioSandbox) replayLocked(count int) {
	s.applied = max(0, min(count, len(s.history)))
	s.drafts = map[values.Ref]values.Record{}
	s.created = map[values.Ref]values.Record{}
	s.copyOrigin = map[values.Ref]values.Ref{}
	s.copyBaseline = map[values.Ref]values.Map{}
	s.edges = map[overlayEdge]*edgeDetail{}
	for _, edit := range s.history[:s.applied] {
		switch edit.kind {
		case editCreate:
			s.created[edit.createRef] = values.NewRecord(edit.createRef, edit.createSchema, values.CopyJSONMap(edit.createRaw), nil, nil)
			if !edit.copyFrom.IsZero() {
				s.copyOrigin[edit.createRef] = edit.copyFrom
				s.copyBaseline[edit.createRef] = values.CopyJSONMap(edit.copyBaseline)
			}
		case editPatch:
			origin := edit.patch.Ref()
			if cur, isCreated := s.created[origin]; isCreated {
				raw := cur.Raw()
				maps.Copy(raw, edit.patch.Fields())
				s.created[origin] = values.NewRecord(draftRef(cur.Ref(), raw), cur.Schema(), raw, nil, nil)
				continue
			}
			base := edit.before
			if prior, ok := s.drafts[origin]; ok {
				base = prior
			}
			raw := base.Raw()
			maps.Copy(raw, edit.patch.Fields())
			s.drafts[origin] = values.NewRecord(draftRef(base.Ref(), raw), base.Schema(), raw, nil, nil)
		case editRelate:
			s.edges[edit.edge] = &edgeDetail{}
		case editUnrelate:
			s.edges[edit.edge] = nil
		}
	}
}

func (s *studioSandbox) rebuildCache() {
	s.entities.Clear()
	s.mu.RLock()
	recs := make([]values.Record, 0, len(s.drafts)+len(s.created))
	for _, rec := range s.drafts {
		recs = append(recs, rec)
	}
	for _, rec := range s.created {
		recs = append(recs, rec)
	}
	s.mu.RUnlock()
	for i := range recs {
		recs[i] = s.bindRecord(recs[i])
	}
	s.entities.PutBatch(recs)
	s.deps.InvalidateAll()
}

func (s *studioSandbox) invalidateDeps(origin, current values.Ref) {
	refs := []values.Ref{origin}
	kinds := []string{origin.Kind}
	rels := []values.DepKey{values.RelationDep(origin, "")}
	if current != origin && !current.IsZero() {
		refs = append(refs, current)
		kinds = append(kinds, current.Kind)
		rels = append(rels, values.RelationDep(current, ""))
	}
	if origin.Kind == "binding" || origin.Kind == "verb" {
		kinds = append(kinds, "binding", "verb")
	}
	if origin.Kind == "noun" {
		if origin.ID != "" {
			kinds = append(kinds, origin.ID)
		}
		if current.ID != "" && current.ID != origin.ID {
			kinds = append(kinds, current.ID)
		}
	}
	s.deps.Invalidate(refs, kinds, rels)
}

func idFieldForKind(kind string) string {
	switch kind {
	case "noun":
		return "kind"
	case "route":
		return "path"
	case "theme":
		return "name"
	case "setting":
		return "key"
	default:
		return "id"
	}
}

func draftRef(ref values.Ref, raw values.Map) values.Ref {
	universal := func(name, current string) string {
		if _, full := raw["*."+name]; full {
			name = "*." + name
		}
		return cmp.Or(values.Args(raw).String(name, ""), current)
	}
	kind := universal("recordKind", ref.Kind)
	idField := idFieldForKind(kind)
	id := ref.ID
	if _, full := raw["*.id"]; full {
		id = cmp.Or(values.Args(raw).String("*.id", ""), id)
	} else if idField != "id" {
		id = cmp.Or(values.Args(raw).String(idField, ""), values.Args(raw).String("id", ""), id)
	} else {
		id = cmp.Or(values.Args(raw).String("id", ""), id)
	}
	return values.Ref{Kind: kind, ID: id}
}

func (s *studioSandbox) originalLocked(ref values.Ref) values.Record {
	origin := s.originLocked(ref)
	for _, e := range s.history[:s.applied] {
		if e.kind == editPatch && e.patch.Ref() == origin {
			return e.before
		}
	}
	return values.Record{}
}

func (s *studioSandbox) changedLocked(ref values.Ref) values.Map {
	origin := s.originLocked(ref)
	draft, ok := s.drafts[origin]
	if !ok {
		return nil
	}
	initial := s.originalLocked(origin).Raw()
	patch := values.Map{}
	for key, v := range draft.Raw() {
		if old, existed := initial[key]; !existed || !reflect.DeepEqual(old, v) {
			patch[key] = v
		}
	}
	return patch
}

func (s *studioSandbox) Changed(ref values.Ref) values.Map {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return values.CopyJSONMap(s.changedLocked(ref))
}

func (s *studioSandbox) DirtyRefs() []values.Ref {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []values.Ref
	for _, rec := range s.created {
		out = append(out, rec.Ref())
	}
	for origin, rec := range s.drafts {
		if len(s.changedLocked(origin)) > 0 {
			out = append(out, rec.Ref())
		}
	}
	slices.SortFunc(out, compareRefs)
	return out
}

func (s *studioSandbox) DirtyCount() int { return len(s.DirtyRefs()) }

func compareRefs(a, b values.Ref) int {
	if c := cmp.Compare(a.Kind, b.Kind); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

// designSandbox is a compatibility adapter over *studioSandbox retained for
// Prototype.preview in frame_history.go and revision_test.go.
type designSandbox struct {
	values.GraphReader
	inner *studioSandbox
}

func (s designSandbox) live() *studioSandbox {
	if s.inner != nil {
		return s.inner
	}
	return newStudioSandbox(s.GraphReader, nil)
}

func (s designSandbox) Load(ref values.Ref) (values.Record, error) { return s.live().Load(ref) }
func (s designSandbox) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return s.live().Query(spec)
}
func (s designSandbox) Related(ref values.Ref, hop string) ([]values.Record, error) {
	return s.live().Related(ref, hop)
}
func (s designSandbox) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	return s.live().Relations(ref)
}
func (s designSandbox) Schema(kind string) (values.Schema, bool) { return s.live().Schema(kind) }
func (s designSandbox) SchemaKinds() []string                    { return s.live().SchemaKinds() }
func (s designSandbox) Rev() int64                               { return s.live().Rev() }
func (s designSandbox) RecordBindingFacts(r values.Record) values.Map {
	return s.live().RecordBindingFacts(r)
}
func (s designSandbox) edit(r values.Record, fields values.Map) designSandbox {
	inner := s.live()
	inner.edit(r, fields)
	return designSandbox{GraphReader: s.GraphReader, inner: inner}
}

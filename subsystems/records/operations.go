package records

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// CreateSpec configures an explicit record create with optional ID and actor.
type CreateSpec struct {
	Kind       string
	ID         string
	Fields     values.Map
	ActorID    string
	ClaimPane  string
	RequireDef bool
}

// PatchSpec configures an explicit record patch with optional optimistic revision.
type PatchSpec struct {
	Ref        values.Ref
	Fields     values.Map
	IfRevision int64
	ActorID    string
}

func actorOf(id string, fallback core.Actor) core.Actor {
	id = strings.TrimSpace(id)
	if id == "" {
		return fallback
	}
	return core.Actor{Kind: "agent", ID: id, Label: "mtm"}
}

func coerceSchemaFields(schema data.Schema, raw values.Map, forUpdate bool) map[string]any {
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		if f, ok := schema.Field(k); ok && f.Type == core.ParamRef && len(f.RefKinds) == 1 {
			if s, isStr := v.(string); isStr {
				s = strings.TrimSpace(s)
				if s == "" {
					if forUpdate {
						out[k] = nil
					}
					continue
				}
				if ref, parsed := values.ParseRef(s); parsed {
					out[k] = coreRef(ref)
				} else {
					out[k] = core.Ref{Kind: f.RefKinds[0], ID: s}
				}
				continue
			}
		}
		out[k] = storedValue(v, false)
	}
	return out
}

func (e *engine) OverRefs(over any, depth int) ([]values.Ref, error) {
	refs, err := e.store.OverRefs(over, depth)
	if err != nil {
		return nil, err
	}
	out := make([]values.Ref, len(refs))
	for i, r := range refs {
		out[i] = valueRef(r)
	}
	return out, nil
}

func (e *engine) Schemas(kind string) []data.Schema {
	out := []data.Schema{}
	for _, s := range e.store.Registry().List() {
		if kind == "" || s.Kind == kind {
			s.StatusColumns = s.AllStatusColumns()
			out = append(out, s)
		}
	}
	return out
}

func (e *engine) CreateWithOptions(spec CreateSpec) (values.Record, error) {
	kind := strings.TrimSpace(spec.Kind)
	if kind == "" {
		return values.Record{}, errors.New("kind is required")
	}
	schema, ok := e.store.Registry().Get(kind)
	if spec.RequireDef && !ok {
		return values.Record{}, fmt.Errorf("unknown schema kind %q (see data.schemas)", kind)
	}
	fields := e.storedFields(kind, spec.Fields)
	if ok {
		fields = coerceSchemaFields(schema, spec.Fields, false)
		for _, f := range schema.Fields {
			if f.Required && !f.AllowBlank && f.Default == nil && strings.TrimSpace(data.Text(fields[f.Name])) == "" {
				return values.Record{}, fmt.Errorf("field %q is required for %s", f.Name, kind)
			}
		}
	}
	actor := actorOf(spec.ActorID, e.actor)
	rec, cs, err := e.store.Create(data.CreateInput{Kind: kind, ID: strings.TrimSpace(spec.ID), Fields: fields}, actor)
	if err != nil {
		return values.Record{}, err
	}
	e.recordOwnWrite(cs)
	createdRef := valueRef(rec.Ref())
	if paneID := strings.TrimSpace(spec.ClaimPane); paneID != "" && ok {
		for _, rel := range schema.Relations {
			if rel.Kind == data.RelClaim && (rel.Direction == "" || rel.Direction == "outgoing") && slices.Contains(rel.TargetKinds, data.KindPane) {
				if _, relCS, rerr := e.store.Relate(data.RelateInput{From: rec.Ref(), Kind: data.RelClaim, To: core.Ref{Kind: data.KindPane, ID: paneID}}, actor); rerr != nil {
					return e.projector().record(*rec), rerr
				} else {
					e.recordOwnWrite(relCS)
				}
			}
		}
	}
	projected := e.projector().record(*rec)
	if e.canUseEntityCache(kind) {
		e.entities.Put(projected)
	}
	e.invalidateWithDerived([]values.Ref{createdRef}, []string{createdRef.Kind}, nil)
	return projected, nil
}

func (e *engine) PatchWithOptions(spec PatchSpec) (values.Record, error) {
	if spec.Ref.IsZero() {
		return values.Record{}, errors.New("kind and id are required")
	}
	if len(spec.Fields) == 0 {
		return values.Record{}, errors.New("fields is required")
	}
	spec.Ref = e.canonical(spec.Ref)
	fields := e.storedFields(spec.Ref.Kind, spec.Fields)
	if schema, ok := e.store.Registry().Get(spec.Ref.Kind); ok {
		fields = coerceSchemaFields(schema, spec.Fields, true)
	}
	actor := actorOf(spec.ActorID, e.actor)
	res, err := e.mutate(spec.Ref, nil, nil, func() (*data.Record, *data.ChangeSet, error) {
		return e.store.Patch(data.PatchInput{Ref: coreRef(spec.Ref), Fields: fields, IfRevision: spec.IfRevision}, actor)
	})
	if err != nil {
		return values.Record{}, err
	}
	return res.Record(), nil
}

func (e *engine) RelateEdge(from values.Ref, relation string, to values.Ref, actorID string) (values.Map, error) {
	relation = strings.TrimSpace(relation)
	if from.IsZero() || to.IsZero() || relation == "" {
		return nil, errors.New("from, relation, and to are required")
	}
	from, to = e.canonical(from), e.canonical(to)
	actor := actorOf(actorID, e.actor)
	rel, cs, err := e.store.Relate(data.RelateInput{From: coreRef(from), Kind: relation, To: coreRef(to)}, actor)
	if err != nil {
		return nil, err
	}
	e.recordOwnWrite(cs)
	e.entities.Delete(from)
	e.entities.Delete(to)
	e.invalidateWithDerived([]values.Ref{from, to}, []string{from.Kind, to.Kind}, []values.DepKey{
		values.RelationDep(from, relation), values.RelationDep(to, relation),
	})
	return values.Map{"relation": rel, "changeSet": cs}, nil
}

func (e *engine) UnrelateEdge(from values.Ref, relation string, to values.Ref, actorID string) (values.Map, error) {
	relation = strings.TrimSpace(relation)
	if from.IsZero() || to.IsZero() || relation == "" {
		return nil, errors.New("from, relation, and to are required")
	}
	from, to = e.canonical(from), e.canonical(to)
	actor := actorOf(actorID, e.actor)
	cs, err := e.store.Unrelate(coreRef(from), relation, coreRef(to), actor)
	if err != nil {
		return nil, err
	}
	e.recordOwnWrite(cs)
	e.entities.Delete(from)
	e.entities.Delete(to)
	e.invalidateWithDerived([]values.Ref{from, to}, []string{from.Kind, to.Kind}, []values.DepKey{
		values.RelationDep(from, relation), values.RelationDep(to, relation),
	})
	return values.Map{"removed": true, "changeSet": cs}, nil
}

func (e *engine) RelatedEdges(ref values.Ref, relation, direction string) (values.Map, error) {
	if ref.IsZero() {
		return nil, errors.New("kind and id are required")
	}
	ref = e.canonical(ref)
	dir := data.Both
	switch strings.ToLower(strings.TrimSpace(direction)) {
	case "", data.DirectionBoth:
	case data.DirectionOutgoing, "out":
		dir = data.Outgoing
	case data.DirectionIncoming, "in":
		dir = data.Incoming
	default:
		return nil, fmt.Errorf("direction %q is not one of outgoing (out), incoming (in), both", direction)
	}
	rels, err := e.store.Related(coreRef(ref), relation, dir)
	if err != nil {
		return nil, err
	}
	recs, err := e.store.RelatedRecords(coreRef(ref), relation, dir)
	if err != nil {
		return nil, err
	}
	if rels == nil {
		rels = []data.Relation{}
	}
	if recs == nil {
		recs = []data.Record{}
	}
	return values.Map{"relations": rels, "records": recs}, nil
}

func (e *engine) UndoChangeSet(changeSet int64, to bool, onLater, actorID string) ([]data.UndoResult, error) {
	if changeSet <= 0 {
		return nil, errors.New("changeSet is required")
	}
	actor := actorOf(actorID, e.actor)
	var (
		results []data.UndoResult
		err     error
	)
	if to {
		results, err = e.store.UndoTo(changeSet, actor, onLater)
	} else {
		var r data.UndoResult
		r, err = e.store.UndoChangeSetWith(changeSet, actor, onLater)
		results = []data.UndoResult{r}
	}
	if err != nil {
		return nil, err
	}
	e.invalidateAllFromUndo(results)
	return results, nil
}

func (e *engine) invalidateAllFromUndo(results []data.UndoResult) {
	refSet := map[values.Ref]struct{}{}
	kindSet := map[string]struct{}{}
	relSet := map[values.DepKey]struct{}{}
	for _, r := range results {
		if r.ChangeSet != nil {
			e.recordOwnWrite(r.ChangeSet)
			collectChangeSetEffects(*r.ChangeSet, refSet, kindSet, relSet)
		}
	}
	for ref := range refSet {
		e.entities.Delete(ref)
	}
	if len(refSet) > 0 || len(kindSet) > 0 || len(relSet) > 0 {
		refs, kinds, rels := sortedDeltaSlices(refSet, kindSet, relSet)
		e.invalidateWithDerived(refs, kinds, rels)
	}
}

func (e *engine) ApplyPropOp(ref values.Ref, op, prop string, value any, vals []any, dir int, actorID string) (values.Map, error) {
	if ref.IsZero() {
		return nil, errors.New("kind and id are required")
	}
	ref = e.canonical(ref)
	actor := actorOf(actorID, e.actor)
	propOp := data.PropOp{
		Op: op, Prop: strings.TrimSpace(prop), Value: storedValue(value, false),
		Values: vals, Dir: dir, Action: "record.prop." + op,
	}
	cs, changes, err := e.store.ApplyPropOp([]core.Ref{coreRef(ref)}, propOp, actor)
	if err != nil {
		return nil, err
	}
	e.recordOwnWrite(cs)
	targetRef := ref
	if len(changes) > 0 {
		targetRef = valueRef(changes[0].Ref)
	}
	e.entities.Delete(ref)
	e.entities.Delete(targetRef)
	e.invalidateWithDerived([]values.Ref{ref, targetRef}, []string{ref.Kind, targetRef.Kind}, nil)
	rec, err := e.store.GetCurrent(coreRef(targetRef))
	if err != nil {
		return nil, fmt.Errorf("read back: %w", err)
	}
	return values.Map{"record": rec, "changes": changes, "changeSet": cs}, nil
}

func (e *engine) SearchRecords(args values.Args) (values.Map, error) {
	q := strings.TrimSpace(args.String("q", ""))
	saved := strings.TrimSpace(args.String("saved", ""))
	if q != "" || saved != "" {
		return e.searchQueryText(args, q, saved)
	}
	var parent *core.Ref
	if ref, ok := args.Ref("parent"); ok {
		cr := coreRef(ref)
		parent = &cr
	}
	sortField := cmp.Or(args.String("sort", ""), args.String("sortBy", ""))
	sortDesc := args.Bool("sortDesc", false) || args.Bool("desc", false)
	res, err := e.store.QueryCurrent(data.Query{
		Kind:            args.String("kind", ""),
		Parent:          parent,
		ParentField:     args.String("parentField", ""),
		Roots:           args.Bool("roots", false),
		Query:           args.String("query", ""),
		FilterField:     args.String("filterField", ""),
		MatchMode:       data.MatchMode(args.String("matchMode", "")),
		IncludeArchived: args.Bool("includeArchived", false),
		StarredOnly:     args.Bool("starredOnly", false),
		PinnedOnly:      args.Bool("pinnedOnly", false),
		MarkedOnly:      args.Bool("markedOnly", false),
		Tag:             args.String("tag", ""),
		SortField:       sortField,
		SortDesc:        sortDesc,
		Limit:           args.Int("limit", 0),
		Offset:          args.Int("offset", 0),
	})
	if err != nil {
		return nil, err
	}
	if res.Items == nil {
		res.Items = []data.Record{}
	}
	return values.Map{"items": res.Items, "total": res.Total, "filterErr": res.FilterErr}, nil
}

func (e *engine) searchQueryText(args values.Args, q, saved string) (values.Map, error) {
	words := []string{q}
	var opt data.SearchOptions
	if saved != "" {
		refs, err := data.ParseRefs(saved)
		if err != nil || len(refs) != 1 {
			return nil, fmt.Errorf("saved %q: write one record as kind:id", saved)
		}
		text, savedOpt, ok := e.store.SavedSearch(refs[0])
		if !ok {
			return nil, fmt.Errorf("saved %s: no saved query there", saved)
		}
		words, opt = []string{text, q}, savedOpt
	}
	pf := cmp.Or(args.String("parentField", ""), "parent")
	queryText := args.String("query", "")
	filterField := args.String("filterField", "")
	for _, c := range []struct {
		on bool
		s  string
	}{
		{args.Bool("starredOnly", false), data.EqClause(data.ColStarStatus, data.StarStarred)},
		{args.Bool("pinnedOnly", false), data.EqClause(data.ColPinStatus, data.PinPinned)},
		{args.Bool("markedOnly", false), data.EqClause(data.ColMarkStatus, data.MarkMarked)},
		{args.String("tag", "") != "", data.InClause(data.RelTag, args.String("tag", ""))},
		{args.Bool("roots", false), data.EmptyClause(pf)},
		{queryText != "" && filterField != "", "@field:" + filterField},
		{queryText != "", queryText},
	} {
		if c.on {
			words = append(words, c.s)
		}
	}
	if ref, ok := args.Ref("parent"); ok {
		words = append(words, data.EqClause(pf, data.RefText(coreRef(ref))))
	}
	if sortField := cmp.Or(args.String("sort", ""), args.String("sortBy", "")); sortField != "" {
		prefix := ""
		if args.Bool("sortDesc", false) || args.Bool("desc", false) {
			prefix = "-"
		}
		words = append(words, "@sort:"+prefix+sortField)
	}
	if mode := strings.TrimSpace(args.String("matchMode", "")); mode != "" && mode != "substring" {
		words = append(words, "@mode:"+mode)
	}
	spec := e.store.ParseSearch(strings.Join(words, " "))
	opt.IncludeArchived = opt.IncludeArchived || args.Bool("includeArchived", false)
	opt.Limit = -1
	if kind := args.String("kind", ""); kind != "" {
		opt.Kinds = []string{kind}
	}
	if proj := args.String("project", ""); proj != "" {
		opt.Project = e.store.RootProjectID(strings.TrimPrefix(proj, data.KindTask+":"))
	}
	res, err := e.store.Search(spec, opt)
	if err != nil {
		return nil, err
	}
	hits := res.Hits
	if offset := args.Int("offset", 0); offset > 0 {
		hits = hits[min(offset, len(hits)):]
	}
	if limit := args.Int("limit", 0); limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	items := make([]data.Record, len(hits))
	for i, h := range hits {
		items[i] = h.Record
	}
	if hits == nil {
		hits = []data.SearchHit{}
	}
	return values.Map{"items": items, "total": res.Total, "filterErr": res.TextErr, "hits": hits}, nil
}

func (e *engine) QueryAgentQueue(filter data.AgentQueueFilter) ([]data.AgentQueueItem, error) {
	items, err := e.store.QueryAgentQueue(filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []data.AgentQueueItem{}
	}
	return items, nil
}

func (e *engine) ResolveProjectCwd(taskID string) string {
	taskID = strings.TrimSpace(strings.TrimPrefix(taskID, data.KindTask+":"))
	if taskID == "" {
		return ""
	}
	for _, id := range []string{taskID, e.store.RootProjectID(taskID)} {
		if id == "" {
			continue
		}
		rec, err := e.store.Get(core.Ref{Kind: data.KindTask, ID: id})
		if err != nil || rec == nil {
			continue
		}
		if dir := strings.TrimSpace(rec.Text("defaultDir")); dir != "" {
			return dir
		}
		if rels, err := e.store.Related(rec.Ref(), data.RelDirectory, data.Outgoing); err == nil {
			for _, rel := range rels {
				if dir := strings.TrimSpace(rel.To.ID); dir != "" {
					return dir
				}
			}
		}
	}
	return ""
}

func (e *engine) RefinerHandoff(project string, sources []string) (string, string, int, error) {
	project = strings.TrimSpace(strings.TrimPrefix(project, data.KindTask+":"))
	if project == "" && len(sources) > 0 {
		if first := strings.TrimSpace(strings.TrimPrefix(sources[0], data.KindTask+":")); first != "" {
			project = e.store.RootTaskID(first)
		}
	}
	refs := make([]core.Ref, 0, len(sources))
	for _, id := range sources {
		id = strings.TrimSpace(strings.TrimPrefix(id, data.KindTask+":"))
		if id != "" {
			refs = append(refs, core.Ref{Kind: data.KindTask, ID: id})
		}
	}
	body, count, err := e.store.RefinerHandoff(project, refs)
	return project, body, count, err
}

func (e *engine) RefinerPropose(req data.RefineProposalRequest, pane string, autoAccept, foldOriginals bool, actorID string) (any, error) {
	actor := actorOf(actorID, e.actor)
	opts := data.LineageOptions{Fold: foldOriginals, Pane: pane}
	out, err := data.ProposeRefinementWith(e.store, req.Input(), autoAccept, actor, opts)
	if err == nil {
		e.invalidateRefinerWrites()
	}
	return out, err
}

func (e *engine) RefinerAction(op string, sources, items []string, queueName string, foldOriginals bool, actorID string) (any, error) {
	actor := actorOf(actorID, e.actor)
	toRefs := func(ids []string) []core.Ref {
		out := make([]core.Ref, 0, len(ids))
		for _, id := range ids {
			id = strings.TrimSpace(strings.TrimPrefix(id, data.KindTask+":"))
			if id != "" {
				out = append(out, core.Ref{Kind: data.KindTask, ID: id})
			}
		}
		return out
	}
	var (
		out any
		err error
	)
	switch op {
	case "approve":
		out, err = e.store.RefinerApprove(toRefs(items), foldOriginals, actor)
	case "approve_queue":
		out, err = e.store.RefinerApproveQueue(toRefs(items), queueName, foldOriginals, actor)
	case "leave_raw":
		out, err = e.store.RefinerLeaveRawItems(toRefs(sources), actor)
	case "deny":
		out, err = e.store.RefinerDeny(toRefs(items), actor)
	default:
		return nil, fmt.Errorf("unknown refiner op %q", op)
	}
	if err == nil {
		e.invalidateRefinerWrites()
	}
	return out, err
}

func (e *engine) invalidateRefinerWrites() {
	if latest, err := e.store.LatestChangeSetNumber(); err == nil && latest > 0 {
		e.SyncLocalWrites()
	}
}

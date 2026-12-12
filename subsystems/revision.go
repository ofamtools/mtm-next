package subsystems

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// revisionReader reads stored records as they were at one change set. It
// keeps no copy of the store: a read takes today's rows and reverses the
// changes logged since, so its cost follows those changes.
type revisionReader struct {
	store *data.Store
	live  values.GraphReader
	rev   int64

	mu      sync.Mutex
	reached int64 // the newest change set overlay reverses
	overlay recordOverlay
}

var _ values.GraphReader = (*revisionReader)(nil)

func newRevisionReader(store *data.Store, live values.GraphReader, rev int64) *revisionReader {
	return &revisionReader{store: store, live: live, rev: rev, reached: rev, overlay: recordOverlay{base: live}}
}

// errRevisionMoving reports that writes kept landing while the past was read.
var errRevisionMoving = errors.New("the store kept changing while an earlier revision was read; try again")

// readRevision runs read over the reversed changes, and again when a write
// lands between the two. It answers only when nothing was written meanwhile.
func readRevision[T any](r *revisionReader, read func(recordOverlay) (T, error)) (T, error) {
	var none T
	for range 4 {
		overlay, reached, err := r.current()
		if err != nil {
			return none, err
		}
		out, err := read(overlay)
		latest, revErr := r.store.LatestChangeSetNumber()
		if revErr != nil {
			return none, revErr
		}
		if latest == reached {
			return out, err
		}
	}
	return none, errRevisionMoving
}

func (r *revisionReader) current() (recordOverlay, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	latest, err := r.store.LatestChangeSetNumber()
	if err != nil || latest == r.reached {
		return r.overlay, r.reached, err
	}
	overlay, reached, err := r.reverse()
	if err == nil {
		r.overlay, r.reached = overlay, reached
	}
	return overlay, reached, err
}

func (r *revisionReader) Load(ref values.Ref) (values.Record, error) {
	return readRevision(r, func(o recordOverlay) (values.Record, error) { return o.load(ref, r) })
}

func (r *revisionReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return readRevision(r, func(o recordOverlay) (values.RecordSet, error) { return o.query(spec, r) })
}

func (r *revisionReader) Related(from values.Ref, hop string) ([]values.Record, error) {
	return readRevision(r, func(o recordOverlay) ([]values.Record, error) { return o.related(from, hop, r) })
}

func (r *revisionReader) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	return readRevision(r, func(o recordOverlay) ([]values.RelativeRelation, error) { return o.relations(ref) })
}

func (r *revisionReader) Schema(kind string) (values.Schema, bool) { return r.live.Schema(kind) }
func (r *revisionReader) SchemaKinds() []string                    { return schemaKinds(r.live) }

// Rev is the captured change set: it never moves.
func (r *revisionReader) Rev() int64 { return r.rev }

// pastRecord is one stored record while its later changes are taken back.
type pastRecord struct {
	stored   *data.Record   // nil while the record does not exist
	statuses map[string]any // universal properties the log restored
	first    data.ChangeSet // the earliest reversed change set
}

// reverse takes back every change logged after rev, newest first.
func (r *revisionReader) reverse() (recordOverlay, int64, error) {
	sets, err := r.store.ChangeSetsSince(r.rev)
	overlay := recordOverlay{base: r.live, rows: map[values.Ref]*values.Record{}, edges: map[overlayEdge]*edgeDetail{}}
	if err != nil || len(sets) == 0 {
		return overlay, r.rev, err
	}
	past := map[values.Ref]*pastRecord{}
	touch := func(ref values.Ref, set data.ChangeSet) *pastRecord {
		rec, seen := past[ref]
		if !seen {
			rec = &pastRecord{statuses: map[string]any{}}
			if stored, err := r.store.GetCurrent(data.Record{Kind: ref.Kind, ID: ref.ID}.Ref()); err == nil {
				copied := *stored
				copied.Fields, copied.Local = maps.Clone(stored.Fields), maps.Clone(stored.Local)
				rec.stored = &copied
			}
			past[ref] = rec
		}
		rec.first = set
		return rec
	}
	for _, set := range slices.Backward(sets) {
		for _, change := range slices.Backward(set.Changes) {
			if change.Op == data.OpRelate || change.Op == data.OpUnrelate {
				if relation, ok := r.reverseRelation(overlay, change); ok && relation.From == data.WorkspaceRef {
					for _, status := range data.WorkspaceStatuses {
						if status.Rel == relation.Kind {
							touch(values.Ref(relation.To), set).statuses[status.Field] = map[bool]string{true: status.On, false: status.Off}[change.Op == data.OpUnrelate]
						}
					}
				}
				continue
			}
			touch(values.Ref(change.Ref), set).reverse(change)
		}
	}
	for ref, rec := range past {
		row, err := r.project(rec)
		if err != nil {
			return overlay, r.rev, err
		}
		overlay.rows[ref] = row
	}
	return overlay, sets[len(sets)-1].Number, nil
}

// reverseRelation undoes a relate or unrelate in the overlay's edges.
func (r *revisionReader) reverseRelation(overlay recordOverlay, change data.FieldChange) (data.Relation, bool) {
	held := change.Old
	if change.Op == data.OpRelate {
		held = change.New
	}
	relation, ok := storedAs[data.Relation](held)
	if !ok {
		return relation, false
	}
	key := overlayEdge{from: values.Ref(relation.From), to: values.Ref(relation.To), kind: relation.Kind}
	overlay.edges[key] = nil
	if change.Op == data.OpUnrelate {
		overlay.edges[key] = &edgeDetail{position: relation.Position, meta: relation.Meta}
	}
	return relation, true
}

// reverse takes back one change of the record.
func (p *pastRecord) reverse(change data.FieldChange) {
	switch change.Op {
	case data.OpCreate:
		p.stored = nil
		clear(p.statuses)
		return
	case data.OpDelete:
		if old, ok := storedAs[data.Record](change.Old); ok {
			p.stored = &old
		}
		return
	}
	if p.stored == nil {
		return
	}
	if change.Op == data.OpStatus {
		p.statuses[change.Field] = ""
		if change.HadOld {
			p.statuses[change.Field] = change.Old
		}
		if change.Field == data.ColArchiveStatus && change.Old != data.ArchiveArchived {
			p.statuses[data.ColArchivedAt] = ""
		}
		return
	}
	layer := &p.stored.Fields
	if change.Op == data.OpLocal {
		layer = &p.stored.Local
	}
	if *layer == nil {
		*layer = map[string]any{}
	}
	switch entry, whole := change.Old.(map[string]any); {
	case change.Field == "" && whole: // a source entry written as one value
		*layer = maps.Clone(entry)
	case change.HadOld:
		(*layer)[change.Field] = change.Old
	default:
		delete(*layer, change.Field)
	}
}

// project presents a past record with the property names and values the
// records subsystem gives a current one.
func (r *revisionReader) project(past *pastRecord) (*values.Record, error) {
	if past.stored == nil {
		return nil, nil
	}
	current := *past.stored
	if err := r.restamp(&current, past.first.CreatedAt); err != nil {
		return nil, err
	}
	statuses, err := r.store.WorkspaceStatusValues(current.Ref())
	if err != nil {
		return nil, err
	}
	universal := data.UniversalValues(current, statuses)
	maps.Copy(universal, past.statuses)
	raw := values.Map{}
	for name, value := range current.MergedFields() {
		if target, ok := data.AsRef(value); ok {
			if held, isMap := value.(map[string]any); !isMap || len(held) == 2 {
				value = values.Ref(target)
			}
		}
		raw[name] = value
	}
	for name, value := range universal {
		if _, own := raw[name]; own {
			name = "*." + name
		}
		raw[name] = value
	}
	schema, _ := r.live.Schema(current.Kind)
	out := values.NewRecord(values.Ref(current.Ref()), schema, raw, r, nil)
	return &out, nil
}

// restamp gives rec the revision and update time its history says it had.
// The log holds neither: a write of the record stamps both, and a relation
// to it stamps the time. A time stamped because a descendant changed is in
// no history of this record, so it reads as the last stamp that is.
func (r *revisionReader) restamp(rec *data.Record, later time.Time) error {
	ref := rec.Ref()
	numbered, timed := rec.ChangeSetNumber <= r.rev, rec.UpdatedAt.Before(later)
	for limit := 16; !numbered || !timed; limit *= 4 {
		history, err := r.store.History(&ref, limit)
		if err != nil {
			return err
		}
		for _, set := range history {
			if set.Number > r.rev {
				continue
			}
			written, moved := stamps(set, *rec)
			if written && !numbered {
				rec.ChangeSetNumber, numbered = set.Number, true
			}
			if moved && !timed {
				rec.UpdatedAt, timed = set.CreatedAt, true
			}
		}
		if len(history) < limit {
			break
		}
	}
	return nil
}

// stamps reports whether set wrote rec, and whether it moved its update time.
func stamps(set data.ChangeSet, rec data.Record) (written, moved bool) {
	for _, change := range set.Changes {
		switch change.Op {
		case data.OpRelate, data.OpUnrelate:
			moved = moved || change.Ref != data.WorkspaceRef
		case data.OpStatus, data.OpLocal:
			written = written || change.Ref == rec.Ref()
		default:
			written, moved = written || change.Ref == rec.Ref(), moved || change.Ref == rec.Ref()
		}
	}
	return written, moved
}

// storedAs reads a logged value, which holds plain JSON once it was stored.
func storedAs[T any](value any) (T, bool) {
	var out T
	body, err := json.Marshal(value)
	if err != nil || json.Unmarshal(body, &out) != nil {
		return out, false
	}
	return out, true
}

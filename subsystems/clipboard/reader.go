package clipboard

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

var (
	_ values.GraphReader  = (*engine)(nil)
	_ values.RecordWriter = (*engine)(nil)
)

func (e *engine) record(name string, stored row) values.Record {
	schema, _ := e.Schema(Kind)
	stored.fields["refCount"] = len(stored.refs)
	return values.NewRecord(values.Ref{Kind: Kind, ID: name}, schema, stored.fields, e, e)
}

// Schema returns the register noun's schema.
func (e *engine) Schema(kind string) (values.Schema, bool) {
	if kind != Kind || e.schema == nil {
		return values.Schema{Kind: kind}, kind == Kind
	}
	return e.schema(kind)
}

// Rev grows with every register change.
func (e *engine) Rev() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.rev
}

// Load returns the register ref names.
func (e *engine) Load(ref values.Ref) (values.Record, error) {
	stored, ok := e.row(ref.ID)
	if ref.Kind != Kind || !ok {
		return values.Record{}, fmt.Errorf("clipboard: %s: not found", ref)
	}
	return e.record(ref.ID, stored), nil
}

// Query lists the registers spec selects, in name order.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if spec.Kind != Kind {
		return values.RecordSet{}, fmt.Errorf("clipboard: query %q: not a %s", spec.Kind, Kind)
	}
	e.mu.RLock()
	names := slices.Sorted(maps.Keys(e.rows))
	e.mu.RUnlock()
	rows := make([]values.Record, 0, len(names))
	for _, name := range names {
		if stored, ok := e.row(name); ok {
			rows = append(rows, e.record(name, stored))
		}
	}
	return spec.SelectRecords(rows, e), nil
}

// Relations lists the records register ref holds.
func (e *engine) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	stored, _ := e.row(ref.ID)
	edges := make([]values.RelativeRelation, 0, len(stored.refs))
	for _, held := range stored.refs {
		edges = append(edges, values.RelativeRelation{Kind: holds, Direction: "outgoing", Target: held})
	}
	return edges, nil
}

// Related is empty: a register's records live in other stores, and are named
// by its relations.
func (e *engine) Related(values.Ref, string) ([]values.Record, error) { return nil, nil }

func (e *engine) edit(ref values.Ref, change func(*row)) (values.SaveResult, error) {
	e.mu.Lock()
	stored, ok := e.rows[ref.ID]
	if ref.Kind != Kind || !ok {
		e.mu.Unlock()
		return values.SaveResult{}, fmt.Errorf("clipboard: %s: not found", ref)
	}
	next := row{fields: maps.Clone(stored.fields), refs: slices.Clone(stored.refs)}
	change(&next)
	e.rows[ref.ID] = next
	e.rev++
	rev := e.rev
	e.mu.Unlock()
	saved, _ := e.row(ref.ID)
	return values.NewSaveResult(e.record(ref.ID, saved), rev, nil), nil
}

// Patch sets properties of a register. A new value replaces what the register
// held, so it no longer stands for the records of the old one.
func (e *engine) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	return e.edit(ref, func(r *row) {
		if text, ok := fields["value"].(string); ok && text != r.value().Text() {
			r.refs = nil
			maps.Copy(r.fields, rowOf(ref.ID, NewValue(ValueSpec{Text: text})).fields)
		}
		maps.Copy(r.fields, fields)
	})
}

// Relate adds to to the records a register holds.
func (e *engine) Relate(_ string, from, to values.Ref) (values.SaveResult, error) {
	return e.edit(from, func(r *row) {
		if !slices.Contains(r.refs, to) {
			r.refs = append(r.refs, to)
		}
	})
}

// Unrelate takes to out of the records a register holds.
func (e *engine) Unrelate(_ string, from, to values.Ref) (values.SaveResult, error) {
	return e.edit(from, func(r *row) {
		r.refs = slices.DeleteFunc(r.refs, func(ref values.Ref) bool { return ref == to })
	})
}

// Archive marks a register archived.
func (e *engine) Archive(ref values.Ref) (values.SaveResult, error) {
	return e.Patch(ref, values.Map{"archiveStatus": "archived"})
}

// Restore makes an archived register active again.
func (e *engine) Restore(ref values.Ref) (values.SaveResult, error) {
	return e.Patch(ref, values.Map{"archiveStatus": "active"})
}

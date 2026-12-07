package ui

import (
	"fmt"
	"reflect"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// Runtime is a live GraphReader/RecordWriter peer over mounted engine values.
// It shares schemas and record mutation contracts with every other peer.
type Runtime struct {
	screen   values.Screen
	reader   values.GraphReader
	rev      int64
	subjects []values.RuntimeSubject
	index    map[values.Ref]values.RuntimeSubject
	contents map[values.Ref]any
}

func NewRuntime(reader values.GraphReader) *Runtime { return &Runtime{reader: reader} }
func (r *Runtime) Sync(screen values.Screen) {
	subjects := screen.RuntimeSubjects()
	contents := make(map[values.Ref]any, len(subjects))
	index := make(map[values.Ref]values.RuntimeSubject, len(subjects))
	for _, subject := range subjects {
		contents[subject.Ref()] = subject.RevisionValue()
		index[subject.Ref()] = subject
	}
	if !reflect.DeepEqual(r.contents, contents) {
		r.rev++
	}
	r.screen, r.subjects, r.index, r.contents = screen, subjects, index, contents
}
func (r *Runtime) Screen() values.Screen                    { return r.screen }
func (r *Runtime) Rev() int64                               { return r.rev }
func (r *Runtime) Schema(kind string) (values.Schema, bool) { return r.reader.Schema(kind) }
func (r *Runtime) subject(ref values.Ref) (values.RuntimeSubject, bool) {
	s, ok := r.index[ref]
	return s, ok
}
func (r *Runtime) Handles(ref values.Ref) bool { _, ok := r.subject(ref); return ok }
func (r *Runtime) Load(ref values.Ref) (values.Record, error) {
	subject, ok := r.subject(ref)
	if !ok {
		return values.Record{}, fmt.Errorf("runtime subject %s is not mounted", ref)
	}
	schema, _ := r.Schema(ref.Kind)
	return subject.Record(schema, r.reader, r), nil
}
func (r *Runtime) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var rows []values.Record
	for _, subject := range r.subjects {
		if spec.Kind == "" || subject.Ref().Kind == spec.Kind {
			rec, err := r.Load(subject.Ref())
			if err != nil {
				return values.RecordSet{}, err
			}
			rows = append(rows, rec)
		}
	}
	return spec.SelectRecords(rows, r), nil
}
func (r *Runtime) Related(from values.Ref, kind string) ([]values.Record, error) {
	rec, err := r.Load(from)
	if err != nil {
		return nil, err
	}
	var out []values.Record
	for _, f := range rec.Fields() {
		if ref, ok := f.AsRef(); ok && (kind == "" || ref.Kind == kind) {
			target, err := r.reader.Load(ref)
			if err != nil {
				return nil, err
			}
			out = append(out, target)
		}
	}
	return out, nil
}
func (r *Runtime) Patch(ref values.Ref, patch values.Map) (values.SaveResult, error) {
	subject, ok := r.subject(ref)
	if !ok {
		return values.SaveResult{}, fmt.Errorf("runtime subject %s is not mounted", ref)
	}
	patch = values.CopyJSONMap(patch)
	apply := func(screen values.Screen) values.Screen { return subject.Apply(screen, patch) }
	r.Sync(apply(r.screen))
	r.rev++
	next := ref
	if id, ok := patch["id"].(string); ok {
		next.ID = id
	}
	if kind, ok := patch["recordKind"].(string); ok {
		next.Kind = kind
	}
	rec, err := r.Load(next)
	if err != nil {
		return values.SaveResult{}, err
	}
	fields := make([]string, 0, len(patch))
	for name := range patch {
		fields = append(fields, name)
	}
	slices.Sort(fields)
	return values.NewSaveResult(rec, r.rev, fields).WithScreenChange(apply), nil
}
func (r *Runtime) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return r.Patch(from, values.Map{kind: to})
}
func (r *Runtime) Unrelate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return r.Patch(from, values.Map{kind: nil})
}
func (r *Runtime) Archive(ref values.Ref) (values.SaveResult, error) {
	return r.Patch(ref, values.Map{"archiveStatus": "archived"})
}
func (r *Runtime) Restore(ref values.Ref) (values.SaveResult, error) {
	return r.Patch(ref, values.Map{"archiveStatus": "active"})
}

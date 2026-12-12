package ui

import (
	"fmt"
	"reflect"
	"slices"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
)

// Runtime is a live GraphReader/RecordWriter peer over mounted engine values.
// It shares schemas and record mutation contracts with every other peer.
type Runtime struct {
	mu            sync.RWMutex
	screen        values.Screen
	reader        values.GraphReader
	rev           int64
	projectionRev uint64
	subjects      []values.RuntimeSubject
	index         map[values.Ref]values.RuntimeSubject
}

func NewRuntime(reader values.GraphReader) *Runtime { return &Runtime{reader: reader} }

func (r *Runtime) Sync(screen values.Screen) {
	subjects := screen.RuntimeSubjects()
	r.mu.Lock()
	defer r.mu.Unlock()
	index := make(map[values.Ref]values.RuntimeSubject, len(subjects))
	changed := len(subjects) != len(r.subjects)
	for _, subject := range subjects {
		ref := subject.Ref()
		index[ref] = subject
		if !changed {
			prior, ok := r.index[ref]
			changed = !ok || !reflect.DeepEqual(subject.RevisionValue(), prior.RevisionValue())
		}
	}
	// Observed changes refresh resolved projections without publishing a
	// store mutation or asking the live page loader to reload its sources.
	if changed {
		r.projectionRev++
	}
	r.screen, r.subjects, r.index = screen, subjects, index
}

func (r *Runtime) projectionRevision() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.projectionRev
}

func (r *Runtime) Screen() values.Screen {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.screen
}

func (r *Runtime) Rev() int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.rev
}

func (r *Runtime) Schema(kind string) (values.Schema, bool) { return r.reader.Schema(kind) }

func (r *Runtime) subject(ref values.Ref) (values.RuntimeSubject, bool) {
	r.mu.RLock()
	s, ok := r.index[ref]
	r.mu.RUnlock()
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
	r.mu.RLock()
	subjects := slices.Clone(r.subjects)
	r.mu.RUnlock()
	var rows []values.Record
	for _, subject := range subjects {
		if spec.Kind == "" || subject.Ref().Kind == spec.Kind {
			schema, _ := r.Schema(subject.Ref().Kind)
			rows = append(rows, subject.Record(schema, r.reader, r))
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
	r.mu.Lock()
	nextScreen := apply(r.screen)
	subjects := nextScreen.RuntimeSubjects()
	index := make(map[values.Ref]values.RuntimeSubject, len(subjects))
	for _, s := range subjects {
		index[s.Ref()] = s
	}
	r.screen, r.subjects, r.index = nextScreen, subjects, index
	r.rev++
	r.projectionRev++
	rev := r.rev
	r.mu.Unlock()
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
	return values.NewSaveResult(rec, rev, fields).WithScreenChange(apply), nil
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

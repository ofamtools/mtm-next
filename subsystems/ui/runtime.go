package ui

import (
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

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
	dirty         bool
	reads         atomic.Uint64
	syncs         atomic.Uint64
}

func NewRuntime(reader values.GraphReader) *Runtime { return &Runtime{reader: reader} }

// Sync records the latest Screen snapshot in O(1) and defers materializing
// RuntimeSubjects until a caller inspects or mutates runtime state.
func (r *Runtime) Sync(screen values.Screen) {
	r.mu.Lock()
	r.screen = screen
	r.dirty = true
	r.mu.Unlock()
}

func (r *Runtime) ensureSynced() {
	r.mu.RLock()
	dirty := r.dirty
	r.mu.RUnlock()
	if !dirty {
		return
	}
	r.mu.Lock()
	r.syncLocked()
	r.mu.Unlock()
}

func (r *Runtime) syncLocked() {
	if !r.dirty {
		return
	}
	subjects := r.screen.RuntimeSubjects()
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
	r.subjects, r.index, r.dirty = subjects, index, false
	r.syncs.Add(1)
}

// SyncCount reports how many times Runtime materialized subjects from Screen.
func (r *Runtime) SyncCount() uint64 { return r.syncs.Load() }

func (r *Runtime) readCount() uint64 { return r.reads.Load() }

func (r *Runtime) projectionRevision() uint64 {
	r.ensureSynced()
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
	r.ensureSynced()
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
	r.reads.Add(1)
	schema, _ := r.Schema(ref.Kind)
	return subject.Record(schema, r.reader, r), nil
}

func isRuntimeSubjectKind(kind string) bool {
	switch kind {
	case "", "screen", "app", "ui.page", "region", "text", "layer":
		return true
	}
	return false
}

func (r *Runtime) Query(spec values.QuerySpec) (values.RecordSet, error) {
	r.mu.RLock()
	hasKind := r.screen.HasRuntimeKind(spec.Kind)
	r.mu.RUnlock()
	if !hasKind {
		return values.NewRecordSet(nil, r), nil
	}
	r.ensureSynced()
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
	if len(rows) > 0 || isRuntimeSubjectKind(spec.Kind) {
		r.reads.Add(1)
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
	patch = values.CopyJSONMap(patch)
	r.mu.Lock()
	r.syncLocked()
	subject, ok := r.index[ref]
	if !ok {
		r.mu.Unlock()
		return values.SaveResult{}, fmt.Errorf("runtime subject %s is not mounted", ref)
	}
	apply := func(screen values.Screen) values.Screen { return subject.Apply(screen, patch) }
	nextScreen := apply(r.screen)
	subjects := nextScreen.RuntimeSubjects()
	index := make(map[values.Ref]values.RuntimeSubject, len(subjects))
	for _, s := range subjects {
		index[s.Ref()] = s
	}
	r.screen, r.subjects, r.index, r.dirty = nextScreen, subjects, index, false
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

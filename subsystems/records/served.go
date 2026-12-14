package records

import (
	"fmt"
	"slices"
	"sync"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

// A source is a reader that answers nouns of its own (files on disk, tools
// found on this machine). Serve presents its records as records of the store:
// what the source answers are their fields, and everything put on one (a
// relation, a tag, a status, an edit, a property of its own) is kept by the
// store, on a shadow the first such write makes in its own change set.

// canonicalSource is a source that reads one record under several spellings of
// its ID (a relative and an absolute path) and names the one it keeps.
type canonicalSource interface {
	Canonical(ref values.Ref) values.Ref
}

// servedSources are the sources of one store, by the kind they answer. Every
// copy of an engine shares them.
type servedSources struct {
	mu     sync.RWMutex
	byKind map[string]values.GraphReader
	store  *data.Store
}

var (
	_ data.ExternalReader     = (*servedSources)(nil)
	_ data.ExternalRawReader  = (*servedSources)(nil)
	_ data.ExternalKindReader = (*servedSources)(nil)
)

func newServedSources() *servedSources {
	return &servedSources{byKind: map[string]values.GraphReader{}}
}

func (s *servedSources) source(kind string) values.GraphReader {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.byKind[kind]
}

func (s *servedSources) kinds() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.byKind))
	for kind := range s.byKind {
		out = append(out, kind)
	}
	slices.Sort(out)
	return out
}

// ServesKind reports whether a source answers kind.
func (s *servedSources) ServesKind(kind string) bool { return s.source(kind) != nil }

// ExternalRecords lists bounded sources that can answer a complete noun.
// Other sources retain their existing point and paged query behavior.
func (s *servedSources) ExternalRecords(kind string, keep func(data.Record) bool) ([]data.Record, bool) {
	s.mu.RLock()
	source, store := s.byKind[kind], s.store
	s.mu.RUnlock()
	bounded, ok := source.(interface{ ListsExternalRecords() bool })
	if !ok || !bounded.ListsExternalRecords() || store == nil {
		return nil, false
	}
	set, err := source.Query(values.QuerySpec{Kind: kind, IncludeArchived: true})
	if err != nil {
		return nil, false
	}
	rows := make([]data.Record, 0, set.Len())
	for _, rec := range set.Items() {
		row := servedRecord(rec)
		if keep == nil || keep(row) {
			rows = append(rows, row)
		}
	}
	rows, err = store.WithShadows(rows)
	return rows, err == nil
}

// ExternalRaw is the record a source holds under exactly this ID.
func (s *servedSources) ExternalRaw(kind, id string) (data.Record, bool) {
	source := s.source(kind)
	if source == nil {
		return data.Record{}, false
	}
	rec, err := source.Load(values.Ref{Kind: kind, ID: id})
	if err != nil || rec.Ref().ID != id {
		return data.Record{}, false
	}
	return servedRecord(rec), true
}

// servedRecord is rec as the store reads a served record: its fields, without
// the universal properties, which the store keeps.
func servedRecord(rec values.Record) data.Record {
	fields := map[string]any{}
	for name, value := range rec.Raw() {
		if !data.IsUniversalField(name) {
			fields[name] = storedValue(value, false)
		}
	}
	return data.Record{Kind: rec.Kind(), ID: rec.Ref().ID, Fields: fields}
}

// Serve answers kinds from source, laid over with what the store keeps of them.
func (r *Records) Serve(source values.GraphReader, kinds ...string) { r.engine.serve(source, kinds) }

func (e *engine) serve(source values.GraphReader, kinds []string) {
	e.served.mu.Lock()
	e.served.store = e.store
	for _, kind := range kinds {
		e.served.byKind[kind] = source
	}
	e.served.mu.Unlock()
	e.store.SetExternalReader(e.served)
	for _, kind := range kinds {
		e.entities.DeleteKind(kind)
	}
}

// canonical is ref under the ID its source keeps the record by.
func (e *engine) canonical(ref values.Ref) values.Ref {
	if source, ok := e.served.source(ref.Kind).(canonicalSource); ok {
		return source.Canonical(ref)
	}
	return ref
}

// current is rec, just written, as its readers see it: a shadow holds the
// source's fields as they were when it was made, so a served one is read again.
func (e *engine) current(rec *data.Record) (*data.Record, error) {
	if !e.store.ServesKind(rec.Kind) {
		return rec, nil
	}
	return e.store.GetCurrent(rec.Ref())
}

func (e *engine) QueryListingFields(kind string) []string {
	return values.QueryListingFields(e.served.source(kind), kind)
}

// queryServed asks source for its rows, lays the store's shadows over them and
// then filters, sorts and pages, so a star, a tag or an edit counts as it does
// on a stored record.
func (e *engine) queryServed(source values.GraphReader, spec values.QuerySpec) (values.RecordSet, error) {
	list := values.QuerySpec{Kind: spec.Kind, IncludeArchived: true, Where: values.Map{}}
	rest := spec
	rest.Where = values.Map{}
	listsBy := values.QueryListingFields(source, spec.Kind)
	for name, want := range spec.Where {
		if slices.Contains(listsBy, name) {
			list.Where[name] = want
		} else {
			rest.Where[name] = want
		}
	}
	set, err := source.Query(list)
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
	}
	served := make([]data.Record, 0, set.Len())
	for _, rec := range set.Items() {
		served = append(served, servedRecord(rec))
	}
	if served, err = e.store.WithShadows(served); err != nil {
		return values.RecordSet{}, fmt.Errorf("records: query: %w", err)
	}
	rows := e.projector().records(served)
	if spec.Query != "" {
		if rows, err = e.matchServed(rows, spec); err != nil {
			return values.RecordSet{}, err
		}
		rest.Query = ""
	}
	schema, _ := e.Schema(spec.Kind)
	return rest.SelectRecords(rows, e).WithFields(schema.Fields).WithMetaOf(set), nil
}

// matchServed keeps the rows spec's text finds: in what they show, or through
// the store's search, which also reads tags and relations of the shadows.
func (e *engine) matchServed(rows []values.Record, spec values.QuerySpec) ([]values.Record, error) {
	hits, err := e.store.SearchText(spec.Query, data.SearchOptions{Limit: -1, IncludeArchived: true, Kinds: []string{spec.Kind}})
	if err != nil {
		return nil, fmt.Errorf("records: query: %w", err)
	}
	found := map[values.Ref]bool{}
	for _, hit := range hits.Hits {
		found[valueRef(hit.Record.Ref())] = true
	}
	for _, rec := range values.NewRecordSet(rows, e).Filter(values.FilterSpec{Query: spec.Query}).Items() {
		found[rec.Ref()] = true
	}
	return slices.DeleteFunc(rows, func(rec values.Record) bool { return !found[rec.Ref()] }), nil
}

// relatedServed are the records the sources of from and hop say belong to from
// (a directory's files, a run's artifacts), as the store presents them.
func (e *engine) relatedServed(from values.Ref, hop string) ([]data.Record, error) {
	var out []data.Record
	sources := []values.GraphReader{e.served.source(from.Kind)}
	if other := e.served.source(hop); other != sources[0] {
		sources = append(sources, other)
	}
	for _, source := range sources {
		if source == nil {
			continue
		}
		linked, err := source.Related(from, hop)
		if err != nil {
			return nil, err
		}
		for _, rec := range linked {
			out = append(out, servedRecord(rec))
		}
	}
	return e.store.WithShadows(out)
}

// patchSource writes the fields a source keeps itself through the source's own
// writer and returns the others, which the store keeps.
func (e *engine) patchSource(ref values.Ref, fields values.Map) (values.Map, error) {
	source := e.served.source(ref.Kind)
	writer, ok := source.(values.RecordWriter)
	if !ok {
		return fields, nil
	}
	if _, err := source.Load(ref); err != nil {
		return fields, nil // the source let go of the record; its shadow takes the edit
	}
	schema, _ := source.Schema(ref.Kind)
	own, rest := values.Map{}, values.Map{}
	for name, value := range fields {
		if slices.ContainsFunc(schema.Fields, func(f values.Field) bool { return f.Name == name }) {
			own[name] = value
		} else {
			rest[name] = value
		}
	}
	if len(own) == 0 {
		return rest, nil
	}
	_, err := writer.Patch(ref, own)
	return rest, err
}

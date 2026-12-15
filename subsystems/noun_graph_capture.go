package subsystems

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

type nounGraphCache struct {
	mu       sync.Mutex
	revision nounGraphRevision
	graph    *nounGraph
}

type nounGraphRevision struct {
	reader int64
	schema int64
	config int64
	store  int64
}

func (r nounGraphRevision) sameDataVersion(other nounGraphRevision) bool {
	return r.schema == other.schema && r.config == other.config && r.store == other.store
}

func (p *Prototype) nounGraphRevision() (nounGraphRevision, error) {
	rev := nounGraphRevision{reader: p.reader.Rev(), config: p.config.Rev()}
	if p.store == nil {
		return rev, nil
	}
	rev.schema = p.store.Registry().Revision()
	var err error
	rev.store, err = p.store.LatestChangeSetNumber()
	return rev, err
}

func (p *Prototype) captureNounGraph() (*nounGraph, error) {
	cache := &p.nounGraphCache
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for range 3 {
		before, err := p.nounGraphRevision()
		if err != nil {
			return nil, err
		}
		if cache.graph != nil && cache.revision == before {
			return cache.graph, nil
		}
		if p.store != nil && (cache.graph == nil || cache.revision.store != before.store) {
			p.records.SyncExternalRev()
			before, err = p.nounGraphRevision()
			if err != nil {
				return nil, err
			}
		}
		graph, err := p.readNounGraph()
		if err != nil {
			return nil, err
		}
		after, err := p.nounGraphRevision()
		if err != nil {
			return nil, err
		}
		if before.sameDataVersion(after) {
			// A served peer can change while the registry, config and stored
			// records stay stable. Publish the capture at its starting key
			// so another read still refreshes a peer that moved meanwhile.
			cache.revision, cache.graph = before, graph
			return graph, nil
		}
	}
	return nil, fmt.Errorf("noun graph: records changed while collecting the graph")
}

func (p *Prototype) readNounGraph() (*nounGraph, error) {
	schemas := map[string]nounGraphSchema{}
	records := map[values.Ref]values.Record{}
	archived := map[values.Ref]bool{}
	reader := p.reader
	kinds := p.config.Kinds()
	if p.store == nil {
		reader = p.config.Over(nil)
	} else {
		kinds = append(p.explorerKinds(), schemaKinds(reader)...)
	}
	slices.Sort(kinds)
	for _, kind := range slices.Compact(kinds) {
		if kind == "" || kind == "*" {
			continue
		}
		schema, ok := reader.Schema(kind)
		if !ok {
			schema = values.Schema{Kind: kind, Title: kind}
		}
		recSchema := p.graphSchema(kind, schema)
		schemas[kind] = recSchema
		set, err := reader.Query(values.QuerySpec{Kind: kind, IncludeArchived: true})
		if err != nil {
			return nil, fmt.Errorf("noun graph: query %s: %w", kind, err)
		}
		for _, rec := range set.Items() {
			if rec.Field("archiveStatus").DisplayText() == "archived" {
				archived[rec.Ref()] = true
				continue
			}
			records[rec.Ref()] = rec
		}
	}

	refs := slices.SortedFunc(maps.Keys(records), compareGraphRef)
	var edges []nounGraphEdge
	if err := p.records.VisitGraphRelations(refs, func(from, to values.Ref, kind string) {
		edges = append(edges, nounGraphEdge{from, to, kind, nounGraphRelation})
	}); err != nil {
		return nil, err
	}
	catalog := p.catalog.Open()
	for _, ref := range refs {
		rec := records[ref]
		edges = append(edges, nounGraphReferences(rec, reader, schemas, records)...)
	}
	for _, v := range catalog.AllVerbs() {
		ref := values.Ref{Kind: "verb", ID: v.ID}
		if v.NounKind != "" && v.NounKind != "*" {
			e := nounGraphEdge{ref, schemaNounRef(v.NounKind), "nounKind", nounGraphProperty}
			edges = append(edges, e)
		}
	}
	graph := newNounGraph(schemas, records, archived, edges)
	return graph, nil
}

func (p *Prototype) graphSchema(kind string, schema values.Schema) nounGraphSchema {
	out := nounGraphSchema{schema: schema, fields: map[string][]string{}}
	for _, field := range schema.Fields {
		if field.RefKind != "" && (field.Kind == values.FieldRef || field.ItemKind == values.FieldRef || field.Kind == values.FieldMulti || field.Kind == values.FieldList) {
			out.fields[field.Name] = []string{field.RefKind}
		}
	}
	if p.store == nil {
		return out
	}
	if declared, ok := p.store.Registry().Get(kind); ok {
		for _, field := range declared.Fields {
			out.declared = append(out.declared, field.Name)
			if len(field.RefKinds) != 0 {
				out.fields[field.Name] = slices.Clone(field.RefKinds)
			}
		}
	}
	return out
}

func nounGraphReferences(rec values.Record, reader values.GraphReader, schemas map[string]nounGraphSchema, records map[values.Ref]values.Record) []nounGraphEdge {
	raw, def := rec.Raw(), rec.Schema()
	var edges []nounGraphEdge
	seen := map[string]bool{}
	add := func(path string, ref values.Ref, source string) {
		if ref.ID == "" || strings.HasPrefix(ref.ID, "$") || strings.ContainsAny(ref.ID, "{}") {
			return
		}
		seen[path] = true
		edges = append(edges, nounGraphEdge{rec.Ref(), ref, path, source})
	}
	values.WalkReferences(raw, def, reader, func(path string, _ values.Field, ref values.Ref, _ values.Map) {
		add(path, ref, nounGraphProperty)
	})
	var walk func(string, any)
	walk = func(path string, value any) {
		if seen[path] {
			return
		}
		switch item := value.(type) {
		case values.Map:
			// A typed reference map has precisely the two address properties.
			// A view node or record object with extra properties is still walked.
			if path != "" && len(item) == 2 {
				if ref, ok := (values.Args{"ref": item}).Ref("ref"); ok {
					if _, typed := schemas[ref.Kind]; typed {
						add(path, ref, nounGraphProperty)
						return
					}
				}
			}
			for name, v := range item {
				child := name
				if path != "" {
					child = path + "." + name
				}
				walk(child, v)
			}
		case []any:
			for i, child := range item {
				walk(path+"["+strconv.Itoa(i)+"]", child)
			}
		case []string:
			for i, child := range item {
				walk(path+"["+strconv.Itoa(i)+"]", child)
			}
		case []values.Map:
			for i, child := range item {
				walk(path+"["+strconv.Itoa(i)+"]", child)
			}
		case string:
			if ref, ok := values.ParseRef(item); ok {
				_, exists := records[ref]
				if exists || ref.Kind == "noun" {
					add(path, ref, nounGraphProperty)
				}
			}
		case values.Ref:
			add(path, item, nounGraphProperty)
		default:
			if ref, ok := data.AsRef(value); ok {
				add(path, values.Ref{Kind: ref.Kind, ID: ref.ID}, nounGraphProperty)
			}
		}
	}
	walk("", raw)
	return edges
}

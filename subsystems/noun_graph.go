package subsystems

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

type nounGraphEdge struct {
	from, to values.Ref
	property string
	source   string
}

const (
	nounGraphProperty = "property"
	nounGraphRelation = "relation"
)

type nounGraphSchema struct {
	schema   values.Schema
	fields   map[string][]string
	declared []string
}

type nounGraph struct {
	schemas        map[string]nounGraphSchema
	records        map[values.Ref]values.Record
	recordKinds    map[string][]values.Ref
	schemaLinks    nounGraphLinks
	liveLinks      nounGraphLinks
	schemaUses     map[string][]nounGraphEdge
	storedEdges    []nounGraphEdge
	capabilities   []values.Record
	archived       map[values.Ref]bool
	relationCounts map[values.Ref]int
	surfaces       map[string]map[string]bool
	overrides      map[string]int
	allBroken      []nounGraphEdge
	insightRows    []values.Map
}

type nounGraphLinks struct {
	edges    map[nounGraphEdge]struct{}
	incident map[values.Ref][]nounGraphEdge
	outgoing map[values.Ref][]nounGraphEdge
}

func newNounGraphLinks() nounGraphLinks {
	return nounGraphLinks{
		edges: map[nounGraphEdge]struct{}{}, incident: map[values.Ref][]nounGraphEdge{},
		outgoing: map[values.Ref][]nounGraphEdge{},
	}
}

func (l nounGraphLinks) add(e nounGraphEdge) {
	if _, exists := l.edges[e]; exists {
		return
	}
	l.edges[e] = struct{}{}
	l.incident[e.from] = append(l.incident[e.from], e)
	l.outgoing[e.from] = append(l.outgoing[e.from], e)
	if e.to != e.from {
		l.incident[e.to] = append(l.incident[e.to], e)
	}
}

func schemaNounRef(kind string) values.Ref {
	return values.Ref{Kind: "noun", ID: kind}
}

func newNounGraph(schemas map[string]nounGraphSchema, records map[values.Ref]values.Record, archived map[values.Ref]bool, edges []nounGraphEdge) *nounGraph {
	g := &nounGraph{
		schemas: schemas, records: records, archived: archived, recordKinds: map[string][]values.Ref{},
		schemaLinks: newNounGraphLinks(), liveLinks: newNounGraphLinks(),
		schemaUses: map[string][]nounGraphEdge{}, relationCounts: map[values.Ref]int{},
		surfaces: map[string]map[string]bool{}, overrides: map[string]int{},
	}
	for _, kind := range slices.Sorted(maps.Keys(schemas)) {
		g.appendSchemaLinks(kind)
	}
	for _, ref := range slices.SortedFunc(maps.Keys(records), compareGraphRef) {
		g.recordKinds[ref.Kind] = append(g.recordKinds[ref.Kind], ref)
		rec := records[ref]
		switch rec.Kind() {
		case "route":
			g.countOverride(rec)
		case "nounExplorer.capability":
			g.capabilities = append(g.capabilities, rec)
		}
	}
	slices.SortFunc(edges, compareNounGraphEdge)
	for _, e := range slices.Compact(edges) {
		g.appendLiveLink(e)
	}
	g.insightRows = g.buildInsights()
	return g
}

func compareGraphRef(a, b values.Ref) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID))
}

func compareNounGraphEdge(a, b nounGraphEdge) int {
	return cmp.Or(compareGraphRef(a.from, b.from), compareGraphRef(a.to, b.to),
		cmp.Compare(a.property, b.property), cmp.Compare(a.source, b.source))
}

func (g *nounGraph) appendSchemaLinks(kind string) {
	noun := g.schemas[kind]
	origin := schemaNounRef(kind)
	for _, name := range slices.Sorted(maps.Keys(noun.fields)) {
		for _, target := range noun.fields[name] {
			g.addSchemaLink(nounGraphEdge{origin, schemaNounRef(target), name, nounGraphProperty})
		}
	}
	for _, rel := range noun.schema.Relations {
		for _, target := range rel.TargetKinds {
			dest := schemaNounRef(target)
			if rel.Direction != "incoming" {
				g.addSchemaLink(nounGraphEdge{origin, dest, rel.Kind, nounGraphRelation})
			}
			if rel.Direction == "incoming" || rel.Direction == "both" {
				g.addSchemaLink(nounGraphEdge{dest, origin, rel.Kind, nounGraphRelation})
			}
		}
	}
}

func (g *nounGraph) addSchemaLink(edge nounGraphEdge) {
	if edge.from.ID == "*" || edge.to.ID == "*" || edge.from.ID == "" || edge.to.ID == "" {
		return
	}
	if _, exists := g.schemas[edge.to.ID]; !exists {
		g.allBroken = append(g.allBroken, edge)
		return
	}
	if _, exists := g.schemas[edge.from.ID]; !exists {
		g.allBroken = append(g.allBroken, edge)
		return
	}
	g.schemaLinks.add(edge)
}

func (g *nounGraph) appendLiveLink(e nounGraphEdge) {
	if e.to == schemaNounRef("*") {
		g.schemaUses["*"] = append(g.schemaUses["*"], e)
		return
	}
	if e.source == nounGraphRelation {
		g.storedEdges = append(g.storedEdges, e)
		g.relationCounts[e.from]++
		if e.to != e.from {
			g.relationCounts[e.to]++
		}
	}
	_, fromExists := g.records[e.from]
	_, toExists := g.records[e.to]
	if e.to.Kind == "noun" {
		_, known := g.schemas[e.to.ID]
		toExists = toExists || known
		if known {
			g.schemaUses[e.to.ID] = append(g.schemaUses[e.to.ID], e)
			g.addSurface(e.to.ID, e.from)
		}
	}
	if e.to.Kind != "noun" || e.to.ID != "noun" {
		g.schemaUses[e.to.Kind] = append(g.schemaUses[e.to.Kind], e)
	}
	if e.from.Kind != e.to.Kind {
		g.schemaUses[e.from.Kind] = append(g.schemaUses[e.from.Kind], e)
	}
	if !fromExists || !toExists {
		if fromExists && e.source != nounGraphRelation && !g.archived[e.to] {
			g.allBroken = append(g.allBroken, e)
		}
		return
	}
	g.liveLinks.add(e)
}

func (g *nounGraph) countOverride(rec values.Record) {
	ref, ok := values.ParseRef(config.RouteSubject(rec))
	if !ok || ref == schemaNounRef("*") {
		return
	}
	if ref.Kind == "noun" {
		g.overrides[ref.ID]++
		return
	}
	g.overrides[ref.String()]++
	g.overrides[ref.Kind]++
}

func (g *nounGraph) addSurface(kind string, ref values.Ref) {
	if g.surfaces[kind] == nil {
		g.surfaces[kind] = map[string]bool{}
	}
	g.surfaces[kind][ref.Kind] = true
}

func (g *nounGraph) title(ref values.Ref, schema bool) string {
	if schema {
		return cmp.Or(g.schemas[ref.ID].schema.Title, ref.ID)
	}
	if r, ok := g.records[ref]; ok {
		return cmp.Or(r.HumanTitle(), ref.String())
	}
	return ref.String()
}

func (g *nounGraph) subjectRecord(ref values.Ref, schema bool) (values.Record, bool) {
	if rec, ok := g.records[ref]; ok {
		return rec, true
	}
	if schema {
		if def, ok := g.schemas[ref.ID]; ok {
			props := values.Map{
				"id": ref.ID, "kind": ref.ID, "title": def.schema.Title, "plural": def.schema.Plural,
				"fields": def.schema.Fields, "relations": def.schema.Relations,
			}
			return values.NewRecord(ref, g.schemas["noun"].schema, props, nil, nil), true
		}
	}
	return values.Record{}, false
}

func (g *nounGraph) subjects(schema bool) []values.Map {
	var rows []values.Map
	if schema {
		for _, kind := range slices.Sorted(maps.Keys(g.schemas)) {
			ref := schemaNounRef(kind)
			total, orphan := g.orphans(kind)
			rows = append(rows, values.Map{
				"id": ref.String(), "title": g.title(ref, true), "text": ref.String(), "targetRef": ref.String(),
				"liveCount": total, "degree": len(g.schemaLinks.incident[ref]),
				"orphanPercent": nounGraphPercent(orphan, total), "overrideCount": g.overrides[kind],
			})
		}
		return rows
	}
	for _, ref := range slices.SortedFunc(maps.Keys(g.records), compareGraphRef) {
		rows = append(rows, values.Map{
			"id": ref.String(), "title": g.title(ref, false), "text": ref.String(), "targetRef": ref.String(),
			"liveCount": 1, "degree": len(g.liveLinks.incident[ref]),
			"orphanPercent": nounGraphPercent(1-min(g.relationCounts[ref], 1), 1),
			"overrideCount": g.overrides[ref.String()],
		})
	}
	return rows
}

func nounGraphPercent(part, total int) string {
	if total == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(part)/float64(total))
}

func (g *nounGraph) orphans(kind string) (int, int) {
	orphan := 0
	refs := g.recordKinds[kind]
	for _, ref := range refs {
		if g.relationCounts[ref] == 0 {
			orphan++
		}
	}
	return len(refs), orphan
}

func (g *nounGraph) xray(subject values.Ref, schema bool) []values.Map {
	rows := []values.Map{}
	var evidence []nounGraphEdge
	switch {
	case schema:
		for _, e := range g.schemaLinks.incident[subject] {
			other, direction := e.relativeTo(subject)
			rows = append(rows, g.connectionRow(other, direction, e, "schema "+e.source, true))
		}
		evidence = append(slices.Clone(g.schemaUses[subject.ID]), g.schemaUses["*"]...)
	default:
		if rec, ok := g.records[subject]; ok {
			for _, field := range rec.Fields() {
				rows = append(rows, values.Map{
					"title": cmp.Or(field.Label, field.Name), "text": field.DisplayText(),
					"targetRef": subject.String(), "noun": subject.Kind, "property": field.Name,
					"direction": "local", "category": "property", "value": field.Value,
				})
			}
		}
		for _, e := range g.liveLinks.incident[subject] {
			other, direction := e.relativeTo(subject)
			rows = append(rows, g.connectionRow(other, direction, e, e.source, false))
		}
		for _, e := range g.schemaUses[subject.Kind] {
			if e.to == schemaNounRef(subject.Kind) {
				evidence = append(evidence, e)
			}
		}
		evidence = append(evidence, g.schemaUses["*"]...)
	}
	for _, e := range evidence {
		target, direction := e.from, "incoming"
		if schema && e.from.Kind == subject.ID && e.to != subject {
			target, direction = e.to, "outgoing"
		}
		rows = append(rows, g.connectionRow(target, direction, e, e.source, false))
		if schema && e.from.Kind == subject.ID && target != e.from {
			rows = append(rows, g.connectionRow(e.from, "source", e, e.source, false))
		}
	}
	return rows
}

func (e nounGraphEdge) relativeTo(ref values.Ref) (values.Ref, string) {
	if e.from == ref {
		return e.to, "outgoing"
	}
	return e.from, "incoming"
}

func (g *nounGraph) connectionRow(ref values.Ref, direction string, e nounGraphEdge, category string, schema bool) values.Map {
	return values.Map{
		"title": g.title(ref, schema), "text": e.from.String() + " —[" + e.property + "]→ " + e.to.String(),
		"targetRef": ref.String(), "noun": ref.Kind, "property": e.property,
		"direction": direction, "category": category,
	}
}

func (g *nounGraph) insights() []values.Map { return g.insightRows }

func nounGraphList(refs []values.Ref, schema bool) string {
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		label := ref.String()
		if schema {
			label = ref.ID
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, ", ")
}

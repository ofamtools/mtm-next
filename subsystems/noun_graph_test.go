package subsystems

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestNounGraphInsights(t *testing.T) {
	person := values.Schema{Kind: "person", Fields: []values.Field{
		{Name: "empty"}, {Name: "filled"}, {Name: "owner", Kind: values.FieldRef, RefKind: "bridge"},
	}, Relations: []values.RelationSpec{{Kind: "unused", TargetKinds: []string{"bridge"}}}}
	bridge := values.Schema{Kind: "bridge", Relations: []values.RelationSpec{
		{Kind: "back", TargetKinds: []string{"person"}}, {Kind: "next", TargetKinds: []string{"island"}},
	}}
	island := values.Schema{Kind: "island"}
	solo := values.Schema{Kind: "solo"}
	from, lonely, at := graphTestRef("person", "a"), graphTestRef("person", "b"), graphTestRef("bridge", "a")
	capability := graphTestRef("nounExplorer.capability", "show")
	g := newNounGraph(map[string]nounGraphSchema{
		"person": {schema: person, fields: map[string][]string{"owner": {"bridge", "unknown"}}, declared: []string{"empty", "filled"}},
		"bridge": {schema: bridge, fields: map[string][]string{"parent": {"bridge"}}},
		"island": {schema: island},
		"solo":   {schema: solo},
	}, map[values.Ref]values.Record{
		from:   values.NewRecord(from, person, values.Map{"filled": false, "shadow": "extra"}, nil, nil),
		lonely: values.NewRecord(lonely, person, values.Map{"filled": false}, nil, nil),
		at:     values.NewRecord(at, bridge, nil, nil, nil),
		capability: values.NewRecord(capability, values.Schema{}, values.Map{
			"title": "No Show presentation", "propertyPaths": []string{"presentation.show.hero.titleField"},
		}, nil, nil),
	}, nil, []nounGraphEdge{{from, at, "undeclared", nounGraphRelation}})

	assertGraphInsight(t, g, "Empty declared property", "person", "empty", "0%")
	assertGraphInsight(t, g, "Unused relation declaration", "person", "unused", "0")
	assertGraphInsight(t, g, "Undeclared property", "person", "shadow", "1")
	assertGraphInsight(t, g, "Undeclared relation", "person", "undeclared", "1")
	assertGraphInsight(t, g, "One-way connection", "person", "owner", "1")
	assertGraphInsight(t, g, "Missing noun", "person", "unknown", "1")
	assertGraphInsight(t, g, "Articulation noun", "bridge", "", "1")
	assertGraphInsight(t, g, "Self-reference", "bridge", "parent", "1")
	assertGraphInsight(t, g, "Directed cycle", "bridge", "bridge, person", "2")
	assertGraphInsight(t, g, "Isolated noun", "solo", "", "0")
	assertGraphInsight(t, g, "Live orphan rate", "person", "1 of 2", "50.0%")
	assertGraphInsight(t, g, "No Show presentation", "person", "", "0")
	for _, row := range g.insights() {
		if row["signal"] == "Empty declared property" && strings.Contains(row["detail"].(string), "filled") {
			t.Fatal("false is a populated property")
		}
	}
}

func TestNounGraphShortestPaths(t *testing.T) {
	for _, schema := range []bool{false, true} {
		t.Run(map[bool]string{false: "instance", true: "schema"}[schema], func(t *testing.T) {
			g := &nounGraph{
				schemas: map[string]nounGraphSchema{}, records: map[values.Ref]values.Record{},
				liveLinks: newNounGraphLinks(), schemaLinks: newNounGraphLinks(),
			}
			links := g.liveLinks
			if schema {
				links = g.schemaLinks
			}
			ref := func(id string) values.Ref {
				out := graphTestRef("example", id)
				if schema {
					out = schemaNounRef(id)
				}
				g.schemas[id] = nounGraphSchema{}
				g.records[out] = values.NewRecord(out, values.Schema{}, nil, nil, nil)
				return out
			}
			a, b, c, d := ref("a"), ref("b"), ref("c"), ref("d")
			for _, edge := range []nounGraphEdge{
				{b, a, "reverse", nounGraphRelation},
				{a, c, "alternative", nounGraphProperty},
				{b, d, "finish", nounGraphProperty},
				{c, d, "finish", nounGraphRelation},
				{c, b, "cross", nounGraphRelation},
			} {
				links.add(edge)
			}
			rows := g.shortestPaths(a, d, schema)
			if len(rows) != 2 || !strings.Contains(rows[0]["text"].(string), "—[reverse]←") ||
				!strings.Contains(rows[1]["text"].(string), "—[alternative]→") || rows[0]["hops"] != 2 || rows[1]["hops"] != 2 {
				t.Fatalf("shortest paths = %v", rows)
			}
			if rows := g.shortestPaths(a, a, schema); len(rows) != 1 || rows[0]["hops"] != 0 {
				t.Fatalf("path to self = %v", rows)
			}
			if rows := g.shortestPaths(a, ref("isolated"), schema); len(rows) != 0 {
				t.Fatalf("path to isolated = %v", rows)
			}
		})
	}
}

func TestNounGraphLiveRegistryXRay(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	p := NewPrototype(store, nil)
	t.Cleanup(p.DetachConfig)

	const kind = "xray_example"
	store.Registry().Register(data.Schema{
		Kind: kind, Title: "Example", Fields: []data.FieldSpec{
			{Name: "pointsAt", Type: "ref", RefKinds: []string{"task", "note"}},
		},
	})
	makeRecord := func(kind string, fields values.Map) values.Record {
		t.Helper()
		rec, err := p.Records().Create(kind, fields)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	first := makeRecord("task", values.Map{"title": "First task"})
	second := makeRecord("task", values.Map{"title": "Second task"})
	left := makeRecord(kind, values.Map{"title": "Links first task", "pointsAt": first.Ref()})
	right := makeRecord(kind, values.Map{"title": "Links second task", "pointsAt": second.Ref()})
	if _, err := left.Relate("test-undeclared", second.Ref()); err != nil {
		t.Fatal(err)
	}

	graph, err := p.captureNounGraph()
	if err != nil {
		t.Fatal(err)
	}
	has := func(rows []values.Map, ref values.Ref, property string) bool {
		return slices.ContainsFunc(rows, func(row values.Map) bool {
			return row["targetRef"] == ref.String() && row["property"] == property
		})
	}
	assertGraphInsight(t, graph, "No Show presentation", kind, "", "0")
	assertGraphInsight(t, graph, "No dedicated page", kind, "", "0")
	assertGraphInsight(t, graph, "No status glyphs", kind, "", "0")
	assertGraphInsight(t, graph, "No custom routes", kind, "", "0")
	assertGraphInsight(t, graph, "No noun-specific bindings", kind, "", "0")
	assertGraphInsight(t, graph, "No noun-specific verbs", kind, "", "0")
	schemaRows := graph.xray(schemaNounRef("task"), true)
	if !has(schemaRows, left.Ref(), "pointsAt") || !has(schemaRows, right.Ref(), "pointsAt") {
		t.Fatal("task schema X-Ray should discover both user-defined records")
	}
	firstRows := graph.xray(first.Ref(), false)
	if !has(firstRows, left.Ref(), "pointsAt") || has(firstRows, right.Ref(), "pointsAt") {
		t.Fatal("instance X-Ray should discover exactly the record referencing the first task")
	}
	if !has(graph.xray(second.Ref(), false), left.Ref(), "test-undeclared") {
		t.Fatal("instance X-Ray should discover a live edge without a relation declaration")
	}
	if !has(graph.xray(schemaNounRef(kind), true), schemaNounRef("note"), "pointsAt") {
		t.Fatal("schema X-Ray lost the second refKinds target")
	}
	again, err := p.captureNounGraph()
	if err != nil || again != graph {
		t.Fatalf("stable revision should reuse the graph, error %v", err)
	}
	makeRecord(kind, values.Map{"title": "New link", "pointsAt": first.Ref()})
	updated, err := p.captureNounGraph()
	if err != nil || updated == graph {
		t.Fatalf("record write should refresh the graph, error %v", err)
	}
	// A served source may change during every collection without changing
	// the store. A completed capture should remain usable and refresh next time.
	reader := &movingNounGraphReader{GraphReader: p.reader}
	p.reader = reader
	firstCapture, err := p.captureNounGraph()
	if err != nil || reader.revision != 2 {
		t.Fatalf("volatile peers should allow one capture, revision reads %d, error %v", reader.revision, err)
	}
	nextCapture, err := p.captureNounGraph()
	if err != nil || nextCapture == firstCapture {
		t.Fatalf("updated peer revision should refresh the capture, error %v", err)
	}
}

type movingNounGraphReader struct {
	values.GraphReader
	revision int64
}

func (r *movingNounGraphReader) Rev() int64 {
	r.revision++
	return r.GraphReader.Rev() + r.revision
}

func (r *movingNounGraphReader) SchemaKinds() []string { return schemaKinds(r.GraphReader) }

func graphTestRef(kind, id string) values.Ref { return values.Ref{Kind: kind, ID: id} }

func assertGraphInsight(t *testing.T, g *nounGraph, signal, kind, detail, metric string) {
	t.Helper()
	if !slices.ContainsFunc(g.insights(), func(row values.Map) bool {
		return row["signal"] == signal && row["noun"] == kind && row["metric"] == metric && strings.Contains(row["detail"].(string), detail)
	}) {
		t.Errorf("missing %q on %s with metric %q and detail %q", signal, kind, metric, detail)
	}
}

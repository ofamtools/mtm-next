package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func applyProjectionCapability(t *testing.T, screen values.Screen, region values.Region, name string, args values.Args) values.Screen {
	t.Helper()
	for _, capability := range region.Capabilities() {
		if capability.Name == name {
			result := capability.Apply(values.NewRunState(screen, nil), args)
			if err := result.Err(); err != nil {
				t.Fatal(err)
			}
			return result.Screen()
		}
	}
	t.Fatalf("%s has no %s capability", region.ID(), name)
	return screen
}

type liveIndexPages struct{ values.PageSource }

func (p liveIndexPages) PageConfig(key string) (values.PageConfig, bool, error) {
	config, found, err := p.PageSource.PageConfig(key)
	if key == "index" {
		config.Live = true
	}
	return config, found, err
}

func TestProjectionReusesContextTableWhileNavigatingFilterDraft(t *testing.T) {
	graph := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
	views := NewViewRegistry(nil)
	loader := NewConfigLoader(graph, nil, views, liveIndexPages{EmbeddedPages()})
	projector := NewProjector(views, nil)
	graph.schemas["context"] = values.Schema{
		Kind: "context", DefaultColumns: []string{"title", "contextKind"},
		Fields: []values.Field{{Name: "title", Kind: values.FieldText}, {Name: "contextKind", Kind: values.FieldText}},
	}
	graph.add("context", "note", values.Map{"title": "Meeting notes", "contextKind": "note"})
	graph.add("context", "link", values.Map{"title": "Project links", "contextKind": "link"})
	builds := 0
	registered, _ := views.Lookup("table")
	table := registered.(AdapterFunc)
	build := table.Fn
	table.Fn = func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		builds++
		return build(in)
	}
	views.Register(table)

	page, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "context"}})
	if err != nil {
		t.Fatal(err)
	}
	region := page.Regions()[0]
	id := values.RegionNodeID(0, region.ID()) + "/view"
	screen := applyProjectionCapability(t, loader.Mount(page), region, "collection.openQuery",
		values.Args{"page": "query_modal", "mode": "f"})
	before := projector.Project(screen)
	first, ok := findNode(before.Root(), id)
	if !ok || first.Kind != ochazukeui.KindTable || first.CacheKey == 0 || builds != 1 {
		t.Fatalf("expected one cacheable Context table build, got %s key=%d builds=%d", first.Kind, first.CacheKey, builds)
	}
	focusMoved := false
	for _, args := range []values.Args{
		{"action": "enterFilter"},
		{"action": "type", "text": "title"},
		{"action": "exitInput"},
		{"action": "move", "by": 1},
	} {
		editor, _ := screen.Top().Page().FocusedRegion()
		screen = applyProjectionCapability(t, screen, editor, "query.edit", args)
		projected := projector.Project(screen)
		focusMoved = focusMoved || projected.FocusID() != before.FocusID()
		node, _ := findNode(projected.Root(), id)
		if node.CacheKey != first.CacheKey || builds != 1 {
			t.Fatalf("draft action %v rebuilt the table: key=%d builds=%d", args, node.CacheKey, builds)
		}
	}
	if !focusMoved {
		t.Fatal("filter draft navigation did not move focus")
	}

	draft := screen.Top().Page()
	screen = screen.Pop()
	priorPageRev := screen.Top().Page().Revision()
	graph.rev++
	screen, err = screen.AtRev(graph.rev).ReloadTop()
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Page().Revision() == priorPageRev {
		t.Fatal("test did not advance the Context page revision")
	}
	screen = screen.Push(draft)
	unchanged, _ := findNode(projector.Project(screen).Root(), id)
	if unchanged.CacheKey != first.CacheKey || builds != 1 {
		t.Fatalf("unrelated revision rebuilt the Context table: key=%d builds=%d", unchanged.CacheKey, builds)
	}

	graph.raw[values.Ref{Kind: "context", ID: "note"}]["title"] = "Updated notes"
	screen, err = screen.Pop().ReloadTop()
	if err != nil {
		t.Fatal(err)
	}
	screen = screen.Push(draft)
	changed, _ := findNode(projector.Project(screen).Root(), id)
	if changed.CacheKey == first.CacheKey || builds != 2 || !strings.Contains(jsonOf(t, changed), "Updated notes") {
		t.Fatalf("changed data did not invalidate the table: key=%d builds=%d", changed.CacheKey, builds)
	}
}

type projectionGraph struct {
	*fakeGraph
	loads     int
	related   int
	rev       int64
	revisions int
}

func (g *projectionGraph) Load(ref values.Ref) (values.Record, error) {
	g.loads++
	rec, err := g.fakeGraph.Load(ref)
	return rec.WithReader(g), err
}

func (g *projectionGraph) Query(spec values.QuerySpec) (values.RecordSet, error) {
	set, err := g.fakeGraph.Query(spec)
	return set.WithReader(g), err
}

func (g *projectionGraph) Related(ref values.Ref, kind string) ([]values.Record, error) {
	g.related++
	return g.fakeGraph.Related(ref, kind)
}

func (g *projectionGraph) Rev() int64 {
	g.revisions++
	return g.rev
}

func TestProjectionReusesPreparedValuesUntilGraphChanges(t *testing.T) {
	for _, view := range []string{"show", "relation-graph"} {
		t.Run(view, func(t *testing.T) {
			data := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
			schema := data.schemas["task"]
			schema.Fields = append(schema.Fields, values.Field{Name: "pane", Kind: values.FieldRef, RefKind: "pane"})
			data.schemas["task"] = schema
			task := values.Ref{Kind: "task", ID: "t1"}
			pane := values.Ref{Kind: "pane", ID: "p1"}
			data.raw[task]["pane"] = pane
			record, err := data.Load(task)
			if err != nil {
				t.Fatal(err)
			}
			region := values.NewRegion(values.RegionSpec{
				ID: "detail", Kind: values.RegionDetail, ViewKey: view, Nav: values.NewNav("Task", record.AsSet()),
			})
			page := values.NewPage(values.PageSpec{ID: "task", Reader: data, Regions: []values.Region{region}, FocusID: region.ID()})
			projector := NewProjector(NewViewRegistry(nil), nil)
			screen := values.NewScreen(page, "", values.Size{Width: 100, Height: 30})

			assertTitle := func(want string) {
				t.Helper()
				node, _ := findNode(projector.Project(screen).Root(), values.RegionNodeID(0, region.ID())+"/view")
				if !strings.Contains(jsonOf(t, node), want) {
					t.Fatalf("%s does not contain %q", view, want)
				}
			}
			assertTitle("agent pane")
			reads := data.loads + data.related
			if reads <= 1 {
				t.Fatal("expected initial graph reads during preparation")
			}
			screen = screen.WithSize(values.Size{Width: 101, Height: 30})
			assertTitle("agent pane")
			if data.loads+data.related != reads {
				t.Fatal("geometry change repeated graph reads")
			}
			data.raw[pane]["title"] = "Renamed pane"
			data.rev++
			assertTitle("Renamed pane")
		})
	}
}

func TestProjectionRefreshesResolvedRuntimeValuesAfterSync(t *testing.T) {
	graph := newFakeGraph()
	runtime := NewRuntime(graph)
	views := NewViewRegistry(nil)
	projector := NewProjector(views, nil)
	target := values.NewRegion(values.RegionSpec{ID: "target", Title: "Original title"})
	schema := values.Schema{Kind: "task", Fields: []values.Field{
		{Name: "linked", Kind: values.FieldRef, RefKind: target.Ref().Kind},
	}}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "linked"}, schema, values.Map{"linked": target.Ref()}, runtime, nil)
	region := values.NewRegion(values.RegionSpec{
		ID: "detail", Kind: values.RegionDetail, ViewKey: "linked-label", Nav: values.NewNav("Task", rec.AsSet()),
	})
	builds := 0
	views.Register(AdapterFunc{Name: "linked-label", ReadsGraph: true, Fn: func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		builds++
		resolved, err := in.Record.ResolveReference(in.Record.Field("linked"))
		return textNode(nodeID(in, "linked-label"), resolved.HumanTitle(), ""), err
	}})
	page := values.NewPage(values.PageSpec{ID: "detail", Reader: runtime, Regions: []values.Region{region}, FocusID: region.ID()})
	targetScreen := func(title string) values.Screen {
		updated := values.NewRegion(values.RegionSpec{ID: target.ID(), Title: title})
		host := values.NewPage(values.PageSpec{ID: "target", Regions: []values.Region{updated}})
		return values.NewScreen(host, "", values.Size{})
	}
	assertTitle := func(want string) {
		t.Helper()
		node, _ := findNode(projector.Project(values.NewScreen(page, "", values.Size{})).Root(), values.RegionNodeID(0, region.ID())+"/view")
		if !strings.Contains(jsonOf(t, node), want) {
			t.Fatalf("projection does not contain %q: %s", want, jsonOf(t, node))
		}
	}
	runtime.Sync(targetScreen("Original title"))
	assertTitle("Original title")
	runtime.Sync(targetScreen("Original title"))
	assertTitle("Original title")
	if builds != 1 {
		t.Fatalf("unchanged runtime values rebuilt the view %d times", builds)
	}
	priorRev := runtime.Rev()
	runtime.Sync(targetScreen("New title"))
	assertTitle("New title")
	if builds != 2 || runtime.Rev() != priorRev {
		t.Fatalf("expected one new projection and no published store mutation, builds=%d rev=%d", builds, runtime.Rev())
	}
}

func TestProjectionSnapshotsMutableViewParams(t *testing.T) {
	params := values.Map{"nested": values.Map{"label": "first"}}
	region := values.NewRegion(values.RegionSpec{ID: "demo", ViewKey: "mutable-params", ViewParams: params})
	views := NewViewRegistry(nil)
	views.Register(AdapterFunc{Name: "mutable-params", Fn: func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		nested := in.Params["nested"].(values.Map)
		label := nested["label"].(string)
		nested["label"] = "adapter mutation"
		return textNode(nodeID(in, "mutable-params"), label, ""), nil
	}})
	projector := NewProjector(views, nil)
	graph := &projectionGraph{fakeGraph: newFakeGraph()}
	page := values.NewPage(values.PageSpec{ID: "demo", Reader: graph, Regions: []values.Region{region}})
	screen := values.NewScreen(page, "", values.Size{})
	project := func() ochazukeui.ViewNode {
		node, _ := findNode(projector.Project(screen).Root(), values.RegionNodeID(0, region.ID())+"/view")
		return node
	}
	first := project()
	if first.CacheKey == 0 || project().CacheKey != first.CacheKey || params["nested"].(values.Map)["label"] != "first" {
		t.Fatal("adapter mutated mounted params or its cache inputs")
	}
	params["nested"].(values.Map)["label"] = "second"
	second := project()
	if second.CacheKey == first.CacheKey || second.Props["text"] != "second" {
		t.Fatal("changed nested param reused stale view")
	}
	if graph.revisions != 0 || graph.loads != 0 || graph.related != 0 {
		t.Fatal("pure view read the graph")
	}
}

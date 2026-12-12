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

func TestProjectionCompositeAndScrollChildrenReceiveStableCacheKeys(t *testing.T) {
	graph := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
	schema := graph.schemas["task"]
	schema.Fields = append(schema.Fields,
		values.Field{Name: "pane", Kind: values.FieldRef, RefKind: "pane"},
		values.Field{Name: "body", Kind: values.FieldText},
	)
	graph.schemas["task"] = schema
	task := values.Ref{Kind: "task", ID: "t1"}
	pane := values.Ref{Kind: "pane", ID: "p1"}
	graph.raw[task]["pane"] = pane
	graph.raw[task]["body"] = "# Heading\n\nParagraph text."
	graph.add("task", "t2", values.Map{"title": "Second task", "body": "## Details"})

	rec, err := graph.Load(task)
	if err != nil {
		t.Fatal(err)
	}
	set, err := graph.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}

	views := NewViewRegistry(nil)
	graph.add("template", "composed-show", values.Map{
		"root": values.Map{
			"stack": []any{
				values.Map{"leaf": values.Map{"viewKey": "show"}},
			},
		},
	})
	compLoader := NewLoader(graph, nil, views)
	compPage, err := compLoader.OpenConfig(values.PageConfig{
		ID: "composed",
		Regions: []values.RegionConfig{{
			ID: "comp", Kind: values.RegionDetail, TemplateRef: "composed-show",
			Source: values.SourceConfig{From: "record"},
		}},
	}, values.Route{View: "composed", Ref: &task})
	if err != nil {
		t.Fatal(err)
	}
	compRegion := compPage.Regions()[0]

	cases := []struct {
		name      string
		region    values.Region
		childKind string
	}{
		{
			name: "show",
			region: values.NewRegion(values.RegionSpec{
				ID: "show", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("Task", rec.AsSet()),
			}),
		},
		{
			name: "cards",
			region: values.NewRegion(values.RegionSpec{
				ID: "cards", Kind: values.RegionList, ViewKey: "cards", Nav: values.NewNav("Tasks", set),
			}),
			childKind: ochazukeui.KindCard,
		},
		{
			name: "markdown",
			region: values.NewRegion(values.RegionSpec{
				ID: "md", Kind: values.RegionDetail, ViewKey: "markdown", Markdown: "# Title\n\nBody text.",
			}),
			childKind: ochazukeui.KindMarkdown,
		},
		{
			name:   "composition",
			region: compRegion,
		},
		{
			name: "relation-graph",
			region: values.NewRegion(values.RegionSpec{
				ID: "graph", Kind: values.RegionDetail, ViewKey: "relation-graph",
				Nav: values.NewNav("Task", rec.AsSet()),
			}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projector := NewProjector(views, nil)
			page := values.NewPage(values.PageSpec{
				ID: "p-" + tc.name, Reader: graph, Regions: []values.Region{tc.region}, FocusID: tc.region.ID(),
			})
			screen := values.NewScreen(page, "", values.Size{Width: 100, Height: 30})
			viewID := values.RegionNodeID(0, tc.region.ID()) + "/view"

			first, ok := findNode(projector.Project(screen).Root(), viewID)
			if !ok {
				t.Fatalf("missing node %s", viewID)
			}
			if first.CacheKey == 0 {
				t.Fatalf("%s root (kind=%s children=%d) got CacheKey=0", tc.name, first.Kind, len(first.Children))
			}

			var scrollChildren []ochazukeui.ViewNode
			var collectScrollChildren func(ochazukeui.ViewNode)
			collectScrollChildren = func(n ochazukeui.ViewNode) {
				if n.Kind == ochazukeui.KindScroll {
					scrollChildren = append(scrollChildren, n.Children...)
				}
				for _, ch := range n.Children {
					collectScrollChildren(ch)
				}
			}
			collectScrollChildren(first)
			if tc.childKind != "" {
				foundKind := 0
				for _, ch := range scrollChildren {
					if ch.Kind == tc.childKind {
						foundKind++
						if ch.ID == "" || ch.CacheKey == 0 {
							t.Fatalf("%s scroll child %s got ID=%q CacheKey=%d", tc.name, ch.Kind, ch.ID, ch.CacheKey)
						}
					}
				}
				if foundKind == 0 {
					t.Fatalf("%s had no scroll children of kind %s", tc.name, tc.childKind)
				}
			}
			for _, ch := range scrollChildren {
				if ch.Kind != ochazukeui.KindRaw && ch.CacheKey == 0 {
					t.Fatalf("%s scroll child %s (%s) got CacheKey=0", tc.name, ch.ID, ch.Kind)
				}
			}

			second, ok := findNode(projector.Project(screen).Root(), viewID)
			if !ok {
				t.Fatalf("missing node %s on second projection", viewID)
			}
			if second.CacheKey != first.CacheKey {
				t.Fatalf("%s CacheKey changed on hit: %d -> %d", tc.name, first.CacheKey, second.CacheKey)
			}
			var secondScrollChildren []ochazukeui.ViewNode
			collectScrollChildren = func(n ochazukeui.ViewNode) {
				if n.Kind == ochazukeui.KindScroll {
					secondScrollChildren = append(secondScrollChildren, n.Children...)
				}
				for _, ch := range n.Children {
					collectScrollChildren(ch)
				}
			}
			collectScrollChildren(second)
			if len(secondScrollChildren) != len(scrollChildren) {
				t.Fatalf("%s scroll children count changed: %d -> %d", tc.name, len(scrollChildren), len(secondScrollChildren))
			}
			for i := range scrollChildren {
				if secondScrollChildren[i].CacheKey != scrollChildren[i].CacheKey {
					t.Fatalf("%s scroll child %d CacheKey changed on hit: %d -> %d",
						tc.name, i, scrollChildren[i].CacheKey, secondScrollChildren[i].CacheKey)
				}
			}
		})
	}
}

type depIndexedGraph struct {
	*projectionGraph
	entities *values.EntityCache
	deps     *values.DependencyIndex
}

func (g *depIndexedGraph) EntityCache() *values.EntityCache         { return g.entities }
func (g *depIndexedGraph) DependencyIndex() *values.DependencyIndex { return g.deps }

func TestProjectionLRUPreservesTabsAndModalsAndUnsubscribesOnEviction(t *testing.T) {
	graph := &depIndexedGraph{
		projectionGraph: &projectionGraph{fakeGraph: newFakeGraph(), rev: 1},
		entities:        values.NewEntityCache(),
		deps:            values.NewDependencyIndex(),
	}
	graph.schemas["lane"] = values.Schema{
		Kind: "lane", DefaultColumns: []string{"title"},
		Fields: []values.Field{{Name: "title", Kind: values.FieldText}},
	}
	graph.add("lane", "l1", values.Map{"title": "Lane 1"})

	views := NewViewRegistry(nil)
	tableBuilds := 0
	regTable, _ := views.Lookup("table")
	tableAdapter := regTable.(AdapterFunc)
	origTable := tableAdapter.Fn
	tableAdapter.Fn = func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		tableBuilds++
		return origTable(in)
	}
	views.Register(tableAdapter)

	loader := NewConfigLoader(graph, nil, views, EmbeddedPages())
	projector := NewProjector(views, nil)

	tab0, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	tab1, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "lane"}})
	if err != nil {
		t.Fatal(err)
	}
	modalPage := values.NewPage(values.PageSpec{
		ID: "modal", Route: values.Route{View: "help"}, Reader: graph,
		Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: "help", ViewKey: "help"})},
		FocusID: "help",
	})

	screen := loader.Mount(tab0).OpenTab(tab1)
	taskViewID := values.RegionNodeID(0, tab0.Regions()[0].ID()) + "/view"
	laneViewID := values.RegionNodeID(0, tab1.Regions()[0].ID()) + "/view"
	modalViewID := values.RegionNodeID(1, "help") + "/view"

	// OpenTab activates tab1; switch back to tab0 first.
	screen = screen.PrevTab()
	firstTask, _ := findNode(projector.Project(screen).Root(), taskViewID)
	if tableBuilds != 1 || firstTask.CacheKey == 0 {
		t.Fatalf("tab0 initial builds=%d key=%d", tableBuilds, firstTask.CacheKey)
	}

	// Switch to tab1 -> builds tab1.
	screen = screen.NextTab()
	firstLane, _ := findNode(projector.Project(screen).Root(), laneViewID)
	if tableBuilds != 2 || firstLane.CacheKey == 0 {
		t.Fatalf("tab1 initial builds=%d key=%d", tableBuilds, firstLane.CacheKey)
	}

	// Switch back to tab0 -> LRU hit (0 rebuilds, identical CacheKey).
	screen = screen.PrevTab()
	backTask, _ := findNode(projector.Project(screen).Root(), taskViewID)
	if tableBuilds != 2 || backTask.CacheKey != firstTask.CacheKey {
		t.Fatalf("tab0 switch back missed LRU: builds=%d key=%d want=%d", tableBuilds, backTask.CacheKey, firstTask.CacheKey)
	}

	// Open modal, close modal, reopen modal -> both tab0 (focused & unfocused) and modal hit LRU.
	screen = screen.Push(modalPage)
	firstModal, _ := findNode(projector.Project(screen).Root(), modalViewID)
	if firstModal.CacheKey == 0 {
		t.Fatal("modal got CacheKey=0")
	}
	buildsWithModal := tableBuilds
	screen = screen.Pop()
	afterPop, _ := findNode(projector.Project(screen).Root(), taskViewID)
	if tableBuilds != buildsWithModal || afterPop.CacheKey != firstTask.CacheKey {
		t.Fatalf("tab0 after modal pop missed LRU: builds=%d want=%d key=%d want=%d", tableBuilds, buildsWithModal, afterPop.CacheKey, firstTask.CacheKey)
	}
	screen = screen.Push(modalPage)
	reopenModal, _ := findNode(projector.Project(screen).Root(), modalViewID)
	if tableBuilds != buildsWithModal || reopenModal.CacheKey != firstModal.CacheKey {
		t.Fatalf("reopened modal missed LRU: builds=%d want=%d key=%d want=%d", tableBuilds, buildsWithModal, reopenModal.CacheKey, firstModal.CacheKey)
	}

	// Eviction unsubscribes evicted entries from DependencyIndex.
	evictGraph := &depIndexedGraph{
		projectionGraph: &projectionGraph{fakeGraph: newFakeGraph(), rev: 1},
		entities:        values.NewEntityCache(),
		deps:            values.NewDependencyIndex(),
	}
	smallProj := NewProjector(views, nil)
	smallProj.cache = newProjectionCache(2)
	for _, id := range []string{"t1", "t2", "t3"} {
		evictGraph.add("task", id, values.Map{"title": "Task " + id})
		rec, err := evictGraph.Load(values.Ref{Kind: "task", ID: id})
		if err != nil {
			t.Fatal(err)
		}
		ref := rec.Ref()
		page := values.NewPage(values.PageSpec{
			ID: "p-" + id, Route: values.Route{View: "show", Ref: &ref}, Reader: evictGraph,
			Regions: []values.Region{values.NewRegion(values.RegionSpec{
				ID: "detail", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("Task", rec.AsSet()),
			})},
			FocusID: "detail",
		})
		smallProj.Project(values.NewScreen(page, "", values.Size{Width: 80, Height: 24}))
	}
	if smallProj.cache.len() != 2 {
		t.Fatalf("cache len = %d, want 2", smallProj.cache.len())
	}
	if affected := evictGraph.deps.Invalidate([]values.Ref{{Kind: "task", ID: "t1"}}, nil, nil); len(affected) != 0 {
		t.Fatalf("evicted entry remained subscribed in DependencyIndex: %v", affected)
	}
	if affected := evictGraph.deps.Invalidate([]values.Ref{{Kind: "task", ID: "t3"}}, nil, nil); len(affected) != 1 {
		t.Fatalf("active entry missing from DependencyIndex: %v", affected)
	}
}

func TestProjectionCachesActiveTextInputWithClosures(t *testing.T) {
	graph := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
	rec, err := graph.Load(values.Ref{Kind: "task", ID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	views := NewViewRegistry(nil)
	editBuilds := 0
	regEdit, _ := views.Lookup("edit")
	editAdapter := regEdit.(AdapterFunc)
	origEdit := editAdapter.Fn
	editAdapter.Fn = func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		editBuilds++
		return origEdit(in)
	}
	views.Register(editAdapter)

	region := values.NewRegion(values.RegionSpec{
		ID: "form", Kind: values.RegionForm, ViewKey: "edit", Nav: values.NewNav("Task", rec.AsSet()),
	})
	page := values.NewPage(values.PageSpec{ID: "edit", Reader: graph, Regions: []values.Region{region}, FocusID: "form"})
	screen := values.NewScreen(page, "", values.Size{Width: 80, Height: 24})
	// Trigger inline field edit capability so TextInput has non-nil onSubmit/onCancel closures.
	screen = applyProjectionCapability(t, screen, region, "form.editField", nil)
	rAfter, _ := screen.Top().Page().FocusedRegion()
	if ti, ok := rAfter.Input(); !ok || ti.InlinePlacement() == "" {
		t.Fatalf("expected active inline TextInput, got ok=%v placement=%q", ok, ti.InlinePlacement())
	}

	projector := NewProjector(views, nil)
	viewID := values.RegionNodeID(0, "form") + "/view"
	first, _ := findNode(projector.Project(screen).Root(), viewID)
	if editBuilds != 1 || first.CacheKey == 0 {
		t.Fatalf("first inline edit projection: builds=%d key=%d", editBuilds, first.CacheKey)
	}

	// Second unchanged frame hits cache despite non-nil closures on TextInput!
	second, _ := findNode(projector.Project(screen).Root(), viewID)
	if editBuilds != 1 || second.CacheKey != first.CacheKey {
		t.Fatalf("unchanged inline TextInput rebuilt view: builds=%d key=%d want=%d", editBuilds, second.CacheKey, first.CacheKey)
	}

	// Editing the text invalidates and rebuilds once.
	screen = screen.UpdateFocusedText(func(in values.TextInput) values.TextInput { return in.Insert("!") })
	third, _ := findNode(projector.Project(screen).Root(), viewID)
	if editBuilds != 2 || third.CacheKey == first.CacheKey {
		t.Fatalf("edited TextInput did not rebuild: builds=%d key=%d", editBuilds, third.CacheKey)
	}

	// Subsequent unchanged frame hits cache again.
	fourth, _ := findNode(projector.Project(screen).Root(), viewID)
	if editBuilds != 2 || fourth.CacheKey != third.CacheKey {
		t.Fatalf("post-edit unchanged frame missed cache: builds=%d key=%d", editBuilds, fourth.CacheKey)
	}
}

type countingRevSettings struct {
	rev    int64
	values map[string]any
	calls  int
}

func (s *countingRevSettings) SettingsRev() (int64, bool) { return s.rev, true }
func (s *countingRevSettings) String(key, fallback string) string {
	s.calls++
	if v, ok := s.values[key].(string); ok {
		return v
	}
	return fallback
}
func (s *countingRevSettings) Bool(key string, fallback bool) bool {
	s.calls++
	if v, ok := s.values[key].(bool); ok {
		return v
	}
	return fallback
}
func (s *countingRevSettings) Int(key string, fallback int) int {
	s.calls++
	if v, ok := s.values[key].(int); ok {
		return v
	}
	return fallback
}

func TestProjectionSettingsSnapshotReusesAcrossFramesAndRefreshesOnRev(t *testing.T) {
	graph := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
	rec, err := graph.Load(values.Ref{Kind: "task", ID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	settings := &countingRevSettings{rev: 1, values: map[string]any{"show.layout": "dossier"}}
	views := NewViewRegistry(nil)
	projector := NewProjector(views, settings)
	page := values.NewPage(values.PageSpec{
		ID: "two-regions", Reader: graph, Settings: settings,
		Regions: []values.Region{
			values.NewRegion(values.RegionSpec{ID: "r1", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("T1", rec.AsSet())}),
			values.NewRegion(values.RegionSpec{ID: "r2", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("T2", rec.AsSet())}),
		},
		FocusID: "r1",
	})
	screen := values.NewScreen(page, "", values.Size{Width: 100, Height: 30})

	// Frame 1 builds the snapshot once for both regions.
	projector.Project(screen)
	if settings.calls == 0 {
		t.Fatal("expected initial settings snapshot load")
	}

	// Frame 2 at the same SettingsRev performs zero settings lookups.
	settings.calls = 0
	projector.Project(screen)
	if settings.calls != 0 {
		t.Fatalf("warm frame made %d settings lookups, want 0", settings.calls)
	}

	// Advancing SettingsRev refreshes the snapshot once and reflects new layout.
	settings.values["show.layout"] = "stacked"
	settings.rev++
	tree := projector.Project(screen)
	if settings.calls == 0 {
		t.Fatal("rev advance did not refresh settings snapshot")
	}
	node, _ := findNode(tree.Root(), values.RegionNodeID(0, "r1")+"/view")
	if node.Facts["layout"] != "stacked" {
		t.Fatalf("layout fact = %v, want stacked", node.Facts["layout"])
	}
	settings.calls = 0
	projector.Project(screen)
	if settings.calls != 0 {
		t.Fatalf("second frame after rev advance made %d lookups, want 0", settings.calls)
	}
}

func TestProjectionDependencyIndexInvalidatesOnlySubscribedViews(t *testing.T) {
	graph := &depIndexedGraph{
		projectionGraph: &projectionGraph{fakeGraph: newFakeGraph(), rev: 1},
		entities:        values.NewEntityCache(),
		deps:            values.NewDependencyIndex(),
	}
	schema := graph.schemas["task"]
	schema.Fields = append(schema.Fields, values.Field{Name: "pane", Kind: values.FieldRef, RefKind: "pane"})
	graph.schemas["task"] = schema
	graph.add("pane", "pA", values.Map{"title": "Pane A"})
	graph.add("pane", "pB", values.Map{"title": "Pane B"})
	graph.add("task", "tA", values.Map{"title": "Task A", "pane": values.Ref{Kind: "pane", ID: "pA"}})
	graph.add("task", "tB", values.Map{"title": "Task B", "pane": values.Ref{Kind: "pane", ID: "pB"}})

	recA, err := graph.Load(values.Ref{Kind: "task", ID: "tA"})
	if err != nil {
		t.Fatal(err)
	}
	recB, err := graph.Load(values.Ref{Kind: "task", ID: "tB"})
	if err != nil {
		t.Fatal(err)
	}

	views := NewViewRegistry(nil)
	builds := map[string]int{}
	regShow, _ := views.Lookup("show")
	showAdapter := regShow.(AdapterFunc)
	origShow := showAdapter.Fn
	showAdapter.Fn = func(in values.ViewInput) (ochazukeui.ViewNode, error) {
		builds[in.Record.Ref().ID]++
		return origShow(in)
	}
	views.Register(showAdapter)

	projector := NewProjector(views, nil)
	page := values.NewPage(values.PageSpec{
		ID: "split-show", Reader: graph,
		Regions: []values.Region{
			values.NewRegion(values.RegionSpec{ID: "left", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("A", recA.AsSet())}),
			values.NewRegion(values.RegionSpec{ID: "right", Kind: values.RegionDetail, ViewKey: "show", Nav: values.NewNav("B", recB.AsSet())}),
		},
		FocusID: "left",
	})
	screen := values.NewScreen(page, "", values.Size{Width: 100, Height: 30})
	leftID := values.RegionNodeID(0, "left") + "/view"
	rightID := values.RegionNodeID(0, "right") + "/view"

	first := projector.Project(screen).Root()
	left1, _ := findNode(first, leftID)
	right1, _ := findNode(first, rightID)
	if builds["tA"] != 1 || builds["tB"] != 1 || left1.CacheKey == 0 || right1.CacheKey == 0 {
		t.Fatalf("initial builds=%v keys=(%d,%d)", builds, left1.CacheKey, right1.CacheKey)
	}

	// Mutating pane:pA invalidates ONLY left (tA), leaving right (tB) untouched.
	graph.raw[values.Ref{Kind: "pane", ID: "pA"}]["title"] = "Pane A Updated"
	graph.rev++
	graph.deps.Invalidate([]values.Ref{{Kind: "pane", ID: "pA"}}, []string{"pane"}, nil)

	second := projector.Project(screen).Root()
	left2, _ := findNode(second, leftID)
	right2, _ := findNode(second, rightID)
	if builds["tA"] != 2 || left2.CacheKey == left1.CacheKey || !strings.Contains(jsonOf(t, left2), "Pane A Updated") {
		t.Fatalf("left did not refresh on pane:pA mutation: builds=%v key=%d", builds, left2.CacheKey)
	}
	if builds["tB"] != 1 || right2.CacheKey != right1.CacheKey {
		t.Fatalf("unrelated right rebuilt on pane:pA mutation: builds=%v key=%d want=%d", builds, right2.CacheKey, right1.CacheKey)
	}

	// Mutating task:tA invalidates ONLY left, NOT right (even though both are kind=task).
	graph.deps.Invalidate([]values.Ref{{Kind: "task", ID: "tA"}}, []string{"task"}, nil)
	third := projector.Project(screen).Root()
	left3, _ := findNode(third, leftID)
	right3, _ := findNode(third, rightID)
	if builds["tA"] != 3 || left3.CacheKey == left2.CacheKey {
		t.Fatalf("left did not refresh on task:tA mutation: builds=%v", builds)
	}
	if builds["tB"] != 1 || right3.CacheKey != right1.CacheKey {
		t.Fatalf("unrelated task:tB rebuilt on task:tA mutation: builds=%v key=%d want=%d", builds, right3.CacheKey, right1.CacheKey)
	}
}

func TestRuntimeSyncIsLazyUntilInspected(t *testing.T) {
	graph := newFakeGraph()
	runtime := NewRuntime(graph)
	page := values.NewPage(values.PageSpec{ID: "p1", Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: "r1", Title: "One"})}})
	screen := values.NewScreen(page, "default", values.Size{Width: 80, Height: 24})

	for range 5 {
		runtime.Sync(screen)
	}
	if runtime.SyncCount() != 0 {
		t.Fatalf("Runtime.Sync materialized eagerly %d times, want 0", runtime.SyncCount())
	}
	if runtime.Screen().Size().Width != 80 {
		t.Fatal("Runtime.Screen did not return latest synced screen")
	}
	if runtime.SyncCount() != 0 {
		t.Fatalf("Runtime.Screen triggered materialization: %d", runtime.SyncCount())
	}

	rec, err := runtime.Load(screen.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if rec.Ref() != screen.Ref() || runtime.SyncCount() != 1 {
		t.Fatalf("Load did not materialize once: ref=%s syncs=%d", rec.Ref(), runtime.SyncCount())
	}
	if _, err := runtime.Load(screen.Ref()); err != nil {
		t.Fatal(err)
	}
	if runtime.SyncCount() != 1 {
		t.Fatalf("repeated Load without Sync rematerialized: %d", runtime.SyncCount())
	}
}

package ui

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestOutlineProjectsStatusBadgesAlongsideDecorators(t *testing.T) {
	graph := newFakeGraph()
	schema := graph.schemas["lane"]
	schema.Presentation = &values.NounPresentation{StatusBadges: []values.StatusBadgeSpec{
		{Field: "laneStatus", ToneMap: map[string]string{"running": "state.working"}},
		{Field: "harness", WhenPresent: "assigned", Tone: "muted"},
		{RelatedKind: "task", CountPrefix: "tasks:", Tone: "info"},
	}}
	graph.schemas["lane"] = schema
	lane := values.Ref{Kind: "lane", ID: "l1"}
	graph.raw[lane]["harness"] = "codex"
	graph.edges[lane] = []values.Ref{{Kind: "task", ID: "t1"}}
	rec := load(t, graph, lane.Kind, lane.ID)
	set := values.NewRecordSet([]values.Record{rec}, graph)
	outline := values.NewOutline(set, "", "")

	decorators := NewDecoratorRegistry()
	existing := ochazukeui.Badge{Text: "existing", Tone: "accent"}
	decorators.Register(DecoratorFunc{Name: "existing", Fn: func(values.Record) []ochazukeui.Badge {
		return []ochazukeui.Badge{existing}
	}})
	registry := NewViewRegistry(decorators)
	for _, tc := range []struct {
		name   string
		params values.Map
		want   []ochazukeui.Badge
	}{
		{"default on", values.Map{}, []ochazukeui.Badge{
			existing,
			{Text: "running", Tone: "state.working"},
			{Text: "assigned", Tone: "muted"},
			{Text: "tasks:1", Tone: "info"},
		}},
		{"opt out", values.Map{"outlineStatusBadges": false}, []ochazukeui.Badge{existing}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := values.ViewInput{Params: tc.params, Decorators: []string{"existing"}}
			view, err := registry.buildOutlineTree(in, outline, set, 0)
			if err != nil {
				t.Fatal(err)
			}
			nodes, ok := view.Props["nodes"].([]ochazukeui.TreeNode)
			if !ok || len(nodes) != 1 {
				t.Fatalf("expected one outline node, got %+v", view.Props["nodes"])
			}
			if got := nodes[0].Badges; !slices.Equal(got, tc.want) {
				t.Errorf("badges = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestOutlineStatusBadgesPreparationReusedAcrossCursorMoves(t *testing.T) {
	graph := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
	graph.schemas["custom.job"] = values.Schema{
		Kind:         "custom.job",
		SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "jobState", Kind: values.FieldText},
			{Name: "parent", Kind: values.FieldRef, RefKind: "custom.job"},
		},
		Presentation: &values.NounPresentation{StatusBadges: []values.StatusBadgeSpec{
			{Field: "jobState", Prefix: "job:", ToneMap: map[string]string{"working": "state.working"}},
			{RelatedKind: "lane", CountPrefix: "⤹", Tone: "info"},
		}},
	}
	graph.add("custom.job", "j1", values.Map{"title": "Job One", "jobState": "working"})
	graph.add("custom.job", "j2", values.Map{"title": "Job Two", "jobState": "working"})
	graph.add("lane", "l1", values.Map{"title": "Lane 1", "archiveStatus": "active"})
	j1 := values.Ref{Kind: "custom.job", ID: "j1"}
	l1 := values.Ref{Kind: "lane", ID: "l1"}
	graph.edges[j1] = []values.Ref{l1}

	pageCfg := values.PageConfig{
		ID: "jobs_outline", Title: "Jobs",
		Regions: []values.RegionConfig{{
			ID: "jobs", Title: "Jobs", Kind: values.RegionList, ViewKey: "tree",
			Source:  values.SourceConfig{From: values.SourceQuery, Kind: "custom.job"},
			Outline: &values.OutlineConfig{Parent: "parent"},
		}},
	}
	pages := staticPageSource{"jobs_outline": pageCfg}
	views := NewViewRegistry(nil)

	// Enabled (default): prepares badges once, reuses across cursor movement, recomputes on rev bump.
	settings := mapSettings{"outline.richHeader": false}
	loader := NewConfigLoader(graph, settings, views, pages)
	projector := NewProjector(views, settings)
	page, err := loader.Open(values.Route{View: "jobs_outline"})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page)
	tree := projector.Project(screen)
	initialRelated := graph.related
	if initialRelated == 0 {
		t.Fatal("expected initial status badge projection to read related records")
	}
	var gotFirst []ochazukeui.Badge
	for _, node := range tree.Nodes() {
		if node.Kind == ochazukeui.KindTree {
			nodes, _ := node.Props["nodes"].([]ochazukeui.TreeNode)
			if len(nodes) > 0 {
				gotFirst = nodes[0].Badges
			}
		}
	}
	wantFirst := []ochazukeui.Badge{{Text: "job:working", Tone: "state.working"}, {Text: "⤹1", Tone: "info"}}
	if !slices.Equal(gotFirst, wantFirst) {
		t.Fatalf("first row badges = %+v, want %+v", gotFirst, wantFirst)
	}

	region, _ := screen.Top().Page().FocusedRegion()
	screen = applyProjectionCapability(t, screen, region, "list.down", nil)
	projector.Project(screen)
	if graph.related != initialRelated {
		t.Fatalf("cursor movement recomputed status badges: related=%d -> %d", initialRelated, graph.related)
	}

	graph.rev++
	projector.Project(screen)
	if graph.related == initialRelated {
		t.Fatal("expected graph revision bump to recompute status badges")
	}

	// Opt-out via outline.statusBadges=false emits zero status badges and zero related reads.
	beforeOptOut := graph.related
	offSettings := mapSettings{"outline.richHeader": false, "outline.statusBadges": false}
	offLoader := NewConfigLoader(graph, offSettings, views, pages)
	offProjector := NewProjector(views, offSettings)
	offPage, err := offLoader.Open(values.Route{View: "jobs_outline"})
	if err != nil {
		t.Fatal(err)
	}
	offTree := offProjector.Project(offLoader.Mount(offPage))
	if graph.related != beforeOptOut {
		t.Fatalf("opt-out outline.statusBadges=false still read graph: %d -> %d", beforeOptOut, graph.related)
	}
	for _, node := range offTree.Nodes() {
		if node.Kind == ochazukeui.KindTree {
			nodes, _ := node.Props["nodes"].([]ochazukeui.TreeNode)
			for _, row := range nodes {
				if len(row.Badges) != 0 {
					t.Fatalf("opt-out row %q still had badges %+v", row.Label, row.Badges)
				}
			}
		}
	}
}

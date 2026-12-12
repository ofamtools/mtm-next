package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestCompositionPreparesScopedProperties(t *testing.T) {
	for _, scope := range []string{"direct", "selected", "repeat"} {
		t.Run(scope, func(t *testing.T) {
			g := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
			schema := g.schemas["task"]
			schema.Fields = append(schema.Fields, values.Field{Name: "pane", Label: "Pane", Kind: values.FieldRef, RefKind: "pane"})
			g.schemas["task"] = schema
			task := values.Ref{Kind: "task", ID: "t1"}
			pane := values.Ref{Kind: "pane", ID: "p1"}
			secondPane := values.Ref{Kind: "pane", ID: "p2"}
			g.add(secondPane.Kind, secondPane.ID, values.Map{"title": "second pane"})
			g.raw[task]["pane"] = pane
			g.raw[values.Ref{Kind: "task", ID: "t2"}]["pane"] = secondPane
			g.add("template", "details", values.Map{"root": values.Map{"leaf": values.Map{"viewKey": "show"}}})
			g.add("template", "selected", values.Map{"root": values.Map{"templateRef": "details"}})
			g.add("template", "repeat", values.Map{"root": values.Map{
				"repeat": "items", "body": values.Map{"templateRef": "details"},
			}})

			config := values.RegionConfig{ID: "details", Kind: values.RegionDetail, ViewKey: "show",
				Source: values.SourceConfig{From: "record"}}
			route := values.Route{View: "example", Ref: &task}
			switch scope {
			case "selected":
				config.TemplateRef = "selected"
			case "repeat":
				config.Kind = values.RegionList
				config.TemplateRef = "repeat"
				config.Source = values.SourceConfig{From: "query", Kind: "task"}
				route.Ref = nil
			}
			u := New(g, nil)
			page, err := u.loader.OpenConfig(values.PageConfig{ID: route.View, Regions: []values.RegionConfig{config}}, route)
			if err != nil {
				t.Fatal(err)
			}
			region := page.Regions()[0]
			if scope == "selected" && !slices.ContainsFunc(region.Capabilities(), func(cap values.Capability) bool {
				return cap.Name == "form.editField"
			}) {
				t.Fatal("templated Show lacks its property edit action")
			}
			screen := u.Mount(page).WithSize(values.Size{Width: 100, Height: 30})
			assertTitle := func(want string) {
				t.Helper()
				tree := u.Project(screen)
				got := jsonOf(t, tree.Root())
				resolved := strings.Contains(got, want)
				unresolved := strings.Contains(got, "Unresolved Pane")
				second := strings.Contains(got, "second pane")
				if !resolved || unresolved || (scope == "repeat" && !second) {
					t.Fatalf("pane %q resolved=%t, unresolved label=%t, second pane=%t, warnings=%v",
						want, resolved, unresolved, second, tree.Warnings())
				}
				if scope == "repeat" {
					node, _ := findNode(tree.Root(), values.RegionViewID(0, region.ID()))
					if len(node.Children) != 2 {
						t.Fatalf("got %d repeated rows", len(node.Children))
					}
					secondRow := jsonOf(t, node.Children[1])
					if strings.Contains(secondRow, "Write ui") || !strings.Contains(secondRow, "Test ui") ||
						strings.Contains(secondRow, want) || !strings.Contains(secondRow, "second pane") {
						t.Fatal("second occurrence inherited the selected record's trail or properties")
					}
				}
			}
			before := g.loads
			assertTitle("agent pane")
			reads := g.loads
			if reads == before {
				t.Fatal("expected graph reads during preparation")
			}
			for _, width := range []int{101, 101, 102} {
				screen = screen.WithSize(values.Size{Width: width, Height: 30})
				assertTitle("agent pane")
			}
			if g.loads != reads {
				t.Fatalf("resizing repeated graph reads: %d to %d", reads, g.loads)
			}
			g.raw[pane]["title"] = "Renamed pane"
			g.rev++
			assertTitle("Renamed pane")
		})
	}
}

func TestCompositionNativeLeafKeepsRegionBehavior(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "tree", values.Map{"root": values.Map{"leaf": values.Map{
		"viewKey": "tree", "viewParams": values.Map{"guideStyle": "leaf"},
	}}})
	g.add("template", "nested", values.Map{"root": values.Map{"templateRef": "tree"}})
	g.add("template", "mixed-hop", values.Map{"root": values.Map{
		"templateRef": "tree", "stack": []any{values.Map{"leaf": "{{title}}"}},
	}})
	g.add("template", "mixed-root", values.Map{"root": values.Map{"templateRef": "mixed-hop"}})
	g.add("template", "repeat-tree", values.Map{"root": values.Map{
		"repeat": "items", "body": values.Map{"templateRef": "nested"},
	}})
	g.add("view", "variant", values.Map{"templateRef": "tree", "variants": []any{
		values.Map{"forKind": "task", "templateRef": "nested"},
	}})
	u := New(g, mapSettings{"style.setting": "setting"})
	for _, tt := range []struct {
		template, viewRef string
		wantViews         []string
	}{
		{"nested", "", []string{"tree"}},
		{"mixed-root", "", []string{"tree"}},
		{"", "variant", []string{"tree"}},
		{"repeat-tree", "", nil},
	} {
		config := values.RegionConfig{ID: "tasks", Kind: values.RegionList, TemplateRef: tt.template, ViewRef: tt.viewRef,
			Source: values.SourceConfig{From: "query", Kind: "task"}, ViewParams: values.Map{"guideStyle": "region"},
			ViewParamSettings: map[string]string{"guideStyle": "style.setting"}}
		route := values.Route{View: "example"}
		page, err := u.loader.OpenConfig(values.PageConfig{ID: route.View, Regions: []values.RegionConfig{config}}, route)
		if err != nil {
			t.Fatal(err)
		}
		region := page.Regions()[0]
		if region.ViewKey() != "composition" {
			t.Fatalf("region view = %q, want %q", region.ViewKey(), "composition")
		}
		if got := region.ActiveInteractiveViews(); !slices.Equal(got, tt.wantViews) {
			t.Fatalf("%s/%s interactive views = %v, want %v", tt.template, tt.viewRef, got, tt.wantViews)
		}
		screen := applyProjectionCapability(t, u.Mount(page), region, "input.open",
			values.Args{"submitVerb": "outline.create", "submitField": "title", "inline": "below"})
		node, _ := findNode(u.Project(screen).Root(), values.RegionViewID(0, region.ID()))
		if tt.template == "repeat-tree" {
			if len(node.Children) != 2 {
				t.Fatalf("got %d repeated trees", len(node.Children))
			}
			for _, tree := range node.Children {
				if tree.Facts["inlineInput"] == true {
					t.Fatal("a repeated tree inherited the parent input")
				}
			}
			continue
		}
		rows, _ := node.Props["nodes"].([]ochazukeui.TreeNode)
		if node.Props["guideStyle"] != "leaf" || len(rows) != 3 || node.Facts["inlineInput"] != true {
			t.Fatalf("%s/%s style = %v, rows = %d, inline input = %v", tt.template, tt.viewRef, node.Props["guideStyle"], len(rows), node.Facts["inlineInput"])
		}
	}
}

func TestCompositionReferenceShorthandUsesGuardAndRepeat(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "label", values.Map{"root": values.Map{"leaf": "Row {{title}}"}})
	g.add("template", "guarded-repeat", values.Map{"root": values.Map{
		"templateRef": "label", "repeat": "items", "when": `status == "open"`,
		"else": values.Map{"leaf": "Blocked"},
	}})
	views := NewViewRegistry(nil)
	rc := values.RegionConfig{TemplateRef: "guarded-repeat"}
	if err := (&PageAssembler{reader: g, loader: NewLoader(g, nil, views)}).composeRegion(&rc); err != nil {
		t.Fatal(err)
	}
	open, done := load(t, g, "task", "t1"), load(t, g, "task", "t2")
	set := values.NewRecordSet([]values.Record{open, done}, nil)
	project := func(rec values.Record) ochazukeui.ViewNode {
		t.Helper()
		node, err := views.Build("composition", values.ViewInput{Record: &rec, Set: &set, Params: rc.ViewParams})
		if err != nil {
			t.Fatal(err)
		}
		return node
	}
	if blocked := project(done); blocked.Props["text"] != "Blocked" {
		t.Fatalf("false guard emitted %v", blocked.Props["text"])
	}
	rows := project(open).Children
	if len(rows) != 2 || rows[0].Props["text"] != "Row Write ui" || rows[1].Props["text"] != "Row Test ui" {
		t.Fatalf("true guard did not repeat both scoped rows: %+v", rows)
	}
}

func TestInlineCompositionRootTracksGraphRevision(t *testing.T) {
	g := &projectionGraph{fakeGraph: newFakeGraph(), rev: 1}
	task := values.Ref{Kind: "task", ID: "t1"}
	pane := values.Ref{Kind: "pane", ID: "p1"}
	schema := g.schemas["task"]
	schema.Fields = append(schema.Fields, values.Field{Name: "pane", Label: "Pane", Kind: values.FieldRef, RefKind: "pane"})
	g.schemas["task"] = schema
	g.raw[task]["pane"] = pane
	rec, err := g.Load(task)
	if err != nil {
		t.Fatal(err)
	}
	views := NewViewRegistry(nil)
	views.storeComposition("inline-show", &composition{views: views, root: &part{Leaf: values.Map{"viewKey": "show"}}})
	region := values.NewRegion(values.RegionSpec{ID: "task", Kind: values.RegionDetail, ViewKey: "composition",
		ViewParams: values.Map{paramCompositionKey: "inline-show"}, Nav: values.NewNav("tasks", rec.AsSet())})
	page := values.NewPage(values.PageSpec{ID: "page", Reader: g, Regions: []values.Region{region}})
	screen := values.NewScreen(page, "", values.Size{Width: 100, Height: 30})
	projector := NewProjector(views, nil)
	for _, title := range []string{"agent pane", "Renamed pane"} {
		g.raw[pane]["title"] = title
		g.rev++
		if got := jsonOf(t, projector.Project(screen).Root()); !strings.Contains(got, title) {
			t.Fatalf("inline composition did not resolve %q", title)
		}
	}
}

func TestCompositionScopeShellAndSelection(t *testing.T) {
	g := newFakeGraph()
	u := New(g, nil)
	route := values.Route{View: "task-summary"}
	source := values.Map{"from": "record", "withoutRef": values.Map{"from": "query", "kind": "task"}}
	g.add("template", "record.table", values.Map{"root": values.Map{"leaf": values.Map{"viewKey": "table"}}})
	g.add("view.scope", "tasks", values.Map{"source": source})
	g.add("view", "record.summary", values.Map{"templateRef": "label", "variants": []any{
		values.Map{"forKind": "lane", "templateRef": "lane"},
		values.Map{"forKind": "task", "when": `status == "open"`, "templateRef": "open"},
	}})
	for id, label := range map[string]string{"label": "{{title}}", "lane": "Lane {{title}}", "open": "Open {{title}}"} {
		g.add("template", id, values.Map{"root": values.Map{"leaf": label}})
	}
	page, err := u.Open(route)
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Regions()[0].Nav().VisibleItems().Len(); got != 2 {
		t.Fatalf("withoutRef returned %d tasks", got)
	}
	tree := u.Project(u.Mount(page))
	table := false
	for _, node := range tree.Nodes() {
		if node.Kind == "table" && node.ID == values.RegionViewID(0, page.Regions()[0].ID()) {
			table = true
		}
	}
	if !table {
		t.Fatalf("missing native table: %v", tree.Warnings())
	}
	if !strings.Contains(jsonOf(t, tree.Root()), "Open Write ui") {
		t.Fatalf("follower did not project variant: %v", tree.Warnings())
	}
	for _, test := range []struct{ kind, id, want string }{{"task", "t2", "Test ui"}, {"lane", "l1", "Lane sub-ui"}} {
		route.Ref = &values.Ref{Kind: test.kind, ID: test.id}
		page, err = u.Open(route)
		if err != nil {
			t.Fatal(err)
		}
		if page.Record().Ref() != *route.Ref {
			t.Fatalf("source record missing for %v", route.Ref)
		}
		if !strings.Contains(jsonOf(t, u.Project(u.Mount(page)).Root()), test.want) {
			t.Fatalf("missing variant %q", test.want)
		}
	}
}

func TestCompositionRepeatUsesStableOccurrences(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "list", values.Map{"root": values.Map{"repeat": "items", "body": values.Map{"split": []any{
		values.Map{"templateRef": "template:label"}, values.Map{"when": "starStatus", "body": values.Map{"leaf": "★"}},
	}}}})
	g.add("template", "label", values.Map{"root": values.Map{"stack": []any{values.Map{"leaf": "{{id}} {{title}}"}}}})
	views := NewViewRegistry(nil)
	rc := values.RegionConfig{TemplateRef: "list"}
	if err := (&PageAssembler{reader: g, loader: NewLoader(g, nil, views)}).composeRegion(&rc); err != nil {
		t.Fatal(err)
	}
	refs := func(records ...values.Record) []string {
		set := values.NewRecordSet(records, nil)
		node, err := views.Build("composition", values.ViewInput{Set: &set, Params: rc.ViewParams})
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, child := range node.Children {
			ids = append(ids, child.ID)
			if got := len(child.Children); (got == 2) != strings.Contains(jsonOf(t, child), "t1 Write ui") {
				t.Fatalf("wrong condition: %v", child)
			}
		}
		return ids
	}
	a, b := load(t, g, "task", "t1"), load(t, g, "task", "t2")
	before, after := refs(a, b, a), refs(b, a, a)
	if len(before) != 3 || len(after) != 3 || before[0] == before[2] || before[0] != after[1] || before[1] != after[0] || before[2] != after[2] {
		t.Fatalf("unstable IDs: %v to %v", before, after)
	}
}

func TestCompositionRejectsBrokenReferences(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "self", values.Map{"root": values.Map{"leaf": values.Map{"viewKey": "composition"}}})
	if _, err := New(g, nil).loader.OpenConfig(values.PageConfig{Regions: []values.RegionConfig{{TemplateRef: "self"}}}, values.Route{View: "example"}); err == nil || !strings.Contains(err.Error(), "recursive") {
		t.Fatalf("recursive widget: %v", err)
	}
	g.add("template", "a", values.Map{"root": values.Map{"repeat": "items", "body": values.Map{"templateRef": "b"}}})
	for _, test := range []struct{ to, want string }{{"missing", "template:missing"}, {"a", "cyclic"}} {
		g.add("template", "b", values.Map{"root": values.Map{"templateRef": test.to}})
		_, err := New(g, nil).loader.OpenConfig(values.PageConfig{Regions: []values.RegionConfig{{TemplateRef: "a"}}}, values.Route{View: "example"})
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("got %v, want %q", err, test.want)
		}
	}
}

func TestComposedTemplatesPreserveCapabilitiesModesAndFocus(t *testing.T) {
	g := newFakeGraph()
	schema := g.schemas["task"]
	schema.Fields = append(schema.Fields, values.Field{Name: "pane", Label: "Pane", Kind: values.FieldRef, RefKind: "pane"})
	g.schemas["task"] = schema
	task := values.Ref{Kind: "task", ID: "t1"}
	pane := values.Ref{Kind: "pane", ID: "p1"}
	g.raw[task]["pane"] = pane

	g.add("template", "show-leaf", values.Map{"root": values.Map{"leaf": values.Map{"viewKey": "show"}}})
	g.add("template", "cards-leaf", values.Map{"root": values.Map{"leaf": values.Map{"viewKey": "cards"}}})
	g.add("template", "text-leaf", values.Map{"root": values.Map{"leaf": "{{title}}"}})
	g.add("template", "stacked-show", values.Map{"root": values.Map{"stack": []any{
		values.Map{"leaf": "Header {{title}}"},
		values.Map{"templateRef": "show-leaf"},
	}}})
	g.add("template", "when-show", values.Map{"root": values.Map{
		"when": `status == "open"`,
		"body": values.Map{"templateRef": "show-leaf"},
		"else": values.Map{"templateRef": "text-leaf"},
	}})
	g.add("view", "variant-show", values.Map{
		"templateRef": "text-leaf",
		"variants": []any{
			values.Map{"forKind": "task", "templateRef": "stacked-show"},
			values.Map{"forKind": "lane", "templateRef": "cards-leaf"},
		},
	})

	u := New(g, nil)
	hasCap := func(r values.Region, name string) bool {
		return slices.ContainsFunc(r.Capabilities(), func(c values.Capability) bool { return c.Name == name })
	}

	for _, tc := range []struct {
		name, tpl, viewRef string
	}{
		{"stack-wrapping-show", "stacked-show", ""},
		{"when-wrapping-show", "when-show", ""},
		{"variant-resolving-to-show", "", "variant-show"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := values.RegionConfig{
				ID: "details", Kind: values.RegionDetail,
				TemplateRef: tc.tpl, ViewRef: tc.viewRef,
				Source: values.SourceConfig{From: "record"},
			}
			route := values.Route{View: "example", Ref: &task}
			page, err := u.loader.OpenConfig(values.PageConfig{ID: route.View, Regions: []values.RegionConfig{cfg}}, route)
			if err != nil {
				t.Fatal(err)
			}
			region := page.Regions()[0]
			if region.ViewKey() != "composition" {
				t.Fatalf("ViewKey = %q, want composition", region.ViewKey())
			}
			if !region.OwnsLeafFocus() {
				t.Fatal("composed show template lost OwnsLeafFocus")
			}
			if !region.HasViewTrait(values.ViewTraitDetails) {
				t.Fatal("composed show template lost ViewTraitDetails")
			}
			if got := region.ActiveInteractiveViews(); !slices.Equal(got, []string{"show"}) {
				t.Fatalf("ActiveInteractiveViews = %v, want [show]", got)
			}
			for _, capName := range []string{"form.editField", "form.nextField", "details.activate"} {
				if !hasCap(region, capName) {
					t.Fatalf("missing capability %q on %s", capName, tc.name)
				}
			}

			// Navigate to the pane reference field and follow it to confirm details.back appears.
			screen := u.Mount(page)
			rec, _ := region.Selected()
			paneIdx := slices.IndexFunc(rec.DetailFields(), func(f values.Field) bool { return f.Name == "pane" })
			if paneIdx < 0 {
				t.Fatal("pane field not found in DetailFields")
			}
			for range paneIdx {
				cur, _ := screen.Top().Page().FocusedRegion()
				screen = applyProjectionCapability(t, screen, cur, "form.nextField", nil)
			}
			cur, _ := screen.Top().Page().FocusedRegion()
			screen = applyProjectionCapability(t, screen, cur, "details.activate", nil)
			followed, _ := screen.Top().Page().FocusedRegion()
			if !hasCap(followed, "details.back") {
				t.Fatalf("%s missing details.back after following ref", tc.name)
			}
			if got, _ := followed.Selected(); got.Ref() != pane {
				t.Fatalf("followed ref = %v, want %v", got.Ref(), pane)
			}
		})
	}

	// Verify variant switching to cards inherits cards mode, baseMode, and card paging.
	laneRef := values.Ref{Kind: "lane", ID: "l1"}
	laneCfg := values.RegionConfig{
		ID: "lanes", Kind: values.RegionList, ViewRef: "variant-show",
		Source: values.SourceConfig{From: "query", Kind: "lane"},
	}
	lanePage, err := u.loader.OpenConfig(values.PageConfig{ID: "lanes", Regions: []values.RegionConfig{laneCfg}}, values.Route{View: "lanes", Ref: &laneRef})
	if err != nil {
		t.Fatal(err)
	}
	laneRegion := lanePage.Regions()[0]
	if laneRegion.LocalMode() != "cards" || laneRegion.BaseMode() != "browse" {
		t.Fatalf("cards variant mode=%q baseMode=%q, want cards/browse", laneRegion.LocalMode(), laneRegion.BaseMode())
	}
	if !hasCap(laneRegion, "card.flip") {
		t.Fatal("cards variant missing card.flip capability")
	}
}

func TestComposedTreeRetainsOutlineTemplateLabel(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "row-label", values.Map{"root": values.Map{"leaf": "OUTLINE {{title}}"}})
	g.add("template", "wrapped-tree", values.Map{"root": values.Map{"stack": []any{
		values.Map{"leaf": "Section Header"},
		values.Map{"leaf": values.Map{"viewKey": "tree"}},
	}}})
	u := New(g, nil)
	cfg := values.RegionConfig{
		ID: "tasks", Kind: values.RegionList, TemplateRef: "wrapped-tree",
		Source:  values.SourceConfig{From: "query", Kind: "task"},
		Outline: &values.OutlineConfig{DefaultConfig: values.OutlineLevel{TemplateRef: "row-label"}},
	}
	page, err := u.loader.OpenConfig(values.PageConfig{ID: "wrapped-outline", Regions: []values.RegionConfig{cfg}}, values.Route{View: "wrapped-outline"})
	if err != nil {
		t.Fatal(err)
	}
	tree := u.Project(u.Mount(page))
	out := jsonOf(t, tree.Root())
	if !strings.Contains(out, "Section Header") {
		t.Fatalf("missing stack header: %s", out)
	}
	if !strings.Contains(out, "OUTLINE Write ui") || !strings.Contains(out, "OUTLINE Test ui") {
		t.Fatalf("nested tree lost outline templateLabel rendering: %s", out)
	}
}

func TestCompositionRepeatRespectsViewportWindow(t *testing.T) {
	g := newFakeGraph()
	var recs []values.Record
	for i := range 25 {
		id := fmt.Sprintf("item-%02d", i)
		rec := values.NewRecord(values.Ref{Kind: "task", ID: id}, g.schemas["task"], values.Map{"title": fmt.Sprintf("Task %02d", i)}, g, nil)
		recs = append(recs, rec)
	}
	set := values.NewRecordSet(recs, g)
	nav := values.NewNav("Tasks", set)
	// Window height 5 starting at offset 10 -> items 10..14.
	nav = nav.WithViewport(5, 0)
	for range 14 {
		nav, _ = nav.ApplyMotion(values.Motion{Direction: values.DirDown, Unit: values.UnitItem, Count: 1})
	}
	if win := nav.Window(); win.Height != 5 || win.Offset != 10 {
		t.Fatalf("unexpected window setup: %+v", win)
	}

	g.add("template", "row", values.Map{"root": values.Map{"leaf": "Row {{title}}"}})
	g.add("template", "repeat-windowed", values.Map{"root": values.Map{
		"repeat": "items", "body": values.Map{"templateRef": "row"},
	}})
	g.add("template", "repeat-all", values.Map{"root": values.Map{
		"repeat": "items", "all": true, "body": values.Map{"templateRef": "row"},
	}})

	views := NewViewRegistry(nil)
	loader := NewLoader(g, nil, views)

	rcWindowed := values.RegionConfig{TemplateRef: "repeat-windowed"}
	if err := (&PageAssembler{reader: g, loader: loader}).composeRegion(&rcWindowed); err != nil {
		t.Fatal(err)
	}
	windowedNode, err := views.Build("composition", values.ViewInput{Nav: &nav, Params: rcWindowed.ViewParams})
	if err != nil {
		t.Fatal(err)
	}
	if len(windowedNode.Children) != 5 {
		t.Fatalf("windowed repeat projected %d children, want 5", len(windowedNode.Children))
	}
	if got := windowedNode.Children[0].Props["text"]; got != "Row Task 10" {
		t.Fatalf("first visible repeat row = %v, want Row Task 10", got)
	}
	if got := windowedNode.Children[4].Props["text"]; got != "Row Task 14" {
		t.Fatalf("last visible repeat row = %v, want Row Task 14", got)
	}

	rcAll := values.RegionConfig{TemplateRef: "repeat-all"}
	if err := (&PageAssembler{reader: g, loader: loader}).composeRegion(&rcAll); err != nil {
		t.Fatal(err)
	}
	allNode, err := views.Build("composition", values.ViewInput{Nav: &nav, Params: rcAll.ViewParams})
	if err != nil {
		t.Fatal(err)
	}
	if len(allNode.Children) != 25 {
		t.Fatalf("repeat all=true projected %d children, want 25", len(allNode.Children))
	}
}

func TestCompositionViewParamsArePureData(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "show-tpl", values.Map{"root": values.Map{"stack": []any{
		values.Map{"leaf": "{{title}}"},
		values.Map{"leaf": values.Map{"viewKey": "show"}},
	}}})
	u := New(g, nil)
	task := values.Ref{Kind: "task", ID: "t1"}
	cfg := values.RegionConfig{
		ID: "details", Kind: values.RegionDetail, TemplateRef: "show-tpl",
		Source: values.SourceConfig{From: "record"},
	}
	page, err := u.loader.OpenConfig(values.PageConfig{ID: "pure", Regions: []values.RegionConfig{cfg}}, values.Route{View: "pure", Ref: &task})
	if err != nil {
		t.Fatal(err)
	}
	params := page.Regions()[0].ViewParams()
	if _, hasLivePtr := params["composition"]; hasLivePtr {
		t.Fatalf("Region.ViewParams leaked live composition key: %#v", params["composition"])
	}
	if key, ok := params[paramCompositionKey].(string); !ok || key == "" {
		t.Fatalf("Region.ViewParams missing pure-data %q string: %#v", paramCompositionKey, params)
	}
	copied := values.CopyJSONMap(params)
	if _, err := json.Marshal(copied); err != nil {
		t.Fatalf("Region.ViewParams is not pure JSON data: %v", err)
	}
	// A fresh ViewRegistry must be able to project from pure-data ViewParams alone.
	other := NewViewRegistry(nil)
	rec := load(t, g, "task", "t1")
	node, err := other.Build("composition", values.ViewInput{Record: &rec, Params: copied})
	if err != nil {
		t.Fatalf("fresh ViewRegistry failed to build from pure-data ViewParams: %v", err)
	}
	if !strings.Contains(jsonOf(t, node), "Write ui") {
		t.Fatalf("fresh ViewRegistry output missing record title: %+v", node)
	}
}

func TestViewRegistryConcurrentAccess(t *testing.T) {
	g := newFakeGraph()
	g.add("template", "concurrent-tpl", values.Map{"root": values.Map{"stack": []any{
		values.Map{"leaf": "{{title}}"},
		values.Map{"leaf": values.Map{"viewKey": "show"}},
	}}})
	views := NewViewRegistry(nil)
	loader := NewLoader(g, nil, views)
	task := values.Ref{Kind: "task", ID: "t1"}
	cfg := values.PageConfig{
		ID: "concurrent",
		Regions: []values.RegionConfig{{
			ID: "details", Kind: values.RegionDetail, TemplateRef: "concurrent-tpl",
			Source: values.SourceConfig{From: "record"},
		}},
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 10 {
				if j%3 == 0 {
					views.Register(AdapterFunc{
						Name: fmt.Sprintf("custom-%d", id),
						Fn:   func(in values.ViewInput) (ochazukeui.ViewNode, error) { return textNode("x", "ok", ""), nil },
					})
				}
				_ = views.Keys()
				_, _ = views.Lookup("show")
				_ = views.Traits("show")
				if _, err := loader.OpenConfig(cfg, values.Route{View: "concurrent", Ref: &task}); err != nil {
					t.Errorf("concurrent OpenConfig failed: %v", err)
				}
			}
		}(i)
	}
	wg.Wait()
}

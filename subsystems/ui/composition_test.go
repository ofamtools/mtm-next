package ui

import (
	"slices"
	"strings"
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
	for _, tt := range []struct{ template, viewRef, want string }{
		{"nested", "", "tree"},
		{"mixed-root", "", "composition"},
		{"", "variant", "composition"},
		{"repeat-tree", "", "composition"},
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
		if region.ViewKey() != tt.want {
			t.Fatalf("region view = %q, want %q", region.ViewKey(), tt.want)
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
			t.Fatalf("%s style = %v, rows = %d, inline input = %v", tt.want, node.Props["guideStyle"], len(rows), node.Facts["inlineInput"])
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
	rc := values.RegionConfig{TemplateRef: "guarded-repeat"}
	if err := (&PageAssembler{reader: g}).composeRegion(&rc); err != nil {
		t.Fatal(err)
	}
	open, done := load(t, g, "task", "t1"), load(t, g, "task", "t2")
	set := values.NewRecordSet([]values.Record{open, done}, nil)
	project := func(rec values.Record) ochazukeui.ViewNode {
		t.Helper()
		node, err := buildComposition(values.ViewInput{Record: &rec, Set: &set, Params: rc.ViewParams})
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
	c := &composition{views: views, root: &part{Leaf: values.Map{"viewKey": "show"}}}
	region := values.NewRegion(values.RegionSpec{ID: "task", Kind: values.RegionDetail, ViewKey: "composition",
		ViewParams: values.Map{"composition": c}, Nav: values.NewNav("tasks", rec.AsSet())})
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
	rc := values.RegionConfig{TemplateRef: "list"}
	if err := (&PageAssembler{reader: g}).composeRegion(&rc); err != nil {
		t.Fatal(err)
	}
	refs := func(records ...values.Record) []string {
		set := values.NewRecordSet(records, nil)
		node, err := buildComposition(values.ViewInput{Set: &set, Params: rc.ViewParams})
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

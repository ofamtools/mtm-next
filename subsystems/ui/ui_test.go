package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// ---- fake graph ---------------------------------------------------------------

type fakeGraph struct {
	schemas map[string]values.Schema
	raw     map[values.Ref]values.Map
	order   []values.Ref
	edges   map[values.Ref][]values.Ref
}

func newFakeGraph() *fakeGraph {
	g := &fakeGraph{
		schemas: map[string]values.Schema{
			"task": {Kind: "task", Title: "Task", Plural: "Tasks", Fields: []values.Field{
				{Name: "title", Label: "Title", Kind: values.FieldText},
				{Name: "status", Label: "Status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open", Label: "Open"}, {Value: "done", Label: "Done"}}},
				{Name: "starStatus", Label: "Star", Kind: values.FieldChoice},
			}},
			"pane": {Kind: "pane", Title: "Pane", Plural: "Panes", Fields: []values.Field{{Name: "title", Kind: values.FieldText}}},
			"lane": {Kind: "lane", Title: "Lane", Plural: "Lanes", Fields: []values.Field{{Name: "title", Kind: values.FieldText}, {Name: "laneStatus", Kind: values.FieldChoice}}},
		},
		raw:   map[values.Ref]values.Map{},
		edges: map[values.Ref][]values.Ref{},
	}
	g.add("task", "t1", values.Map{"title": "Write ui", "status": "open", "starStatus": "starred", "createdAt": "2026-12-06", "extraNote": "x"})
	g.add("task", "t2", values.Map{"title": "Test ui", "status": "done", "pinStatus": "pinned", "snoozedUntil": "tomorrow"})
	g.add("pane", "p1", values.Map{"title": "agent pane", "agentState": "needs_input"})
	g.add("lane", "l1", values.Map{"title": "sub-ui lane", "laneStatus": "running", "done": 2, "total": 4})
	g.add("ui.page", "pg1", values.Map{"title": "Dash"})
	g.edges[values.Ref{Kind: "pane", ID: "p1"}] = []values.Ref{{Kind: "lane", ID: "l1"}, {Kind: "ui.page", ID: "pg1"}}
	return g
}

func (g *fakeGraph) add(kind, id string, raw values.Map) {
	ref := values.Ref{Kind: kind, ID: id}
	g.raw[ref] = raw
	g.order = append(g.order, ref)
}

func (g *fakeGraph) Load(ref values.Ref) (values.Record, error) {
	raw, ok := g.raw[ref]
	if !ok {
		return values.Record{}, fmt.Errorf("no %s", ref)
	}
	return values.NewRecord(ref, g.schemas[ref.Kind], raw, g, nil), nil
}

func (g *fakeGraph) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var out []values.Record
	for _, ref := range g.order {
		if spec.Kind == "" || ref.Kind == spec.Kind {
			rec, _ := g.Load(ref)
			out = append(out, rec)
		}
	}
	return spec.SelectRecords(out, g), nil
}

func (g *fakeGraph) Related(from values.Ref, kind string) ([]values.Record, error) {
	var out []values.Record
	for _, to := range g.edges[from] {
		if to.Kind == kind {
			rec, _ := g.Load(to)
			out = append(out, rec)
		}
	}
	return out, nil
}

func (g *fakeGraph) Schema(kind string) (values.Schema, bool) { s, ok := g.schemas[kind]; return s, ok }
func (g *fakeGraph) Rev() int64                               { return 1 }

type mapSettings map[string]any

func (m mapSettings) String(k, fb string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return fb
}
func (m mapSettings) Bool(k string, fb bool) bool {
	if v, ok := m[k].(bool); ok {
		return v
	}
	return fb
}
func (m mapSettings) Int(k string, fb int) int {
	if v, ok := m[k].(int); ok {
		return v
	}
	return fb
}

func setup(t *testing.T) (*fakeGraph, *ViewRegistry, *Loader, *Projector) {
	t.Helper()
	g := newFakeGraph()
	views := NewViewRegistry(NewDecoratorRegistry())
	return g, views, NewLoader(g, nil, views), NewProjector(views, nil)
}

func load(t *testing.T, g *fakeGraph, kind, id string) values.Record {
	t.Helper()
	rec, err := g.Load(values.Ref{Kind: kind, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func jsonOf(t *testing.T, n ochazukeui.ViewNode) string {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("node %s does not marshal: %v", n.ID, err)
	}
	return string(b)
}

func findNode(n ochazukeui.ViewNode, id string) (ochazukeui.ViewNode, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if f, ok := findNode(c, id); ok {
			return f, true
		}
	}
	return ochazukeui.ViewNode{}, false
}

// ---- adapters -----------------------------------------------------------------

func TestEveryAdapterBuildsValidNode(t *testing.T) {
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")
	pane := load(t, g, "pane", "p1")
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	nav := values.NewNav("Tasks", set)
	wantKinds := map[string]string{
		"composition": ochazukeui.KindText,
		"swatch-grid": ochazukeui.KindScroll,
		"show":        ochazukeui.KindScroll, "edit": ochazukeui.KindForm, "table": ochazukeui.KindTable,
		"tree": ochazukeui.KindTree, "grouped": ochazukeui.KindTree, "tabs": ochazukeui.KindTabs,
		"chips": ochazukeui.KindHStack, "picker": ochazukeui.KindTable, "markdown": ochazukeui.KindScroll,
		"rich": ochazukeui.KindVStack, "cards": ochazukeui.KindScroll, "screen": ochazukeui.KindTerminal,
		"confirm": ochazukeui.KindCard, "help": ochazukeui.KindTable, "inspect": ochazukeui.KindTree,
		"code": ochazukeui.KindMarkdown, "diff": ochazukeui.KindVStack, "composer": ochazukeui.KindVStack,
		"toast": ochazukeui.KindCard, "theme-samples": ochazukeui.KindHStack,
		"query-editor": ochazukeui.KindVStack, "sections": ochazukeui.KindScroll,
		"stored_page": ochazukeui.KindScroll, "record-markdown": ochazukeui.KindScroll, "record-header": ochazukeui.KindVStack,
		"relation-graph": ochazukeui.KindVStack, "approval-queue": ochazukeui.KindTable, "approval-detail": ochazukeui.KindScroll,
		"paint": ochazukeui.KindVStack, "studio-preview": ochazukeui.KindVStack, "layout-canvas": ochazukeui.KindVStack,
		"text": ochazukeui.KindText, "badge": ochazukeui.KindText, "field": ochazukeui.KindText,
		"divider": ochazukeui.KindText, "content-stack": ochazukeui.KindVStack, "swatch-strip": ochazukeui.KindText,
		"collection-count": ochazukeui.KindText, "keyboard": ochazukeui.KindScroll,
		"field-chips": ochazukeui.KindText, "field-pills": ochazukeui.KindText,
		"field-items": ochazukeui.KindText, "field-entries": ochazukeui.KindText,
		"selector.autocomplete": ochazukeui.KindVStack, "primitive.input": ochazukeui.KindVStack, "quick-add": ochazukeui.KindVStack,
		"primitive.glyph": ochazukeui.KindText, "primitive.label": ochazukeui.KindText, "primitive.badge": ochazukeui.KindText,
		"primitive.check": ochazukeui.KindText, "primitive.button": ochazukeui.KindText, "primitive.link": ochazukeui.KindText,
		"mockup_neon_a": ochazukeui.KindScroll, "mockup_neon_b": ochazukeui.KindScroll,
		"mockup_opus": ochazukeui.KindScroll, "mockup_fable": ochazukeui.KindScroll,
		"dir.list":   ochazukeui.KindTable,
		"md.heading": ochazukeui.KindMarkdown, "md.bullet": ochazukeui.KindMarkdown, "md.numbered": ochazukeui.KindMarkdown,
		"md.paragraph": ochazukeui.KindMarkdown, "md.checklistItem": ochazukeui.KindMarkdown, "md.link": ochazukeui.KindMarkdown,
		"md.code": ochazukeui.KindMarkdown, "md.quote": ochazukeui.KindMarkdown, "md.divider": ochazukeui.KindMarkdown,
	}
	if got := views.Keys(); len(got) != len(wantKinds) {
		t.Fatalf("registered adapters = %v, want %d", got, len(wantKinds))
	}
	draft, err := nav.QueryDraft(values.QueryFilter, []string{"title", "status"}, false)
	if err != nil {
		t.Fatal(err)
	}
	for key, kind := range wantKinds {
		in := values.ViewInput{Query: &draft, Record: &rec, Nav: &nav, Decorators: []string{"flag_gutter"}, Params: values.Map{
			"diff":    "@@\n+a\n-b",
			"samples": []map[string]any{{"label": "Text", "node": ochazukeui.ViewNode{Kind: ochazukeui.KindText}}},
		}}
		if key == "composition" {
			in.Params["composition"] = &composition{root: &part{Leaf: "{{title}}"}}
		}
		if key == "screen" {
			in.Record = &pane
		}
		switch key {
		case "selector.autocomplete":
			in.Params["values"] = []any{"Ready", "Waiting"}
		case "primitive.input":
			in.Params["value"] = "First line\nSecond line"
		case "primitive.glyph":
			in.Params["symbol"] = "◆"
		case "primitive.badge":
			in.Params["label"] = "Ready"
		case "primitive.check":
			in.Params["label"] = "Require QA"
			in.Params["checked"] = true
		case "primitive.button":
			in.Params["label"] = "Start Pipeline"
			in.Params["command"] = "pipeline.start"
		case "primitive.link":
			in.Params["label"] = "Back"
			in.Params["command"] = "route.back"
		case "md.link":
			in.Params["href"] = "task:t1"
			in.Params["text"] = "Open task"
		case "dir.list":
			file := values.NewRecord(values.Ref{Kind: "file", ID: "/tmp/example.txt"}, values.Schema{}, values.Map{
				"title": "example.txt", "uri": "/tmp/example.txt", "type": "file",
			}, nil, nil)
			files := values.NewNav("Files", values.NewRecordSet([]values.Record{file}, nil))
			in.Record, in.Nav = &file, &files
		default:
			in.Params["text"] = "Example"
		}
		n, err := views.Build(key, in)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if n.Kind != kind {
			t.Errorf("%s: kind = %q, want %q", key, n.Kind, kind)
		}
		jsonOf(t, n)
	}
}

func TestShowRendersEveryFieldInEveryLayout(t *testing.T) {
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")
	for _, layout := range []string{"details", "classic", "ledger", "stacked"} {
		n, err := views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{"layout": layout}})
		if err != nil {
			t.Fatal(err)
		}
		got := n.Props["fieldNames"].([]string)
		for _, f := range rec.Fields() {
			if !slices.Contains(got, f.Name) {
				t.Errorf("%s: field %s omitted", layout, f.Name)
			}
		}
		var count int
		var visit func(ochazukeui.ViewNode)
		visit = func(node ochazukeui.ViewNode) {
			if _, ok := node.Facts["field"]; ok {
				count++
			}
			for _, child := range node.Children {
				visit(child)
			}
		}
		visit(n)
		if count != len(rec.Fields()) {
			t.Errorf("%s: %d properties for %d fields", layout, count, len(rec.Fields()))
		}
	}
	if _, err := views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{"layout": "nope"}}); err == nil {
		t.Error("unknown layout should fail")
	}
}

func TestEditFormHasEveryField(t *testing.T) {
	g, views, _, _ := setup(t)
	rec := load(t, g, "task", "t1")
	n, err := views.Build("edit", values.ViewInput{Record: &rec})
	if err != nil {
		t.Fatal(err)
	}
	specs := n.Props["fields"].([]core.ParamSpec)
	if len(specs) != len(rec.Fields()) {
		t.Fatalf("form has %d fields, record has %d", len(specs), len(rec.Fields()))
	}
	for i, f := range rec.Fields() {
		if specs[i].Name != f.Name {
			t.Errorf("field %d = %s, want %s", i, specs[i].Name, f.Name)
		}
	}
	if specs[1].Name != "status" || len(specs[1].Enum) != 2 {
		t.Errorf("choice field lost its enum: %+v", specs[1])
	}
}

func TestTableColumnsRowsDecoratorsAndFilter(t *testing.T) {
	g, views, _, _ := setup(t)
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	n, err := views.Build("table", values.ViewInput{Set: &set, Decorators: []string{"flag_gutter"}, Params: values.Map{"id": "tbl"}})
	if err != nil {
		t.Fatal(err)
	}
	if n.Filter == nil || n.Filter.ID != "tbl" {
		t.Fatal("table must declare a filter spec")
	}
	cols := n.Props["columns"].([]string)
	if cols[0] != "flags" || !slices.Contains(cols, "extraNote") || !slices.Contains(cols, "pinStatus") {
		t.Errorf("columns = %v: want flags plus the union of fields", cols)
	}
	rows := n.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 2 || rows[0].Cells[0] != "★" {
		t.Errorf("rows = %+v", rows)
	}
}

func TestGroupedAndRichUseNavGroups(t *testing.T) {
	g, views, _, _ := setup(t)
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	nav := values.NewGroupedNav("by status", set.GroupBy("status")...)
	n, _ := views.Build("grouped", values.ViewInput{Nav: &nav})
	nodes := n.Props["nodes"].([]ochazukeui.TreeNode)
	if len(nodes) != 2 || nodes[0].Label != "open" || len(nodes[0].Children) != 1 {
		t.Errorf("grouped nodes = %+v", nodes)
	}
	rich, _ := views.Build("rich", values.ViewInput{Nav: &nav, Params: values.Map{"id": "r"}})
	if rich.Children[0].Kind != ochazukeui.KindTree || rich.Children[1].Kind != ochazukeui.KindScroll {
		t.Fatalf("rich children = %s, %s", rich.Children[0].Kind, rich.Children[1].Kind)
	}
	card := rich.Children[1].Children[0]
	if card.Kind != ochazukeui.KindCard || card.Props["seam"] != "collapsed" {
		t.Errorf("cards unit = %+v", card)
	}
}

func TestChipsPickerAndDiff(t *testing.T) {
	g, views, _, _ := setup(t)
	g.raw[values.Ref{Kind: "task", ID: "t1"}]["description"] = "Build the view"
	set, _ := g.Query(values.QuerySpec{Kind: "task"})
	chips, _ := views.Build("chips", values.ViewInput{Set: &set, Params: values.Map{"field": "status"}})
	if len(chips.Children) != 2 || chips.Children[0].Badges[0].Text != "1" {
		t.Errorf("chips = %+v", chips.Children)
	}
	picker, err := views.Build("picker", values.ViewInput{Set: &set, Hints: values.NewHintManager("w")})
	if err != nil {
		t.Fatal(err)
	}
	if cols, _ := picker.Props["columns"].([]string); !slices.Equal(cols, []string{"label", "desc"}) {
		t.Errorf("default picker columns = %v, want [label desc]", cols)
	}
	if refs, _ := picker.Props["rowRefs"].([]string); !slices.Equal(refs, []string{"task:t1", "task:t2"}) {
		t.Errorf("picker refs = %v", refs)
	}
	rows, _ := picker.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 2 || len(rows[0].Cells) != 2 || len(rows[1].Cells) != 2 {
		t.Fatalf("expected two picker rows with two cells each when no badge field or showHints, got %+v", rows)
	}
	if !slices.Equal(rows[0].Cells, []any{"Write ui", "Build the view"}) ||
		!slices.Equal(rows[1].Cells, []any{"Test ui", "task:t2"}) {
		t.Errorf("picker labels and descriptions = %v, %v", rows[0].Cells, rows[1].Cells)
	}

	hinted, err := views.Build("picker", values.ViewInput{
		Set:    &set,
		Hints:  values.NewHintManager("w"),
		Params: values.Map{"showHints": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cols, _ := hinted.Props["columns"].([]string); !slices.Equal(cols, []string{"label", "desc", "badge"}) {
		t.Errorf("hinted picker columns = %v", cols)
	}
	hintRows, _ := hinted.Props["rows"].([]ochazukeui.TableRowSpec)
	firstBadge, secondBadge := hintRows[0].Cells[2], hintRows[1].Cells[2]
	if firstBadge == "" || secondBadge == "" || firstBadge == "w" || secondBadge == "w" || firstBadge == secondBadge {
		t.Errorf("picker hints must be distinct and unreserved, got %v and %v", firstBadge, secondBadge)
	}

	g.raw[values.Ref{Kind: "task", ID: "t1"}]["keys"] = "g f"
	keySet, _ := g.Query(values.QuerySpec{Kind: "task"})
	keyPicker, err := views.Build("picker", values.ViewInput{Set: &keySet, Params: values.Map{"badgeField": "keys"}})
	if err != nil {
		t.Fatal(err)
	}
	if cols, _ := keyPicker.Props["columns"].([]string); !slices.Equal(cols, []string{"label", "desc", "key"}) {
		t.Errorf("keyPicker columns = %v", cols)
	}
	keyRows, _ := keyPicker.Props["rows"].([]ochazukeui.TableRowSpec)
	if keyRows[0].Cells[2] != "g f" || keyRows[1].Cells[2] != "" {
		t.Errorf("keyPicker keys = %v, %v", keyRows[0].Cells[2], keyRows[1].Cells[2])
	}

	g.raw[values.Ref{Kind: "task", ID: "t1"}]["keys"] = nil
	g.raw[values.Ref{Kind: "task", ID: "t2"}]["count"] = 7
	countSet, _ := g.Query(values.QuerySpec{Kind: "task"})
	countPicker, err := views.Build("picker", values.ViewInput{Set: &countSet})
	if err != nil {
		t.Fatal(err)
	}
	countRows, _ := countPicker.Props["rows"].([]ochazukeui.TableRowSpec)
	if countRows[0].Cells[2] != "" || countRows[1].Cells[2] != "7" {
		t.Errorf("auto-detected count badges = %v, %v", countRows[0].Cells[2], countRows[1].Cells[2])
	}
	diff, _ := views.Build("diff", values.ViewInput{Params: values.Map{"diff": "+a\n-b"}})
	if diff.Children[0].Tone != "success" || diff.Children[1].Tone != "error" {
		t.Errorf("diff tones = %s %s", diff.Children[0].Tone, diff.Children[1].Tone)
	}
}

func TestRegisterCustomAdapter(t *testing.T) {
	_, views, _, _ := setup(t)
	views.Register(AdapterFunc{Name: "mine", Fn: func(values.ViewInput) (ochazukeui.ViewNode, error) {
		return textNode("m", "hi", ""), nil
	}})
	if n, err := views.Build("mine", values.ViewInput{}); err != nil || n.ID != "m" {
		t.Fatalf("custom adapter: %v %+v", err, n)
	}
	if _, err := views.Build("missing", values.ViewInput{}); err == nil {
		t.Error("missing adapter should fail")
	}
}

// ---- decorators ---------------------------------------------------------------

func TestDecoratorRegistry(t *testing.T) {
	g := newFakeGraph()
	d := NewDecoratorRegistry()
	if got := d.Keys(); !slices.Equal(got, []string{"approval_badge", "conflict_gutter", "dirty_gutter", "flag_gutter", "lane_bars", "lane_strip", "needs_me_strip", "status_badge", "verb_kind"}) {
		t.Fatalf("keys = %v", got)
	}
	cases := []struct {
		key, kind, id string
		want          []string
	}{
		{"flag_gutter", "task", "t1", []string{"★"}},
		{"flag_gutter", "task", "t2", []string{"▲", ""}},
		{"lane_strip", "lane", "l1", []string{"running"}},
		{"lane_bars", "lane", "l1", []string{"▰▰▱▱ 2/4"}},
		{"needs_me_strip", "pane", "p1", []string{"needs you"}},
		{"needs_me_strip", "task", "t1", nil},
	}
	for _, c := range cases {
		rec := load(t, g, c.kind, c.id)
		var got []string
		for _, b := range d.Decorate([]string{c.key, "unknown"}, rec) {
			got = append(got, b.Text)
			if b.Tone == "" {
				t.Errorf("%s: badge %q has no tone", c.key, b.Text)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s(%s) = %v, want %v", c.key, c.id, got, c.want)
		}
	}
	snoozed := d.Decorate([]string{"flag_gutter"}, load(t, g, "task", "t2"))
	if len(snoozed) != 2 || snoozed[1].Text != "" || snoozed[1].Tone != "status.snoozed" {
		t.Fatalf("snoozed signal must retain its semantic glyph slot: %+v", snoozed)
	}
}

// ---- pages and projection -----------------------------------------------------

func TestOpenIndexSplitsListAndFollowingDetail(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	regions := page.Regions()
	if len(regions) != 2 || regions[1].Follows() != regions[0].ID() || page.Title() != "Tasks" {
		t.Fatalf("index regions = %+v", regions)
	}
	tree := proj.Project(loader.Mount(page))
	body, ok := findNode(tree.Root(), "z0/regions")
	if !ok || body.Kind != ochazukeui.KindSplit {
		t.Fatalf("index body = %+v", body.Kind)
	}
	detail, _ := findNode(tree.Root(), "z0/"+regions[1].ID()+"/view")
	if detail.Ref == nil || detail.Ref.ID != "t1" || detail.Facts["view"] != "show" {
		t.Errorf("detail follows the first row: %+v", detail.Ref)
	}
	if tree.FocusID() != "z0/"+regions[0].ID()+"/view" {
		t.Errorf("focus = %s", tree.FocusID())
	}
	if _, ok := findNode(tree.Root(), "tabs"); !ok {
		t.Error("base layer has no tab strip")
	}
	if trail, _ := findNode(tree.Root(), "trail"); !strings.Contains(trail.Props["text"].(string), "Write ui") {
		t.Errorf("trail = %v", trail.Props["text"])
	}
}

func TestOpenRecordViews(t *testing.T) {
	_, _, loader, proj := setup(t)
	cases := map[string]values.Ref{"show": {Kind: "task", ID: "t1"}, "edit": {Kind: "task", ID: "t1"}, "screen": {Kind: "pane", ID: "p1"}, "markdown": {Kind: "task", ID: "t1"}, "inspect": {Kind: "task", ID: "t2"}}
	for view, ref := range cases {
		page, err := loader.Open(values.Route{View: view, Ref: &ref})
		if err != nil {
			t.Fatalf("%s: %v", view, err)
		}
		if len(page.Regions()) != 1 || page.Record().Ref() != ref {
			t.Fatalf("%s: page = %+v", view, page)
		}
		tree := proj.Project(loader.Mount(page))
		if len(tree.Warnings()) > 0 {
			t.Errorf("%s: warnings %v", view, tree.Warnings())
		}
	}
	if _, err := loader.Open(values.Route{View: "nothing"}); err == nil {
		t.Error("route with no opener and no record should fail")
	}
}

func TestTabHostProjectsSelectedChildWithLocalScrollKey(t *testing.T) {
	_, _, loader, projector := setup(t)
	page, err := loader.Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	nav, host := page.Regions()[0], page.Regions()[1]
	screen := loader.Mount(page)
	view := func(screen values.Screen) ochazukeui.ViewNode {
		t.Helper()
		host, _ := screen.Top().Page().RegionByID(host.ID())
		child, ok := host.InnerTabs().ActivePage()
		if !ok {
			t.Fatal("inner tab host is empty")
		}
		region, _ := child.FocusedRegion()
		id := values.InnerRegionPrefix(values.RegionNodeID(0, host.ID())) + region.ID() + "/view"
		node, ok := findNode(projector.Project(screen).Root(), id)
		if !ok {
			t.Fatalf("no nested view at %s", id)
		}
		return node
	}
	home := view(screen)
	if got := home.Facts["view"]; got != "cards" {
		t.Fatalf("initial inner view = %v, want cards", got)
	}
	if pty := screen.MountedResources(); len(pty) != 0 {
		t.Fatalf("Home mounted an unexpected PTY: %+v", pty)
	}

	screen = screen.UpdateRegion(nav.ID(), func(r values.Region) values.Region {
		return r.Move(values.Motion{Direction: values.DirUp, Unit: values.UnitItem, Count: 1})
	})
	nav, _ = screen.Top().Page().RegionByID(nav.ID())
	var open values.Capability
	for _, capability := range nav.Capabilities() {
		if capability.Name == "region.openTab" {
			open = capability
			break
		}
	}
	if open.Apply == nil {
		t.Fatal("nav did not offer inner tab open")
	}
	state := open.Apply(values.NewRunState(screen, nil), nil)
	next, action, invoked := state.TakeInvocation()
	if !invoked || action.Verb != "portal.attachLive" {
		t.Fatalf("selected Live row dispatched %q, want portal.attachLive", action.Verb)
	}
	row, _ := nav.Selected()
	state = open.Apply(next, values.Args{"view": row.DefaultRoute().View})
	if state.Err() != nil {
		t.Fatal(state.Err())
	}
	terminal := view(state.Screen())
	if got := terminal.Facts["view"]; got != "screen" {
		t.Fatalf("selected inner view = %v, want screen", got)
	}
	if pty := state.Screen().MountedResources(); len(pty) != 1 || pty[0].PaneID != "p1" {
		t.Fatalf("Live did not mount pane p1: %+v", pty)
	}
	if terminal.Props["scrollKey"] == home.Props["scrollKey"] {
		t.Errorf("scroll key shared across child views: %v", home.Props["scrollKey"])
	}
}

func TestOpenRich(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, err := loader.Open(values.Route{View: "rich", Params: values.Map{"kind": "task", "groupBy": "status"}})
	if err != nil {
		t.Fatal(err)
	}
	tree := proj.Project(loader.Mount(page))
	n, _ := findNode(tree.Root(), "z0/"+page.Regions()[0].ID()+"/view")
	if n.Facts["view"] != "rich" || len(n.Children) != 2 {
		t.Errorf("rich = %+v", n)
	}
}

func overlayScreen(t *testing.T, loader *Loader) values.Screen {
	t.Helper()
	base, _ := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	ref := values.Ref{Kind: "task", ID: "t2"}
	modal, _ := loader.Open(values.Route{View: "edit", Ref: &ref})
	return loader.Mount(base).Push(modal)
}

func TestOverlayIsolatesContextChain(t *testing.T) {
	_, _, loader, proj := setup(t)
	tree := proj.Project(overlayScreen(t, loader))
	overlay, ok := findNode(tree.Root(), "z1")
	if !ok || overlay.Kind != ochazukeui.KindOverlay || overlay.Facts["isolate"] != true {
		t.Fatalf("z1 overlay = %+v", overlay)
	}
	if !strings.HasPrefix(tree.FocusID(), "z1/") {
		t.Fatalf("focus %s should be inside the top layer", tree.FocusID())
	}
	var scopes []string
	for _, f := range tree.ContextChain() {
		scopes = append(scopes, f.Scope)
	}
	if !slices.Contains(scopes, "trait.overlay") {
		t.Errorf("chain has no overlay frame: %v", scopes)
	}
	if !slices.Equal(scopes[len(scopes)-2:], []string{"screen", "app"}) {
		t.Errorf("chain leaks past the overlay: %v", scopes)
	}
	for _, frame := range tree.ContextChain() {
		if strings.HasPrefix(frame.NodeID, "z0/") {
			t.Errorf("chain contains a background node: %+v", frame)
		}
	}
}

func TestToastsAndChordPaintAfterLayers(t *testing.T) {
	_, _, loader, proj := setup(t)
	screen := overlayScreen(t, loader).
		Notify(values.Toast{Message: "saved", Tone: "success"}).
		Notify(values.Toast{Message: "odd", Tone: "weird"}).
		WithChord(values.Chord{}.Extend("g", nil, nil))
	tree := proj.Project(screen)
	kids := tree.Root().Children
	ids := make([]string, len(kids))
	for i, k := range kids {
		ids[i] = k.ID
	}
	if !slices.Equal(ids, []string{"z0/page", "z1", "chord", "toasts"}) {
		t.Fatalf("root order = %v", ids)
	}
	toasts := kids[3]
	if toasts.Children[0].Tone != "success" || toasts.Children[1].Tone != "info" {
		t.Errorf("toast tones = %s, %s", toasts.Children[0].Tone, toasts.Children[1].Tone)
	}
	for _, n := range (viewtree.New(toasts, "", nil, nil, screen)).Nodes() {
		if n.Focusable {
			t.Errorf("toast node %s is focusable", n.ID)
		}
	}
}

func TestFilterInputTakesFocus(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, _ := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	listID := page.Regions()[0].ID()
	screen := loader.Mount(page).UpdateRegion(listID, func(r values.Region) values.Region {
		return r.OpenFilter().UpdateInput(func(in values.TextInput) values.TextInput {
			return in.Insert("Test")
		})
	})
	tree := proj.Project(screen)
	if tree.FocusID() != "z0/"+listID+"/input" {
		t.Errorf("focus = %s", tree.FocusID())
	}
	table, _ := findNode(tree.Root(), "z0/"+listID+"/view")
	if rows := table.Props["rows"].([]ochazukeui.TableRowSpec); len(rows) != 1 {
		t.Errorf("filter keeps %d rows, want 1", len(rows))
	}
}

func TestTreeInlineInputPreservesHierarchyAndRowStyle(t *testing.T) {
	closed := false
	nodes := []ochazukeui.TreeNode{
		{Label: "Root", Children: []ochazukeui.TreeNode{
			{Label: "Selected", Icon: "◇", Tone: "match", Expanded: &closed,
				Children: []ochazukeui.TreeNode{{Label: "Hidden"}}},
		}},
		{Label: "Other"},
	}
	draft := ochazukeui.TreeNode{Label: "Live▌"}
	row := 1
	replaced, offset := placeTreeInput(nodes, &row, "replace", draft)
	if got := replaced[0].Children[0]; offset != 0 || got.Label != draft.Label ||
		got.Icon != "◇" || got.Tone != "match" || got.Expanded != &closed || len(got.Children) != 1 {
		t.Fatalf("replacement changed the selected row's style or hierarchy: %+v, offset %d", got, offset)
	}
	row = 1
	inserted, offset := placeTreeInput(nodes, &row, "child", draft)
	if got := inserted[0].Children[0]; offset != 1 || got.Expanded != nil ||
		len(got.Children) != 1 || got.Children[0].Label != draft.Label {
		t.Fatalf("draft child of folded row: %+v, offset %d", got, offset)
	}
	original := nodes[0].Children[0]
	if original.Label != "Selected" || original.Expanded != &closed || closed || original.Children[0].Label != "Hidden" {
		t.Fatalf("preview changed its source nodes: %+v", original)
	}
}

func TestTerminalBadgesSetting(t *testing.T) {
	_, views, loader, _ := setup(t)
	ref := values.Ref{Kind: "pane", ID: "p1"}
	page, err := loader.Open(values.Route{View: "terminal", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page).WithTerminalBuffer(
		values.NewTerminalBuffer(ref.ID, []string{"shell output"}, nil, nil, values.Size{Width: 40, Height: 6}).
			WithStatus("Shell", true, "", ""),
	)
	region := page.Regions()[0]
	for _, enabled := range []bool{true, false} {
		projector := NewProjector(views, mapSettings{"terminal.badges": enabled})
		tree := projector.Project(screen)
		panel, found := findNode(tree.Root(), values.RegionNodeID(0, region.ID()))
		if !found || (len(panel.Badges) > 0) != enabled {
			t.Fatalf("terminal.badges=%t, panel badges=%+v", enabled, panel.Badges)
		}
		node, _ := findNode(tree.Root(), values.RegionViewID(0, region.ID()))
		if node.Kind != ochazukeui.KindTerminal || !slices.Equal(node.Props["lines"].([]string), []string{"shell output"}) {
			t.Fatalf("terminal.badges=%t changed the terminal output: %+v", enabled, node)
		}
	}
}

func TestFocusPreviewUsesFrameworkPresetMetadata(t *testing.T) {
	graph, views, _, _ := setup(t)
	presets := ochazukeui.FocusColorPresets()
	options := make([]string, len(presets))
	for i, preset := range presets {
		options[i] = preset.Name
	}
	graph.add("setting", "focus.color", values.Map{"options": options, "value": options[0]})
	page, err := NewLoader(graph, nil, views).Open(values.Route{View: "focus_preview"})
	if err != nil {
		t.Fatal(err)
	}
	region, _ := page.FocusedRegion()
	rows := region.Nav().VisibleItems().Items()
	if len(rows) != len(presets) {
		t.Fatalf("selector has %d rows, framework supplies %d", len(rows), len(presets))
	}
	for i, preset := range presets {
		row := rows[i]
		if row.Field("id").DisplayText() != preset.Name || row.Title() != preset.Label ||
			row.Field("description").DisplayText() != preset.Description {
			t.Errorf("row %d = %v, want %v", i+1, row.Raw(), preset.Name)
		}
	}
}

func TestTableInlineQueryHeaderSetting(t *testing.T) {
	graph, views, loader, _ := setup(t)
	page, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	listRegion := page.Regions()[0]
	detailRegion := page.Regions()[1]
	screen := loader.Mount(page)

	inlineProj := NewProjector(views, mapSettings{"table.queryHeader": "inline"})
	inlineTree := inlineProj.Project(screen)
	header, found := findNode(inlineTree.Root(), values.RegionNodeID(0, listRegion.ID())+"/query-header")
	if !found || header.Kind != ochazukeui.KindText {
		t.Fatalf("expected inline query header above main table, got found=%t node=%+v", found, header)
	}
	runs, ok := header.Props["runs"].([]ochazukeui.InlineRun)
	if !ok || len(runs) == 0 {
		t.Fatalf("expected inline runs on query header, got %#v", header.Props["runs"])
	}
	var text strings.Builder
	for _, r := range runs {
		text.WriteString(r.Text)
	}
	for _, want := range []string{"#f: Filter (archiveStatus)", "#s: Sort (none)", "#g: Group (none)", "#v: Show/Hide (all)", "[g f/s/b/v]"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("inline query header %q missing %q", text.String(), want)
		}
	}
	if _, foundDetail := findNode(inlineTree.Root(), values.RegionNodeID(0, detailRegion.ID())+"/query-header"); foundDetail {
		t.Fatal("show detail table should not render collection query header")
	}

	overlayPage, err := loader.Open(values.Route{View: "palette"})
	if err != nil {
		t.Fatal(err)
	}
	overlayScreen := screen.Push(overlayPage)
	overlayTree := inlineProj.Project(overlayScreen)
	if _, foundOverlay := findNode(overlayTree.Root(), values.RegionNodeID(1, overlayPage.Regions()[0].ID())+"/query-header"); foundOverlay {
		t.Fatal("overlay picker should not render inline query header")
	}

	for _, mode := range []string{"modal", "hidden"} {
		suppressed := NewProjector(views, mapSettings{"table.queryHeader": mode}).Project(screen)
		if _, exists := findNode(suppressed.Root(), values.RegionNodeID(0, listRegion.ID())+"/query-header"); exists {
			t.Fatalf("table.queryHeader=%q should suppress inline query header", mode)
		}
	}
	_ = graph
}

func TestPortalSectionsSliderPaddingAndWidthClamp(t *testing.T) {
	_, _, loader, projector := setup(t)
	page, err := loader.Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page)
	tree := projector.Project(screen)
	navView, ok := findNode(tree.Root(), "z0/portal/nav/view")
	if !ok {
		t.Fatal("missing z0/portal/nav/view")
	}
	if navView.Padding != ([4]int{1, 0, 0, 0}) {
		t.Fatalf("navView.Padding = %v, want [1 0 0 0]", navView.Padding)
	}
	if len(navView.Children) == 0 || navView.Children[0].Props["text"] != "Depth [██░░░░░░] 3" {
		t.Fatalf("slider row = %+v, want Depth [██░░░░░░] 3", navView.Children[0].Props["text"])
	}
	// Narrow viewport clamps the slider bar so it stays on one line inside the scrollbar-inset width.
	frame, _ := ochazukeui.Render(tree.Root(), ochazukeui.DefaultDarkTheme(), tree.FocusID(), 100, 34)
	lines := strings.Split(frame.ANSI, "\n")
	var foundSlider bool
	for _, line := range lines {
		if strings.Contains(line, "Portal") && strings.Contains(line, "Depth") {
			t.Fatalf("Portal title overlapped Depth slider: %q", line)
		}
		if strings.Contains(line, "Depth [") {
			foundSlider = true
		}
	}
	if !foundSlider {
		t.Fatalf("rendered frame missing unclipped Depth slider:\n%s", frame.ANSI)
	}
}

func TestRegionTrailFieldOverridesBreadcrumb(t *testing.T) {
	graph, views, _, projector := setup(t)
	graph.schemas["entry"] = values.Schema{
		Kind: "entry", Title: "Entry", Plural: "Entries", SummaryField: "name",
		Fields: []values.Field{
			{Name: "name", Label: "Name", Kind: values.FieldText},
			{Name: "directory", Label: "Directory", Kind: values.FieldText},
		},
	}
	graph.add("entry", "e1", values.Map{"name": "alpha.txt", "directory": "/tmp/alpha/dir"})

	rec, err := graph.Load(values.Ref{Kind: "entry", ID: "e1"})
	if err != nil {
		t.Fatal(err)
	}
	primary := values.NewRegion(values.RegionSpec{
		ID:         "custom/entries",
		Title:      "Entries",
		Kind:       values.RegionList,
		ViewKey:    "table",
		TrailField: "directory",
		Nav:        values.NewNav("Entries", values.NewRecordSet([]values.Record{rec}, graph)),
	})
	secondary := values.NewRegion(values.RegionSpec{
		ID:      "custom/detail",
		Title:   "Detail",
		Kind:    values.RegionDetail,
		Follows: "custom/entries",
	})
	page := values.NewPage(values.PageSpec{
		ID:      "custom",
		Title:   "Custom",
		FocusID: "custom/entries",
		Regions: []values.Region{primary, secondary},
	})
	screen := values.NewScreen(page, "", values.Size{Width: 100, Height: 30})
	tree := projector.Project(screen)
	if trail, ok := findNode(tree.Root(), "trail"); !ok || trail.Props["text"] != "/tmp/alpha/dir" {
		t.Fatalf("trail with focused trailField region = %+v, want /tmp/alpha/dir", trail.Props["text"])
	}

	// Moving focus to a sibling region without trailField preserves the primary region's trailField.
	screen = values.NewScreen(page.FocusNextRegion(), "", values.Size{Width: 100, Height: 30})
	tree = projector.Project(screen)
	if trail, ok := findNode(tree.Root(), "trail"); !ok || trail.Props["text"] != "/tmp/alpha/dir" {
		t.Fatalf("trail with secondary focus = %+v, want /tmp/alpha/dir", trail.Props["text"])
	}

	// Empty collection falls back to query-level metadata for trailField.
	emptyNav := values.NewNav("Entries", values.NewRecordSet(nil, graph).WithMeta(values.Map{"directory": "/tmp/empty/dir"}))
	emptyRegion := values.NewRegion(values.RegionSpec{
		ID:         "custom/entries",
		Title:      "Entries",
		Kind:       values.RegionList,
		ViewKey:    "table",
		TrailField: "directory",
		Nav:        emptyNav,
	})
	emptyPage := values.NewPage(values.PageSpec{
		ID:      "custom",
		Title:   "Custom",
		FocusID: "custom/entries",
		Regions: []values.Region{emptyRegion},
	})
	emptyTree := projector.Project(values.NewScreen(emptyPage, "", values.Size{Width: 100, Height: 30}))
	if trail, ok := findNode(emptyTree.Root(), "trail"); !ok || trail.Props["text"] != "/tmp/empty/dir" {
		t.Fatalf("empty trail with meta fallback = %+v, want /tmp/empty/dir", trail.Props["text"])
	}
	_ = views
}

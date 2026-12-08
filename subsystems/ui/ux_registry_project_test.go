package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripANSI(s string) string {
	return ansiEscapeRe.ReplaceAllString(s, "")
}

func renderPlain(t *testing.T, root ochazukeui.ViewNode, focusID string, w, h int) string {
	t.Helper()
	frame, _ := ochazukeui.Render(root, ochazukeui.DefaultDarkTheme(), focusID, w, h)
	return stripANSI(frame.ANSI)
}

func TestToastsVisibleInShortAndOverlayFrames(t *testing.T) {
	_, views, loader, proj := setup(t)
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}

	// Verify each severity renders a non-color-only prefix in a 1-row borderless toast.
	cases := []struct {
		tone, prefix, msg string
	}{
		{"error", "✖ ", "Invalid input"},
		{"warning", "⚠ ", "Slow query"},
		{"success", "✓ ", "Saved cleanly"},
		{"info", "ℹ ", "Background sync"},
	}
	for _, tc := range cases {
		node, err := views.Build("toast", values.ViewInput{Params: values.Map{"tone": tc.tone, "message": tc.msg}})
		if err != nil {
			t.Fatalf("%s: %v", tc.tone, err)
		}
		if node.Kind != ochazukeui.KindText || node.Border || node.Box.FixedH != 1 {
			t.Fatalf("%s: want borderless 1-row text toast, got kind=%q border=%v box=%+v", tc.tone, node.Kind, node.Border, node.Box)
		}
		if got := node.Props["text"]; got != tc.prefix+tc.msg {
			t.Fatalf("%s: text = %q, want %q", tc.tone, got, tc.prefix+tc.msg)
		}
	}

	// Base Z=0 screen in 100x12 viewport must show the error toast visibly.
	screen := loader.Mount(base).Notify(values.Toast{Message: "Invalid input", Tone: "error"})
	tree := proj.Project(screen)
	plain := renderPlain(t, tree.Root(), tree.FocusID(), 100, 12)
	if !strings.Contains(plain, "✖ Invalid input") {
		t.Fatalf("error toast clipped or invisible in 100x12 frame:\n%s", plain)
	}

	// With a Z=1 edit modal open in a short 100x12 frame, the error toast must paint above the overlay.
	ref := values.Ref{Kind: "task", ID: "t1"}
	modal, err := loader.Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	overlayWithToast := loader.Mount(base).Push(modal).Notify(values.Toast{Message: "Name is required", Tone: "error"})
	overlayTree := proj.Project(overlayWithToast)
	overlayPlain := renderPlain(t, overlayTree.Root(), overlayTree.FocusID(), 100, 12)
	if !strings.Contains(overlayPlain, "✖ Name is required") {
		t.Fatalf("error toast hidden behind Z=1 overlay in 100x12 frame:\n%s", overlayPlain)
	}
	// Focus trap must remain on z1, never stolen by toasts.
	root := overlayTree.Root()
	trap := ochazukeui.FocusTrap(&root)
	if trap == nil || trap.ID != "z1" {
		t.Fatalf("overlay focus trap = %+v, want z1", trap)
	}
}

func TestTopLevelTabsMarkedAndCompact(t *testing.T) {
	_, _, loader, proj := setup(t)
	tasksPage, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	portalPage, err := loader.Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(tasksPage).OpenTab(portalPage).SelectTab(1)
	tree := proj.Project(screen)
	plain := renderPlain(t, tree.Root(), tree.FocusID(), 120, 16)
	firstLine := strings.Split(plain, "\n")[0]
	if !strings.Contains(firstLine, "[Tasks]  Portal") {
		t.Fatalf("top-level tab row stretched or missing non-color active marker: %q", firstLine)
	}

	// Switch to tab 2 and verify marker moves cleanly without stretching.
	switched := proj.Project(screen.SelectTab(2))
	switchedLine := strings.Split(renderPlain(t, switched.Root(), switched.FocusID(), 120, 16), "\n")[0]
	if !strings.Contains(switchedLine, "Tasks  [Portal]") {
		t.Fatalf("switched tab row = %q, want %q", switchedLine, "Tasks  [Portal]")
	}
}

func TestActionableEmptyStatesAndEmptyIndexColumns(t *testing.T) {
	g, views, _, proj := setup(t)
	// Build a noun schema with 37 fields and 4 DefaultColumns, with 0 records.
	fields := []values.Field{
		{Name: "title", Label: "Title", Kind: values.FieldText},
		{Name: "workStatus", Label: "Status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "todo", Label: "Todo"}}},
		{Name: "priority", Label: "Priority", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "P0", Label: "P0"}}},
		{Name: "parent", Label: "Parent", Kind: values.FieldRef, RefKind: "task"},
	}
	for i := len(fields); i < 37; i++ {
		fields = append(fields, values.Field{Name: fmt.Sprintf("extra_%02d", i), Label: fmt.Sprintf("Extra %02d", i), Kind: values.FieldText})
	}
	emptySchema := values.Schema{
		Kind:           "widget",
		Title:          "Widget",
		Plural:         "Widgets",
		SummaryField:   "title",
		DefaultColumns: []string{"title", "workStatus", "priority", "parent"},
		Fields:         fields,
	}
	g.schemas["widget"] = emptySchema

	// Empty inner tab host shows actionable guidance instead of "No tabs open."
	emptyHost := values.NewRegion(values.RegionSpec{ID: "focus", Title: "Focus", Kind: values.RegionDetail, InnerTabs: true})
	emptyHostPage := values.NewPage(values.PageSpec{ID: "host", Title: "Host", Regions: []values.Region{emptyHost}, Reader: g})
	hostPlain := renderPlain(t, proj.Project(values.NewScreen(emptyHostPage, "default", values.Size{Width: 80, Height: 12})).Root(), "", 80, 12)
	if strings.Contains(hostPlain, "No tabs open.") || !strings.Contains(hostPlain, "Select a record to inspect") {
		t.Fatalf("inner tab empty fallback = \n%s", hostPlain)
	}

	// Empty tree shows actionable copy while keeping Facts["empty"] == true.
	emptySet := values.NewRecordSet(nil, g).WithFields(fields)
	emptyNav := values.NewNav("Widgets", emptySet)
	treeNode, err := views.Build("tree", values.ViewInput{Nav: &emptyNav})
	if err != nil {
		t.Fatal(err)
	}
	if treeNode.Facts["empty"] != true || treeNode.Facts["rows"] != 0 {
		t.Fatalf("empty tree facts = %+v, want empty=true rows=0", treeNode.Facts)
	}
	treePlain := renderPlain(t, treeNode, treeNode.ID, 80, 8)
	if !strings.Contains(treePlain, "No items yet — press o to create one or : for commands") {
		t.Fatalf("empty tree missing actionable hint:\n%s", treePlain)
	}

	// Custom emptyText param is respected on both tree and table.
	customTree, err := views.Build("tree", values.ViewInput{Nav: &emptyNav, Params: values.Map{"emptyText": "Custom empty tree"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := renderPlain(t, customTree, customTree.ID, 80, 8); !strings.Contains(got, "Custom empty tree") {
		t.Fatalf("custom tree emptyText missing:\n%s", got)
	}

	// Empty Index page uses schema.DefaultColumns (4 cols, Cols 4/4) instead of dumping all 37 fields,
	// and renders the actionable empty hint cleanly below the table header.
	emptyQueryLoader := NewLoader(&emptySchemaGraph{fakeGraph: g}, nil, views)
	indexPage, err := emptyQueryLoader.Open(values.Route{View: "index", Params: values.Map{"kind": "widget"}})
	if err != nil {
		t.Fatal(err)
	}
	indexTree := proj.Project(emptyQueryLoader.Mount(indexPage))
	table, ok := findNode(indexTree.Root(), "z0/"+indexPage.Regions()[0].ID()+"/view")
	if !ok {
		t.Fatal("missing empty index table node")
	}
	if table.Facts["empty"] != true {
		t.Fatalf("empty table facts = %+v, want empty=true", table.Facts)
	}
	cols := table.Props["columns"].([]map[string]any)
	// Empty table has zero flagged rows, so empty "flags" column is omitted (4 default columns, never 37).
	if len(cols) != 4 || slices.ContainsFunc(cols, func(col map[string]any) bool { return col["title"] == "flags" }) {
		t.Fatalf("empty index table columns = %v (len %d), want 4 default columns without empty flags", cols, len(cols))
	}
	indexPlain := renderPlain(t, indexTree.Root(), indexTree.FocusID(), 120, 16)
	if !strings.Contains(indexPlain, "Cols 4/4") || strings.Contains(indexPlain, "Cols 37/37") {
		t.Fatalf("empty index header did not use schema default columns:\n%s", indexPlain)
	}
	if !strings.Contains(indexPlain, "No records yet — press : or ; for actions") {
		t.Fatalf("empty index missing actionable empty-state message:\n%s", indexPlain)
	}
}

type emptySchemaGraph struct {
	*fakeGraph
}

func (g *emptySchemaGraph) Query(spec values.QuerySpec) (values.RecordSet, error) {
	set, err := g.fakeGraph.Query(spec)
	if err != nil {
		return values.RecordSet{}, err
	}
	if schema, ok := g.schemas[spec.Kind]; ok {
		return set.WithFields(schema.Fields), nil
	}
	return set, nil
}

func TestOutlineRowsProjectSchemaDrivenStatusAndPriorityChips(t *testing.T) {
	g, views, _, _ := setup(t)
	g.schemas["task"] = values.Schema{
		Kind:           "task",
		Title:          "Task",
		Plural:         "Tasks",
		SummaryField:   "title",
		DefaultColumns: []string{"title", "workStatus", "priority", "parent"},
		Fields: []values.Field{
			{Name: "title", Label: "Title", Kind: values.FieldText},
			{Name: "workStatus", Label: "Status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "todo", Label: "Todo", Tone: "state.planned"},
				{Value: "active", Label: "Active", Tone: "state.working"},
				{Value: "done", Label: "Done", Tone: "state.done.dim"},
			}},
			{Name: "priority", Label: "Priority", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "P0", Label: "P0", Tone: "error"},
				{Value: "P1", Label: "P1", Tone: "warning"},
			}},
			{Name: "parent", Label: "Parent", Kind: values.FieldRef, RefKind: "task"},
		},
	}
	g.raw[values.Ref{Kind: "task", ID: "t1"}] = values.Map{"title": "Ship release", "workStatus": "active", "priority": "P0", "starStatus": "starred"}
	g.raw[values.Ref{Kind: "task", ID: "t2"}] = values.Map{"title": "Follow up", "workStatus": "todo", "priority": "P1", "parent": values.Ref{Kind: "task", ID: "t1"}}

	set, err := g.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	nav := values.NewNav("Tasks", set).WithOutline(values.OutlineConfig{Parent: "parent", Order: "order", Status: "workStatus"})
	treeNode, err := views.Build("tree", values.ViewInput{Nav: &nav, Decorators: []string{"flag_gutter"}})
	if err != nil {
		t.Fatal(err)
	}
	nodes := treeNode.Props["nodes"].([]ochazukeui.TreeNode)
	if len(nodes) != 1 || nodes[0].Label != "Ship release" {
		t.Fatalf("outline root = %+v", nodes)
	}
	var badgeTexts []string
	for _, b := range nodes[0].Badges {
		badgeTexts = append(badgeTexts, b.Text)
	}
	for _, want := range []string{"★", "[active]", "[P0]"} {
		if !slices.Contains(badgeTexts, want) {
			t.Fatalf("root badges = %v, want %q", badgeTexts, want)
		}
	}
	plain := renderPlain(t, treeNode, treeNode.ID, 90, 8)
	for _, want := range []string{"Ship release", "[active]", "[P0]", "Follow up", "[todo]", "[P1]"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("rendered outline missing %q:\n%s", want, plain)
		}
	}

	// Non-task noun with its own DefaultColumns gets the exact same schema-driven chips (Law 3).
	g.schemas["ticket"] = values.Schema{
		Kind:           "ticket",
		Title:          "Ticket",
		Plural:         "Tickets",
		SummaryField:   "title",
		DefaultColumns: []string{"title", "stage"},
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "stage", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "triaged", Tone: "info"}}},
		},
	}
	g.add("ticket", "k1", values.Map{"title": "Customer report", "stage": "triaged"})
	ticketSet, _ := g.Query(values.QuerySpec{Kind: "ticket"})
	ticketTree, err := views.Build("tree", values.ViewInput{Set: &ticketSet})
	if err != nil {
		t.Fatal(err)
	}
	if got := renderPlain(t, ticketTree, ticketTree.ID, 80, 6); !strings.Contains(got, "[triaged]") {
		t.Fatalf("non-task noun did not project schema choice chip:\n%s", got)
	}
}

func TestTableResolvesRecordRefsToHumanTitles(t *testing.T) {
	g, views, _, _ := setup(t)
	g.schemas["message"] = values.Schema{
		Kind:           "message",
		Title:          "Message",
		Plural:         "Messages",
		SummaryField:   "subject",
		DefaultColumns: []string{"subject", "fromPane", "lane"},
		Fields: []values.Field{
			{Name: "subject", Label: "Subject", Kind: values.FieldText},
			{Name: "fromPane", Label: "From", Kind: values.FieldRef, RefKind: "pane"},
			{Name: "lane", Label: "Lane", Kind: values.FieldRef, RefKind: "lane"},
		},
	}
	g.add("message", "m1", values.Map{
		"subject":  "Ready for review",
		"fromPane": values.Ref{Kind: "pane", ID: "p1"},
		"lane":     values.Ref{Kind: "lane", ID: "l1"},
	})
	g.add("message", "m2", values.Map{
		"subject":  "Orphan target",
		"fromPane": values.Ref{Kind: "pane", ID: "missing"},
	})
	set, err := g.Query(values.QuerySpec{Kind: "message"})
	if err != nil {
		t.Fatal(err)
	}
	tableNode, err := views.Build("table", values.ViewInput{Set: &set})
	if err != nil {
		t.Fatal(err)
	}
	rows := tableNode.Props["rows"].([]ochazukeui.TableRowSpec)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Cells[1] != "↗ agent pane" || rows[0].Cells[2] != "↗ sub-ui lane" {
		t.Fatalf("resolved table cells = %v, want [Ready for review, ↗ agent pane, ↗ sub-ui lane]", rows[0].Cells)
	}
	if rows[0].CellTones[1] != "accent" || rows[0].CellTones[2] != "accent" {
		t.Fatalf("resolved ref cell tones = %v, want accent", rows[0].CellTones)
	}
	if rows[1].Cells[1] != "pane:missing" {
		t.Fatalf("unresolved ref fallback = %v, want pane:missing", rows[1].Cells[1])
	}
	plain := renderPlain(t, tableNode, tableNode.ID, 100, 8)
	if !strings.Contains(plain, "↗ agent pane") || !strings.Contains(plain, "↗ sub-ui lane") || strings.Contains(plain, "pane:p1") || strings.Contains(plain, "lane:l1") {
		t.Fatalf("rendered table did not show resolved ref titles:\n%s", plain)
	}
}

func TestEditFormLargeEnumUsesCompactPickerTrigger(t *testing.T) {
	_, views, _, _ := setup(t)
	kindChoices := make([]values.ChoiceOption, 77)
	for i := range kindChoices {
		name := fmt.Sprintf("kind_%02d", i)
		if i == 0 {
			name = "task"
		}
		kindChoices[i] = values.ChoiceOption{Value: name, Label: name}
	}
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks",
		Fields: []values.Field{
			{Name: "status", Label: "Status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "todo", Label: "Todo"},
				{Value: "active", Label: "Active"},
				{Value: "done", Label: "Done"},
			}},
			{Name: "kind", Label: "Kind", Kind: values.FieldChoice, Choices: kindChoices},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{"status": "active", "kind": "task"}, nil, nil)
	formNode, err := views.Build("edit", values.ViewInput{Record: &rec})
	if err != nil {
		t.Fatal(err)
	}
	specs := formNode.Props["fields"].([]core.ParamSpec)
	vals := formNode.Props["values"].(map[string]any)
	if len(specs[0].Enum) != 3 {
		t.Fatalf("small enum (3 options) should remain inline radio, got %+v", specs[0])
	}
	if len(specs[1].Enum) != 0 || specs[1].Type != core.ParamString {
		t.Fatalf("large enum (77 options) should collapse to compact picker trigger, got %+v", specs[1])
	}
	wantTrigger := "Task ▾  (Enter to pick from 77)"
	if vals["kind"] != wantTrigger {
		t.Fatalf("large enum trigger = %q, want %q", vals["kind"], wantTrigger)
	}
	// All 77 choices remain intact on the record for form.editField's picker.
	if got := len(rec.Field("kind").Choices); got != 77 {
		t.Fatalf("record choices mutated: got %d, want 77", got)
	}
	plain := renderPlain(t, formNode, formNode.ID, 80, 12)
	if !strings.Contains(plain, "(•) Active") {
		t.Fatalf("small enum inline radio missing from rendered form:\n%s", plain)
	}
	if !strings.Contains(plain, wantTrigger) || strings.Contains(plain, "kind_01") {
		t.Fatalf("large enum did not render compact trigger cleanly:\n%s", plain)
	}
}

func TestEditFormHumanizedLabelsNoPhantomCursorAndTruthfulHint(t *testing.T) {
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks",
		Fields: []values.Field{
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open"}, {Value: "active"}, {Value: "done"}}},
			{Name: "defaultContextMd", Kind: values.FieldText},
			{Name: "agentDispatchedPane", Kind: values.FieldText},
			{Name: "starStatus", Kind: values.FieldBool},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{
		"workStatus":          "active",
		"defaultContextMd":    "notes.md",
		"agentDispatchedPane": "pane-1",
		"starStatus":          false,
	}, nil, nil)

	formNode, err := views.Build("edit", values.ViewInput{Record: &rec, Params: values.Map{"active": 1}})
	if err != nil {
		t.Fatal(err)
	}
	labels, _ := formNode.Props["labels"].(map[string]string)
	wantLabels := map[string]string{
		"workStatus":          "Work status",
		"defaultContextMd":    "Default context md",
		"agentDispatchedPane": "Agent dispatched pane",
		"starStatus":          "Star status",
	}
	for k, want := range wantLabels {
		if got := labels[k]; got != want {
			t.Errorf("edit label[%q] = %q, want %q", k, got, want)
		}
	}
	if editing, ok := formNode.Props["editing"].(bool); !ok || editing {
		t.Fatalf("edit form Props[editing] = %v (ok=%t), want false", formNode.Props["editing"], ok)
	}
	if got := formNode.Props["submitLabel"]; got != "Enter edit field · auto-saves" {
		t.Fatalf("edit form submitLabel = %q, want %q", got, "Enter edit field · auto-saves")
	}

	frame, _ := ochazukeui.Render(formNode, ochazukeui.DefaultDarkTheme(), formNode.ID, 80, 14)
	if frame.Cursor.Shape != 0 {
		t.Fatalf("edit form in browse mode painted phantom cursor: %+v", frame.Cursor)
	}
	plain := stripANSI(frame.ANSI)
	for _, want := range []string{"Work status", "Default context md", "Agent dispatched pane", "Star status", "enter edit field · auto-saves"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("rendered edit form missing %q:\n%s", want, plain)
		}
	}
}

func TestTrailNodeDeduplicatesAdjacentIdenticalCrumbs(t *testing.T) {
	g, _, _, proj := setup(t)
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t-dup"}, values.Schema{Kind: "task", Title: "Task"}, values.Map{
		"title": "Auth token refresh",
	}, g, nil)
	region := values.NewRegion(values.RegionSpec{
		ID:      "content",
		Title:   "Auth token refresh",
		Kind:    values.RegionDetail,
		ViewKey: "show",
		Nav:     values.NewNav("Auth token refresh", rec.AsSet()),
	})
	page := values.NewPage(values.PageSpec{
		ID:      "show",
		Title:   "Auth token refresh",
		FocusID: "content",
		Regions: []values.Region{region},
		Reader:  g,
	})
	tree := proj.Project(values.NewScreen(page, "default", values.Size{Width: 100, Height: 24}))
	if trail, ok := findNode(tree.Root(), "trail"); ok {
		t.Fatalf("redundant single-segment trail matching tab and panel title should be suppressed, got %q", trail.Props["text"])
	}
	if got := cleanTrail([]string{"Auth token refresh", "Auth token refresh"}); !slices.Equal(got, []string{"Auth token refresh"}) {
		t.Fatalf("cleanTrail dedup = %v, want [Auth token refresh]", got)
	}
}

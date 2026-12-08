package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestModalFixedSizeDefault70x70AndResponsiveOptOut(t *testing.T) {
	t.Parallel()
	_, views, loader, proj := setup(t)
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	modal, err := loader.Open(values.Route{View: "confirm_quit"})
	if err != nil {
		t.Fatal(err)
	}

	// Default modal.fixedSize=true keeps every modal at fixed 70% x 70%.
	for _, sz := range []values.Size{{Width: 80, Height: 23}, {Width: 120, Height: 34}} {
		tree := proj.Project(values.NewScreen(base, "default", sz).Push(modal))
		ov, ok := findNode(tree.Root(), "z1")
		if !ok {
			t.Fatalf("missing z1 overlay at %dx%d", sz.Width, sz.Height)
		}
		if ov.Props["widthPct"] != 70 || ov.Props["heightPct"] != 70 {
			t.Fatalf("%dx%d default modal size = %vx%v, want 70x70", sz.Width, sz.Height, ov.Props["widthPct"], ov.Props["heightPct"])
		}
	}

	// Opt-out modal.fixedSize=false restores responsive 92% narrow / 60% compact sizing.
	respProj := NewProjector(views, mapSettings{"modal.fixedSize": false})
	narrowScreen := values.NewScreen(base, "default", values.Size{Width: 80, Height: 23}).Push(modal)
	narrowTree := respProj.Project(narrowScreen)
	narrowOverlay, ok := findNode(narrowTree.Root(), "z1")
	if !ok || narrowOverlay.Props["widthPct"] != 92 {
		t.Fatalf("opt-out 80x23 overlay widthPct = %v (ok=%t), want 92", narrowOverlay.Props["widthPct"], ok)
	}
	frame80, layout80 := ochazukeui.Render(narrowTree.Root(), ochazukeui.DefaultDarkTheme(), narrowTree.FocusID(), 80, 23)
	rect80, ok := layout80.Rects["z1"]
	if !ok || rect80.W < 70 {
		t.Fatalf("opt-out 80x23 overlay rendered width = %+v (ok=%t), want >=70 cols:\n%s", rect80, ok, stripANSI(frame80.ANSI))
	}

	wideScreen := values.NewScreen(base, "default", values.Size{Width: 120, Height: 34}).Push(modal)
	wideTree := respProj.Project(wideScreen)
	wideOverlay, ok := findNode(wideTree.Root(), "z1")
	if !ok || wideOverlay.Props["widthPct"] != 60 {
		t.Fatalf("opt-out 120x34 overlay widthPct = %v (ok=%t), want 60", wideOverlay.Props["widthPct"], ok)
	}
}

func TestSingleTabRedundantBreadcrumbCollapsedWhileMultiSegmentPreserved(t *testing.T) {
	t.Parallel()
	g, _, _, proj := setup(t)

	// Single-tab empty page where tab title == panel title suppresses the duplicate trail line.
	emptyNav := values.NewNav("Tasks", values.NewRecordSet(nil, g))
	emptyRegion := values.NewRegion(values.RegionSpec{
		ID:      "tasks/list",
		Title:   "Tasks",
		Kind:    values.RegionList,
		ViewKey: "table",
		Nav:     emptyNav,
	})
	emptyPage := values.NewPage(values.PageSpec{
		ID:      "tasks",
		Title:   "Tasks",
		FocusID: "tasks/list",
		Regions: []values.Region{emptyRegion},
		Reader:  g,
	})
	emptyScreen := values.NewScreen(emptyPage, "default", values.Size{Width: 80, Height: 23})
	emptyTree := proj.Project(emptyScreen)
	if trail, ok := findNode(emptyTree.Root(), "trail"); ok {
		t.Fatalf("redundant single-tab trail emitted: %q", trail.Props["text"])
	}
	plain := renderPlain(t, emptyTree.Root(), emptyTree.FocusID(), 80, 23)
	lines := strings.Split(plain, "\n")
	if len(lines) < 2 || !strings.Contains(lines[0], "[Tasks]") || !strings.Contains(lines[1], "Tasks") {
		t.Fatalf("expected panel border directly under [Tasks] tab row:\n%s", plain)
	}
	// Line 1 should be the panel frame (not a bare breadcrumb line).
	if strings.TrimSpace(lines[1]) == "Tasks" {
		t.Fatalf("bare duplicate breadcrumb line still rendered between tab and panel:\n%s", plain)
	}

	// Multi-segment trail ("Tasks › Auth token refresh") stays intact!
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t-auth"}, values.Schema{Kind: "task", Title: "Task"}, values.Map{
		"title": "Auth token refresh",
	}, g, nil)
	populatedRegion := values.NewRegion(values.RegionSpec{
		ID:      "tasks/list",
		Title:   "Tasks",
		Kind:    values.RegionList,
		ViewKey: "table",
		Nav:     values.NewNav("Tasks", rec.AsSet()),
	})
	populatedPage := values.NewPage(values.PageSpec{
		ID:      "tasks",
		Title:   "Tasks",
		FocusID: "tasks/list",
		Regions: []values.Region{populatedRegion},
		Reader:  g,
	})
	populatedTree := proj.Project(values.NewScreen(populatedPage, "default", values.Size{Width: 80, Height: 23}))
	trail, ok := findNode(populatedTree.Root(), "trail")
	if !ok || trail.Props["text"] != "Tasks › Auth token refresh" {
		t.Fatalf("multi-segment trail = %+v (ok=%t), want Tasks › Auth token refresh", trail.Props["text"], ok)
	}
}

func TestTerminalWaitingCopyTruthfulAndUnclippedAt80x23(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	pane := values.NewRecord(
		values.Ref{Kind: "pane", ID: "p1"},
		values.Schema{Kind: "pane", Fields: []values.Field{{Name: "title"}, {Name: "runStatus"}}},
		values.Map{"title": "worker", "runStatus": "idle"},
		nil, nil,
	)

	// Input mode: concise, truthful (does not claim n launches a shell), unclipped at 80x23.
	inNode, err := views.Build("screen", values.ViewInput{
		Record:        &pane,
		TerminalInput: true,
		Params:        values.Map{"id": "term", "paneID": "p1", "terminalMode": values.TerminalInputMode},
	})
	if err != nil {
		t.Fatal(err)
	}
	inPlain := renderPlain(t, inNode, inNode.ID, 76, 8)
	if !strings.Contains(inPlain, "Terminal input active · press Ctrl+A d to detach") {
		t.Fatalf("input waiting copy clipped or wrong at 80x23 inner width:\n%s", inPlain)
	}
	for _, forbidden := range []string{"launch a shell", "shel"} {
		if strings.Contains(inPlain, forbidden) {
			t.Fatalf("input waiting copy leaked %q:\n%s", forbidden, inPlain)
		}
	}

	// Leader mode: Esc/q browse (never "Esc back to input").
	leaderNode, err := views.Build("screen", values.ViewInput{
		Record: &pane,
		Params: values.Map{"id": "term", "paneID": "p1", "terminalMode": values.TerminalLeaderMode},
	})
	if err != nil {
		t.Fatal(err)
	}
	leaderPlain := renderPlain(t, leaderNode, leaderNode.ID, 76, 8)
	if !strings.Contains(leaderPlain, "Leader · d detach · q browse · z zoom · [ scroll") {
		t.Fatalf("leader waiting copy wrong:\n%s", leaderPlain)
	}
	if strings.Contains(leaderPlain, "Esc back to input") {
		t.Fatalf("leader waiting copy still claims Esc returns to input:\n%s", leaderPlain)
	}
}

func TestQueryModalPlaceholderAndHumanizedSummary(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "forAgent", Kind: values.FieldBool},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open"}, {Value: "done"}}},
			{Name: "updatedAt", Kind: values.FieldTime},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{"title": "Alpha"}, nil, nil)
	nav := values.NewNav("Tasks", values.NewRecordSet([]values.Record{rec}, nil)).
		WithFilter(values.FilterSpec{}.WithRules([]values.FilterRule{{Field: "forAgent"}})).
		SortBy("updatedAt", true)
	draft, err := nav.QueryDraft(values.QueryFilter, []string{"forAgent", "workStatus", "updatedAt"})
	if err != nil {
		t.Fatal(err)
	}

	node, err := views.Build("query-editor", values.ViewInput{
		Query: &draft,
		Params: values.Map{
			"id":           "query",
			"width":        69,
			"badgeColumns": 4,
			"modes":        map[string]any{"f": "Filter", "s": "Sort", "g": "Group", "v": "Show/Hide"},
			"groups":       map[string]any{"toggle": "TOGGLES", "choice": "CHOICES", "text": "TEXT / DATES"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	inputNode, ok := findNode(node, "query/input")
	if !ok {
		t.Fatal("missing query/input node")
	}
	wantPlaceholder := "#f: filter field · #s sort · #g group · #v cols"
	if got := inputNode.Props["placeholder"]; got != wantPlaceholder {
		t.Fatalf("query/input placeholder = %q, want %q", got, wantPlaceholder)
	}

	filterRules, ok := findNode(node, "query/summary/f/rules")
	if !ok {
		t.Fatal("missing query/summary/f/rules")
	}
	if got := filterRules.Props["text"]; got != "For agent" {
		t.Fatalf("filter summary rules = %q, want For agent", got)
	}
	sortRules, ok := findNode(node, "query/summary/s/rules")
	if !ok {
		t.Fatal("missing query/summary/s/rules")
	}
	if got, _ := sortRules.Props["text"].(string); !strings.Contains(got, "Updated at") || strings.Contains(got, "updatedAt") {
		t.Fatalf("sort summary rules = %q, want humanized Updated at", got)
	}
}

func TestNonColumnQueryTableHeadersHumanizedAndFlagsKept(t *testing.T) {
	t.Parallel()
	g, views, _, _ := setup(t)
	g.schemas["binding"] = values.Schema{
		Kind: "binding", Title: "Binding", Plural: "Bindings",
		DefaultColumns: []string{"key", "hint", "scope", "verb", "workStatus", "updatedAt"},
		Fields: []values.Field{
			{Name: "key", Kind: values.FieldText},
			{Name: "hint", Kind: values.FieldText},
			{Name: "scope", Kind: values.FieldText},
			{Name: "verb", Kind: values.FieldText},
			{Name: "workStatus", Kind: values.FieldText},
			{Name: "updatedAt", Kind: values.FieldTime},
		},
	}
	g.add("binding", "b1", values.Map{"key": "j", "hint": "down", "scope": "list", "verb": "list.down", "workStatus": "active"})
	set, err := g.Query(values.QuerySpec{Kind: "binding"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := views.Build("table", values.ViewInput{
		Set:    &set,
		Params: values.Map{"id": "help-tbl", "columnQuery": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := node.Props["columns"].([]string)
	want := []string{"Key", "Hint", "Scope", "Verb", "Work status", "Updated at"}
	if !slices.Equal(got, want) {
		t.Fatalf("non-columnQuery headers = %v, want %v", got, want)
	}
}

func TestEditFormFormatsTimestampsAndHumanizesSnakeCaseEnums(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	rawTime := "2026-12-08T02:22:09.693521Z"
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "needs_you", Label: "needs_you"},
				{Value: "in_progress", Label: "in_progress"},
				{Value: "waiting_on", Label: "waiting_on"},
			}},
			{Name: "createdAt", Kind: values.FieldTime},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{
		"title":      "Polish edit form",
		"workStatus": "in_progress",
		"createdAt":  rawTime,
	}, nil, nil)

	formNode, err := views.Build("edit", values.ViewInput{Record: &rec})
	if err != nil {
		t.Fatal(err)
	}
	specs := formNode.Props["fields"].([]core.ParamSpec)
	vals := formNode.Props["values"].(map[string]any)

	if wantEnum := []string{"Needs you", "In progress", "Waiting on"}; !slices.Equal(specs[1].Enum, wantEnum) {
		t.Fatalf("edit enum display options = %v, want %v", specs[1].Enum, wantEnum)
	}
	if vals["workStatus"] != "In progress" {
		t.Fatalf("edit workStatus value = %q, want In progress", vals["workStatus"])
	}
	if vals["createdAt"] != "2026-12-08 02:22" {
		t.Fatalf("edit createdAt value = %q, want 2026-12-08 02:22", vals["createdAt"])
	}

	// Underlying record keeps raw values & raw choice options intact for editing/saving.
	if rec.Field("workStatus").DisplayText() != "in_progress" {
		t.Fatalf("raw record workStatus mutated: %q", rec.Field("workStatus").DisplayText())
	}
	if rec.Field("workStatus").Choices[0].Value != "needs_you" {
		t.Fatalf("raw record choice mutated: %+v", rec.Field("workStatus").Choices)
	}
	if rec.Field("createdAt").DisplayText() != rawTime {
		t.Fatalf("raw record createdAt mutated: %q", rec.Field("createdAt").DisplayText())
	}

	plain := renderPlain(t, formNode, formNode.ID, 80, 12)
	for _, want := range []string{"( ) Needs you", "(•) In progress", "( ) Waiting on", "2026-12-08 02:22"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("rendered edit form missing %q:\n%s", want, plain)
		}
	}
	for _, forbidden := range []string{"needs_you", "in_progress", "waiting_on", ".693521Z"} {
		if strings.Contains(plain, forbidden) {
			t.Fatalf("rendered edit form leaked raw %q:\n%s", forbidden, plain)
		}
	}
}

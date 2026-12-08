package ui

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestShowClarityWrappingAndCompactTimestamps(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open", Label: "open"}, {Value: "active", Label: "active"}, {Value: "done", Label: "done"}}},
			{Name: "forAgent", Kind: values.FieldBool},
			{Name: "description", Kind: values.FieldText},
			{Name: "defaultContextMd", Kind: values.FieldText},
			{Name: "agentDispatchedAt", Kind: values.FieldTime},
			{Name: "createdAt", Kind: values.FieldTime},
			{Name: "parent", Kind: values.FieldRef, RefKind: "task"},
		},
	}
	longDesc := "First sentence explains the migration plan cleanly while the final marker TAIL_WRAP_VERIFIED sits well past column eighty so wrapping is required."
	rawTime := "2026-12-08T02:22:09.693521Z"
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "task-1"}, schema, values.Map{
		"title":             "Auth token refresh",
		"workStatus":        "active",
		"forAgent":          true,
		"description":       longDesc,
		"defaultContextMd":  "",
		"agentDispatchedAt": rawTime,
		"createdAt":         rawTime,
		"parent":            nil,
	}, nil, nil)

	node, err := views.Build("show", values.ViewInput{
		Record: &rec,
		Params: values.Map{
			"id":     "show",
			"layout": "details",
			"title":  "Auth token refresh",
			"trail":  []string{"Auth token refresh", "Auth token refresh"},
			"width":  76,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Self-duplicated single trail matching the panel title must not emit a redundant title line.
	if _, found := findNode(node, "show/trail"); found {
		t.Fatalf("redundant trail node emitted when panel title already shows record title")
	}

	// Multi-hop trail deduplicates adjacent identical crumbs while preserving real hops.
	drilled, err := views.Build("show", values.ViewInput{
		Record: &rec,
		Params: values.Map{
			"id":     "show",
			"layout": "details",
			"title":  "Detail",
			"trail":  []string{"Parent task", "Parent task", "Auth token refresh"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	trailNode, found := findNode(drilled, "show/trail")
	if !found || trailNode.Props["text"] != "Parent task › Auth token refresh" {
		t.Fatalf("drilled trail = %+v (found=%t), want deduplicated breadcrumb", trailNode.Props["text"], found)
	}

	// Verify humanized labels, preserved internal field keys, populated-before-unset grouping, and compact timestamps.
	var seenFields []string
	var sections []string
	var unsetSectionSeen bool
	var walk func(ochazukeui.ViewNode)
	walk = func(n ochazukeui.ViewNode) {
		if strings.HasPrefix(n.ID, "show/section/") {
			title, _ := n.Props["text"].(string)
			sections = append(sections, title)
			if title == "Unset fields" {
				unsetSectionSeen = true
				if n.Tone != "muted" {
					t.Errorf("Unset fields heading tone = %q, want muted", n.Tone)
				}
			}
		}
		if fieldName, ok := n.Facts["field"].(string); ok {
			seenFields = append(seenFields, fieldName)
			if !n.Focusable {
				t.Errorf("property %s is not focusable", fieldName)
			}
			if fieldName == "defaultContextMd" || fieldName == "parent" {
				if !unsetSectionSeen {
					t.Errorf("unset property %s appeared before Unset fields section", fieldName)
				}
				if n.Facts["unset"] != true {
					t.Errorf("unset property %s missing unset fact", fieldName)
				}
			}
			if fieldName == "workStatus" && n.Children[0].Props["text"] != "Work status" {
				t.Errorf("workStatus label = %q, want Work status", n.Children[0].Props["text"])
			}
			if fieldName == "defaultContextMd" && n.Children[0].Props["text"] != "Default context md" {
				t.Errorf("defaultContextMd label = %q, want Default context md", n.Children[0].Props["text"])
			}
			if fieldName == "agentDispatchedAt" {
				if n.Children[0].Props["text"] != "Agent dispatched at" {
					t.Errorf("agentDispatchedAt label = %q, want Agent dispatched at", n.Children[0].Props["text"])
				}
				if got := n.Children[1].Props["text"]; got != "2026-12-08 02:22" {
					t.Errorf("agentDispatchedAt display = %q, want 2026-12-08 02:22", got)
				}
			}
			if fieldName == "forAgent" {
				if got, _ := n.Props["text"].(string); !strings.Contains(got, "For agent") {
					t.Errorf("forAgent chip = %q, want humanized For agent", got)
				}
			}
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(node)

	for _, f := range rec.Fields() {
		if !slices.Contains(seenFields, f.Name) {
			t.Errorf("property %s omitted from Show (violates zero-hidden-fields law)", f.Name)
		}
	}
	if !slices.Equal(sections, []string{"Core Fields", "Metadata", "Unset fields"}) {
		t.Fatalf("sections = %v, want [Core Fields Metadata Unset fields]", sections)
	}
	if rec.Field("agentDispatchedAt").DisplayText() != rawTime {
		t.Fatalf("underlying editable timestamp mutated: %q", rec.Field("agentDispatchedAt").DisplayText())
	}

	// Render at 80x28 and prove long description wraps without clipping its tail.
	plain := renderPlain(t, node, "show/title", 80, 28)
	if !strings.Contains(plain, "TAIL_WRAP_VERIFIED") {
		t.Fatalf("long description clipped instead of wrapping:\n%s", plain)
	}
	if strings.Contains(plain, ".693521Z") {
		t.Fatalf("raw microsecond timestamp leaked into Show render:\n%s", plain)
	}
}

func TestQueryModalHasZeroBlankCheckboxesAt80And120(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "forAgent", Kind: values.FieldBool},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open", Label: "open"}, {Value: "done", Label: "done"}, {Value: "blocked", Label: "blocked"}}},
			{Name: "defaultHarness", Kind: values.FieldText},
			{Name: "defaultContextMd", Kind: values.FieldText},
			{Name: "agentDispatchedAt", Kind: values.FieldTime},
			{Name: "parentWorkStatus", Kind: values.FieldText},
			{Name: "snoozedUntil", Kind: values.FieldTime},
			{Name: "description", Kind: values.FieldText},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{"title": "Alpha"}, nil, nil)
	nav := values.NewNav("Tasks", values.NewRecordSet([]values.Record{rec}, nil))
	draft, err := nav.QueryDraft(values.QueryFilter, []string{"title", "defaultHarness", "defaultContextMd"})
	if err != nil {
		t.Fatal(err)
	}

	blankCheckboxRe := regexp.MustCompile(`\[[ ✓x]\]\s{2,}(?:\[|$|[│┃])`)
	for _, size := range []struct {
		name         string
		termW, termH int
		modalInnerW  int
	}{
		{name: "80x23", termW: 80, termH: 23, modalInnerW: 44},
		{name: "120x30", termW: 120, termH: 30, modalInnerW: 68},
	} {
		t.Run(size.name, func(t *testing.T) {
			for _, passWidth := range []int{0, size.modalInnerW} {
				params := values.Map{
					"id":           "query",
					"badgeColumns": 4,
					"modes":        map[string]any{"f": "Filter", "s": "Sort", "g": "Group", "v": "Show/Hide"},
					"groups":       map[string]any{"toggle": "TOGGLES", "choice": "CHOICES", "text": "TEXT / DATES"},
				}
				if passWidth > 0 {
					params["width"] = passWidth
				}
				editor, err := views.Build("query-editor", values.ViewInput{Query: &draft, Params: params})
				if err != nil {
					t.Fatal(err)
				}
				overlay := ochazukeui.ViewNode{
					ID: "z1", Kind: ochazukeui.KindOverlay, Title: "Collection Query", Border: true,
					Children: []ochazukeui.ViewNode{editor},
				}
				plain := renderPlain(t, overlay, "query/input", size.termW, size.termH)
				for _, line := range strings.Split(plain, "\n") {
					if blankCheckboxRe.MatchString(line) {
						t.Fatalf("blank checkbox rendered at %s (width=%d) on line %q:\n%s", size.name, passWidth, line, plain)
					}
				}
				if !strings.Contains(plain, "Default") {
					t.Fatalf("expected humanized Default* labels at %s (width=%d):\n%s", size.name, passWidth, plain)
				}
			}
		})
	}
}

func TestPortalSectionsNoSixSpaceIndent(t *testing.T) {
	t.Parallel()
	g, views, _, _ := setup(t)
	g.schemas["project"] = values.Schema{Kind: "project", Title: "Project", Plural: "Projects", SummaryField: "title"}
	g.add("project", "proj-1", values.Map{"title": "Alpha project"})
	g.add("setting", "portal.navStyle", values.Map{"value": "turns"})
	ref := values.Ref{Kind: "project", ID: "proj-1"}
	settings := mapSettings{"portal.navStyle": "turns", "portal.seedKind": "project"}
	loader := NewLoader(g, settings, views)
	portal, err := loader.Open(values.Route{View: "portal", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	navRegion, ok := portal.RegionByID(portal.ID() + "/nav")
	if !ok {
		t.Fatal("portal missing nav region")
	}
	nav := navRegion.Nav()
	if _, active := nav.ActivitySummary(); !active {
		t.Fatal("portal nav is not in activity mode")
	}
	node, err := views.Build("sections", values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"id": "nav", "width": 16},
	})
	if err != nil {
		t.Fatal(err)
	}
	plain := renderPlain(t, node, "nav/item/0", 16, 12)
	if !strings.Contains(plain, "Target Panes") {
		t.Fatalf("Target Panes clipped in 16-col nav:\n%s", plain)
	}
	if strings.Contains(plain, "      Target") {
		t.Fatalf("unexpected 6-space indent before Target Panes:\n%s", plain)
	}
}

func TestDetailsScopePrefixesAndPickerHeaders(t *testing.T) {
	t.Parallel()
	_, views, loader, _ := setup(t)

	subjects := []values.Record{
		values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, values.Schema{Kind: "task", Title: "Task"}, values.Map{"title": "Auth token refresh"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "region", ID: "r1"}, values.Schema{Kind: "region", Title: "Region"}, values.Map{"title": "Tasks"}, nil, nil),
		values.NewRecord(values.Ref{Kind: "ui.page", ID: "p1"}, values.Schema{Kind: "ui.page"}, values.Map{"title": "Tasks"}, nil, nil),
	}
	detailsPage, err := loader.Open(values.Route{View: "details_modal", Params: values.Map{"items": subjects}})
	if err != nil {
		t.Fatal(err)
	}
	contextRegion, ok := detailsPage.RegionByID(detailsPage.ID() + "/context")
	if !ok {
		t.Fatal("details_modal missing context region")
	}
	nav := contextRegion.Nav()
	contextNode, err := views.Build(contextRegion.ViewKey(), values.ViewInput{Nav: &nav, Params: contextRegion.ViewParams()})
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := contextNode.Props["rows"].([]ochazukeui.TableRowSpec)
	gotLabels := make([]string, len(rows))
	for i, row := range rows {
		gotLabels[i], _ = row.Cells[0].(string)
	}
	wantLabels := []string{"Task · Auth token refresh", "Region · Tasks", "Page · Tasks"}
	if !slices.Equal(gotLabels, wantLabels) {
		t.Fatalf("details context labels = %v, want %v", gotLabels, wantLabels)
	}

	// Confirm Quit, Palette, Page Picker, and Act Picker must not expose raw label/desc/badge headers.
	for _, pageID := range []string{"confirm_quit", "palette", "page_picker", "act_picker"} {
		cfg, found, err := EmbeddedPages().PageConfig(pageID)
		if err != nil || !found {
			t.Fatalf("load page %s: found=%t err=%v", pageID, found, err)
		}
		for _, rc := range cfg.Regions {
			if rc.ViewKey != "picker" {
				continue
			}
			labels := values.Args(rc.ViewParams).Strings("columnLabels")
			if len(labels) == 0 {
				t.Errorf("%s/%s missing explicit columnLabels", pageID, rc.ID)
			}
			for _, forbidden := range []string{"label", "desc", "badge"} {
				if slices.Contains(labels, forbidden) {
					t.Errorf("%s/%s exposes raw developer column header %q in %v", pageID, rc.ID, forbidden, labels)
				}
			}
		}
	}
}

func TestRichTabTitleAndExplorerCountDescSort(t *testing.T) {
	t.Parallel()
	g, _, loader, _ := setup(t)
	g.add("lane", "l1", values.Map{"title": "Lane 1"})
	g.add("lane", "l2", values.Map{"title": "Lane 2"})
	g.add("lane", "l3", values.Map{"title": "Lane 3"})
	// task has 2 seeded records, pane has 1, note has 0, setting has 0.

	richPage, err := loader.Open(values.Route{View: "rich"})
	if err != nil {
		t.Fatal(err)
	}
	if richPage.Title() != "Rich" {
		t.Fatalf("rich page title = %q, want Rich", richPage.Title())
	}

	explorer, err := loader.Open(values.Route{
		View:   "explorer",
		Params: values.Map{"kinds": []string{"note", "pane", "setting", "task", "lane"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	nounsRegion, ok := explorer.RegionByID("explorer/nouns")
	if !ok {
		t.Fatal("explorer missing nouns region")
	}
	var gotKinds []string
	for _, rec := range nounsRegion.Nav().Items().Items() {
		gotKinds = append(gotKinds, rec.Field("kind").DisplayText())
	}
	wantKinds := []string{"lane", "task", "pane", "note", "setting"}
	if !slices.Equal(gotKinds, wantKinds) {
		t.Fatalf("explorer noun order = %v, want %v (count DESC)", gotKinds, wantKinds)
	}
}

func TestDetailsModalResponsiveStackedAt80x23AndWideLabelsAt120(t *testing.T) {
	t.Parallel()
	g, views, loader, _ := setup(t)
	proj := NewProjector(views, mapSettings{"details.listWidth": 35})
	g.schemas["task"] = values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open"}, {Value: "active"}, {Value: "done"}}},
			{Name: "agentDispatchedPane", Kind: values.FieldText},
			{Name: "forAgent", Kind: values.FieldBool},
		},
	}
	g.add("task", "t-auth", values.Map{
		"title":               "Auth token refresh",
		"workStatus":          "active",
		"agentDispatchedPane": "pane-42",
		"forAgent":            true,
	})
	rec, err := g.Load(values.Ref{Kind: "task", ID: "t-auth"})
	if err != nil {
		t.Fatal(err)
	}

	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	detailsModal, err := loader.Open(values.Route{View: "details_modal", Params: values.Map{
		"items": []values.Record{rec}, "viewParams": values.Map{"details": values.Map{"layout": "details"}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	// At 80x23, widened 92% overlay gives Details Modal enough width to render "Auth token refresh" on one line.
	narrowScreen := values.NewScreen(base, "default", values.Size{Width: 80, Height: 23}).Push(detailsModal)
	narrowTree := proj.Project(narrowScreen)
	plain80 := renderPlain(t, narrowTree.Root(), narrowTree.FocusID(), 80, 23)
	if !strings.Contains(plain80, "Auth token refresh") {
		t.Fatalf("80x23 Details Modal collapsed Auth token refresh:\n%s", plain80)
	}

	// At ultra-narrow 64x23, Details Modal right pane drops <40 cols -> stacked property layout.
	ultraNarrow := values.NewScreen(base, "default", values.Size{Width: 64, Height: 23}).Push(detailsModal)
	ultraTree := proj.Project(ultraNarrow)
	titleProp, ok := findNode(ultraTree.Root(), "z1/"+detailsModal.ID()+"/details/view/title")
	if !ok {
		t.Fatal("missing details modal title property node")
	}
	if titleProp.Kind != ochazukeui.KindVStack {
		t.Fatalf("64x23 details modal title row kind = %q, want stacked vstack", titleProp.Kind)
	}

	// At 120x38 full-width Show, label width clamps to 24 (including when width unknown) so 2-col focus gutter + 21ch "Agent dispatched pane" stays on 1 line.
	for _, widthParam := range []int{0, 116} {
		params := values.Map{"id": "show", "layout": "details"}
		if widthParam > 0 {
			params["width"] = widthParam
		}
		showNode, err := views.Build("show", values.ViewInput{Record: &rec, Params: params})
		if err != nil {
			t.Fatal(err)
		}
		prop, ok := findNode(showNode, "show/agentDispatchedPane")
		if !ok || prop.Kind != ochazukeui.KindHStack {
			t.Fatalf("width=%d agentDispatchedPane node = %+v, want hstack", widthParam, prop)
		}
		wantW := 24
		if gotW := prop.Children[0].Box.FixedW; gotW != wantW {
			t.Fatalf("width=%d label FixedW = %d, want %d", widthParam, gotW, wantW)
		}
		plain120 := renderPlain(t, showNode, "show/title", 120, 20)
		if !strings.Contains(plain120, "Agent dispatched pane") {
			t.Fatalf("width=%d wrapped 21ch label Agent dispatched pane:\n%s", widthParam, plain120)
		}
	}
}

func TestShowDetailFieldsOrderMatchesVisualTopToBottom(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "description", Kind: values.FieldText},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open"}, {Value: "active"}, {Value: "done"}}},
			{Name: "forAgent", Kind: values.FieldBool},
			{Name: "parent", Kind: values.FieldRef, RefKind: "task"},
			{Name: "createdAt", Kind: values.FieldTime},
			{Name: "snoozedUntil", Kind: values.FieldTime},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{
		"title":        "Auth token refresh",
		"description":  "",
		"workStatus":   "active",
		"forAgent":     true,
		"parent":       nil,
		"createdAt":    "2026-12-08T02:22:09Z",
		"snoozedUntil": "",
	}, nil, nil)

	node, err := views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{"id": "show", "layout": "details"}})
	if err != nil {
		t.Fatal(err)
	}
	var visualOrder []string
	var walk func(ochazukeui.ViewNode)
	walk = func(n ochazukeui.ViewNode) {
		if fieldName, ok := n.Facts["field"].(string); ok {
			visualOrder = append(visualOrder, fieldName)
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(node)

	var detailOrder []string
	for _, f := range rec.DetailFields() {
		detailOrder = append(detailOrder, f.Name)
	}
	if !slices.Equal(visualOrder, detailOrder) {
		t.Fatalf("Show visual order %v != DetailFields order %v", visualOrder, detailOrder)
	}
}

func TestPickerConfirmQuitBadgeLabelsAndMultiPickerSummary(t *testing.T) {
	t.Parallel()
	g, views, loader, proj := setup(t)

	// Confirm Quit renders clean column headers (zero blank header row above divider).
	confirmPage, err := loader.Open(values.Route{View: "confirm_quit"})
	if err != nil {
		t.Fatal(err)
	}
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	confirmTree := proj.Project(values.NewScreen(base, "default", values.Size{Width: 80, Height: 23}).Push(confirmPage))
	confirmPlain := renderPlain(t, confirmTree.Root(), confirmTree.FocusID(), 80, 23)
	if !strings.Contains(confirmPlain, "Action") || !strings.Contains(confirmPlain, "Description") {
		t.Fatalf("Confirm Quit missing clean Action/Description header:\n%s", confirmPlain)
	}

	// All-empty columnLabels passed to buildPicker fall back to human column headers rather than blank strings.
	emptyLabelSet, _ := g.Query(values.QuerySpec{Kind: "task"})
	fallbackNode, err := views.Build("picker", values.ViewInput{
		Set:    &emptyLabelSet,
		Params: values.Map{"columnLabels": []string{"", ""}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cols, _ := fallbackNode.Props["columns"].([]string); !slices.Equal(cols, []string{"Option", "Description"}) {
		t.Fatalf("all-empty columnLabels fallback = %v, want [Option Description]", cols)
	}

	// Dynamic badge column beyond columnLabels uses Count / Keys / Info, never raw "badge".
	for _, tc := range []struct {
		field, val, want string
	}{
		{"count", "7", "Count"},
		{"keys", "g p", "Keys"},
		{"badge", "beta", "Info"},
	} {
		rec := values.NewRecord(values.Ref{Kind: "task", ID: "b1"}, values.Schema{Kind: "task", Title: "Task"}, values.Map{
			"title": "Sample", "description": "Details", tc.field: tc.val,
		}, nil, nil)
		set := values.NewRecordSet([]values.Record{rec}, nil)
		node, err := views.Build("picker", values.ViewInput{
			Set:    &set,
			Params: values.Map{"columnLabels": []string{"Option", "Description"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := node.Props["columns"].([]string)
		if len(cols) != 3 || cols[2] != tc.want {
			t.Fatalf("dynamic badge field %q columns = %v, want trailing %q", tc.field, cols, tc.want)
		}
		if slices.Contains(cols, "badge") {
			t.Fatalf("raw 'badge' header leaked for %q: %v", tc.field, cols)
		}
	}

	// multi_picker summary keeps Ctrl+S apply (filtering) and Enter apply (browse) visible at 80x23 (44 cols) and 120x38 (68 cols).
	opt := values.NewRecord(values.Ref{Kind: "option", ID: "o1"}, values.Schema{Kind: "option"}, values.Map{
		"title": "Browse", "description": "Browse mode", "selected": true,
	}, nil, nil)
	optNav := values.NewNav("Options", values.NewRecordSet([]values.Record{opt}, nil))
	for _, sz := range []struct {
		name         string
		termW, termH int
		innerW       int
	}{
		{"80x23", 80, 23, 44},
		{"120x38", 120, 38, 68},
	} {
		for _, tc := range []struct {
			mode, want string
		}{
			{"multi-select", "Ctrl+S apply"},
			{"multi-select-browse", "Enter apply"},
		} {
			node, err := views.Build("picker", values.ViewInput{
				Nav: &optNav,
				Params: values.Map{
					"id":           "mp",
					"checkField":   "selected",
					"autoFilter":   true,
					"mode":         tc.mode,
					"width":        sz.innerW,
					"columnLabels": []string{"", "Option", "Description"},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			overlay := ochazukeui.ViewNode{
				ID: "z1", Kind: ochazukeui.KindOverlay, Title: "Select options", Border: true,
				Children: []ochazukeui.ViewNode{node},
			}
			plain := renderPlain(t, overlay, "mp/options", sz.termW, sz.termH)
			if !strings.Contains(plain, tc.want) {
				t.Fatalf("%s (%s) clipped %q in multi_picker summary:\n%s", sz.name, tc.mode, tc.want, plain)
			}
		}
	}
}

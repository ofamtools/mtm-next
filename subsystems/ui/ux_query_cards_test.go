package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestQueryModalNoDoubleCursorCompactFooterSummaryAndDisambiguation(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "forAgent", Kind: values.FieldBool},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "todo", Label: "todo"},
				{Value: "active", Label: "active"},
				{Value: "done", Label: "done"},
			}},
			{Name: "agentDispatchedAt", Kind: values.FieldTime},
			{Name: "agentDispatchedPane", Kind: values.FieldText},
			{Name: "defaultHarness", Kind: values.FieldText},
			{Name: "defaultContextMd", Kind: values.FieldText},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{"title": "Alpha"}, nil, nil)
	nav := values.NewNav("Tasks", values.NewRecordSet([]values.Record{rec}, nil))
	draft, err := nav.QueryDraft(values.QueryFilter, []string{"title", "workStatus"})
	if err != nil {
		t.Fatal(err)
	}

	// Disambiguation preserves distinguishing suffixes when truncated prefixes collide.
	for _, maxW := range []int{12, 16} {
		labels := disambiguateBadgeLabels(draft.Badges(), maxW)
		var atLabel, paneLabel string
		for i, b := range draft.Badges() {
			switch b.Value {
			case "agentDispatchedAt":
				atLabel = labels[i]
			case "agentDispatchedPane":
				paneLabel = labels[i]
			}
		}
		if atLabel == "" || paneLabel == "" {
			t.Fatalf("missing agentDispatched badges at maxW=%d: %v", maxW, labels)
		}
		if atLabel == paneLabel {
			t.Fatalf("truncated labels collided at maxW=%d: %q == %q", maxW, atLabel, paneLabel)
		}
		if len([]rune(atLabel)) > maxW || len([]rune(paneLabel)) > maxW {
			t.Fatalf("disambiguated labels exceeded maxW=%d: %q (%d), %q (%d)", maxW, atLabel, len([]rune(atLabel)), paneLabel, len([]rune(paneLabel)))
		}
		if !strings.HasSuffix(atLabel, "at") || !strings.HasSuffix(paneLabel, "pane") {
			t.Fatalf("disambiguated labels lost distinguishing suffix at maxW=%d: %q, %q", maxW, atLabel, paneLabel)
		}
	}

	for _, tc := range []struct {
		name         string
		termW, termH int
		modalInnerW  int
	}{
		{name: "80x23", termW: 80, termH: 23, modalInnerW: 44},
		{name: "120x38", termW: 120, termH: 38, modalInnerW: 68},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, passW := range []int{0, tc.modalInnerW} {
				params := values.Map{
					"id":           "query",
					"badgeColumns": 4,
					"modes":        map[string]any{"f": "Filter", "s": "Sort", "g": "Group", "v": "Show/Hide"},
					"groups":       map[string]any{"toggle": "TOGGLES", "choice": "CHOICES", "text": "TEXT / DATES"},
				}
				if passW > 0 {
					params["width"] = passW
				}
				editor, err := views.Build("query-editor", values.ViewInput{Query: &draft, Params: params})
				if err != nil {
					t.Fatal(err)
				}
				overlay := ochazukeui.ViewNode{
					ID: "z1", Kind: ochazukeui.KindOverlay, Title: "Collection Query", Border: true,
					Children: []ochazukeui.ViewNode{editor},
				}
				plain := renderPlain(t, overlay, "query/input", tc.termW, tc.termH)
				if strings.Contains(plain, "▎ ▎") || strings.Contains(plain, "▎▎") {
					t.Fatalf("double cursor rendered at %s (width=%d):\n%s", tc.name, passW, plain)
				}
				if !strings.Contains(plain, "▎") {
					t.Fatalf("expected single input cursor bar at %s (width=%d):\n%s", tc.name, passW, plain)
				}
				for _, want := range []string{"Ctrl+R reset", "Ctrl+X clear", "#f Filter", "#s Sort", "#g Group", "#v Cols"} {
					if !strings.Contains(plain, want) {
						t.Fatalf("missing %q at %s (width=%d):\n%s", want, tc.name, passW, plain)
					}
				}
				if strings.Contains(plain, "#v: Show/H") {
					t.Fatalf("clipped #v: Show/Hide header at %s (width=%d):\n%s", tc.name, passW, plain)
				}
			}
		})
	}
}

func TestTableHeadersHumanizedAndSingleColumnQueryHeaderCompact(t *testing.T) {
	t.Parallel()
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, values.Schema{Kind: "task"}, values.Map{"title": "Alpha"}, nil, nil)
	nav := values.NewNav("Tasks", values.NewRecordSet([]values.Record{rec}, nil))

	got := tableColumnHeaders(nav, []string{"workStatus", "runStatus", "dueAt", "flags"}, 0)
	want := []string{"▾ Work status", "Run status", "Due at", "Flags"}
	if !slices.Equal(got, want) {
		t.Fatalf("tableColumnHeaders = %v, want %v", got, want)
	}

	// 1-column table (like Files) omits multi-column clutter and fits narrow panes.
	single := columnQueryHeader(nav, []string{"name"}, "files")
	if len(single) != 1 {
		t.Fatalf("idle 1-col columnQueryHeader returned %d nodes, want 1", len(single))
	}
	singleText, _ := single[0].Props["text"].(string)
	for _, forbidden := range []string{"←/→", "Cols 1/1", "V cols", "B group", "X clear"} {
		if strings.Contains(singleText, forbidden) {
			t.Fatalf("1-col header %q must not contain multi-column clutter %q", singleText, forbidden)
		}
	}
	if len([]rune(singleText)) > 20 {
		t.Fatalf("1-col header %q (%d chars) is too wide for narrow Files sidebar", singleText, len([]rune(singleText)))
	}

	// Multi-column header humanizes focused column and preserves Cols X/Y.
	nav = nav.MoveColumn(1, 4)
	multi := columnQueryHeader(nav, []string{"title", "workStatus", "runStatus", "dueAt"}, "tasks")
	if len(multi) != 2 {
		t.Fatalf("multi-col columnQueryHeader returned %d nodes, want 2", len(multi))
	}
	summaryText, _ := multi[0].Props["text"].(string)
	controlText, _ := multi[1].Props["text"].(string)
	if !strings.Contains(summaryText, "Cols 4/4") {
		t.Fatalf("multi-col summary = %q, want Cols 4/4", summaryText)
	}
	if !strings.Contains(controlText, "▾ Work status") {
		t.Fatalf("multi-col controls = %q, want humanized focused column", controlText)
	}

	// Width-aware columnQueryHeader drops secondary hints cleanly before clipping at 80x23 / 120x38.
	narrow := columnQueryHeader(nav, []string{"title", "workStatus", "runStatus", "dueAt"}, "tasks", 40)
	narrowSummary, _ := narrow[0].Props["text"].(string)
	narrowControls, _ := narrow[1].Props["text"].(string)
	if len([]rune(narrowSummary)) > 40 {
		t.Fatalf("narrow summary exceeded 40 chars: %q (%d)", narrowSummary, len([]rune(narrowSummary)))
	}
	if len([]rune(narrowControls)) > 40 {
		t.Fatalf("narrow controls exceeded 40 chars: %q (%d)", narrowControls, len([]rune(narrowControls)))
	}
	if strings.Contains(narrowControls, "X clear") || strings.Contains(narrowControls, "V cols") || strings.Contains(narrowControls, "B group") {
		t.Fatalf("narrow controls did not drop secondary hints: %q", narrowControls)
	}

	medium := columnQueryHeader(nav, []string{"title", "workStatus", "runStatus", "dueAt"}, "tasks", 62)
	mediumControls, _ := medium[1].Props["text"].(string)
	if len([]rune(mediumControls)) > 62 {
		t.Fatalf("medium controls exceeded 62 chars: %q (%d)", mediumControls, len([]rune(mediumControls)))
	}
	if !strings.Contains(mediumControls, "V cols") || strings.Contains(mediumControls, "X clear") {
		t.Fatalf("medium controls should include V cols and drop X clear cleanly: %q", mediumControls)
	}

	wide := columnQueryHeader(nav, []string{"title", "workStatus", "runStatus", "dueAt"}, "tasks", 80)
	wideControls, _ := wide[1].Props["text"].(string)
	if !strings.Contains(wideControls, "X clear") {
		t.Fatalf("wide controls missing X clear: %q", wideControls)
	}
}

func TestRichViewNoDuplicateItemsAndPopulatedMetadata(t *testing.T) {
	t.Parallel()
	g, views, loader, proj := setup(t)
	g.schemas["task"] = values.Schema{
		Kind:           "task",
		Title:          "Task",
		Plural:         "Tasks",
		SummaryField:   "title",
		DefaultColumns: []string{"title", "workStatus", "priority", "summary"},
		Fields: []values.Field{
			{Name: "title", Label: "Title", Kind: values.FieldText},
			{Name: "workStatus", Label: "Status", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "todo", Label: "Todo"},
				{Value: "active", Label: "Active"},
				{Value: "done", Label: "Done"},
			}},
			{Name: "priority", Label: "Priority", Kind: values.FieldChoice, Choices: []values.ChoiceOption{
				{Value: "P0", Label: "P0"},
				{Value: "P1", Label: "P1"},
			}},
			{Name: "summary", Label: "Summary", Kind: values.FieldText},
		},
	}
	g.raw = map[values.Ref]values.Map{}
	g.order = nil
	g.add("task", "t1", values.Map{"title": "Alpha task", "workStatus": "active", "priority": "P0", "summary": "Ship slice 2"})
	g.add("task", "t2", values.Map{"title": "Beta task", "workStatus": "todo", "priority": "P1", "summary": "Verify render"})
	g.add("task", "t3", values.Map{"title": "Gamma task", "workStatus": "done", "priority": "P1", "summary": "All green"})

	// Ungrouped Rich route renders each task once inside the panel with populated schema metadata.
	page, err := loader.Open(values.Route{View: "rich", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	tree := proj.Project(loader.Mount(page))
	richRegion, ok := findNode(tree.Root(), "z0/"+page.Regions()[0].ID()+"/view")
	if !ok {
		t.Fatal("missing rich view node")
	}
	if len(richRegion.Children) != 1 || richRegion.Children[0].Kind != ochazukeui.KindScroll {
		t.Fatalf("ungrouped Rich should render only cards scroll, got %+v", richRegion.Children)
	}
	plain := renderPlain(t, richRegion, tree.FocusID(), 100, 24)
	for _, title := range []string{"Alpha task", "Beta task", "Gamma task"} {
		if count := strings.Count(plain, title); count != 1 {
			t.Fatalf("ungrouped Rich rendered %q %d times (want 1):\n%s", title, count, plain)
		}
	}
	for _, want := range []string{"active", "P0", "Ship slice 2"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("ungrouped Rich missing populated card metadata %q:\n%s", want, plain)
		}
	}

	// Grouped Rich view shows compact group headings without duplicating tasks in a tree.
	set, err := g.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	groupedNav := values.NewGroupedNav("Tasks", set.GroupBy("workStatus")...)
	richNode, err := views.Build("rich", values.ViewInput{Nav: &groupedNav, Params: values.Map{"id": "rich"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(richNode.Children) != 2 || richNode.Children[0].Kind != ochazukeui.KindTree || richNode.Children[1].Kind != ochazukeui.KindScroll {
		t.Fatalf("grouped Rich children = %+v", richNode.Children)
	}
	if richNode.Children[0].Box.FixedH != 3 {
		t.Fatalf("grouped Rich heading FixedH = %d, want 3", richNode.Children[0].Box.FixedH)
	}
	groupedPlain := renderPlain(t, richNode, richNode.Props["focusTarget"].(string), 100, 24)
	for _, title := range []string{"Alpha task", "Beta task", "Gamma task"} {
		if count := strings.Count(groupedPlain, title); count != 1 {
			t.Fatalf("grouped Rich rendered %q %d times (want 1):\n%s", title, count, groupedPlain)
		}
	}
}

func TestTerminalWaitingCopyIsModeAware(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	pane := values.NewRecord(
		values.Ref{Kind: "pane", ID: "p1"},
		values.Schema{Kind: "pane", Fields: []values.Field{{Name: "title"}, {Name: "runStatus"}}},
		values.Map{"title": "worker", "runStatus": "idle"},
		nil, nil,
	)

	cases := []struct {
		name      string
		input     bool
		mode      string
		want      string
		forbidden string
	}{
		{
			name: "browse",
			mode: values.TerminalBrowseMode,
			want: "Press i to type or n to launch a shell.",
		},
		{
			name:      "input",
			input:     true,
			mode:      values.TerminalInputMode,
			want:      "Terminal input active · press Ctrl+A d to detach",
			forbidden: "Press i to type",
		},
		{
			name:      "leader",
			mode:      values.TerminalLeaderMode,
			want:      "Leader · d detach · q browse · z zoom · [ scroll",
			forbidden: "Press i to type",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node, err := views.Build("screen", values.ViewInput{
				Record:        &pane,
				TerminalInput: tc.input,
				Params:        values.Map{"id": "term", "paneID": "p1", "terminalMode": tc.mode},
			})
			if err != nil {
				t.Fatal(err)
			}
			plain := renderPlain(t, node, node.ID, 100, 8)
			if !strings.Contains(plain, tc.want) {
				t.Fatalf("%s waiting terminal missing %q:\n%s", tc.name, tc.want, plain)
			}
			if tc.forbidden != "" && strings.Contains(plain, tc.forbidden) {
				t.Fatalf("%s waiting terminal still rendered %q:\n%s", tc.name, tc.forbidden, plain)
			}
		})
	}
}

func TestTerminalExitedAndMissingPaneNeverShowsErrorBadge(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	pane := values.NewRecord(
		values.Ref{Kind: "pane", ID: "p1"},
		values.Schema{Kind: "pane", Fields: []values.Field{{Name: "title"}, {Name: "runStatus"}}},
		values.Map{"title": "worker", "runStatus": "dead"},
		nil, nil,
	)
	cases := []struct {
		name      string
		buffer    values.TerminalBuffer
		wantBadge string
		wantText  string
	}{
		{
			name:      "exited buffer",
			buffer:    values.NewTerminalBuffer("p1", nil, nil, nil, values.Size{}).WithExited(true),
			wantBadge: "EXITED",
			wantText:  "The pane has exited.",
		},
		{
			name:      "legacy ErrNoPane string",
			buffer:    values.NewTerminalBuffer("p1", nil, nil, nil, values.Size{}).WithStatus("", false, "", "terminal: no such pane: p1"),
			wantBadge: "EXITED",
			wantText:  "The pane has exited.",
		},
		{
			name:      "daemon offline",
			buffer:    values.NewTerminalBuffer("p1", nil, nil, nil, values.Size{}).WithStatus("", false, "", "connection refused"),
			wantBadge: "OFFLINE",
			wantText:  "connection refused",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := tc.buffer
			node, err := views.Build("screen", values.ViewInput{
				Record:   &pane,
				Terminal: &buf,
				Params:   values.Map{"id": "term", "paneID": "p1", "terminalMode": values.TerminalBrowseMode},
			})
			if err != nil {
				t.Fatal(err)
			}
			plain := renderPlain(t, node, node.ID, 100, 8)
			badges, _ := node.Props["panelBadges"].([]ochazukeui.Badge)
			foundWant := false
			for _, b := range badges {
				if b.Text == "ERROR" || b.Tone == "error" {
					t.Fatalf("%s emitted error badge %+v", tc.name, b)
				}
				if b.Text == tc.wantBadge {
					foundWant = true
				}
			}
			if !foundWant {
				t.Fatalf("%s missing badge %q in %+v", tc.name, tc.wantBadge, badges)
			}
			if !strings.Contains(plain, tc.wantText) || !strings.Contains(plain, "Press n to launch a shell.") {
				t.Fatalf("%s missing expected copy %q:\n%s", tc.name, tc.wantText, plain)
			}
		})
	}
}

func TestFilesEmptyDetailConfigCopy(t *testing.T) {
	t.Parallel()
	cfg, found, err := EmbeddedPages().PageConfig("files")
	if err != nil || !found {
		t.Fatalf("load files page config: found=%t err=%v", found, err)
	}
	for _, rc := range cfg.Regions {
		if rc.ID == "file" {
			got := values.Args(rc.ViewParams).String("emptyText", "")
			if got != "Select a file or folder to inspect" {
				t.Fatalf("files preview emptyText = %q, want %q", got, "Select a file or folder to inspect")
			}
			return
		}
	}
	t.Fatal("files page config missing file region")
}

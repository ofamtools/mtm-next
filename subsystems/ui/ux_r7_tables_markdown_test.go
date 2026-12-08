package ui

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestMarkdownEmptyStateForDetachedTemplatePages(t *testing.T) {
	t.Parallel()
	_, views, loader, projector := setup(t)

	// Direct buildMarkdown with no record and no markdown text yields a helpful muted empty state.
	node, err := views.Build("markdown", values.ViewInput{Params: values.Map{"id": "md"}})
	if err != nil {
		t.Fatal(err)
	}
	if node.Kind != ochazukeui.KindScroll || len(node.Children) != 1 {
		t.Fatalf("buildMarkdown structure = %+v, want KindScroll with 1 child", node)
	}
	emptyChild := node.Children[0]
	if emptyChild.Kind != ochazukeui.KindText || emptyChild.Tone != "muted" {
		t.Fatalf("empty markdown child = %+v, want muted KindText", emptyChild)
	}
	emptyText, _ := emptyChild.Props["text"].(string)
	if !strings.Contains(emptyText, "No file or document selected") || !strings.Contains(emptyText, "Files (6)") {
		t.Fatalf("empty markdown text = %q, want guidance pointing to Files (6)", emptyText)
	}

	// Opening standalone File code (page:code) and File text (page:text) without a file ref renders non-blank guidance.
	for _, view := range []string{"code", "text"} {
		page, err := loader.Open(values.Route{View: view})
		if err != nil {
			t.Fatalf("open %s: %v", view, err)
		}
		screen := loader.Mount(page).WithSize(values.Size{Width: 80, Height: 23})
		tree := projector.Project(screen)
		plain := renderPlain(t, tree.Root(), tree.FocusID(), 80, 23)
		if !strings.Contains(plain, "No file or document selected") {
			t.Fatalf("standalone %s page rendered blank/missing empty guidance:\n%s", view, plain)
		}
	}

	// When explicit markdown text OR a record is provided, KindMarkdown stays intact.
	explicit, err := views.Build("markdown", values.ViewInput{Params: values.Map{"id": "md", "markdown": "# Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	if explicit.Children[0].Kind != ochazukeui.KindMarkdown || explicit.Children[0].Props["markdown"] != "# Hello" {
		t.Fatalf("explicit markdown child = %+v, want KindMarkdown # Hello", explicit.Children[0])
	}

	rec := values.NewRecord(values.Ref{Kind: "document", ID: "d1"}, values.Schema{Kind: "document"}, values.Map{"body": ""}, nil, nil)
	withRec, err := views.Build("markdown", values.ViewInput{Record: &rec, Params: values.Map{"id": "md"}})
	if err != nil {
		t.Fatal(err)
	}
	if withRec.Children[0].Kind != ochazukeui.KindMarkdown {
		t.Fatalf("attached record child = %+v, want KindMarkdown", withRec.Children[0])
	}
}

func TestNarrowTableResponsiveColumnsAndOptOut(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	cols := []string{"subject", "msgKind", "fromPane", "toPane", "lane", "read"}
	schema := values.Schema{
		Kind: "message", Title: "Message", Plural: "Messages", SummaryField: "subject",
		DefaultColumns: cols,
		Fields: []values.Field{
			{Name: "subject", Kind: values.FieldText},
			{Name: "msgKind", Kind: values.FieldChoice},
			{Name: "fromPane", Kind: values.FieldText},
			{Name: "toPane", Kind: values.FieldText},
			{Name: "lane", Kind: values.FieldText},
			{Name: "read", Kind: values.FieldBool},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "message", ID: "m1"}, schema, values.Map{
		"subject":  "Review Slice 3",
		"msgKind":  "review_request",
		"fromPane": "worker-3",
		"toPane":   "orchestrator",
		"lane":     "lane-ux",
		"read":     false,
	}, nil, nil)
	nav := values.NewNav("Messages", values.NewRecordSet([]values.Record{rec}, nil))

	// At width=41 (80x23 split left table), 6 columns adapt to 3 readable columns.
	narrowNode, err := views.Build("table", values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"id": "inbox", "table.overflow": "fit", "width": 41, "columnQuery": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	narrowHeaders, _ := narrowNode.Props["columns"].([]string)
	if !slices.Equal(narrowHeaders, []string{"▾ Subject", "Msg kind", "From pane"}) {
		t.Fatalf("width=41 headers = %v, want [▾ Subject, Msg kind, From pane]", narrowHeaders)
	}
	plain := renderPlain(t, narrowNode, "inbox", 41, 8)
	for _, want := range []string{"Subject", "Msg kind", "From pane"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("width=41 rendered table missing readable header %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "▾ S…") || strings.Contains(plain, "▸ m…") {
		t.Fatalf("width=41 table still crushed columns:\n%s", plain)
	}

	// Active sort column ("read") is preserved even though it is beyond maxCols.
	sortedNav := nav.SortBy("read", true)
	sortedNode, err := views.Build("table", values.ViewInput{
		Nav:    &sortedNav,
		Params: values.Map{"id": "inbox", "table.overflow": "fit", "width": 41, "columnQuery": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	sortedHeaders, _ := sortedNode.Props["columns"].([]string)
	if len(sortedHeaders) != 3 || !strings.HasPrefix(sortedHeaders[2], "Read ↓1") {
		t.Fatalf("sorted narrow headers = %v, want 3 cols preserving Read ↓1", sortedHeaders)
	}

	// Active filter column ("lane") is preserved.
	filteredNav := nav.WithFilter(values.FilterSpec{Field: "lane", Query: "lane-ux"})
	filteredNode, err := views.Build("table", values.ViewInput{
		Nav:    &filteredNav,
		Params: values.Map{"id": "inbox", "table.overflow": "fit", "width": 41, "columnQuery": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	filteredHeaders, _ := filteredNode.Props["columns"].([]string)
	if len(filteredHeaders) != 3 || !strings.Contains(filteredHeaders[2], "Lane") {
		t.Fatalf("filtered narrow headers = %v, want 3 cols preserving Lane", filteredHeaders)
	}

	// Active group column ("toPane") is preserved.
	groupedNav := nav.GroupBy("toPane")
	groupedNode, err := views.Build("table", values.ViewInput{
		Nav:    &groupedNav,
		Params: values.Map{"id": "inbox", "table.overflow": "fit", "width": 41, "columnQuery": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	groupedHeaders, _ := groupedNode.Props["columns"].([]string)
	if len(groupedHeaders) != 3 || !strings.Contains(groupedHeaders[2], "To pane") {
		t.Fatalf("grouped narrow headers = %v, want 3 cols preserving To pane", groupedHeaders)
	}

	// Opt-out adaptiveNarrow=false keeps all 6 columns.
	optOutNode, err := views.Build("table", values.ViewInput{
		Nav:    &nav,
		Params: values.Map{"id": "inbox", "table.overflow": "fit", "width": 41, "adaptiveNarrow": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := optOutNode.Props["columns"].([]string); len(got) != 6 {
		t.Fatalf("adaptiveNarrow=false kept %d cols (%v), want 6", len(got), got)
	}

	// Unspecified width (0) and wide width (60) keep all 6 columns.
	for _, w := range []int{0, 60} {
		fullNode, err := views.Build("table", values.ViewInput{
			Nav:    &nav,
			Params: values.Map{"id": "inbox", "table.overflow": "fit", "width": w},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := fullNode.Props["columns"].([]string); len(got) != 6 {
			t.Fatalf("width=%d kept %d cols (%v), want 6", w, len(got), got)
		}
	}
}

func TestNarrowEditSubmitLabelDoesNotClipMidWord(t *testing.T) {
	t.Parallel()
	_, views, _, _ := setup(t)
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{{Name: "title", Kind: values.FieldText}},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{"title": "Alpha"}, nil, nil)

	wideNode, err := views.Build("edit", values.ViewInput{Record: &rec, Params: values.Map{"id": "edit", "width": 60}})
	if err != nil {
		t.Fatal(err)
	}
	if got := wideNode.Props["submitLabel"]; got != "Enter edit field · auto-saves" {
		t.Fatalf("wide submitLabel = %q, want full label", got)
	}

	narrowNode, err := views.Build("edit", values.ViewInput{Record: &rec, Params: values.Map{"id": "edit", "width": 32}})
	if err != nil {
		t.Fatal(err)
	}
	if got := narrowNode.Props["submitLabel"]; got != "Enter edit · auto-saves" {
		t.Fatalf("narrow submitLabel = %q, want %q", got, "Enter edit · auto-saves")
	}
	plain := renderPlain(t, narrowNode, "edit", 32, 8)
	if !strings.Contains(plain, "enter edit · auto-saves") {
		t.Fatalf("narrow edit form clipped submitLabel at width=32:\n%s", plain)
	}

	ultraThinNode, err := views.Build("edit", values.ViewInput{Record: &rec, Params: values.Map{"id": "edit", "width": 24}})
	if err != nil {
		t.Fatal(err)
	}
	if got := ultraThinNode.Props["submitLabel"]; got != "Enter edit · saves" {
		t.Fatalf("ultra-thin submitLabel = %q, want %q", got, "Enter edit · saves")
	}
	thinPlain := renderPlain(t, ultraThinNode, "edit", 24, 8)
	if !strings.Contains(thinPlain, "enter edit · saves") {
		t.Fatalf("ultra-thin edit form clipped submitLabel at width=24:\n%s", thinPlain)
	}
}

func TestQueryModalFooterPlainEnglishAndNoDuplicateStatusHints(t *testing.T) {
	t.Parallel()
	schema := values.Schema{
		Kind: "task", Title: "Task", Plural: "Tasks", SummaryField: "title",
		Fields: []values.Field{
			{Name: "title", Kind: values.FieldText},
			{Name: "workStatus", Kind: values.FieldChoice, Choices: []values.ChoiceOption{{Value: "open", Label: "open"}}},
		},
	}
	rec := values.NewRecord(values.Ref{Kind: "task", ID: "t1"}, schema, values.Map{"title": "Alpha"}, nil, nil)
	nav := values.NewNav("Tasks", values.NewRecordSet([]values.Record{rec}, nil))
	draft, err := nav.QueryDraft(values.QueryFilter, []string{"title", "workStatus"})
	if err != nil {
		t.Fatal(err)
	}

	states := []struct {
		name           string
		zone           values.QueryZone
		editingPattern bool
		want           []string
	}{
		{name: "input", zone: values.QueryInput, want: []string{"#f #s #g #v", "Tab badges", "Ctrl+R reset", "Ctrl+X clear"}},
		{name: "badges", zone: values.QueryBadges, want: []string{"hjkl move", "Space toggle", "Tab config", "Ctrl+R reset", "Ctrl+X clear"}},
		{name: "config", zone: values.QueryConfig, want: []string{"hjkl move", "Space toggle", "i pattern", "Ctrl+R reset", "Ctrl+X clear"}},
		{name: "pattern", zone: values.QueryConfig, editingPattern: true, want: []string{"Esc: exit pattern", "Ctrl+T match", "Ctrl+O logic"}},
	}

	// Verify buildQueryEditor wires queryFooterHint end-to-end.
	editor, err := buildQueryEditor(values.ViewInput{
		Query:  &draft,
		Params: values.Map{"id": "q", "width": 72},
	})
	if err != nil {
		t.Fatal(err)
	}
	hintNode, ok := findNode(editor, "q/hint")
	if !ok {
		t.Fatalf("buildQueryEditor missing q/hint child")
	}
	if text, _ := hintNode.Props["text"].(string); !strings.Contains(text, "Ctrl+R reset") || strings.Contains(text, "Enter: apply") {
		t.Fatalf("buildQueryEditor hint = %q, want plain Ctrl+R reset without Enter: apply", text)
	}

	for _, st := range states {
		for _, tc := range []struct {
			name  string
			width int
			wantH int
		}{
			{name: "narrow_44", width: 44, wantH: 2},
			{name: "wide_72", width: 72, wantH: 1},
		} {
			hint := queryFooterHintFor("q", st.zone, st.editingPattern, values.Map{"width": tc.width})
			text, _ := hint.Props["text"].(string)
			if hint.Box.FixedH != tc.wantH {
				t.Fatalf("%s/%s FixedH = %d, want %d (text=%q)", st.name, tc.name, hint.Box.FixedH, tc.wantH, text)
			}
			for _, w := range st.want {
				if !strings.Contains(text, w) {
					t.Fatalf("%s/%s footer %q missing %q", st.name, tc.name, text, w)
				}
			}
			for _, forbidden := range []string{"Enter: apply", "Esc: close", "^R", "^X", "^T", "^O"} {
				if strings.Contains(text, forbidden) {
					t.Fatalf("%s/%s footer %q must not contain %q", st.name, tc.name, text, forbidden)
				}
			}
		}
	}
}

func TestNounPluralNormalization(t *testing.T) {
	t.Parallel()
	g, _, _, _ := setup(t)
	g.schemas["trait.overlay"] = values.Schema{Kind: "trait.overlay", Title: "Overlay", Plural: "Trait.Overlays"}
	g.schemas["context"] = values.Schema{Kind: "context", Title: "Context", Plural: "Context"}
	g.schemas["search.query"] = values.Schema{Kind: "search.query", Title: "Saved query", Plural: "Saved queries"}

	asm := &PageAssembler{reader: g}
	cases := []struct {
		kind string
		want string
	}{
		{kind: "project", want: "Projects"},
		{kind: "trait.overlay", want: "Trait Overlays"},
		{kind: "trait.split", want: "Trait Splits"},
		{kind: "task", want: "Tasks"},
		{kind: "context", want: "Context"},
		{kind: "search.query", want: "Saved queries"},
		{kind: "branch", want: "Branches"},
		{kind: "entry", want: "Entries"},
	}
	for _, tc := range cases {
		if got := asm.pluralTitle(tc.kind); got != tc.want {
			t.Errorf("pluralTitle(%q) = %q, want %q", tc.kind, got, tc.want)
		}
	}
	// Explorer nounRecord populates the normalized plural field.
	projRow := asm.nounRecord("project", 3)
	if got := projRow.Field("plural").DisplayText(); got != "Projects" {
		t.Fatalf("Explorer project plural = %q, want Projects", got)
	}
	overlayRow := asm.nounRecord("trait.overlay", 1)
	if got := overlayRow.Field("plural").DisplayText(); got != "Trait Overlays" {
		t.Fatalf("Explorer trait.overlay plural = %q, want Trait Overlays", got)
	}
}

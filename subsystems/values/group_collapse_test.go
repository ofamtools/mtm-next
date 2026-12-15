package values

import (
	"fmt"
	"slices"
	"testing"
)

func TestNavGroupCollapsePerGroupToggleAndQueryDraft(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	projA := reader.add("project", "proj-a", Map{"title": "Alpha", "starStatus": "starred"})
	projB := reader.add("project", "proj-b", Map{"title": "Beta"})
	tasks := []Record{
		reader.add("task", "t1", Map{"title": "Task 1", "project": projA.Ref(), "pinStatus": "pinned", "markStatus": "marked"}),
		reader.add("task", "t2", Map{"title": "Task 2", "project": projA.Ref(), "starStatus": "starred"}),
		reader.add("task", "t3", Map{"title": "Task 3", "project": projB.Ref(), "pinStatus": "pinned", "starStatus": "starred"}),
		reader.add("task", "t4", Map{"title": "Task 4", "project": projB.Ref()}),
	}
	schema := Schema{Kind: "task", Fields: []Field{
		{Name: "title", Label: "Title", Kind: FieldText},
		{Name: "project", Label: "Project", Kind: FieldRef, RefKind: "project"},
	}}
	set := NewRecordSet(tasks, reader).WithFields(schema.Fields)
	nav := NewNav("Tasks", set).GroupBy("project")

	// Open Group modal draft, toggle Collapse on, and apply via WithQuery.
	draft, err := nav.QueryDraft(QueryGroup, []string{"title", "project"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if draft.GroupCollapsed() {
		t.Fatal("Collapse should default to false for plain grouped Nav")
	}
	configs := draft.Configuration()
	if len(configs) != 2 || configs[1].Field != "Display" || len(configs[1].Options) != 1 || configs[1].Options[0].Label != "Collapse" {
		t.Fatalf("unexpected Group modal config rows: %+v", configs)
	}
	draft = draft.moveZone(1).move(1, "row")
	if !draft.GroupCollapseFocused() {
		t.Fatalf("expected focus on Collapse row, got zone=%v row=%d", draft.Zone(), draft.row)
	}
	draft = draft.toggle()
	if !draft.GroupCollapsed() || !draft.Configuration()[1].Options[0].Checked {
		t.Fatalf("Collapse toggle did not activate: collapsed=%v opts=%+v", draft.GroupCollapsed(), draft.Configuration()[1].Options)
	}
	if got := draft.Summary(QueryGroup); got != "project, collapsed" {
		t.Fatalf("Group summary = %q, want %q", got, "project, collapsed")
	}

	collapsed := nav.WithQuery(draft)
	if !collapsed.GroupCollapsed() {
		t.Fatal("WithQuery did not apply groupCollapsed")
	}
	if collapsed.GroupExpanded("Alpha") || collapsed.GroupExpanded("Beta") {
		t.Fatalf("expected both groups collapsed: Alpha=%v Beta=%v", collapsed.GroupExpanded("Alpha"), collapsed.GroupExpanded("Beta"))
	}
	visible := collapsed.VisibleItems().Items()
	if len(visible) != 2 {
		t.Fatalf("collapsed visible row count = %d, want 2 (1 per group)", len(visible))
	}
	for i, wantTitle := range []string{"Alpha (2)", "Beta (2)"} {
		if !IsCollapsedGroupRow(visible[i]) || visible[i].Title() != wantTitle {
			t.Fatalf("row[%d] = collapsed:%v title:%q, want true %q", i, IsCollapsedGroupRow(visible[i]), visible[i].Title(), wantTitle)
		}
		if cmd, ok := visible[i].RouteAction(); !ok || cmd.Verb != "list.toggleGroup" {
			t.Fatalf("collapsed row[%d] missing list.toggleGroup action: %+v %v", i, cmd, ok)
		}
	}

	// Expanding a single group leaves peer groups collapsed.
	expandedOne := collapsed.ToggleGroup("Alpha")
	if !expandedOne.GroupExpanded("Alpha") || expandedOne.GroupExpanded("Beta") {
		t.Fatalf("after expanding Alpha: Alpha=%v Beta=%v, want true/false", expandedOne.GroupExpanded("Alpha"), expandedOne.GroupExpanded("Beta"))
	}
	wantTitles := []string{"Task 1", "Task 2", "Beta (2)"}
	var gotTitles []string
	for _, rec := range expandedOne.VisibleItems().Items() {
		gotTitles = append(gotTitles, rec.Title())
	}
	if !slices.Equal(gotTitles, wantTitles) {
		t.Fatalf("visible titles after expanding Alpha = %v, want %v", gotTitles, wantTitles)
	}
	if selected, ok := expandedOne.Selected(); !ok || selected.Ref() != tasks[0].Ref() {
		t.Fatalf("expanding Alpha selected %v, want %v", selected.Ref(), tasks[0].Ref())
	}

	// Collapsing Alpha back returns cursor to Alpha's single collapsed row.
	recollapsed := expandedOne.CollapseGroup()
	if recollapsed.GroupExpanded("Alpha") || recollapsed.GroupExpanded("Beta") {
		t.Fatal("re-collapsing Alpha did not restore collapsed state")
	}
	if selected, ok := recollapsed.Selected(); !ok || !IsCollapsedGroupRow(selected) || selected.Title() != "Alpha (2)" {
		t.Fatalf("re-collapsing Alpha selected %v (%q), want collapsed Alpha (2)", selected.Ref(), selected.Title())
	}

	// Resetting Group mode restores default collapsed state (false).
	if reset := draft.resetMode(); reset.GroupCollapsed() {
		t.Fatal("resetMode did not restore defaultGroupCollapsed=false")
	}
}

func TestPanesNavUnreadCollapsedByDefaultWith600Items(t *testing.T) {
	t.Parallel()
	reader := newPanesTestReader()
	proj := reader.add("project", "alpha", Map{"title": "Alpha"})
	busyPane := reader.add("pane", "busy", Map{"title": "Pane Title", "project": proj.Ref(), "runStatus": "running"})
	quietPane := reader.add("pane", "quiet", Map{"title": "Pinned Pane", "project": proj.Ref(), "runStatus": "running", "pinStatus": "pinned"})

	for i := range 600 {
		// Give child items pinned/starred flags to prove they are NEVER aggregated onto the collapsed group.
		doc := reader.add("document", fmt.Sprintf("doc-%03d", i), Map{
			"title":      fmt.Sprintf("Unread doc %d", i),
			"pinStatus":  "pinned",
			"starStatus": "starred",
		})
		reader.link(busyPane, doc)
	}
	q := reader.add("question", "q1", Map{"title": "Unread question", "status": "open"})
	reader.link(quietPane, q)

	cfg := builtinPanesConfig(t)
	cfg.Focus = PaneFocusConfig{
		PaneGlyphsSetting:     "panes.paneGlyphs",
		ShowUnreadSetting:     "panes.showUnreadSection",
		CollapseUnreadSetting: "panes.collapseUnreadGroups",
		UnfocusedUnreadLabel:  "Unread",
		Palette:               []string{"◈", "◆", "▲"},
		TurnKind:              "turn",
		UnreadTypes: []PaneExtraConfig{
			{Kind: "document", Glyph: "▤", Tone: "info"},
			{Kind: "question", Glyph: "?", Tone: "warning"},
		},
	}

	// Default settings (nil or keys absent): unread always on AND collapsed by pane.
	nav, err := cfg.PanesNav("Live Panes", Route{View: "panes"}, reader, panesTestSettings{})
	if err != nil {
		t.Fatal(err)
	}
	busyGroup, ok := nav.GroupForLabel("Unread / Pane Title")
	if !ok {
		t.Fatalf("missing collapsed unread group for busy pane; groups = %v", groupLabels(nav))
	}
	if busyGroup.Items.Len() != 600 {
		t.Fatalf("busy unread count = %d, want 600", busyGroup.Items.Len())
	}
	if nav.GroupExpanded("Unread / Pane Title") || nav.GroupExpanded("Unread / Pinned Pane") {
		t.Fatal("Live Panes unread groups should be collapsed by default")
	}

	// Collapsed visible items: 2 collapsed unread rows + 2 panes in Alpha + 7 Everywhere = 11 (NOT 600+!).
	if got := nav.VisibleItems().Len(); got > 20 {
		t.Fatalf("visible rows = %d, expected collapsed unread groups to hide 600 child rows", got)
	}

	// Busy pane is unpinned; its collapsed gutter MUST NOT include child pin/star/kind glyphs.
	busyGutter := nav.CollapsedGroupGutter(busyGroup)
	var busyGlyphs []string
	for _, part := range busyGutter {
		busyGlyphs = append(busyGlyphs, part.Label)
	}
	wantBusy := []string{"●", nav.PaneGlyph(busyPane.Ref())}
	if !slices.Equal(busyGlyphs, wantBusy) {
		t.Fatalf("unpinned busy pane gutter = %v, want %v (must never aggregate child flags)", busyGlyphs, wantBusy)
	}

	// Pinned pane carries its OWN pin flag ⚑ + unread dot ● + its own pane glyph.
	quietGroup, ok := nav.GroupForLabel("Unread / Pinned Pane")
	if !ok {
		t.Fatalf("missing collapsed unread group for quiet pane; groups = %v", groupLabels(nav))
	}
	quietGutter := nav.CollapsedGroupGutter(quietGroup)
	var quietGlyphs []string
	for _, part := range quietGutter {
		quietGlyphs = append(quietGlyphs, part.Label)
	}
	wantQuiet := []string{"●", "⚑", nav.PaneGlyph(quietPane.Ref())}
	if !slices.Equal(quietGlyphs, wantQuiet) {
		t.Fatalf("pinned pane gutter = %v, want %v", quietGlyphs, wantQuiet)
	}

	// Expanding only Pinned Pane leaves the 600-item Pane Title collapsed.
	openedQuiet := nav.ToggleGroup("Unread / Pinned Pane")
	if !openedQuiet.GroupExpanded("Unread / Pinned Pane") || openedQuiet.GroupExpanded("Unread / Pane Title") {
		t.Fatal("toggling Pinned Pane should leave Pane Title collapsed")
	}

	// Opt-out setting panes.showUnreadSection=false hides the unfocused Unread section.
	noUnread, err := cfg.PanesNav("Live Panes", Route{View: "panes"}, reader, panesTestSettings{"panes.showUnreadSection": false})
	if err != nil {
		t.Fatal(err)
	}
	if _, found := noUnread.GroupForLabel("Unread / Pane Title"); found {
		t.Fatal("panes.showUnreadSection=false still showed unread group")
	}

	// Opt-out setting panes.collapseUnreadGroups=false renders flat expanded Unread group.
	flatUnread, err := cfg.PanesNav("Live Panes", Route{View: "panes"}, reader, panesTestSettings{"panes.collapseUnreadGroups": false})
	if err != nil {
		t.Fatal(err)
	}
	if flatGroup, found := flatUnread.GroupForLabel("Unread"); !found || !flatUnread.GroupExpanded("Unread") || flatGroup.Items.Len() != 601 {
		t.Fatalf("panes.collapseUnreadGroups=false expected flat expanded Unread(601), got found=%v expanded=%v len=%d", found, flatUnread.GroupExpanded("Unread"), flatGroup.Items.Len())
	}

	// Focusing a collapsed unread pane row routes straight to the live pane workspace (never Show).
	var busyRow Record
	for _, row := range nav.VisibleItems().Items() {
		if label, ok := CollapsedGroupLabel(row); ok && label == "Unread / Pane Title" {
			busyRow = row
			break
		}
	}
	if busyRow.Ref().IsZero() {
		t.Fatal("missing collapsed unread row for Busy Pane")
	}
	gotRoute := busyRow.DefaultRoute()
	wantView := cfg.PaneView
	if wantView == "" {
		wantView = "terminal"
	}
	if gotRoute.View != wantView || gotRoute.Ref == nil || *gotRoute.Ref != busyPane.Ref() {
		t.Fatalf("collapsed unread pane route = %+v, want view=%q ref=%s", gotRoute, wantView, busyPane.Ref())
	}
}

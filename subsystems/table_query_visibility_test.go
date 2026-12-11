package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestTableQueryHeaderDefaultsToInlineAndRemovesColumnOption(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"})
	if got := setting.Field("value").DisplayText(); got != "inline" {
		t.Fatalf("table.queryHeader default = %q, want inline", got)
	}
	if opts := values.Args(setting.Raw()).Strings("options"); !slices.Equal(opts, []string{"inline", "modal", "hidden"}) {
		t.Fatalf("table.queryHeader options = %v, want [inline modal hidden]", opts)
	}

	// Removed competing column-query and filterBy verbs must not exist in catalog.
	for _, removed := range []string{
		"collection.filterBy", "list.filterBy",
		"table.prevColumn", "table.nextColumn", "table.cycleSort",
		"table.pickFilter", "table.cycleFilter", "table.toggleGroup",
		"table.pickColumns", "table.clearColumn",
	} {
		if _, ok := proto.Catalog().Open().Verb(removed); ok {
			t.Errorf("removed verb %q still present in catalog", removed)
		}
	}

	// Inline query header renders by default on main tables without changing settings.
	screen := collectionFixture(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 30}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(frame.String())
	for _, want := range []string{"#f: Filter (none)", "#s: Sort (none)", "#g: Group (none)", "#v: Show/Hide (all)", "[g f/s/b/v]"} {
		if !strings.Contains(plain, want) {
			t.Errorf("default main table missing inline query header %q:\n%s", want, plain)
		}
	}
}

func TestExplorerNounsAndPreviewQueryHiddenAndUniversalProperties(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	t1 := mustCreate(t, proto.Records(), "task", values.Map{"title": "Alpha task", "workStatus": "open", "extraBadge": "red"})
	if _, err := t1.Set("starStatus", "starred"); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, proto.Records(), "task", values.Map{"title": "Beta task", "workStatus": "active", "extraBadge": "blue"})

	tasksPage, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen := commandCollection(t, proto, proto.UI().Mount(tasksPage), "app.openExplorer", nil)
	if screen.ActiveRoute().Key() != "explorer" {
		t.Fatalf("app.openExplorer opened %q, want explorer", screen.ActiveRoute().Key())
	}

	// 1. Explorer nouns table: default columns are clean ["kind", "plural", "count"],
	// while real noun schema fields (title, icon, summaryField, defaultColumns, parent) are populated.
	nounsRegion, ok := screen.Top().Page().RegionByID("explorer/nouns")
	if !ok {
		t.Fatal("missing explorer/nouns")
	}
	initCols, _ := tableNode(t, proto, screen, nounsRegion.ID()).props["columns"].([]string)
	if !slices.Equal(initCols, []string{"kind", "plural", "count"}) {
		t.Fatalf("explorer/nouns initial columns = %v, want [kind plural count]", initCols)
	}
	var taskNoun values.Record
	for _, row := range nounsRegion.Nav().Items().Items() {
		if row.NamedKind() == "task" {
			taskNoun = row
			break
		}
	}
	if taskNoun.Ref().IsZero() || taskNoun.Field("title").DisplayText() == "" ||
		taskNoun.Field("summaryField").DisplayText() == "" ||
		taskNoun.Field("parent").DisplayText() == "" ||
		len(values.Args(taskNoun.Raw()).Strings("defaultColumns")) == 0 {
		t.Fatalf("nounRecord missing real schema fields on task: %+v", taskNoun.Raw())
	}

	// Open #v on explorer/nouns: defaults checked, hidden schema properties unchecked.
	screen = listKeys(t, proto, screen, "g", "v")
	draft := queryDraftAt(t, screen)
	if !draft.Selected("kind") || !draft.Selected("plural") || !draft.Selected("count") {
		t.Fatal("default noun columns should start checked in #v")
	}
	for _, hiddenProp := range []string{"title", "icon", "summaryField", "defaultColumns", "parent"} {
		if draft.Selected(hiddenProp) {
			t.Errorf("non-default noun property %q should start unchecked in #v", hiddenProp)
		}
		if !slices.ContainsFunc(draft.Badges(), func(b values.ChoiceOption) bool { return b.Value == hiddenProp }) {
			t.Errorf("non-default noun property %q missing from #v badges", hiddenProp)
		}
	}

	// Toggle hidden noun properties (title, summaryField) ON, filter by hidden summaryField,
	// sort by hidden title desc, and group by hidden parent.
	screen = selectQueryBadge(t, proto, screen, "v", "title")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "v", "summaryField")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "f", "summaryField")
	screen = listKeys(t, proto, screen, "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "title")
	screen = selectQueryBadge(t, proto, screen, "s", "title")
	screen = listKeys(t, proto, screen, "space", "ctrl+n", "d")
	screen = selectQueryBadge(t, proto, screen, "g", "parent")
	screen = listKeys(t, proto, screen, "space", "enter")

	afterCols, _ := tableNode(t, proto, screen, nounsRegion.ID()).props["columns"].([]string)
	if !slices.Equal(afterCols, []string{"kind", "plural", "count", "title", "summaryField"}) {
		t.Fatalf("explorer/nouns columns after #v toggle = %v", afterCols)
	}
	nounsNav := collectionRegion(t, screen).Nav()
	if !nounsNav.Filter().Active() || nounsNav.VisibleItems().Len() == 0 ||
		nounsNav.SortField() != "title" || !nounsNav.SortDesc() || nounsNav.GroupField() != "parent" {
		t.Fatalf("explorer/nouns hidden query failed: filter=%v count=%d sort=%s desc=%v group=%s",
			nounsNav.Filter().Active(), nounsNav.VisibleItems().Len(), nounsNav.SortField(), nounsNav.SortDesc(), nounsNav.GroupField())
	}

	// g R restores default columns and clears query.
	screen = listKeys(t, proto, screen, "g", "R")
	resetCols, _ := tableNode(t, proto, screen, nounsRegion.ID()).props["columns"].([]string)
	if !slices.Equal(resetCols, []string{"kind", "plural", "count"}) {
		t.Fatalf("explorer/nouns columns after g R = %v, want [kind plural count]", resetCols)
	}

	// 2. Explorer preview table (task): '/' opens query_modal, hidden universal & extra properties work across all 4 modes.
	screen = selectExplorerNoun(t, proto, screen, "task")
	screen = stepAndSettle(t, proto, screen, "tab")
	preview, _ := screen.Top().Page().RegionByID("explorer/preview")
	defaultPreviewCols, _ := tableNode(t, proto, screen, preview.ID()).props["columns"].([]string)
	if slices.Contains(defaultPreviewCols, "extraBadge") || slices.Contains(defaultPreviewCols, "starStatus") {
		t.Fatalf("explorer/preview default columns unexpectedly included hidden fields: %v", defaultPreviewCols)
	}

	screen = listKeys(t, proto, screen, "/")
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "query_modal" {
		t.Fatalf("/ on explorer/preview did not open query_modal: %s", screen.FormatSummary())
	}
	screen = selectQueryBadge(t, proto, screen, "f", "starStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = toggleQueryChoiceOption(t, proto, screen, "starStatus", "starred")
	screen = selectQueryBadge(t, proto, screen, "s", "updatedAt")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "g", "extraBadge")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "v", "starStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "v", "extraBadge")
	screen = listKeys(t, proto, screen, "space", "enter")

	previewCols, _ := tableNode(t, proto, screen, preview.ID()).props["columns"].([]string)
	if !slices.Contains(previewCols, "starStatus") || !slices.Contains(previewCols, "extraBadge") {
		t.Fatalf("explorer/preview did not show toggled hidden properties: %v", previewCols)
	}
	previewNav := collectionRegion(t, screen).Nav()
	assertTitles(t, previewNav, "Alpha task")
	if previewNav.SortField() != "updatedAt" || previewNav.GroupField() != "extraBadge" {
		t.Fatalf("explorer/preview sort/group on hidden fields failed: sort=%s group=%s", previewNav.SortField(), previewNav.GroupField())
	}

	screen = listKeys(t, proto, screen, "g", "R")
	restoredCols, _ := tableNode(t, proto, screen, preview.ID()).props["columns"].([]string)
	if !slices.Equal(restoredCols, defaultPreviewCols) {
		t.Fatalf("explorer/preview g R cols = %v, want %v", restoredCols, defaultPreviewCols)
	}
}

func TestIndexTableShowAllHideAllOnlySelectedAndHiddenProperties(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	root := mustCreate(t, proto.Records(), "task", values.Map{"title": "Root Task", "workStatus": "open", "extraTag": "zeta"})
	child := mustCreate(t, proto.Records(), "task", values.Map{"title": "Child Task", "parent": root.Ref(), "workStatus": "active", "extraTag": "alpha"})
	if _, err := child.Set("starStatus", "starred"); err != nil {
		t.Fatal(err)
	}

	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tasks.defaultView"}), "value", "table")
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, proto, proto.UI().Mount(page), "1")
	region := collectionRegion(t, screen)
	defaultCols, _ := tableNode(t, proto, screen, region.ID()).props["columns"].([]string)

	// Show All makes every universal, declared, and extra property visible in buildTable.
	screen = listKeys(t, proto, screen, "g", "v", "ctrl+n", "ctrl+n", "space", "enter")
	allCols, _ := tableNode(t, proto, screen, region.ID()).props["columns"].([]string)
	for _, want := range []string{"id", "recordKind", "createdAt", "updatedAt", "starStatus", "pinStatus", "markStatus", "archiveStatus", "snoozedUntil", "parent", "extraTag"} {
		if !slices.Contains(allCols, want) {
			t.Errorf("Show All missing column %q in %v", want, allCols)
		}
	}

	// Hide All hides all data columns (only decorator column remains if present).
	screen = listKeys(t, proto, screen, "g", "v", "ctrl+n", "ctrl+n", "l", "space", "enter")
	if visible := collectionRegion(t, screen).Nav().VisibleColumns(collectionRegion(t, screen).DefaultColumns()); len(visible) != 0 {
		t.Fatalf("Hide All left visible columns: %v", visible)
	}

	// Only Selected keeps only matching hidden extra property extraTag.
	screen = listKeys(t, proto, screen, "g", "v")
	screen = prototypeKey(t, proto, screen, "paste", "extraTag")
	screen = listKeys(t, proto, screen, "ctrl+n", "ctrl+n", "l", "l", "space", "enter")
	if visible := collectionRegion(t, screen).Nav().VisibleColumns(collectionRegion(t, screen).DefaultColumns()); !slices.Equal(visible, []string{"extraTag"}) {
		t.Fatalf("Only Selected visible columns = %v, want [extraTag]", visible)
	}

	// g R restores default columns.
	screen = listKeys(t, proto, screen, "g", "R")
	restoredCols, _ := tableNode(t, proto, screen, region.ID()).props["columns"].([]string)
	if !slices.Equal(restoredCols, defaultCols) {
		t.Fatalf("g R did not restore default columns: got %v, want %v", restoredCols, defaultCols)
	}

	// Sort and group by hidden extraTag across paged store query.
	screen = listKeys(t, proto, screen, "g", "s")
	screen = selectQueryBadge(t, proto, screen, "s", "title")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "s", "extraTag")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "g", "parent")
	screen = listKeys(t, proto, screen, "space", "enter")
	nav := collectionRegion(t, screen).Nav()
	if nav.SortField() != "extraTag" || nav.GroupField() != "parent" {
		t.Fatalf("hidden sort/group on index failed: sort=%s group=%s", nav.SortField(), nav.GroupField())
	}
}

func TestGroupedRelatedTablesToggleColumnVisibilityAndQueryHiddenProperties(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)

	lane := mustCreate(t, proto.Records(), "lane", values.Map{"title": "Lane L1", "laneStatus": "running"})
	doc := mustCreate(t, proto.Records(), "document", values.Map{"title": "Plan Dossier", "extraMeta": "alpha"})
	if _, err := doc.Set("starStatus", "starred"); err != nil {
		t.Fatal(err)
	}
	task := mustCreate(t, proto.Records(), "task", values.Map{"title": "Linked Task", "workStatus": "active", "extraMeta": "beta"})
	if _, err := lane.Relate("plan", doc.Ref()); err != nil {
		t.Fatal(err)
	}
	if _, err := lane.Relate("track", task.Ref()); err != nil {
		t.Fatal(err)
	}

	// Open lane page (lane.json has a grouped Related table with columns: ["title"]).
	ref := lane.Ref()
	page, err := proto.UI().Open(values.Route{View: "lane", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	// Focus the Related table region ("links").
	screen = listKeys(t, proto, screen, "tab")
	links := collectionRegion(t, screen)
	if !strings.HasSuffix(links.ID(), "/links") {
		t.Fatalf("focused %q, want lane links region", links.ID())
	}
	initCols, _ := tableNode(t, proto, screen, links.ID()).props["columns"].([]string)
	if !slices.Equal(initCols, []string{"title"}) {
		t.Fatalf("lane Related initial columns = %v, want [title]", initCols)
	}

	// Open #v: MUST expose column visibility on ANY property/field, NOT section names!
	screen = listKeys(t, proto, screen, "g", "v")
	draft := queryDraftAt(t, screen)
	badges := draft.Badges()
	if slices.ContainsFunc(badges, func(b values.ChoiceOption) bool { return b.Value == "Dossier / Plan Documents" || b.Value == "Tasks" }) {
		t.Fatalf("grouped table #v exposed section names instead of columns: %+v", badges)
	}
	if !draft.Selected("title") {
		t.Fatal("default column title should start checked in #v")
	}
	for _, prop := range []string{"id", "recordKind", "starStatus", "extraMeta"} {
		if draft.Selected(prop) {
			t.Errorf("hidden column %q should start unchecked in #v", prop)
		}
		if !slices.ContainsFunc(badges, func(b values.ChoiceOption) bool { return b.Value == prop }) {
			t.Errorf("property %q missing from grouped table #v: %+v", prop, badges)
		}
	}

	// Toggle hidden properties ON, filter by hidden starStatus, sort by extraMeta, group by recordKind.
	screen = selectQueryBadge(t, proto, screen, "v", "starStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "v", "extraMeta")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "f", "starStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = toggleQueryChoiceOption(t, proto, screen, "starStatus", "starred")
	screen = selectQueryBadge(t, proto, screen, "s", "extraMeta")
	screen = listKeys(t, proto, screen, "space")
	screen = selectQueryBadge(t, proto, screen, "g", "recordKind")
	screen = listKeys(t, proto, screen, "space", "enter")

	afterCols, _ := tableNode(t, proto, screen, links.ID()).props["columns"].([]string)
	if !slices.Equal(afterCols, []string{"title", "starStatus", "extraMeta"}) {
		t.Fatalf("lane Related columns after #v toggle = %v, want [title starStatus extraMeta]", afterCols)
	}
	assertTitles(t, collectionRegion(t, screen).Nav(), "Plan Dossier")
	if nav := collectionRegion(t, screen).Nav(); nav.SortField() != "extraMeta" || nav.GroupField() != "recordKind" {
		t.Fatalf("lane Related sort/group failed: sort=%s group=%s", nav.SortField(), nav.GroupField())
	}

	// g R restores default columns ["title"] and all related rows.
	screen = listKeys(t, proto, screen, "g", "R")
	restoredCols, _ := tableNode(t, proto, screen, links.ID()).props["columns"].([]string)
	if !slices.Equal(restoredCols, []string{"title"}) {
		t.Fatalf("lane Related columns after g R = %v, want [title]", restoredCols)
	}
	if got := collectionRegion(t, screen).Nav().VisibleItems().Len(); got != 2 {
		t.Fatalf("lane Related rows after g R = %d, want 2", got)
	}

	// Also verify context_item Related table (another grouped table with columns: ["title"]).
	ctx := mustCreate(t, proto.Records(), "context", values.Map{"title": "Spec Doc", "contextKind": "file", "value": "spec.md"})
	if _, err := ctx.Relate("context", task.Ref()); err != nil {
		t.Fatal(err)
	}
	ctxRef := ctx.Ref()
	ctxPage, err := proto.UI().Open(values.Route{View: "context_item", Ref: &ctxRef})
	if err != nil {
		t.Fatal(err)
	}
	ctxScreen := listKeys(t, proto, proto.UI().Mount(ctxPage), "tab", "tab")
	ctxLinks := collectionRegion(t, ctxScreen)
	if !strings.HasSuffix(ctxLinks.ID(), "/links") {
		t.Fatalf("focused %q, want context_item links region", ctxLinks.ID())
	}
	ctxScreen = listKeys(t, proto, ctxScreen, "g", "v")
	ctxScreen = selectQueryBadge(t, proto, ctxScreen, "v", "workStatus")
	ctxScreen = listKeys(t, proto, ctxScreen, "space", "enter")
	ctxCols, _ := tableNode(t, proto, ctxScreen, ctxLinks.ID()).props["columns"].([]string)
	if !slices.Equal(ctxCols, []string{"title", "workStatus"}) {
		t.Fatalf("context_item Related columns after #v toggle = %v, want [title workStatus]", ctxCols)
	}
}

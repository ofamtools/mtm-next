package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func hasOnlyArchiveDefault(nav values.Nav, value string) bool {
	return nav.Filter().OnlyEqualRule("archiveStatus", value)
}

func openQueryCollection(t *testing.T, proto *subsystems.Prototype, route values.Route, region string) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	if region != "" {
		page = page.Focus(region)
	}
	return proto.UI().Mount(page)
}

func assertCheckedQueryRule(t *testing.T, draft values.QueryDraft, field, option string) {
	t.Helper()
	for _, row := range draft.Configuration() {
		if row.Field == field && slices.ContainsFunc(row.Options, func(o values.QueryOption) bool {
			return o.Checked && strings.HasPrefix(strings.ToLower(o.Label), option+" ")
		}) {
			return
		}
	}
	t.Fatalf("expected %s=%s checked in %+v", field, option, draft.Configuration())
}

func removeQueryBadge(t *testing.T, proto *subsystems.Prototype, screen values.Screen, mode, field string) values.Screen {
	t.Helper()
	screen = selectQueryBadge(t, proto, screen, mode, field)
	if !queryDraftAt(t, screen).Selected(field) {
		t.Fatalf("expected #%s %s to start active", mode, field)
	}
	return listKeys(t, proto, screen, "space", "enter")
}

func TestTransparentQueryDefaultsIndexAndArchived(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Current task"})
	archived := createPortalRecord(t, proto, "task", values.Map{"title": "Archived task"})
	mustSet(t, archived, "archiveStatus", "archived")
	index := values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", Page: values.NewPagination(1, 1)}}
	screen := openQueryCollection(t, proto, index, "")
	screen = listKeys(t, proto, screen, "g", "f")
	draft := queryDraftAt(t, screen)
	assertCheckedQueryRule(t, draft, "archiveStatus", "active")
	if !slices.ContainsFunc(draft.Configuration()[0].Options, func(o values.QueryOption) bool {
		return o.Label == "Archived 1" && !o.Checked
	}) {
		t.Fatalf("archive options must include rows outside page 1: %+v", draft.Configuration())
	}
	screen = removeQueryBadge(t, proto, screen, "f", "archiveStatus")
	nav := collectionRegion(t, screen).Nav()
	if nav.Filter().Active() || nav.Items().TotalItems() != 2 {
		t.Fatalf("archive badge removal should reveal both tasks: %+v", nav.Filter().Rules())
	}
	screen = listKeys(t, proto, screen, ">")
	if row, ok := collectionRegion(t, screen).Selected(); !ok || row.Ref() != archived.Ref() {
		t.Fatalf("page 2 of the widened query = %v", row.Ref())
	}
	for _, reset := range [][]string{{"ctrl+r"}, {"ctrl+x"}, {"g", "F"}, {"g", "R"}} {
		t.Run(strings.Join(reset, " "), func(t *testing.T) {
			resetScreen := screen
			if len(reset) == 1 {
				resetScreen = listKeys(t, proto, resetScreen, "g", "f", reset[0])
				assertCheckedQueryRule(t, queryDraftAt(t, resetScreen), "archiveStatus", "active")
				resetScreen = listKeys(t, proto, resetScreen, "ctrl+n", "enter")
			} else {
				resetScreen = listKeys(t, proto, resetScreen, reset...)
			}
			nav := collectionRegion(t, resetScreen).Nav()
			row, ok := nav.Selected()
			if !hasOnlyArchiveDefault(nav, "active") || !ok || row.Ref() != task.Ref() || nav.Items().TotalItems() != 1 {
				t.Fatalf("reset did not restore the active-task scope: rules=%+v row=%v total=%d",
					nav.Filter().Rules(), row.Ref(), nav.Items().TotalItems())
			}
		})
	}

	route := values.Route{View: "classic_noun_archived", Params: values.Map{"kind": "task"}}
	screen = openQueryCollection(t, proto, route, "")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Archived task")
	screen = listKeys(t, proto, screen, "g", "f")
	assertCheckedQueryRule(t, queryDraftAt(t, screen), "archiveStatus", "archived")
	screen = removeQueryBadge(t, proto, screen, "f", "archiveStatus")
	if got := collectionRegion(t, screen).Nav().Items().TotalItems(); got != 2 {
		t.Fatalf("archive view without its default filter = %d tasks", got)
	}
	screen = listKeys(t, proto, screen, "g", "F")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Archived task")
}

func TestTransparentQueryDefaultsPanes(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Ship"})
	top := createPortalRecord(t, proto, "pane", values.Map{"title": "Top", "runStatus": "running", "project": project.Ref()})
	dead := createPortalRecord(t, proto, "pane", values.Map{"title": "Defunct top", "runStatus": "exited"})
	child := createPortalRecord(t, proto, "pane", values.Map{"title": "Child", "runStatus": "running", "parentPane": top.Ref()})
	deadChild := createPortalRecord(t, proto, "pane", values.Map{"title": "Defunct child", "runStatus": "exited", "parentPane": top.Ref()})
	archived := createPortalRecord(t, proto, "pane", values.Map{"title": "Archived top", "runStatus": "running"})
	mustSet(t, archived, "archiveStatus", "archived")
	archivedChild := createPortalRecord(t, proto, "pane", values.Map{"title": "Archived child", "runStatus": "running", "parentPane": top.Ref()})
	mustSet(t, archivedChild, "archiveStatus", "archived")

	testRow := func(t *testing.T, nav values.Nav, rec values.Record, wantLive, wantSubpane bool) {
		t.Helper()
		rows := nav.VisibleItems().Items()
		index := slices.IndexFunc(rows, func(row values.Record) bool { return row.Ref() == rec.Ref() })
		if index < 0 {
			t.Fatalf("%s missing from %s: %v", rec.Title(), nav.Title(), nav.Filter().Rules())
		}
		for field, want := range map[string]bool{"live": wantLive, "subpane": wantSubpane} {
			f := rows[index].Field(field)
			if got, ok := f.AsBool(); f.Kind != values.FieldBool || !ok || got != want {
				t.Fatalf("%s %s = %+v, want %t", rec.Title(), field, f, want)
			}
		}
	}
	for _, tc := range []struct {
		name     string
		view     string
		params   values.Map
		rules    map[string]string
		removed  string
		revealed values.Record
		live     bool
		child    bool
	}{
		{"Panes archive", "panes_collection", values.Map{"kind": "pane"}, map[string]string{"archiveStatus": "active"}, "archiveStatus", archived, true, false},
		{"Rail live", "panes", nil, map[string]string{"archiveStatus": "active", "live": "true", "subpane": "false"}, "live", dead, false, false},
		{"Rail subpane", "panes", nil, map[string]string{"archiveStatus": "active", "live": "true", "subpane": "false"}, "subpane", child, true, true},
		{"Rail archive", "panes", nil, map[string]string{"archiveStatus": "active", "live": "true", "subpane": "false"}, "archiveStatus", archived, true, false},
		{"Subpanes live", "panes_collection", values.Map{"children": true}, map[string]string{"archiveStatus": "active", "live": "true", "subpane": "true"}, "live", deadChild, false, true},
		{"Subpanes subpane", "panes_collection", values.Map{"children": true}, map[string]string{"archiveStatus": "active", "live": "true", "subpane": "true"}, "subpane", top, true, false},
		{"Subpanes archive", "panes_collection", values.Map{"children": true}, map[string]string{"archiveStatus": "active", "live": "true", "subpane": "true"}, "archiveStatus", archivedChild, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			region := ""
			if tc.view == "panes" {
				region = "panes/nav"
			}
			screen := openQueryCollection(t, proto, values.Route{View: tc.view, Params: tc.params}, region)
			nav := collectionRegion(t, screen).Nav()
			if got := nav.SortRules(); !slices.Equal(got, []values.SortRule{{Field: "updatedAt", Desc: true}}) {
				t.Fatalf("default sort = %+v", got)
			}
			hasRevealed := func(nav values.Nav) bool {
				return slices.ContainsFunc(nav.VisibleItems().Items(), func(row values.Record) bool { return row.Ref() == tc.revealed.Ref() })
			}
			if hasRevealed(nav) {
				t.Fatalf("default scope already shows %s", tc.revealed.Title())
			}
			screen = listKeys(t, proto, screen, "g", "f")
			draft := queryDraftAt(t, screen)
			if draft.Count(values.QueryFilter) != len(tc.rules) {
				t.Fatalf("unexpected defaults: %+v", draft.Configuration())
			}
			for field, option := range tc.rules {
				assertCheckedQueryRule(t, draft, field, option)
			}
			screen = removeQueryBadge(t, proto, screen, "f", tc.removed)
			nav = collectionRegion(t, screen).Nav()
			testRow(t, nav, tc.revealed, tc.live, tc.child)
			if tc.view == "panes" {
				groups := nav.Groups()
				if groups[len(groups)-1].Label != "Everywhere" {
					t.Fatalf("Everywhere must follow the pane groups: %v", groups)
				}
			}
			screen = listKeys(t, proto, screen, "g", "F")
			if hasRevealed(collectionRegion(t, screen).Nav()) {
				t.Fatalf("clear did not restore the %s default", tc.removed)
			}
		})
	}

	screen := openQueryCollection(t, proto, values.Route{View: "panes"}, "panes/nav")
	screen = listKeys(t, proto, screen, "g", "b")
	screen = removeQueryBadge(t, proto, screen, "g", "project")
	nav := collectionRegion(t, screen).Nav()
	if groups := nav.Groups(); nav.GroupField() != "" || len(groups) != 2 || groups[0].Label != "" || groups[1].Label != "Everywhere" {
		t.Fatalf("ungrouped rail should be flat above Everywhere: %+v", groups)
	}
	screen = listKeys(t, proto, screen, "g", "R")
	if got := collectionRegion(t, screen).Nav().GroupField(); got != "project" {
		t.Fatalf("g R grouping = %q, want project", got)
	}
}

func TestTransparentQueryDefaultsConfiguredWhereSortAndGroup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "query_default_fixture", `{
		"id": "query_default_fixture",
		"regions": [{"id":"list","kind":"list","viewKey":"table","source":{
			"from":"query","kind":"task","where":{"workStatus":"active"},
			"sort":[{"field":"title","desc":true}],"groupByParam":"groupBy"
		}}]
	}`)
	writePickerPage(t, dir, "query_default_sections", `{
		"id": "query_default_sections",
		"regions": [{"id":"list","kind":"list","viewKey":"table","source":{
			"from":"query","kind":"task","groups":[{"label":"Notes","query":{"kind":"note"}}]
		}}]
	}`)
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(openTestStore(t, "query-defaults.db"), nil, cfg)
	createPortalRecord(t, proto, "task", values.Map{"title": "Active task", "workStatus": "active"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Open task", "workStatus": "open"})
	route := values.Route{View: "query_default_fixture", Params: values.Map{"groupBy": "workStatus"}}
	screen := openQueryCollection(t, proto, route, "")
	nav := collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Active task")
	screen = listKeys(t, proto, screen, "g", "f")
	assertCheckedQueryRule(t, queryDraftAt(t, screen), "workStatus", "active")
	screen = removeQueryBadge(t, proto, screen, "f", "workStatus")
	screen = listKeys(t, proto, screen, "g", "b")
	screen = removeQueryBadge(t, proto, screen, "g", "workStatus")
	nav = collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Open task", "Active task")
	if nav.GroupField() != "" || len(nav.Groups()) != 0 {
		t.Fatalf("GroupByParam collection still grouped: %v", nav.Groups())
	}
	screen = listKeys(t, proto, screen, "g", "s")
	if d := queryDraftAt(t, screen); !d.Selected("title") || d.Summary(values.QuerySort) != "↓ title" {
		t.Fatalf("default sort missing from sort mode: %+v", d.Configuration())
	}
	screen = removeQueryBadge(t, proto, screen, "s", "title")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Active task", "Open task")
	screen = listKeys(t, proto, screen, "g", "s", "ctrl+x", "enter")
	nav = collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Active task")
	if nav.GroupField() != "workStatus" || nav.SortField() != "title" || !nav.SortDesc() {
		t.Fatalf("reset all did not restore group and sort: %+v %+v", nav.GroupFields(), nav.SortRules())
	}

	createPortalRecord(t, proto, "note", values.Map{"title": "Current note"})
	oldNote := createPortalRecord(t, proto, "note", values.Map{"title": "Archived note"})
	mustSet(t, oldNote, "archiveStatus", "archived")
	screen = openQueryCollection(t, proto, values.Route{View: "query_default_sections"}, "")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Current note")
	screen = listKeys(t, proto, screen, "g", "f")
	assertCheckedQueryRule(t, queryDraftAt(t, screen), "archiveStatus", "active")
	screen = removeQueryBadge(t, proto, screen, "f", "archiveStatus")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Current note", "Archived note")
	screen = listKeys(t, proto, screen, "g", "F")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Current note")
}

func TestMountedContextQuerySkipsUnrelatedWrites(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	context := createPortalRecord(t, proto, "context", values.Map{"title": "Keep this", "contextKind": "url"})
	screen := openQueryCollection(t, proto, values.Route{View: "classic_context_index"}, "context")
	screen = commandCollection(t, proto, screen, "query.filter", nil)
	screen = listKeys(t, proto, selectQueryBadge(t, proto, screen, "f", "contextKind"), "space")
	screen = listKeys(t, proto, toggleQueryChoiceOption(t, proto, screen, "contextKind", "URL"), "enter")
	before := screen.Top().Page().Revision()

	createPortalRecord(t, proto, "note", values.Map{"title": "Unrelated"})
	next, effects := screen.RefreshTopAsync()
	collectionLoads := slices.ContainsFunc(effects, func(effect values.Effect) bool {
		return effect.Kind == values.EffectPageLoad && effect.NodeID == ""
	})
	if collectionLoads || next.Top().Page().Revision() == before {
		t.Fatalf("unrelated write did not advance the mounted Context collection, effects=%v", effects)
	}
	nav := collectionRegion(t, next).Nav()
	if selected, ok := nav.Selected(); !ok || selected.Ref() != context.Ref() || !nav.Filter().ReferencesField("contextKind") {
		t.Fatalf("mounted result lost its selected context or applied filter")
	}
	synced, err := screen.RefreshTop()
	if err != nil {
		t.Fatal(err)
	}
	if synced.Top().Page().Revision() != next.Top().Page().Revision() {
		t.Fatal("synchronous refresh did not accept the same delta")
	}

	createPortalRecord(t, proto, "context", values.Map{"title": "Keep another", "contextKind": "url"})
	_, effects = next.RefreshTopAsync()
	if len(effects) != 1 || effects[0].Kind != values.EffectPageLoad {
		t.Fatalf("Context write did not schedule a refresh, effects=%v", effects)
	}
}

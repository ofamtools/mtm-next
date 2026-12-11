package subsystems_test

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

const classicPagesTemplate = `{
	"id": "classic_test_board",
	"title": "0 Classic Test Board",
	"titleFrom": "region",
	"origin": "classic",
	"legacyKind": "standalone",
	"defaultContainer": "tab",
	"routeDefaults": {"custom": "preserved"},
	"slots": [
		{
			"id": "records",
			"region": "primary",
			"label": "Primary rows",
			"accepts": ["items", "query"],
			"defaultViewKey": "table",
			"defaultSource": {
				"from": "items", "kind": "task",
				"items": [{"id": "example", "title": "Original row"}]
			}
		},
		{
			"id": "fallback",
			"region": "fallback",
			"label": "Fallback rows",
			"accepts": ["query"]
		},
		{
			"id": "selection",
			"region": "detail",
			"label": "Selection detail",
			"accepts": ["record"]
		}
	],
	"regions": [
		{
			"id": "primary", "title": "Template rows", "kind": "list", "viewKey": "table", "viewKeySetting": "index.view",
			"source": {"from":"items","kind":"task","items":[{"id":"example","title":"Original row"}]}
		},
		{
			"id": "fallback", "kind": "list", "viewKey": "table",
			"source": {"from":"query","kind":"note","where":{"title":"Original fallback"}}
		},
		{"id":"detail","kind":"detail","follows":"fallback","viewKey":"show","source":{"from":"record"}}
	]
}`

const classicPagesPicker = `{
	"id": "classic_test_picker",
	"title": "1 Classic Test Picker",
	"origin": "classic",
	"legacyKind": "picker",
	"defaultContainer": "overlay",
	"regions": [{
		"id":"choices", "kind":"list", "viewKey":"picker",
		"source":{"from":"items","items":[{"id":"first","title":"A choice"}]}
	}]
}`

func TestClassicPagesMountInEitherContainer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "classic_test_board", classicPagesTemplate)
	writePickerPage(t, dir, "classic_test_picker", classicPagesPicker)
	proto, tasks := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)

	// Explicit container selection takes precedence over both the new hint and
	// the existing presentation metadata on registered page definitions.
	for _, id := range []string{"classic_test_board", "classic_test_picker", "confirm_quit", "explorer"} {
		t.Run(id, func(t *testing.T) {
			params := values.Map{"origin": "caller"}
			wantParams := maps.Clone(params)
			if id == "classic_test_board" {
				wantParams["custom"] = "preserved"
			}
			args := values.Args{"page": id, "params": params}
			overlay := commandCollection(t, proto, origin, "page.openAsOverlay", args)
			assertRouteLayer(t, overlay, (values.Route{View: id, Params: wantParams}).Key(), 1)
			if got := overlay.ActiveRoute().Params; !maps.Equal(got, wantParams) {
				t.Errorf("overlay route params = %#v, want %#v", got, wantParams)
			}
			if overlay.Layers()[0].Page().Route().Key() != origin.ActiveRoute().Key() {
				t.Fatal("overlay displaced its underlying tab")
			}
			assertClassicOverlay(t, proto, overlay)
			assertRouteLayer(t, listKeys(t, proto, overlay, "esc"), origin.ActiveRoute().Key(), 0)

			tab := commandCollection(t, proto, overlay, "page.openAsTab", args)
			assertRouteLayer(t, tab, (values.Route{View: id, Params: wantParams}).Key(), 0)
			if got := tab.ActiveRoute().Params; !maps.Equal(got, wantParams) {
				t.Errorf("tab route params = %#v, want %#v", got, wantParams)
			}
			if got := tab.Tabs().Len(); got != 2 {
				t.Fatalf("open as tab left %d tabs, want 2", got)
			}
			for _, node := range proto.UI().Project(tab).Nodes() {
				if node.Kind == "overlay" {
					t.Fatal("tab projected an overlay")
				}
			}
		})
	}
	t.Run("with a record ref", func(t *testing.T) {
		ref := tasks[0].Ref()
		params := values.Map{"origin": "caller"}
		args := values.Args{"page": "show", "ref": ref, "params": params}
		overlay := commandCollection(t, proto, origin, "page.openAsOverlay", args)
		assertRouteLayer(t, overlay, "show:"+ref.String(), 1)
		if got := overlay.ActiveRoute().Params; !maps.Equal(got, params) {
			t.Errorf("overlay route params = %#v, want %#v", got, params)
		}
		tab := commandCollection(t, proto, overlay, "page.openAsTab", args)
		assertRouteLayer(t, tab, "show:"+ref.String(), 0)
		if got := tab.ActiveRoute().Params; !maps.Equal(got, params) {
			t.Errorf("tab route params = %#v, want %#v", got, params)
		}
	})
}

func TestClassicPagesExplorerActions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "classic_test_board", classicPagesTemplate)
	writePickerPage(t, dir, "classic_test_picker", classicPagesPicker)
	writePickerPage(t, dir, "classic_test_unmarked", `{
		"id":"classic_test_unmarked","title":"Unmarked",
		"regions":[{"kind":"markdown","viewKey":"markdown"}]
	}`)
	proto, _ := openConfiguredPrototype(t, dir)
	explorer := listKeys(t, proto, mountPickerOrigin(t, proto), "g", "O")
	assertRouteLayer(t, explorer, "classic_pages", 0)

	pages := classicPageRegion(t, explorer, "pages")
	rows := pages.Nav().Items().Items()
	for _, row := range rows {
		if origin := row.Field("origin").DisplayText(); origin != "classic" {
			t.Errorf("explorer lists %s with origin %q", row.Ref(), origin)
		}
	}
	for _, id := range []string{"classic_test_board", "classic_test_picker"} {
		if !slices.ContainsFunc(rows, func(rec values.Record) bool { return rec.Ref().ID == id }) {
			t.Errorf("explorer is missing %s", id)
		}
	}

	position := slices.IndexFunc(pages.Nav().VisibleItems().Items(), func(rec values.Record) bool {
		return rec.Ref().ID == "classic_test_board"
	})
	if position < 0 {
		t.Fatal("Classic Test Board has no visible row")
	}
	for range position {
		explorer = listKeys(t, proto, explorer, "j")
	}
	detail := classicPageRegion(t, explorer, "detail")
	rec, ok := explorer.Top().Page().FollowedRecord(detail)
	if !ok || rec.Ref().ID != "classic_test_board" || detail.ViewKey() != "show" {
		t.Fatalf("selected page detail = %s with view %q, want classic_test_board in Show", rec.Ref(), detail.ViewKey())
	}
	slots := classicPageRegion(t, explorer, "slots")
	if !slices.ContainsFunc(slots.Nav().Items().Items(), func(rec values.Record) bool {
		return rec.Field("label").DisplayText() == "Primary rows"
	}) {
		t.Fatalf("selected page slots missing Primary rows: %v", slots.Nav().Items().Items())
	}

	jsonView := listKeys(t, proto, explorer, "J")
	if jsonView.Top().Z() != 1 || !slices.ContainsFunc(jsonView.Top().Page().Regions(), func(r values.Region) bool {
		return strings.Contains(r.Markdown(), `"id": "classic_test_board"`) &&
			strings.Contains(r.Markdown(), `"slots":`)
	}) {
		t.Fatalf("JSON action did not show selected definition: %s", jsonView.FormatSummary())
	}
	explorer = listKeys(t, proto, jsonView, "esc")
	assertRouteLayer(t, listKeys(t, proto, explorer, "t"), (values.Route{View: "classic_test_board", Params: values.Map{"custom": "preserved"}}).Key(), 0)
	assertRouteLayer(t, listKeys(t, proto, explorer, "o"), (values.Route{View: "classic_test_board", Params: values.Map{"custom": "preserved"}}).Key(), 1)

	binder := listKeys(t, proto, explorer, "b")
	if binder.Top().Z() != 1 || binder.ActiveRoute().View != "page_slot_binder" {
		t.Fatalf("bind slots did not open the binder overlay: %s", binder.FormatSummary())
	}
	assertClassicOverlay(t, proto, binder)
	input, ok := collectionRegion(t, binder).Input()
	if !ok || !strings.Contains(input.Value(), `"records"`) || !strings.Contains(input.Value(), `"selection"`) {
		t.Fatalf("binder did not offer the selected template's slots: %s", input.Value())
	}
	binder = listKeys(t, proto, binder, "ctrl+u")
	binder = prototypeKey(t, proto, binder, "paste", `{
		"id": "bound_from_explorer",
		"title": "Installed from Explorer",
		"container": "tab",
		"slots": {"records": {"viewKey": "cards"}}
	}`)
	explorer = listKeys(t, proto, binder, "enter")
	assertRouteLayer(t, explorer, "classic_pages", 0)
	cfg, found, err := proto.Config().Pages().PageConfig("bound_from_explorer")
	if err != nil || !found {
		t.Fatalf("binder did not install a live page: %v (%v)", explorer.Notifications(), err)
	}
	if !cfg.Live || cfg.DefaultContainer != "tab" || cfg.Regions[0].ViewKey != "cards" {
		t.Fatalf("installed binder draft = %+v", cfg)
	}
}

func TestClassicPageInstallRebindsLivePage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const templateID = "classic_test_board"
	const installedID = "my_bound_notes"
	writePickerPage(t, dir, templateID, classicPagesTemplate)
	proto, _ := openConfiguredPrototype(t, dir)
	mustCreate(t, proto.Records(), "note", values.Map{"title": "Zebra", "authorKind": "owner"})
	mustCreate(t, proto.Records(), "note", values.Map{"title": "Original fallback", "authorKind": "system"})
	mustCreate(t, proto.Records(), "note", values.Map{"title": "Ant", "authorKind": "owner"})
	mustCreate(t, proto.Records(), "document", values.Map{"title": "Document without the old filter"})

	origin := mountPickerOrigin(t, proto)
	bindings := values.Map{
		"records": values.Map{
			"from": "query", "kind": "note", "where": values.Map{"authorKind": "owner"},
			"sortBy": "title", "groupBy": "authorKind", "viewKey": "tree",
		},
		"fallback":  values.Map{"kind": "document"},
		"selection": values.Map{"follows": "primary"},
	}
	args := values.Args{
		"template": templateID, "id": installedID, "title": "Bound Notes",
		"container": "overlay", "slots": bindings,
	}
	const install = "page.installFromTemplate"
	installEvent := values.CommandEvent{Command: values.Command{Verb: install, Args: args}}
	next, _ := collectionEvent(t, proto, origin, installEvent)
	if slices.ContainsFunc(next.Notifications(), func(toast values.Toast) bool { return toast.Tone == "error" }) {
		t.Fatalf("install failed: %v", next.Notifications())
	}

	reopened, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok, err := reopened.Pages().PageConfig(installedID)
	if err != nil || !ok {
		t.Fatalf("reloaded installed page = %v, %v", ok, err)
	}
	if cfg.Title != "Bound Notes" || cfg.DefaultContainer != "overlay" || !cfg.Live || cfg.RouteDefaults["custom"] != "preserved" {
		t.Fatalf("reloaded installed page lost metadata: %+v", cfg)
	}
	primary := cfg.Regions[0]
	if primary.Source.From != "query" || primary.Source.Kind != "note" ||
		primary.Source.Where["authorKind"] != "owner" || primary.Source.SortBy != "title" ||
		primary.Source.GroupBy != "authorKind" || primary.ViewKey != "tree" {
		t.Fatalf("reloaded slot = %+v", primary)
	}
	if len(primary.Source.Items) > 0 {
		t.Errorf("converted query source retained template items: %v", primary.Source.Items)
	}
	fallback := cfg.Regions[1].Source
	if fallback.From != "query" || fallback.Kind != "document" || len(fallback.Where) > 0 {
		t.Errorf("changed-kind source = %+v, want an unfiltered document query", fallback)
	}
	installed := commandCollection(t, proto, origin, "page.openAsOverlay", values.Args{"page": installedID})
	assertRouteLayer(t, installed, (values.Route{View: installedID, Params: values.Map{"custom": "preserved"}}).Key(), 1)
	page := installed.Top().Page()
	if page.Title() != "Bound Notes" || !page.Live() {
		t.Fatalf("mounted page title = %q, live = %t", page.Title(), page.Live())
	}
	region := classicPageRegion(t, installed, "primary")
	if region.ViewKey() != "tree" || region.Nav().GroupField() != "authorKind" {
		t.Fatalf("live slot view = %q, grouped by %q", region.ViewKey(), region.Nav().GroupField())
	}
	assertTitles(t, region.Nav(), "Ant", "Zebra")
	assertTitles(t, classicPageRegion(t, installed, "fallback").Nav(), "Document without the old filter")
	rec, ok := page.FollowedRecord(classicPageRegion(t, installed, "detail"))
	if !ok || rec.Title() != "Ant" {
		t.Fatalf("live detail follows %q, want Ant", rec.Title())
	}
	template := commandCollection(t, proto, origin, "page.openAsTab", values.Args{"page": templateID})
	assertTitles(t, classicPageRegion(t, template, "primary").Nav(), "Original row")
	original, ok := template.Top().Page().FollowedRecord(classicPageRegion(t, template, "detail"))
	if !ok || original.Title() != "Original fallback" {
		t.Fatalf("original detail follows %q, want Original fallback", original.Title())
	}

	read := func(id string) []byte {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(dir, "pages", id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	before := read(installedID)
	args["title"] = "Duplicate ID"
	duplicate, _ := collectionEvent(t, proto, origin, installEvent)
	if !slices.ContainsFunc(duplicate.Notifications(), func(toast values.Toast) bool {
		return toast.Tone == "error" && strings.Contains(toast.Message, "already exists")
	}) {
		t.Fatalf("duplicate install did not report the collision: %v", duplicate.Notifications())
	}
	if !bytes.Equal(read(installedID), before) || string(read(templateID)) != classicPagesTemplate {
		t.Fatal("template or installed page was overwritten")
	}
}

func TestClassicPagePreferenceIsOptIn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "classic_outline", `{
		"id":"classic_outline","title":"Classic Outline","origin":"classic","legacyKind":"page",
		"regions":[{"id":"tasks","kind":"list","viewKey":"table","source":{"from":"query","kind":"task"}}]
	}`)
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "pages.preferClassic"})
	if setting.Field("value").Value != false {
		t.Fatalf("pages.preferClassic defaults to %v, want false", setting.Field("value").Value)
	}
	for _, tc := range []struct {
		name string
		on   bool
		view string
	}{
		{name: "default off", view: "outline"},
		{name: "opt in", on: true, view: "classic_outline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if setting.Field("value").Value != tc.on {
				setting = mustSet(t, setting, "value", tc.on)
			}
			outline := mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "outline"})
			recordRoute, err := proto.Config().DefaultRoute(outline, nil)
			if err != nil || recordRoute.Key() != "show:"+outline.Ref().String() {
				t.Errorf("page record route with pages.preferClassic=%t = %s (%v), want show:page:outline", tc.on, recordRoute.Key(), err)
			}
			pageRoute, err := proto.Config().DefaultPageRoute(values.Route{View: "outline", Params: values.Map{"kind": "task"}}, nil)
			if err != nil || pageRoute.Key() != tc.view+":task" {
				t.Errorf("default page route with pages.preferClassic=%t = %s (%v), want %s:task", tc.on, pageRoute.Key(), err, tc.view)
			}
			if route := proto.TasksRoute(); route.View != tc.view {
				t.Fatalf("startup route with pages.preferClassic=%t = %s, want %s", tc.on, route.Key(), tc.view)
			}
			tasks := commandCollection(t, proto, origin, "app.openTasks", nil)
			assertRouteLayer(t, tasks, tc.view+":task", 0)
			explicit := commandCollection(t, proto, tasks, "page.openAsTab", values.Args{"page": "outline", "params": values.Map{"kind": "task"}})
			assertRouteLayer(t, explicit, "outline:task", 0)
		})
	}
}

func assertClassicOverlay(t *testing.T, proto *subsystems.Prototype, screen values.Screen) {
	t.Helper()
	for _, node := range proto.UI().Project(screen).Root().Children {
		if node.Kind == "overlay" && node.Facts["isolate"] == true {
			return
		}
	}
	t.Fatal("mounted page did not project an isolating overlay")
}

func classicPageRegion(t *testing.T, screen values.Screen, id string) values.Region {
	t.Helper()
	page := screen.Top().Page()
	region, ok := page.RegionByID(page.Route().Key() + "/" + id)
	if !ok {
		t.Fatalf("page %s has no %s region", page.Route().Key(), id)
	}
	return region
}

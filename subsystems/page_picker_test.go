package subsystems_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/decks"
	"ofam.dev/mtm-next/subsystems/values"
)

func writePickerPage(t *testing.T, dir, id, body string) {
	t.Helper()
	pages := filepath.Join(dir, "pages")
	if err := os.MkdirAll(pages, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pages, id+".json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mountPickerOrigin(t *testing.T, proto *subsystems.Prototype) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	return proto.UI().Mount(page)
}

func assertRouteLayer(t *testing.T, screen values.Screen, key string, z int) {
	t.Helper()
	if screen.Top().Z() != z || screen.ActiveRoute().Key() != key {
		t.Fatalf("got %s at Z=%d, want %s at Z=%d", screen.ActiveRoute().Key(), screen.Top().Z(), key, z)
	}
}

func TestPagePickerShortcutsListRegisteredPages(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "custom_board", customBoard)
	writePickerPage(t, dir, "custom_detail", `{
		"id": "custom_detail",
		"regions": [{"kind": "detail", "viewKey": "show", "source": {"from": "record"}}]
	}`)
	for i := range values.DefaultPageSize {
		id := fmt.Sprintf("extra_%03d", i)
		writePickerPage(t, dir, id, fmt.Sprintf(`{"id":%q,"regions":[{"kind":"markdown","viewKey":"markdown"}]}`, id))
	}
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	lastPage := fmt.Sprintf("extra_%03d", values.DefaultPageSize-1)

	for _, keys := range [][]string{{"g", "p"}, {"ctrl+p"}} {
		picker := listKeys(t, proto, origin, keys...)
		assertRouteLayer(t, picker, "page_picker", 1)
		if got := picker.Top().Page().ID(); got != "page_picker" {
			t.Fatalf("%v opened page ID %q", keys, got)
		}
		rows := collectionRegion(t, picker).Nav().VisibleItems().Items()
		hasPage := func(id string) bool {
			return slices.ContainsFunc(rows, func(row values.Record) bool {
				return row.Ref() == (values.Ref{Kind: "page", ID: id})
			})
		}
		for _, id := range []string{"portal", "rich", "explorer", "configs", "inbox", "files", "ai_tools",
			"skill_runner", "checklists", "review_deck", "index", "custom_board", lastPage} {
			if !hasPage(id) {
				t.Errorf("%v did not list page:%s", keys, id)
			}
		}
		for _, id := range []string{"custom_detail", "edit", "help", "confirm_quit", "page_picker"} {
			if hasPage(id) {
				t.Errorf("%v offered contextual page:%s as a tab", keys, id)
			}
		}
	}
	mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "custom_detail"})
}

func TestPagePickerSearchFilterSelectionAndCancel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "custom_board", customBoard)
	writePickerPage(t, dir, "custom_companion", `{"id":"custom_companion","title":"Board Alternate","regions":[{"kind":"markdown","viewKey":"markdown"}]}`)
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 40}}
	picker := listKeys(t, proto, origin, "g", "p")
	assertQueryBar(t, proto, picker, target, "", "")
	all := collectionRegion(t, picker).Nav().VisibleItems().Len()

	picker = listKeys(t, proto, picker, "down")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != 1 {
		t.Fatalf("down moved to row %d", got)
	}
	picker = listKeys(t, proto, picker, "up")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != 0 {
		t.Fatalf("up moved to row %d", got)
	}
	picker = listKeys(t, proto, picker, "ctrl+n")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != 1 {
		t.Fatalf("ctrl+n moved to row %d", got)
	}
	picker = listKeys(t, proto, picker, "ctrl+p")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != 0 {
		t.Fatalf("ctrl+p moved to row %d", got)
	}

	// Verify Vim motions and g / search when picker.autoFilterThreshold=0 (browse opt-out).
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "picker.autoFilterThreshold"})
	mustSet(t, setting, "value", 0)
	browsePicker := listKeys(t, proto, origin, "g", "p")
	browsePicker = listKeys(t, proto, browsePicker, "j")
	if got := collectionRegion(t, browsePicker).Nav().Window().Cursor; got != 1 {
		t.Fatalf("j in browse mode moved to row %d", got)
	}
	browsePicker = listKeys(t, proto, browsePicker, "k")
	if got := collectionRegion(t, browsePicker).Nav().Window().Cursor; got != 0 {
		t.Fatalf("k in browse mode moved to row %d", got)
	}
	browsePicker = listKeys(t, proto, browsePicker, "G")
	if got := collectionRegion(t, browsePicker).Nav().Window().Cursor; got != all-1 {
		t.Fatalf("G in browse mode moved to row %d, want %d", got, all-1)
	}
	browsePicker = listKeys(t, proto, browsePicker, "g", "g")
	if got := collectionRegion(t, browsePicker).Nav().Window().Cursor; got != 0 {
		t.Fatalf("gg in browse mode moved to row %d", got)
	}
	browsePicker = listKeys(t, proto, browsePicker, "g", "/")
	browsePicker = prototypeKey(t, proto, browsePicker, "paste", "Board")
	assertQueryBar(t, proto, browsePicker, target, "Search · substring /", "Board")
	search := collectionRegion(t, browsePicker).Nav()
	if search.VisibleItems().Len() != all || len(search.MatchIndices()) != 2 {
		t.Fatalf("search kept %d rows with matches %v", search.VisibleItems().Len(), search.MatchIndices())
	}
	browsePicker = listKeys(t, proto, browsePicker, "esc", "esc")
	assertRouteLayer(t, browsePicker, "page_picker", 1)
	mustSet(t, setting, "value", 8)

	picker = listKeys(t, proto, picker, "/")
	picker = prototypeKey(t, proto, picker, "paste", "Board")
	assertQueryBar(t, proto, picker, target, "Filter · substring /", "Board")
	assertTitles(t, collectionRegion(t, picker).Nav(), "Board", "Board Alternate")
	assertCursor := func(screen values.Screen, want int) {
		t.Helper()
		if got := collectionRegion(t, screen).Nav().Window().Cursor; got != want {
			t.Fatalf("got cursor %d, want %d", got, want)
		}
	}
	for _, move := range []struct {
		key    string
		cursor int
	}{{"ctrl+n", 1}, {"ctrl+p", 0}} {
		picker = listKeys(t, proto, picker, move.key)
		assertCursor(picker, move.cursor)
		input, ok := collectionRegion(t, picker).Input()
		if !ok || !input.IsCollectionQuery() || input.Mode() != "insert" || input.Value() != "Board" {
			t.Fatalf("%s left filter insert mode or changed its text", move.key)
		}
	}
	picker = listKeys(t, proto, picker, "enter")
	assertRouteLayer(t, picker, "page_picker", 1)
	if region := collectionRegion(t, picker); region.LocalMode() != "picker-search" || region.Nav().Filter().Query != "Board" {
		t.Fatal("filter Enter did not commit the filter and return to picker-search")
	}
	picker = listKeys(t, proto, picker, "down")
	assertCursor(picker, 1)
	picker = listKeys(t, proto, picker, "up")
	assertCursor(picker, 0)
	opened := listKeys(t, proto, picker, "enter")
	assertRouteLayer(t, opened, "custom_board", 0)
	tabs := opened.Tabs()
	if pages := tabs.Pages(); len(pages) != 2 || pages[tabs.Active()].Route().View != "custom_board" {
		t.Fatalf("active tab = %d, tabs = %v", tabs.Active(), pages)
	}
	back := listKeys(t, proto, opened, "ctrl+o")
	assertRouteLayer(t, back, "portal", 0)
	forward := listKeys(t, proto, back, "ctrl+i")
	assertRouteLayer(t, forward, "custom_board", 0)
	cancelled := listKeys(t, proto, forward, "ctrl+p", "esc")
	assertRouteLayer(t, cancelled, "custom_board", 0)
	if cancelled.Top().Page().FocusID() != forward.Top().Page().FocusID() || cancelled.Tabs().Active() != forward.Tabs().Active() {
		t.Fatal("cancel changed the prior page's focus or active tab")
	}
}

func TestPagePickerOpensTasksSkillRunnerAndReviewDeck(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, "")
	origin := mountPickerOrigin(t, proto)
	deck, err := proto.Decks().Create(decks.DeckSpec{
		Title: "Architecture review", Entries: []decks.EntrySpec{{Title: "Check bindings"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	selectPage := func(query string) values.Screen {
		t.Helper()
		picker := listKeys(t, proto, origin, "ctrl+p", "/")
		picker = prototypeKey(t, proto, picker, "paste", query)
		return listKeys(t, proto, picker, "enter", "enter")
	}

	tasks := selectPage("page:index")
	assertRouteLayer(t, tasks, "index:task", 0)
	for _, route := range []values.Route{
		{View: "index", Params: values.Map{"kind": "lane"}},
		{View: "index", SetSpec: &values.QuerySpec{Kind: "lane"}},
	} {
		page, err := proto.UI().Open(route)
		if err != nil || page.Route().Key() != "index:lane" || page.Title() != "Lanes" {
			t.Fatalf("explicit kind on %v opened %q (%q): %v", route, page.Route().Key(), page.Title(), err)
		}
	}

	for _, runner := range []values.Screen{selectPage("page:skill_runner"), listKeys(t, proto, origin, "8")} {
		route := runner.ActiveRoute()
		if runner.Top().Z() != 0 || route.View != "skill_runner" || route.Ref == nil ||
			route.Ref.Kind != "ai_run" || runner.Top().Page().Record().Ref() != *route.Ref {
			t.Fatalf("expected a prepared run in Skill Runner, got %s", runner.FormatSummary())
		}
		loaded, err := proto.UI().Open(values.Route{View: "skill_runner", Ref: route.Ref})
		if err != nil || loaded.Record().Ref() != *route.Ref {
			t.Fatalf("existing Skill Runner subject = %s, error = %v", loaded.Record().Ref(), err)
		}
	}

	decksPage := selectPage("page:review_deck")
	assertRouteLayer(t, decksPage, "review_deck", 0)
	assertTitles(t, collectionRegion(t, decksPage).Nav(), "Architecture review")
	deckPage := listKeys(t, proto, decksPage, "m", "enter")
	assertRouteLayer(t, deckPage, "review_deck:"+deck.Ref().String(), 0)
	assertTitles(t, collectionRegion(t, deckPage).Nav(), "Check bindings")
}

func TestPagePickerKeepsOverlayWhenOpenerFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "recursive", `{"id":"recursive","openWith":"test.reopenPage"}`)
	writePickerPage(t, dir, "missing", `{"id":"missing","openWith":"test.missingVerb"}`)
	if err := os.WriteFile(filepath.Join(dir, "verbs.json"), []byte(`[{
		"id":"test.reopenPage", "composedOf":[{"verb":"route.open","args":{"page":"page:recursive"}}]
	}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	for id, errText := range map[string]string{"recursive": "recursive invocation", "missing": "test.missingVerb"} {
		t.Run(id, func(t *testing.T) {
			picker := listKeys(t, proto, origin, "ctrl+p", "/")
			picker = prototypeKey(t, proto, picker, "paste", "page:"+id)
			picker = listKeys(t, proto, picker, "enter", "enter")
			assertRouteLayer(t, picker, "page_picker", 1)
			if !slices.ContainsFunc(picker.Notifications(), func(note values.Toast) bool {
				return note.Tone == "error" && strings.Contains(note.Message, errText)
			}) {
				t.Errorf("expected error containing %q, got %v", errText, picker.Notifications())
			}
			assertRouteLayer(t, listKeys(t, proto, picker, "esc"), "portal", 0)
		})
	}
}

func TestPageRouteDefaultsRoundTripThroughForm(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	ref := values.Ref{Kind: "page", ID: "index"}
	fields := mustLoad(t, proto.Config(), ref).Fields()
	index := slices.IndexFunc(fields, func(field values.Field) bool { return field.Name == "routeDefaults" })
	if index < 0 {
		t.Fatal("routeDefaults is missing from the page fields")
	}
	edit, err := proto.UI().Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(edit)
	for range index {
		screen = listKeys(t, proto, screen, "down")
	}
	screen = listKeys(t, proto, screen, "enter")
	if screen.ActiveRoute().View != "object_editor" || screen.Top().Z() != 1 {
		t.Fatalf("enter on routeDefaults opened %s (Z=%d), want object_editor (Z=1)", screen.ActiveRoute().View, screen.Top().Z())
	}
	// J raw JSON escape hatch still shows and accepts raw JSON payloads.
	screen = listKeys(t, proto, screen, "J")
	field, ok := collectionRegion(t, screen).Input()
	if !ok || field.Value() != `{"kind":"task"}` {
		t.Fatalf("route defaults raw JSON editor = %q, input active = %v", field.Value(), ok)
	}
	screen = listKeys(t, proto, screen, "ctrl+u")
	screen = prototypeKey(t, proto, screen, "paste", `{"kind":"lane"}`)
	screen = listKeys(t, proto, screen, "enter")
	_ = listKeys(t, proto, screen, "esc")
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	opened, err := proto.UI().Open(values.Route{View: "index"})
	if err != nil || opened.Route().Key() != "index:lane" {
		t.Fatalf("index after editing its configured defaults = %q, error = %v", opened.Route().Key(), err)
	}
}

func TestPagePickerShowsRealPageShortcuts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePickerPage(t, dir, "custom_board", customBoard)
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	picker := listKeys(t, proto, origin, "g", "p")
	region := collectionRegion(t, picker)
	table := tableNode(t, proto, picker, region.ID())
	cols, _ := table.props["columns"].([]string)
	if !slices.Equal(cols, []string{"Page", "Description", "Keys"}) {
		t.Fatalf("page picker columns = %v, want [Page Description Keys]", cols)
	}
	rows := collectionTableRows(t, table)
	refs, _ := table.props["rowRefs"].([]string)
	if len(rows) != len(refs) {
		t.Fatalf("rows=%d refs=%d", len(rows), len(refs))
	}
	byRef := map[string]string{}
	for i, ref := range refs {
		if len(rows[i].Cells) == 3 {
			byRef[ref] = rows[i].Cells[2]
		}
	}
	for ref, want := range map[string]string{
		"page:outline":      "1",
		"page:index":        "",
		"page:portal":       "2",
		"page:rich":         "9",
		"page:explorer":     "3",
		"page:configs":      "4",
		"page:inbox":        "5",
		"page:files":        "6",
		"page:ai_tools":     "7",
		"page:skill_runner": "8",
		"page:terminal":     "g n",
		"page:checklists":   "",
	} {
		if got, ok := byRef[ref]; !ok || got != want {
			t.Errorf("page_picker badge for %s = %q (present=%t), want %q", ref, got, ok, want)
		}
	}
	filtered := listKeys(t, proto, picker, "/", "c", "u", "s", "t", "o", "m", "_", "b", "o", "a", "r", "d")
	ftable := tableNode(t, proto, filtered, collectionRegion(t, filtered).ID())
	frows := collectionTableRows(t, ftable)
	frefs, _ := ftable.props["rowRefs"].([]string)
	foundCustom := false
	for i, ref := range frefs {
		if ref == "page:custom_board" {
			foundCustom = true
			if len(frows[i].Cells) != 3 || frows[i].Cells[2] != "" {
				t.Errorf("filtered page_picker badge for %s = %v, want empty badge", ref, frows[i].Cells)
			}
		}
	}
	if !foundCustom {
		t.Errorf("filtered page_picker missing page:custom_board in %v", frefs)
	}
}

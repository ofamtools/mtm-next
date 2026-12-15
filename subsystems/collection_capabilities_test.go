package subsystems_test

import (
	"encoding/json"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func collectionRegion(t *testing.T, screen values.Screen) values.Region {
	t.Helper()
	region, ok := screen.Top().Page().FocusedRegion()
	if !ok {
		t.Fatal("no focused collection")
	}
	return region
}

func listKeys(t *testing.T, proto *subsystems.Prototype, screen values.Screen, keys ...string) values.Screen {
	t.Helper()
	for _, key := range keys {
		screen = prototypeKey(t, proto, screen, key, key)
	}
	return screen
}

func collectionEvent(t *testing.T, proto *subsystems.Prototype, screen values.Screen, event values.InputEvent) (values.Screen, []values.Effect) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	next, _, effects, err := proto.Step(screen, event, target)
	if err != nil {
		t.Fatal(err)
	}
	return next, effects
}

func TestHelpCollectionScrollAndLiveFilter(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)
	help := listKeys(t, proto, origin, "?", "j", "k", "G")
	nav := collectionRegion(t, help).Nav()
	if win := nav.Window(); win.Cursor != nav.VisibleItems().Len()-1 || win.Offset == 0 {
		t.Fatalf("G did not scroll to the last binding: %+v", win)
	}
	help = listKeys(t, proto, help, "g", "g")
	if win := collectionRegion(t, help).Nav().Window(); win.Cursor != 0 || win.Offset != 0 {
		t.Fatalf("gg did not return to the first binding: %+v", win)
	}
	help = listKeys(t, proto, help, "/")
	help = prototypeKey(t, proto, help, "paste", "app.help")
	rows := collectionRegion(t, help).Nav().VisibleItems()
	if row, ok := rows.First(); !ok || rows.Len() != 1 || row.Field("keys").DisplayText() != "?" {
		t.Fatalf("live help filter returned %d rows: %v", rows.Len(), row.Raw())
	}
	help = listKeys(t, proto, help, "enter")
	if help.Top().Z() != 1 || collectionRegion(t, help).Nav().VisibleItems().Len() != 1 {
		t.Fatalf("Enter in modal filter should lock filter and stay in browse mode: Z=%d rows=%d", help.Top().Z(), collectionRegion(t, help).Nav().VisibleItems().Len())
	}
	if _, hasInput := collectionRegion(t, help).Input(); hasInput {
		t.Fatal("Enter in modal filter left input open")
	}
	help = listKeys(t, proto, help, "g", "F")
	if n := collectionRegion(t, help).Nav().VisibleItems().Len(); n != nav.VisibleItems().Len() {
		t.Fatalf("clearing the filter restored %d rows, want %d", n, nav.VisibleItems().Len())
	}
	closed := listKeys(t, proto, help, "esc")
	if closed.Top().Z() != 0 || closed.ActiveRoute().Key() != origin.ActiveRoute().Key() {
		t.Fatalf("Esc did not return to the origin: %s", closed.FormatSummary())
	}
}

func TestPageKeysSwitchTabsAndQuitRequiresSelection(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mixedScreen(t, proto, values.RegionList)
	screen := commandCollection(t, proto, origin, "app.openPortal", nil)
	if want := "portal"; screen.ActiveRoute().View != want {
		t.Fatalf("second tab did not open: %s", screen.FormatSummary())
	}
	for _, keys := range [][]string{{"[", "]"}, {"H", "L"}, {"g", "T", "g", "t"}} {
		mid := len(keys) / 2
		screen = listKeys(t, proto, screen, keys[:mid]...)
		if screen.ActiveRoute().Key() != origin.ActiveRoute().Key() {
			t.Fatalf("%v did not switch to the previous page", keys[:mid])
		}
		screen = listKeys(t, proto, screen, keys[mid:]...)
		if screen.ActiveRoute().View != "portal" {
			t.Fatalf("%v did not switch to the next page", keys[mid:])
		}
	}
	if cmd, _ := proto.Actions().Evaluate(values.KeyEvent{Key: "q", Text: "q"}, screen).Command(); cmd.Verb != "picker.search" {
		t.Fatalf("bare q should collect text, not quit: %+v", cmd)
	}

	confirm, effects := collectionEvent(t, proto, screen, values.KeyEvent{Key: "ctrl+q"})
	region := collectionRegion(t, confirm)
	assertTitles(t, region.Nav(), "Cancel", "Quit")
	if confirm.ActiveRoute().View != "confirm_quit" || confirm.Top().Z() != 1 || region.Kind() != values.RegionList || hasQuit(effects) {
		t.Fatalf("Ctrl+Q should open an ordinary list modal without quitting: %s %v", confirm.FormatSummary(), effects)
	}
	for _, key := range []string{"enter", "esc"} {
		next, effects := collectionEvent(t, proto, confirm, values.KeyEvent{Key: key})
		if next.Top().Z() != 0 || next.ActiveRoute().Key() != screen.ActiveRoute().Key() || hasQuit(effects) {
			t.Fatalf("%s should close only the confirmation: %s %v", key, next.FormatSummary(), effects)
		}
	}
	chosen := listKeys(t, proto, confirm, "j")
	_, effects = collectionEvent(t, proto, chosen, values.KeyEvent{Key: "enter"})
	if !hasQuit(effects) {
		t.Fatalf("choosing Quit emitted %v", effects)
	}

	palette := listKeys(t, proto, screen, ":", "/")
	palette = prototypeKey(t, proto, palette, "paste", "app.quit")
	palette, effects = collectionEvent(t, proto, palette, values.KeyEvent{Key: "enter"})
	if palette.Top().Z() != 1 || hasQuit(effects) {
		t.Fatalf("Enter on palette filter closed modal instead of staying on filtered list: Z=%d effects=%v", palette.Top().Z(), effects)
	}
	_, effects = collectionEvent(t, proto, palette, values.KeyEvent{Key: "enter"})
	if !hasQuit(effects) {
		t.Fatalf("running app.quit from the palette emitted %v", effects)
	}
}

func hasQuit(effects []values.Effect) bool {
	return slices.ContainsFunc(effects, func(effect values.Effect) bool { return effect.Kind == "quit" })
}

func collectionFixture(t *testing.T, proto *subsystems.Prototype) values.Screen {
	t.Helper()
	items := values.NewRecordSet([]values.Record{
		testCollectionRecord("1", "Pear", "fruit", "ripe"),
		testCollectionRecord("2", "Yam", "root", "fresh"),
		testCollectionRecord("3", "Apple", "fruit", "ripe"),
		testCollectionRecord("4", "Beet", "root", "fresh"),
	}, nil)
	region := values.NewRegion(values.RegionSpec{ID: "sample/list", Kind: values.RegionList, ViewKey: "table", Nav: values.NewNav("Sample", items)})
	return proto.UI().Mount(values.NewPage(values.PageSpec{ID: "sample", Title: "Sample", Regions: []values.Region{region}, Loader: proto.UI()}))
}

func testCollectionRecord(id, title, group, status string) values.Record {
	return values.NewRecord(values.Ref{Kind: "sample", ID: id}, values.Schema{},
		values.Map{"title": title, "group": group, "status": status}, nil, nil)
}

func assertTitles(t *testing.T, nav values.Nav, want ...string) {
	t.Helper()
	var got []string
	for _, rec := range nav.VisibleItems().Items() {
		got = append(got, rec.Title())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("visible titles = %v, want %v", got, want)
	}
}

func assertSelection(t *testing.T, nav values.Nav, want string) {
	t.Helper()
	if selected, ok := nav.Selected(); !ok || selected.Title() != want {
		t.Fatalf("selected %q at %d, want %q", selected.Title(), nav.Window().Cursor, want)
	}
}

func commandCollection(t *testing.T, proto *subsystems.Prototype, screen values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	next, _ := collectionEvent(t, proto, screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}})
	if toasts := next.Notifications(); len(toasts) > 0 {
		t.Fatalf("%s produced notifications %v", verb, toasts)
	}
	return next
}

func TestCollectionSearchKeepsNonMatchesAndWraps(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := listKeys(t, proto, collectionFixture(t, proto), "g", "/")
	screen = prototypeKey(t, proto, screen, "paste", "RIPE")
	screen = listKeys(t, proto, screen, "enter")
	nav := collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Pear", "Yam", "Apple", "Beet")
	if nav.SearchQuery() != "RIPE" || !slices.Equal(nav.MatchIndices(), []int{0, 2}) {
		t.Fatalf("query %q matched %v", nav.SearchQuery(), nav.MatchIndices())
	}
	for _, move := range []struct{ key, want string }{{"n", "Apple"}, {"n", "Pear"}, {"N", "Apple"}, {"N", "Pear"}} {
		screen = listKeys(t, proto, screen, move.key)
		assertSelection(t, collectionRegion(t, screen).Nav(), move.want)
	}
	table := tableNode(t, proto, screen, collectionRegion(t, screen).ID())
	rows := collectionTableRows(t, table)
	if len(rows) != 4 || rows[0].Tone != "match" || rows[2].Tone != "match" || rows[1].Tone == "match" || rows[3].Tone == "match" {
		t.Fatalf("unexpected projected search tones: %+v", rows)
	}

	screen = listKeys(t, proto, screen, "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "apple")
	screen = listKeys(t, proto, screen, "enter", "enter")
	nav = collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Apple")
	if !slices.Equal(nav.MatchIndices(), []int{0}) {
		t.Fatalf("filtered match positions = %v, want [0]", nav.MatchIndices())
	}
	screen = commandCollection(t, proto, screen, "list.clearSearch", nil)
	nav = collectionRegion(t, screen).Nav()
	if nav.SearchQuery() != "" || len(nav.MatchIndices()) != 0 || !nav.Filter().Active() {
		t.Fatalf("clearing search changed filter or left matches: %q %v %+v", nav.SearchQuery(), nav.MatchIndices(), nav.Filter())
	}
}

type collectionTableRow struct {
	Cells []string `json:"cells"`
	Tone  string   `json:"tone"`
}

func collectionTableRows(t *testing.T, table tableView) []collectionTableRow {
	t.Helper()
	data, err := json.Marshal(table.props["rows"])
	if err != nil {
		t.Fatal(err)
	}
	var raw []struct {
		Cells []json.RawMessage `json:"cells"`
		Tone  string            `json:"tone"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	rows := make([]collectionTableRow, len(raw))
	for i, row := range raw {
		rows[i].Tone = row.Tone
		for _, cell := range row.Cells {
			var text string
			if err := json.Unmarshal(cell, &text); err != nil {
				var runs []struct {
					Text  string `json:"text"`
					Label string `json:"label"`
				}
				if err := json.Unmarshal(cell, &runs); err != nil {
					t.Fatal(err)
				}
				for _, run := range runs {
					text += run.Text + run.Label
				}
			}
			rows[i].Cells = append(rows[i].Cells, text)
		}
	}

	return rows
}

func TestCollectionGroupsAndSortsThroughListBindings(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := listKeys(t, proto, collectionFixture(t, proto), "j", "g", "b")
	screen = typeQueryBadgeFilter(t, proto, screen, "group")
	screen = listKeys(t, proto, screen, "enter", "space", "enter")
	nav := collectionRegion(t, screen).Nav()
	if nav.GroupField() != "group" {
		t.Fatalf("g b grouped by %q, want group", nav.GroupField())
	}
	assertTitles(t, nav, "Pear", "Apple", "Yam", "Beet")
	assertSelection(t, nav, "Yam")
	table := tableNode(t, proto, screen, collectionRegion(t, screen).ID())
	rows := collectionTableRows(t, table)
	if len(rows) != 6 || !slices.Equal(rows[0].Cells, []string{"fruit"}) || !slices.Equal(rows[3].Cells, []string{"root"}) || table.props["selected"] != 4 {
		t.Fatalf("table group headings or selection are out of sync: %+v", table.props)
	}

	screen = listKeys(t, proto, screen, "g", "s")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "enter", "space", "enter")
	nav = collectionRegion(t, screen).Nav()
	if nav.SortField() != "title" || nav.SortDesc() {
		t.Fatalf("sorting configured %q descending=%v", nav.SortField(), nav.SortDesc())
	}
	assertTitles(t, nav, "Apple", "Pear", "Beet", "Yam")
	assertSelection(t, nav, "Yam")
	screen = listKeys(t, proto, screen, "g", "s", "ctrl+n", "d", "enter")
	nav = collectionRegion(t, screen).Nav()
	if !nav.SortDesc() {
		t.Fatal("sort config did not reverse sorting")
	}
	assertTitles(t, nav, "Yam", "Beet", "Pear", "Apple")

	screen = commandCollection(t, proto, screen, "list.clearGroup", nil)
	nav = collectionRegion(t, screen).Nav()
	if nav.GroupField() != "" || len(nav.Groups()) != 0 {
		t.Fatalf("clearing grouping left %q with %d groups", nav.GroupField(), len(nav.Groups()))
	}
	assertTitles(t, nav, "Yam", "Pear", "Beet", "Apple")
	screen = commandCollection(t, proto, screen, "list.groupBy", values.Args{"field": "title"})
	screen = listKeys(t, proto, screen, "g", "b")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "enter", "space", "enter")
	if field := collectionRegion(t, screen).Nav().GroupField(); field != "" {
		t.Fatalf("toggling the active group did not clear it: %q", field)
	}
}

func TestCollectionControlsFollowListPages(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := collectionFixture(t, proto)
	screen = commandCollection(t, proto, screen, "list.goToPage", values.Args{"page": 1, "size": 2})
	screen = commandCollection(t, proto, screen, "list.groupBy", values.Args{"field": "status"})
	screen = commandCollection(t, proto, screen, "list.sortBy", values.Args{"field": "title"})
	screen = commandCollection(t, proto, screen, "list.search", values.Args{"query": "fruit"})
	screen = listKeys(t, proto, screen, ">")
	nav := collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Apple", "Beet")
	if nav.Items().PageNumber() != 2 || nav.GroupField() != "status" || nav.SortField() != "title" ||
		nav.SearchQuery() != "fruit" || !slices.Equal(nav.MatchIndices(), []int{0}) {
		t.Fatalf("collection controls did not follow page 2: page %d, group %q, sort %q, search %q, matches %v",
			nav.Items().PageNumber(), nav.GroupField(), nav.SortField(), nav.SearchQuery(), nav.MatchIndices())
	}
	screen = listKeys(t, proto, screen, "<")
	nav = collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Pear", "Yam")
	if nav.Items().PageNumber() != 1 {
		t.Fatalf("< returned page %d, want page 1", nav.Items().PageNumber())
	}
}

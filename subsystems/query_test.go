package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func queryDraftAt(t *testing.T, screen values.Screen) values.QueryDraft {
	t.Helper()
	_, region := screen.Top().Page().FocusedLeaf()
	draft, ok := region.Query()
	if screen.Top().Z() != 1 || !ok {
		t.Fatalf("expected a Z=1 query editor, got %s; toasts: %+v", screen.FormatSummary(), screen.Notifications())
	}
	return draft
}

func selectQueryMode(t *testing.T, proto *subsystems.Prototype, screen values.Screen, mode values.QueryMode) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, string(mode))
	if chord := screen.Chord(); !chord.Idle() {
		screen, _ = collectionEvent(t, proto, screen, values.TimeoutEvent{Token: chord.Token()})
	}
	return screen
}

func typeQueryBadgeFilter(t *testing.T, proto *subsystems.Prototype, screen values.Screen, terms string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, "/")
	return prototypeKey(t, proto, screen, "paste", terms)
}

func assertQueryInputBar(t *testing.T, proto *subsystems.Prototype, screen values.Screen, prefix string) {
	t.Helper()
	tree := proto.UI().Project(screen)
	for _, node := range tree.Nodes() {
		if !strings.HasPrefix(node.ID, "z1/") || !strings.HasSuffix(node.ID, "/view/input") {
			continue
		}
		if prefix == "" || node.Props["prefix"] != prefix {
			t.Fatalf("query input prefix = %q, want %q (empty means no input)", node.Props["prefix"], prefix)
		}
		return
	}
	if prefix != "" {
		t.Fatalf("query input with prefix %q is missing", prefix)
	}
}

func TestQueryOverlayBadgeFirstAndDirectModeKeys(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	origin := collectionFixture(t, proto)
	screen := listKeys(t, proto, origin, "g", "f")
	draft := queryDraftAt(t, screen)
	if draft.Zone() != values.QueryBadges || collectionRegion(t, screen).LocalMode() != "query-badges" {
		t.Fatalf("query opened in zone=%v mode=%q", draft.Zone(), collectionRegion(t, screen).LocalMode())
	}
	if focus := proto.UI().Project(screen).FocusID(); !strings.HasSuffix(focus, "/badge/0") {
		t.Fatalf("query opened with focus %q, want first badge", focus)
	}
	assertQueryInputBar(t, proto, screen, "")

	// Both focus directions stay inside the two browse zones.
	for _, pair := range [][2]string{{"tab", "tab"}, {"shift+tab", "shift+tab"}, {"ctrl+n", "ctrl+p"}, {"ctrl+p", "ctrl+n"}} {
		config := listKeys(t, proto, screen, pair[0])
		if zone := queryDraftAt(t, config).Zone(); zone != values.QueryConfig {
			t.Fatalf("%s in badges reached zone %v", pair[0], zone)
		}
		if zone := queryDraftAt(t, listKeys(t, proto, config, pair[1])).Zone(); zone != values.QueryBadges {
			t.Fatalf("%s in config reached zone %v", pair[1], zone)
		}
	}

	badges := listKeys(t, proto, screen, "space")
	config := listKeys(t, proto, badges, "tab")
	for _, mode := range []values.QueryMode{values.QueryFilter, values.QuerySort, values.QueryGroup, values.QueryShow} {
		for _, from := range []values.Screen{badges, config} {
			if mode == queryDraftAt(t, from).Mode() {
				from = listKeys(t, proto, from, "v")
			}
			next := selectQueryMode(t, proto, from, mode)
			if got := queryDraftAt(t, next).Mode(); got != mode {
				t.Fatalf("%s from %s switched to %s", mode, collectionRegion(t, from).LocalMode(), got)
			}
			assertQueryInputBar(t, proto, next, "")
		}
	}
}

func TestQueryOverlayAlwaysOnInputBarSetting(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "query.showInputBar"}), "value", true)
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, proto, collectionFixture(t, proto), "g", "f")
	if mode := collectionRegion(t, screen).LocalMode(); mode != "query-input" {
		t.Fatalf("query.showInputBar=true opened in %q, want query-input", mode)
	}
	assertQueryInputBar(t, proto, screen, "#f:")
	screen = listKeys(t, proto, screen, "enter")
	if zone := queryDraftAt(t, screen).Zone(); zone != values.QueryBadges {
		t.Fatalf("Enter reached zone %v, want badges", zone)
	}
	assertQueryInputBar(t, proto, screen, "#f:")
	screen = listKeys(t, proto, screen, "up")
	screen = prototypeKey(t, proto, screen, "paste", "#s:title")
	if d := queryDraftAt(t, screen); d.Zone() != values.QueryInput || d.Mode() != values.QuerySort || d.Terms() != "title" {
		t.Fatalf("legacy input navigation or mode command failed: zone=%v mode=%s terms=%q", d.Zone(), d.Mode(), d.Terms())
	}
	assertQueryInputBar(t, proto, screen, "#s:")
}

func TestQueryOverlaySwitchesModesAndAppliesTogether(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := listKeys(t, proto, collectionFixture(t, proto), "g", "f")
	if draft := queryDraftAt(t, screen); draft.Mode() != values.QueryFilter || draft.Zone() != values.QueryBadges {
		t.Fatal("g f did not open filter badges")
	}
	screen = typeQueryBadgeFilter(t, proto, screen, "ttl,gr")
	if draft := queryDraftAt(t, screen); draft.Terms() != "ttl,gr" || len(draft.Badges()) != 2 {
		t.Fatalf("draft did not resolve fuzzy terms: %s, %+v", draft.Terms(), draft.Badges())
	}
	tree := proto.UI().Project(screen)
	if !strings.HasPrefix(tree.FocusID(), "z1/") || !strings.HasSuffix(tree.FocusID(), "/input") {
		t.Fatalf("query focus escaped overlay: %s", tree.FocusID())
	}
	screen = listKeys(t, proto, screen, "esc")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "enter", "space", "ctrl+n")
	if draft := queryDraftAt(t, screen); draft.Zone() != values.QueryConfig || draft.EditingPattern() {
		t.Fatalf("Ctrl+N did not land in query-config without pattern insert: zone=%v editing=%v", draft.Zone(), draft.EditingPattern())
	}
	screen = listKeys(t, proto, screen, "l", "l", "space")
	if draft := queryDraftAt(t, screen); !draft.PatternFocused() || !draft.EditingPattern() {
		t.Fatal("Space on Pattern pill did not enter pattern insert")
	}
	screen = prototypeKey(t, proto, screen, "paste", "a")
	screen = listKeys(t, proto, screen, "ctrl+k")
	if draft := queryDraftAt(t, screen); draft.Zone() != values.QueryBadges || draft.Terms() != "" {
		t.Fatal("Ctrl+K did not clear terms and return to badges")
	}
	screen = listKeys(t, proto, screen, "s")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "d", "ctrl+k")
	screen = selectQueryMode(t, proto, screen, values.QueryGroup)
	screen = typeQueryBadgeFilter(t, proto, screen, "group")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = listKeys(t, proto, screen, "v")
	screen = typeQueryBadgeFilter(t, proto, screen, "status")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")
	nav := collectionRegion(t, screen).Nav()
	if screen.Top().Z() != 0 || nav.GroupField() != "group" || !nav.SortDesc() ||
		!slices.Equal(nav.HiddenColumns(), []string{"status"}) {
		t.Fatalf("query was not applied together: %+v", nav)
	}
	assertTitles(t, nav, "Yam", "Pear", "Apple")
	screen = listKeys(t, proto, screen, "g", "v", "space", "esc")
	if got := collectionRegion(t, screen).Nav().HiddenColumns(); !slices.Equal(got, []string{"status"}) {
		t.Fatalf("Escape committed visibility: %v", got)
	}
	screen = listKeys(t, proto, screen, "g", "F")
	if collectionRegion(t, screen).Nav().Filter().Active() {
		t.Fatal("g F did not clear the modal filter")
	}
}

func TestMainTableRendersLiveInlineQueryHeaderAndHonorsSetting(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"})
	mustSet(t, setting, "value", "inline")
	screen := collectionFixture(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 30}}

	renderPlain := func(s values.Screen) string {
		t.Helper()
		frame, err := proto.Rendering().Paint(proto.UI().Project(s), target)
		if err != nil {
			t.Fatal(err)
		}
		return rendering.StripEscapes(frame.String())
	}

	idle := renderPlain(screen)
	for _, want := range []string{"#f: Filter (none)", "#s: Sort (none)", "#g: Group (none)", "#v: Show/Hide (all)", "[g f/s/b/v]"} {
		if !strings.Contains(idle, want) {
			t.Errorf("idle main table missing %q:\n%s", want, idle)
		}
	}

	screen = listKeys(t, proto, screen, "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "a")
	screen = listKeys(t, proto, screen, "ctrl+k")
	screen = listKeys(t, proto, screen, "s")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "d", "ctrl+k")
	screen = selectQueryMode(t, proto, screen, values.QueryGroup)
	screen = typeQueryBadgeFilter(t, proto, screen, "group")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = listKeys(t, proto, screen, "v")
	screen = typeQueryBadgeFilter(t, proto, screen, "status")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")

	active := renderPlain(screen)
	for _, want := range []string{"#f: Filter (title)", "#s: Sort (↓ title)", "#g: Group (group)", "#v: Show/Hide (status hidden)", "[g f/s/b/v]"} {
		if !strings.Contains(active, want) {
			t.Errorf("active main table missing %q:\n%s", want, active)
		}
	}

	mustSet(t, setting, "value", "hidden")
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	hidden := renderPlain(screen)
	if strings.Contains(hidden, "#f: Filter") || strings.Contains(hidden, "[g f/s/b/v]") {
		t.Errorf("table.queryHeader=hidden did not suppress inline header:\n%s", hidden)
	}
}

func TestQueryOverlayParentEmptyAndAnyPills(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	rootA, err := proto.Records().Create("task", values.Map{"title": "Root Alpha", "workStatus": "todo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().Create("task", values.Map{"title": "Root Beta", "workStatus": "todo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().Create("task", values.Map{"title": "Child One", "parent": rootA.Ref(), "workStatus": "todo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Records().Create("task", values.Map{"title": "Child Two", "parent": rootA.Ref(), "workStatus": "todo"}); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, proto, commandCollection(t, proto, proto.UI().Mount(page), "app.openTasks", nil), "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "parent")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n")

	draft := queryDraftAt(t, screen)
	if region := collectionRegion(t, screen); region.LocalMode() != "query-config" || draft.EditingPattern() {
		t.Fatalf("expected query-config on parent, got mode=%q editing=%v", region.LocalMode(), draft.EditingPattern())
	}
	row, _ := draft.ConfigIndex()
	opts := draft.Configuration()[row].Options
	if len(opts) != 5 || opts[0].Label != "(empty)" || opts[1].Label != "(any)" || opts[2].Label != "Pattern" || opts[3].Label != "substring" || opts[4].Label != "AND" {
		t.Fatalf("unexpected parent options order: %+v", opts)
	}

	screen = listKeys(t, proto, screen, "space")
	if !queryDraftAt(t, screen).Configuration()[row].Options[0].Checked {
		t.Fatal("Space did not select (empty)")
	}
	screen = listKeys(t, proto, screen, "enter")
	nav := collectionRegion(t, screen).Nav()
	if screen.Top().Z() != 0 {
		t.Fatalf("Enter did not close query modal: Z=%d", screen.Top().Z())
	}
	assertTitles(t, nav, "Root Alpha", "Root Beta")
	for _, rec := range nav.VisibleItems().Items() {
		if !rec.Field("parent").IsZero() {
			t.Fatalf("expected empty parent, got %v on %s", rec.Field("parent").Value, rec.Title())
		}
	}

	// Now switch parent rule to (any).
	screen = listKeys(t, proto, screen, "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "parent")
	screen = listKeys(t, proto, screen, "ctrl+n", "ctrl+n", "l", "space", "enter")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Child One", "Child Two")
}

func TestQueryOverlayPatternInsertEscExitsWithoutClosingModal(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	for _, title := range []string{"Portal Alpha", "Portal Beta", "Other Gamma"} {
		if _, err := proto.Records().Create("task", values.Map{"title": title, "workStatus": "todo"}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, proto, commandCollection(t, proto, proto.UI().Mount(page), "app.openTasks", nil), "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "l", "l", "space")

	draft := queryDraftAt(t, screen)
	if region := collectionRegion(t, screen); region.LocalMode() != "query-pattern" || !draft.EditingPattern() {
		t.Fatalf("expected query-pattern after Space on Pattern, got mode=%q editing=%v", region.LocalMode(), draft.EditingPattern())
	}
	screen = prototypeKey(t, proto, screen, "paste", "portal")

	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 30}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(frame.String())
	if !strings.Contains(plain, "[ Pattern: portal▏ ]") || !strings.Contains(plain, "Esc: exit pattern") {
		t.Fatalf("pattern insert UI missing cursor pill or footer hint:\n%s", plain)
	}

	// Esc exits pattern insert back to query-config WITHOUT closing the modal!
	screen = listKeys(t, proto, screen, "esc")
	if screen.Top().Z() != 1 {
		t.Fatalf("Esc while editing pattern closed the modal: Z=%d", screen.Top().Z())
	}
	draft = queryDraftAt(t, screen)
	if region := collectionRegion(t, screen); region.LocalMode() != "query-config" || draft.EditingPattern() || draft.PatternText() != "portal" {
		t.Fatalf("Esc did not cleanly exit pattern insert: mode=%q editing=%v text=%q", region.LocalMode(), draft.EditingPattern(), draft.PatternText())
	}

	// Move with l to match mode pill, toggle fuzzy, then apply with Enter.
	screen = listKeys(t, proto, screen, "l", "space", "enter")
	if screen.Top().Z() != 0 {
		t.Fatalf("Enter did not apply query: Z=%d", screen.Top().Z())
	}
	assertTitles(t, collectionRegion(t, screen).Nav(), "Portal Alpha", "Portal Beta")

	// Also verify entering with `i`, exiting with `esc` (modal stays open), and second `esc` closes modal.
	screen = listKeys(t, proto, screen, "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "enter", "ctrl+n", "esc", "i")
	if region := collectionRegion(t, screen); region.LocalMode() != "query-pattern" || !queryDraftAt(t, screen).EditingPattern() {
		t.Fatalf("i did not enter query-pattern: mode=%q", region.LocalMode())
	}
	screen = prototypeKey(t, proto, screen, "paste", "gamma")
	screen = listKeys(t, proto, screen, "esc")
	if screen.Top().Z() != 1 || collectionRegion(t, screen).LocalMode() != "query-config" {
		t.Fatalf("first Esc did not return to query-config: Z=%d mode=%q", screen.Top().Z(), collectionRegion(t, screen).LocalMode())
	}
	screen = listKeys(t, proto, screen, "esc")
	if screen.Top().Z() != 0 {
		t.Fatalf("second Esc in query-config did not close modal: Z=%d", screen.Top().Z())
	}
	assertTitles(t, collectionRegion(t, screen).Nav(), "Portal Alpha", "Portal Beta")
}

func TestQueryOverlaySpatialVerticalNavigation(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	// Create a collection with 8 text fields (2 rows of 4 badges in QueryShow/QueryFilter)
	// plus a 5-choice field (7 config options wrapped 4 + 3) and a text field.
	schema := values.Schema{
		Kind: "item",
		Fields: []values.Field{
			{Name: "title", Label: "Title", Kind: values.FieldText},
			{Name: "b1", Label: "B1", Kind: values.FieldText},
			{Name: "b2", Label: "B2", Kind: values.FieldText},
			{Name: "b3", Label: "B3", Kind: values.FieldText},
			{Name: "b4", Label: "B4", Kind: values.FieldText},
			{Name: "b5", Label: "B5", Kind: values.FieldText},
			{Name: "b6", Label: "B6", Kind: values.FieldText},
			{Name: "b7", Label: "B7", Kind: values.FieldText},
			{
				Name: "stage", Label: "Stage", Kind: values.FieldChoice,
				Choices: []values.ChoiceOption{
					{Value: "s0", Label: "S0"},
					{Value: "s1", Label: "S1"},
					{Value: "s2", Label: "S2"},
					{Value: "s3", Label: "S3"},
					{Value: "s4", Label: "S4"},
				},
			},
		},
	}
	rows := values.NewRecordSet([]values.Record{
		values.NewRecord(values.Ref{Kind: "item", ID: "1"}, schema, values.Map{"title": "Alpha", "stage": "s0"}, nil, nil),
	}, nil).WithFields(schema.Fields)
	region := values.NewRegion(values.RegionSpec{
		ID:      "items/list",
		Kind:    values.RegionList,
		ViewKey: "table",
		Nav:     values.NewNav("Items", rows),
	})
	page := values.NewPage(values.PageSpec{ID: "items", Title: "Items", Regions: []values.Region{region}, Loader: proto.UI()})
	screen := proto.UI().Mount(page)

	screen = listKeys(t, proto, screen, "g", "f", "up", "k")
	if d := queryDraftAt(t, screen); d.Zone() != values.QueryBadges || d.BadgeIndex() != 0 {
		t.Fatalf("up from top badge = (zone=%v, badge=%d), want (QueryBadges, 0)", d.Zone(), d.BadgeIndex())
	}

	// Toggle Stage (choice row 0) and B1 (text row 1) as filter rules.
	screen = listKeys(t, proto, screen, "space", "j", "space")
	if d := queryDraftAt(t, screen); d.BadgeIndex() != 1 || d.Count(values.QueryFilter) != 2 {
		t.Fatalf("toggled rules failed: badge=%d count=%d", d.BadgeIndex(), d.Count(values.QueryFilter))
	}

	// Move right twice to col 2 (B3 = badge 3), then j to text row 2 col 2 (B7 = badge 7).
	screen = listKeys(t, proto, screen, "l", "l", "j")
	if d := queryDraftAt(t, screen); d.Zone() != values.QueryBadges || d.BadgeIndex() != 7 {
		t.Fatalf("j from badge 3 = (zone=%v, badge=%d), want (QueryBadges, 7)", d.Zone(), d.BadgeIndex())
	}
	// k returns to badge 3, j back to badge 7, then j crosses into QueryConfig row 0 slot 2.
	screen = listKeys(t, proto, screen, "k", "j", "j")
	if d := queryDraftAt(t, screen); d.Zone() != values.QueryConfig {
		t.Fatalf("j from bottom badge row did not enter QueryConfig: zone=%v", d.Zone())
	} else if row, slot := d.ConfigIndex(); row != 0 || slot != 2 {
		t.Fatalf("QueryConfig entry = (%d, %d), want (0, 2)", row, slot)
	}
	// k from QueryConfig row 0 slot 2 crosses back up to bottom badge row col 2 (badge 7).
	screen = listKeys(t, proto, screen, "k")
	if d := queryDraftAt(t, screen); d.Zone() != values.QueryBadges || d.BadgeIndex() != 7 {
		t.Fatalf("k from QueryConfig row 0 slot 2 = (zone=%v, badge=%d), want (QueryBadges, 7)", d.Zone(), d.BadgeIndex())
	}

	// Drop back into QueryConfig row 0 slot 2 (stage choice7: 7 options wrapped 4+3).
	// j steps into visual sub-row 1 slot 6 (still rule 0!), then j crosses to rule 1 (B1) slot 2.
	screen = listKeys(t, proto, screen, "j", "j")
	if row, slot := queryDraftAt(t, screen).ConfigIndex(); row != 0 || slot != 6 {
		t.Fatalf("j inside 7-option choice rule = (%d, %d), want (0, 6)", row, slot)
	}
	screen = listKeys(t, proto, screen, "j")
	if row, slot := queryDraftAt(t, screen).ConfigIndex(); row != 1 || slot != 2 {
		t.Fatalf("j from wrapped sub-row 1 to next rule = (%d, %d), want (1, 2)", row, slot)
	}
	// Enter pattern mode on B1 (slot 2), type "al", then press up -> exits pattern and returns to (0, 6).
	screen = listKeys(t, proto, screen, "space")
	screen = prototypeKey(t, proto, screen, "paste", "al")
	if !queryDraftAt(t, screen).EditingPattern() {
		t.Fatal("expected EditingPattern=true")
	}
	screen = listKeys(t, proto, screen, "up")
	if d := queryDraftAt(t, screen); d.EditingPattern() || d.Zone() != values.QueryConfig {
		t.Fatalf("up from query-pattern = (zone=%v, editing=%v), want (QueryConfig, false)", d.Zone(), d.EditingPattern())
	} else if row, slot := d.ConfigIndex(); row != 0 || slot != 6 {
		t.Fatalf("up from rule 1 slot 2 = (%d, %d), want (0, 6)", row, slot)
	}

	// Verify collection.queryBadgeColumns setting is honored by both QueryDraft and UI rendering.
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "collection.queryBadgeColumns"})
	mustSet(t, setting, "value", 2)
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	screen = listKeys(t, proto, screen, "esc", "g", "f", "j", "l", "j")
	// With badgeColumns=2: row 0 = [0], row 1 = [1, 2], row 2 = [3, 4].
	// From badge 0, j enters badge 1, l moves to 2, then j moves to 4.
	if d := queryDraftAt(t, screen); d.Zone() != values.QueryBadges || d.BadgeIndex() != 4 {
		t.Fatalf("with badgeColumns=2, expected badge 4, got zone=%v badge=%d", d.Zone(), d.BadgeIndex())
	}

	// Verify reset (ctrl+r) clears only the active mode, resetAll (ctrl+x) clears all four,
	// and list.clearQuery (g R) clears filters, sort, group, and hidden columns together.
	screen = listKeys(t, proto, screen, "esc", "g", "f")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = listKeys(t, proto, screen, "s")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = selectQueryMode(t, proto, screen, values.QueryGroup)
	screen = typeQueryBadgeFilter(t, proto, screen, "b1")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = listKeys(t, proto, screen, "v")
	screen = typeQueryBadgeFilter(t, proto, screen, "b2")
	screen = listKeys(t, proto, screen, "ctrl+n", "space")
	// ctrl+r in #v resets only Show/Hide hidden columns; filter/sort/group remain.
	screen = listKeys(t, proto, screen, "ctrl+r")
	if d := queryDraftAt(t, screen); d.Count(values.QueryShow) != 0 || d.Count(values.QueryFilter) != 1 || d.Count(values.QuerySort) != 1 || d.Count(values.QueryGroup) != 1 {
		t.Fatalf("ctrl+r in #v unexpected counts: f=%d s=%d g=%d v=%d", d.Count(values.QueryFilter), d.Count(values.QuerySort), d.Count(values.QueryGroup), d.Count(values.QueryShow))
	}
	// ctrl+x resets all four modes inside the modal.
	screen = listKeys(t, proto, screen, "ctrl+x")
	if d := queryDraftAt(t, screen); d.Count(values.QueryFilter) != 0 || d.Count(values.QuerySort) != 0 || d.Count(values.QueryGroup) != 0 || d.Count(values.QueryShow) != 0 {
		t.Fatalf("ctrl+x did not clear all modes: f=%d s=%d g=%d v=%d", d.Count(values.QueryFilter), d.Count(values.QuerySort), d.Count(values.QueryGroup), d.Count(values.QueryShow))
	}
	// Re-apply all four and verify g R clears all four on the list.
	screen = listKeys(t, proto, screen, "ctrl+k")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = listKeys(t, proto, screen, "s")
	screen = typeQueryBadgeFilter(t, proto, screen, "title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = selectQueryMode(t, proto, screen, values.QueryGroup)
	screen = typeQueryBadgeFilter(t, proto, screen, "b1")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = listKeys(t, proto, screen, "v")
	screen = typeQueryBadgeFilter(t, proto, screen, "b2")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")
	screen = listKeys(t, proto, screen, "g", "R")
	nav := collectionRegion(t, screen).Nav()
	if nav.Filter().Active() || len(nav.SortRules()) != 0 || len(nav.GroupFields()) != 0 || len(nav.HiddenColumns()) != 0 {
		t.Fatalf("g R did not clear full query: filter=%v sort=%v group=%v hidden=%v", nav.Filter().Active(), nav.SortRules(), nav.GroupFields(), nav.HiddenColumns())
	}
}

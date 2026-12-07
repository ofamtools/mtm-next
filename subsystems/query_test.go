package subsystems_test

import (
	"slices"
	"strings"
	"testing"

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

func TestQueryOverlaySwitchesModesAndAppliesTogether(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := listKeys(t, proto, collectionFixture(t, proto), "g", "f")
	if draft := queryDraftAt(t, screen); draft.Mode() != values.QueryFilter || draft.Zone() != values.QueryInput {
		t.Fatal("g f did not focus the filter input")
	}
	screen = prototypeKey(t, proto, screen, "paste", "#f:ttl,gr")
	if draft := queryDraftAt(t, screen); draft.Terms() != "ttl,gr" || len(draft.Badges()) != 2 {
		t.Fatalf("draft did not resolve fuzzy terms: %s, %+v", draft.Terms(), draft.Badges())
	}
	tree := proto.UI().Project(screen)
	if !strings.HasPrefix(tree.FocusID(), "z1/") || !strings.HasSuffix(tree.FocusID(), "/input") {
		t.Fatalf("query focus escaped overlay: %s", tree.FocusID())
	}
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n")
	if draft := queryDraftAt(t, screen); draft.Zone() != values.QueryConfig || draft.EditingPattern() {
		t.Fatalf("Ctrl+N did not land in query-config without pattern insert: zone=%v editing=%v", draft.Zone(), draft.EditingPattern())
	}
	screen = listKeys(t, proto, screen, "l", "l", "space")
	if draft := queryDraftAt(t, screen); !draft.PatternFocused() || !draft.EditingPattern() {
		t.Fatal("Space on Pattern pill did not enter pattern insert")
	}
	screen = prototypeKey(t, proto, screen, "paste", "a")
	screen = listKeys(t, proto, screen, "ctrl+k")
	if draft := queryDraftAt(t, screen); draft.Zone() != values.QueryInput || draft.Terms() != "" {
		t.Fatal("Ctrl+K did not commit the mode and refocus the input")
	}
	screen = prototypeKey(t, proto, screen, "paste", "#s:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "d", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#g:group")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#v:status")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")
	nav := collectionRegion(t, screen).Nav()
	if screen.Top().Z() != 0 || nav.GroupField() != "group" || !nav.SortDesc() ||
		!slices.Equal(nav.HiddenColumns(), []string{"status"}) {
		t.Fatalf("query was not applied together: %+v", nav)
	}
	assertTitles(t, nav, "Yam", "Pear", "Apple")
	screen = listKeys(t, proto, screen, "g", "v", "ctrl+n", "space", "esc")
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
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "l", "l", "space")
	screen = prototypeKey(t, proto, screen, "paste", "a")
	screen = listKeys(t, proto, screen, "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#s:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "d", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#g:group")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#v:status")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")

	active := renderPlain(screen)
	for _, want := range []string{"#f: Filter (title)", "#s: Sort (↓ title)", "#g: Group (group)", "#v: Show/Hide (status hidden)", "[g f/s/b/v]"} {
		if !strings.Contains(active, want) {
			t.Errorf("active main table missing %q:\n%s", want, active)
		}
	}

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"})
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
	screen := listKeys(t, proto, proto.UI().Mount(page), "1", "g", "f")
	screen = prototypeKey(t, proto, screen, "paste", "#f:parent")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n")

	draft := queryDraftAt(t, screen)
	if region := collectionRegion(t, screen); region.LocalMode() != "query-config" || draft.EditingPattern() {
		t.Fatalf("expected query-config on parent, got mode=%q editing=%v", region.LocalMode(), draft.EditingPattern())
	}
	opts := draft.Configuration()[0].Options
	if len(opts) != 5 || opts[0].Label != "(empty)" || opts[1].Label != "(any)" || opts[2].Label != "Pattern" || opts[3].Label != "substring" || opts[4].Label != "AND" {
		t.Fatalf("unexpected parent options order: %+v", opts)
	}

	screen = listKeys(t, proto, screen, "space")
	if !queryDraftAt(t, screen).Configuration()[0].Options[0].Checked {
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
	screen = prototypeKey(t, proto, screen, "paste", "#f:parent")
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
	screen := listKeys(t, proto, proto.UI().Mount(page), "1", "g", "f")
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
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
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "ctrl+n", "i")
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

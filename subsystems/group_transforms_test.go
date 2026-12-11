package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestGroupModalTransformsAndInlineExpressions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const pageID = "group_transforms_fixture"
	const baseline = "year(reviewedAt)"
	writePickerPage(t, dir, pageID, `{
		"id": "group_transforms_fixture",
		"regions": [{
			"id": "list", "kind": "list", "viewKey": "table",
			"source": {"from": "query", "kind": "pane", "groupBy": "year(reviewedAt)"}
		}]
	}`)
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(openTestStore(t, "group-transforms.db"), nil, cfg)
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"}), "value", "inline")

	open := func() values.Screen {
		return openQueryCollection(t, proto, values.Route{View: pageID}, "")
	}
	assertDraft := func(screen values.Screen, want string) values.QueryDraft {
		t.Helper()
		draft := queryDraftAt(t, screen)
		if got := draft.Summary(values.QueryGroup); got != want {
			t.Fatalf("Group draft = %q, want %q", got, want)
		}
		return draft
	}
	assertLastBadge := func(screen values.Screen, want string) {
		t.Helper()
		draft := queryDraftAt(t, screen)
		badges := draft.Badges()
		if draft.Zone() != values.QueryBadges || len(badges) != 1 || badges[0].Value != want {
			t.Fatalf("Group selected badge for %q = %+v", want, badges)
		}
	}
	assertGroupConfigPlacement := func(screen values.Screen, before bool) {
		t.Helper()
		for _, node := range proto.UI().Project(screen).Nodes() {
			if strings.HasPrefix(node.ID, "z1/") && strings.HasSuffix(node.ID, "/view/body") && len(node.Children) > 0 {
				if got := strings.Contains(node.Children[0].ID, "/config/"); got != before {
					t.Fatalf("first group modal row = %q, config first wanted %t", node.Children[0].ID, before)
				}
				return
			}
		}
		t.Fatal("group modal body is missing")
	}

	empty := listKeys(t, proto, open(), "g", "b")
	if draft := assertDraft(empty, baseline); !draft.Selected("reviewedAt") {
		t.Fatal("default expression's underlying property is missing on an empty page")
	}

	for _, fixture := range []struct{ title, prompted, checked string }{
		{"First", "2026-12-11T17:00:00Z", "2026-12-11T20:03:00Z"},
		{"Second", "2026-12-11T18:00:00Z", "2026-12-11T22:03:00Z"},
		{"Third", "2026-11-23", "2026-12-12"},
	} {
		createPortalRecord(t, proto, "pane", values.Map{
			"title": fixture.title, "promptedAt": fixture.prompted,
			"checkedAt": fixture.checked, "reviewedAt": "2025-04-03",
		})
	}

	screen := listKeys(t, proto, open(), "g", "b")
	assertGroupConfigPlacement(screen, true)
	screen = typeQueryBadgeFilter(t, proto, screen, "promptedAt")
	screen = listKeys(t, proto, screen, "enter")
	assertLastBadge(screen, "promptedAt")
	screen = listKeys(t, proto, screen, "space")
	if draft := assertDraft(screen, baseline+", date(promptedAt)"); !draft.Selected("promptedAt") {
		t.Fatal("timestamp badge is unchecked after adding a date expression")
	}

	// The configured rows sit above the badges. Tab enters the selected row.
	aboveBadges := listKeys(t, proto, screen, "up")
	if d := queryDraftAt(t, aboveBadges); d.Zone() != values.QueryConfig {
		t.Fatalf("up from the first badge did not reach checked controls: %v", d.Zone())
	}
	screen = listKeys(t, proto, screen, "tab", "ctrl+t")
	assertDraft(screen, baseline+", week(promptedAt)")
	screen = listKeys(t, proto, screen, "right", "right", "right", "enter")
	assertDraft(screen, baseline+", month(promptedAt)")
	for _, expr := range []string{"year(promptedAt)", "hour(promptedAt)", "relative(promptedAt)", "promptedAt", "date(promptedAt)"} {
		screen = listKeys(t, proto, screen, "space")
		assertDraft(screen, baseline+", "+expr)
	}

	screen = listKeys(t, proto, screen, "i")
	for range len("date(promptedAt)") {
		screen = listKeys(t, proto, screen, "backspace")
	}
	screen = listKeys(t, proto, screen, "d", "a", "t", "e", "(")
	if d := queryDraftAt(t, screen); !d.EditingPattern() || d.PatternText() != "date(" {
		t.Fatalf("partially typed group expression lost focus or text: %q, editing = %t", d.PatternText(), d.EditingPattern())
	}
	screen = prototypeKey(t, proto, screen, "paste", " checkedAt ")
	screen = listKeys(t, proto, screen, ")", "enter")
	const edited = "date( checkedAt )"
	if d := assertDraft(screen, baseline+", "+edited); d.EditingPattern() || !d.Selected("checkedAt") || d.Selected("promptedAt") {
		t.Fatal("editing the expression did not update the corresponding checked badge")
	}

	// Enter on the expression slot applies both rows after the inline edit ends.
	screen = listKeys(t, proto, screen, "enter")
	nav := collectionRegion(t, screen).Nav()
	if want := []string{baseline, edited}; !slices.Equal(nav.GroupFields(), want) {
		t.Fatalf("committed groups = %v, want %v", nav.GroupFields(), want)
	}
	counts := map[string]int{}
	for _, group := range nav.Groups() {
		counts[group.Label] = group.Items.Len()
	}
	if len(counts) != 2 || counts["2025 / 2026-12-11"] != 2 || counts["2025 / 2026-12-12"] != 1 {
		t.Fatalf("grouped row counts = %v", counts)
	}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{
		Surface: values.SurfaceTerminal, Size: values.Size{Width: 160, Height: 30},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#g: Group (" + baseline + ", " + edited + ")", "2025 / 2026-12-11", "2025 / 2026-12-12"} {
		if !strings.Contains(rendering.StripEscapes(frame.String()), want) {
			t.Errorf("the grouped table is missing %q", want)
		}
	}

	// Clearing one expression preserves the other checked row.
	modal := listKeys(t, proto, screen, "g", "b")
	oneRemoved := typeQueryBadgeFilter(t, proto, modal, "checkedAt")
	oneRemoved = listKeys(t, proto, oneRemoved, "enter")
	assertLastBadge(oneRemoved, "checkedAt")
	oneRemoved = listKeys(t, proto, oneRemoved, "space", "enter")
	if want := []string{baseline}; !slices.Equal(collectionRegion(t, oneRemoved).Nav().GroupFields(), want) {
		t.Fatal("unchecking an edited expression affected another grouping")
	}
	blank := typeQueryBadgeFilter(t, proto, modal, "checkedAt")
	blank = listKeys(t, proto, blank, "enter", "tab", "i")
	for range len(edited) {
		blank = listKeys(t, proto, blank, "backspace")
	}
	blank = listKeys(t, proto, blank, "enter", "enter")
	if want := []string{baseline}; !slices.Equal(collectionRegion(t, blank).Nav().GroupFields(), want) {
		t.Fatal("applying an erased expression affected another grouping")
	}

	cleared := listKeys(t, proto, screen, "g", "R")
	if want := []string{baseline}; !slices.Equal(collectionRegion(t, cleared).Nav().GroupFields(), want) {
		t.Fatal("clearing the group query did not restore the JSON page default")
	}

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "query.groupConfigBeforeBadges"})
	mustSet(t, setting, "value", false)
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	assertGroupConfigPlacement(listKeys(t, proto, open(), "g", "b"), false)
}

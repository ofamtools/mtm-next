package subsystems_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestContextualSettingsFromPages(t *testing.T) {
	_, proto := openPrototypeStore(t)
	seedWork(t, proto)
	archived := createContextualSetting(t, proto, "unrelated.archived", "Custom", true)
	if _, err := archived.Archive(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		view, title    string
		explicit       []string
		prefixExamples []string
	}{
		{
			view: "panes", title: "Live Panes",
			explicit: []string{"panes.navWidth", "panes.navSpacing", "panes.paneView", "panes.paneDefaultTab", "panes.badgeTabStyle", "panes.showWorkspaceHeader", "panes.projectView", "panes.projectRichView", "panes.projectSectionLimit",
				"panes.headerLaneRows", "panes.headerLaneAlignColumns", "panes.headerLaneTitleWidth", "panes.headerMaxLaneLines", "panes.liveLanesOnly", "panes.liveLaneRecentWindow",
				"panes.showSwitchesButton", "panes.showUnreadSection", "panes.collapseUnreadGroups", "panes.focusableGroupHeaders", "panes.unreadOpensOwnView", "panes.keepUnreadPanesListed", "panes.hiddenExtras", "panes.selectableProjects", "panes.paneGlyphs", "panes.focusShowOtherUnread", "panes.tasksScopeToFocus", "panes.turnsGroupBy", "panes.showDefunct", "panes.showExtrasByDefault", "panes.showStatus", "panes.recentHideRead", "panes.recentLimit"},
			prefixExamples: []string{"terminal.badges", "terminal.autoEnterLiveOnSpawn", "focus.color", "modal.fixedSize", "ui.asyncLoad"},
		},
		{
			view: "work", title: "Work",
			explicit:       []string{"outline.commentBubble", "outline.commentBubbleSide", "work.lanesHeightPct", "work.rootLanesOnly", "work.lanesScope", "work.layout", "work.navWidth", "work.outlineAgentStatus", "work.outlineArtifactDots", "work.view"},
			prefixExamples: []string{"outline.inlineEdit", "work.dispatchIncludeChildren", "focus.color"},
		},
	} {
		t.Run(tc.view, func(t *testing.T) {
			screen := openContextualSettings(t, proto, tc.view)
			groups := contextualSettingsGroups(t, screen)
			if len(groups) != 2 || groups[0].Label != "Context · "+tc.title || groups[1].Label != "All Settings" {
				t.Fatalf("expected Context and All Settings, got %v", contextualGroupLabels(groups))
			}
			keys := settingKeys(groups[0].Items)
			for i, key := range keys {
				if i < len(tc.explicit) && !slices.Contains(tc.explicit, key) {
					t.Errorf("prefix-only match %q before all explicit matches: %v", key, keys)
				}
			}
			for _, key := range slices.Concat(tc.explicit, tc.prefixExamples) {
				if !slices.Contains(keys, key) {
					t.Errorf("context is missing %s: %v", key, keys)
				}
			}
			if !slices.Contains(settingKeys(groups[1].Items), archived.Ref().ID) {
				t.Error("All Settings is missing the archived setting")
			}
			assertContextualSettingsCoverage(t, proto, groups)
			assertContextualTableHeading(t, proto, screen, groups[0].Label)
			assertContextualTableHeading(t, proto, detailsKey(t, proto, screen, "G", ""), groups[1].Label)
		})
	}
}

func TestContextualSettingsFromLoadingPanes(t *testing.T) {
	proto, _ := openAsyncPrototype(t)
	page, err := proto.UI().OpenShell(values.Route{View: "panes"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	screen = detailsKey(t, proto, screen, "g", "")
	screen, effects := collectionEvent(t, proto, screen, values.KeyEvent{Key: ","})
	loads := findEffects(effects, values.EffectPageLoad)
	if !screen.Top().Page().IsLoading() || len(loads) != 1 {
		t.Fatalf("expected one overlay load from g ,: %s, effects %v", screen.FormatSummary(), effects)
	}
	screen, _ = collectionEvent(t, proto, screen, execPageLoad(t, proto, loads[0]))
	groups := contextualSettingsGroups(t, screen)
	if len(groups) != 2 || groups[0].Label != "Context · Live Panes" ||
		!slices.Contains(settingKeys(groups[0].Items), "terminal.badges") {
		t.Fatalf("loading Panes lost its configured pane view: %v", contextualGroupLabels(groups))
	}
}

func TestContextualSettingsAuthoredReferences(t *testing.T) {
	_, proto := openPrototypeStore(t)
	task := mustCreate(t, proto.Records(), "task", values.Map{"title": "Task in authored page"})
	explicit := []string{"foreign.dedupe", "foreign.inactive", "foreign.layout", "foreign.param", "foreign.scopeView", "foreign.selector"}
	for _, key := range explicit {
		createContextualSetting(t, proto, key, "Custom", "")
	}
	for _, key := range []string{"authored.extra", "table.extra", "task.extra"} {
		createContextualSetting(t, proto, key, "Custom", true)
	}
	_, err := proto.Config().Create("page", values.Map{
		"id": "authored", "title": "Authored Settings Context", "layoutSetting": "foreign.layout",
		"regions": []values.Map{{
			"id": "tasks", "title": "Tasks", "kind": "list", "mode": "browse", "viewKey": "table",
			"viewParamSettings": values.Map{"titleColumn": "foreign.param"},
			"scopeViewSettings": values.Map{"task": "foreign.scopeView"},
			"source": values.Map{
				"from": "query", "kind": "task",
				"groups": []values.Map{{"label": "Tasks", "dedupeSetting": "foreign.dedupe"}},
			},
			"variants": []values.Map{{
				"setting": "foreign.selector", "value": "alternate",
				"config": values.Map{"source": values.Map{
					"from": "related", "kind": "task", "withoutRef": values.Map{
						"from": "query", "kind": "task", "rootSetting": "foreign.inactive",
					},
				}},
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	screen := openContextualSettings(t, proto, "authored")
	base, ok := screen.Layers()[0].Page().FocusedRegion()
	selected, _ := base.Selected()
	if !ok || selected.Ref() != task.Ref() {
		t.Fatalf("authored page selected %s, want %s", selected.Ref(), task.Ref())
	}
	groups := contextualSettingsGroups(t, screen)
	if len(groups) != 2 || groups[0].Label != "Context · Authored Settings Context" {
		t.Fatalf("authored context groups are %v", contextualGroupLabels(groups))
	}
	keys := settingKeys(groups[0].Items)
	if len(keys) < len(explicit) || !slices.Equal(keys[:len(explicit)], explicit) {
		t.Fatalf("explicit keys %v should lead the context group %v", explicit, keys)
	}
	for _, key := range []string{"authored.extra", "table.extra", "task.extra"} {
		if !slices.Contains(keys, key) {
			t.Errorf("authored context is missing %s", key)
		}
	}
}

func TestContextualSettingsShowEditAndOptOut(t *testing.T) {
	_, proto := openPrototypeStore(t)
	createContextualSetting(t, proto, "custom.feature", "Custom", true)
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "settings.contextualView"}), "value", "show")
	screen := openContextualSettings(t, proto, "panes")

	ref := values.Ref{Kind: "setting", ID: "settings.contextualFirst"}
	screen, _ = collectionEvent(t, proto, screen, values.CommandEvent{Command: values.Command{
		Verb: "page.selectRecord", Args: values.Args{"ref": ref, "region": "settings"},
	}})
	screen = detailsKey(t, proto, screen, "tab", "")
	assertSelectedContextualSetting(t, screen, ref, true)
	screen = detailsField(t, proto, screen, "value")
	screen = detailsKey(t, proto, screen, "space", "")
	if saved := mustLoad(t, proto.Config(), ref); saved.Field("value").Value != false {
		t.Fatalf("space did not persist opt-out: %v", saved.Field("value").Value)
	}
	assertSelectedContextualSetting(t, screen, ref, false)
	set, err := proto.Config().Query(values.QuerySpec{Kind: "setting", SortBy: "key", IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	got := contextualSettingsGroups(t, screen)
	want := set.GroupBy("group")
	if !slices.Equal(contextualGroupLabels(got), contextualGroupLabels(want)) {
		t.Fatalf("opt-out groups are %v, want %v", contextualGroupLabels(got), contextualGroupLabels(want))
	}
	assertContextualSettingsCoverage(t, proto, got)

	screen = detailsField(t, proto, screen, "value")
	screen = detailsKey(t, proto, screen, "e", "")
	if saved := mustLoad(t, proto.Config(), ref); saved.Field("value").Value != true {
		t.Fatalf("e did not persist opt-in: %v", saved.Field("value").Value)
	}
	assertSelectedContextualSetting(t, screen, ref, true)
	if labels := contextualGroupLabels(contextualSettingsGroups(t, screen)); !slices.Equal(labels, []string{"Context · Live Panes", "All Settings"}) {
		t.Fatalf("opt-in did not restore the contextual grouping: %v", labels)
	}
}

func openContextualSettings(t *testing.T, proto *subsystems.Prototype, view string) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: view})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	screen = detailsKey(t, proto, screen, "g", "")
	screen = detailsKey(t, proto, screen, ",", "")
	if screen.Top().Z() != 1 || screen.Top().Page().Route().View != "contextual_settings" {
		t.Fatalf("g , from %s did not open the overlay: %s", view, screen.FormatSummary())
	}
	if focused := collectionRegion(t, screen); !strings.HasSuffix(focused.ID(), "/settings") || focused.ViewKey() != "table" {
		t.Fatalf("overlay focused %s (%s), want settings table", focused.ID(), focused.ViewKey())
	}
	return screen
}

func contextualSettingsGroups(t *testing.T, screen values.Screen) []values.Group {
	t.Helper()
	page := screen.Top().Page()
	region, ok := page.RegionByID(page.Route().Key() + "/settings")
	if !ok {
		t.Fatal("no settings list")
	}
	return region.Nav().Groups()
}

func assertContextualTableHeading(t *testing.T, proto *subsystems.Prototype, screen values.Screen, label string) {
	t.Helper()
	for _, node := range proto.UI().Project(screen).Nodes() {
		if node.Kind != "table" || !strings.HasPrefix(node.ID, "z1/contextual_settings/settings/") {
			continue
		}
		columns, _ := node.Props["columns"].([]string)
		headingCol := 0
		switch {
		case slices.Equal(columns, []string{"key", "value", "description"}):
			headingCol = 0
		case slices.Equal(columns, []string{"hint", "key", "value", "description"}):
			headingCol = 1
		default:
			t.Fatalf("settings table uses columns %v", columns)
		}
		data, err := json.Marshal(node.Props["rows"])
		if err != nil {
			t.Fatal(err)
		}
		var rows []struct {
			Cells []any `json:"cells"`
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) > 0 && len(rows[0].Cells) == headingCol+1 && rows[0].Cells[headingCol] == label {
			return
		}
		t.Fatalf("settings viewport does not start with group %q: %v", label, rows)
	}
	t.Fatal("settings table projection is missing")
}

func contextualGroupLabels(groups []values.Group) []string {
	labels := make([]string, len(groups))
	for i, group := range groups {
		labels[i] = group.Label
	}
	return labels
}

func settingKeys(set values.RecordSet) []string {
	keys := make([]string, 0, set.Len())
	for _, record := range set.Items() {
		keys = append(keys, record.Ref().ID)
	}
	return keys
}

func createContextualSetting(t *testing.T, proto *subsystems.Prototype, key, group string, value any) values.Record {
	t.Helper()
	record, err := proto.Config().Create("setting", values.Map{"key": key, "group": group, "value": value})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func assertContextualSettingsCoverage(t *testing.T, proto *subsystems.Prototype, groups []values.Group) {
	t.Helper()
	set, err := proto.Config().Query(values.QuerySpec{Kind: "setting", IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, group := range groups {
		got = append(got, settingKeys(group.Items)...)
	}
	want := settingKeys(set)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("overlay membership differs from the setting store: got %v, want %v", got, want)
	}
}

func assertSelectedContextualSetting(t *testing.T, screen values.Screen, ref values.Ref, want bool) {
	t.Helper()
	region := collectionRegion(t, screen)
	record, ok := region.Selected()
	if !ok || region.ViewKey() != "show" || record.Ref() != ref || record.Field("value").Value != want {
		t.Fatalf("selected Show %s via %s, value %v, want %s with value %v", record.Ref(), region.ViewKey(), record.Field("value").Value, ref, want)
	}
}

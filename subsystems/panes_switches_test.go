package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func pickPanesSwitch(t *testing.T, h *panesHarness, id string) {
	t.Helper()
	for range 100 {
		region := collectionRegion(t, h.screen)
		row, _ := region.Selected()
		if row.Ref().ID == id {
			h.key("enter")
			return
		}
		h.key("j")
	}
	t.Fatalf("picker has no switch %q", id)
}

func TestPanesSwitchesButtonSettingsAndPresets(t *testing.T) {
	_, p := openPrototypeStore(t)
	seedPanes(t, p)
	h := mountPanes(t, p)
	if got := h.railTitles(); len(got) == 0 || got[0] != "⚙ Switches" {
		t.Fatalf("first rail entry = %v", got)
	}
	cfg, _ := h.region("nav").PanesConfig()
	h.selectRow("⚙ Switches")
	h.key("enter")
	wantPicker(t, h.screen, "modal.picker", "Live Panes · Switches")
	rows := collectionRegion(t, h.screen).Nav().Items().Items()
	for _, extra := range cfg.Extras {
		if !slices.ContainsFunc(rows, func(row values.Record) bool { return row.Ref().ID == "extra:"+extra.ID }) {
			t.Fatalf("missing configured extra %s", extra.ID)
		}
	}
	for _, row := range rows {
		if row.Field("group").DisplayText() == "" || row.Field("description").DisplayText() == "" || (!strings.HasPrefix(row.Title(), "● ON") && !strings.HasPrefix(row.Title(), "○ OFF")) {
			t.Fatalf("incomplete switch: %v", row.Raw())
		}
	}
	for _, item := range cfg.Switches.Settings {
		row := findViewSwitch(t, h.screen, "setting:"+item.Key)
		before := p.Config().Settings().Bool(item.Key, false)
		for _, want := range []bool{!before, before} {
			h.screen = relationCommand(t, p, h.screen, "list.top", nil)
			pickPanesSwitch(t, h, row.Ref().ID)
			wantPicker(t, h.screen, "modal.picker", "Live Panes · Switches")
			selected, _ := collectionRegion(t, h.screen).Selected()
			if selected.Ref() != row.Ref() {
				t.Fatalf("reopened selection = %v, want %v", selected.Ref(), row.Ref())
			}
			if got := p.Config().Settings().Bool(item.Key, !want); got != want {
				t.Fatalf("%s = %v, want %v", item.Key, got, want)
			}
		}
	}
	h.key("esc")
	assertViewLayer(t, h.screen, "panes", 0)
	rail := h.region("nav")
	active := slices.Clone(rail.ActivePresets())
	for _, preset := range rail.Nav().QueryPresets() {
		before := slices.Contains(active, preset.ID)
		h.key("g")
		h.key("e")
		pickPanesSwitch(t, h, "preset:"+preset.ID)
		h.key("esc")
		if got := slices.Contains(h.region("nav").ActivePresets(), preset.ID); got == before {
			t.Fatalf("preset %s did not toggle", preset.ID)
		}
		h.key("g")
		h.key("e")
		pickPanesSwitch(t, h, "preset:"+preset.ID)
		h.key("esc")
		if got := h.region("nav").ActivePresets(); !slices.Equal(got, active) {
			t.Fatalf("preset restore = %v, want %v", got, active)
		}
	}
	setSetting(t, p, "panes.showSwitchesButton", false)
	h = mountPanes(t, p)
	if slices.Contains(h.railTitles(), "⚙ Switches") {
		t.Fatal("button remains after opt-out")
	}
	h.key("g")
	h.key("e")
	wantPicker(t, h.screen, "modal.picker", "Live Panes · Switches")
	h.key("esc")
	assertViewLayer(t, h.screen, "panes", 0)
}

func TestPanesSwitchesUnreadExtrasAndMaster(t *testing.T) {
	_, p := openPrototypeStore(t)
	f := seedPanes(t, p)
	h := mountPanes(t, p)
	hasUnread := func() bool {
		return slices.ContainsFunc(h.groupLabels(), func(label string) bool {
			return label == "Unread" || strings.HasPrefix(label, "Unread / ")
		})
	}
	if !hasUnread() {
		t.Fatalf("unfocused collapsed Unread missing by default: %v", h.groupLabels())
	}
	h.key("g")
	h.key("e")
	pickPanesSwitch(t, h, "setting:panes.showUnreadSection")
	h.key("esc")
	if hasUnread() {
		t.Fatalf("unfocused Unread remained after toggle off: %v", h.groupLabels())
	}
	h.key("g")
	h.key("e")
	pickPanesSwitch(t, h, "setting:panes.showUnreadSection")
	h.key("esc")
	if !hasUnread() {
		t.Fatalf("unfocused Unread missing after toggle back on: %v", h.groupLabels())
	}
	h.selectRow("Build")
	h.key("X")
	h.selectRow(f.question.Title())
	h.key("g")
	h.key("e")
	wantPicker(t, h.screen, "modal.picker", "Live Panes · Switches")
	rows := collectionRegion(t, h.screen).Nav().Items().Items()
	for _, row := range rows {
		if row.Field("switchType").DisplayText() == "allExtras" && !strings.HasPrefix(row.Title(), "● ON") {
			t.Fatal("master does not reflect X expansion")
		}
	}
	pickPanesSwitch(t, h, "extra:pages")
	h.key("esc")
	if slices.Contains(h.group("Alpha"), f.page.Title()) {
		t.Fatal("hidden page extra still visible")
	}
	if !slices.Contains(h.group("Alpha"), f.question.Title()) {
		t.Fatal("hiding pages removed questions")
	}
	h.key("g")
	h.key("e")
	pickPanesSwitch(t, h, "allExtras:panes.showExtrasByDefault")
	h.key("esc")
	if h.region("nav").Nav().PaneExtrasShown(f.build.Ref()) {
		t.Fatal("master did not collapse extras")
	}
	h.key("g")
	h.key("e")
	pickPanesSwitch(t, h, "allExtras:panes.showExtrasByDefault")
	h.key("esc")
	if slices.Contains(h.group("Alpha"), f.page.Title()) || !slices.Contains(h.group("Alpha"), f.question.Title()) {
		t.Fatalf("master expansion lost type filtering: %v", h.group("Alpha"))
	}
	h.key("g")
	h.key("e")
	pickPanesSwitch(t, h, "extra:pages")
	h.key("esc")
	if !slices.Contains(h.group("Alpha"), f.page.Title()) {
		t.Fatal("page extra did not return")
	}
	if got := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "panes.hiddenExtras"}).Field("value").Value; len(values.Args{"v": got}.Strings("v")) != 0 {
		t.Fatalf("hiddenExtras not cleared: %v", got)
	}
}
